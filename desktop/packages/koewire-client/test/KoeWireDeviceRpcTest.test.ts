/*
 * Android's `connection/koewire/KoeWireDeviceRpcTest.kt`, case by case with the same names: the engine's calls to
 * the client (device RPC), announced, answered off the reader and limited in time.
 *
 * What differs from Android:
 * - the capabilities are the desktop's (`clipboard`, `open_url`: no web view here);
 * - `anErrorGoesBackWithItsCodeAndTheIphonesText` keeps its name: the texts of the errors are the
 *   protocol's, the same on every client;
 * - a responder gets the `signal` that is aborted when its 10 s run out (a promise cannot be cancelled).
 */
import { KoeValue, type Rpc, type RpcResult } from "@koecode/koewire";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { DEVICE_RPC_TIMEOUT_MESSAGE, DEVICE_RPC_TIMEOUT_MS, Deferred, type DeviceAnswer, type DeviceRpcResponder, KoeWireSession, type RpcFields } from "../src/index";
import { CLIENT, TestPipe, open, sessionContext } from "./support";

const ENGINE_ID = "engine-1";
const SESSION = "6f9619ff-8b86-d011-b42d-00c04fc964ff";

const NEVER = new Promise<DeviceAnswer>(() => {});

function rpc(id: string, method: string, params: RpcFields = new Map()): Rpc {
  return { type: "rpc", id, method, params };
}

/** `engineId` null: a session without a paired engine (a pairing connection). */
function openWith(pipe: TestPipe, deviceRpc: DeviceRpcResponder, engineId: string | null = ENGINE_ID): Promise<KoeWireSession> {
  return open(pipe, sessionContext({ deviceRpc, ...(engineId === null ? {} : { engineId }) }));
}

async function answerTo(pipe: TestPipe, call: Rpc): Promise<RpcResult> {
  pipe.send(call);
  return pipe.receiveMessage("rpc_result");
}

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("KoeWireDeviceRpcTest", () => {
  it("helloAnnouncesDeviceRpcAndTheDeviceCapabilities", async () => {
    const pipe = new TestPipe();
    const client = { ...CLIENT, capabilities: ["device_rpc"], deviceCapabilities: ["clipboard", "open_url"] } as const;
    const engine = pipe.acceptHello();
    const session = await KoeWireSession.open(await pipe.client(), sessionContext({ client }));
    const hello = await engine;
    expect(hello.capabilities).toEqual(["device_rpc"]);
    expect(hello.deviceCapabilities).toEqual(["clipboard", "open_url"]);
    session.close();
  });

  it("aResultGoesBackAsTheRpcResultWithTheEngineMethodAndParams", async () => {
    const pipe = new TestPipe();
    const asked = new Deferred<[string, string, RpcFields | undefined]>();
    const session = await openWith(pipe, (engineId, method, params) => {
      asked.resolve([engineId, method, params]);
      return Promise.resolve({ kind: "result", value: new Map([["copied", KoeValue.bool(true)]]) });
    });
    const params = new Map([
      ["session_id", KoeValue.str(SESSION)],
      ["text", KoeValue.str("hola")],
    ]);
    const answer = await answerTo(pipe, rpc("e1", "clipboard.copy", params));
    expect(answer.id).toBe("e1");
    expect(answer.result).toEqual(new Map([["copied", KoeValue.bool(true)]]));
    expect(answer.error).toBeUndefined();
    expect(await asked.promise).toEqual([ENGINE_ID, "clipboard.copy", params]);
    session.close();
  });

  it("anErrorGoesBackWithItsCodeAndTheIphonesText", async () => {
    const pipe = new TestPipe();
    const session = await openWith(pipe, () => Promise.resolve({ kind: "error", code: "invalid_params", message: "web view not open for session" }));
    const answer = await answerTo(pipe, rpc("e2", "webview.navigate", new Map([["nav_action", KoeValue.str("back")]])));
    expect(answer.error?.code).toBe("invalid_params");
    expect(answer.error?.message).toBe("web view not open for session");
    expect(answer.result).toBeUndefined();
    session.close();
  });

  it("aMethodNotServedIsUnknownMethod", async () => {
    const pipe = new TestPipe();
    const session = await openWith(pipe, () => Promise.resolve({ kind: "unknown" }));
    const answer = await answerTo(pipe, rpc("e3", "editor.open_file"));
    expect(answer.error?.code).toBe("unknown_method");
    session.close();
  });

  it("withoutAPairedHostNothingIsAsked", async () => {
    const pipe = new TestPipe();
    let asked = false;
    const session = await openWith(
      pipe,
      () => {
        asked = true;
        return Promise.reject(new Error("not to be asked"));
      },
      null,
    );
    const answer = await answerTo(pipe, rpc("e4", "clipboard.copy"));
    expect(answer.error?.code).toBe("unknown_method");
    expect(asked).toBe(false);
    session.close();
  });

  it("aFailingResponderAnswersInternal", async () => {
    const pipe = new TestPipe();
    const session = await openWith(pipe, () => {
      throw new Error("clipboard gone");
    });
    const answer = await answerTo(pipe, rpc("e5", "clipboard.copy"));
    expect(answer.error?.code).toBe("internal");
    expect(answer.error?.message).toBe("clipboard gone");
    expect(session.state.value.kind).toBe("open");
    session.close();
  });

  it("aResponderTimingOutOnItsOwnAnswersInternal", async () => {
    const pipe = new TestPipe();
    const session = await openWith(pipe, () => new Promise((_, reject) => setTimeout(() => reject(new Error("timed out after 1000 ms")), 1_000)));
    pipe.send(rpc("e7", "webview.screenshot"));
    await pipe.settle();
    await vi.advanceTimersByTimeAsync(1_000);
    const answer = await pipe.receiveMessage("rpc_result");
    expect(answer.id).toBe("e7");
    expect(answer.error?.code).toBe("internal");
    session.close();
  });

  it("aResponderThatDoesNotAnswerIn10SecondsIsInternal", async () => {
    const pipe = new TestPipe();
    let signal: AbortSignal | undefined;
    const session = await openWith(pipe, (_engineId, _method, _params, s) => {
      signal = s;
      return NEVER;
    });
    pipe.send(rpc("e6", "webview.screenshot"));
    await pipe.settle();
    await vi.advanceTimersByTimeAsync(DEVICE_RPC_TIMEOUT_MS - 1);
    expect(await pipe.poll(), "no answer before the 10 s").toBeNull();
    expect(signal?.aborted).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    const answer = await pipe.receiveMessage("rpc_result");
    expect(DEVICE_RPC_TIMEOUT_MS).toBe(10_000);
    expect(answer.id).toBe("e6");
    expect(answer.error?.code).toBe("internal");
    expect(answer.error?.message).toBe(DEVICE_RPC_TIMEOUT_MESSAGE);
    expect(DEVICE_RPC_TIMEOUT_MESSAGE).toBe("device did not answer in time");
    expect(signal?.aborted).toBe(true);
    session.close();
  });

  it("aSlowCallDoesNotHoldTheReader", async () => {
    const pipe = new TestPipe();
    const release = new Deferred<void>();
    const session = await openWith(pipe, async (_engineId, method) => {
      if (method === "webview.screenshot") await release.promise;
      return { kind: "result", value: new Map([["method", KoeValue.str(method)]]) };
    });
    pipe.send(rpc("slow", "webview.screenshot"));
    // While the first waits, an event and a second call get through.
    pipe.send({ type: "session.removed", sessionId: SESSION }, 1);
    const first = await session.events[Symbol.asyncIterator]().next();
    expect(first.value?.kind).toBe("event");
    const fast = await answerTo(pipe, rpc("fast", "clipboard.copy"));
    expect(fast.id).toBe("fast");
    release.resolve();
    const slow = await pipe.receiveMessage("rpc_result");
    expect(slow.id).toBe("slow");
    expect(slow.result?.get("method")).toEqual(KoeValue.str("webview.screenshot"));
    session.close();
  });
});
