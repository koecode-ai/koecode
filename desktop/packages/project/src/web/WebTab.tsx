/*
 * The Web tab of a session: the session's page in the core's child webview, placed over
 * the tab's panel, under the shared toolbar with back, forward, reload and the address field (the page's title as its
 * tooltip); closing the page is the island's («Cerrar la página», {@link CloseWebPageAction}). The Mac has no Web tab, so the bar follows the shared `Toolbar` and the iOS look. A failed load shows
 * «No se pudo cargar la página» as an empty state over the panel (the page webview hides); a remote engine's page its
 * tunnel refused, or that cannot load here, says why in the app's words instead ({@link WebRefusal}). The tab is there
 * only while the session has a page: one this client opened, or the session's `web_view` put by any client.
 */
import { EmptyState, IconButton, Notice, PANEL_VIEW_MOVED, type TabContribution, TextField, Toolbar, useAppContext, useStateValue } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { type TextKey, type Translate, useText } from "@koe/texts";
import { type FormEvent, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { PageBounds } from "./PageWebViews";
import { type WebPage, type WebRefusal, isWebUrl, webPageTitle, webPagesOf } from "./WebPages";
import type { IconName } from "@koe/shell";
import "./web.css";

/** The panel's place over the window, in logical pixels. */
function boundsOf(element: HTMLElement): PageBounds {
  const rect = element.getBoundingClientRect();
  return { x: rect.left, y: rect.top, width: rect.width, height: rect.height };
}

function sameBounds(a: PageBounds, b: PageBounds): boolean {
  return a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height;
}

/**
 * Calls `moved` with `element`'s new place over the window each time it changes, in size or only in position:
 * a divider dragged, a tab opened on the left or on the right, a panel closed, the window or the sidebar resized. A
 * move that changes no size reaches no `ResizeObserver`, so the place is also read once per frame; both are cheap
 * while the layout is clean. The tab's view moved to another panel is read at once (`PANEL_VIEW_MOVED`), so the page
 * is never shown at the panel it left. Returns what stops it.
 */
export function followPlace(element: HTMLElement, start: PageBounds, moved: (bounds: PageBounds) => void): () => void {
  let last = start;
  const check = () => {
    const now = boundsOf(element);
    if (sameBounds(last, now)) return;
    last = now;
    moved(now);
  };
  const observer = typeof ResizeObserver === "function" ? new ResizeObserver(check) : null;
  observer?.observe(element);
  window.addEventListener("resize", check);
  window.addEventListener(PANEL_VIEW_MOVED, check);
  let frame: number | null = null;
  const tick = () => {
    check();
    frame = window.requestAnimationFrame(tick);
  };
  if (typeof window.requestAnimationFrame === "function") frame = window.requestAnimationFrame(tick);
  return () => {
    observer?.disconnect();
    window.removeEventListener("resize", check);
    window.removeEventListener(PANEL_VIEW_MOVED, check);
    if (frame !== null) window.cancelAnimationFrame(frame);
  };
}

export function WebTab({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useAppContext();
  const pages = webPagesOf(app);
  const page = useStateValue(pages.pages).get(refKey(sessionRef));
  if (page === undefined) return null;
  return <WebPageView sessionRef={sessionRef} page={page} />;
}

function WebPageView({ sessionRef, page }: { sessionRef: SessionRef; page: WebPage }) {
  const app = useAppContext();
  const t = useText();
  const pages = webPagesOf(app);
  const surface = useRef<HTMLDivElement>(null);
  const [address, setAddress] = useState(page.shownUrl);
  const [editing, setEditing] = useState(false);
  const [addressError, setAddressError] = useState(false);

  // The field follows the page while the user is not typing in it.
  useEffect(() => {
    if (!editing) setAddress(page.shownUrl);
  }, [page.shownUrl, editing]);

  // The page webview goes over the panel while the tab is on screen, and follows the panel's size and place.
  const key = refKey(sessionRef);
  const current = useRef(sessionRef);
  current.current = sessionRef;
  useLayoutEffect(() => {
    const element = surface.current;
    if (element === null) return undefined;
    const ref = current.current;
    const start = boundsOf(element);
    pages.attach(ref, start);
    const stop = followPlace(element, start, (now) => pages.resize(ref, now));
    return () => {
      stop();
      pages.detach(ref);
    };
  }, [pages, key]);

  const go = (event: FormEvent) => {
    event.preventDefault();
    const typed = address.trim();
    if (!isWebUrl(typed)) {
      setAddressError(true);
      return;
    }
    setAddressError(false);
    setEditing(false);
    void pages.openByUser(sessionRef, typed);
  };

  const move = (action: "back" | "forward" | "reload") => void pages.history(sessionRef, action);
  const title = webPageTitle(page);

  return (
    <div className="koe-web" data-ref={refKey(sessionRef)} data-origin={page.origin} data-loading={page.loading}>
      <Toolbar
        className="koe-web-bar"
        role="toolbar"
        aria-label={t("web_toolbar")}
        start={
          <>
            <IconButton icon="chevron.left" label={t("web_back")} data-action="web-back" onClick={() => move("back")} />
            <IconButton icon="chevron.right" label={t("web_forward")} data-action="web-forward" onClick={() => move("forward")} />
            <IconButton icon="arrow.clockwise" label={t("web_reload")} data-action="web-reload" onClick={() => move("reload")} />
          </>
        }
      >
        <form className="koe-web-address" onSubmit={go}>
          <TextField
            name="address"
            title={title}
            spellCheck={false}
            autoComplete="off"
            aria-label={t("web_address")}
            invalid={addressError}
            value={address}
            onFocus={() => setEditing(true)}
            onBlur={() => {
              setEditing(false);
              setAddressError(false);
            }}
            onChange={(text) => {
              setEditing(true);
              setAddressError(false);
              setAddress(text);
            }}
            onKeyDown={(event) => {
              if (event.key === "Escape") {
                setEditing(false);
                setAddressError(false);
                setAddress(page.shownUrl);
              }
            }}
          />
        </form>
      </Toolbar>
      {addressError && (
        <Notice tone="error" className="koe-web-address-error">
          {t("web_invalid_address")}
        </Notice>
      )}
      <div ref={surface} className="koe-web-surface">
        {page.refusal !== undefined ? (
          <RefusalState refusal={page.refusal} t={t} />
        ) : page.loadError !== undefined && (
          <EmptyState
            className="koe-web-error"
            role="alert"
            symbol="exclamationmark.triangle"
            headline={t("webview_load_failed")}
            footer={<span className="koe-web-error-detail">{page.loadError}</span>}
          />
        )}
      </div>
    </div>
  );
}

/**
 * «Cerrar la página» in the island's capsule, while the page's panel has the focus (`panelIsland`): the page closes on
 * every device (`pages.close`), and with it its panel, as the session's page going away does (`web_page_closed`,
 * `closeWebPage`: the agent takes its place when it was the only one).
 */
export function CloseWebPageAction({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useAppContext();
  const t = useText();
  const pages = webPagesOf(app);
  const page = useStateValue(pages.pages).get(refKey(sessionRef));
  if (page === undefined) return null;
  return <IconButton icon="xmark" label={t("web_close")} data-action="web-close" onClick={() => void pages.close(sessionRef, page.generation)} />;
}

/** The symbol and texts of each {@link WebRefusal}: the keys of the same causes on the iPhone, the Mac and Android. */
const REFUSALS: Readonly<Record<WebRefusal["kind"], { readonly symbol: IconName; readonly title: TextKey; readonly message: TextKey }>> = {
  port_not_served: { symbol: "xmark.circle", title: "web_preview_port_not_served_title", message: "web_preview_port_not_served_message" },
  too_many_connections: { symbol: "exclamationmark.triangle", title: "web_preview_too_many_connections_title", message: "web_preview_too_many_connections_message" },
  engine_offline: { symbol: "bolt.horizontal.circle", title: "web_preview_engine_offline_title", message: "web_preview_engine_offline_message" },
  update_engine: { symbol: "arrow.down.circle", title: "web_preview_update_engine_title", message: "web_preview_update_engine_message" },
  unavailable: { symbol: "exclamationmark.circle", title: "web_preview_unavailable_title", message: "web_preview_unavailable_message" },
};

/**
 * Why the page shows no page, over the hidden page webview: the cause's headline and what to do. A port is a name, not
 * a quantity: it is written as it is (`5173`, never `5.173`).
 */
function RefusalState({ refusal, t }: { refusal: WebRefusal; t: Translate }) {
  const { symbol, title, message } = REFUSALS[refusal.kind];
  return (
    <EmptyState
      className="koe-web-error"
      role="alert"
      data-refusal={refusal.kind}
      symbol={symbol}
      headline={t(title)}
      footer={<span className="koe-web-error-detail">{refusal.kind === "port_not_served" ? t("web_preview_port_not_served_message", String(refusal.port)) : t(message)}</span>}
    />
  );
}

/**
 * The Mac's tab `web`: on a session that has a page, one opened here or its `web_view` from the
 * state; it goes with the page.
 */
export const webTab: TabContribution = Object.freeze<TabContribution>({
  id: "web",
  icon: "globe",
  title: "session_tab_web",
  projectTab: false,
  available: ({ ref, app }) => webPagesOf(app).page(ref) !== undefined,
  watch: (app, changed) => webPagesOf(app).watch(changed),
  render: ({ ref }: { ref: SessionRef }) => <WebTab key={refKey(ref)} sessionRef={ref} />,
});
