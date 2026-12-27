// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Asks everyone behind a pull request to accept CLA.md, once per version.
// .github/workflows/cla.yml runs it with the repository's token:
//
//   node .github/cla/cla.mjs record   writes the acceptance in a new comment
//   node .github/cla/cla.mjs check    sets the "CLA" status and the bot's comment
//
// It reads the pull request through the API only and never fetches its code.
// Everything in a pull request is untrusted: names, emails and messages are
// never printed, and a commit's author is whatever its writer typed. That is
// why the account that opened the pull request, which GitHub does verify,
// always has to accept too.
//
// Acceptances live in the branch cla-signatures, one file per person and
// version: signatures/<blob of CLA.md>/<account id>.json. Any edit of CLA.md
// is a new version. Accounts are compared by id, since a name can change hands.

import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

export const BRANCH = "cla-signatures";
const STATUS = "CLA";
const MARKER = "<!-- koecode-cla -->";
const MAX_PEOPLE = 50;

const ACTIONS_BOT = 41898282;
// The repository's own bots: nobody else can open a pull request as them.
const BOTS = new Set([ACTIONS_BOT, 49699333 /* dependabot[bot] */]);
// Coding agents that sign commits next to a person. They cannot accept
// anything, so the person who opens the pull request answers for the work.
const AGENTS = new Set([
  81847 /* claude */,
  267193182 /* codex */,
  199161495 /* cursoragent */,
  198982749 /* Copilot */,
  223556219 /* Copilot, as a co-author */,
]);

const QUERY = `query($owner: String!, $name: String!, $number: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    defaultBranchRef { name }
    pullRequest(number: $number) {
      state baseRefName headRefOid
      author { login ... on User { databaseId } ... on Bot { databaseId } }
      commits(first: 100, after: $after) {
        totalCount
        pageInfo { hasNextPage endCursor }
        nodes { commit { oid authors(first: 100) { totalCount nodes { user { login databaseId } } } } }
      }
    }
  }
}`;

/** An API client for one repository. */
export function client(repository, token, fetch = globalThis.fetch) {
  return async function api(method, path, body, accept = []) {
    const response = await fetch(`https://api.github.com${path.replace("{repo}", `/repos/${repository}`)}`, {
      method,
      headers: {
        accept: "application/vnd.github+json",
        authorization: `Bearer ${token}`,
        "x-github-api-version": "2026-03-10",
      },
      body: body && JSON.stringify(body),
    });
    if (accept.includes(response.status)) return { status: response.status };
    if (!response.ok) throw new Error(`${method} ${path}: HTTP ${response.status}`);
    const text = await response.text();
    return { status: response.status, data: text ? JSON.parse(text) : undefined };
  };
}

/** The current agreement: its version and the exact text that accepts it. */
export async function agreement(api, repository, branch) {
  const { data: commits } = await api("GET", `{repo}/commits?path=CLA.md&per_page=1&sha=${encodeURIComponent(branch)}`);
  const commit = commits[0].sha;
  const { data: file } = await api("GET", `{repo}/contents/CLA.md?ref=${commit}`);
  const url = `https://github.com/${repository}/blob/${commit}/CLA.md`;
  return {
    version: file.sha,
    url,
    phrase: `I have read and agree to the KoeCode Individual Contributor License Agreement at ${url} for this and my future contributions to KoeCode.`,
  };
}

/** The pull request and who is behind it. */
export async function readPull(api, repository, number) {
  const [owner, name] = repository.split("/");
  const people = new Map();
  const unlinked = [];
  let pull, base, after = null, read = 0, complete = true;
  do {
    const { data } = await api("POST", "/graphql", { query: QUERY, variables: { owner, name, number, after } });
    if (data.errors) throw new Error("The pull request could not be read");
    const page = data.data.repository.pullRequest;
    if (pull && page.headRefOid !== pull.headRefOid) throw new Error("The pull request changed while it was read");
    pull = page;
    base = data.data.repository.defaultBranchRef.name;
    for (const { commit } of page.commits.nodes) {
      read += 1;
      if (commit.authors.totalCount > commit.authors.nodes.length) complete = false;
      for (const { user } of commit.authors.nodes) {
        if (!user?.databaseId) unlinked.push(commit.oid);
        else if (!AGENTS.has(user.databaseId)) people.set(user.databaseId, user.login);
      }
    }
    after = page.commits.pageInfo.hasNextPage ? page.commits.pageInfo.endCursor : null;
  } while (after);
  // GitHub stops listing at 250 commits and says there are no more pages.
  if (read !== pull.commits.totalCount) complete = false;
  if (pull.author?.databaseId) people.set(pull.author.databaseId, pull.author.login);
  else complete = false;
  if (people.size > MAX_PEOPLE) complete = false;
  return {
    number,
    head: pull.headRefOid,
    // A commit shared with a pull request to another branch would share its
    // status too, so only those to the default branch are checked.
    applies: pull.state === "OPEN" && pull.baseRefName === base,
    base,
    people,
    unlinked: [...new Set(unlinked)],
    complete,
  };
}

const signaturePath = (version, id) => `{repo}/contents/signatures/${version}/${id}.json`;

/** The people who still have to accept, as [id, login]. */
export async function missing(api, repository, people, version) {
  const organization = repository.split("/")[0];
  const result = [];
  for (const [id, login] of people) {
    if (BOTS.has(id)) continue;
    if ((await api("GET", `${signaturePath(version, id)}?ref=${BRANCH}`, undefined, [404])).status !== 404) continue;
    // The workflow's token sees public members only: a private one is asked.
    const member = await api("GET", `/orgs/${organization}/public_members/${encodeURIComponent(login)}`, undefined, [404]);
    if (member.status === 204) continue;
    result.push([id, login]);
  }
  return result;
}

/** Records the comment of the event if it accepts the current agreement. */
export async function record(api, repository, event) {
  const { comment, issue } = event;
  // Only a new comment counts: a maintainer can edit someone else's.
  if (event.action !== "created" || !issue?.pull_request || comment.user.type !== "User") return "ignored";
  const pull = await readPull(api, repository, issue.number);
  if (!pull.applies || !pull.complete) return "ignored";
  const cla = await agreement(api, repository, pull.base);
  if (comment.body.trim().replace(/\s+/g, " ") !== cla.phrase) return "not the current text";
  if (!pull.people.has(comment.user.id)) return "not an author of this pull request";
  const own = new Map([[comment.user.id, comment.user.login]]);
  if ((await missing(api, repository, own, cla.version)).length === 0) return "nothing to accept";

  const signature = {
    account: comment.user.login,
    accountId: comment.user.id,
    agreement: cla.url,
    agreementVersion: cla.version,
    acceptedAt: comment.created_at,
    comment: comment.html_url,
    text: cla.phrase,
  };
  const body = {
    branch: BRANCH,
    message: `Record the acceptance of ${comment.user.login}`,
    content: Buffer.from(`${JSON.stringify(signature, null, 2)}\n`).toString("base64"),
  };
  // GitHub answers 409 when another acceptance moves the branch meanwhile,
  // and 422 when the file is already there.
  for (let attempt = 1; ; attempt++) {
    const { status } = await api("PUT", signaturePath(cla.version, comment.user.id), body, attempt < 5 ? [409, 422] : []);
    if (status === 422) {
      await api("GET", `${signaturePath(cla.version, comment.user.id)}?ref=${BRANCH}`);
      return "already recorded";
    }
    if (status !== 409) return "recorded";
  }
}

function request(cla, waiting, unlinked) {
  const lines = [MARKER, "Thank you for contributing to KoeCode."];
  if (waiting.length > 0) {
    lines.push(
      "",
      `Before this can be merged, these people need to accept the [contributor licence agreement](${cla.url}): ${waiting.map(([, login]) => `\`${login}\``).join(", ")}.`,
      "",
      "After reading it, post this text as a new comment, with nothing else:",
      "",
      "```text",
      cla.phrase,
      "```",
      "",
      `You only do this once per version of the agreement. Your account name, the version, the date and a link to your comment are kept in this repository's public \`${BRANCH}\` branch.`,
    );
  }
  if (unlinked.length > 0) {
    const commits = unlinked.slice(0, 10).map((oid) => oid.slice(0, 10)).join(", ");
    lines.push(
      "",
      `Some authors have no GitHub account linked to their email, in ${commits}${unlinked.length > 10 ? " and others" : ""}. [Add the email to the account](https://docs.github.com/en/account-and-profile/how-tos/email-preferences/adding-an-email-address-to-your-github-account) or correct the author or co-author of those commits. Then comment \`recheck\`.`,
    );
  }
  return lines.join("\n");
}

/** Sets the status of the pull request and asks whoever is missing. */
export async function check(api, repository, number) {
  const pull = await readPull(api, repository, number);
  if (!pull.applies) return "not checked";
  const status = (state, description) => api("POST", `{repo}/statuses/${pull.head}`, { context: STATUS, state, description });
  if (!pull.complete) {
    await status("failure", "Too many commits or authors to check, or an unknown account: split the pull request");
    return "failure";
  }
  const cla = await agreement(api, repository, pull.base);
  const waiting = await missing(api, repository, pull.people, cla.version);
  const done = waiting.length === 0 && pull.unlinked.length === 0;

  // Withhold success before talking: a failure below must not leave it.
  if (!done) {
    await status(
      pull.unlinked.length > 0 ? "failure" : "pending",
      pull.unlinked.length > 0 ? "Some commits have an author without a GitHub account" : "Waiting for the contributor licence agreement",
    );
  }
  let previous;
  for (let page = 1; !previous; page++) {
    const { data } = await api("GET", `{repo}/issues/${number}/comments?per_page=100&page=${page}`);
    previous = data.find((comment) => comment.user?.id === ACTIONS_BOT && comment.body.startsWith(MARKER));
    if (data.length < 100) break;
  }
  const body = done ? `${MARKER}\nEveryone has accepted the contributor licence agreement. Thank you.` : request(cla, waiting, pull.unlinked);
  if (previous && previous.body !== body) await api("PATCH", `{repo}/issues/comments/${previous.id}`, { body });
  if (!previous && !done) await api("POST", `{repo}/issues/${number}/comments`, { body });
  if (done) await status("success", "Everyone has accepted the agreement");
  return done ? "success" : "waiting";
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const repository = process.env.GITHUB_REPOSITORY;
  const event = JSON.parse(readFileSync(process.env.GITHUB_EVENT_PATH, "utf8"));
  const api = client(repository, process.env.GITHUB_TOKEN);
  const commands = {
    record: () => record(api, repository, event),
    check: () => check(api, repository, (event.pull_request ?? event.issue).number),
  };
  console.log(await commands[process.argv[2]]());
}
