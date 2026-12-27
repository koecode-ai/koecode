/*
 * The fake engine's `session.set_web_view`, as the engine does it (`engine/internal/server/methods.go`
 * `sessionSetWebView`): the session's `web_view` set (an empty `url` refused) or, without one, cleared, each change
 * told to every client by `session.patch`. It also does what the engine does around the device calls
 * (`clearWebView` before each `webview.open` / `navigate`) and what another client does (the iPhone opening or
 * closing the page).
 */
import type { FakeHost, FakeLink, RpcFields } from "@koe/testing";
import { FakeRpcError, FakeSession, KoeWire, readParams, resultFields } from "@koe/testing";
import { RpcMethods, type Session, type WebView } from "@koecode/koewire";

export class FakeSessionWebViews {
  private readonly host: FakeHost;
  private readonly link: FakeLink;
  /** Every `session.set_web_view` a client sent, in order, as the engine read it. */
  readonly published: { readonly sessionId: string; readonly webView: WebView | undefined }[] = [];

  constructor(host: FakeHost, link: FakeLink) {
    this.host = host;
    this.link = link;
  }

  /** The session's `web_view` as the engine has it. */
  webViewOf(sessionId: string): WebView | undefined {
    return this.host.sessions.find((session) => session.id === sessionId)?.webView;
  }

  /** @internal The handler of `session.set_web_view`. */
  answer(params: RpcFields | undefined): RpcFields {
    const read = readParams(RpcMethods.SessionSetWebView, params);
    if (!this.host.sessions.some((session) => session.id === read.sessionId)) throw new FakeRpcError("not_found", "session not found");
    if (read.webView !== undefined && read.webView.url === "") throw new FakeRpcError("invalid_params", "web_view.url is required");
    this.published.push({ sessionId: read.sessionId, webView: read.webView });
    this.change(read.sessionId, read.webView);
    return resultFields(RpcMethods.SessionSetWebView, {});
  }

  /** What the engine does before it sends `webview.open` or `webview.navigate` (`clearWebView`). */
  clearBeforeDeviceCall(sessionId: string): void {
    if (this.webViewOf(sessionId) !== undefined) this.change(sessionId, undefined);
  }

  /** Another client (the iPhone) publishes `webView` for the session, or clears it. */
  setByOtherClient(sessionId: string, webView: WebView | undefined): void {
    this.change(sessionId, webView);
  }

  /** The session's `web_view` becomes `webView`, told by `session.patch`. */
  private change(sessionId: string, webView: WebView | undefined): void {
    let patched: Session | undefined;
    this.host.sessions = this.host.sessions.map((session) => {
      if (session.id !== sessionId) return session;
      const { webView: _, ...rest } = session;
      patched = { ...rest, rev: session.rev + 1, ...(webView === undefined ? {} : { webView }) };
      return patched;
    });
    if (patched === undefined) return;
    const session = this.link.session.value;
    this.host.seq += 1;
    const frame =
      webView === undefined
        ? KoeWire.patch(patched.rev, {}, { sessionId, unset: ["web_view"], seq: this.host.seq })
        : KoeWire.patch(patched.rev, { webView }, { sessionId, seq: this.host.seq });
    if (session instanceof FakeSession) session.emit(frame);
  }
}

/** Puts `webViews` behind `host`'s `session.set_web_view`. */
export function installSessionWebViews(host: FakeHost, link: FakeLink): FakeSessionWebViews {
  const webViews = new FakeSessionWebViews(host, link);
  host.handlers.set(RpcMethods.SessionSetWebView.name, (params) => webViews.answer(params));
  return webViews;
}
