import { invoke } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";

/** The plugin of the Rust core with the platform's services (crates/koe-platform). */
export const PLATFORM_PLUGIN = "koe-platform";

/** The event of a click on a system notification: `{ id }`. */
export const NOTIFICATION_CLICKED_EVENT = "koe-platform:notification-clicked";

/** The event of a change of the radius of the window's corners: the radius, in CSS pixels. */
export const WINDOW_CORNERS_EVENT = "koe-platform:window-corners";

/** The event of the window asked to close while the page asks first (`ask_before_closing`). */
export const CLOSE_REQUESTED_EVENT = "koe-platform:close-requested";

/** The part of Tauri's IPC the platform's services use (the tests give their own). */
export interface PlatformIpc {
  invoke<T>(command: string, args?: Record<string, unknown> | Uint8Array, options?: { headers: Record<string, string> }): Promise<T>;
  listen(event: string, handler: (payload: unknown) => void): Promise<() => void>;
}

export const tauriPlatformIpc: PlatformIpc = {
  invoke: (command, args, options) => invoke(command, args, options),
  listen: (event, handler) => listen(event, (message) => handler(message.payload)),
};

/** The command `name` of the plugin. */
export function command(name: string): string {
  return `plugin:${PLATFORM_PLUGIN}|${name}`;
}

/** An error of the core: `{ kind, message }`. */
export class PlatformError extends Error {
  override name = "PlatformError";
  readonly kind: string;

  constructor(kind: string, message: string) {
    super(message);
    this.kind = kind;
  }

  static from(error: unknown): PlatformError {
    if (error instanceof PlatformError) return error;
    if (typeof error === "object" && error !== null) {
      const { kind, message } = error as { kind?: unknown; message?: unknown };
      if (typeof kind === "string") return new PlatformError(kind, typeof message === "string" ? message : kind);
    }
    return new PlatformError("ipc", error instanceof Error ? error.message : String(error));
  }
}
