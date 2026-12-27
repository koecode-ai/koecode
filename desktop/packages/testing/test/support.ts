import type { EngineId, TransportTarget, EngineTransport, TransportEvent } from "@koe/koewire-client";
import {
  type Frame,
  type Message,
  type Rpc,
  type RpcMethod,
  type RpcOutcome,
  type RpcResult,
  decodeFrame,
  encodeFrame,
  frameOf,
  rpcCall,
  rpcOutcome,
} from "@koecode/koewire";

/**
 * A bare KoeWire client for the tests of the fake engine and of the transports: it decodes what arrives and
 * lets the test wait for it. (The real client, `KoeWireSession`, is `@koe/koewire-client`'s.)
 */
export class TestClient {
  readonly events: TransportEvent[] = [];
  readonly frames: Frame[] = [];
  private readonly waiters: (() => void)[] = [];
  private callIds = 0;
  private taken = 0;

  readonly transport: EngineTransport;
  readonly engineId: EngineId;

  constructor(transport: EngineTransport, engineId: EngineId) {
    this.transport = transport;
    this.engineId = engineId;
  }

  async open(target: TransportTarget, headers?: Record<string, string>): Promise<void> {
    await this.transport.open(this.engineId, target, {
      ...(headers === undefined ? {} : { headers }),
      onEvent: (event) => {
        this.events.push(event);
        if (event.type === "frame") {
          const decoded = decodeFrame(event.data);
          if (!decoded.ok) throw decoded.error;
          this.frames.push(decoded.frame);
        }
        for (const waiter of this.waiters.splice(0)) waiter();
      },
    });
  }

  /** The kinds of what arrived, in order: `opened`, each frame's type, `closed:<reason kind>`. */
  get log(): string[] {
    let frame = 0;
    return this.events.map((e) => (e.type === "frame" ? this.frames[frame++]!.message.type.toString() : e.type === "closed" ? `closed:${e.reason.kind}` : e.type));
  }

  get closed(): Extract<TransportEvent, { type: "closed" }> | undefined {
    return this.events.find((e) => e.type === "closed");
  }

  /** Waits until `check` gives something (looking again after each event); fails after `timeoutMs`. */
  async until<T>(check: () => T | undefined | null | false, timeoutMs = 5_000): Promise<T> {
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      const found = check();
      if (found !== undefined && found !== null && found !== false) return found;
      const left = deadline - Date.now();
      if (left <= 0) throw new Error(`TestClient(${this.engineId}): timed out; got ${JSON.stringify(this.log)}`);
      await new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, left);
        this.waiters.push(() => {
          clearTimeout(timer);
          resolve();
        });
      });
    }
  }

  /** The next frame of `type` not yet taken by a `next`. */
  async next<T extends Message["type"]>(type: T): Promise<Extract<Message, { type: T }>> {
    return this.until(() => {
      for (let i = this.taken; i < this.frames.length; i++) {
        const message = this.frames[i]!.message;
        if (message.type === type) {
          this.taken = i + 1;
          return message as Extract<Message, { type: T }>;
        }
      }
      return undefined;
    });
  }

  untilClosed(): Promise<Extract<TransportEvent, { type: "closed" }>> {
    return this.until(() => this.closed);
  }

  send(message: Message): Promise<void> {
    return this.transport.send(this.engineId, encodeFrame(frameOf(message)));
  }

  /** `auth_status` → `hello` → `welcome`. */
  async hello(o: { capabilities?: Extract<Message, { type: "hello" }>["capabilities"]; protocolVersion?: number } = {}) {
    await this.until(() => this.frames.some((f) => f.message.type === "auth_status"));
    await this.send({
      type: "hello",
      protocolVersion: o.protocolVersion ?? 5,
      minProtocolVersion: 5,
      client: { kind: "desktop_app", deviceName: "test", appVersion: "0.0.0" },
      ...(o.capabilities === undefined ? {} : { capabilities: o.capabilities }),
    });
    return this.next("welcome");
  }

  /** Calls and waits for the `rpc_result` of that call. */
  async callRaw(rpc: Omit<Rpc, "type" | "id">): Promise<RpcResult> {
    const id = `t${++this.callIds}`;
    await this.send({ type: "rpc", id, ...rpc });
    return this.until(() => this.frames.map((f) => f.message).find((m): m is RpcResult => m.type === "rpc_result" && m.id === id));
  }

  async call<P, R>(method: RpcMethod<P, R>, params: P): Promise<RpcOutcome<R>> {
    const { type: _type, id: _id, ...rpc } = rpcCall("", method, params);
    return rpcOutcome(await this.callRaw(rpc), method);
  }

  /** The result of a call that must succeed. */
  async ok<P, R>(method: RpcMethod<P, R>, params: P): Promise<R> {
    const outcome = await this.call(method, params);
    if (outcome.kind !== "ok") throw new Error(`${method.name}: ${outcome.kind}: ${outcome.error.message}`);
    return outcome.result;
  }

  /** The events (frames with `seq`) that arrived, as `seq:type`. */
  get seqs(): string[] {
    return this.frames.filter((f) => f.seq !== undefined).map((f) => `${f.seq}:${f.message.type.toString()}`);
  }
}
