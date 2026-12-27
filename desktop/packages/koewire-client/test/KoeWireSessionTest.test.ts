/*
 * Android's `connection/koewire/KoeWireSessionTest.kt`, case by case with the same names, against the engine's end
 * of an in-memory connection (`TestPipe`) and in fake time.
 *
 * What differs from Android:
 * - the engine's `auth_status` is read by `KoeWireSession.open` itself (Android's `ProtocolOpener` reads it
 *   first), so the test's engine sends it when the connection opens;
 * - `helloDescribesTheAndroidClientAndWelcomeOpens` is `helloDescribesTheDesktopClientAndWelcomeOpens`:
 *   the client's kind is `desktop_app`;
 * - `theInboundLimitIsRaisedOnlyForAPairedHostThatKnowsTheDevice` has no translation: the limit of an
 *   inbound message belongs to the Rust core, which carries the frames;
 * - `aPromptWhoseCallerStopsWaitingIsStillDelivered`: a promise cannot be cancelled, so the caller that
 *   stops waiting is one that never looks at the answer.
 */
import { type Frame, KoeValue, RpcMethods, type SessionSendParams, Unknown, decodeFrame, rpcSuccess } from "@koecode/koewire";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { CallError, ConnectionError, type FrameChannel, KoeWireSession, ProtocolTimeouts, type SessionEvent, call, watchChats } from "../src/index";
import { ENGINE, TestPipe, authStatus, continuityOnTestClock, failure, open, paramsOf, sessionContext, welcome } from "./support";

const M = RpcMethods;

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

function seqs(events: readonly SessionEvent[]): number[] {
  return events.flatMap((e) => (e.kind === "event" ? [e.seq] : []));
}

describe("KoeWireSessionTest", () => {
  it("helloDescribesTheDesktopClientAndWelcomeOpens", async () => {
    const pipe = new TestPipe();
    const engine = pipe.acceptHello(welcome({ capabilities: ["future" as never] }));
    const session = await KoeWireSession.open(await pipe.client(), sessionContext());
    const hello = await engine;

    expect(hello.protocolVersion).toBe(5);
    expect(hello.minProtocolVersion).toBe(5);
    expect(hello.client.kind).toBe("desktop_app");
    expect(hello.client.isTablet).toBeUndefined();
    expect(hello.client.deviceName).toBe("dev-laptop");
    expect(hello.client.osVersion).toBe("Ubuntu 24.04");
    expect(hello.client.deviceModel).toBe("ThinkPad X1");
    expect(hello.capabilities).toEqual([]);
    expect(hello.deviceCapabilities).toEqual([]);

    expect(session.state.value).toEqual({ kind: "open" });
    expect(session.host.protocolVersion).toBe(5);
    expect(session.host.authenticated).toBe(true);
    expect(session.host.engine.engineId).toBe(ENGINE.engineId);
    expect(session.host.hostName).toBe("dev-box");
    expect(session.host.transport).toBe("unix");
    expect(session.host.capabilities).toEqual(new Set(["future"]));
    session.close();
  });

  it("protocolIncompatibleCloseFailsTheHandshakeWithoutReconnecting", async () => {
    const pipe = new TestPipe();
    void pipe.receive().then(() => pipe.send({ type: "close", code: "protocol_incompatible", message: "this engine needs protocol 5" }));
    const error = (await failure(KoeWireSession.open(await pipe.client(), sessionContext()))) as ConnectionError;
    expect(error).toBeInstanceOf(ConnectionError);
    expect(error.kind).toBe("protocol_incompatible");
    expect(error.reconnect).toBe(false);
    expect(error.forgetsHost).toBe(false);
    await pipe.settle();
    expect(pipe.isClosed).toBe(true);
  });

  it("revokedCloseUnpairsOnlyThisHostAndFailsPendingCalls", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    const ping = failure(call(session, M.EnginePing, {}));
    await pipe.receiveMessage("rpc");
    pipe.send({ type: "close", code: "revoked", message: "device revoked" });

    const failed = (await ping) as CallError;
    expect(failed.kind).toBe("disconnected");
    expect(failed.reason?.kind).toBe("unpaired");
    const state = session.state.value;
    if (state.kind !== "closed") throw new Error("still open");
    expect(state.error?.kind).toBe("unpaired");
    expect(state.error?.forgetsHost).toBe(true);
    expect(state.error?.reconnect).toBe(false);
  });

  it("otherCloseCodesReconnect", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    pipe.send({ type: "close", code: "slow_consumer", message: "too slow" });
    await pipe.settle();
    const state = session.state.value;
    if (state.kind !== "closed") throw new Error("still open");
    expect(state.error?.kind).toBe("closed_by_host");
    expect(state.error?.code).toBe("slow_consumer");
    expect(state.error?.reconnect).toBe(true);
  });

  it("aPairedHostThatDoesNotKnowTheDeviceUnpairsIt", async () => {
    const pipe = new TestPipe(authStatus(false));
    const error = (await failure(KoeWireSession.open(await pipe.client(), sessionContext({ mode: "paired" })))) as ConnectionError;
    expect(error.kind).toBe("unpaired");
    expect(error.forgetsHost).toBe(true);
    expect(await pipe.poll(), "no hello to a host that does not know the device").toBeNull();
  });

  it("welcomeWithoutAuthenticationUnpairsAPairedHost", async () => {
    const pipe = new TestPipe(authStatus(true));
    void pipe.acceptHello(welcome({ authenticated: false }));
    const error = (await failure(KoeWireSession.open(await pipe.client(), sessionContext({ mode: "paired" })))) as ConnectionError;
    expect(error.kind).toBe("unpaired");
  });

  it("pairingModeOpensUnauthenticatedWithoutResuming", async () => {
    const pipe = new TestPipe(authStatus(false));
    const continuity = continuityOnTestClock();
    continuity.recordSeq(10);
    const session = await open(pipe, sessionContext({ mode: "pairing", continuity }), welcome({ authenticated: false }));
    expect(session.host.authenticated).toBe(false);
    expect(session.host.deviceId).toBeUndefined();
    expect(await pipe.poll(), "no resync before authentication").toBeNull();
    session.close();
  });

  it("noWelcomeInTimeIsALostConnectionNotAHostFault", async () => {
    const pipe = new TestPipe();
    const opening = failure(KoeWireSession.open(await pipe.client(), sessionContext()));
    await vi.advanceTimersByTimeAsync(ProtocolTimeouts.DEFAULT_HANDSHAKE_MS);
    const error = (await opening) as ConnectionError;
    expect(error.kind).toBe("connection_lost");
    await pipe.settle();
    expect(pipe.isClosed).toBe(true);
  });

  it("callsAreCorrelatedById", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    const first = session.call("engine.ping");
    const second = session.call("project.list", new Map([["x", KoeValue.int(1)]]));
    const rpc1 = await pipe.receiveMessage("rpc");
    const rpc2 = await pipe.receiveMessage("rpc");
    expect(rpc1.method).toBe("engine.ping");
    expect(rpc1.params).toBeUndefined();
    expect(rpc2.method).toBe("project.list");
    expect(rpc1.id).not.toBe(rpc2.id);

    // Answered in the other order.
    pipe.send({ type: "rpc_result", id: rpc2.id, asOfSeq: 7, result: new Map([["n", KoeValue.int(2)]]) });
    pipe.send({ type: "rpc_result", id: rpc1.id, result: new Map([["ts", KoeValue.int(1)]]) });
    expect(await first).toEqual({ result: new Map([["ts", KoeValue.int(1)]]), asOfSeq: 0 });
    expect(await second).toEqual({ result: new Map([["n", KoeValue.int(2)]]), asOfSeq: 7 });
    session.close();
  });

  it("typedCallReadsTheResult", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    const ping = call(session, M.EnginePing, {});
    const rpc = await pipe.receiveMessage("rpc");
    pipe.send(rpcSuccess(rpc.id, M.EnginePing, { ts: 1234 }));
    expect((await ping).ts).toBe(1234);
    session.close();
  });

  it("anErrorResultIsTyped", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    const failed = failure(session.call("session.start"));
    const rpc = await pipe.receiveMessage("rpc");
    pipe.send({ type: "rpc_result", id: rpc.id, error: { code: "not_found", message: "no such session" } });
    const error = (await failed) as CallError;
    expect(error).toBeInstanceOf(CallError);
    expect(error.kind).toBe("remote");
    expect(error.code).toBe("not_found");
    expect(error.method).toBe("session.start");
    session.close();
  });

  it("aCallWithoutAnswerTimesOutAfter15Seconds", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    const started = Date.now();
    let failedAt = 0;
    const failed = failure(session.call("engine.ping")).finally(() => {
      failedAt = Date.now();
    });
    await vi.advanceTimersByTimeAsync(14_999);
    expect(failedAt).toBe(0);
    await vi.advanceTimersByTimeAsync(1);
    const error = (await failed) as CallError;
    expect(failedAt - started).toBe(15_000);
    expect(error.kind).toBe("timeout");
    expect(error.method).toBe("engine.ping");
    expect(error.mayHaveArrived).toBe(true);
    // A late answer is ignored.
    pipe.send({ type: "rpc_result", id: (await pipe.receiveMessage("rpc")).id, result: new Map() });
    await pipe.settle();
    expect(session.state.value.kind).toBe("open");
    session.close();
  });

  it("aDeviceRpcGetsUnknownMethodAtOnce", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    pipe.send({ type: "rpc", id: "e1", method: "device.screenshot", params: new Map() });
    const answer = await pipe.receiveMessage("rpc_result");
    expect(answer.id).toBe("e1");
    expect(answer.error?.code).toBe("unknown_method");
    expect(answer.result).toBeUndefined();
    session.close();
  });

  it("eventsCarryTheirSeqAndMoveTheHostsLastSeq", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext(), welcome({ lastSeq: 40 }));
    expect(session.continuity.lastSeq).toBe(40);
    pipe.send({ type: "session.removed", sessionId: "6f9619ff-8b86-d011-b42d-00c04fc964ff" }, 41);
    pipe.send({ type: "terminal.closed", sessionId: "s1", slot: "main", reason: "exited" });
    pipe.send({ type: Unknown, rawType: "future.thing", fields: new Map([["a", KoeValue.int(1)]]) });
    pipe.sendBytes(new Uint8Array([1, 2, 3])); // not a frame: logged and skipped
    pipe.send({ type: "session.removed", sessionId: "6f9619ff-8b86-d011-b42d-00c04fc964fe" }, 42);
    pipe.close();

    const events = await session.events.toList();
    expect(events).toHaveLength(4);
    const [first, second, third, fourth] = events as [SessionEvent, SessionEvent, SessionEvent, SessionEvent];
    expect(first).toMatchObject({ kind: "event", seq: 41, frame: { message: { type: "session.removed" } } });
    expect(second).toMatchObject({ kind: "stream", frame: { message: { type: "terminal.closed" } } });
    expect(third).toMatchObject({ kind: "stream", frame: { message: { rawType: "future.thing" } } });
    expect(fourth).toMatchObject({ kind: "event", seq: 42 });
    expect(session.continuity.lastSeq).toBe(42);
    const state = session.state.value;
    expect(state.kind === "closed" && state.error?.kind).toBe("connection_lost");
  });

  it("aNewSessionSaysItsChatsInTheHelloThenResyncsFromTheLastSeq", async () => {
    const continuity = continuityOnTestClock();
    const pipe1 = new TestPipe();
    const first = await open(pipe1, sessionContext({ continuity }), welcome({ lastSeq: 5 }));
    const watch = watchChats(first, { sessionIds: ["s1"] });
    const watchRpc = await pipe1.receiveMessage("rpc");
    pipe1.send({ type: "rpc_result", id: watchRpc.id, result: new Map() });
    await watch;
    pipe1.send({ type: "session.removed", sessionId: "s1" }, 6);
    pipe1.send({ type: "session.removed", sessionId: "s2" }, 7);
    await pipe1.settle();
    pipe1.close();
    await pipe1.settle();
    expect(continuity.lastSeq).toBe(7);

    const pipe2 = new TestPipe();
    const second = await open(pipe2, sessionContext({ continuity }), welcome({ lastSeq: 9 }));
    expect(second.watching).toEqual({ sessionIds: ["s1"] });
    expect((await pipe2.receiveMessage("resync")).lastSeq).toBe(7);

    pipe2.send({ type: "session.removed", sessionId: "s3" }, 8);
    pipe2.send({ type: "session.removed", sessionId: "s4" }, 9);
    pipe2.send({ type: "resync_complete", lastSeq: 9, replayed: 2, gap: false });
    pipe2.close();
    const events = await second.events.toList();
    expect(seqs(events)).toEqual([8, 9]);
    expect(events.at(-1)).toEqual({ kind: "resynced", lastSeq: 9, replayed: 2, gap: false });
    expect(continuity.lastSeq).toBe(9);
  });

  it("aGapTooLargeIsSignalled", async () => {
    const continuity = continuityOnTestClock();
    continuity.recordSeq(3);
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }), welcome({ lastSeq: 5_000 }));
    expect((await pipe.receiveMessage("resync")).lastSeq).toBe(3);
    pipe.send({ type: "resync_complete", lastSeq: 5_000, replayed: 0, gap: true });
    pipe.close();
    expect(await session.events.toList()).toEqual([{ kind: "resynced", lastSeq: 5_000, replayed: 0, gap: true }]);
    expect(continuity.lastSeq).toBe(5_000);
  });

  it("anEngineWhoseSequenceWentBackIsAGap", async () => {
    const continuity = continuityOnTestClock();
    continuity.recordSeq(300);
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }), welcome({ lastSeq: 2 }));
    expect(await pipe.poll(), "no resync from a seq the engine never reached").toBeNull();
    pipe.close();
    expect(await session.events.toList()).toEqual([{ kind: "resynced", lastSeq: 2, replayed: 0, gap: true }]);
    expect(continuity.lastSeq).toBe(2);
  });

  it("eventsRightAfterTheFirstWelcomeAreNotUndone", async () => {
    // The reader may take events that follow the welcome before the handshake goes on: the position
    // the welcome gives must not be written after them.
    const continuity = continuityOnTestClock();
    const pipe = new TestPipe();
    const engine = pipe.receiveMessage("hello").then(() => {
      pipe.send(welcome({ lastSeq: 40, bootId: "run-1" }));
      pipe.send({ type: "session.removed", sessionId: "s1" }, 41);
    });
    const session = await KoeWireSession.open(await pipe.client(), sessionContext({ continuity }));
    await engine;
    await pipe.settle();
    expect(continuity.position).toEqual({ seq: 41, bootId: "run-1" });
    expect(await pipe.poll(), "no resync on the first session").toBeNull();
    session.close();
  });

  it("theResyncCarriesTheRunOfItsSeq", async () => {
    const continuity = continuityOnTestClock();
    continuity.resetSeq(10, "run-1");
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }), welcome({ lastSeq: 50, bootId: "run-1" }));
    const resync = await pipe.receiveMessage("resync");
    expect(resync.lastSeq).toBe(10);
    expect(resync.bootId).toBe("run-1");
    session.close();
  });

  it("anotherRunOfTheEngineIsAGapEvenWithItsSeqAhead", async () => {
    // seq starts again from 0 at every start: 50 of another run says nothing about our 10.
    const continuity = continuityOnTestClock();
    continuity.resetSeq(10, "run-1");
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }), welcome({ lastSeq: 50, bootId: "run-2" }));
    expect(await pipe.poll(), "no resync into another run").toBeNull();
    pipe.close();
    expect(await session.events.toList()).toEqual([{ kind: "resynced", lastSeq: 50, replayed: 0, gap: true }]);
    expect(continuity.position).toEqual({ seq: 50, bootId: "run-2" });
  });

  it("aRunFirstSeenAfterOurSeqIsAnotherRun", async () => {
    // The engine was updated to one that sends boot_id, so it restarted and its seq started again from
    // 0; resyncing from our 10 would skip the new run's first 10 events.
    const continuity = continuityOnTestClock();
    continuity.resetSeq(10);
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }), welcome({ lastSeq: 50, bootId: "run-1" }));
    expect(await pipe.poll(), "no resync into another run").toBeNull();
    pipe.close();
    expect(await session.events.toList()).toEqual([{ kind: "resynced", lastSeq: 50, replayed: 0, gap: true }]);
    expect(continuity.position).toEqual({ seq: 50, bootId: "run-1" });
  });

  it("eventsReadAfterTheAppClosedTheSessionAreNotReceived", async () => {
    // A session closed by the app (the app is quitting, the engine was unpaired) still read what its
    // connection had buffered, and moved the position past events the state never got.
    const continuity = continuityOnTestClock();
    const pipe = new TestPipe();
    const inner = await pipe.client();
    let session: KoeWireSession | null = null;
    let first = true;
    const closingChannel: FrameChannel = {
      transport: inner.transport,
      host: inner.host,
      // The app closes the session just as the reader takes the first buffered event.
      listen: (handler) =>
        inner.listen({
          onFrame: (bytes) => {
            const frame = decodeFrame(bytes);
            if (frame.ok && frame.frame.seq !== undefined && first) {
              first = false;
              session?.close();
            }
            handler.onFrame(bytes);
          },
          onClosed: (reason) => handler.onClosed(reason),
        }),
      send: (frame) => inner.send(frame),
      // Like a connection whose buffer still holds frames when it is closed.
      close: () => {},
      peerCertificates: () => inner.peerCertificates(),
    };
    const engine = pipe.acceptHello(welcome({ lastSeq: 40 }));
    session = await KoeWireSession.open(closingChannel, sessionContext({ continuity }));
    await engine;
    pipe.send({ type: "session.removed", sessionId: "s1" }, 41);
    pipe.send({ type: "session.removed", sessionId: "s2" }, 42);
    await pipe.settle();
    expect(continuity.lastSeq).toBe(40);
    expect(await session.events.toList()).toEqual([]);
  });

  const prompt: SessionSendParams = {
    sessionId: "6f9619ff-8b86-d011-b42d-00c04fc964ff",
    messageId: "0b0e2c9a-1111-4222-8333-944455556666",
    text: "hola",
  };

  const delivered = (rpcId: string): Frame["message"] => rpcSuccess(rpcId, M.SessionSend, { itemId: prompt.messageId });

  it("aPromptIsResentWithTheSameMessageIdAfterReconnecting", async () => {
    const continuity = continuityOnTestClock();
    const pipe1 = new TestPipe();
    const first = await open(pipe1, sessionContext({ continuity }));
    const sent = first.continuity.sendPrompt(prompt, first);
    const rpc1 = await pipe1.receiveMessage("rpc");
    expect(paramsOf(rpc1, M.SessionSend)).toEqual(prompt);
    pipe1.close(); // dropped before the answer
    await pipe1.settle();
    expect(continuity.outbox.pending()).toEqual([prompt.messageId]);

    await vi.advanceTimersByTimeAsync(30_000);
    const pipe2 = new TestPipe();
    await open(pipe2, sessionContext({ continuity }));
    const rpc2 = await pipe2.receiveMessage("rpc");
    expect(rpc2.method).toBe(M.SessionSend.name);
    expect(paramsOf(rpc2, M.SessionSend).messageId).toBe(prompt.messageId);
    pipe2.send(delivered(rpc2.id));
    expect((await sent).itemId).toBe(prompt.messageId);
    expect(continuity.outbox.size()).toBe(0);
    pipe2.close();
  });

  it("aPromptExpiresAfter120Seconds", async () => {
    const continuity = continuityOnTestClock();
    const pipe1 = new TestPipe();
    const first = await open(pipe1, sessionContext({ continuity }));
    const sent = failure(first.continuity.sendPrompt(prompt, first));
    await pipe1.receive();
    pipe1.close();
    await vi.advanceTimersByTimeAsync(120_001);
    const error = (await sent) as CallError;
    expect(error.kind).toBe("expired");
    expect(continuity.outbox.size()).toBe(0);

    // A session opened later does not send it.
    const pipe2 = new TestPipe();
    await open(pipe2, sessionContext({ continuity }));
    expect(await pipe2.poll()).toBeNull();
    pipe2.close();
  });

  it("aPromptThatTimesOutIsSentAgainOnTheSameSession", async () => {
    const continuity = continuityOnTestClock();
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }));
    const sent = session.continuity.sendPrompt(prompt, session);
    await pipe.receiveMessage("rpc");
    await vi.advanceTimersByTimeAsync(ProtocolTimeouts.DEFAULT_CALL_MS + 1); // no answer: the session stays open
    const again = await pipe.receiveMessage("rpc");
    expect(paramsOf(again, M.SessionSend).messageId).toBe(prompt.messageId);
    pipe.send(delivered(again.id));
    expect((await sent).itemId).toBe(prompt.messageId);
    session.close();
  });

  it("aPromptInFlightWhenItsTimeRunsOutTakesItsLateAnswer", async () => {
    const continuity = continuityOnTestClock();
    const pipe1 = new TestPipe();
    const first = await open(pipe1, sessionContext({ continuity }));
    let settled = false;
    const sent = first.continuity.sendPrompt(prompt, first).finally(() => {
      settled = true;
    });
    sent.catch(() => {});
    await pipe1.receive();
    pipe1.close();
    await vi.advanceTimersByTimeAsync(110_000);
    // The next session resends it 10 s before its time runs out, and the answer comes 5 s after.
    const pipe2 = new TestPipe();
    await open(pipe2, sessionContext({ continuity }));
    const rpc = await pipe2.receiveMessage("rpc");
    await vi.advanceTimersByTimeAsync(14_999);
    expect(settled).toBe(false);
    pipe2.send(delivered(rpc.id));
    expect((await sent).itemId).toBe(prompt.messageId);
    expect(continuity.outbox.size()).toBe(0);
    pipe2.close();
  });

  it("aPromptWhoseCallerStopsWaitingIsStillDelivered", async () => {
    const continuity = continuityOnTestClock();
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }));
    void continuity.sendPrompt(prompt, session); // nobody waits for it
    await pipe.receiveMessage("rpc");
    await vi.advanceTimersByTimeAsync(ProtocolTimeouts.DEFAULT_CALL_MS + 1);
    const again = (await pipe.poll())?.message;
    if (again?.type !== "rpc") throw new Error("the prompt goes on without its caller");
    expect(paramsOf(again, M.SessionSend).messageId).toBe(prompt.messageId);
    pipe.send(delivered(again.id));
    await pipe.settle();
    expect(continuity.outbox.size()).toBe(0);
    session.close();
  });

  it("aPromptQueuedWithoutASessionGoesThroughTheOneThatFlushed", async () => {
    // The caller saw no session yet, but one had just opened and flushed.
    const continuity = continuityOnTestClock();
    const pipe = new TestPipe();
    await open(pipe, sessionContext({ continuity }));
    await pipe.settle();
    const sent = continuity.sendPrompt(prompt, null);
    const rpc = await pipe.receiveMessage("rpc");
    pipe.send(delivered(rpc.id));
    expect((await sent).itemId).toBe(prompt.messageId);
    pipe.close();
  });

  it("aPromptTheHostRefusesIsNotResent", async () => {
    const continuity = continuityOnTestClock();
    const pipe = new TestPipe();
    const session = await open(pipe, sessionContext({ continuity }));
    const sent = failure(session.continuity.sendPrompt(prompt, session));
    const rpc = await pipe.receiveMessage("rpc");
    pipe.send({ type: "rpc_result", id: rpc.id, error: { code: "not_found", message: "no such session" } });
    const error = (await sent) as CallError;
    expect(error.kind).toBe("remote");
    expect(error.code).toBe("not_found");
    expect(continuity.outbox.size()).toBe(0);
    expect(await pipe.poll()).toBeNull();
    session.close();
  });

  it("closingFailsPendingCallsAndClosesTheChannel", async () => {
    const pipe = new TestPipe();
    const session = await open(pipe);
    const pending = failure(session.call("engine.ping"));
    await pipe.receive();
    session.close();
    const error = (await pending) as CallError;
    expect(error.kind).toBe("disconnected");
    expect(error.reason).toBeNull();
    expect(error.inFlight).toBe(true);
    expect(session.state.value).toEqual({ kind: "closed", error: null });
    await pipe.settle();
    expect(pipe.isClosed).toBe(true);
    const after = (await failure(session.call("engine.ping"))) as CallError;
    expect(after.kind).toBe("disconnected");
    expect(after.inFlight).toBe(false);
  });
});
