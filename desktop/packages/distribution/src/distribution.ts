import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";

/** The plugin of this feature's crate (crates/koe-distribution). */
export const DISTRIBUTION_PLUGIN = "koe-distribution";

/** The event of every change of how the engine runs. */
export const ENGINE_SERVICE_EVENT = "koe-distribution:engine-service";

/** How the app's engine runs: a service of the user's session, a separate process, or not known yet. */
export type EngineMode = "unknown" | "service" | "process";

/** Which service of the user's session runs it: a systemd user unit (Linux) or a scheduled task (Windows). */
export type ServiceManager = "systemd" | "scheduled_task";

/**
 * Why it runs as a separate process: no systemd user manager, a system without user units, a developer's data
 * folder of its own, or the service could not be installed (`detail` says how).
 */
export type ProcessReason = "no_systemd" | "unsupported_system" | "own_data_dir" | "service_failed";

/**
 * What changed in the unit on this start: the headless engine's service replaced, the other package's engine
 * switched for this one's (restarted with its sessions), or a unit whose binary was gone written again.
 */
export type UnitChange = "replaced_headless" | "switched" | "repaired";

export interface EngineService {
  readonly mode: EngineMode;
  /** With `service`, which one. */
  readonly manager?: ServiceManager;
  readonly reason?: ProcessReason;
  readonly change?: UnitChange;
  /** In English, for the log and as the detail. */
  readonly detail?: string;
  /** The binary the engine runs from. */
  readonly exe?: string;
}

/** Why linger cannot be changed here. */
export type LingerUnavailable = "no_systemd" | "unsupported_system";

/** The user's linger as the system tells it. */
export interface Linger {
  readonly enabled: boolean;
  readonly unavailable?: LingerUnavailable;
}

/** The app's autostart entry. */
export interface Autostart {
  readonly enabled: boolean;
  readonly available: boolean;
}

/** A change and the state read back after it; `error` (English) when the system did not make it. */
export interface Change<T> {
  readonly state: T;
  readonly error?: string;
}

/** What the crate does for this feature. The real one is {@link TauriDistribution}; the tests give their own. */
export interface DistributionApi {
  engineService(): Promise<EngineService>;
  /** Hears every change of how the engine runs. The function returned stops it. */
  onEngineService(listener: (service: EngineService) => void): () => void;
  /** The version of the engine the app carries, or null when it cannot be read. */
  bundledEngineVersion(): Promise<{ version: string; build?: number } | null>;
  linger(): Promise<Linger>;
  setLinger(enabled: boolean): Promise<Change<Linger>>;
  autostart(): Promise<Autostart>;
  setAutostart(enabled: boolean): Promise<Change<Autostart>>;
  /** The «Evitar el reposo» modes this system can hold, `never` first (the platform's `sleep_modes`). Only `never` without it. */
  sleepModes?(): Promise<readonly SleepPrevention[]>;
  /** Holds `mode` from now on (`never`: nothing); rejects with what the system said. */
  setSleepPrevention?(mode: SleepPrevention): Promise<void>;
}

/** «Evitar el reposo»: the Mac's modes (`PowerManagementService`), as the platform's core names them. */
export type SleepPrevention = "never" | "idle_only" | "always";
export const SLEEP_PREVENTIONS: readonly SleepPrevention[] = ["never", "idle_only", "always"];

/** The modes in `value` (the core's answer) this app knows, in their order; `never` always. */
export function sleepModesOf(value: unknown): readonly SleepPrevention[] {
  const given = Array.isArray(value) ? value : [];
  return SLEEP_PREVENTIONS.filter((mode) => mode === "never" || given.includes(mode));
}

/** The plugin with the platform's services: «Evitar el reposo» is held there. */
const PLATFORM_PLUGIN = "koe-platform";

function record(value: unknown): Readonly<Record<string, unknown>> {
  return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
}

function oneOf<T extends string>(value: unknown, values: readonly T[]): T | undefined {
  return typeof value === "string" && (values as readonly string[]).includes(value) ? (value as T) : undefined;
}

function text(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

/** The status the crate sent. What cannot be read is `unknown`, never an exception. */
export function engineServiceOf(value: unknown): EngineService {
  const fields = record(value);
  const mode = oneOf(fields["mode"], ["unknown", "service", "process"] as const) ?? "unknown";
  const manager = oneOf(fields["manager"], ["systemd", "scheduled_task"] as const);
  const reason = oneOf(fields["reason"], ["no_systemd", "unsupported_system", "own_data_dir", "service_failed"] as const);
  const change = oneOf(fields["change"], ["replaced_headless", "switched", "repaired"] as const);
  const detail = text(fields["detail"]);
  const exe = text(fields["exe"]);
  return {
    mode,
    ...(manager === undefined ? {} : { manager }),
    ...(reason === undefined ? {} : { reason }),
    ...(change === undefined ? {} : { change }),
    ...(detail === undefined ? {} : { detail }),
    ...(exe === undefined ? {} : { exe }),
  };
}

/** Linger as the crate sent it; unreadable is off and unavailable. */
export function lingerOf(value: unknown): Linger {
  const fields = record(value);
  const unavailable = oneOf(fields["unavailable"], ["no_systemd", "unsupported_system"] as const);
  return { enabled: fields["enabled"] === true, ...(unavailable === undefined ? {} : { unavailable }) };
}

/** The autostart entry as the crate sent it; unreadable is off and unavailable. */
export function autostartOf(value: unknown): Autostart {
  const fields = record(value);
  return { enabled: fields["enabled"] === true, available: fields["available"] === true };
}

function changeOf<T>(value: unknown, field: string, read: (value: unknown) => T): Change<T> {
  const fields = record(value);
  const error = text(fields["error"]);
  return { state: read(fields[field]), ...(error === undefined ? {} : { error }) };
}

/** The part of Tauri's IPC this feature uses (the tests give their own). */
export interface DistributionIpc {
  invoke(command: string, args?: Record<string, unknown>): Promise<unknown>;
  listen(event: string, handler: (payload: unknown) => void): Promise<() => void>;
}

/** Tauri's IPC, for the crate's commands and events. */
export const tauriIpc: DistributionIpc = {
  invoke: (command, args) => invoke(command, args),
  listen: (event, handler) => listen(event, (message) => handler(message.payload)),
};

function message(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/** The crate's commands (`plugin:koe-distribution|…`) and its event. */
export class TauriDistribution implements DistributionApi {
  private readonly ipc: DistributionIpc;

  constructor(ipc: DistributionIpc = tauriIpc) {
    this.ipc = ipc;
  }

  private call(command: string, args?: Record<string, unknown>): Promise<unknown> {
    return this.ipc.invoke(`plugin:${DISTRIBUTION_PLUGIN}|${command}`, args);
  }

  async engineService(): Promise<EngineService> {
    try {
      return engineServiceOf(await this.call("engine_service"));
    } catch {
      // Without the core (a page outside the app) it is not known.
      return { mode: "unknown" };
    }
  }

  onEngineService(listener: (service: EngineService) => void): () => void {
    let stopped = false;
    const unlisten = this.ipc.listen(ENGINE_SERVICE_EVENT, (payload) => {
      if (!stopped) listener(engineServiceOf(payload));
    });
    unlisten.catch(() => {});
    return () => {
      stopped = true;
      void unlisten.then((stop) => stop()).catch(() => {});
    };
  }

  async bundledEngineVersion(): Promise<{ version: string; build?: number } | null> {
    try {
      const { version, build } = record(await this.call("bundled_engine_version"));
      return typeof version === "string" ? { version, ...(typeof build === "number" ? { build } : {}) } : null;
    } catch {
      return null;
    }
  }

  async linger(): Promise<Linger> {
    try {
      return lingerOf(await this.call("linger"));
    } catch {
      return { enabled: false, unavailable: "unsupported_system" };
    }
  }

  async setLinger(enabled: boolean): Promise<Change<Linger>> {
    try {
      return changeOf(await this.call("set_linger", { enabled }), "linger", lingerOf);
    } catch (e) {
      return { state: await this.linger(), error: message(e) };
    }
  }

  async autostart(): Promise<Autostart> {
    try {
      return autostartOf(await this.call("autostart"));
    } catch {
      return { enabled: false, available: false };
    }
  }

  async setAutostart(enabled: boolean): Promise<Change<Autostart>> {
    try {
      return changeOf(await this.call("set_autostart", { enabled }), "autostart", autostartOf);
    } catch (e) {
      return { state: await this.autostart(), error: message(e) };
    }
  }

  async sleepModes(): Promise<readonly SleepPrevention[]> {
    try {
      return sleepModesOf(await this.ipc.invoke(`plugin:${PLATFORM_PLUGIN}|sleep_modes`));
    } catch {
      return ["never"];
    }
  }

  async setSleepPrevention(mode: SleepPrevention): Promise<void> {
    try {
      await this.ipc.invoke(`plugin:${PLATFORM_PLUGIN}|set_sleep_prevention`, { mode });
    } catch (e) {
      const detail = typeof e === "object" && e !== null && "message" in e ? String((e as { message: unknown }).message) : message(e);
      throw new Error(detail);
    }
  }
}

/**
 * The crate this feature talks to: Tauri's in the app. The tests put their own {@link Distribution.current} in
 * place before composing the app.
 */
export const Distribution: { current: DistributionApi } = { current: new TauriDistribution() };
