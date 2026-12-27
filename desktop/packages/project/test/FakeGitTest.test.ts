/*
 * The fake engine's git, over KoeWire: the raw diffs of `git.changes` as git writes them (the app's parser reads them back), the actions and
 * the commit, the schema's error codes, and `git.changed` for a watched repository.
 *
 * The demo repository is checked against the explorer's double: its working tree is what
 * `files.list` / `files.read` show. Then what Android's double lacks: `git.save`, the commits read back
 * (`git.commit_diff`, `git.commit_subject`, `git.content` of a commit), a branch git cannot tell, a `files.write` in
 * a repository, and the same repositories on the window tests' fake host.
 */
import { FakeEngine, FakeHost, FramePipe, KoeWireFixtures, storeRig } from "@koe/testing";
import { RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { TestClient } from "../../testing/test/support";
import { GitChangeKind, GitDiffParser } from "../src/index";
import { DEMO_GIT_FILES, FakeFiles, FakeGit, installGit } from "../src/testing/index";

const S = "6f9619ff-8b86-d011-b42d-00c04fc964ff";
const P = "c56a4180-65aa-42ec-a945-5fd21dec0538";
const ROOT = "/Users/dev/Projects/sample-app";
const M = RpcMethods;
let sockets = 0;

async function setUp() {
  const git = new FakeGit().seed(ROOT, "main", DEMO_GIT_FILES);
  const files = new FakeFiles({ working: git });
  const engine = new FakeEngine({
    sessions: [KoeWireFixtures.session(S, { name: "koecode", fullPath: ROOT, projectId: P })],
    projects: [{ ...KoeWireFixtures.project(P, { name: "KoeCode" }), rootDirectory: ROOT }],
    domains: [git.domain(), files.domain()],
  });
  const pipe = new FramePipe();
  const socket = { kind: "unix", path: `/tmp/koe-git-${++sockets}.sock` } as const;
  pipe.listen(socket, engine);
  const client = new TestClient(pipe, "client-1");
  await client.open(socket);
  await client.hello({});
  return { git, client };
}

async function refusedCode(call: Promise<{ kind: string; error?: unknown }>): Promise<string> {
  const outcome = await call;
  if (outcome.kind !== "error") throw new Error(`not refused: ${outcome.kind}`);
  return (outcome.error as { code: string }).code;
}

describe("FakeGitTest", () => {
  it("the changes are git's raw output and parse back", async () => {
    const { client } = await setUp();
    expect((await client.ok(M.GitRepos, { sessionId: S })).repos.map((r) => r.root)).toEqual([ROOT]);
    expect((await client.ok(M.GitBranch, { sessionId: S, repoRoot: ROOT })).branch).toBe("main");

    const changes = await client.ok(M.GitChanges, { sessionId: S, repoRoot: ROOT });
    const staged = GitDiffParser.parse(changes.stagedDiff);
    expect(staged.map((f) => f.path)).toEqual(["README.md"]);
    expect(staged[0]!.diff.hunks.map((h) => h.lines)).toEqual([[" # KoeCode", "+Voz para Claude Code."]]);

    const unstaged = GitDiffParser.parse(changes.unstagedDiff);
    expect(unstaged.map((f) => [f.path, f.kind])).toEqual([
      ["app/src/Main.kt", GitChangeKind.Modified],
      ["docs/old.md", GitChangeKind.Deleted],
    ]);
    expect(unstaged[0]!.diff.hunks).toHaveLength(1);
    const hunk = unstaged[0]!.diff.hunks[0]!;
    expect([hunk.oldStart, hunk.newStart], "three lines of context before line 6").toEqual([3, 3]);
    expect(hunk.lines.filter((l) => !l.startsWith(" "))).toEqual(["-fun step6() = 6", "+fun step6() = 60"]);
    expect(changes.untracked).toEqual(["notas.txt"]);

    expect((await client.ok(M.GitContent, { sessionId: S, repoRoot: ROOT, path: "notas.txt", kind: "working" })).content).toBe("Ideas para la demo\n");
    expect((await client.ok(M.GitContent, { sessionId: S, repoRoot: ROOT, path: "notas.txt", kind: "head" })).content).toBeUndefined();
  });

  it("actions and a commit change the repository and the fingerprint", async () => {
    const { git, client } = await setUp();
    const act = (action: "stage" | "unstage" | "discard" | "stage_all" | "unstage_all" | "discard_all", path?: string) =>
      client.ok(M.GitAction, { sessionId: S, repoRoot: ROOT, action, ...(path === undefined ? {} : { path }) });
    const fingerprint = async () => (await client.ok(M.GitFingerprint, { sessionId: S, repoRoot: ROOT })).fingerprint;
    const before = await fingerprint();

    await act("stage", "notas.txt");
    expect(git.filesOf(ROOT).get("notas.txt")).toEqual({ head: undefined, index: "Ideas para la demo\n", working: "Ideas para la demo\n" });
    await act("unstage", "README.md");
    expect(git.filesOf(ROOT).get("README.md")?.index).toBe("# KoeCode\n");
    await act("discard", "app/src/Main.kt");
    expect(git.filesOf(ROOT).get("app/src/Main.kt")?.working).toBe(git.filesOf(ROOT).get("app/src/Main.kt")?.index);
    await act("stage_all");
    expect([...git.filesOf(ROOT).values()].every((f) => f.index === f.working)).toBe(true);
    expect(git.filesOf(ROOT).has("docs/old.md"), "a staged deletion is still in HEAD").toBe(true);
    expect(await fingerprint()).not.toBe(before);

    const { sha } = await client.ok(M.GitCommit, { sessionId: S, repoRoot: ROOT, message: "Demo" });
    expect(sha).toMatch(/^[0-9a-f]{40}$/);
    expect(git.filesOf(ROOT).has("docs/old.md"), "committed: gone everywhere").toBe(false);
    const clean = await client.ok(M.GitChanges, { sessionId: S, repoRoot: ROOT });
    expect([clean.stagedDiff, clean.unstagedDiff, clean.untracked]).toEqual(["", "", []]);

    await act("unstage_all");
    await act("discard_all");
    expect(git.filesOf(ROOT).get("notas.txt")?.working).toBe("Ideas para la demo\n");
  });

  it("refused calls get the schema's codes", async () => {
    const { client } = await setUp();
    expect(await refusedCode(client.call(M.GitRepos, {}))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.GitRepos, { sessionId: S, projectId: P }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.GitRepos, { sessionId: "0e3b9f6c-0000-4a2b-9c3d-5e6f7a8b9c0d" }))).toBe("not_found");
    expect(await refusedCode(client.call(M.GitBranch, { sessionId: S, repoRoot: "/elsewhere" }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.GitAction, { sessionId: S, repoRoot: ROOT, action: "stage", path: "../x" }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.GitAction, { sessionId: S, repoRoot: ROOT, action: "discard", path: "notas.txt" }))).toBe("conflict");
    await client.ok(M.GitAction, { sessionId: S, repoRoot: ROOT, action: "unstage_all" });
    expect(await refusedCode(client.call(M.GitCommit, { sessionId: S, repoRoot: ROOT, message: "Nada" }))).toBe("conflict");
  });

  it("a watched repository is told when it changes until unwatched", async () => {
    const { git, client } = await setUp();
    await client.ok(M.GitWatch, { sessionId: S, repoRoot: ROOT });
    await client.ok(M.GitAction, { sessionId: S, repoRoot: ROOT, action: "stage", path: "notas.txt" });
    expect(await client.next("git.changed")).toEqual({ type: "git.changed", sessionId: S, repoRoot: ROOT });

    await client.ok(M.GitUnwatch, { sessionId: S, repoRoot: ROOT });
    expect(git.watchCount(ROOT)).toBe(0);
    await client.ok(M.GitAction, { sessionId: S, repoRoot: ROOT, action: "unstage", path: "notas.txt" });
    // A later call's answer comes after any event the action would have sent.
    await client.ok(M.GitRepos, { sessionId: S });
    expect(client.seqs.filter((s) => s.endsWith(":git.changed")), "no longer watched").toHaveLength(1);
  });

  it("the demo repository's working tree is what the explorer shows", async () => {
    const { client } = await setUp();
    const listed = await client.ok(M.FilesList, { sessionId: S, path: ROOT });
    expect(listed.entries.map((e) => e.name)).toEqual(["app", "LICENSE", "notas.txt", "README.md"]);
    expect(await client.ok(M.FilesRead, { sessionId: S, path: `${ROOT}/README.md` })).toMatchObject({ kind: "text", content: "# KoeCode\nVoz para Claude Code.\n" });
    const colours = (await client.ok(M.GitStatus, { sessionId: S })).statuses;
    expect(Object.fromEntries(colours)).toEqual({
      [`${ROOT}/README.md`]: "modified",
      [`${ROOT}/app/src/Main.kt`]: "modified",
      [`${ROOT}/docs/old.md`]: "deleted",
      [`${ROOT}/notas.txt`]: "untracked",
    });
  });

  // --- Beyond Android's double -------------------------------------------------------------------------------------

  it("git.save writes the working tree and tells the watches; a files.write in the repository does too", async () => {
    const { git, client } = await setUp();
    await client.ok(M.GitWatch, { sessionId: S, repoRoot: ROOT });
    await client.ok(M.GitSave, { sessionId: S, repoRoot: ROOT, path: "LICENSE", content: "GPL-3.0\n" });
    expect(git.filesOf(ROOT).get("LICENSE")).toEqual({ head: "MIT\n", index: "MIT\n", working: "GPL-3.0\n" });
    await client.next("git.changed");
    const unstaged = GitDiffParser.parse((await client.ok(M.GitChanges, { sessionId: S, repoRoot: ROOT })).unstagedDiff);
    expect(unstaged.map((f) => f.path)).toEqual(["LICENSE", "app/src/Main.kt", "docs/old.md"]);

    await client.ok(M.FilesWrite, { sessionId: S, path: `${ROOT}/app/nuevo.txt`, content: "hola\n" });
    expect(git.filesOf(ROOT).get("app/nuevo.txt"), "a new file is untracked").toEqual({ working: "hola\n" });
    await client.next("git.changed");
    expect(await refusedCode(client.call(M.GitSave, { sessionId: S, repoRoot: ROOT, path: "/etc/passwd", content: "" }))).toBe("invalid_params");
  });

  it("a commit is read back by its sha: its diff, its subject and both sides of a file", async () => {
    const { git, client } = await setUp();
    const { sha } = await client.ok(M.GitCommit, { sessionId: S, repoRoot: ROOT, message: "README\n\nDetalle" });
    expect(git.log(ROOT)).toEqual([{ sha, subject: "README" }]);
    const short = sha.slice(0, 7);
    const diff = GitDiffParser.parse((await client.ok(M.GitCommitDiff, { sessionId: S, repoRoot: ROOT, sha: short })).diff);
    expect(diff.map((f) => f.path)).toEqual(["README.md"]);
    expect(await client.ok(M.GitCommitSubject, { sessionId: S, repoRoot: ROOT, sha })).toEqual({ subject: "README" });
    expect(await client.ok(M.GitCommitSubject, { sessionId: S, repoRoot: ROOT, sha: "abcdef" }), "git fails: no subject").toEqual({});
    expect((await client.ok(M.GitContent, { sessionId: S, repoRoot: ROOT, path: "README.md", kind: "commit_parent", sha })).content).toBe("# KoeCode\n");
    expect((await client.ok(M.GitContent, { sessionId: S, repoRoot: ROOT, path: "README.md", kind: "commit", sha })).content).toBe("# KoeCode\nVoz para Claude Code.\n");
    expect(await refusedCode(client.call(M.GitCommitDiff, { sessionId: S, repoRoot: ROOT, sha: "abcdef" }))).toBe("not_found");
  });

  it("a repository without commits has no branch, and the scope's child repositories are its repos", async () => {
    const { git, client } = await setUp();
    git.setBranch(ROOT, undefined);
    expect(await client.ok(M.GitBranch, { sessionId: S, repoRoot: ROOT })).toEqual({});

    const workspace = new FakeGit({ scopes: { sessions: () => [KoeWireFixtures.session(S, { fullPath: "/w" })], projects: () => [] } })
      .seed("/w/b", "main", {})
      .seed("/w/a", "dev", {})
      .seed("/w/a/inner", "x", {});
    const repos = workspace.answers().find(([m]) => m === M.GitRepos)![1]({ sessionId: S }) as { repos: { name: string; root: string }[] };
    expect(repos.repos).toEqual([
      { name: "a", root: "/w/a" },
      { name: "b", root: "/w/b" },
    ]);
  });
});

describe("the window tests' fake host", () => {
  it("answers git.* scoped by the host's sessions and sends git.changed on the link's session", async () => {
    const host = new FakeHost("engine-1");
    host.sessions = [KoeWireFixtures.session(S, { fullPath: ROOT })];
    const rig = await storeRig(host, { connect: false });
    const git = installGit(host, rig.link, new FakeGit().seed(ROOT, "main", DEMO_GIT_FILES));
    rig.link.connect();
    await new Promise((resolve) => setTimeout(resolve, 0));
    const seen: string[] = [];
    rig.store.events.subscribe((event) => {
      if (event.kind !== "resynced") seen.push(String(event.frame.message.type));
    });
    expect(await rig.dispatcher.request("engine-1", M.GitBranch, { sessionId: S, repoRoot: ROOT })).toEqual({ kind: "done", value: { branch: "main" } });
    await rig.dispatcher.request("engine-1", M.GitWatch, { sessionId: S, repoRoot: ROOT });
    git.edit(ROOT, "LICENSE", "GPL\n");
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(seen).toEqual(["git.changed"]);
  });
});
