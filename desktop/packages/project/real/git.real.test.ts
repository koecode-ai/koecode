import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, hostOs, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { FilesModel, GitChangeKind, type GitRepoState, addedLines, filesCalls, gitCalls, gitRepositoriesOf, gitSummary, projectFeature, removedLines } from "../src/index";

/*
 * The Git tab's code against a real engine: a session in a temporary git repository with
 * one commit. The app changes `nota.txt` by the editor's path (`FilesModel` over `filesCalls`, as the Files tab), and
 * then does what the Git tab does, with its code (`gitCalls` and the shared state of the repository,
 * `gitRepositoriesOf`: one `git.watch`, `git.fingerprint`, `git.branch`, `git.changes` parsed into its sections): the
 * file is in «Cambios» with its diff, «+» stages it into «Preparados», «Commit» commits «e3: prueba», and the
 * tab says the directory is clean. `git log -1 --format=%s` in the folder gives «e3: prueba». Everything goes through
 * the Rust core by koe-conn-bridge and the app's connections and store.
 */

const composition = composeApp([coreFeature, projectFeature]);

let engines: RealEngines | undefined;
let A: RealEngine;
const apps: App[] = [];
let sessionId: string;
let folder: string;
const log: string[] = [];

interface App {
  readonly bridge: BridgeTransport;
  readonly connections: EngineConnections;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
}

/** One client of the engine, as the app wires it (app/src/boot.ts): its own Rust core, connection and store. */
async function connect(name: string): Promise<App> {
  const bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName: name });
  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} [${name}] ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  const connections = EngineConnections.create({
    registry,
    dialer: new TransportDialer(bridge),
    client: () => composition.protocol.describe({ deviceName: name, appVersion: "0.0.0" }),
    deviceRpc: composition.protocol.deviceRpc.answer,
    logger,
  });
  const client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  const app = { bridge, connections, client, dispatcher: new ClientDispatcher(client, { logger }) };
  apps.push(app);
  connections.start();
  return app;
}

/** git in the test's folder, with a repository-local identity (the engine runs git there with the same config). */
function git(...args: string[]): string {
  return execFileSync("git", ["-C", folder, ...args], { encoding: "utf8" });
}

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  folder = join(engines.root, "projects", "git-e3");
  mkdirSync(folder, { recursive: true });
  git("init", "--quiet", "--initial-branch=main");
  git("config", "user.name", "KoeCode E-3");
  git("config", "user.email", "e3@koecode.invalid");
  git("config", "commit.gpgsign", "false");
  writeFileSync(join(folder, "nota.txt"), "primera línea\n");
  git("add", "nota.txt");
  git("commit", "--quiet", "-m", "inicio");
  await A.clientJson("project", "create", "git-e3", folder);
  const session = await A.clientJson<{ id: string }>("session", "create", "git-e3", "--name", "git-e3");
  sessionId = session.id;
}, 15 * 60_000);

afterAll(async () => {
  for (const app of apps.reverse()) {
    app.connections.stop();
    app.client.close();
    await app.bridge.stop();
  }
  await engines?.cleanup();
}, 60_000);

/** Waits for `condition`, polling; fails with `what` after `ms`. */
async function within(ms: number, what: string, condition: () => boolean): Promise<void> {
  const until = Date.now() + ms;
  while (!condition()) {
    if (Date.now() > until) throw new Error(`not within ${ms} ms: ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

describe("a change committed from the Git tab against a real engine", () => {
  it("nota.txt edited by the editor shows in «Cambios» with its diff, then in «Preparados»; «e3: prueba» leaves the directory clean, and git log has it", async () => {
    onTestFailed(() => {
      console.log(`--- log ---\n${log.join("\n")}`);
    });
    const app = await connect("Vitest (E-3 git, app)");
    await within(30_000, "the app connected", () => app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    const ref = sessionRef(OWN_ENGINE_ID, sessionId);
    await within(10_000, "the session in the app's state", () => app.client.state.value.session(ref) !== undefined);
    const fullPath = app.client.state.value.session(ref)!.fullPath.replace(/\/+$/, "");
    for (const method of [RpcMethods.GitRepos, RpcMethods.GitChanges, RpcMethods.GitAction, RpcMethods.GitCommit, RpcMethods.GitWatch, RpcMethods.FilesWrite]) {
      expect(app.dispatcher.canCall(OWN_ENGINE_ID, method)).toBe(true);
    }
    const context = { dispatcher: app.dispatcher, canCall: (engineId: string, method: string) => app.dispatcher.canCall(engineId, method) };

    // The Git tab opens: git.repos, and the repository's shared state (one git.watch, its loads). Clean at first.
    const calls = gitCalls(context, ref);
    const repos = await calls.repos();
    expect(repos.kind === "done" ? repos.value.repos.map((r) => r.root.replace(/\/+$/, "")) : repos).toEqual([fullPath]);
    const root = repos.kind === "done" ? repos.value.repos[0]!.root : "";
    const repositories = gitRepositoriesOf(app);
    const scope = { sessionId };
    let state: GitRepoState | undefined;
    const leave = repositories.observe(OWN_ENGINE_ID, scope, root, (next) => {
      state = next;
    });
    const sections = () => (state?.phase === "ready" ? state.sections : undefined);
    await within(20_000, "the repository loaded", () => sections() !== undefined);
    expect([state?.branch, sections()]).toEqual(["main", { staged: [], changes: [] }]);

    // The editor changes nota.txt and saves it (the Files tab's path): git.changed brings it into «Cambios».
    const files = new FilesModel(fullPath, filesCalls(app, ref));
    await files.start();
    const path = `${fullPath}/nota.txt`;
    await files.open(path);
    files.markModified(path);
    const edited = "primera línea\nsegunda, desde el escritorio\n";
    expect(await files.save(path, edited)).toBe(true);
    await within(20_000, "nota.txt in «Cambios» after git.changed", () => sections()?.changes.some((f) => f.path === "nota.txt") === true);
    const changed = sections()!.changes.find((f) => f.path === "nota.txt")!;
    expect([changed.kind, changed.staged, addedLines(changed.hunks), removedLines(changed.hunks)]).toEqual([GitChangeKind.Modified, false, 1, 0]);
    expect(changed.hunks.flatMap((h) => h.lines)).toContain("+segunda, desde el escritorio");
    expect(sections()!.staged).toEqual([]);
    // Its diff, as the detail reads it: HEAD against the working tree.
    const [head, working] = await Promise.all([calls.content(root, "nota.txt", "head"), calls.content(root, "nota.txt", "working")]);
    expect([head.kind === "done" ? head.value.content : head, working.kind === "done" ? working.value.content : working]).toEqual(["primera línea\n", edited]);

    // «+»: staged. The tab loads again after an action; the watch tells it too.
    const staged = await calls.action(root, "stage", { path: "nota.txt" });
    expect(staged.kind).toBe("done");
    await repositories.reload(OWN_ENGINE_ID, scope, root);
    await within(20_000, "nota.txt in «Preparados»", () => sections()?.staged.some((f) => f.path === "nota.txt") === true && sections()?.changes.length === 0);
    expect(sections()!.staged.map((f) => [f.path, f.kind, f.staged])).toEqual([["nota.txt", GitChangeKind.Modified, true]]);

    // «Commit» with «e3: prueba»: the directory is clean, and the summary has nothing left.
    const committed = await calls.commit(root, "e3: prueba");
    expect(committed.kind === "done" ? /^[0-9a-f]{4,64}$/.test(committed.value.sha) : committed).toBe(true);
    await repositories.reload(OWN_ENGINE_ID, scope, root);
    await within(20_000, "the directory clean", () => {
      const now = sections();
      return now !== undefined && now.staged.length === 0 && now.changes.length === 0;
    });
    expect(gitSummary(state?.branch, sections()!)).toEqual({ branch: "main", filesChanged: 0, additions: 0, deletions: 0 });
    leave();

    expect(git("log", "-1", "--format=%s").trim()).toBe("e3: prueba");
    expect(git("status", "--porcelain").trim()).toBe("");
    expect(readFileSync(join(folder, "nota.txt"), "utf8")).toBe(edited);
  });
});
