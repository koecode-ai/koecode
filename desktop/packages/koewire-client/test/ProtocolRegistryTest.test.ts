/*
 * The protocol's extension points: the capability registry and the dispatcher of device calls, with
 * two test features, against the fake engine behind a `HostConnection`.
 */
import { FakeEngine, FramePipe } from "@koe/testing";
import { KoeValue, RpcMethods } from "@koecode/koewire";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  CORE_PROTOCOL,
  DEVICE_RPC_TIMEOUT_MS,
  type DeviceAnswer,
  type DeviceCall,
  DeviceRpcDispatcher,
  DeviceRpcError,
  EngineRegistry,
  HostConnection,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  type ProtocolContribution,
  ProtocolRegistry,
  TransportDialer,
  deviceMethod,
} from "../src/index";
import { CLIENT } from "./support";

const SOCKET = "/tmp/koe-own.sock";
const SESSION = "6f9619ff-8b86-d011-b42d-00c04fc964ff";

/** A feature of the files lane: a device capability and the method that serves it. */
function filesFeature(calls: DeviceCall<unknown>[] = []): ProtocolContribution {
  return {
    id: "test.files",
    deviceCapabilities: ["clipboard"],
    deviceMethods: [
      deviceMethod(RpcMethods.ClipboardCopy, (call) => {
        calls.push(call);
        return { copied: true };
      }),
    ],
  };
}

/** A feature of the Git lane; it announces what the core and the files lane do too, as features that need the same would. */
function gitFeature(handle: (call: DeviceCall) => Promise<DeviceAnswer> = () => Promise.resolve({ kind: "result", value: new Map() })): ProtocolContribution {
  return {
    id: "test.git",
    capabilities: ["localhost_tunnel"],
    deviceCapabilities: ["open_url", "clipboard"],
    deviceMethods: [{ method: RpcMethods.BrowserOpenUrl.name, handle }],
  };
}

/** The app's connection to its own engine, announcing and serving what `features` contribute. */
async function connect(features: readonly ProtocolContribution[]) {
  const pipe = new FramePipe();
  const engine = new FakeEngine({ name: "este-equipo" });
  pipe.listen(`unix:${SOCKET}`, engine);
  const registry = new EngineRegistry(new InMemoryEngineStore());
  registry.setOwnSocket(SOCKET);
  const protocol = new ProtocolRegistry(features);
  const connection = new HostConnection({
    engineId: OWN_ENGINE_ID,
    registry,
    dialer: new TransportDialer(pipe),
    client: () => protocol.describe(CLIENT),
    deviceRpc: protocol.deviceRpc.answer,
    clock: () => Date.now(),
  });
  connection.connect();
  await pipe.settle();
  expect(connection.state.value.kind).toBe("connected");
  return { pipe, engine, connection, protocol };
}

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("the capability registry", () => {
  it("the hello joins what every feature announces, without repeats, with device_rpc and the desktop kind", async () => {
    const f = await connect([CORE_PROTOCOL, filesFeature(), gitFeature()]);
    const hello = f.engine.connection.hello;
    expect(hello?.capabilities).toEqual(["localhost_tunnel", "deflate", "device_rpc"]);
    expect(hello?.deviceCapabilities).toEqual(["clipboard", "open_url"]);
    expect(hello?.client.kind).toBe("desktop_app");
    expect(hello?.client.deviceName).toBe(CLIENT.deviceName);
    f.connection.close();
  });

  it("without device methods the hello does not carry device_rpc", async () => {
    const quiet: ProtocolContribution = { id: "test.quiet", capabilities: ["device_rpc"], deviceCapabilities: ["clipboard"] };
    const f = await connect([CORE_PROTOCOL, quiet]);
    expect(f.engine.connection.hello?.capabilities).toEqual(["localhost_tunnel", "deflate"]);
    expect(f.engine.connection.hello?.deviceCapabilities).toEqual(["clipboard"]);
    expect(f.protocol.deviceRpc.isEmpty).toBe(true);
    f.connection.close();
  });

  it("a device method, or a feature, registered twice fails naming it", () => {
    const again: ProtocolContribution = { id: "test.other", deviceMethods: [deviceMethod(RpcMethods.ClipboardCopy, () => ({ copied: false }))] };
    expect(() => new ProtocolRegistry([filesFeature(), again])).toThrow("device method registered twice: clipboard.copy");
    expect(() => new ProtocolRegistry([filesFeature(), filesFeature()])).toThrow("feature registered twice: test.files");
    const dispatcher = new DeviceRpcDispatcher();
    dispatcher.register({ method: "browser.open_url", handle: () => Promise.resolve({ kind: "unknown" }) });
    expect(() => dispatcher.register({ method: "browser.open_url", handle: () => Promise.resolve({ kind: "unknown" }) })).toThrow(
      "device method registered twice: browser.open_url",
    );
    expect(dispatcher.methods).toEqual(["browser.open_url"]);
  });

  it("only a method the client serves can be a device method", () => {
    expect(() => deviceMethod(RpcMethods.SessionList, () => ({ sessions: [], seq: 0 }))).toThrow("not a device method (x-callee: engine): session.list");
  });
});

describe("the dispatcher of device calls", () => {
  it("a registered method gets the engine, the method and the params, and its result goes back with the same id", async () => {
    const calls: DeviceCall<unknown>[] = [];
    const f = await connect([filesFeature(calls), gitFeature()]);
    const asked = f.engine.callClientMethod(f.engine.connection, RpcMethods.ClipboardCopy, { sessionId: SESSION, text: "hola" });
    await f.pipe.settle();
    const answer = await asked;
    const sent = f.engine.connection.sent.at(-1)?.message;
    expect(sent?.type === "rpc" && sent.id).toBe(answer?.id);
    expect(answer?.error).toBeUndefined();
    expect(answer?.result).toEqual(new Map([["copied", KoeValue.bool(true)]]));
    expect(calls.map((call) => [call.engineId, call.method, call.params])).toEqual([[OWN_ENGINE_ID, "clipboard.copy", { sessionId: SESSION, text: "hola" }]]);
    expect(calls[0]?.signal.aborted).toBe(false);
    f.connection.close();
  });

  it("a method nobody registered is unknown_method", async () => {
    const f = await connect([filesFeature()]);
    const asked = f.engine.callClient(f.engine.connection, "webview.screenshot", new Map());
    await f.pipe.settle();
    expect((await asked)?.error?.code).toBe("unknown_method");
    f.connection.close();
  });

  it("a handler that does not answer is internal after 10 s, and meanwhile events and other calls get through", async () => {
    let signal: AbortSignal | undefined;
    const f = await connect([
      filesFeature(),
      gitFeature((call) => {
        signal = call.signal;
        return new Promise(() => {});
      }),
    ]);
    const session = f.connection.session.value;
    const slow = f.engine.callClientMethod(f.engine.connection, RpcMethods.BrowserOpenUrl, { sessionId: SESSION, url: "https://koecode.ai" }, 60_000);
    await f.pipe.settle();
    // While it waits: an event is read, and another device call is answered.
    f.engine.emit({ type: "session.removed", sessionId: SESSION });
    const fast = f.engine.callClientMethod(f.engine.connection, RpcMethods.ClipboardCopy, { sessionId: SESSION, text: "hola" });
    await f.pipe.settle();
    expect((await fast)?.result).toEqual(new Map([["copied", KoeValue.bool(true)]]));
    const event = await session?.events[Symbol.asyncIterator]().next();
    expect(event?.value?.kind === "event" && event.value.frame.message.type).toBe("session.removed");

    await vi.advanceTimersByTimeAsync(DEVICE_RPC_TIMEOUT_MS - 1);
    await f.pipe.settle();
    expect(signal?.aborted).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    await f.pipe.settle();
    const answer = await slow;
    expect(answer?.error).toEqual({ code: "internal", message: "device did not answer in time" });
    expect(signal?.aborted).toBe(true);
    expect(f.connection.state.value.kind).toBe("connected");
    f.connection.close();
  });

  it("a handler that fails is internal with its message, and the connection stays open", async () => {
    const f = await connect([gitFeature(() => Promise.reject(new Error("no browser")))]);
    const asked = f.engine.callClientMethod(f.engine.connection, RpcMethods.BrowserOpenUrl, { sessionId: SESSION, url: "https://koecode.ai" });
    await f.pipe.settle();
    expect((await asked)?.error).toEqual({ code: "internal", message: "no browser" });
    expect(f.connection.state.value.kind).toBe("connected");
    expect(f.engine.openConnections).toHaveLength(1);
    f.connection.close();
  });

  it("a typed handler answers invalid_params to params it cannot read, and the code of the error it throws", async () => {
    let handled = 0;
    const strict: ProtocolContribution = {
      id: "test.strict",
      deviceMethods: [
        deviceMethod(RpcMethods.ClipboardCopy, () => {
          handled++;
          throw new DeviceRpcError("invalid_params", "text is empty");
        }),
      ],
    };
    const f = await connect([strict]);
    const unreadable = f.engine.callClient(f.engine.connection, "clipboard.copy", new Map([["text", KoeValue.int(3)]]));
    await f.pipe.settle();
    expect((await unreadable)?.error?.code).toBe("invalid_params");
    expect(handled).toBe(0);
    const refused = f.engine.callClientMethod(f.engine.connection, RpcMethods.ClipboardCopy, { sessionId: SESSION, text: "" });
    await f.pipe.settle();
    expect((await refused)?.error).toEqual({ code: "invalid_params", message: "text is empty" });
    expect(handled).toBe(1);
    f.connection.close();
  });
});
