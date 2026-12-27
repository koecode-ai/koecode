import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { RpcMethods } from "@koecode/koewire";
import { KoeWireSession, PairingClaim, type SessionContext, hexToBytes } from "../src/index";
import { ENGINE, ENGINE_SPKI, TestPipe, authStatus, paramsOf, sessionContext, welcome } from "./support";

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => { vi.useRealTimers(); });

function paired(): SessionContext {
  return sessionContext({ engineId: ENGINE.engineId, deviceRpc: vi.fn(async () => ({ kind: "unknown" as const })) });
}

describe("candidate greeting", () => {
  it("only adopts one live session and drains its events in arrival order", async () => {
    const context = paired();
    const memory = context.continuity;
    memory.resetSeq(10, "run");
    memory.chatWatch = { sessionIds: [] };
    const flush = vi.spyOn(memory.outbox, "flush");
    const winner = new TestPipe();
    const loser = new TestPipe();
    const greet = async (pipe: TestPipe, bootId: string) => {
      const opening = KoeWireSession.prepare(await pipe.client(), context);
      expect((await pipe.receiveMessage("hello")).watch).toEqual({ sessionIds: [] });
      pipe.send(welcome({ lastSeq: 20, bootId }));
      pipe.send({ type: "session.removed", sessionId: "a" }, 21);
      pipe.send({ type: "rpc", id: bootId, method: "device.screenshot" });
      const held = await opening;
      pipe.send({ type: "terminal.closed", sessionId: "s", slot: "main", reason: "exited" });
      pipe.send({ type: "session.removed", sessionId: "b" }, 22);
      expect(await pipe.poll()).toBeNull();
      expect(held).not.toHaveProperty("call");
      return held;
    };
    const other = await greet(loser, "other");
    const held = await greet(winner, "run");
    expect(memory.position).toEqual({ seq: 10, bootId: "run" });
    expect(flush).not.toHaveBeenCalled();
    expect(context.deviceRpc).not.toHaveBeenCalled();
    other.close();
    expect(() => other.adopt()).toThrow();
    expect(await loser.poll()).toBeNull();
    const session = held.adopt();
    expect(() => held.adopt()).toThrow();
    held.close(); // Cleanup of a spent candidate no longer owns the session.
    expect(session.state.value.kind).toBe("open");
    expect(memory.position).toEqual({ seq: 22, bootId: "run" });
    await winner.settle();
    expect(context.deviceRpc).toHaveBeenCalledTimes(1);
    expect(flush).toHaveBeenCalledExactlyOnceWith(session);
    expect((await winner.receiveMessage("resync")).lastSeq).toBe(10);
    expect((await winner.receiveMessage("rpc_result")).id).toBe("run");
    expect(await winner.poll()).toBeNull();
    session.close();
    const events = await session.events.toList();
    expect(events.map(e => e.kind === "event" ? e.seq : e.kind)).toEqual([21, "stream", 22]);
  });

  it("a held session can disappear before adoption", async () => {
    const pipe = new TestPipe();
    const context = paired();
    void pipe.acceptHello(welcome({ lastSeq: 50 }));
    const held = await KoeWireSession.prepare(await pipe.client(), context);
    pipe.send({ type: "close", code: "revoked", message: "ordinary shutdown" });
    await pipe.settle();
    expect(held.state.value).toMatchObject({ kind: "closed", error: { code: "revoked" } });
    expect(() => held.adopt()).toThrow();
    expect(context.continuity.lastSeq).toBe(0);
  });

  it.each([false, true])("link with authenticated=%s waits for the winner's claim without resuming", async authenticated => {
    const pipe = new TestPipe(authStatus(authenticated));
    const context = sessionContext({ mode: "pairing" });
    context.continuity.recordSeq(5);
    void pipe.acceptHello(welcome({ authenticated, lastSeq: 9 }));
    const held = await KoeWireSession.prepare(await pipe.client(), context);
    expect(held.host.authenticated).toBe(authenticated);
    expect(await pipe.poll()).toBeNull();
    const session = held.adopt();
    expect(await pipe.poll()).toBeNull();
    const claim = PairingClaim.claim(session, { kind: "token", token: "synthetic" }, context.client, hexToBytes(ENGINE_SPKI));
    const rpc = await pipe.receiveMessage("rpc");
    expect(rpc.method).toBe("pairing.claim");
    expect(paramsOf(rpc, RpcMethods.PairingClaim).token).toBe("synthetic");
    expect(await pipe.poll()).toBeNull();
    session.close();
    await expect(claim).rejects.toMatchObject({ kind: "connection_lost" });
    expect(await pipe.poll()).toBeNull();
  });

  it("rejects mismatched known identity before hello or authentication refusal", async () => {
    const pipe = new TestPipe(authStatus(false));
    await expect(KoeWireSession.prepare(await pipe.client(), sessionContext({ engineId: "other" })))
      .rejects.toMatchObject({ kind: "protocol_violation", forgetsHost: false });
    expect(await pipe.poll()).toBeNull();
  });

  it("rejects an invalid welcome before touching the engine position", async () => {
    const { deviceId: _, ...noDevice } = welcome();
    for (const message of [
      { ...welcome(), protocolVersion: 4 },
      { ...welcome(), protocolVersion: 6 },
      { ...welcome(), engine: { ...ENGINE, engineId: "other" } },
      welcome({ authenticated: false }),
      { ...welcome(), clientId: "" },
      welcome({ lastSeq: -1 }),
      { ...welcome(), maxFrameBytes: 0 },
      noDevice,
    ]) {
      const pipe = new TestPipe();
      const context = paired();
      const opening = KoeWireSession.prepare(await pipe.client(), context);
      await pipe.receiveMessage("hello");
      pipe.send(message);
      await expect(opening).rejects.toThrow();
      expect(context.continuity.lastSeq).toBe(0);
      expect(await pipe.poll()).toBeNull();
    }
  });

  it("checks the stored identity even when auth_status omits the engine", async () => {
    const { engine: _, ...status } = authStatus();
    const pipe = new TestPipe(status);
    const opening = KoeWireSession.prepare(await pipe.client(), paired());
    await pipe.receiveMessage("hello");
    pipe.send({ ...welcome(), engine: { ...ENGINE, engineId: "other" } });
    await expect(opening).rejects.toMatchObject({ kind: "protocol_violation" });
  });

  it("drops a held peer that overflows its buffer without advancing the shared sequence", async () => {
    const pipe = new TestPipe();
    const context = paired();
    void pipe.acceptHello(welcome({ lastSeq: 10 }));
    const held = await KoeWireSession.prepare(await pipe.client(), context);
    for (let seq = 11; seq <= 1035; ++seq) pipe.send({ type: "session.removed", sessionId: "a" }, seq);
    await pipe.settle();
    expect(held.state.value).toMatchObject({ kind: "closed", error: { reconnect: true } });
    expect(context.continuity.lastSeq).toBe(0);
  });

  it("never dispatches a device call before welcome", async () => {
    const pipe = new TestPipe();
    const context = paired();
    const opening = KoeWireSession.prepare(await pipe.client(), context);
    await pipe.receiveMessage("hello");
    pipe.send({ type: "rpc", id: "early", method: "device.screenshot" });
    await expect(opening).rejects.toMatchObject({ kind: "protocol_violation" });
    expect(context.deviceRpc).not.toHaveBeenCalled();
    expect(await pipe.poll()).toBeNull();
  });

  it("preserves a terminal refusal when the transport immediately closes", async () => {
    const pipe = new TestPipe(null);
    const opening = KoeWireSession.prepare(await pipe.client(), paired());
    pipe.send(authStatus(false));
    pipe.close();
    await expect(opening).rejects.toMatchObject({ kind: "unpaired", reconnect: false });
  });

  it("allows the local desktop role without a remote device id", async () => {
    const pipe = new TestPipe();
    const { deviceId: _, ...local } = welcome();
    void pipe.acceptHello(local);
    (await KoeWireSession.open(await pipe.client(), sessionContext({ engineId: "own" }))).close();
  });

  it("uses a single ten second budget from open", async () => {
    const pipe = new TestPipe(null);
    const opening = KoeWireSession.prepare(await pipe.client(), paired());
    const failed = expect(opening).rejects.toMatchObject({ kind: "connection_lost", reconnect: true });
    await vi.advanceTimersByTimeAsync(9_999);
    pipe.send(authStatus());
    await pipe.receiveMessage("hello");
    await vi.advanceTimersByTimeAsync(1);
    await failed;
    expect(pipe.isClosed).toBe(true);
  });
});
