/*
 * The fake engine's project processes and their terminals, over KoeWire: the schema's semantics for each method, its
 * events, and a process's terminal (buffer, echo, driver, closed).
 * Then what Android's double lacks: `process.output`, and the same processes on the window tests' fake host.
 */
import { FakeEngine, FakeHost, FramePipe, settle, storeRig } from "@koe/testing";
import { KoeValue, type Message, type ProcessDefineParams, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { TestClient } from "../../testing/test/support";
import { ProcessScopeRef, processLists } from "../src/index";
import { FakeProcesses, FakeTerminals, PROCESS_SLOT, catalogText, fakeProcess, installProcesses, plainLines, terminalDomain } from "../src/testing/index";

const P = "c56a4180-65aa-42ec-a945-5fd21dec0538";
const Q = "d67b5291-76bb-43fd-b056-6ae32efd1649";
const UNKNOWN = "00000000-0000-4000-8000-000000000000";
const M = RpcMethods;
const decoder = new TextDecoder();
let sockets = 0;

interface Rig {
  readonly processes: FakeProcesses;
  readonly clock: { now: number };
  connect(): Promise<TestClient>;
}

async function setUp(): Promise<Rig> {
  const clock = { now: 1_000 };
  const pipe = new FramePipe();
  const terminals = new FakeTerminals();
  const processes = new FakeProcesses({ terminals, clock: () => clock.now });
  processes.exists = (projectId) => projectId === P || projectId === Q;
  const engine = new FakeEngine({ domains: [processes.domain(), terminalDomain(terminals)] });
  const socket = { kind: "unix", path: `/tmp/koe-processes-${++sockets}.sock` } as const;
  pipe.listen(socket, engine);
  let clients = 0;
  return {
    processes,
    clock,
    async connect() {
      const client = new TestClient(pipe, `client-${++clients}`);
      await client.open(socket);
      await client.hello();
      return client;
    },
  };
}

function define(client: TestClient, name: string, o: { command?: string; id?: string; folder?: string; url?: string; projectId?: string } = {}) {
  const params: ProcessDefineParams = {
    projectId: o.projectId ?? P,
    name,
    command: o.command ?? "npm start",
    ...(o.id === undefined ? {} : { processId: o.id }),
    ...(o.folder === undefined ? {} : { folder: o.folder }),
    ...(o.url === undefined ? {} : { url: o.url }),
  };
  return client.ok(M.ProcessDefine, params);
}

const start = (client: TestClient, id: string, projectId = P) => client.ok(M.ProcessStart, { projectId, processId: id });

const subscribe = (client: TestClient, id: string, cols = 100, rows = 30) => client.ok(M.TerminalSubscribe, { sessionId: id, slot: PROCESS_SLOT, cols, rows });

/** The error of a call that must be refused. */
async function refused(call: Promise<{ kind: string; error?: unknown }>): Promise<{ code: string; detail?: { code: string; text: string; args?: ReadonlyMap<string, KoeValue> } }> {
  const outcome = await call;
  if (outcome.kind !== "error") throw new Error(`not refused: ${outcome.kind}`);
  return outcome.error as { code: string; detail?: { code: string; text: string } };
}

const output = (client: TestClient): string =>
  client.frames
    .map((f) => f.message)
    .flatMap((m) => (m.type === "terminal.out" ? [decoder.decode(m.data)] : []))
    .join("");

describe("FakeProcessesTest", () => {
  it("a definition is created or changed by id or by name and told as an upsert", async () => {
    const { connect } = await setUp();
    const session = await connect();

    const created = await define(session, "  Web  ", { command: " npm run dev ", folder: " ", url: "http://localhost:4200" });
    expect(created.created).toBe(true);
    expect(created.process.name).toBe("Web");
    expect(created.process.command).toBe("npm run dev");
    // An empty folder is no value.
    expect(created.process.folder).toBeUndefined();
    expect(created.process.state).toBe("idle");
    expect(created.process.createdAt).toBe(1_000);
    expect((await session.next("process.upsert")).process).toEqual(created.process);

    const renamed = await define(session, "WEB", { command: "npm run serve" });
    // The same name, whatever its case, changes that process.
    expect(renamed.created).toBe(false);
    expect(renamed.process.id).toBe(created.process.id);
    expect(renamed.process.rev).toBeGreaterThan(created.process.rev);

    const clientId = "6f1d2c3b-4a5e-4f60-8a7b-9c0d1e2f3a4b";
    const withId = await define(session, "api", { id: clientId });
    expect(withId.created).toBe(true);
    // A new process takes the client's id.
    expect(withId.process.id).toBe(clientId);
    // The same id changes it.
    expect((await define(session, "api", { command: "go run .", id: clientId })).created).toBe(false);

    const listed = (await session.ok(M.ProcessList, { projectId: P })).processes;
    // By creation.
    expect(listed.map((item) => item.id)).toEqual([created.process.id, clientId]);
    expect(listed.at(-1)?.command).toBe("go run .");
  });

  it("refused definitions get the schema's codes", async () => {
    const { connect } = await setUp();
    const session = await connect();
    const web = (await define(session, "web")).process;
    expect((await refused(session.call(M.ProcessDefine, { projectId: P, name: " ", command: "npm start" }))).code).toBe("invalid_params");
    expect((await refused(session.call(M.ProcessDefine, { projectId: P, name: "api", command: "  " }))).code).toBe("invalid_params");
    // A name another process has.
    expect((await refused(session.call(M.ProcessDefine, { projectId: P, processId: "7a1d2c3b-4a5e-4f60-8a7b-9c0d1e2f3a4b", name: "Web", command: "x" }))).code).toBe("conflict");
    expect((await refused(session.call(M.ProcessDefine, { projectId: UNKNOWN, name: "x", command: "y" }))).code).toBe("not_found");
    // An id another project has.
    expect((await refused(session.call(M.ProcessDefine, { projectId: Q, processId: web.id, name: "web", command: "y" }))).code).toBe("conflict");
    expect((await refused(session.call(M.ProcessList, { projectId: UNKNOWN }))).code).toBe("not_found");
    expect((await refused(session.call(M.ProcessStart, { projectId: P, processId: UNKNOWN }))).code).toBe("not_found");
    // Not that project's.
    expect((await refused(session.call(M.ProcessStart, { projectId: Q, processId: web.id }))).code).toBe("not_found");
  });

  it("a refusal carries the engine's reason as a catalog text", async () => {
    const { connect } = await setUp();
    const session = await connect();
    await define(session, "web");
    expect((await refused(session.call(M.ProcessDefine, { projectId: P, name: " ", command: "x" }))).detail).toEqual(catalogText("process_error_name_required"));
    const taken = (await refused(session.call(M.ProcessDefine, { projectId: P, processId: "7a1d2c3b-4a5e-4f60-8a7b-9c0d1e2f3a4b", name: "Web", command: "x" }))).detail;
    expect(taken?.code).toBe("process_error_name_taken");
    expect(taken?.args).toEqual(new Map([["name", KoeValue.str("Web")]]));
    // The catalog's English.
    expect(taken?.text).toBe("There is already a process called “Web” in this project.");
    expect((await refused(session.call(M.ProcessStart, { projectId: P, processId: UNKNOWN }))).detail?.code).toBe("process_error_not_found");
  });

  it("start, stop, restart and remove are told as their events", async () => {
    const { connect, processes, clock } = await setUp();
    const session = await connect();
    const id = (await define(session, "web")).process.id;
    expect((await session.next("process.upsert")).process.state).toBe("idle");

    clock.now = 2_000;
    const started = await start(session, id);
    expect(started.process.state).toBe("running");
    expect(started.alreadyRunning).toBeUndefined();
    expect(started.process.startedAt).toBe(2_000);
    expect(started.process.workingDirectory).toBe(`/fake/projects/${P}`);
    expect(started.process.pid).toBeDefined();
    expect((await session.next("process.upsert")).process).toEqual(started.process);

    const again = await start(session, id);
    expect(again.alreadyRunning).toBe(true);
    expect(again.process).toEqual(started.process);

    clock.now = 3_000;
    const stopped = (await session.ok(M.ProcessStop, { projectId: P, processId: id })).process;
    expect(stopped.state).toBe("stopped");
    expect(stopped.pid).toBeUndefined();
    expect(stopped.endedAt).toBe(3_000);
    // The engine tells the stop first.
    expect((await session.next("process.upsert")).process.state).toBe("stopping");
    expect((await session.next("process.upsert")).process).toEqual(stopped);
    // A process not running is left as it is.
    expect((await session.ok(M.ProcessStop, { projectId: P, processId: id })).process).toEqual(stopped);

    const restarted = (await session.ok(M.ProcessRestart, { projectId: P, processId: id })).process;
    expect(restarted.state).toBe("running");
    expect((await session.next("process.upsert")).process).toEqual(restarted);

    await session.ok(M.ProcessRemove, { projectId: P, processId: id });
    // Stopped first.
    expect((await session.next("process.upsert")).process.state).toBe("stopping");
    expect((await session.next("process.upsert")).process.state).toBe("stopped");
    expect(await session.next("process.removed")).toEqual({ type: "process.removed", projectId: P, processId: id });
    expect((await session.ok(M.ProcessList, { projectId: P })).processes).toEqual([]);

    const tests = (await define(session, "tests")).process.id;
    await start(session, tests);
    // Defined, started.
    await session.next("process.upsert");
    await session.next("process.upsert");
    processes.finish(tests, 2);
    const failed = (await session.next("process.upsert")).process;
    expect(failed.state).toBe("failed");
    expect(failed.exitCode).toBe(2);
  });

  it("a run that cannot start is invalid or failed", async () => {
    const { connect, processes } = await setUp();
    const session = await connect();
    processes.rootOf = () => undefined;
    const relative = (await define(session, "web", { folder: "web" })).process.id;
    // A relative folder without a root folder.
    expect((await refused(session.call(M.ProcessStart, { projectId: P, processId: relative }))).code).toBe("invalid_params");
    const absolute = (await define(session, "api", { folder: "/srv/api" })).process.id;
    expect((await start(session, absolute)).process.workingDirectory).toBe("/srv/api");

    processes.launchFails = () => true;
    const broken = (await define(session, "broken", { folder: "~/nope" })).process.id;
    expect((await refused(session.call(M.ProcessStart, { projectId: P, processId: broken }))).code).toBe("unavailable");
    const failed = processes.process(broken);
    expect(failed?.state).toBe("failed");
    expect(failed?.exitCode).toBe(-1);
  });

  it("a process's terminal gives its screen, echoes what is typed and closes when the run ends", async () => {
    const { connect, processes } = await setUp();
    const session = await connect();
    const id = (await define(session, "web", { url: "http://localhost:4200" })).process.id;
    // A process that never ran has no terminal.
    expect((await refused(session.call(M.TerminalSubscribe, { sessionId: id, slot: PROCESS_SLOT, cols: 100, rows: 30 }))).code).toBe("not_found");
    expect((await refused(session.call(M.TerminalSubscribe, { sessionId: id, slot: "agent" }))).code).toBe("not_found");
    await start(session, id);

    const subscribed = await subscribe(session, id);
    const screen = decoder.decode(subscribed.buffer);
    // 256 colours.
    expect(screen).toContain("\u001b[38;5;208mready");
    expect(screen).toContain("http://localhost:4200");
    // It drives: nobody did.
    expect([subscribed.cols, subscribed.rows]).toEqual([100, 30]);
    expect(subscribed.driverClientId).toBeDefined();
    expect((await session.next("terminal.driver")).driverClientId).toBe(subscribed.driverClientId);

    await session.send({ type: "terminal.in", sessionId: id, slot: PROCESS_SLOT, data: new TextEncoder().encode("ls\r") });
    // The PTY echoes, Enter as a new line.
    await session.until(() => output(session) === "ls\r\n");
    processes.print(id, "compiled\r\n");
    await session.until(() => output(session) === "ls\r\ncompiled\r\n");

    await session.ok(M.ProcessStop, { projectId: P, processId: id });
    const closed = await session.next("terminal.closed");
    expect(output(session)).toContain("^C");
    expect(closed.reason).toBe("exited");

    const late = await subscribe(session, id);
    // The last run's screen, then closed.
    expect(decoder.decode(late.buffer).endsWith("^C\r\n")).toBe(true);
    expect((await session.next("terminal.closed")).reason).toBe("exited");

    await start(session, id);
    const next = decoder.decode((await subscribe(session, id)).buffer);
    // A new run continues the last one's screen.
    expect(next.startsWith(screen)).toBe(true);
    expect(next).toContain("── Restarted");
  });

  it("the driver is whoever asks or types, and the others are told", async () => {
    const { connect, processes } = await setUp();
    const a = await connect();
    const b = await connect();
    const id = (await define(a, "web")).process.id;
    await start(a, id);

    const driving = await subscribe(a, id, 120, 40);
    const aId = driving.driverClientId;
    expect((await a.next("terminal.driver")).driverClientId).toBe(aId);
    // Not subscribed.
    expect((await refused(b.call(M.TerminalDrive, { sessionId: id, slot: PROCESS_SLOT, cols: 50, rows: 20 }))).code).toBe("conflict");

    const watching = await subscribe(b, id, 50, 20);
    // Someone drives already, at the driver's size.
    expect(watching.driverClientId).toBe(aId);
    expect([watching.cols, watching.rows]).toEqual([120, 40]);
    expect((await b.next("terminal.driver")).driverClientId).toBe(aId);

    await b.ok(M.TerminalResize, { sessionId: id, slot: PROCESS_SLOT, cols: 60, rows: 20 });
    await b.send({ type: "terminal.in", sessionId: id, slot: PROCESS_SLOT, data: new TextEncoder().encode("q") });
    const taken = await a.next("terminal.driver");
    // Typing makes it the driver, at its remembered size.
    expect(taken.driverClientId).not.toBe(aId);
    expect([taken.cols, taken.rows]).toEqual([60, 20]);
    const bId = taken.driverClientId;
    expect((await b.next("terminal.driver")).driverClientId).toBe(bId);

    await a.ok(M.TerminalDrive, { sessionId: id, slot: PROCESS_SLOT, cols: 90, rows: 30 });
    const back = await b.next("terminal.driver");
    expect([back.driverClientId, back.cols]).toEqual([aId, 90]);

    await a.ok(M.TerminalUnsubscribe, { sessionId: id, slot: PROCESS_SLOT });
    // The driver left: the engine sets the size.
    expect((await b.next("terminal.driver")).driverClientId).toBeUndefined();
    const before = output(a);
    processes.print(id, "solo b\r\n");
    await b.until(() => output(b).endsWith("solo b\r\n"));
    await settle();
    // `a` unsubscribed gets nothing.
    expect(output(a)).toBe(before);
  });

  // --- Beyond Android -------------------------------------------------------------------------------

  it("process output is the last run's screen as plain text, its last lines", async () => {
    const { connect, processes } = await setUp();
    const session = await connect();
    const id = (await define(session, "web", { command: "npm run dev", url: "http://localhost:4200" })).process.id;
    // A process that never ran has no output.
    expect((await session.ok(M.ProcessOutput, { projectId: P, processId: id })).lines).toEqual([]);
    await start(session, id);
    processes.print(id, "building 10%\rbuilding 100%\r\nlisto-e3");
    const all = await session.ok(M.ProcessOutput, { projectId: P, processId: id });
    // Escapes dropped, a carriage return overwrites, the line still being written last.
    expect(all.lines).toEqual(["$ npm run dev", "✓ web ready on http://localhost:4200", "waiting for changes…", "building 100%", "listo-e3"]);
    expect(all.process.state).toBe("running");
    expect((await session.ok(M.ProcessOutput, { projectId: P, processId: id, lines: 2 })).lines).toEqual(["building 100%", "listo-e3"]);
    // Out of range: the nearest.
    expect((await session.ok(M.ProcessOutput, { projectId: P, processId: id, lines: 0 })).lines).toEqual(["listo-e3"]);
    expect((await refused(session.call(M.ProcessOutput, { projectId: P, processId: UNKNOWN }))).code).toBe("not_found");
    expect(plainLines("\u001b]0;title\u0007a\r\n\r\nb\r\n")).toEqual(["a", "", "b"]);
  });

  it("a seeded process that ran has its terminal, ended unless it runs, and another client's changes are told", async () => {
    const { connect, processes } = await setUp();
    const session = await connect();
    processes.seed([fakeProcess("a", P, "web", "npm run dev", { state: "stopped", rev: 7 }), fakeProcess("b", P, "tests", "npm test", { state: "running" })]);
    expect(processes.terminal("a")?.ended).toBe(true);
    expect(processes.terminal("b")?.ended).toBe(false);
    expect(processes.screen("b")).toContain("$ npm test");

    // The revs go on from the seeded ones.
    const changed = processes.upsert({ ...processes.process("a")!, name: "Web" });
    expect(changed.rev).toBe(8);
    expect((await session.next("process.upsert")).process).toEqual(changed);
    processes.remove("b");
    expect(await session.next("process.removed")).toEqual({ type: "process.removed", projectId: P, processId: "b" });
    expect(processes.all().map((item) => item.id)).toEqual(["a"]);
  });

  it("on the window tests' fake host, the processes answer its calls and their events keep the app's list", async () => {
    const host = new FakeHost("engine-1");
    const r = await storeRig(host);
    const processes = installProcesses(host, r.link, new FakeProcesses());
    processes.seed([fakeProcess("a", P, "web", "npm run dev")]);
    const scope = ProcessScopeRef.of(P);
    await r.dispatcher.loadList("engine-1", processLists, scope);
    const held = () => r.store.state.value.heldList(processLists, scope)?.processes.map((item) => [item.name, item.state]);
    expect(held()).toEqual([["web", "idle"]]);

    const started = await r.dispatcher.request("engine-1", M.ProcessStart, { projectId: P, processId: "a" });
    expect(started.kind).toBe("done");
    await settle();
    expect(held()).toEqual([["web", "running"]]);

    const sent: Message[] = [];
    processes.emitTo((message) => sent.push(message));
    processes.remove("a");
    expect(sent.map((message) => message.type)).toEqual(["process.upsert", "process.upsert", "process.removed"]);
  });
});
