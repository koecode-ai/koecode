/*
 * The devices paired with the own engine: the Mac's `EngineDevicesModel`. The list of Settings › Devices, its
 * «Estado de conexión» and the sidebar's indicator, all from `device.list`, and unpairing with `device.revoke`.
 *
 * The engine sends no event when a device pairs, connects or goes, so while a view shows the model (`hold()`) it asks
 * `device.list` again every `pollIntervalMs`. One model for the app, so the sidebar and Settings share one poll.
 * Answers are applied in the order they were asked: a list asked after a revoke never loses to one asked before it.
 *
 * Every call goes through the dispatcher's `request` on the own engine (see `OwnEngineCalls`).
 */
import { type CallError, type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { ActionResult } from "@koe/state";
import type { TextKey } from "@koe/texts";
import { type ClientInfo, type PairedDevice, RpcMethods } from "@koecode/koewire";
import type { OwnEngineCalls } from "./PairingWindow";

export type DevicesLoad =
  /** No answer yet. */
  | "loading"
  /** The own engine is not connected (starting, or with an error): no list, not even the last one. */
  | "no_engine"
  /** `device.list` failed (refused, no answer in time, unreadable): no list. */
  | "failed"
  | "loaded";

/** Why an unpairing did not happen. `not_found` (someone else revoked it first) is not one: the list just refreshes. */
export type RevokeFailure =
  | { readonly kind: "failed"; readonly error: CallError }
  | { readonly kind: "not_connected" };

export interface DevicesView {
  readonly load: DevicesLoad;
  /** The engine's devices at the last `device.list`; empty unless `loaded`. */
  readonly devices: readonly PairedDevice[];
  /** The last unpairing that failed, until the next one or until dismissed. */
  readonly failure: RevokeFailure | null;
  /** An unpairing is on its way. */
  readonly revoking: boolean;
}

/**
 * The Mac's `DeviceConnectionState`: what the sidebar's indicator and «Estado de conexión» say. `connecting` is in the
 * Mac's indicator (DeviceConnectionIndicator.swift) but, as there, `connectionState` never gives it: the engine's
 * device list has no «connecting» (EngineDevicesModel.swift).
 */
export type DeviceConnectionState =
  | { readonly kind: "not_paired" }
  | { readonly kind: "disconnected" }
  | { readonly kind: "connecting" }
  | { readonly kind: "connected"; readonly name: string }
  | { readonly kind: "connected_multiple"; readonly count: number };

export interface PairedDevicesOptions {
  /** How often the list is asked for again while a view shows it (2 s unless said). */
  readonly pollIntervalMs?: number;
  readonly logger?: (event: string, fields?: Readonly<Record<string, unknown>>) => void;
}

const INITIAL: DevicesView = Object.freeze({ load: "loading", devices: [], failure: null, revoking: false });

export class PairedDevicesModel {
  readonly view: ReadonlyState<DevicesView>;

  private readonly current = new StateValue<DevicesView>(INITIAL);
  private readonly calls: OwnEngineCalls;
  private readonly pollIntervalMs: number;
  private readonly logger: (event: string, fields?: Readonly<Record<string, unknown>>) => void;

  private holders = 0;
  private poll: ReturnType<typeof setInterval> | null = null;
  private nextRequest = 0;
  private appliedRequest = -1;
  private inFlight = 0;

  constructor(calls: OwnEngineCalls, o: PairedDevicesOptions = {}) {
    this.calls = calls;
    this.pollIntervalMs = o.pollIntervalMs ?? 2_000;
    this.logger = o.logger ?? (() => {});
    this.view = this.current;
  }

  /**
   * A view that shows the model appeared: the first one loads the list and starts the poll. The function returned is
   * the view going away (it does nothing after its first call); with the last one the poll stops.
   */
  hold(): () => void {
    this.holders += 1;
    if (this.holders === 1) {
      void this.refresh();
      this.poll = setInterval(() => {
        if (this.inFlight === 0) void this.refresh();
      }, this.pollIntervalMs);
    }
    let released = false;
    return () => {
      if (released) return;
      released = true;
      this.holders -= 1;
      if (this.holders > 0) return;
      if (this.poll !== null) clearInterval(this.poll);
      this.poll = null;
    };
  }

  /** Asks `device.list` now. */
  async refresh(): Promise<void> {
    const request = this.nextRequest;
    this.nextRequest += 1;
    this.inFlight += 1;
    let listed: ActionResult<{ readonly devices: readonly PairedDevice[] }>;
    try {
      listed = await this.calls.request(RpcMethods.DeviceList, {});
    } finally {
      this.inFlight -= 1;
    }
    if (request <= this.appliedRequest) return;
    this.appliedRequest = request;
    if (listed.kind === "done") {
      this.update({ load: "loaded", devices: listed.value.devices });
      return;
    }
    if (listed.kind === "failed" && listed.error.kind !== "disconnected") {
      this.logger("devices_list_failed", { error: listed.error.kind, code: listed.error.code ?? null });
    }
    this.update({ load: listLoad(listed), devices: [] });
  }

  /**
   * «Desvincular» one device: one `device.revoke`, which also cuts its connections, then the list again, whether it
   * worked or not (`not_found` when someone else revoked it first).
   */
  async revoke(deviceId: string): Promise<void> {
    this.update({ failure: null, revoking: true });
    try {
      await this.revokeOne(deviceId);
      await this.refresh();
    } finally {
      this.update({ revoking: false });
    }
  }

  /** «Desvincular todos»: one `device.revoke` per device the engine has now. */
  async revokeAll(): Promise<void> {
    this.update({ failure: null, revoking: true });
    try {
      await this.refresh();
      for (const device of this.current.value.devices) await this.revokeOne(device.deviceId);
      await this.refresh();
    } finally {
      this.update({ revoking: false });
    }
  }

  /** The user closed the failure's notice. */
  dismissFailure(): void {
    this.update({ failure: null });
  }

  private async revokeOne(deviceId: string): Promise<void> {
    const result = await this.calls.request(RpcMethods.DeviceRevoke, { deviceId });
    switch (result.kind) {
      case "done":
        return;
      case "failed":
        // Someone else revoked it first: it is gone, which is what was asked; the list refreshes.
        if (result.error.kind === "remote" && result.error.code === "not_found") return;
        this.logger("devices_revoke_failed", { error: result.error.kind, code: result.error.code ?? null });
        this.update({ failure: { kind: "failed", error: result.error } });
        return;
      case "unavailable":
      case "not_connected":
        this.update({ failure: { kind: "not_connected" } });
        return;
    }
  }

  private update(change: Partial<DevicesView>): void {
    this.current.set({ ...this.current.value, ...change });
  }
}

function listLoad(result: Exclude<ActionResult<unknown>, { kind: "done" }>): DevicesLoad {
  switch (result.kind) {
    // The own engine lets this app list its devices: `unavailable` is that it has not said who the app is yet.
    case "unavailable":
    case "not_connected":
      return "no_engine";
    case "failed":
      // A connection that dropped on the way is an engine not connected.
      return result.error.kind === "disconnected" ? "no_engine" : "failed";
  }
}

/** The devices connected now. */
export function connectedDevices(view: DevicesView): readonly PairedDevice[] {
  return view.devices.filter((device) => device.connected);
}

/** The indicator's state, and «Estado de conexión»'s, as the Mac decides it. */
export function connectionState(view: DevicesView): DeviceConnectionState {
  const connected = connectedDevices(view);
  if (connected.length === 0) return view.load === "loaded" && view.devices.length === 0 ? { kind: "not_paired" } : { kind: "disconnected" };
  if (connected.length === 1) return { kind: "connected", name: connected[0]!.name };
  return { kind: "connected_multiple", count: connected.length };
}

/**
 * What the empty home's «Pair your phone» says (HomePhoneCard): nothing paired (also before the list came), or one
 * device by name and how many others there are. The device is the connected one, the one the sidebar's indicator
 * names ({@link connectionState}); with several connected, the one of them paired last; with none connected, the one
 * paired last.
 */
export type PairedSummary = { readonly kind: "none" } | { readonly kind: "linked"; readonly name: string; readonly others: number };

export function pairedSummary(view: DevicesView): PairedSummary {
  if (view.load !== "loaded" || view.devices.length === 0) return { kind: "none" };
  const connected = connectedDevices(view);
  const named = (connected.length > 0 ? connected : view.devices).reduce((latest, device) => (device.pairedAt > latest.pairedAt ? device : latest));
  return { kind: "linked", name: named.name, others: view.devices.length - 1 };
}

/** Tapping the indicator opens «Vincular dispositivo» when there is no device; otherwise it takes to Devices. */
export function indicatorOpensPairing(view: DevicesView): boolean {
  return connectionState(view).kind === "not_paired";
}

/**
 * The text key of the way a connected device reaches the engine, for its «Detalles»: null while it is not connected,
 * when the engine does not say or says a way this app does not know.
 */
export function deviceRouteText(device: PairedDevice): TextKey | null {
  if (!device.connected) return null;
  switch (device.route) {
    case "tcp":
      return "connection_path_lan";
    case "tailcat_direct":
      return "connection_path_tailcat_direct";
    case "tailcat_relay":
      return "connection_path_tailcat_relay";
    default:
      return null;
  }
}

/** The text key of a client kind the engine knows of a device; null when it does not say, or says one unknown. */
export function clientKindText(client: ClientInfo | undefined): TextKey | null {
  switch (client?.kind) {
    case "ios":
      return "account_platform_ios";
    case "ipad":
      return "account_platform_ipados";
    case "android":
      return client.isTablet === true ? "devices_client_android_tablet" : "account_platform_android";
    case "mac_app":
      return "devices_client_mac";
    case "desktop_app":
      return "devices_client_desktop";
    case "web":
      return "devices_client_web";
    case "cli":
      return "devices_client_cli";
    default:
      return null;
  }
}

/** The text key of the reason an unpairing failed. */
export function revokeFailureText(failure: RevokeFailure): TextKey {
  switch (failure.kind) {
    case "not_connected":
      return "devices_revoke_error_not_connected";
    case "failed": {
      const { error } = failure;
      if (error.kind === "timeout") return "link_device_error_timeout";
      if (error.kind === "disconnected") return "devices_revoke_error_not_connected";
      if (error.kind === "remote" && error.code === "invalid_params") return "devices_revoke_error_invalid";
      return "devices_revoke_error_generic";
    }
  }
}
