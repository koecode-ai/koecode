/*
 * An engine's remote access on the fake engine: `remote.status`, `remote.set`, `remote.rotate`, `remote.tailcat`,
 * `remote.forward`, `remote.forward_key` and `remote.forward_close`, and the `remote.changed` event, as the engine
 * answers them
 * (engine/internal/remote): the setting survives turning it off and on with the same address, a rotation gives a new
 * one, forwards are only for the own engine's socket, and each client identity has its own forward key, the first one
 * taking the engine's. Every call is recorded. Nothing here ships in the app.
 */
import { type FakeDomain, type FakeEngine, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import { type Relay, type RemoteState, type RemoteStatus, RpcMethods, type Text } from "@koecode/koewire";

export interface FakeRemoteAccessOptions {
  /** The user's setting (on unless said). */
  readonly enabled?: boolean;
  readonly relay?: Relay;
  readonly relayFixed?: boolean;
  /** Where it stands while on (`running` unless said); `off` while on is an engine that waits for a device to pair. */
  readonly state?: RemoteState;
  /** Why it is `failed`, or what `starting` waits for. */
  readonly reason?: Text;
  /** The engine's address while running. */
  readonly address?: string;
  /** The engine's own Tailcat client key, which its forwards present. */
  readonly forwardNodeKey?: string;
  /** The local port of the next forward (it grows by one per forward). */
  readonly firstPort?: number;
}

/** A forward the engine has open. */
export interface FakeForward {
  readonly forwardId: string;
  readonly address: string;
  readonly port: number;
  /** The client identity it was opened with, if any. */
  readonly identity?: string;
}

export const FAKE_NODE_KEY = `nodekey:${"5a".repeat(32)}`;

/** A client identity as the engine takes it: 64 lower-case hex characters. */
const IDENTITY = /^[0-9a-f]{64}$/;

let addresses = 0;

/** A new address of the alphabet of real ones (`tc` and base64url). */
export function fakeTailcatAddress(): string {
  addresses += 1;
  return `tcfake${addresses}${crypto.randomUUID().replaceAll("-", "")}`;
}

export class FakeRemoteAccess implements FakeDomain {
  readonly id = "remote-access";
  readonly methods: Record<string, FakeMethodHandler>;

  enabled: boolean;
  relay: Relay;
  relayFixed: boolean;
  state: RemoteState;
  reason: Text | undefined;
  address: string;
  forwardNodeKey: string;
  /** When set, `remote.set` answers it (and changes nothing). */
  setError: FakeRpcError | null = null;
  /** When set, `remote.forward` answers it (and opens nothing). */
  forwardError: FakeRpcError | null = null;
  /** When set, `remote.tailcat` answers it. */
  tailcatError: FakeRpcError | null = null;

  /** What each call received, in order. */
  statusCalls = 0;
  readonly sets: boolean[] = [];
  rotations = 0;
  /** The node keys `remote.tailcat` registered, in order. */
  readonly nodeKeys: string[] = [];
  /** The identities `remote.forward_key` was asked for, in order. */
  readonly forwardKeyCalls: string[] = [];
  /** Each identity's forward key: the first one takes {@link forwardNodeKey}. */
  readonly forwardKeys = new Map<string, string>();
  /** Every forward asked for, and the ids closed, in order. */
  readonly forwardsOpened: FakeForward[] = [];
  readonly forwardsClosed: string[] = [];

  onForward?: (forward: FakeForward) => void;
  private nextPort: number;
  private engine: FakeEngine | null = null;

  constructor(o: FakeRemoteAccessOptions = {}) {
    this.relay = o.relay ?? { kind: "koecode" };
    this.relayFixed = o.relayFixed ?? false;
    this.enabled = o.enabled ?? true;
    this.state = o.state ?? "running";
    this.reason = o.reason;
    this.address = o.address ?? fakeTailcatAddress();
    this.forwardNodeKey = o.forwardNodeKey ?? FAKE_NODE_KEY;
    this.nextPort = o.firstPort ?? 41_000;
    this.methods = {
      [RpcMethods.RemoteStatus.name]: fakeMethod(RpcMethods.RemoteStatus, () => {
        this.statusCalls += 1;
        return { status: this.status };
      }),
      [RpcMethods.RemoteSet.name]: fakeMethod(RpcMethods.RemoteSet, ({ enabled, relay }) => {
        if (enabled !== undefined) this.sets.push(enabled);
        if (this.setError !== null) return this.setError;
        if (relay && this.relayFixed) return new FakeRpcError("invalid_params", "fixed");
        if (relay) this.relay = relay;
        if (enabled !== undefined) this.enabled = enabled;
        this.changed();
        return { status: this.status };
      }),
      [RpcMethods.RemoteRotate.name]: fakeMethod(RpcMethods.RemoteRotate, () => {
        this.rotations += 1;
        this.address = fakeTailcatAddress();
        this.changed();
        return { status: this.status };
      }),
      [RpcMethods.RemoteTailcat.name]: fakeMethod(RpcMethods.RemoteTailcat, ({ nodeKey }) => {
        if (this.tailcatError !== null) return this.tailcatError;
        if (!/^nodekey:[0-9a-f]{64}$/.test(nodeKey)) return new FakeRpcError("invalid_params", "node_key is not a node key");
        this.nodeKeys.push(nodeKey);
        return this.running ? { address: this.address } : {};
      }),
      [RpcMethods.RemoteForward.name]: fakeMethod(RpcMethods.RemoteForward, ({ address, identity }) => {
        if (this.forwardError !== null) return this.forwardError;
        if (identity !== undefined && identity !== "" && !IDENTITY.test(identity)) return new FakeRpcError("invalid_params", "identity is not a SHA-256");
        const forward: FakeForward = { forwardId: crypto.randomUUID(), address, port: this.nextPort++, ...(identity === undefined || identity === "" ? {} : { identity }) };
        this.forwardsOpened.push(forward);
        this.onForward?.(forward);
        return { forwardId: forward.forwardId, port: forward.port };
      }),
      [RpcMethods.RemoteForwardKey.name]: fakeMethod(RpcMethods.RemoteForwardKey, ({ identity }) => {
        this.forwardKeyCalls.push(identity);
        if (!IDENTITY.test(identity)) return new FakeRpcError("invalid_params", "identity is not a SHA-256");
        return { nodeKey: this.forwardKeyOf(identity) };
      }),
      [RpcMethods.RemoteForwardClose.name]: fakeMethod(RpcMethods.RemoteForwardClose, ({ forwardId }) => {
        this.forwardsClosed.push(forwardId);
        return {};
      }),
    };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  /** `identity`'s forward key, made on first use: the first identity takes the engine's own. */
  forwardKeyOf(identity: string): string {
    let key = this.forwardKeys.get(identity);
    if (key === undefined) {
      key = this.forwardKeys.size === 0 ? this.forwardNodeKey : `nodekey:${(this.forwardKeys.size + 0xa0).toString(16).repeat(32)}`;
      this.forwardKeys.set(identity, key);
    }
    return key;
  }

  /** Whether devices can reach the engine through its address now. */
  get running(): boolean {
    return this.enabled && this.relay.kind !== "none" && this.state === "running";
  }

  /** What `remote.status` answers now. */
  get status(): RemoteStatus {
    return {
      enabled: this.enabled,
      relay: this.relay, relayFixed: this.relayFixed,
      state: this.enabled && this.relay.kind !== "none" ? this.state : "off",
      ...(this.enabled && this.reason !== undefined ? { reason: this.reason } : {}),
      ...(this.running ? { address: this.address } : {}),
      forwardNodeKey: this.forwardNodeKey,
    };
  }

  /** The forwards still open, oldest first. */
  get openForwards(): readonly FakeForward[] {
    return this.forwardsOpened.filter((f) => !this.forwardsClosed.includes(f.forwardId));
  }

  /** The tunnel comes to `state` (a relay that fails, one that is back, `off` waiting for a device…), as the engine tells it. */
  setState(state: RemoteState, reason?: Text): void {
    this.state = state;
    this.reason = reason;
    this.changed();
  }

  /** Another client (the CLI) turns it on or off, or rotates the address. */
  setEnabledElsewhere(enabled: boolean): void {
    this.enabled = enabled;
    this.changed();
  }

  rotateElsewhere(): void {
    this.address = fakeTailcatAddress();
    this.changed();
  }

  private changed(): void {
    const status = this.status;
    this.engine?.emit({
      type: "remote.changed",
      enabled: status.enabled,
      state: status.state,
      relay: this.relay, relayFixed: this.relayFixed,
      ...(status.reason === undefined ? {} : { reason: status.reason }),
    });
  }
}
