/*
 * The app's shared watch on each repository and the summaries built on it, over one
 * fake engine (`FakeHost` with `FakeGit`) and its store: one `git.watch` per repository and engine whoever needs it
 * (the Git tab's state, the summaries, the Files tab's refresh), `git.changed` → `git.fingerprint` → `git.changes`
 * only when it moved, `git.unwatch` once nobody needs it, watched again after a reconnection, and forgotten with
 * the engine. Android checks this in `GitViewModelTest` for its one screen; the desktop shares it, so the cases are
 * its own.
 */
import { StateValue } from "@koe/koewire-client";
import { ClientDispatcher, ClientStore, EngineStore } from "@koe/state";
import { FakeHost, FakeLink, Gate, KoeWire, KoeWireFixtures, settle } from "@koe/testing";
import { type RpcMethod, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { GitChangeKind, GitRepositories, type GitRepoState, GitSummaries, gitFileKey, gitWatchesOf } from "../src/index";
import { DEMO_GIT_FILES, FakeGit, installGit } from "../src/testing/index";

const ENGINE = "engine-1";
const S = "6f9619ff-8b86-d011-b42d-00c04fc964ff";
const OTHER = "0e3b9f6c-2222-4a2b-9c3d-5e6f7a8b9c0d";
const ROOT = "/Users/dev/Projects/sample-app";
const WORKSPACE = "/Users/dev/espacio";
const M = RpcMethods;
const scope = { sessionId: S } as const;

async function rig(o: { connect?: boolean } = {}) {
  const host = new FakeHost(ENGINE);
  host.sessions = [KoeWireFixtures.session(S, { fullPath: ROOT }), KoeWireFixtures.session(OTHER, { fullPath: WORKSPACE })];
  const link = new FakeLink(host);
  const store = new EngineStore(link, { os: "linux" });
  const entries = new StateValue([{ engineId: ENGINE, name: ENGINE, kind: undefined, link }]);
  const client = new ClientStore(entries, () => store);
  const dispatcher = new ClientDispatcher(client);
  const git = installGit(
    host,
    link,
    new FakeGit()
      .seed(ROOT, "main", DEMO_GIT_FILES)
      .seed(`${WORKSPACE}/api`, "dev", { "go.mod": { head: "module api\n", index: "module api\n", working: "module api\n\ngo 1.23\n" } })
      .seed(`${WORKSPACE}/web`, "main", {}),
  );
  if (o.connect !== false) link.connect();
  await settle();
  host.calls.length = 0;
  const watches = gitWatchesOf(client);
  const repositories = new GitRepositories(client, (engineId, method, params) => dispatcher.request(engineId, method, params), watches);
  const summaries = new GitSummaries(client, dispatcher, repositories);
  return { host, link, store, entries, client, dispatcher, git, watches, repositories, summaries };
}
type Rig = Awaited<ReturnType<typeof rig>>;

const count = (r: Rig, method: RpcMethod<unknown, unknown>): number => r.host.callsOf(method).length;
const counts = (r: Rig) => ({
  watch: count(r, M.GitWatch),
  unwatch: count(r, M.GitUnwatch),
  fingerprint: count(r, M.GitFingerprint),
  branch: count(r, M.GitBranch),
  changes: count(r, M.GitChanges),
});

/** A `git.changed` the engine sends without anything having changed (git's own bursts). */
function changedEvent(r: Rig, repoRoot = ROOT, sessionId = S): void {
  r.host.seq += 1;
  r.link.current.emit(KoeWire.event({ type: "git.changed", sessionId, repoRoot }, r.host.seq));
}

function observe(r: Rig, repoRoot = ROOT, sessionId = S): { states: GitRepoState[]; leave: () => void } {
  const states: GitRepoState[] = [];
  const leave = r.repositories.observe(ENGINE, { sessionId }, repoRoot, (state) => states.push(state));
  return { states, leave };
}

describe("GitWatchesTest", () => {
  it("the first observer watches and loads: fingerprint, branch and the changes in the view's sections", async () => {
    const r = await rig();
    const view = observe(r);
    expect(r.repositories.state(ENGINE, scope, ROOT)?.phase).toBe("loading");
    await settle();
    expect(r.host.callsOf(M.GitWatch).map((c) => c.paramsOf(M.GitWatch))).toEqual([{ sessionId: S, repoRoot: ROOT }]);
    expect(counts(r)).toEqual({ watch: 1, unwatch: 0, fingerprint: 1, branch: 1, changes: 1 });
    const state = r.repositories.state(ENGINE, scope, ROOT)!;
    expect(view.states.at(-1)).toBe(state);
    expect(state.phase).toBe("ready");
    expect(state.branch).toBe("main");
    expect(state.sections.staged.map(gitFileKey)).toEqual(["staged:README.md"]);
    expect(state.sections.changes.map((f) => [f.path, f.kind])).toEqual([
      ["app/src/Main.kt", GitChangeKind.Modified],
      ["docs/old.md", GitChangeKind.Deleted],
      ["notas.txt", GitChangeKind.Untracked],
    ]);
  });

  it("the summary's +N −M are the sums of the view's lines; an untracked file counts as a file, not by its lines", async () => {
    const r = await rig();
    observe(r);
    await settle();
    const state = r.repositories.state(ENGINE, scope, ROOT)!;
    // README.md +1 (staged), Main.kt +1 −1, docs/old.md −1; notas.txt only as a file.
    expect(state.summary).toEqual({ branch: "main", filesChanged: 4, additions: 2, deletions: 2 });
    const lines = (prefix: string) => [...state.sections.staged, ...state.sections.changes].flatMap((f) => f.hunks.flatMap((h) => h.lines)).filter((l) => l.startsWith(prefix)).length;
    expect([state.summary.additions, state.summary.deletions]).toEqual([lines("+"), lines("-")]);

    // A file both staged and unstaged counts once, its lines from both diffs.
    r.git.edit(ROOT, "README.md", "# KoeCode\nVoz para Claude Code.\nY más.\n");
    await settle();
    expect(r.repositories.state(ENGINE, scope, ROOT)!.summary).toEqual({ branch: "main", filesChanged: 4, additions: 3, deletions: 2 });
  });

  it("git.changed asks the fingerprint and the branch, and the changes only when the fingerprint moved", async () => {
    const r = await rig();
    const view = observe(r);
    await settle();
    const told = view.states.length;

    changedEvent(r);
    await settle();
    expect(counts(r)).toEqual({ watch: 1, unwatch: 0, fingerprint: 2, branch: 2, changes: 1 });
    expect(view.states.length, "nothing changed: nobody is told").toBe(told);

    r.git.edit(ROOT, "LICENSE", "GPL-3.0\n");
    await settle();
    expect(counts(r)).toEqual({ watch: 1, unwatch: 0, fingerprint: 3, branch: 3, changes: 2 });
    expect(view.states.at(-1)?.sections.changes.map((f) => f.path)).toContain("LICENSE");
  });

  it("a burst of git.changed while a check is in flight costs one more check after it", async () => {
    const r = await rig();
    observe(r);
    await settle();
    const gate = new Gate();
    r.host.gates.set(M.GitFingerprint.name, gate);
    for (let i = 0; i < 5; i++) changedEvent(r);
    await settle();
    expect(count(r, M.GitFingerprint), "the first check waits for its answer").toBe(2);
    r.host.gates.delete(M.GitFingerprint.name);
    gate.open();
    await settle();
    expect(count(r, M.GitFingerprint)).toBe(3);
    expect(count(r, M.GitChanges)).toBe(1);
  });

  it("one git.watch per repository and engine whoever needs it: the view, the summaries and the Files tab; one git.unwatch when none does", async () => {
    const r = await rig();
    const view = observe(r);
    const row = observe(r);
    const leaveFiles = r.watches.follow(ENGINE, { ...scope, repoRoot: ROOT }, () => {}).leave;
    r.summaries.remember({ engineId: ENGINE, sessionId: S });
    await settle();
    expect(count(r, M.GitWatch)).toBe(1);
    expect(count(r, M.GitChanges), "the state is loaded once for all of them").toBe(1);
    expect(r.repositories.observersOf(ENGINE, scope, ROOT)).toBe(3);

    view.leave();
    row.leave();
    r.summaries.forget({ engineId: ENGINE, sessionId: S });
    await settle();
    expect(count(r, M.GitUnwatch), "the Files tab still follows it").toBe(0);
    expect(r.repositories.state(ENGINE, scope, ROOT)).toBeUndefined();

    leaveFiles();
    await settle();
    expect(r.host.callsOf(M.GitUnwatch).map((c) => c.paramsOf(M.GitUnwatch))).toEqual([{ sessionId: S, repoRoot: ROOT }]);
    expect(r.git.watchCount(ROOT)).toBe(0);

    // Nothing follows it: a git.changed asks nothing.
    const before = counts(r);
    changedEvent(r);
    await settle();
    expect(counts(r)).toEqual(before);
  });

  it("left while the engine answers and followed again: each git.watch the engine took gets its git.unwatch", async () => {
    const r = await rig();
    const gate = new Gate();
    r.host.gates.set(M.GitWatch.name, gate);
    const first = r.watches.follow(ENGINE, { ...scope, repoRoot: ROOT }, () => {});
    await settle();
    first.leave();
    const second = r.watches.follow(ENGINE, { ...scope, repoRoot: ROOT }, () => {});
    gate.open();
    expect(await second.ready).toBe(true);
    expect(r.git.watchCount(ROOT)).toBe(1);
    second.leave();
    await settle();
    expect(r.git.watchCount(ROOT)).toBe(0);
  });

  it("after a reconnection it is watched again and checked, and what changed meanwhile is loaded", async () => {
    const r = await rig();
    const view = observe(r);
    await settle();
    r.link.drop();
    await settle();
    r.git.edit(ROOT, "LICENSE", "GPL-3.0\n");
    r.link.connect();
    await settle();
    expect(count(r, M.GitWatch)).toBe(2);
    expect(count(r, M.GitChanges)).toBe(2);
    expect(view.states.at(-1)?.sections.changes.map((f) => f.path)).toContain("LICENSE");
  });

  it("a resync with a gap checks every watched repository", async () => {
    const r = await rig();
    observe(r);
    await settle();
    r.link.current.resynced(true);
    await settle();
    expect(count(r, M.GitFingerprint)).toBe(2);
    r.link.current.resynced(false);
    await settle();
    expect(count(r, M.GitFingerprint)).toBe(2);
  });

  it("observed while the engine is away, it is watched and loaded once it connects", async () => {
    const r = await rig({ connect: false });
    const view = observe(r);
    await settle();
    expect(r.repositories.state(ENGINE, scope, ROOT)).toMatchObject({ phase: "failed", problem: { kind: "not_connected" } });
    r.link.connect();
    await settle();
    expect(count(r, M.GitWatch)).toBe(1);
    expect(view.states.at(-1)?.phase).toBe("ready");
  });

  it("git that fails leaves the state failed with the engine's answer, not loading; a reload retries; what was loaded stays", async () => {
    const r = await rig();
    r.host.failing.set(M.GitChanges.name, "unavailable");
    observe(r);
    await settle();
    const failed = r.repositories.state(ENGINE, scope, ROOT);
    expect(failed).toMatchObject({ phase: "failed", problem: { kind: "failed", error: { code: "unavailable" } } });
    expect(failed?.sections, "nothing loaded: the summaries' slots stay empty").toEqual({ staged: [], changes: [] });

    r.host.failing.delete(M.GitChanges.name);
    await r.repositories.reload(ENGINE, scope, ROOT);
    expect(r.repositories.state(ENGINE, scope, ROOT)?.phase).toBe("ready");

    r.host.failing.set(M.GitChanges.name, "internal");
    r.git.edit(ROOT, "LICENSE", "GPL-3.0\n");
    await settle();
    const kept = r.repositories.state(ENGINE, scope, ROOT);
    expect(kept).toMatchObject({ phase: "ready", fingerprint: undefined, problem: { kind: "failed" } });
    expect(kept?.sections.staged.map((f) => f.path)).toEqual(["README.md"]);
  });

  it("an engine that leaves the registry takes its watches and states with it: nothing is unwatched or asked again", async () => {
    const r = await rig();
    const view = observe(r);
    r.summaries.remember({ engineId: ENGINE, sessionId: S });
    await settle();
    const told = view.states.length;
    r.entries.set([]);
    await settle();
    expect(r.repositories.state(ENGINE, scope, ROOT)).toBeUndefined();
    expect(r.summaries.summaries({ engineId: ENGINE, sessionId: S })).toBeUndefined();
    view.leave();
    await settle();
    expect(count(r, M.GitUnwatch)).toBe(0);
    expect(view.states.length).toBe(told);
  });
});

describe("GitSummaries", () => {
  it("a remembered session asks its repositories once and keeps a summary per repository, following its git.changed", async () => {
    const r = await rig();
    const ref = { engineId: ENGINE, sessionId: OTHER };
    let told = 0;
    r.summaries.subscribe(ref, () => told++);
    expect(r.summaries.summaries(ref)).toBeUndefined();
    r.summaries.remember(ref);
    r.summaries.remember(ref);
    await settle();
    expect(r.host.callsOf(M.GitRepos).map((c) => c.paramsOf(M.GitRepos))).toEqual([{ sessionId: OTHER }]);
    expect(r.summaries.summaries(ref)?.map((s) => [s.repo.name, s.state.summary])).toEqual([
      ["api", { branch: "dev", filesChanged: 1, additions: 2, deletions: 0 }],
      ["web", { branch: "main", filesChanged: 0, additions: 0, deletions: 0 }],
    ]);
    expect(told).toBeGreaterThan(0);
    expect(count(r, M.GitWatch)).toBe(2);

    // After a commit, as the Mac with a clean tree: +0 −0.
    await r.dispatcher.request(ENGINE, M.GitAction, { sessionId: OTHER, repoRoot: `${WORKSPACE}/api`, action: "stage_all" });
    await r.dispatcher.request(ENGINE, M.GitCommit, { sessionId: OTHER, repoRoot: `${WORKSPACE}/api`, message: "go 1.23" });
    await settle();
    expect(r.summaries.summaries(ref)?.[0]?.state.summary).toEqual({ branch: "dev", filesChanged: 0, additions: 0, deletions: 0 });
  });

  it("a session without a repository has none", async () => {
    const r = await rig();
    r.host.sessions = [...r.host.sessions, KoeWireFixtures.session("0e3b9f6c-3333-4a2b-9c3d-5e6f7a8b9c0d", { fullPath: "/tmp/suelto" })];
    const loose = { engineId: ENGINE, sessionId: "0e3b9f6c-3333-4a2b-9c3d-5e6f7a8b9c0d" };
    r.summaries.remember(loose);
    await settle();
    expect(r.summaries.summaries(loose)).toEqual([]);
  });

  it("a session that leaves its engine is forgotten and its watches go", async () => {
    const r = await rig();
    const ref = { engineId: ENGINE, sessionId: S };
    r.summaries.remember(ref);
    await settle();
    expect(r.summaries.summaries(ref)).toHaveLength(1);
    r.host.sessions = r.host.sessions.filter((s) => s.id !== S);
    r.host.seq += 1;
    r.link.current.emit(KoeWire.event({ type: "session.removed", sessionId: S }, r.host.seq));
    await settle();
    expect(r.summaries.summaries(ref)).toBeUndefined();
    expect(r.host.callsOf(M.GitUnwatch).map((c) => c.paramsOf(M.GitUnwatch))).toEqual([{ sessionId: S, repoRoot: ROOT }]);
  });
});
