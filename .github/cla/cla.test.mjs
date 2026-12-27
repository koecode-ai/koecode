// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

import assert from "node:assert/strict";
import { test } from "node:test";
import { agreement, check, client, record } from "./cla.mjs";

const REPO = "koecode-ai/koecode";
const user = (databaseId, login) => ({ databaseId, login });
const ana = user(1, "ana"), ben = user(2, "ben"), kim = user(3, "kim"), eve = user(4, "eve");
const dependabot = user(49699333, "dependabot[bot]"), claude = user(81847, "claude");

/** An in-memory GitHub with one pull request and the calls the bot makes. */
function github({ opener = ana, commits = [[ana]], total, base = "main", state = "OPEN", members = [kim], conflicts = 0, pageSize = 100 } = {}) {
  const gh = { files: new Map(), statuses: [], comments: [], cla: "v1", head: "head1", calls: [], conflicts };
  const answer = (status, data) => new Response(status === 204 ? null : JSON.stringify(data ?? {}), { status });
  const fetch = async (address, { method, body, headers }) => {
    const url = new URL(address);
    assert.equal(url.host, "api.github.com");
    assert.equal(headers.authorization, "Bearer token");
    const path = decodeURIComponent(url.pathname).replace(`/repos/${REPO}`, "");
    const input = body && JSON.parse(body);
    gh.calls.push(`${method} ${path}`);
    if (path === "/graphql") {
      const start = Number(input.variables.after ?? 0);
      const nodes = commits.slice(start, start + pageSize).map((authors, i) => ({
        commit: { oid: `c${start + i}`.padEnd(40, "0"), authors: { totalCount: authors.length, nodes: authors.slice(0, 100).map((u) => ({ user: u })) } },
      }));
      const next = start + pageSize;
      return answer(200, { data: { repository: { defaultBranchRef: { name: "main" }, pullRequest: {
        state, baseRefName: base, headRefOid: gh.head, author: opener,
        commits: { totalCount: total ?? commits.length, pageInfo: { hasNextPage: next < commits.length, endCursor: String(next) }, nodes },
      } } } });
    }
    if (path === "/commits") return answer(200, [{ sha: `commit-${gh.cla}` }]);
    if (path === "/contents/CLA.md") return answer(200, { sha: `blob-${gh.cla}` });
    if (path.startsWith("/contents/signatures/")) {
      if (method === "GET") return gh.files.has(path) ? answer(200, {}) : answer(404);
      assert.equal(input.branch, "cla-signatures");
      if (gh.conflicts-- > 0) return answer(409);
      if (gh.files.has(path)) return answer(422);
      gh.files.set(path, JSON.parse(Buffer.from(input.content, "base64").toString()));
      return answer(201);
    }
    if (path.startsWith("/orgs/koecode-ai/public_members/")) return answer(members.some((m) => path.endsWith(`/${m.login}`)) ? 204 : 404);
    if (path.startsWith("/statuses/")) return gh.statuses.push({ sha: path.slice(10), ...input }), answer(201);
    if (path.endsWith("/comments") && method === "GET") {
      const page = Number(url.searchParams.get("page"));
      return answer(200, gh.comments.slice((page - 1) * 100, page * 100));
    }
    if (path.endsWith("/comments")) return gh.comments.push({ id: gh.comments.length, user: { id: 41898282 }, body: input.body }), answer(201);
    if (path.startsWith("/issues/comments/")) return (gh.comments[Number(path.split("/").pop())].body = input.body), answer(200);
    throw new Error(`Unexpected call: ${method} ${path}`);
  };
  gh.api = client(REPO, "token", fetch);
  gh.check = () => check(gh.api, REPO, 7);
  gh.phrase = async () => (await agreement(gh.api, REPO, "main")).phrase;
  gh.comment = (who, body, changes = {}) => record(gh.api, REPO, {
    action: "created",
    issue: { number: 7, pull_request: {} },
    comment: { user: { id: who.databaseId, login: who.login, type: "User" }, body, created_at: "2026-01-02T03:04:05Z", html_url: "https://github.com/x" },
    ...changes,
  });
  gh.state = () => gh.statuses.at(-1)?.state;
  return gh;
}

test("an author accepts once, for every later pull request, until the agreement changes", async () => {
  const gh = github();
  await gh.check();
  assert.equal(gh.state(), "pending");
  assert.ok(gh.comments[0].body.includes(await gh.phrase()));

  assert.equal(await gh.comment(ana, `  ${(await gh.phrase()).replace("for this", "\nfor this")}\n`), "recorded");
  assert.deepEqual([...gh.files], [["/contents/signatures/blob-v1/1.json", {
    account: "ana", accountId: 1, agreement: `https://github.com/${REPO}/blob/commit-v1/CLA.md`, agreementVersion: "blob-v1",
    acceptedAt: "2026-01-02T03:04:05Z", comment: "https://github.com/x", text: await gh.phrase(),
  }]]);
  await gh.check();
  assert.deepEqual(gh.statuses.at(-1), { sha: "head1", context: "CLA", state: "success", description: "Everyone has accepted the agreement" });
  assert.equal(gh.comments.length, 1);
  assert.ok(!gh.comments[0].body.includes("`ana`"));
  assert.equal(await gh.comment(ana, await gh.phrase()), "nothing to accept");

  const old = await gh.phrase();
  gh.cla = "v2";
  await gh.check();
  assert.equal(gh.state(), "pending");
  assert.equal(await gh.comment(ana, old), "not the current text");
});

test("everyone behind the pull request has to accept", async () => {
  const cases = [
    ["the opener, though the commits are someone else's", { opener: eve, commits: [[ana]] }, ["ana", "eve"]],
    ["each commit's author", { commits: [[ana], [ben]] }, ["ana", "ben"]],
    ["co-authors", { commits: [[ana, ben]] }, ["ana", "ben"]],
    ["authors after the first page", { commits: [[ana], [ana], [ben]], pageSize: 2 }, ["ana", "ben"]],
    ["not the organization's members", { opener: kim, commits: [[kim], [ben]] }, ["ben"]],
    ["not a coding agent, but its person", { commits: [[ana, claude], [claude]] }, ["ana"]],
    ["whoever forges a member's or a bot's authorship", { opener: eve, commits: [[kim], [dependabot]] }, ["eve"]],
  ];
  for (const [name, options, asked] of cases) {
    const gh = github(options);
    await gh.check();
    assert.equal(gh.state(), "pending", name);
    const listed = gh.comments[0].body.split("\n").find((line) => line.startsWith("Before")).match(/`[^`]+`/g);
    assert.deepEqual(listed, asked.map((login) => `\`${login}\``), name);
  }
});

test("the project's bots and members pass without a comment", async () => {
  for (const opener of [dependabot, kim]) {
    const gh = github({ opener, commits: [[opener]] });
    assert.equal(await gh.check(), "success");
    assert.equal(gh.comments.length, 0);
  }
});

test("a coding agent cannot open a pull request without a person who accepts", async () => {
  const gh = github({ opener: claude, commits: [[claude]] });
  await gh.check();
  assert.equal(gh.state(), "pending");
});

test("what cannot be checked whole never passes", async () => {
  const cases = [
    ["more commits than GitHub lists", { opener: kim, commits: [[kim]], total: 251 }],
    ["more co-authors than were read", { opener: kim, commits: [Array(101).fill(kim)] }],
    ["too many people", { commits: Array.from({ length: 60 }, (_, i) => [user(100 + i, `u${i}`)]) }],
    ["a deleted account", { opener: null }],
    ["an email without an account", { opener: kim, commits: [[null]] }],
  ];
  for (const [name, options] of cases) {
    const gh = github(options);
    await gh.check();
    assert.deepEqual(gh.statuses.map((s) => s.state), ["failure"], name);
  }
});

test("a pull request to another branch gives its commits no status", async () => {
  for (const options of [{ base: "feature" }, { state: "CLOSED" }]) {
    const gh = github({ opener: kim, commits: [[kim]], ...options });
    await gh.check();
    assert.deepEqual(gh.statuses, []);
  }
});

test("a push while the pages are read stops the check", async () => {
  const gh = github({ opener: kim, commits: [[kim], [kim], [kim]], pageSize: 2 });
  const { api } = gh;
  gh.api = async (...args) => {
    const result = await api(...args);
    gh.head = "head2";
    return result;
  };
  await assert.rejects(gh.check(), /changed while it was read/);
  assert.deepEqual(gh.statuses, []);
});

test("only the exact text, new and from an author, is an acceptance", async () => {
  const gh = github();
  const phrase = await gh.phrase();
  const bot = { user: { id: 1, login: "ana", type: "Bot" }, body: phrase };
  const cases = [
    ["a stranger", eve, phrase, {}],
    ["a condition added", ana, `${phrase} But not for commercial use.`, {}],
    ["a quote", ana, `> ${phrase}`, {}],
    ["another document", ana, phrase.replace(REPO, "eve/koecode"), {}],
    ["another commit", ana, phrase.replace("commit-v1", "commit-v0"), {}],
    ["shell and markup", ana, 'I have read and agree to the KoeCode $(id) `id` "; exit 0 #', {}],
    ["an edited comment", ana, phrase, { action: "edited" }],
    ["an issue", ana, phrase, { issue: { number: 7 } }],
    ["a bot", ana, phrase, { comment: bot }],
  ];
  for (const [name, who, body, changes] of cases) {
    await gh.comment(who, body, changes);
    assert.equal(gh.files.size, 0, name);
  }
});

test("an acceptance survives others written at the same time, and a repeat", async () => {
  const gh = github({ conflicts: 3 });
  assert.equal(await gh.comment(ana, await gh.phrase()), "recorded");
  const stuck = github({ conflicts: 99 });
  await assert.rejects(stuck.comment(ana, await stuck.phrase()), /HTTP 409/);
});

test("the bot's comment is its own, and carries no text of the pull request", async () => {
  const gh = github({ commits: [[ana], [null]] });
  gh.comments.push(...Array.from({ length: 100 }, (_, id) => ({ id, user: { id: 4 }, body: "<!-- koecode-cla -->\nEveryone has accepted" })));
  await gh.check();
  await gh.check();
  assert.equal(gh.comments.length, 101);
  assert.ok(gh.comments[100].body.includes("c100000000"));
  assert.ok(!gh.calls.some((call) => call.startsWith("PATCH")));
});

test("success is withheld when GitHub fails", async () => {
  const gh = github();
  const { api } = gh;
  gh.api = (method, path, ...rest) => (path.startsWith("/orgs/") ? Promise.reject(new Error("HTTP 403")) : api(method, path, ...rest));
  await assert.rejects(gh.check());
  assert.deepEqual(gh.statuses, []);
});
