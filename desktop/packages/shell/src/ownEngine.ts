import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";

/** The plugin of the Rust core that looks after the engine of this computer (crates/koe-engine-supervisor). */
export const SUPERVISOR_PLUGIN = "koe-engine-supervisor";

/** The event of every change of the supervisor's status. */
export const SUPERVISOR_STATUS_EVENT = "koe-engine-supervisor:status";

/**
 * Why there is no engine of this computer. A screen shows its localized text by `kind`; `message` is in
 * English, for the log and as the detail.
 */
export interface OwnEngineError {
  readonly kind:
    | "socket_too_long"
    | "no_data_dir"
    | "unsupported_system"
    | "not_running"
    | "binary_missing"
    | "launch_failed"
    | "exited"
    | "timeout"
    /** One this app does not know (a newer core), or the core did not answer. */
    | "unknown";
  readonly message: string;
}

const ERROR_KINDS: readonly string[] = [
  "socket_too_long",
  "no_data_dir",
  "unsupported_system",
  "not_running",
  "binary_missing",
  "launch_failed",
  "exited",
  "timeout",
];

/** The state of the engine of this computer, as its supervisor tells it. */
export type OwnEngineStatus =
  /** Being looked for or started. */
  | { readonly state: "starting"; readonly socket?: string }
  /** An engine was already answering on the socket: the app did not start it. */
  | { readonly state: "adopted"; readonly socket?: string }
  /** The app started it. */
  | { readonly state: "started"; readonly pid?: number; readonly socket?: string }
  /** There is none. */
  | { readonly state: "error"; readonly reason: OwnEngineError; readonly socket?: string };

/** The supervisor of the engine of this computer. It never stops the engine: see `quit.ts`. */
export interface EngineSupervisor {
  /** The status now. */
  status(): Promise<OwnEngineStatus>;
  /** Adopts the engine that answers on the socket, or starts the one the app carries; the status it ends with. */
  ensure(): Promise<OwnEngineStatus>;
  /** After transport close, wait for the local engine to release its state. */
  waitForStop?(): Promise<boolean>;
  /** Hears every change of the status. The function returned stops it. */
  onChange(listener: (status: OwnEngineStatus) => void): () => void;
}

/** The part of Tauri's IPC the supervisor uses (the tests give their own). */
export interface SupervisorIpc {
  invoke(command: string): Promise<unknown>;
  listen(event: string, handler: (payload: unknown) => void): Promise<() => void>;
}

const tauriIpc: SupervisorIpc = {
  invoke: (command) => invoke(command),
  listen: (event, handler) => listen(event, (message) => handler(message.payload)),
};

function record(value: unknown): Readonly<Record<string, unknown>> {
  return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
}

/** The status the core sent. What cannot be read is an error of kind `unknown`, never an exception. */
export function ownEngineStatus(value: unknown): OwnEngineStatus {
  const fields = record(value);
  const socket = typeof fields["socket"] === "string" ? { socket: fields["socket"] } : {};
  switch (fields["state"]) {
    case "starting":
    case "adopted":
      return { state: fields["state"], ...socket };
    case "started":
      return { state: "started", ...(typeof fields["pid"] === "number" ? { pid: fields["pid"] } : {}), ...socket };
    case "error": {
      const reason = record(fields["reason"]);
      const kind = typeof reason["kind"] === "string" && ERROR_KINDS.includes(reason["kind"]) ? (reason["kind"] as OwnEngineError["kind"]) : "unknown";
      return { state: "error", reason: { kind, message: typeof reason["message"] === "string" ? reason["message"] : "" }, ...socket };
    }
    default:
      return { state: "error", reason: { kind: "unknown", message: `unknown supervisor status: ${JSON.stringify(value)}` } };
  }
}

function failed(error: unknown): OwnEngineStatus {
  return { state: "error", reason: { kind: "unknown", message: error instanceof Error ? error.message : String(error) } };
}

/** The supervisor of the app: the plugin `koe-engine-supervisor` (commands `status` and `ensure`, and its event). */
export class TauriEngineSupervisor implements EngineSupervisor {
  private readonly ipc: SupervisorIpc;

  constructor(ipc: SupervisorIpc = tauriIpc) {
    this.ipc = ipc;
  }

  status(): Promise<OwnEngineStatus> {
    return this.command("status");
  }

  ensure(): Promise<OwnEngineStatus> {
    return this.command("ensure");
  }

  async waitForStop(): Promise<boolean> {
    return (await this.ipc.invoke(`plugin:${SUPERVISOR_PLUGIN}|wait_for_stop`)) === true;
  }

  onChange(listener: (status: OwnEngineStatus) => void): () => void {
    let stopped = false;
    const unlisten = this.ipc.listen(SUPERVISOR_STATUS_EVENT, (payload) => {
      if (!stopped) listener(ownEngineStatus(payload));
    });
    // Without the core (a page outside the app) there is nothing to hear.
    unlisten.catch(() => {});
    return () => {
      stopped = true;
      void unlisten.then((stop) => stop()).catch(() => {});
    };
  }

  private async command(name: string): Promise<OwnEngineStatus> {
    try {
      return ownEngineStatus(await this.ipc.invoke(`plugin:${SUPERVISOR_PLUGIN}|${name}`));
    } catch (e) {
      return failed(e);
    }
  }
}
