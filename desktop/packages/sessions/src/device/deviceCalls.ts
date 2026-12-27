/*
 * The engine's calls to this computer, translated from Android's
 * `device/DeviceRpcs.kt` with the iPhone's protocol texts (English, never on screen):
 *
 * - `clipboard.copy {text}`: the system's clipboard, with the window in front or not → `{copied: true}`.
 * - `browser.open_url {url, session_id?}`: `http`/`https` only, the URL as it is → `{}`,
 *   where the session's links go (`linkPlace`): a remote engine's loopback page in the Web tab of `session_id`
 *   (`unavailable` for a session the app does not know, and nothing opens), any other in the system's browser. A
 *   desktop has no background limit: it opens behind too (Android asks with a notification).
 * - `app.select_session {target_session_id}`: the session of the engine that calls, shown in the window. In front
 *   it is selected; behind it is selected without bringing the window up, and a notification asks to look at it.
 *   A session the app does not know is `{selected: false}`.
 *
 * Each handler reads its params as Android does (a missing `session_id` is not an error: the call's own session
 * is only context). What is not served here is the dispatcher's `unknown_method`.
 */
import { type DeviceAnswer, type DeviceCall, type DeviceMethodHandler, type EngineId, type RpcFields } from "@koe/koewire-client";
import { type AppContext, AppDeviceMethods } from "@koe/shell";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeValue, type RpcErrorCode } from "@koecode/koewire";
import { deviceFailure, deviceSystemOf } from "./deviceSystem";
import { foregroundOf } from "./foreground";
import { type LinkOpened, linkPlace, openSessionLink } from "../links/sessionLinks";

// The iPhone's protocol texts (English, never on screen).
export const MISSING_TEXT = "missing text";
export const MISSING_TARGET_SESSION = "missing or invalid target_session_id";
export const INVALID_URL = "invalid or missing url";
/** `browser.open_url` that the system could not open (the iPhone has no such call). */
export const NO_BROWSER = "no app can open url";
/** `browser.open_url` of a remote engine's loopback page for a session the app does not know: it opens nowhere. */
export const NO_SESSION_FOR_URL = "no session to open url in";
/** `clipboard.copy` that the system could not do. */
export const NO_CLIPBOARD = "clipboard unavailable";

const UUID = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/;

/**
 * The notification target that only brings the window to the front (`Feature.notificationTargets`), for a
 * notification whose session or plan the app does not know.
 */
export const WINDOW_TARGET_ID = "sessions.window";

/** The id of the notification that asks to look at a session (one per session: asked again, it is the same). */
export function sessionAskedId(ref: SessionRef): string {
  return `device/select_session/${refKey(ref)}`;
}

function result(fields: Record<string, unknown> = {}): DeviceAnswer {
  return { kind: "result", value: new Map(Object.entries(fields).map(([key, value]) => [key, KoeValue.of(value)])) };
}

function failure(code: RpcErrorCode, message: string): DeviceAnswer {
  return { kind: "error", code, message };
}

/** A string param, undefined when missing, not a string or empty (the iPhone takes an empty one as missing). */
function text(params: RpcFields | undefined, key: string): string | undefined {
  const value = params?.get(key);
  return value?.kind === "str" && value.value !== "" ? value.value : undefined;
}

/** The session of `engineId` named by `key`; undefined when missing or not a UUID. */
function session(call: DeviceCall, key: string): SessionRef | undefined {
  const id = text(call.params, key);
  return id !== undefined && UUID.test(id) ? sessionRef(call.engineId as EngineId, id.toLowerCase()) : undefined;
}

/**
 * The handlers of the engine's calls over the app they answer for. The feature is one value for every app, so its handlers
 * are too: {@link bind} gives them the app when it starts (`sessionsFeature.start`), and until then they answer
 * `unavailable`.
 */
export class DeviceCalls {
  private readonly device = new AppDeviceMethods();

  /** The handlers, for `Feature.deviceMethods`. */
  readonly handlers: readonly DeviceMethodHandler[] = [
    this.device.handler("clipboard.copy", (app, call) => this.copy(app, call)),
    this.device.handler("browser.open_url", (app, call) => this.openUrl(app, call)),
    this.device.handler("app.select_session", (app, call) => this.selectSession(app, call)),
  ];

  /** {@link AppDeviceMethods.bind}. */
  bind(app: AppContext): () => void {
    return this.device.bind(app);
  }

  private async copy(app: AppContext, call: DeviceCall): Promise<DeviceAnswer> {
    const value = text(call.params, "text");
    if (value === undefined) return failure("invalid_params", MISSING_TEXT);
    try {
      await deviceSystemOf(app.client).copy(value);
    } catch (e) {
      return deviceFailure(e) === "invalid" ? failure("invalid_params", MISSING_TEXT) : failure("unavailable", NO_CLIPBOARD);
    }
    return result({ copied: true });
  }

  private async openUrl(app: AppContext, call: DeviceCall): Promise<DeviceAnswer> {
    const url = text(call.params, "url");
    if (url === undefined || linkPlace(call.engineId, url) === "other") return failure("invalid_params", INVALID_URL);
    // A loopback page of a remote engine opens in the Web tab of a session the app knows, never in the browser.
    const ref = session(call, "session_id");
    const known = ref !== undefined && app.client.state.value.session(ref) !== undefined ? ref : null;
    let opened: LinkOpened;
    try {
      opened = await openSessionLink(app.client, { engineId: call.engineId, session: known, url, browser: (link) => deviceSystemOf(app.client).open(link) });
    } catch (e) {
      return deviceFailure(e) === "invalid" ? failure("invalid_params", INVALID_URL) : failure("unavailable", NO_BROWSER);
    }
    return opened === "nowhere" ? failure("unavailable", NO_SESSION_FOR_URL) : result();
  }

  private selectSession(app: AppContext, call: DeviceCall): DeviceAnswer {
    const ref = session(call, "target_session_id");
    if (ref === undefined) return failure("invalid_params", MISSING_TARGET_SESSION);
    const known = app.client.state.value.session(ref);
    // Selecting never brings the window up: behind, a notification asks to look at it.
    if (known === undefined || !app.navigate({ kind: "session", ref })) return result({ selected: false });
    if (!foregroundOf(app.client).value) {
      const name = known.name.trim() === "" ? app.t("device_session_asked_unnamed") : known.name;
      app.notifications.show({
        id: sessionAskedId(ref),
        title: app.t("device_session_asked_title", name),
        body: app.t("device_session_asked_text"),
        target: { kind: "session", ref },
      });
    }
    return result({ selected: true });
  }
}
