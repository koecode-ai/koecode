import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, hostOs } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { ProcessCalls, ProcessDraft, ProcessScopeRef, TerminalController, type TerminalSystem, processLists, projectFeature, terminalsOf } from "../src/index";
import { HeadlessEmulator } from "../src/testing/index";

/*
 * The project's processes against a real engine: the app defines a process
 * `echo listo-e3; sleep 30` and starts it with the code the processes' editor and menu run (`ProcessDraft`,
 * `ProcessCalls`, through the Rust core by koe-conn-bridge and the app's connections and store). Its terminal, opened as
 * the panel opens it (`TerminalController` on slot `process`, xterm.js's headless parser as the screen), shows
 * `listo-e3`; a second client (its own core and connection) sees it `running` in `process.list`; «Parar» leaves it
 * `stopped` in the app's held list, which only the engine's `process.upsert` changes.
 */

const composition = composeApp([coreFeature, projectFeature]);
/** Long enough for a process's shell to start and print on a loaded machine. */
const PROCESS_MS = 20_000;

const system: TerminalSystem = { copy: async () => {}, paste: async () => "", images: async () => [], open: async () => {} };

let engines: RealEngines | undefined;
let A: RealEngine;
const apps: App[] = [];
let projectId: string;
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

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  const folder = join(engines.root, "projects", "processes-e3");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "processes-e3", folder);
  const session = await A.clientJson<{ id: string; project_id: string }>("session", "create", "processes-e3", "--name", "processes-e3");
  projectId = session.project_id;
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

describe("a project's process against a real engine, seen from a second client", () => {
  it("echo listo-e3 shows in its terminal; another client sees it running; «Parar» leaves it stopped by process.upsert", async () => {
    const app = await connect("Vitest (E-3 processes, app)");
    await within(30_000, "the app connected", () => app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    expect(app.dispatcher.canCall(OWN_ENGINE_ID, RpcMethods.ProcessList)).toBe(true);
    const scope = ProcessScopeRef.of(projectId);
    const held = () => app.client.state.value.held(OWN_ENGINE_ID, processLists, scope);
    expect((await app.dispatcher.loadList(OWN_ENGINE_ID, processLists, scope)).kind).toBe("done");
    expect(held()?.processes).toEqual([]);

    // The editor's path: checked as the Mac does, then `process.define`; the process arrives by `process.upsert`.
    const calls = new ProcessCalls({ client: app.client, dispatcher: app.dispatcher, canCall: (engineId, method) => app.client.canCall(engineId, method), navigate: () => false }, OWN_ENGINE_ID, projectId);
    const draft = ProcessDraft.create().with({ name: "listo", command: "echo listo-e3; sleep 30" });
    expect(draft.validate(held()!.processes)).toBeNull();
    expect((await calls.define(draft)).kind).toBe("done");
    await within(10_000, "the defined process in the app's list", () => held()?.get(draft.id)?.state === "idle");

    // The menu's «Arrancar», then its terminal as the panel opens it.
    expect((await calls.act("start", draft.id)).kind).toBe("done");
    await within(10_000, "running in the app's list", () => held()?.get(draft.id)?.state === "running");
    const emulator = new HeadlessEmulator({ cols: 100, rows: 30 });
    const controller = new TerminalController({
      terminals: terminalsOf(app.client),
      engineId: OWN_ENGINE_ID,
      terminalKey: { sessionId: draft.id, slot: "process" },
      emulator,
      system,
      keyboard: "pc",
      logger: (event, fields) => void log.push(`${new Date().toISOString()} [view] ${event} ${JSON.stringify(fields ?? {})}`),
    });
    onTestFailed(() => {
      console.log(`--- app log ---\n${log.join("\n")}\n--- app screen ---\n${emulator.text()}`);
    });
    controller.start();
    await within(PROCESS_MS, "listo-e3 on the process's terminal", () => emulator.lines().some((line) => line.includes("listo-e3")));
    expect(["live", "loading"]).toContain(controller.state.value.phase);

    // Another client (the iPhone's role here) sees it running.
    const other = await connect("Vitest (E-3 processes, second client)");
    await within(30_000, "the second client connected", () => other.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    const listed = await other.dispatcher.request(OWN_ENGINE_ID, RpcMethods.ProcessList, { projectId });
    expect(listed.kind).toBe("done");
    const seen = listed.kind === "done" ? listed.value.processes.find((process) => process.id === draft.id) : undefined;
    expect(seen).toMatchObject({ name: "listo", command: "echo listo-e3; sleep 30", state: "running" });

    // «Parar»: the call's answer is not what changes the list; the engine's `process.upsert` is.
    const revBefore = held()!.get(draft.id)!.rev;
    expect((await calls.act("stop", draft.id)).kind).toBe("done");
    await within(15_000, "stopped in the app's list", () => held()?.get(draft.id)?.state === "stopped");
    expect(held()!.get(draft.id)!.rev).toBeGreaterThan(revBefore);
    // Its terminal ended: the last screen stays.
    await within(10_000, "the process's terminal closed", () => controller.state.value.phase === "closed");
    expect(emulator.lines().some((line) => line.includes("listo-e3"))).toBe(true);

    controller.dispose();
    emulator.dispose();
  });
});
