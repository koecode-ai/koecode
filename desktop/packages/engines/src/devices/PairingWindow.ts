/*
 * «Vincular dispositivo» on the own engine: the Mac's `EnginePairingModel`. The sheet asks the engine for a pairing
 * window (`pairing.open`), shows its PIN until it expires and closes by itself once a new device appears in
 * `device.list`. Closing the sheet without pairing sends one `pairing.close`.
 *
 * There is one model for the app, shared by every sheet: the engine has a single window, so two sheets (Settings', the
 * welcome's, the sidebar indicator's) show the same PIN and the window closes when the last one goes. The engine sends
 * no event when a device pairs, so the model polls `device.list` while a sheet is open.
 *
 * Every call goes through the dispatcher's `request` on the own engine:
 * linking, listing and revoking devices are the own engine's, where the app is not a `device`.
 *
 * Use pairing.open as the authority for both the PIN and the complete link. A listener change invalidates
 * that snapshot. Tunnel events omit the private address, so compare it privately before replacing a code.
 */
import { type CallError, OWN_ENGINE_ID, PairingLink, type ReadonlyState, type SessionEvent, StateValue } from "@koe/koewire-client";
import type { ActionResult } from "@koe/state";
import { type PairedDevice, type RemoteState, type RpcMethod, RpcMethods } from "@koecode/koewire";

/** The engine's pairing window as `pairing.open` gives it, with what the sheet shows of its link. */
export interface OpenPairingWindow {
  readonly pin: string;
  readonly relayState?: RemoteState | undefined;
  /** The `koecode://pair?…` link, exactly as the engine gave it: the QR's content and «Copiar enlace»'s. */
  readonly link: string;
  /** Milliseconds since 1970. */
  readonly expiresAt: number;
  /** The link's `h`: where a phone that types the PIN connects. Empty when the link does not read. */
  readonly hosts: readonly string[];
  /** The link's `p`; null when the link does not read. */
  readonly port: number | null;
  /**
   * Whether the link carries the engine's remote access address (`tc`): the code then works outside this network too.
   * Only whether it does: the address itself is never shown.
   */
  readonly remoteAccess: boolean;
}

export type PairingWindowPhase =
  /** No sheet is open. */
  | { readonly kind: "idle" }
  /** Asking the engine for a window. */
  | { readonly kind: "opening" }
  /** The own engine is not connected (starting, or with an error): no PIN; asked for again once it connects. */
  | { readonly kind: "no_engine" }
  | { readonly kind: "open"; readonly window: OpenPairingWindow }
  /** The window expired without a device: no PIN, and no new window until «Nuevo código». */
  | { readonly kind: "expired" }
  /**
   * `pairing.open` (or the `device.list` before it) was refused, not answered in time, or unreadable: no PIN,
   * «Reintentar».
   */
  | { readonly kind: "failed"; readonly error: CallError }
  /** A new device paired during this sheet's window. */
  | { readonly kind: "paired"; readonly deviceName: string };

const IDLE: PairingWindowPhase = Object.freeze({ kind: "idle" });
const OPENING: PairingWindowPhase = Object.freeze({ kind: "opening" });
const NO_ENGINE: PairingWindowPhase = Object.freeze({ kind: "no_engine" });
const EXPIRED: PairingWindowPhase = Object.freeze({ kind: "expired" });

/** What the model asks of the app: the dispatcher's `request`, on the own engine. */
export interface OwnEngineCalls {
  request<P, R>(method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
  /** Hears the own engine's events; without it the model does not follow its remote access. */
  onEvent?(handler: (event: SessionEvent) => void): () => void;
}

/** The own engine through the app's dispatcher, and its events when `events` (the app's `onEvent`) is given. */
export function ownEngineCalls(
  dispatcher: {
    request<P, R>(target: string, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
  },
  events?: (engineId: typeof OWN_ENGINE_ID, handler: (engineId: string, event: SessionEvent) => void) => () => void,
): OwnEngineCalls {
  return {
    request: (method, params) => dispatcher.request(OWN_ENGINE_ID, method, params),
    ...(events === undefined ? {} : { onEvent: (handler: (event: SessionEvent) => void) => events(OWN_ENGINE_ID, (_, event) => handler(event)) }),
  };
}

export interface PairingWindowOptions {
  /** The clock the expiry and the pairing date are measured with (`Date.now` unless said). */
  readonly now?: () => number;
  /** How often, while a sheet is open, the model looks for a new device, the expiry or the engine (1 s unless said). */
  readonly pollIntervalMs?: number;
  readonly logger?: (event: string, fields?: Readonly<Record<string, unknown>>) => void;
}

/**
 * A margin for the clocks of the engine and the app when telling a device of this window from an older one (the same
 * computer, but not the same read).
 */
const CLOCK_MARGIN_MS = 2_000;

/**
 * The `h` and `p` of a link, and whether it carries a remote access address; nothing when it does not read (the link
 * is never logged: it carries the token and the address).
 */
export function linkAddresses(link: string): { hosts: readonly string[]; port: number | null; remoteAccess: boolean } {
  try {
    const parsed = PairingLink.parse(link);
    return { hosts: parsed.hosts, port: parsed.port, remoteAccess: parsed.tailcat !== undefined };
  } catch {
    return { hosts: [], port: null, remoteAccess: false };
  }
}

/** The link's remote access address (`tc`); undefined when it has none or does not read. Never shown nor logged. */
function linkTailcat(link: string): string | undefined {
  try {
    return PairingLink.parse(link).tailcat;
  } catch {
    return undefined;
  }
}

export class PairingWindowModel {
  readonly phase: ReadonlyState<PairingWindowPhase>;

  private readonly current = new StateValue<PairingWindowPhase>(IDLE);
  private readonly calls: OwnEngineCalls;
  private readonly now: () => number;
  private readonly pollIntervalMs: number;
  private readonly logger: (event: string, fields?: Readonly<Record<string, unknown>>) => void;

  /** How many sheets show the model now. */
  private holders = 0;
  /** Changes when the first sheet opens and when the last one closes: work of a closed sheet sees it and stops. */
  private generation = 0;
  /** The devices the engine had before this sheet's first window: one not among them paired during the sheet. */
  private baseline: ReadonlySet<string> | null = null;
  private openedAt: number | null = null;
  /** The link of the window of this sheet that may be open in the engine (none after a device paired with it). */
  private openLink: string | null = null;
  private opening: Promise<void> | null = null;
  private poll: ReturnType<typeof setInterval> | null = null;
  private checking = false;
  /** Stops hearing the own engine's events (while a sheet is open). */
  private stopEvents: (() => void) | null = null;
  /** A `remote.status` after a `remote.changed` is on its way; another event while it is asks once more after it. */
  private remoteCheck: Promise<void> | null = null;
  private remoteCheckAgain = false;
  private directChanged = false;
  private remoteChanged = false;

  constructor(calls: OwnEngineCalls, o: PairingWindowOptions = {}) {
    this.calls = calls;
    this.now = o.now ?? Date.now;
    this.pollIntervalMs = o.pollIntervalMs ?? 1_000;
    this.logger = o.logger ?? (() => {});
    this.phase = this.current;
  }

  /** The open window, while its PIN is valid to show. */
  get window(): OpenPairingWindow | null {
    const phase = this.current.value;
    return phase.kind === "open" ? phase.window : null;
  }

  /** Whether «Nuevo código» (or «Reintentar») can ask for another window now. */
  get canRenew(): boolean {
    const kind = this.current.value.kind;
    return kind === "open" || kind === "expired" || kind === "failed";
  }

  /** Time left before the window expires, at the model's clock; null without a window. */
  remainingMs(): number | null {
    const window = this.window;
    return window === null ? null : Math.max(0, window.expiresAt - this.now());
  }

  /**
   * A sheet appeared. The first one asks for a window; the others show the same. The function returned is the sheet
   * going away (it does nothing after its first call).
   */
  hold(): () => void {
    this.holders += 1;
    if (this.holders === 1) {
      this.generation += 1;
      this.current.set(OPENING);
      this.openWindow();
      this.startPolling();
      this.stopEvents = this.calls.onEvent?.((event) => this.hear(event)) ?? null;
    }
    let released = false;
    return () => {
      if (released) return;
      released = true;
      this.release();
    };
  }

  /** «Nuevo código» and «Reintentar»: another `pairing.open`, which replaces the engine's window (PIN and token). */
  renew(): void {
    if (this.holders === 0 || !this.canRenew) return;
    this.current.set(OPENING);
    this.openWindow();
  }

  /**
   * One step of the poll: the expiry, a new device, or the engine connecting again. The poll calls it every
   * `pollIntervalMs` while a sheet is open; the tests may call it too.
   */
  async tick(): Promise<void> {
    const phase = this.current.value;
    if (phase.kind === "no_engine") {
      this.openWindow();
    } else if (phase.kind === "open") {
      if (this.now() >= phase.window.expiresAt) {
        this.current.set(EXPIRED);
        return;
      }
      await this.checkForNewDevice();
    }
  }

  // --- The sheets ------------------------------------------------------------------------------------

  /** With the last sheet gone, a window of this sheet that may still be open gets one `pairing.close`. */
  private release(): void {
    if (this.holders === 0) return;
    this.holders -= 1;
    if (this.holders > 0) return;
    this.generation += 1;
    this.stopPolling();
    this.stopEvents?.();
    this.stopEvents = null;
    if (this.openLink !== null) {
      this.closeWindow(this.openLink);
      this.openLink = null;
    }
    this.current.set(IDLE);
    this.baseline = null;
    this.openedAt = null;
  }

  private startPolling(): void {
    this.stopPolling();
    this.poll = setInterval(() => void this.tick(), this.pollIntervalMs);
  }

  private stopPolling(): void {
    if (this.poll !== null) clearInterval(this.poll);
    this.poll = null;
  }

  // --- The engine ------------------------------------------------------------------------------------

  private hear(event: SessionEvent): void {
    if (event.kind !== "event") return;
    const message = event.frame.message;
    const phase = this.current.value;
    const unavailable = phase.kind === "failed" && phase.error.code === "unavailable";
    if (message.type === "local_network.changed") {
      if (phase.kind === "opening") this.directChanged = true;
      if (phase.kind === "open" || (unavailable && message.status.tcp.state === "listening")) this.renew();
      return;
    }
    if (message.type !== "remote.changed") return;
    if (phase.kind === "opening") this.remoteChanged = true;
    // A tunnel waiting for the first device needs pairing.open itself to start.
    if (unavailable && message.enabled && (message.state === "running" || message.reason?.code === "remote_waiting_for_device")) this.renew();
    if (phase.kind === "open") this.checkTunnel();
  }

  private checkTunnel(): void {
    if (this.remoteCheck !== null) {
      this.remoteCheckAgain = true;
      return;
    }
    this.remoteCheck = this.checkRemoteAddress().finally(() => {
      this.remoteCheck = null;
      if (this.remoteCheckAgain) {
        this.remoteCheckAgain = false;
        this.checkTunnel();
      }
    });
  }

  private async checkRemoteAddress(): Promise<void> {
    if (this.current.value.kind !== "open") return;
    const generation = this.generation;
    const window = this.window;
    if (window?.relayState === "starting") {
      const updated = await this.calls.request(RpcMethods.PairingOpen, { refreshLink: window.link });
      if (updated.kind !== "done" || generation !== this.generation || window !== this.window) return;
      const { pin, link, expiresAt, relayState } = updated.value;
      this.current.set({ kind: "open", window: { pin, link, expiresAt, relayState, ...linkAddresses(link) } });
      this.remoteCheckAgain = relayState === "starting";
      return;
    }
    const result = await this.calls.request(RpcMethods.RemoteStatus, {});
    if (result.kind !== "done") {
      this.logger("pairing_window_remote_status_failed", { result: result.kind });
      return;
    }
    const phase = this.current.value;
    if (generation !== this.generation || phase.kind !== "open" || window !== phase.window || this.remoteCheckAgain) return;
    const address = result.value.status.address;
    if (address === linkTailcat(phase.window.link)) return;
    this.logger("pairing_window_renewed_for_remote_access");
    this.renew();
  }

  private openWindow(): void {
    if (this.opening !== null) return;
    const generation = this.generation;
    this.opening = this.runOpen(generation).finally(() => {
      this.opening = null;
      // A sheet reopened while the last one's window was on its way: ask again for it.
      if (this.holders > 0 && this.current.value.kind === "opening") this.openWindow();
    });
  }

  private async runOpen(generation: number): Promise<void> {
    if (this.baseline === null) {
      const listed = await this.calls.request(RpcMethods.DeviceList, {});
      if (generation !== this.generation) return;
      if (listed.kind !== "done") return this.notOpened(listed);
      this.baseline = new Set(listed.value.devices.map((device) => device.deviceId));
    }
    this.directChanged = false;
    this.remoteChanged = false;
    const opened = await this.calls.request(RpcMethods.PairingOpen, {});
    if (generation !== this.generation) {
      // The sheet closed while the engine opened the window: close it, unless another sheet is already asking for
      // one (its `pairing.open` replaces this window).
      if (opened.kind === "done" && this.holders === 0) this.closeWindow(opened.value.link);
      return;
    }
    if (opened.kind === "done") this.openLink = opened.value.link;
    // The listener was sampled before the engine waited for its tunnel. Stay in opening so finally asks again.
    if (this.directChanged) return;
    if (opened.kind !== "done") return this.notOpened(opened);
    const { pin, link, expiresAt, relayState } = opened.value;
    this.openedAt = this.now();
    this.current.set({ kind: "open", window: { pin, link, expiresAt, relayState, ...linkAddresses(link) } });
    if (relayState === "starting" || this.remoteChanged) this.checkTunnel();
  }

  private notOpened(result: Exclude<ActionResult<unknown>, { kind: "done" }>): void {
    switch (result.kind) {
      // The own engine lets this app pair: `unavailable` is that it has not said who the app is yet.
      case "unavailable":
      case "not_connected":
        this.current.set(NO_ENGINE);
        return;
      case "failed":
        this.logger("pairing_window_open_failed", { error: result.error.kind, code: result.error.code ?? null });
        // A connection that dropped on the way is an engine not connected: asked for again once it is.
        this.current.set(result.error.kind === "disconnected" ? NO_ENGINE : { kind: "failed", error: result.error });
        return;
    }
  }

  /** Closes the window of `link` alone: another client's may have replaced it. */
  private closeWindow(link: string): void {
    void this.calls.request(RpcMethods.PairingClose, { link }).then((result) => {
      if (result.kind !== "done") this.logger("pairing_window_close_failed", { result: result.kind });
    });
  }

  /** A device that is not in the baseline and paired after this window opened is this sheet's. */
  private async checkForNewDevice(): Promise<void> {
    const baseline = this.baseline;
    const openedAt = this.openedAt;
    if (this.checking || baseline === null || openedAt === null) return;
    this.checking = true;
    const generation = this.generation;
    try {
      const listed = await this.calls.request(RpcMethods.DeviceList, {});
      if (generation !== this.generation || this.current.value.kind !== "open") return;
      if (listed.kind !== "done") {
        if (listed.kind === "not_connected" || (listed.kind === "failed" && listed.error.kind === "disconnected")) this.current.set(NO_ENGINE);
        return;
      }
      const device = newDevice(listed.value.devices, baseline, openedAt - CLOCK_MARGIN_MS);
      if (device === undefined) return;
      // The engine closed the window with it.
      this.openLink = null;
      this.current.set({ kind: "paired", deviceName: device.name });
    } finally {
      this.checking = false;
    }
  }
}

/** The first device of `devices` not in `baseline` that paired at `since` or later. */
export function newDevice(devices: readonly PairedDevice[], baseline: ReadonlySet<string>, since: number): PairedDevice | undefined {
  return devices.find((device) => !baseline.has(device.deviceId) && device.pairedAt >= since);
}
