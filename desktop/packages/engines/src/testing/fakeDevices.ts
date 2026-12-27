/*
 * The own engine's pairing window and its paired devices on the fake engine: `pairing.open`, `pairing.close` and
 * `device.list` and `device.revoke` as the engine answers them (engine/internal/server/methods.go): one window at a time, a new
 * `pairing.open` replaces it with another PIN and token, and a device that pairs closes it. The engine sends no event
 * when a device pairs; {@link FakeDevices.pairDevice} plays the phone (`koecode client pair`). Nothing here ships in
 * the app.
 */
import { type FakeDomain, type FakeEngine, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import { type DeviceRoute, type PairedDevice, type PairingOpenResult, RpcMethods } from "@koecode/koewire";
import type { FakeLocalNetwork } from "./fakeLocalNetwork";
import type { FakeRemoteAccess } from "./fakeRemoteAccess";

/** The window the engine has open now. */
export interface FakeWindow {
  readonly pin: string;
  readonly token: string;
  readonly link: string;
  readonly expiresAt: number;
}

export interface FakeDevicesOptions {
  /** The link's `h` (the engine's `pairlink.DiscoverHosts`). */
  readonly hosts?: readonly string[];
  /** The link's `p`. */
  readonly port?: number;
  /** How long a window lasts (the engine's 5 minutes unless said). */
  readonly ttlMs?: number;
  /** The devices it already trusts. */
  readonly devices?: readonly PairedDevice[];
  /** The engine's remote access: while it runs, the link carries its address (`tc`), as the engine's does. */
  readonly remote?: FakeRemoteAccess;
  /** An engine that gives no PIN with its window (an empty `pin`), only the link. */
  readonly noPin?: boolean;
  /**
   * The engine's connections from the local network: while its port does not listen, a window has no PIN and its link
   * no hosts (`h`), as the engine's.
   */
  readonly localNetwork?: FakeLocalNetwork;
}

const FINGERPRINT = "ab".repeat(32);

export class FakeDevices implements FakeDomain {
  readonly id = "devices";
  /** Its handlers; a test may replace one (an engine that answers otherwise). */
  readonly methods: Record<string, FakeMethodHandler>;

  hosts: readonly string[];
  port: number;
  ttlMs: number;
  devices: PairedDevice[];
  remote: FakeRemoteAccess | undefined;
  localNetwork: FakeLocalNetwork | undefined;
  /** Whether its windows come without a PIN. */
  noPin: boolean;
  /** When set, `pairing.open` answers it. */
  openError: FakeRpcError | null = null;
  /** When set, `device.revoke` answers it (and revokes nothing). */
  revokeError: FakeRpcError | null = null;
  /** The device ids `device.revoke` was asked for, in order. */
  readonly revokes: string[] = [];

  /** The open window; null when none is (never opened, closed, used, or expired). */
  get window(): FakeWindow | null {
    if (this.current !== null && this.clock() >= this.current.expiresAt) this.current = null;
    return this.current;
  }

  /** How many `pairing.open` and `pairing.close` the engine received. */
  opens = 0;
  closes = 0;
  /** Every window the engine opened, oldest first. */
  readonly windows: FakeWindow[] = [];

  private current: FakeWindow | null = null;
  private engine: FakeEngine | null = null;

  constructor(o: FakeDevicesOptions = {}) {
    this.hosts = o.hosts ?? ["192.168.1.20", "laptop.local"];
    this.port = o.port ?? 8765;
    this.ttlMs = o.ttlMs ?? 5 * 60_000;
    this.devices = [...(o.devices ?? [])];
    this.remote = o.remote;
    this.localNetwork = o.localNetwork;
    this.noPin = o.noPin ?? false;
    this.methods = {
      [RpcMethods.PairingOpen.name]: fakeMethod(RpcMethods.PairingOpen, (): PairingOpenResult | FakeRpcError => {
        this.opens += 1;
        if (this.openError !== null) return this.openError;
        if (this.localNetwork && !this.localNetwork.listening && this.remote && !this.remote.running) {
          return new FakeRpcError("unavailable");
        }
        const window = this.openWindow();
        return { pin: window.pin, link: window.link, expiresAt: window.expiresAt, relayState: this.remote?.running ? "running" : "off" };
      }),
      [RpcMethods.PairingClose.name]: fakeMethod(RpcMethods.PairingClose, ({ link }) => {
        this.closes += 1;
        if (link === undefined || link === this.current?.link) this.current = null;
        return {};
      }),
      [RpcMethods.DeviceList.name]: fakeMethod(RpcMethods.DeviceList, () => ({ devices: this.devices })),
      // The engine forgets the device and closes its connections; one it does not have is `not_found`.
      [RpcMethods.DeviceRevoke.name]: fakeMethod(RpcMethods.DeviceRevoke, ({ deviceId }) => {
        this.revokes.push(deviceId);
        if (this.revokeError !== null) return this.revokeError;
        if (!this.devices.some((device) => device.deviceId === deviceId)) return new FakeRpcError("not_found", "no such device");
        this.devices = this.devices.filter((device) => device.deviceId !== deviceId);
        return {};
      }),
    };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  /**
   * A phone pairs with the open window, by its token or its PIN (`koecode client pair`): it becomes a device, and the
   * window closes. Without an open window, or with a token or PIN not of it, `pairing_closed` (as the engine).
   */
  pairDevice(name: string, by: { token: string } | { pin: string }): PairedDevice {
    const window = this.window;
    if (window === null || ("token" in by ? by.token !== window.token : by.pin !== window.pin)) {
      throw new FakeRpcError("pairing_closed", "no pairing window open");
    }
    this.current = null;
    const device: PairedDevice = { deviceId: crypto.randomUUID(), name, pairedAt: this.clock(), connected: true };
    this.devices = [...this.devices, device];
    return device;
  }

  /** Another client revokes a device (`koecode devices revoke`), or it connects or goes. */
  forget(deviceId: string): void {
    this.devices = this.devices.filter((device) => device.deviceId !== deviceId);
  }

  /** A device connects or goes; one that goes has no route any more (the engine gives it only while connected). */
  setConnected(deviceId: string, connected: boolean, route?: DeviceRoute): void {
    this.devices = this.devices.map((device) => {
      if (device.deviceId !== deviceId) return device;
      const { route: _was, ...rest } = device;
      return connected && route !== undefined ? { ...rest, connected, route } : { ...rest, connected };
    });
  }

  private clock(): number {
    return this.engine?.clock() ?? Date.now();
  }

  private openWindow(): FakeWindow {
    // Without its port on the local network the engine gives no PIN, and its link no hosts.
    const port = this.localNetwork?.listening ?? true;
    const pin = this.noPin || !port ? "" : String(Math.floor(Math.random() * 1_000_000)).padStart(6, "0");
    const token = crypto.randomUUID().replaceAll("-", "");
    const name = this.engine?.engine.engineName ?? "engine";
    const hosts = port ? this.hosts : [];
    const query = [`h=${hosts.map(encodeURIComponent).join(",")}`, `p=${this.port}`, `fp=${FINGERPRINT}`, `t=${token}`, `n=${encodeURIComponent(name)}`];
    // The engine adds its address last, and only while devices can reach it that way.
    if (this.remote?.running === true) query.push(`tc=${encodeURIComponent(this.remote.address)}`);
    const window: FakeWindow = { pin, token, link: `koecode://pair?${query.join("&")}`, expiresAt: this.clock() + this.ttlMs };
    this.current = window;
    this.windows.push(window);
    return window;
  }
}
