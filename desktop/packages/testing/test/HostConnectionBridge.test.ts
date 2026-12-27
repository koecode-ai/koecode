import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  type ClientDescription,
  EngineConnections,
  EngineRegistry,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  type SessionEvent,
  TransportDialer,
  reconnectPolicy,
  watchChats,
} from "@koe/koewire-client";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { BridgeTransport, WsEngineServer, bridgeBinary } from "../src/bridge/index";
import { FakeEngine, KoeWire } from "../src/index";

/*
 * The KoeWire client (`HostConnection`, `KoeWireSession`, `SessionContinuity`) over the real Rust core: the own
 * engine is a fake engine behind a real WebSocket on a local socket or pipe, reached through `koe-conn-bridge`.
 */

const CLIENT: ClientDescription = { deviceName: "Vitest", appVersion: "0.0.0" };
let dir: string;
let binary: string;
let bridge: BridgeTransport | undefined;
let server: WsEngineServer | undefined;
let connections: EngineConnections | undefined;

beforeAll(() => {
  binary = bridgeBinary();
  dir = mkdtempSync(join(tmpdir(), "koe-hc-"));
}, 600_000);

afterEach(async () => {
  connections?.stop();
  await bridge?.stop();
  await server?.close();
});

afterAll(() => {
  rmSync(dir, { recursive: true, force: true });
});

describe("HostConnection over the Rust core (koe-conn-bridge)", () => {
  it("connects the own engine as the desktop app, and after the engine stops it reconnects and resyncs without holes", async () => {
    const engine = new FakeEngine({ name: "behind-rust", sessions: [KoeWire.session()], bootId: "boot-1" });
    const path = join(dir, "own.sock");
    server = await WsEngineServer.listenLocal(path, engine);
    bridge = BridgeTransport.start({ binary, deviceName: "Vitest" });
    const registry = await EngineRegistry.load(new InMemoryEngineStore());
    // Several engines at once: these tests are about an account with Pro.
    registry.allowSeveral(true);
    registry.setOwnSocket(server.path);
    connections = EngineConnections.create({
      registry,
      dialer: new TransportDialer(bridge),
      client: () => CLIENT,
      policy: reconnectPolicy({ initialDelayMs: 50, maxDelayMs: 200 }),
    });
    const events: SessionEvent[] = [];
    connections.start();
    const own = connections.get(OWN_ENGINE_ID)!;
    own.onOpened((session) => {
      void (async () => {
        for await (const event of session.events) events.push(event);
      })();
    });

    const first = await own.state.first((state) => state.kind === "connected");
    expect(first).toMatchObject({ kind: "connected", transport: "unix", info: { engine: { engineName: "behind-rust" } } });
    expect(engine.connection.headers["koe-client"]).toBe("desktop_app");
    expect(engine.connection.hello?.client).toMatchObject({ kind: "desktop_app", deviceName: "Vitest" });
    await watchChats(own.session.value!, { sessionIds: [KoeWire.S1] });

    engine.upsertSession(KoeWire.session({ rev: 2, name: "one" }));
    await until(() => own.continuity.lastSeq === 1);

    // The engine stops: its connection drops; what happens meanwhile is replayed when it is back.
    engine.stop();
    await own.state.first((state) => state.kind === "unreachable");
    engine.upsertSession(KoeWire.session({ rev: 3, name: "two" }));
    engine.upsertSession(KoeWire.session({ rev: 4, name: "three" }));
    engine.start();
    await own.state.first((state) => state.kind === "connected");
    await until(() => events.some((e) => e.kind === "resynced"));

    expect(events.flatMap((e) => (e.kind === "event" ? [e.seq] : []))).toEqual([1, 2, 3]);
    expect(events.at(-1)).toEqual({ kind: "resynced", lastSeq: 3, replayed: 2, gap: false });
    expect(own.continuity.position).toEqual({ seq: 3, bootId: "boot-1" });
    expect(engine.connection.watch, "the new session watches the same chats again").toEqual({ sessionIds: [KoeWire.S1] });
    expect(engine.connection.receivedTypes.slice(0, 2)).toEqual(["hello", "resync"]);
    expect(registry.own.engineId).toBe(engine.engine.engineId);
  }, 30_000);
});

async function until(check: () => boolean, timeoutMs = 5_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (!check()) {
    if (Date.now() > deadline) throw new Error("timed out");
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}
