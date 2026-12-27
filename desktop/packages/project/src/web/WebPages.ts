/*
 * The web pages of the sessions: one page per `SessionRef`, with the address as it was given (by the
 * agent, the user or another client) and loaded as it is, never rewritten, the engine's and the page's titles, its
 * `presentation`, where it came from, its load error, why its engine's tunnel refused it and its console. The page's
 * child webview of the core is made the first time its Web tab shows it, and stays (hidden) while the tab is away, so
 * its history and its console go on.
 *
 * A page of a remote engine is made with that engine (`create`'s `remoteEngine`): the core gives it a proxy of its own
 * that carries its loopback through the engine's tunnel, so `http://localhost:5173` is the engine's machine's. While
 * it lives it holds a want of tunnels to its engine (`client.tunnels`), so that a connection through the own engine's
 * forward has its tunnels forward. A loopback page of an engine that opens no tunnels is not loaded («actualiza el
 * motor»), nor one on a system whose page webview cannot carry it (the core's `unavailable`). The own engine's pages
 * are made as always.
 *
 * The page of a session is the same on every client: the engine keeps it in `Session.web_view`. What this client
 * opens (an agent's call, the address field, a process's «Abrir en la vista web») is published with
 * `session.set_web_view`; what another client publishes arrives by `session.patch` and is shown here without being
 * published again. Closing the page publishes none, only when the page closed is still the session's.
 *
 * The page webview paints above the window's web content, so it hides while a dialog is open, or a menu or popover
 * falls on it (the shell's registry of open overlays), and comes back as it was, without loading again, when the
 * last one closes and the tab still shows it.
 */
import { OWN_ENGINE_ID, StateValue, type TunnelLease } from "@koe/koewire-client";
import { type AppContext, overlaysCover, subscribeOverlays } from "@koe/shell";
import { type ActionResult, type ClientState, type SessionRef, isLoopbackUrl, parseRefKey, refKey } from "@koe/state";
import { RpcMethods, type WebView } from "@koecode/koewire";
import {
  type PageBounds,
  type PageHistoryAction,
  PageWebViewError,
  type PageWebViews,
  type TunnelRefusalCause,
  type WebEvent,
  corePageWebViews,
  pageIdOf,
  recordInConsole,
} from "./PageWebViews";
import { WebConsole } from "./WebConsole";

/** How a page is shown when its session is the one on screen: in the agent's panel, or beside it on the right
 * (`placeWebPage`). */
export type WebPresentation = "fullscreen" | "split";

/** Where a page came from: this client (the agent's call to it, the user here), or the session's state. */
export type WebPageOrigin = "client" | "state";

/**
 * Why a remote engine's page shows no page, said with the app's own words: its engine's tunnel refused the main frame
 * (`port_not_served` with its port, `too_many_connections`, `engine_offline`, from the status of the tunnel's answer),
 * its engine opens no tunnels (`update_engine`), or this system cannot carry its loopback (`unavailable`).
 */
export type WebRefusal =
  | { readonly kind: "port_not_served"; readonly port: number }
  | { readonly kind: "too_many_connections" }
  | { readonly kind: "engine_offline" }
  | { readonly kind: "update_engine" }
  | { readonly kind: "unavailable" };

export interface WebPage {
  readonly ref: SessionRef;
  /** The core's page webview id ({@link pageIdOf}). */
  readonly id: string;
  /** The address as given (the agent's, the user's, another client's): what is loaded, as it is, and published. */
  readonly url: string;
  /** Where the page webview is now (it moves by its links and redirects). */
  readonly shownUrl: string;
  /** The engine's title (`webview.open`'s or the session's `web_view`'s). */
  readonly title?: string;
  /** The document's own title. */
  readonly pageTitle?: string;
  readonly presentation?: WebPresentation;
  readonly origin: WebPageOrigin;
  /** A document is loading. */
  readonly loading: boolean;
  /** Why the last load failed (the system's words), or that the address is not a web one; cleared by the next load. */
  readonly loadError?: string;
  /** Why this remote engine's page shows no page ({@link WebRefusal}); cleared by the next load. */
  readonly refusal?: WebRefusal;
  /** Changes with each new address (an open, a navigation with a URL, another client's page): what a close names. */
  readonly generation: number;
}

/** The title shown for a page: the engine's, else the page's, else the host. */
export function webPageTitle(page: WebPage): string {
  const title = page.title?.trim();
  if (title) return title;
  const own = page.pageTitle?.trim();
  if (own) return own;
  return hostOf(page.shownUrl) ?? "";
}

/** The host (with its port) of `url`; undefined when it has none. */
export function hostOf(url: string): string | undefined {
  try {
    const host = new URL(url).host;
    return host === "" ? undefined : host;
  } catch {
    return undefined;
  }
}

/** Whether `url` is a web address the page webview loads: `http` or `https`, with a host. */
export function isWebUrl(url: string): boolean {
  if (!/^https?:\/\//i.test(url)) return false;
  return hostOf(url) !== undefined;
}

/** The `presentation`s kept (the Mac's `EngineDeviceRPCHandler`): anything else is none. */
export function webPresentation(value: string | undefined): WebPresentation | undefined {
  return value === "fullscreen" || value === "split" ? value : undefined;
}

/** What a history move came to. */
export type WebHistoryOutcome = "done" | "no_page" | "not_open";

/** A request to publish that was not sent: nothing changes on the engine. */
const NOT_SENT: ActionResult<never> = Object.freeze({ kind: "unavailable" });

/** What the pages need of the app. */
export type WebPagesApp = Pick<AppContext, "client" | "dispatcher" | "canCall">;

export interface WebPagesOptions {
  /**
   * How long a `web_view` the state lost waits before its page goes: the engine clears it before each `webview.open`
   * and `webview.navigate` (`clearWebView`), and the call (here, or the page another client publishes) follows.
   */
  readonly removalGraceMs?: number;
}

/** {@link WebPagesOptions.removalGraceMs} unless given. */
export const REMOVAL_GRACE_MS = 1_500;

const byClient = new WeakMap<object, WebPages>();
const givenByClient = new WeakMap<object, { views: PageWebViews; options: WebPagesOptions }>();

/** Gives the app whose state is `client` other page webviews (the tests' double), before its pages are first used. */
export function setPageWebViews(client: AppContext["client"], views: PageWebViews, options: WebPagesOptions = {}): void {
  givenByClient.set(client, { views, options });
}

/** The pages of `app` (one per app, made on first use). */
export function webPagesOf(app: WebPagesApp): WebPages {
  let pages = byClient.get(app.client);
  if (pages === undefined) {
    const given = givenByClient.get(app.client);
    pages = new WebPages(app, given?.views ?? corePageWebViews(), given?.options);
    byClient.set(app.client, pages);
  }
  return pages;
}

/**
 * Opens `url` in the Web tab of session `ref` as the user would (`openByUser`: loaded, published with
 * `session.set_web_view`) and brings that tab to the front: «Abrir en la vista web» and a session's loopback links of a
 * remote engine (`setSessionWebOpener`). Its answer is the publication's.
 */
export function openInWebTab(app: WebPagesApp & Pick<AppContext, "navigate">, ref: SessionRef, url: string): Promise<ActionResult<unknown>> {
  const sent = webPagesOf(app).openByUser(ref, url);
  app.navigate({ kind: "session", ref, tab: "web" });
  return sent;
}

/**
 * Each time a session's page goes (closed here, cleared by another client, its engine forgotten), its tab leaves the
 * session's panels (`web_page_closed`), so the next page an agent opens there goes where the common rule puts a page
 * not on screen. A page that changes address stays. Returns what stops it.
 */
export function followClosedPages(app: WebPagesApp & Pick<AppContext, "navigate">): () => void {
  const pages = webPagesOf(app);
  let before = pages.pages.value;
  return pages.pages.subscribe((now) => {
    const gone = [...before.values()].filter((page) => !now.has(refKey(page.ref)));
    before = now;
    for (const page of gone) app.navigate({ kind: "web_page_closed", ref: page.ref });
  });
}

/**
 * Each time the user presses inside a session's native page (or its window takes the system's focus), the page's
 * panel takes the focus (`panel_focused`), as a press inside any other panel does: the native page is drawn over the
 * window, so no press inside it reaches the panel's own listeners. The keyboard stays where it is. Returns what stops it.
 */
export function followFocusedPages(app: WebPagesApp & Pick<AppContext, "navigate">): () => void {
  return webPagesOf(app).onFocus((ref) => void app.navigate({ kind: "panel_focused", ref, tab: "web" }));
}

interface Live {
  /** The page webview was made in the core. */
  created: boolean;
  /** The Web tab shows it, at these bounds. */
  attached: PageBounds | null;
  /** Whether the core's page webview shows now. */
  shown: boolean;
  /** An address to load once the page webview exists or shows again. */
  pending: string | null;
  /** The core calls of this page, one after the other (a navigation never overtakes the creation). */
  queue: Promise<void>;
  /** The want of tunnels to its remote engine, held while its page webview lives. */
  lease: TunnelLease | null;
}

export class WebPages {
  private readonly app: WebPagesApp;
  private readonly focusListeners = new Set<(ref: SessionRef) => void>();
  readonly views: PageWebViews;
  private readonly mutable = new StateValue<ReadonlyMap<string, WebPage>>(new Map());
  private readonly consoles = new Map<string, WebConsole>();
  private readonly lives = new Map<string, Live>();
  /** The `web_view` each session had in the state when last seen, by `refKey`. */
  private readonly seen = new Map<string, WebView | undefined>();
  /** `session.set_web_view` calls on their way, by `refKey`. */
  private readonly publishing = new Map<string, number>();
  /** Pages whose `web_view` the state lost, waiting for their grace to end, by `refKey`. */
  private readonly removals = new Map<string, ReturnType<typeof setTimeout>>();
  private readonly removalGraceMs: number;
  private generations = 0;
  private readonly stopState: () => void;
  /** Whether this system's page webview carries a remote engine's loopback (the core's `tunnel`), asked once. */
  private tunnelSupport: Promise<boolean> | null = null;

  constructor(app: WebPagesApp, views: PageWebViews, options: WebPagesOptions = {}) {
    this.app = app;
    this.views = views;
    this.removalGraceMs = options.removalGraceMs ?? REMOVAL_GRACE_MS;
    const stopState = app.client.state.subscribe((state) => this.follow(state));
    const stopEngines = app.client.engineStores.subscribe((stores) => this.dropGone(stores));
    // The core removes an engine's stores whether or not a page is open.
    const stopForgotten = app.client.forgotten.subscribe((engineId) => {
      if (engineId !== OWN_ENGINE_ID) this.views.forgetEngine(engineId).catch((e: unknown) => this.failed("web_forget_engine", e));
    });
    const stopOverlays = subscribeOverlays(() => this.overlaysChanged());
    this.stopState = () => {
      stopState();
      stopEngines();
      stopForgotten();
      stopOverlays();
    };
    this.follow(app.client.state.value);
  }

  /** Every session's page, by `refKey`. */
  get pages(): StateValue<ReadonlyMap<string, WebPage>> {
    return this.mutable;
  }

  page(ref: SessionRef): WebPage | undefined {
    return this.mutable.value.get(refKey(ref));
  }

  /** The console of `ref`'s page (empty until it writes). */
  console(ref: SessionRef): WebConsole {
    const key = refKey(ref);
    let console = this.consoles.get(key);
    if (console === undefined) {
      console = new WebConsole();
      this.consoles.set(key, console);
    }
    return console;
  }

  /** Whether `ref`'s page webview exists (its tab showed it): what a history move needs. */
  isOpen(ref: SessionRef): boolean {
    return this.lives.get(refKey(ref))?.created === true;
  }

  // ------------------------------------------------------------------------------------------ opening

  /**
   * `url` is now `ref`'s page, with the engine's `title` and `presentation`: loaded and published with
   * `session.set_web_view` as given. What it returns is the publication's answer.
   */
  open(ref: SessionRef, url: string, o: { title?: string | undefined; presentation?: WebPresentation | undefined } = {}): Promise<ActionResult<unknown>> {
    this.place(ref, url, { title: o.title, presentation: o.presentation, origin: "client" });
    return this.publish(ref, this.webViewOf(this.page(ref)!));
  }

  /**
   * `webview.navigate` with a URL: loaded in the page there is, keeping its title and presentation, or the page of
   * the session when there is none; published again (the engine cleared it before the call).
   */
  navigate(ref: SessionRef, url: string): Promise<ActionResult<unknown>> {
    const before = this.page(ref);
    this.place(ref, url, { title: before?.title, presentation: before?.presentation, origin: "client" });
    return this.publish(ref, this.webViewOf(this.page(ref)!));
  }

  /** The user typed `url` in the address field, or chose «Abrir en la vista web»: as {@link open}, with no title. */
  openByUser(ref: SessionRef, url: string): Promise<ActionResult<unknown>> {
    return this.open(ref, url, { presentation: this.page(ref)?.presentation });
  }

  /**
   * Back, forward or reload in `ref`'s page webview. `not_open` without one (its tab never showed it), `no_page` when
   * the history has nowhere to go. With `republish` (the agent's move), the page is published again as it was.
   */
  async history(ref: SessionRef, action: PageHistoryAction, o: { republish?: boolean } = {}): Promise<WebHistoryOutcome> {
    this.keep(ref);
    const page = this.page(ref);
    const live = this.lives.get(refKey(ref));
    if (page === undefined || live === undefined || !live.created) return "not_open";
    // After the page webview's creation and loads asked before.
    await live.queue;
    if (!(await this.views.history(page.id, action))) return "no_page";
    if (o.republish === true) {
      const now = this.page(ref);
      if (now !== undefined) void this.publish(ref, this.webViewOf(now));
    }
    return "done";
  }

  /**
   * A PNG of what `ref`'s page webview shows (`webview.screenshot`); `not_open` when its tab does not show it
   * (never made, or hidden: nothing would be drawn). Rejects with the core's error (`unsupported`, `system`).
   */
  async snapshot(ref: SessionRef): Promise<Uint8Array | "not_open"> {
    this.keep(ref);
    const page = this.page(ref);
    const live = this.lives.get(refKey(ref));
    if (page === undefined || live === undefined || !live.created || !live.shown) return "not_open";
    // After the page webview's creation and the loads asked before.
    await live.queue;
    return this.views.snapshot(page.id);
  }

  /**
   * The user closed `ref`'s page of `generation`: it goes, and the session's page is cleared on the engine, only if
   * it is still the session's (an agent's newer page wins). False when nothing was closed.
   */
  close(ref: SessionRef, generation: number): boolean {
    const page = this.page(ref);
    if (page === undefined || page.generation !== generation) return false;
    this.drop(ref);
    void this.publish(ref, undefined);
    return true;
  }

  // ------------------------------------------------------------------------------------- the Web tab

  /** The Web tab shows `ref`'s page at `bounds`: the page webview is made, or placed and shown. */
  attach(ref: SessionRef, bounds: PageBounds): void {
    const key = refKey(ref);
    const live = this.liveOf(key);
    live.attached = bounds;
    // The tab moved to another panel (a swap, a tab opened on the left): React showed it again somewhere else before
    // the detach took effect, so the page webview is still shown and has to go to the new panel.
    const page = this.page(ref);
    if (page !== undefined) {
      this.enqueue(live, async () => {
        if (live.created && live.shown && live.attached !== null) await this.views.setBounds(page.id, live.attached);
      });
    }
    this.sync(ref);
  }

  /** The Web tab's panel moved or changed size. */
  resize(ref: SessionRef, bounds: PageBounds): void {
    const live = this.lives.get(refKey(ref));
    const page = this.page(ref);
    if (live === undefined || live.attached === null || page === undefined) return;
    live.attached = bounds;
    this.enqueue(live, async () => {
      if (live.created && live.shown) await this.views.setBounds(page.id, bounds);
    });
    // At its new place, an open menu or popover may fall on it, or no longer.
    this.sync(ref);
  }

  /** The Web tab no longer shows `ref`'s page: its page webview hides and goes on. */
  detach(ref: SessionRef): void {
    const live = this.lives.get(refKey(ref));
    if (live === undefined) return;
    live.attached = null;
    this.sync(ref);
  }

  // ---------------------------------------------------------------------------------------- the rest

  /** An overlay opened, closed or moved: each page its tab shows hides or shows again as they now cover it. */
  private overlaysChanged(): void {
    for (const page of this.mutable.value.values()) {
      const live = this.lives.get(refKey(page.ref));
      if (live !== undefined && live.attached !== null) this.sync(page.ref);
    }
  }

  /**
   * Stops following the state: what the app does when it closes. The page webviews stay with the window; their wants of
   * tunnels go.
   */
  stop(): void {
    this.stopState();
    for (const timer of this.removals.values()) clearTimeout(timer);
    this.removals.clear();
    for (const live of this.lives.values()) release(live);
  }

  /** `ref`'s page stays, though the state lost its `web_view`: a device call for it came (the engine cleared it first). */
  keep(ref: SessionRef): void {
    const key = refKey(ref);
    const timer = this.removals.get(key);
    if (timer === undefined) return;
    clearTimeout(timer);
    this.removals.delete(key);
  }

  /** What `available` of the Web tab reads changes: `changed` is called. */
  watch(changed: () => void): () => void {
    return this.mutable.subscribe(() => changed());
  }

  private liveOf(key: string): Live {
    let live = this.lives.get(key);
    if (live === undefined) {
      live = { created: false, attached: null, shown: false, pending: null, queue: Promise.resolve(), lease: null };
      this.lives.set(key, live);
    }
    return live;
  }

  private set(ref: SessionRef, page: WebPage | undefined): void {
    const next = new Map(this.mutable.value);
    if (page === undefined) next.delete(refKey(ref));
    else next.set(refKey(ref), page);
    this.mutable.set(next);
  }

  private update(ref: SessionRef, change: (page: WebPage) => WebPage): void {
    const page = this.page(ref);
    if (page !== undefined) this.set(ref, change(page));
  }

  /**
   * `url` becomes `ref`'s page and is loaded as it is; or shows its error when it is not a web address, or
   * «actualiza el motor» when it is a loopback one of a remote engine that opens no tunnels.
   */
  private place(ref: SessionRef, url: string, o: { title: string | undefined; presentation: WebPresentation | undefined; origin: WebPageOrigin }): void {
    this.keep(ref);
    const web = isWebUrl(url);
    const outdated = web && this.needsNewerEngine(ref, url);
    this.generations += 1;
    this.set(ref, {
      ref,
      id: pageIdOf(ref),
      url,
      shownUrl: url,
      ...(o.title === undefined || o.title === "" ? {} : { title: o.title }),
      ...(o.presentation === undefined ? {} : { presentation: o.presentation }),
      origin: o.origin,
      loading: false,
      ...(web ? {} : { loadError: url }),
      ...(outdated ? { refusal: UPDATE_ENGINE } : {}),
      generation: this.generations,
    });
    const live = this.liveOf(refKey(ref));
    live.pending = web && !outdated ? url : null;
    this.sync(ref);
  }

  /**
   * Whether `url` is a loopback address of `ref`'s remote engine, and that engine said (in its `welcome`) it opens no
   * tunnels. An engine that never gave a `welcome` is not known to be old: its page loads, and says «motor sin
   * conexión» if the engine is still away.
   */
  private needsNewerEngine(ref: SessionRef, url: string): boolean {
    if (ref.engineId === OWN_ENGINE_ID || !isLoopbackUrl(url)) return false;
    const engine = this.app.client.state.value.engine(ref.engineId)?.state;
    return engine !== undefined && engine.role !== undefined && !engine.opensTunnels;
  }

  /** Whether this system's page webview carries a remote engine's loopback (asked of the core once). */
  private tunnelSupported(): Promise<boolean> {
    this.tunnelSupport ??= this.views.capabilities().then(
      (capabilities) => capabilities.tunnel,
      () => false,
    );
    return this.tunnelSupport;
  }

  /** `ref`'s page goes: its page webview is closed. */
  private drop(ref: SessionRef): void {
    this.keep(ref);
    const key = refKey(ref);
    const page = this.page(ref);
    const live = this.lives.get(key);
    this.lives.delete(key);
    this.set(ref, undefined);
    if (page !== undefined && live !== undefined) {
      this.enqueue(live, async () => {
        if (live.created) await this.views.close(page.id);
        release(live);
      });
    } else if (live !== undefined) {
      release(live);
    }
  }

  private enqueue(live: Live, task: () => Promise<void>): void {
    live.queue = live.queue.then(task).catch((e: unknown) => this.failed("web_page", e));
  }

  /**
   * Brings the core's page webview to what the page and its tab ask: made when the tab first shows a web address,
   * shown while the tab shows it, its load did not fail and no open overlay falls on it, loading what is pending.
   */
  private sync(ref: SessionRef): void {
    const live = this.lives.get(refKey(ref));
    if (live === undefined) return;
    this.enqueue(live, () => this.apply(ref, live));
  }

  private async apply(ref: SessionRef, live: Live): Promise<void> {
    const page = this.page(ref);
    // A page that went (or was replaced by a new one) since this was asked.
    if (page === undefined || this.lives.get(refKey(ref)) !== live) return;
    if (!live.created) {
      if (live.attached === null || page.loadError !== undefined || live.pending === null) return;
      const url = live.pending;
      const bounds = live.attached;
      live.pending = null;
      const remoteEngine = ref.engineId === OWN_ENGINE_ID ? undefined : ref.engineId;
      if (remoteEngine !== undefined && live.lease === null && (await this.tunnelSupported())) {
        live.lease = this.app.client.tunnels.want(remoteEngine);
        // Through the own engine's forward, its tunnels forward is in the core before the first load.
        await live.lease.routed();
      }
      // A page that went (or was replaced by a new one) meanwhile.
      if (this.lives.get(refKey(ref)) !== live) return release(live);
      live.created = true;
      live.shown = true;
      // Made (and loading) even under an overlay, which hides it right after.
      const made = await this.loads(ref, () => this.views.create(page.id, url, bounds, (event) => this.heard(ref, page.id, event), remoteEngine));
      if (!made) {
        live.created = false;
        live.shown = false;
        release(live);
      }
    } else if (live.pending !== null) {
      const url = live.pending;
      live.pending = null;
      await this.loads(ref, () => this.views.navigate(page.id, url));
    }
    // Read after the calls above: what changed meanwhile counts.
    const now = this.page(ref) ?? page;
    const visible = live.attached !== null && now.loadError === undefined && now.refusal === undefined && !overlaysCover(live.attached);
    if (visible && !live.shown) {
      live.shown = true;
      // Where the tab's panel is now: it may have moved while the page webview was hidden.
      await this.views.setBounds(page.id, live.attached!);
      await this.views.show(page.id);
    } else if (!visible && live.shown) {
      live.shown = false;
      await this.views.hide(page.id);
    }
  }

  /**
   * Runs a load of `ref`'s page in the core: false when the core said this system cannot carry that remote engine's
   * loopback address (`unavailable`), which the page then says. Any other failure goes on as it was.
   */
  private async loads(ref: SessionRef, load: () => Promise<void>): Promise<boolean> {
    try {
      await load();
      return true;
    } catch (e) {
      if (PageWebViewError.from(e).kind !== "unavailable") throw e;
      this.update(ref, (p) => ({ ...p, loading: false, refusal: UNAVAILABLE }));
      return false;
    }
  }

  /** Calls `listener` each time the user presses inside a session's page (`WebEvent` `focus`). Returns what stops it. */
  onFocus(listener: (ref: SessionRef) => void): () => void {
    this.focusListeners.add(listener);
    return () => this.focusListeners.delete(listener);
  }

  /** What `ref`'s page webview tells. Events of a page webview that is no longer the session's are ignored. */
  private heard(ref: SessionRef, id: string, event: WebEvent): void {
    const page = this.page(ref);
    if (page === undefined || page.id !== id) return;
    recordInConsole(this.console(ref), event);
    switch (event.kind) {
      case "page_load": {
        if (event.phase === "started") {
          const wasFailed = page.loadError !== undefined || page.refusal !== undefined;
          this.update(ref, (p) => {
            const { loadError: _, refusal: __, ...rest } = p;
            return { ...rest, shownUrl: event.url, loading: true };
          });
          // A new load after a failure: the page webview shows again.
          if (wasFailed) this.sync(ref);
        } else {
          this.update(ref, (p) => ({ ...p, shownUrl: event.url, loading: false }));
        }
        return;
      }
      case "title":
        this.update(ref, (p) => ({ ...p, pageTitle: event.title }));
        return;
      case "load_failed":
        this.update(ref, (p) => ({ ...p, loading: false, loadError: event.message }));
        this.sync(ref);
        return;
      case "main_frame_refused":
        // After the load's `page_load` started or `load_failed`: the page says why, over the hidden page webview.
        this.update(ref, (p) => ({ ...p, loading: false, refusal: refusalOf(event.cause, event.port) }));
        this.sync(ref);
        return;
      case "focus":
        // A press inside the native page: its panel takes the focus (`followFocusedPages`).
        for (const listener of [...this.focusListeners]) listener(ref);
        return;
      case "new_window":
        // The page asked for a new window: its address loads here, as it is, as the iPhone's web view does.
        if (isWebUrl(event.url)) {
          this.liveOf(refKey(ref)).pending = event.url;
          this.sync(ref);
        }
        return;
      default:
        return;
    }
  }

  /** The session's `web_view` as this client publishes `page`: the address as given, with its title and presentation. */
  private webViewOf(page: WebPage): WebView {
    return {
      url: page.url,
      ...(page.title === undefined ? {} : { title: page.title }),
      ...(page.presentation === undefined ? {} : { presentation: page.presentation }),
    };
  }

  /** `session.set_web_view` on `ref`'s engine: `webView`, or none (the page closed). */
  private publish(ref: SessionRef, webView: WebView | undefined): Promise<ActionResult<unknown>> {
    const key = refKey(ref);
    if (!this.app.canCall(ref.engineId, RpcMethods.SessionSetWebView.name)) return Promise.resolve(NOT_SENT);
    this.publishing.set(key, (this.publishing.get(key) ?? 0) + 1);
    const done = () => {
      const left = (this.publishing.get(key) ?? 1) - 1;
      if (left <= 0) this.publishing.delete(key);
      else this.publishing.set(key, left);
    };
    return this.app.dispatcher
      .request(ref, RpcMethods.SessionSetWebView, { sessionId: ref.sessionId, ...(webView === undefined ? {} : { webView }) })
      .then(
        (result) => {
          done();
          return result;
        },
        (e: unknown) => {
          done();
          throw e;
        },
      );
  }

  /**
   * Follows each session's `web_view` in the state. A new one that is not this client's own page
   * becomes the session's page, never published again; one that goes takes the page with it when the page is that
   * one (not a newer page of this client, nor while this client publishes).
   */
  private follow(state: ClientState): void {
    this.retryOutdated();
    for (const engine of state.engines) {
      for (const session of engine.state.sessions.values()) {
        const ref = { engineId: engine.engineId, sessionId: session.id };
        const key = refKey(ref);
        const before = this.seen.get(key);
        const now = session.webView;
        if (sameWebView(before, now)) continue;
        this.seen.set(key, now);
        const page = this.page(ref);
        if (now !== undefined) {
          if (page !== undefined && page.url === now.url) continue;
          this.place(ref, now.url, { title: now.title, presentation: webPresentation(now.presentation), origin: "state" });
        } else if (page !== undefined && before !== undefined && page.url === before.url && !this.publishing.has(key)) {
          this.removeLater(ref, page.generation);
        }
      }
    }
  }

  /** A page that said «actualiza el motor» loads once its engine says it opens tunnels (its new `welcome`). */
  private retryOutdated(): void {
    for (const page of this.mutable.value.values()) {
      if (page.refusal?.kind !== "update_engine" || this.needsNewerEngine(page.ref, page.url)) continue;
      this.update(page.ref, (p) => {
        const { refusal: _, ...rest } = p;
        return rest;
      });
      this.liveOf(refKey(page.ref)).pending = page.url;
      this.sync(page.ref);
    }
  }

  /**
   * `ref`'s page goes after the grace, unless something keeps it meanwhile: a device call for it, a page of this
   * client or of the state's.
   */
  private removeLater(ref: SessionRef, generation: number): void {
    const key = refKey(ref);
    this.keep(ref);
    this.removals.set(
      key,
      setTimeout(() => {
        this.removals.delete(key);
        const page = this.page(ref);
        const session = this.app.client.state.value.session(ref);
        if (page !== undefined && page.generation === generation && session?.webView === undefined) this.drop(ref);
      }, this.removalGraceMs),
    );
  }

  /**
   * An engine that is no longer shown takes its pages with it: their page webviews close, and their consoles,
   * what was seen of their sessions and their pending removals go. Its pages' own storage stays until it is unpaired.
   */
  private dropGone(stores: readonly { readonly engineId: string }[]): void {
    const engines = new Set(stores.map((store) => store.engineId));
    for (const page of [...this.mutable.value.values()]) if (!engines.has(page.ref.engineId)) this.drop(page.ref);
    for (const key of [...this.consoles.keys(), ...this.seen.keys(), ...this.lives.keys(), ...this.publishing.keys(), ...this.removals.keys()]) {
      const ref = parseRefKey(key);
      if (ref === null || engines.has(ref.engineId)) continue;
      const timer = this.removals.get(key);
      if (timer !== undefined) clearTimeout(timer);
      this.removals.delete(key);
      this.consoles.delete(key);
      this.seen.delete(key);
      const live = this.lives.get(key);
      if (live !== undefined) release(live);
      this.lives.delete(key);
      this.publishing.delete(key);
    }
  }

  private failed(what: string, e: unknown): void {
    console.warn(`[koe] ${what} failed`, e);
  }
}

const UPDATE_ENGINE: WebRefusal = Object.freeze({ kind: "update_engine" });
const UNAVAILABLE: WebRefusal = Object.freeze({ kind: "unavailable" });

function refusalOf(cause: TunnelRefusalCause, port: number): WebRefusal {
  switch (cause) {
    case "port_not_served":
      return { kind: "port_not_served", port };
    case "too_many_connections":
      return { kind: "too_many_connections" };
    case "engine_offline":
      return { kind: "engine_offline" };
  }
}

/** The page's want of tunnels goes (its page webview went, or was never made). */
function release(live: Live): void {
  live.lease?.release();
  live.lease = null;
}

function sameWebView(a: WebView | undefined, b: WebView | undefined): boolean {
  if (a === undefined || b === undefined) return a === b;
  return a.url === b.url && a.title === b.title && a.presentation === b.presentation;
}
