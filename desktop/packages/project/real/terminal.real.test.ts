import { existsSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, PairingCoordinator, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, type SessionRef, hostOs, phase } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { TerminalController, type TerminalFeed, type TerminalSystem, projectFeature, terminalsOf } from "../src/index";
import { HeadlessEmulator } from "../src/testing/index";

/*
 * A session's shell on two clients, against a real engine: the app opens it with the
 * code the Shell tab runs (the Rust core through koe-conn-bridge, the app's connections and store, this package's
 * `Terminals` and `TerminalController`, with xterm.js's headless parser as the screen), types `echo hola-e3⏎`,
 * then a second client (a paired device with its own identity) subscribes with `drive`. The app's
 * relayout is then only a `terminal.resize`, which leaves the PTY at the second client's size; typing in the app
 * takes the driving back, at the app's size. The PTY's size is read with `stty size` in the shell itself.
 */

const composition = composeApp([coreFeature, projectFeature]);
const SHELL = "shell";
/** Long enough for a login shell to start and answer on a loaded machine. */
const SHELL_MS = 20_000;

const system: TerminalSystem = { copy: async () => {}, paste: async () => "", images: async () => [], open: async () => {} };

let engines: RealEngines | undefined;
let A: RealEngine;
const apps: App[] = [];
let ref: SessionRef;
const log: string[] = [];

interface WireSession {
  readonly id: string;
}

/** One client of the engine, as the app wires it (app/src/boot.ts): its own Rust core, connection and store. */
interface App {
  engineId: string;
  readonly bridge: BridgeTransport;
  readonly connections: EngineConnections;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
}

async function connect(name: string, paired = false): Promise<App> {
  const bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName: name });
  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} [${name}] ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  const dialer = new TransportDialer(bridge);
  const describeClient = () => composition.protocol.describe({ deviceName: name, appVersion: "0.0.0" });
  // Two local desktop connections share a terminal identity. Only another device can take it away.
  let engineId: string = OWN_ENGINE_ID;
  if (paired) {
    registry.allowSeveral(true);
    const pairing = new PairingCoordinator({ registry, dialer, client: describeClient, logger });
    engineId = (await pairing.pair((await A.pair()).link)).id;
  } else {
    registry.setOwnSocket(A.socket);
  }
  const connections = EngineConnections.create({
    registry,
    dialer,
    client: describeClient,
    deviceRpc: composition.protocol.deviceRpc.answer,
    logger,
  });
  const client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  const app = { engineId, bridge, connections, client, dispatcher: new ClientDispatcher(client, { logger }) };
  apps.push(app);
  connections.start();
  return app;
}

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  // A login shell in a HOME with no startup file may ask to make one (zsh's new-user menu): an empty one each.
  for (const file of [".zshrc", ".bashrc", ".bash_profile", ".zprofile"]) {
    const path = join(A.home, file);
    if (!existsSync(path)) writeFileSync(path, "");
  }
  const folder = join(engines.root, "projects", "shell-e3");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "shell-e3", folder);
  const session = await A.clientJson<WireSession>("session", "create", "shell-e3", "--name", "terminal-e3");
  ref = { engineId: OWN_ENGINE_ID, sessionId: session.id };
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

function showLogOnFailure(extra: () => string = () => ""): void {
  onTestFailed(() => {
    console.log(`--- app log ---\n${log.join("\n")}\n--- ${extra()}`);
  });
}

describe("the shell against a real engine with a second client that drives", () => {
  it("echo hola-e3 shows; the second client's drive makes the app's resize do nothing to the PTY; typing in the app takes the size back", async () => {
    const app = await connect("Vitest (E-3 terminal, app)");
    await within(30_000, "the app connected and the session in its state", () => app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true && app.client.state.value.session(ref) !== undefined);
    // The shell runs in a running session: started if the engine left it stopped.
    const session = app.client.state.value.session(ref)!;
    if (phase(session) === "stopped") expect((await app.dispatcher.start(ref)).kind).toBe("done");

    const emulator = new HeadlessEmulator({ cols: 100, rows: 30 });
    const controller = new TerminalController({
      terminals: terminalsOf(app.client),
      engineId: OWN_ENGINE_ID,
      terminalKey: { sessionId: ref.sessionId, slot: SHELL },
      emulator,
      system,
      keyboard: "pc",
      logger: (event, fields) => void log.push(`${new Date().toISOString()} [view] ${event} ${JSON.stringify(fields ?? {})}`),
    });
    showLogOnFailure(() => `app screen ---\n${emulator.text()}`);
    controller.start();
    await within(SHELL_MS, "the shell live in the app", () => controller.state.value.phase === "live");
    expect(controller.state.value.openElsewhere).toBeUndefined();
    expect(emulator.size).toEqual({ cols: 100, rows: 30 });

    // What the app types reaches the shell, and its output the app's screen.
    emulator.typeText("echo hola-e3\r");
    await within(SHELL_MS, "hola-e3 on the app's screen", () => emulator.lines().includes("hola-e3"));
    emulator.typeText("stty size\r");
    await within(SHELL_MS, "the PTY at the app's size (30 rows, 100 columns)", () => emulator.lines().includes("30 100"));

    // A second client takes the shell: it is open there now, and the app says so instead of showing it.
    const other = await connect("Vitest (E-3 terminal, second client)", true);
    await within(30_000, "the second client connected", () => other.client.state.value.engine(other.engineId)?.isConnected === true);
    const feed: TerminalFeed = terminalsOf(other.client).registry(other.engineId)!.open({ sessionId: ref.sessionId, slot: SHELL }, 60, 20, { take: true });
    let otherOutput = "";
    const decoder = new TextDecoder();
    const reading = (async () => {
      for await (const frame of feed.frames) {
        if (frame.kind === "output") otherOutput += decoder.decode(frame.bytes, { stream: true });
        if (frame.kind === "resubscribed") otherOutput = "";
      }
    })();
    await within(10_000, "the second client drives", () => feed.driver?.isMe === true);
    await within(10_000, "the app sees the shell open on the second client", () => controller.state.value.openElsewhere?.device?.deviceName === "Vitest (E-3 terminal, second client)");
    await within(10_000, "the app's emulator at the driver's size", () => emulator.size.cols === 60 && emulator.size.rows === 20);
    expect(feed.driver).toMatchObject({ cols: 60, rows: 20, isMe: true });

    // The app's view changes size: only `terminal.resize`, which the engine keeps for when the app drives.
    emulator.fits = { cols: 120, rows: 40 };
    controller.relayout();
    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(controller.state.value.openElsewhere).toBeDefined();
    expect(feed.driver).toMatchObject({ cols: 60, rows: 20, isMe: true });
    // The PTY kept the second client's size: its own `stty size` says so (typing keeps it the driver).
    feed.type(new TextEncoder().encode("stty size\r"));
    await within(SHELL_MS, "the PTY at the second client's size (20 rows, 60 columns)", () => otherOutput.includes("20 60"));
    expect(controller.state.value.openElsewhere).toBeDefined();

    // «Abrir aquí» in the app opens it here again, at the app's size.
    controller.take();
    await within(10_000, "the shell open in the app again", () => controller.state.value.openElsewhere === undefined);
    emulator.typeText("stty size\r");
    await within(SHELL_MS, "the PTY at the app's size (40 rows, 120 columns)", () => emulator.lines().includes("40 120"));
    expect(emulator.size).toEqual({ cols: 120, rows: 40 });
    await within(10_000, "the second client sees another driver", () => feed.driver?.isMe === false);
    expect(feed.driver).toMatchObject({ cols: 120, rows: 40, isMe: false });

    feed.close();
    await reading;
    controller.dispose();
    emulator.dispose();
  });
});
