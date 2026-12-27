/*
 * An engine's connections from the local network on the fake engine: `local_network.status`, `local_network.set` and
 * the `local_network.changed` event, as the engine answers them (engine/cmd/koecode/serve_tcp.go, internal/localnet):
 * off by default, so its TCP port does not listen; on, the port listens (or waits for its address, `awaiting_port`,
 * when another program holds it). Only a local client may change it. With it, the windows of
 * {@link FakeDevices} carry a PIN only while the port listens. Every call is recorded. Nothing here ships in the app.
 */
import { type FakeDomain, type FakeEngine, type FakeMethodHandler, type FakeRpcError, fakeMethod } from "@koe/testing";
import { type LocalNetworkStatus, RpcMethods, type TcpStatus } from "@koecode/koewire";

export interface FakeLocalNetworkOptions {
  /** The user's setting (off unless said, as the engine's default). */
  readonly enabled?: boolean;
  readonly addresses?: LocalNetworkStatus["addresses"];
  readonly additionalAddress?: string;
  /** The address of its port (`:8765` unless said). */
  readonly address?: string;
  /** Another program holds the address: turned on, the port waits (`awaiting_port`). */
  readonly portTaken?: boolean;
}

export class FakeLocalNetwork implements FakeDomain {
  readonly id = "local-network";
  readonly methods: Record<string, FakeMethodHandler>;

  enabled: boolean;
  addresses: NonNullable<LocalNetworkStatus["addresses"]>;
  additionalAddress: string;
  address: string;
  portTaken: boolean;
  /** When set, `local_network.set` answers it (and changes nothing). */
  setError: FakeRpcError | null = null;

  /** What each call received, in order. */
  statusCalls = 0;
  readonly sets: boolean[] = [];

  private engine: FakeEngine | null = null;

  constructor(o: FakeLocalNetworkOptions = {}) {
    this.addresses = o.addresses ?? [];
    this.additionalAddress = o.additionalAddress ?? "";
    this.enabled = o.enabled ?? false;
    this.address = o.address ?? ":8765";
    this.portTaken = o.portTaken ?? false;
    this.methods = {
      [RpcMethods.LocalNetworkStatus.name]: fakeMethod(RpcMethods.LocalNetworkStatus, () => {
        this.statusCalls += 1;
        return { status: this.status() };
      }),
      [RpcMethods.LocalNetworkSet.name]: fakeMethod(RpcMethods.LocalNetworkSet, ({ enabled, additionalAddress }) => {
        if (enabled !== undefined) this.sets.push(enabled);
        if (this.setError !== null) return this.setError;
        if (enabled !== undefined) this.enabled = enabled;
        if (additionalAddress !== undefined) this.additionalAddress = additionalAddress;
        this.changed();
        return { status: this.status() };
      }),
    };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  /** Whether the port listens: what gives a pairing window its PIN. */
  get listening(): boolean {
    return this.enabled && !this.portTaken;
  }

  /** Where the port stands, as `engine.tcp_status` says it. */
  tcp(): TcpStatus {
    if (!this.enabled) return { state: "off", address: this.address };
    if (this.portTaken) return { state: "awaiting_port", address: this.address };
    return { state: "listening", address: this.address };
  }

  status(): LocalNetworkStatus {
    return { enabled: this.enabled, tcp: this.tcp(), addresses: this.enabled ? this.addresses : [], additionalAddress: this.additionalAddress };
  }

  /** Another client changes the setting (`koecode local-network on`): the clients hear `local_network.changed`. */
  setFromElsewhere(enabled: boolean): void {
    this.enabled = enabled;
    this.changed();
  }

  private changed(): void {
    this.engine?.emit({ type: "local_network.changed", status: this.status() });
  }
}
