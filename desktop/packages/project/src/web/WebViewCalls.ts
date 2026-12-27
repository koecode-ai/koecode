/*
 * The engine's `webview.*` calls to this computer, translated from Android's `DeviceRpcs` (its
 * handlers and the iPhone's protocol texts, English, never on screen) with the Mac's publication
 * (`HostDeviceRPCs.keep`):
 *
 * - `webview.open {session_id, url, title?, presentation?}`: `http(s)` only; the session's page, loaded and published
 *   with `session.set_web_view` as given (a remote engine's loopback goes through its tunnel) → `{url}`, the same.
 *   A loopback URL of a remote engine that opens no tunnels shows «actualiza el motor», loads nothing and answers
 *   `unavailable` ({@link ENGINE_WITHOUT_TUNNEL}), as the iPhone, the Mac and Android do; `webview.navigate` too.
 *   With the session on screen its Web tab opens where `placeWebPage` puts it, by its `presentation`.
 *   Otherwise the page is kept and its tab appears, the selection unchanged.
 * - `webview.navigate {session_id, url | nav_action}`: a URL loads in the page there is (or becomes the page, shown
 *   as `open` does) and is published again with the title and presentation of before → `{url}`; `back`, `forward`,
 *   `reload` need the page webview (`unavailable`) and somewhere to go (`conflict`), and publish the page again →
 *   `{nav_action}`.
 * - `webview.console_logs {session_id, level?, pattern?, limit?, clear?}`: the page's console, filtered as Android's
 *   `WebConsole` → `{logs}`.
 * - `webview.screenshot {session_id}`: a PNG of the page webview its tab shows → `{image, mime_type}`; registered only
 *   where the system's page webview can be captured.
 *
 * The handlers are one value for every app: {@link WebViewCalls.bind} gives them the app when it starts, and until
 * then they answer `unavailable`.
 */
import type { DeviceAnswer, DeviceCall, DeviceMethodHandler } from "@koe/koewire-client";
import { type AppContext, AppDeviceMethods } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { failure, result, sessionOf, text } from "../common/deviceAnswers";
import { PageWebViewError } from "./PageWebViews";
import { PatternTooSlow, WebConsole } from "./WebConsole";
import { type WebPage, type WebPresentation, isWebUrl, webPagesOf, webPresentation } from "./WebPages";

// The iPhone's protocol texts (Android's `DeviceRpcs`).
export const MISSING_SESSION = "missing session_id";
export const INVALID_URL = "invalid or missing url";
export const URL_OR_NAV_ACTION = "provide either 'url' or 'nav_action'";
export const NOT_OPEN = "web view not open for session";
export const NOT_OPEN_OR_VISIBLE = "web view not open or not visible for this session";
export const NO_PREVIOUS_PAGE = "no previous page in history";
export const NO_NEXT_PAGE = "no next page in history";
export const PATTERN_TOO_SLOW = "pattern too slow";
export const NOT_READY = "web view not ready yet";
/** A remote engine's loopback page, and the engine opens no tunnels (the iPhone's `engineWithoutTunnelMessage`). */
export const ENGINE_WITHOUT_TUNNEL = "the engine must be updated to preview its localhost on this device";
/** The screenshot's type. */
export const PNG = "image/png";

export class WebViewCalls {
  private readonly device = new AppDeviceMethods();

  /** The handlers, for `Feature.deviceMethods`: `webview.screenshot` only where this system's page webview captures. */
  readonly handlers: readonly DeviceMethodHandler[];

  constructor(o: { screenshot: boolean }) {
    this.handlers = [
      this.device.handler("webview.open", (app, call) => this.open(app, call)),
      this.device.handler("webview.navigate", (app, call) => this.navigate(app, call)),
      this.device.handler("webview.console_logs", (app, call) => this.consoleLogs(app, call)),
      ...(o.screenshot ? [this.device.handler("webview.screenshot", (app, call) => this.screenshot(app, call))] : []),
    ];
  }

  /** {@link AppDeviceMethods.bind}. */
  bind(app: AppContext): () => void {
    return this.device.bind(app);
  }

  private open(app: AppContext, call: DeviceCall): DeviceAnswer {
    const ref = sessionOf(call);
    if (ref === undefined) return failure("invalid_params", MISSING_SESSION);
    const url = text(call.params, "url");
    if (url === undefined || !isWebUrl(url)) return failure("invalid_params", INVALID_URL);
    const presentation = webPresentation(text(call.params, "presentation"));
    const pages = webPagesOf(app);
    pages.keep(ref);
    void pages.open(ref, url, { title: text(call.params, "title"), presentation });
    show(app, ref, presentation);
    return outdated(pages.page(ref)) ? failure("unavailable", ENGINE_WITHOUT_TUNNEL) : result({ url });
  }

  private async navigate(app: AppContext, call: DeviceCall): Promise<DeviceAnswer> {
    const ref = sessionOf(call);
    if (ref === undefined) return failure("invalid_params", MISSING_SESSION);
    const pages = webPagesOf(app);
    // The engine cleared the session's page before this call: it stays.
    pages.keep(ref);
    const url = text(call.params, "url");
    if (url !== undefined) {
      if (!isWebUrl(url)) return failure("invalid_params", `invalid url: ${url}`);
      const hadPage = pages.page(ref) !== undefined;
      void pages.navigate(ref, url);
      // Without a page the URL opens, as the protocol says and the iPhone does.
      if (!hadPage) show(app, ref, undefined);
      return outdated(pages.page(ref)) ? failure("unavailable", ENGINE_WITHOUT_TUNNEL) : result({ url });
    }
    const action = text(call.params, "nav_action");
    if (action === undefined) return failure("invalid_params", URL_OR_NAV_ACTION);
    if (action !== "back" && action !== "forward" && action !== "reload") {
      return failure("invalid_params", `unknown nav_action: ${action}`);
    }
    switch (await pages.history(ref, action, { republish: true })) {
      case "not_open":
        return failure("unavailable", NOT_OPEN);
      case "no_page":
        return failure("conflict", action === "back" ? NO_PREVIOUS_PAGE : NO_NEXT_PAGE);
      case "done":
        return result({ nav_action: action });
    }
  }

  /**
   * `webview.screenshot {session_id}` → `{image, mime_type}`: the core's snapshot of the page webview as its tab shows
   * it. Without the tab showing it, `unavailable` as on Android; a core that cannot capture after all
   * (the announcement guessed wrong), `unknown_method` as the protocol asks of a client that cannot.
   */
  private async screenshot(app: AppContext, call: DeviceCall): Promise<DeviceAnswer> {
    const ref = sessionOf(call);
    if (ref === undefined) return failure("invalid_params", MISSING_SESSION);
    try {
      const png = await webPagesOf(app).snapshot(ref);
      if (png === "not_open") return failure("unavailable", NOT_OPEN_OR_VISIBLE);
      return result({ image: png, mime_type: PNG });
    } catch (e) {
      const error = PageWebViewError.from(e);
      if (error.kind === "unsupported") return failure("unknown_method", "webview.screenshot");
      if (error.kind === "not_open") return failure("unavailable", NOT_OPEN_OR_VISIBLE);
      return failure("unavailable", `${NOT_READY}: ${error.message}`);
    }
  }

  private async consoleLogs(app: AppContext, call: DeviceCall): Promise<DeviceAnswer> {
    const ref = sessionOf(call);
    if (ref === undefined) return failure("invalid_params", MISSING_SESSION);
    const pages = webPagesOf(app);
    if (pages.page(ref) === undefined) return failure("unavailable", NOT_OPEN_OR_VISIBLE);
    // As they come: an empty level matches nothing, an empty pattern everything (the iPhone's).
    const level = call.params?.get("level");
    const pattern = call.params?.get("pattern");
    const limit = call.params?.get("limit");
    const clear = call.params?.get("clear");
    const patternText = pattern?.kind === "str" ? pattern.value : null;
    try {
      const logs = await pages.console(ref).read({
        level: level?.kind === "str" ? level.value : null,
        pattern: patternText,
        limit: limit?.kind === "int" ? Math.max(0, Number(limit.value)) : WebConsole.DEFAULT_LIMIT,
        clear: clear?.kind === "bool" && clear.value,
      });
      return result({ logs: logs.map((entry) => ({ level: entry.level, message: entry.message, timestamp: Math.round(entry.timestamp) })) });
    } catch (e) {
      if (e instanceof PatternTooSlow) return failure("invalid_params", `${PATTERN_TOO_SLOW}: ${patternText ?? ""}`);
      throw e;
    }
  }
}

/** Whether `page` shows «actualiza el motor»: a remote engine's loopback page, and the engine opens no tunnels. */
function outdated(page: WebPage | undefined): boolean {
  return page?.refusal?.kind === "update_engine";
}

/**
 * Brings `ref`'s Web tab up when its session is the one on screen, where the common rule puts an agent's page
 * (`placeWebPage`): one already on screen stays in its panel, unless `fullscreen` takes it to the agent's; one that is
 * not opens in the agent's panel, or beside it on the right for `split`. A session not on screen keeps its selection:
 * its tab appears.
 */
export function show(app: AppContext, ref: SessionRef, presentation: WebPresentation | undefined): void {
  const selected = app.selectedSession();
  if (selected === null || selected.engineId !== ref.engineId || selected.sessionId !== ref.sessionId) return;
  app.navigate({ kind: "session", ref, tab: "web", webPage: { presentation } });
}
