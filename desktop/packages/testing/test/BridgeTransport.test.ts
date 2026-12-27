import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { BridgeTransport, WsEngineServer, bridgeBinary } from "../src/bridge/index";
import { FakeEngine, KoeWire } from "../src/index";
import { TestClient } from "./support";

/*
 * The Node transport over the real Rust core: `koe-conn-bridge` (built here with cargo when it is not up
 * to date) against fake engines behind real WebSockets on local sockets or pipes.
 */

const M = RpcMethods;
let dir: string;
let binary: string;
let bridge: BridgeTransport;
const servers: WsEngineServer[] = [];

beforeAll(() => {
  binary = bridgeBinary();
  dir = mkdtempSync(join(tmpdir(), "koe-bt-"));
}, 600_000);

afterEach(async () => {
  await bridge?.stop();
  for (const server of servers.splice(0)) await server.close();
});

afterAll(() => {
  rmSync(dir, { recursive: true, force: true });
});

let sockets = 0;

async function serve(engine: FakeEngine) {
  const path = join(dir, `e${++sockets}.sock`);
  const server = await WsEngineServer.listenLocal(path, engine);
  servers.push(server);
  return { kind: "unix", path: server.path } as const;
}

describe("BridgeTransport (koe-conn-bridge)", () => {
  it("carries a KoeWire conversation through the Rust core, with the upgrade's headers", async () => {
    const engine = new FakeEngine({ name: "behind-rust", sessions: [KoeWire.session()], bootId: "boot-1" });
    const target = await serve(engine);
    bridge = BridgeTransport.start({ binary, deviceName: "Vitest" });
    const client = new TestClient(bridge, "own");

    await client.open(target, { "X-Koe-Test": "desktop" });
    const welcome = await client.hello();
    const sessions = await client.ok(M.SessionList, {});
    engine.upsertSession(KoeWire.session({ rev: 2, name: "renamed" }));
    const upsert = await client.next("session.upsert");

    expect(client.events[0]).toEqual({ type: "opened", transport: "unix" });
    expect(welcome).toMatchObject({ engine: { engineName: "behind-rust" }, bootId: "boot-1" });
    expect(sessions.sessions).toEqual([KoeWire.session()]);
    expect(upsert.session.name).toBe("renamed");
    expect(engine.connection.headers["x-koe-test"]).toBe("desktop");
    expect(engine.connection.socket.transport).toBe("unix");
    expect(client.log).toEqual(["opened", "auth_status", "welcome", "rpc_result", "session.upsert"]);
  });

  it("tells the engine's close with its code, after the frames that came before", async () => {
    const engine = new FakeEngine();
    const target = await serve(engine);
    bridge = BridgeTransport.start({ binary });
    const client = new TestClient(bridge, "own");
    await client.open(target);
    await client.hello();

    engine.upsertSession(KoeWire.session());
    engine.closeConnections("slow_consumer");
    const closed = await client.untilClosed();

    expect(closed.reason).toEqual({ kind: "engine_closed", code: 1000, reason: "slow_consumer" });
    expect(client.log).toEqual(["opened", "auth_status", "welcome", "session.upsert", "close", "closed:engine_closed"]);
    await expect(client.send({ type: "resync", lastSeq: 0 })).rejects.toMatchObject({ kind: "not_open" });
  });

  it("says unreachable when nothing listens, and io when the engine vanishes", async () => {
    const engine = new FakeEngine();
    const target = await serve(engine);
    bridge = BridgeTransport.start({ binary });
    const nobody = new TestClient(bridge, "nobody");
    const client = new TestClient(bridge, "own");

    await nobody.open({ kind: "unix", path: join(dir, "missing.sock") });
    expect((await nobody.untilClosed()).reason.kind).toBe("unreachable");
    expect(nobody.log).toEqual(["closed:unreachable"]);

    await client.open(target);
    await client.hello();
    engine.dropConnections();
    expect((await client.untilClosed()).reason.kind).toBe("io");
  });

  it("closes when asked: closed requested before the answer, and the engine hears it", async () => {
    const engine = new FakeEngine();
    const target = await serve(engine);
    bridge = BridgeTransport.start({ binary });
    const client = new TestClient(bridge, "own");
    await client.open(target);
    await client.hello();

    expect(await bridge.close("own")).toBe(true);
    expect(client.closed?.reason).toEqual({ kind: "requested" });
    expect(await bridge.close("own")).toBe(false);
    await expect.poll(() => engine.openConnections.length).toBe(0);
  });

  it("opening an engine id again closes its previous connection first", async () => {
    const engine = new FakeEngine();
    const target = await serve(engine);
    bridge = BridgeTransport.start({ binary });
    const first = new TestClient(bridge, "own");
    const second = new TestClient(bridge, "own");
    await first.open(target);
    await first.hello();

    await second.open(target);
    await second.hello();
    engine.upsertSession(KoeWire.session());
    await second.next("session.upsert");

    expect(first.log).toEqual(["opened", "auth_status", "welcome", "closed:requested"]);
    expect(second.log).toEqual(["opened", "auth_status", "welcome", "session.upsert"]);
  });

  it("carries two engines at once: stopping one leaves the other", async () => {
    const a = new FakeEngine({ name: "a", sessions: [KoeWire.session()] });
    const b = new FakeEngine({ name: "b", sessions: [KoeWire.session({ id: KoeWire.S2, name: "web" })] });
    const targetA = await serve(a);
    const targetB = await serve(b);
    bridge = BridgeTransport.start({ binary });
    const clientA = new TestClient(bridge, "own");
    const clientB = new TestClient(bridge, b.engine.engineId);
    await clientA.open(targetA);
    await clientB.open(targetB);
    expect((await clientA.hello()).engine.engineName).toBe("a");
    expect((await clientB.hello()).engine.engineName).toBe("b");

    b.stop();
    await clientB.untilClosed();
    a.upsertSession(KoeWire.session({ rev: 2 }));
    await clientA.next("session.upsert");

    expect(clientA.closed).toBeUndefined();
    expect((await clientA.ok(M.SessionList, {})).sessions.map((s) => s.id)).toEqual([KoeWire.S1]);
    expect(clientB.seqs).toEqual([]);
  });

  it("answers the commands' errors with their kind, and the client's pin", async () => {
    const engine = new FakeEngine();
    const target = await serve(engine);
    bridge = BridgeTransport.start({ binary });
    const client = new TestClient(bridge, "own");
    await client.open(target);
    await client.hello();

    await expect(bridge.peerCertificates("own")).rejects.toMatchObject({ kind: "not_tcp" });
    await expect(bridge.peerCertificates("nobody")).rejects.toMatchObject({ kind: "not_open" });
    await expect(bridge.open("bad", { kind: "candidate", engineId: "test", route: { kind: "direct", host: "127.0.0.1", port: 1 }, spkiSha256: "not a pin" }, { onEvent: () => {} })).rejects.toMatchObject({
      name: "TransportError",
      kind: "invalid_target",
    });
    expect(await bridge.clientIdentitySpki()).toMatch(/^[0-9a-f]{64}$/);
  });

  it("ends every connection and every call when the bridge stops", async () => {
    const engine = new FakeEngine();
    const target = await serve(engine);
    bridge = BridgeTransport.start({ binary });
    const client = new TestClient(bridge, "own");
    await client.open(target);
    await client.hello();

    await bridge.stop();

    expect((await client.untilClosed()).reason.kind).toMatch(/^(io|requested)$/);
    await expect(bridge.clientIdentitySpki()).rejects.toMatchObject({ kind: "transport" });
    await expect.poll(() => engine.openConnections.length).toBe(0);
  });
});
