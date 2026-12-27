import type { DeviceAnswer, DeviceCall, DeviceMethodHandler } from "@koe/koewire-client";
import type { AppContext } from "./feature";

/** The answer's text for a call that comes before the app started, or after it stopped (English, never on screen). */
export const APP_NOT_READY = "app not ready";

/**
 * The engine's calls to this computer over the app they answer for. A feature is one value for every app, so its
 * handlers are too: {@link bind} gives them the app when the feature starts, and until then they answer `unavailable`.
 */
export class AppDeviceMethods {
  private app: AppContext | null = null;

  /** A handler for `Feature.deviceMethods`. */
  handler(method: string, handle: (app: AppContext, call: DeviceCall) => Promise<DeviceAnswer> | DeviceAnswer): DeviceMethodHandler {
    return {
      method,
      handle: async (call) => (this.app === null ? { kind: "error", code: "unavailable", message: APP_NOT_READY } : handle(this.app, call)),
    };
  }

  /** Answers for `app` from now on. The function returned stops it (only if it is still this app's). */
  bind(app: AppContext): () => void {
    this.app = app;
    return () => {
      if (this.app === app) this.app = null;
    };
  }
}
