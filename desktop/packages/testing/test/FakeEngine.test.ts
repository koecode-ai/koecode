import { RpcMethods, Unknown, messageType } from "@koecode/koewire";
import { afterEach, describe, expect, it, vi } from "vitest";
import { FakeEngine, FramePipe, NO_ANSWER, KoeWire, KoeWireFixtures, paramsFields } from "../src/index";
import { TestClient } from "./support";

const SOCKET = { kind: "unix", path: "/tmp/koe-fake.sock" } as const;
const M = RpcMethods;
const MESSAGE = "8c7a2c64-4a39-4f55-9d0e-0b6f3a1c2d3e";

/** An engine with a project and two sessions behind a pipe, and a client connected to it. */
async function rig(options: ConstructorParameters<typeof FakeEngine>[0] = {}) {
  const pipe = new FramePipe();
  const engine = new FakeEngine({
    projects: [KoeWire.project()],
    sessions: [KoeWire.session(), KoeWire.session({ id: KoeWire.S2, name: "web" })],
    ...options,
  });
  pipe.listen(SOCKET, engine);
  const connect = async (engineId = "own") => {
    const client = new TestClient(pipe, engineId);
    await client.open(SOCKET);
    return client;
  };
  return { pipe, engine, connect, client: await connect() };
}

afterEach(() => {
  vi.useRealTimers();
});

describe("FakeEngine", () => {
  it("greets: auth_status, then welcome with its capabilities, last_seq and boot_id", async () => {
    const { engine, client } = await rig({ bootId: "boot-1", name: "studio" });
    engine.emit({ type: "session.removed", sessionId: "gone" });

    const status = await client.next("auth_status");
    expect(status).toMatchObject({ authenticated: true, protocolVersion: 5, minProtocolVersion: 5, engine: engine.engine });
    const welcome = await client.hello({ capabilities: ["device_rpc"] });

    expect(welcome).toMatchObject({
      protocolVersion: 5,
      authenticated: true,
      engine: { engineName: "studio" },
      clientId: "c1",
      lastSeq: 1,
      bootId: "boot-1",
    });
    expect(engine.connection.hello?.client.kind).toBe("desktop_app");
    expect(engine.connection.announced("device_rpc")).toBe(true);
    expect(client.log).toEqual(["opened", "auth_status", "welcome"]); // nothing of before the welcome
  });

  it("answers unknown_method for a method nobody serves", async () => {
    const { client } = await rig();
    await client.hello();

    expect(await client.call(M.GitStatus, { sessionId: KoeWire.S1 })).toMatchObject({ kind: "error", error: { code: "unknown_method" } });
    expect((await client.ok(M.ProjectList, {})).projects).toHaveLength(1);
  });

  it("serves session.list and project.list at its as_of_seq, and engine.info", async () => {
    const { engine, client } = await rig({});
    await client.hello();
    engine.upsertSession(KoeWire.session({ rev: 2, name: "renamed" }));

    const sessions = await client.ok(M.SessionList, {});
    const answered = client.frames.map((frame) => frame.message).filter((message) => message.type === "rpc_result").at(-1);
    expect(answered?.asOfSeq).toBe(1);
    expect(sessions.sessions.map((s) => s.name).sort()).toEqual(["renamed", "web"]);
    expect(await client.ok(M.ProjectList, {})).toEqual({ projects: [KoeWire.project()] });
    expect(await client.ok(M.EngineInfo, {})).toEqual({ engine: engine.engine, capabilities: [] });
    expect(engine.calls.map((c) => c.rpc.method)).toEqual(["session.list", "project.list", "engine.info"]);
  });

  it("sends chat.upsert only for the sessions a connection watches", async () => {
    const { engine, client } = await rig();
    await client.hello();

    engine.upsertChat(KoeWire.assistantItem("a1", 1, "before any watch", { sessionId: KoeWire.S2 }));
    await client.ok(M.ChatWatch, { sessionIds: [KoeWire.S1.toUpperCase()] });
    engine.upsertChat(KoeWire.assistantItem("a2", 2, "not watched", { sessionId: KoeWire.S2 }));
    engine.upsertChat(KoeWire.assistantItem("a3", 3, "watched"));
    engine.upsertSession(KoeWire.session({ rev: 2 }));
    await client.next("session.upsert");

    expect(engine.connection.watch).toEqual({ sessionIds: [KoeWire.S1.toUpperCase()] });
    expect(client.seqs).toEqual(["3:chat.upsert", "4:session.upsert"]);
  });

  it("pages chat.history back and forward with the items' ids as cursors", async () => {
    const { engine, client } = await rig();
    await client.hello();
    for (let i = 1; i <= 5; i++) engine.upsertChat(KoeWire.assistantItem(`i${i}`, i, `text ${i}`));
    const ids = (r: { items: readonly { id: string }[] }) => r.items.map((i) => i.id);

    const newest = await client.ok(M.ChatHistory, { sessionId: KoeWire.S1, limit: 2 });
    expect([ids(newest), newest.hasMore, newest.cursor]).toEqual([["i4", "i5"], true, "i4"]);
    const older = await client.ok(M.ChatHistory, { sessionId: KoeWire.S1, limit: 2, before: "i4" });
    expect([ids(older), older.hasMore, older.cursor]).toEqual([["i2", "i3"], true, "i2"]);
    const after = await client.ok(M.ChatHistory, { sessionId: KoeWire.S1, after: "i3" });
    expect([ids(after), after.hasMore, after.cursor]).toEqual([["i4", "i5"], false, "i5"]);
    expect(await client.ok(M.ChatHistory, { sessionId: KoeWire.S2 })).toEqual({ items: [], hasMore: false });
    expect(await client.call(M.ChatHistory, { sessionId: KoeWire.S1, after: "nope" })).toMatchObject({ kind: "error", error: { code: "invalid_params" } });

    engine.history = () => ({ items: [], hasMore: true, cursor: "mine" });
    expect((await client.ok(M.ChatHistory, { sessionId: KoeWire.S1 })).cursor).toBe("mine");
  });

  it("reads a chat.history cursor of an earlier run as a first load, as the engine does", async () => {
    const { engine, connect } = await rig({ bootId: "boot-1" });
    for (let i = 1; i <= 3; i++) engine.upsertChat(KoeWire.assistantItem(`i${i}`, i, `text ${i}`));
    const first = await connect();
    await first.hello();
    const newest = await first.ok(M.ChatHistory, { sessionId: KoeWire.S1, limit: 2 });
    expect(newest.cursor).toBe("i2");

    engine.restart("boot-2");
    engine.upsertChat(KoeWire.assistantItem("i4", 4, "text 4"));
    const second = await connect();
    await second.hello();
    const after = await second.ok(M.ChatHistory, { sessionId: KoeWire.S1, after: "i2", limit: 2 });
    expect([after.items.map((item) => item.id), after.hasMore, after.cursor]).toEqual([["i3", "i4"], true, "i3"]);
    // A cursor of this run pages as before.
    expect((await second.ok(M.ChatHistory, { sessionId: KoeWire.S1, before: "i3" })).items.map((item) => item.id)).toEqual(["i1", "i2"]);
  });

  it("takes session.send once per message_id, however many times it is sent", async () => {
    const { engine, client } = await rig();
    await client.hello();
    await client.ok(M.ChatWatch, { all: true });
    const prompt = { sessionId: KoeWire.S1, messageId: MESSAGE, text: "run the tests" };

    const first = await client.ok(M.SessionSend, prompt);
    const again = await client.ok(M.SessionSend, prompt);

    expect(first).toEqual({ itemId: MESSAGE });
    expect(again).toEqual(first);
    expect(engine.sessionSends).toEqual([prompt, prompt]);
    expect(engine.state.chat.get(KoeWire.S1)).toEqual([KoeWire.userItem(MESSAGE, expect.any(Number) as unknown as number, "run the tests")]);
    expect(client.seqs).toEqual(["1:chat.upsert"]); // one item, told once
  });

  it("replays on resync what the connection missed, in order and with its seq", async () => {
    const { engine, connect, client } = await rig();
    await client.hello();
    engine.upsertSession(KoeWire.session({ rev: 2 }));
    await client.next("session.upsert");
    engine.dropConnections();
    await client.untilClosed();
    engine.upsertSession(KoeWire.session({ rev: 3 }));
    engine.removeSession(KoeWire.S2);

    const back = await connect();
    const welcome = await back.hello();
    engine.upsertSession(KoeWire.session({ rev: 4 })); // live, after the welcome
    await back.send({ type: "resync", lastSeq: 1, bootId: welcome.bootId! });
    const done = await back.next("resync_complete");

    expect(welcome.lastSeq).toBe(3);
    expect(done).toMatchObject({ lastSeq: 4, replayed: 2, gap: false });
    expect(back.seqs).toEqual(["4:session.upsert", "2:session.upsert", "3:session.removed"]);
    expect(engine.connection.resync).toEqual(done);
  });

  it("answers gap when the client's seq is older than its buffer", async () => {
    const { engine, client } = await rig({ eventBufferSize: 2 });
    for (let rev = 2; rev <= 6; rev++) engine.upsertSession(KoeWire.session({ rev }));
    await client.hello();

    await client.send({ type: "resync", lastSeq: 1 });

    expect(await client.next("resync_complete")).toMatchObject({ lastSeq: 5, replayed: 0, gap: true });
    expect(client.seqs).toEqual([]);
  });

  it("answers gap after a restart: another boot_id, seq from 0, the same sessions", async () => {
    const { engine, connect, client } = await rig({ bootId: "boot-1" });
    const first = await client.hello();
    engine.upsertSession(KoeWire.session({ rev: 2 }));
    engine.upsertSession(KoeWire.session({ rev: 3 }));
    await client.next("session.upsert");

    engine.restart("boot-2");
    expect((await client.untilClosed()).reason.kind).toBe("io");
    engine.upsertSession(KoeWire.session({ rev: 4 }));
    engine.upsertSession(KoeWire.session({ rev: 5 }));
    const back = await connect();
    const welcome = await back.hello();
    // The client's last_seq (2) falls inside the new run's seqs: only the boot_id tells.
    await back.send({ type: "resync", lastSeq: 2, bootId: first.bootId! });

    expect(welcome).toMatchObject({ bootId: "boot-2", lastSeq: 2 });
    expect(await back.next("resync_complete")).toMatchObject({ lastSeq: 2, replayed: 0, gap: true });
    expect((await back.ok(M.SessionList, {})).sessions.find((s) => s.id === KoeWire.S1)?.rev).toBe(5);
  });

  it("closes with a code: the close frame first, then the WebSocket", async () => {
    const { engine, client } = await rig();
    await client.hello();

    engine.closeConnections("slow_consumer", "bye");
    const closed = await client.untilClosed();

    expect(client.log).toEqual(["opened", "auth_status", "welcome", "close", "closed:engine_closed"]);
    expect(await client.next("close")).toMatchObject({ code: "slow_consumer", message: "bye" });
    expect(closed.reason).toEqual({ kind: "engine_closed", code: 1000, reason: "slow_consumer" });
    expect(engine.openConnections).toEqual([]);
  });

  it("closes on hello when told, and a client older than KoeWire", async () => {
    const { engine, connect, client } = await rig();
    await client.next("auth_status");
    await client.send({ type: "hello", protocolVersion: 3, minProtocolVersion: 2, client: { kind: "desktop_app", deviceName: "old", appVersion: "0" } });
    expect(await client.next("close")).toMatchObject({ code: "protocol_incompatible" });

    engine.closeOnHello = { code: "revoked", message: "device revoked" };
    const revoked = await connect("b");
    await revoked.next("auth_status");
    await revoked.send({ type: "hello", protocolVersion: 5, minProtocolVersion: 5, client: { kind: "desktop_app", deviceName: "x", appVersion: "0" } });
    expect(await revoked.next("close")).toMatchObject({ code: "revoked", message: "device revoked" });
    expect((await revoked.untilClosed()).reason).toMatchObject({ kind: "engine_closed", reason: "revoked" });
  });

  it("stops and starts: unreachable while stopped, the same run when back", async () => {
    const { engine, connect, client } = await rig({ bootId: "boot-1" });
    await client.hello();
    engine.upsertSession(KoeWire.session({ rev: 2 }));

    engine.stop();
    await client.untilClosed();
    const refused = await connect();
    expect((await refused.untilClosed()).reason.kind).toBe("unreachable");
    expect(refused.log).toEqual(["closed:unreachable"]);

    engine.start();
    const back = await connect();
    expect(await back.hello()).toMatchObject({ bootId: "boot-1", lastSeq: 1 });
  });

  it("gives events a growing seq, to every connection, and stream frames none", async () => {
    const { engine, connect, client } = await rig();
    const other = await connect("second");
    await client.hello();
    await other.hello();

    expect(engine.emit({ type: "session.removed", sessionId: "x" })).toBe(1);
    expect(engine.upsertProject(KoeWireFixtures.project("p2"))).toBe(2);
    engine.stream({ type: "terminal.out", sessionId: KoeWire.S1, slot: "agent", data: new Uint8Array([27, 91]) });
    engine.connection.stream({ type: "terminal.closed", sessionId: KoeWire.S1, slot: "agent", reason: "exited" });
    await other.next("terminal.closed");
    await client.next("terminal.out");

    expect(engine.lastSeq).toBe(2);
    expect(client.seqs).toEqual(["1:session.removed", "2:project.upsert"]);
    expect(other.seqs).toEqual(client.seqs);
    expect(client.frames.at(-1)).toEqual({ message: { type: "terminal.out", sessionId: KoeWire.S1, slot: "agent", data: new Uint8Array([27, 91]) } });
    expect(client.log).not.toContain("terminal.closed"); // to that connection only
  });

  it("serves a session's queue: session.queue, then the whole queue and the count on each change", async () => {
    const { engine, client } = await rig({});
    await client.hello();
    expect(await client.ok(M.SessionQueue, { sessionId: KoeWire.S1 })).toEqual({ entries: [] });

    const first = KoeWire.queueEntry("q1", { waiting: "user" });
    const second = KoeWire.queueEntry("q2");
    engine.setQueue(KoeWire.S1, [first, second]);
    await client.next("session.upsert");
    expect(await client.ok(M.SessionQueue, { sessionId: KoeWire.S1 })).toEqual({ entries: [first, second] });
    engine.deliverQueued(KoeWire.S1);
    engine.deliverQueued(KoeWire.S1);
    await client.next("session.upsert");
    await client.next("session.upsert");

    const queues = client.frames.flatMap((f) => (f.message.type === "session.queue_changed" ? [f.message.entries.map((e) => e.id)] : []));
    expect(queues).toEqual([["q1", "q2"], ["q2"], []]);
    const counts = client.frames.flatMap((f) => (f.message.type === "session.upsert" ? [f.message.session.queuedMessages] : []));
    expect(counts).toEqual([2, 1, undefined]);
    expect(engine.state.session(KoeWire.S1)?.rev).toBe(4);
  });

  it("calls the client (device rpc) and gets its answer, or null when none comes", async () => {
    const { engine, client } = await rig();
    await client.hello({ capabilities: ["device_rpc"] });

    const asked = engine.callClientMethod(engine.connection, M.ClipboardCopy, { sessionId: KoeWire.S1, text: "copied" });
    const rpc = await client.next("rpc");
    expect(rpc).toMatchObject({ id: "e1", method: "clipboard.copy" });
    expect(rpc.params).toEqual(paramsFields(M.ClipboardCopy, { sessionId: KoeWire.S1, text: "copied" }));
    await client.send({ type: "rpc_result", id: rpc.id, error: { code: "unknown_method", message: "no clipboard here" } });
    expect(await asked).toMatchObject({ id: "e1", error: { code: "unknown_method" } });

    vi.useFakeTimers();
    const silent = engine.callClient(engine.connection, "clipboard.copy", undefined, 1_000);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(await silent).toBeNull();
    vi.useRealTimers();

    const cut = engine.callClient(engine.connection, "clipboard.copy");
    engine.dropConnections();
    expect(await cut).toBeNull();
  });

  it("lets a test answer a method, hold its answer, and hear what else a client sends", async () => {
    const { engine, client } = await rig();
    await client.hello();
    const heard: string[] = [];
    engine.onMessage((_, message) => heard.push(messageType(message)));
    engine.handle(M.EnginePing, () => ({ ts: 42 }));
    engine.onRpc("git.status", () => NO_ANSWER);
    engine.holdAnswers("project.list");

    await client.send({ type: "rpc", id: "held-1", method: "git.status" });
    await client.send({ type: "rpc", id: "held-2", method: "project.list" });
    await client.send({ type: "terminal.in", sessionId: KoeWire.S1, slot: "agent", data: new Uint8Array([13]) });
    expect(await client.ok(M.EnginePing, {})).toEqual({ ts: 42 });

    expect(heard).toEqual(["terminal.in"]);
    expect(client.frames.filter((f) => f.message.type === "rpc_result")).toHaveLength(1);
    expect(engine.connection.receivedTypes).toEqual(["hello", "rpc:git.status", "rpc:project.list", "terminal.in", "rpc:engine.ping"]);
  });

  it("answers invalid_params to params that do not fit, and keeps what is not a frame", async () => {
    const { engine, client } = await rig();
    await client.hello();

    const bad = await client.callRaw({ method: "chat.history" }); // no session_id
    await client.transport.send("own", new Uint8Array([0xc1]));
    await client.send({ type: Unknown, rawType: "from.the.future", fields: new Map() });
    await client.ok(M.EnginePing, {});

    expect(bad.error).toMatchObject({ code: "invalid_params" });
    expect(engine.connection.unreadable).toEqual([new Uint8Array([0xc1])]);
    expect(engine.connection.receivedTypes).toEqual(["hello", "rpc:chat.history", "from.the.future", "rpc:engine.ping"]);
  });

  it("pairs by token: unauthorized before, pairing.claim once, trusted after", async () => {
    const { engine, connect, client } = await rig({ paired: false });
    const claim = (token: string) =>
      client.call(M.PairingClaim, { token, deviceName: "Laptop", client: { kind: "desktop_app", deviceName: "Laptop", appVersion: "0" } });

    expect(await client.next("auth_status")).toMatchObject({ authenticated: false, reason: "pairing_required" });
    const welcome = await client.hello();
    expect(welcome.authenticated).toBe(false);
    expect(welcome.deviceId).toBeUndefined();
    expect(await client.call(M.SessionList, {})).toMatchObject({ kind: "error", error: { code: "unauthorized" } });
    expect(await claim("early")).toMatchObject({ kind: "error", error: { code: "pairing_closed" } });

    const { token } = engine.openPairing();
    expect(await claim("wrong")).toMatchObject({ kind: "error", error: { code: "invalid_credentials" } });
    const claimed = await claim(token);
    expect(claimed).toMatchObject({ kind: "ok", result: { engine: engine.engine, engineCertificate: engine.certificate } });
    expect(engine.pairingWindow).toBeNull();
    expect(engine.connection.pairedAs).toBe("Laptop");
    expect(await claim(token)).toMatchObject({ kind: "error", error: { code: "pairing_closed" } });

    const paired = await connect("b");
    expect((await paired.hello()).authenticated).toBe(true);
    expect((await paired.ok(M.SessionList, {})).sessions).toHaveLength(2);
  });

  it("limits the wrong claims of a window", async () => {
    const { engine, client } = await rig({ paired: false, maxPairingAttempts: 2 });
    await client.hello();
    const { token } = engine.openPairing("secret");
    const claim = (t: string) => client.call(M.PairingClaim, { token: t, deviceName: "L", client: { kind: "desktop_app", deviceName: "L", appVersion: "0" } });

    await claim("a");
    await claim("b");

    expect(await claim(token)).toMatchObject({ kind: "error", error: { code: "rate_limited", retryAfterMs: 30_000 } });
  });

  it("keeps two engines apart behind one pipe: stopping one leaves the other", async () => {
    const pipe = new FramePipe();
    const tcp = { kind: "candidate", engineId: "test", route: { kind: "direct", host: "studio.local", port: 9100 }, spkiSha256: "ab".repeat(32) } as const;
    const own = new FakeEngine({ name: "own", sessions: [KoeWire.session()] });
    const remote = new FakeEngine({ name: "remote", sessions: [KoeWire.session({ id: KoeWire.S2, name: "web" })] });
    pipe.listen(SOCKET, own);
    pipe.listen(tcp, remote);
    const a = new TestClient(pipe, "own");
    const b = new TestClient(pipe, remote.engine.engineId);
    await a.open(SOCKET);
    await b.open(tcp);
    await a.hello();
    await b.hello();

    remote.stop();
    await b.untilClosed();
    own.upsertSession(KoeWire.session({ rev: 2 }));
    await a.next("session.upsert");

    expect(a.closed).toBeUndefined();
    expect(own.connection.socket.transport).toBe("unix");
    expect(remote.connections[0]!.socket.transport).toBe("tcp");
    expect((await a.ok(M.SessionList, {})).sessions.map((s) => s.id)).toEqual([KoeWire.S1]);
  });
});
