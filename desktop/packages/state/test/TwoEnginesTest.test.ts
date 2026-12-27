/*
 * The whole client over two fake engines at once: the registry, a `HostConnection` per
 * engine, `ClientStore.following` and the dispatcher, with the own engine on its socket and a paired one
 * over TCP. Stopping one only changes its part; when it comes back its sessions are recovered with what
 * happened meanwhile. The same story against real engines is `packages/testing/real/twoEngines.real.test.ts`.
 */
import { EngineConnections, EngineRegistry, HostConnection, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { FakeEngine, FramePipe, KoeWire } from "@koe/testing";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ClientDispatcher, ClientStore, sessionRef } from "../src/index";

const SOCKET = "/tmp/koe-own.sock";
const PIN = "ab".repeat(32);
const REMOTE = "engine-b";

function setUp() {
  const pipe = new FramePipe();
  const own = new FakeEngine({ name: "este-equipo", sessions: [KoeWire.session({ id: KoeWire.S1, name: "own-1" })], projects: [KoeWire.project()] });
  const remote = new FakeEngine({ name: "portatil", engineId: REMOTE, sessions: [KoeWire.session({ id: KoeWire.S2, name: "remote-1" })], projects: [KoeWire.project()] });
  pipe.listen(`unix:${SOCKET}`, own);
  pipe.listen("tcp:lan:8765", remote, { spkiSha256: PIN });
  const registry = new EngineRegistry(new InMemoryEngineStore());
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(SOCKET);
  const dialer = new TransportDialer(pipe);
  const connections = new EngineConnections(
    registry,
    (engine) =>
      new HostConnection({
        engineId: engine.id,
        registry,
        dialer,
        client: () => ({ deviceName: "dev-laptop", appVersion: "0.1.0" }),
        clock: () => Date.now(),
      }),
  );
  const client = ClientStore.following(connections, registry);
  const dispatcher = new ClientDispatcher(client);
  connections.start();
  const settle = async (ms = 0): Promise<void> => {
    await vi.advanceTimersByTimeAsync(ms);
    await pipe.settle();
  };
  const pair = (): void => {
    registry.upsert({ id: REMOTE, name: "Portátil", hosts: ["lan"], port: 8765, spkiPin: PIN, addedAt: 1 });
  };
  return { own, remote, registry, connections, client, dispatcher, settle, pair };
}

const names = (client: ClientStore, engineId: string): string[] =>
  [...(client.state.value.engine(engineId)?.state.sessions.values() ?? [])].map((session) => session.name).sort();

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("TwoEnginesTest", () => {
  it("the own engine goes first and a paired one joins the list with its own sessions", async () => {
    const f = setUp();
    await f.settle();
    expect(f.client.state.value.engines.map((engine) => [engine.engineId, engine.kind, engine.status])).toEqual([[OWN_ENGINE_ID, "own", "connected"]]);
    expect(names(f.client, OWN_ENGINE_ID)).toEqual(["own-1"]);

    f.pair();
    await f.settle();
    expect(f.client.state.value.engines.map((engine) => [engine.engineId, engine.name, engine.kind, engine.status])).toEqual([
      // Each one by the name it gave when it connected (the registry keeps it).
      [OWN_ENGINE_ID, "este-equipo", "own", "connected"],
      [REMOTE, "portatil", "remote", "connected"],
    ]);
    expect(names(f.client, REMOTE)).toEqual(["remote-1"]);
    expect(f.client.state.value.engine(OWN_ENGINE_ID)?.host).toMatchObject({ kind: "connected", transport: "unix" });
    expect(f.client.state.value.engine(REMOTE)?.host).toMatchObject({ kind: "connected", transport: "tcp" });

    // Unpaired: its group goes, the own engine stays as it was.
    const ownView = f.client.state.value.engine(OWN_ENGINE_ID);
    f.registry.remove(REMOTE);
    await f.settle();
    expect(f.client.state.value.engines.map((engine) => engine.engineId)).toEqual([OWN_ENGINE_ID]);
    expect(f.client.state.value.engine(OWN_ENGINE_ID)?.state).toBe(ownView?.state);
  });

  it("an engine is forgotten when its pairing goes or is replaced, never when it is hidden or loses its connection", async () => {
    const f = setUp();
    f.pair();
    await f.settle();
    const forgotten: string[] = [];
    f.client.forgotten.subscribe((engineId) => forgotten.push(engineId));

    f.remote.stop();
    await f.settle();
    f.registry.setOwnSocket(null);
    await f.registry.rename(REMOTE, "Otro nombre");
    await f.settle();
    f.registry.allowSeveral(false);
    await f.settle();
    expect(f.client.store(REMOTE)).toBeUndefined();
    f.registry.allowSeveral(true);
    await f.settle();
    expect(f.client.store(REMOTE)).toBeDefined();
    expect(forgotten).toEqual([]);

    // Paired again with the same certificate it is the same engine; with another one it is not.
    f.pair();
    await f.settle();
    expect(forgotten).toEqual([]);
    await f.registry.upsert({ id: REMOTE, name: "Portátil", hosts: ["lan"], port: 8765, spkiPin: "cd".repeat(32), addedAt: 2 });
    await f.settle();
    expect(forgotten).toEqual([REMOTE]);

    // Removed while it is hidden.
    f.registry.allowSeveral(false);
    await f.registry.remove(REMOTE);
    await f.settle();
    expect(forgotten).toEqual([REMOTE, REMOTE]);
    f.client.close();
    expect(forgotten).toHaveLength(2);
  });

  it("an engine that stops only changes its part and recovers what happened meanwhile when it comes back", async () => {
    const f = setUp();
    f.pair();
    await f.settle();
    const ownState = f.client.state.value.engine(OWN_ENGINE_ID)?.state;

    f.remote.stop();
    await f.settle();
    const down = f.client.state.value;
    expect(down.engine(REMOTE)?.isConnected).toBe(false);
    expect(down.engine(REMOTE)?.state.sessionsCurrent).toBe(false);
    // Its sessions stay, shown with its status; the own engine did not change at all.
    expect(names(f.client, REMOTE)).toEqual(["remote-1"]);
    expect(down.engine(OWN_ENGINE_ID)?.state).toBe(ownState);
    expect(down.engine(OWN_ENGINE_ID)?.status).toBe("connected");
    expect(await f.dispatcher.openChat(sessionRef(REMOTE, KoeWire.S2))).toEqual({ kind: "not_connected" });

    // The own engine goes on meanwhile.
    f.own.upsertSession(KoeWire.session({ id: KoeWire.S1, name: "own-1", rev: 2, activity: "working" }));
    await f.settle();
    expect(f.client.state.value.session(sessionRef(OWN_ENGINE_ID, KoeWire.S1))?.activity).toBe("working");

    // And so does the stopped one, unseen: a new session and a change.
    f.remote.start();
    f.remote.upsertSession(KoeWire.session({ id: "s-new", name: "remote-2", sortOrder: 1 }));
    f.remote.upsertSession(KoeWire.session({ id: KoeWire.S2, name: "remote-1 renamed", rev: 2 }));
    await f.settle(60_000);
    expect(f.client.state.value.engine(REMOTE)?.status).toBe("connected");
    expect(names(f.client, REMOTE)).toEqual(["remote-1 renamed", "remote-2"]);
    expect(f.client.state.value.engine(REMOTE)?.state.sessionsCurrent).toBe(true);
    expect(await f.dispatcher.openChat(sessionRef(REMOTE, KoeWire.S2))).toEqual({ kind: "done", value: undefined });
  });

  it("an engine that restarts is loaded again whole and its open chat is filled", async () => {
    const f = setUp();
    f.pair();
    await f.settle();
    const ref = sessionRef(REMOTE, KoeWire.S2);
    f.remote.upsertChat(KoeWire.assistantItem("a-1", 100, "antes", { sessionId: KoeWire.S2 }));
    await f.settle();
    expect((await f.dispatcher.openChat(ref)).kind).toBe("done");
    expect(f.client.state.value.chat(ref).entries.map((entry) => entry.id)).toEqual(["a-1"]);

    f.remote.stop();
    await f.settle();
    f.remote.restart();
    f.remote.removeSession("never-there");
    f.remote.upsertChat(KoeWire.assistantItem("a-2", 200, "después", { sessionId: KoeWire.S2 }));
    f.remote.upsertSession(KoeWire.session({ id: "s-after", name: "after", sortOrder: 1 }));
    await f.settle(60_000);
    expect(f.client.state.value.engine(REMOTE)?.status).toBe("connected");
    expect(names(f.client, REMOTE)).toEqual(["after", "remote-1"]);
    expect(f.client.state.value.chat(ref).entries.map((entry) => entry.id)).toEqual(["a-1", "a-2"]);
  });
});
