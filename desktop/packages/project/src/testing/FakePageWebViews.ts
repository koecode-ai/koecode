import { isLoopbackUrl } from "@koe/state";
import {
  MAX_PAGE_ID_LENGTH,
  type PageBounds,
  type PageHistoryAction,
  type PageWebViews,
  PageWebViewError,
  type WebEvent,
} from "../web/PageWebViews";

/** One page webview of [FakePageWebViews]. */
export interface FakePage {
  readonly id: string;
  bounds: PageBounds;
  visible: boolean;
  /** The addresses it went to, and where it is among them. */
  history: string[];
  index: number;
  onEvent: (event: WebEvent) => void;
  /** The remote engine it is of (`create`'s `remoteEngine`); undefined for the own engine's. */
  remoteEngine: string | undefined;
}

/** A call the double got, in order. */
export interface FakePageCall {
  readonly method: keyof PageWebViews;
  readonly id?: string;
  readonly args: readonly unknown[];
}

/** A PNG's signature and an empty IHDR: enough for a test to see a PNG came back. */
export const FAKE_PNG = Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52]);

/**
 * The core's page webviews for the tests: it keeps
 * each page's address, history, bounds, visibility and engine, checks ids and addresses as the core does (a remote
 * engine's loopback address is `unavailable` without `tunnel`), and lets the test tell a page's events (`emit`, `load`).
 */
export class FakePageWebViews implements PageWebViews {
  readonly pages = new Map<string, FakePage>();
  readonly calls: FakePageCall[] = [];
  /** Whether this system can capture (the core's `web_capabilities`). */
  screenshot: boolean;
  /** Whether a remote engine's page carries its loopback through the tunnel (the core's `web_capabilities`). */
  tunnel: boolean;

  constructor(options: { screenshot?: boolean; tunnel?: boolean } = {}) {
    this.screenshot = options.screenshot ?? true;
    this.tunnel = options.tunnel ?? true;
  }

  async capabilities() {
    this.calls.push({ method: "capabilities", args: [] });
    return { screenshot: this.screenshot, tunnel: this.tunnel };
  }

  async create(id: string, url: string, bounds: PageBounds, onEvent: (event: WebEvent) => void, remoteEngine?: string): Promise<void> {
    this.calls.push({ method: "create", id, args: remoteEngine === undefined ? [url, bounds] : [url, bounds, remoteEngine] });
    checkId(id);
    checkUrl(url);
    this.checkTunnel(remoteEngine, url);
    const page = this.pages.get(id);
    // The same id for another engine is a new page webview, as the core makes it.
    if (page && page.remoteEngine === remoteEngine) {
      page.onEvent = onEvent;
      page.bounds = bounds;
      page.visible = true;
      go(page, url);
      return;
    }
    this.pages.set(id, { id, bounds, visible: true, history: [url], index: 0, onEvent, remoteEngine });
  }

  async setBounds(id: string, bounds: PageBounds): Promise<void> {
    this.calls.push({ method: "setBounds", id, args: [bounds] });
    this.open(id).bounds = bounds;
  }

  async show(id: string): Promise<void> {
    this.calls.push({ method: "show", id, args: [] });
    this.open(id).visible = true;
  }

  async hide(id: string): Promise<void> {
    this.calls.push({ method: "hide", id, args: [] });
    this.open(id).visible = false;
  }

  async navigate(id: string, url: string): Promise<void> {
    this.calls.push({ method: "navigate", id, args: [url] });
    checkUrl(url);
    const page = this.open(id);
    this.checkTunnel(page.remoteEngine, url);
    go(page, url);
  }

  async history(id: string, action: PageHistoryAction): Promise<boolean> {
    this.calls.push({ method: "history", id, args: [action] });
    const page = this.open(id);
    if (action === "reload") return true;
    const next = page.index + (action === "back" ? -1 : 1);
    if (next < 0 || next >= page.history.length) return false;
    page.index = next;
    return true;
  }

  async close(id: string): Promise<void> {
    this.calls.push({ method: "close", id, args: [] });
    checkId(id);
    this.pages.delete(id);
  }

  async snapshot(id: string): Promise<Uint8Array> {
    this.calls.push({ method: "snapshot", id, args: [] });
    this.open(id);
    if (!this.screenshot) throw new PageWebViewError("unsupported", "screenshot");
    return FAKE_PNG.slice();
  }

  /** The remote engines whose page webviews and stores were removed (`forgetEngine`), in order. */
  readonly forgottenEngines: string[] = [];

  async forgetEngine(engineId: string): Promise<void> {
    this.calls.push({ method: "forgetEngine", args: [engineId] });
    this.forgottenEngines.push(engineId);
  }

  /** Where the page `id` is (its current address), or undefined when it is not open. */
  urlOf(id: string): string | undefined {
    const page = this.pages.get(id);
    return page ? page.history[page.index] : undefined;
  }

  /** The page `id` tells `event`. */
  emit(id: string, event: WebEvent): void {
    this.open(id).onEvent(event);
  }

  /** The page `id` loads its current address: `page_load` started and finished, and its `title` when given. */
  load(id: string, title?: string): void {
    const url = this.urlOf(id) ?? "";
    this.emit(id, { kind: "page_load", phase: "started", url });
    if (title !== undefined) this.emit(id, { kind: "title", title });
    this.emit(id, { kind: "page_load", phase: "finished", url });
  }

  /** The core's guard: without `tunnel`, a remote engine's page never loads a loopback address. */
  private checkTunnel(remoteEngine: string | undefined, url: string): void {
    if (remoteEngine !== undefined && !this.tunnel && isLoopbackUrl(url)) throw new PageWebViewError("unavailable", url);
  }

  private open(id: string): FakePage {
    checkId(id);
    const page = this.pages.get(id);
    if (!page) throw new PageWebViewError("not_open", id);
    return page;
  }
}

function go(page: FakePage, url: string): void {
  page.history = [...page.history.slice(0, page.index + 1), url];
  page.index = page.history.length - 1;
}

function checkId(id: string): void {
  if (id === "" || id.length > MAX_PAGE_ID_LENGTH || !/^[A-Za-z0-9_-]+$/.test(id)) throw new PageWebViewError("bad_id", id);
}

function checkUrl(url: string): void {
  let parsed: URL | null = null;
  try {
    parsed = new URL(url);
  } catch {
    parsed = null;
  }
  if (!parsed || (parsed.protocol !== "http:" && parsed.protocol !== "https:") || parsed.host === "") {
    throw new PageWebViewError("not_web", url);
  }
}
