import { refKey, type SessionRef } from "@koe/state";
import { Channel, invoke } from "@tauri-apps/api/core";
import { PROJECT_PLUGIN } from "../files/filesSystem";
import type { ConsoleEntry, WebConsole } from "./WebConsole";

/**
 * What the core tells of a page webview (crates/koe-project, `WebEvent`), through the channel given to `create`.
 *
 * - `page_load`: a document starts or ends loading at `url`.
 * - `title`: the document's title.
 * - `console`: what the page wrote to its console, in order (its script runs first in every document).
 * - `load_failed`: loading `url` failed (never a cancelled load): the system's message and its error domain and code.
 * - `new_window`: the page asked for a new window for `url`; none was opened.
 * - `navigation_blocked`: the page tried to go to a non-web address, which it may not.
 * - `focus`: the user pressed inside the page, or its window took the system's focus (the page's script tells it).
 * - `main_frame_refused`: the tunnel of a remote engine's page refused its main frame at `url` (loopback `port`), for
 *   `cause`, taken from the status of the tunnel's answer (never from text). Told after the `load_failed` or the
 *   `page_load` `started` of that load.
 */
export type WebEvent =
  | { readonly kind: "page_load"; readonly phase: "started" | "finished"; readonly url: string }
  | { readonly kind: "title"; readonly title: string }
  | { readonly kind: "console"; readonly entries: readonly ConsoleEntry[] }
  | { readonly kind: "focus" }
  | { readonly kind: "load_failed"; readonly url: string; readonly message: string; readonly domain: string; readonly code: number }
  | { readonly kind: "new_window"; readonly url: string }
  | { readonly kind: "navigation_blocked"; readonly url: string }
  | { readonly kind: "main_frame_refused"; readonly url: string; readonly port: number; readonly cause: TunnelRefusalCause };

/**
 * Why a remote engine's tunnel refused a page's main frame: the engine does not serve that port (`403`, `502`: nothing
 * listens there, below 1024, the engine's own, another user's), too many connections (`429`, `503`, the engine's or the
 * proxy's), or the engine is not connected.
 */
export type TunnelRefusalCause = "port_not_served" | "too_many_connections" | "engine_offline";

/** Where the page webview goes over the window: logical pixels from its top left (the panel's bounding rect). */
export interface PageBounds {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

/** The history moves of a page webview. */
export type PageHistoryAction = "back" | "forward" | "reload";

/**
 * What this system's page webview can do: `screenshot` is announced to the engine only when true; `tunnel`, whether a
 * remote engine's page carries its loopback through the engine's tunnel (a proxy only the page can use). Without it, a
 * remote engine's loopback page is `unavailable`.
 */
export interface PageWebViewCapabilities {
  readonly screenshot: boolean;
  readonly tunnel: boolean;
}

/**
 * The page webviews of the core: one child webview of the window per page, placed over the Web
 * tab's panel, with none of the app's permissions. Every screen reaches them through this; the tests give their own
 * ([FakePageWebViews] in `@koe/project/testing`).
 */
export interface PageWebViews {
  capabilities(): Promise<PageWebViewCapabilities>;
  /**
   * Makes the page webview `id` at `bounds`, loading `url` as it is (`http(s)` only); again with the same `id` and
   * engine, the same one. `remoteEngine`: the page is of that remote engine, and its loopback goes through its tunnel
   * (absent: of the own engine, as always). Rejects with `unavailable` for a remote engine's loopback `url` where the
   * capabilities say no `tunnel`.
   */
  create(id: string, url: string, bounds: PageBounds, onEvent: (event: WebEvent) => void, remoteEngine?: string): Promise<void>;
  setBounds(id: string, bounds: PageBounds): Promise<void>;
  show(id: string): Promise<void>;
  hide(id: string): Promise<void>;
  /** Loads `url` as it is; `unavailable` as {@link create}'s. */
  navigate(id: string, url: string): Promise<void>;
  /** Whether there was a page to go to (`reload` always). */
  history(id: string, action: PageHistoryAction): Promise<boolean>;
  close(id: string): Promise<void>;
  /** A PNG of what it shows; rejects with `unsupported` where the capabilities say no `screenshot`. */
  snapshot(id: string): Promise<Uint8Array>;
  /**
   * Remote engine `engineId` was forgotten: its page webviews close with their tunnels, and its pages' stores (cookies,
   * storage) are removed. Nothing for an engine that never had a page.
   */
  forgetEngine(engineId: string): Promise<void>;
}

/** An error of the core's page webview commands: `{ kind, message }`. */
export class PageWebViewError extends Error {
  override name = "PageWebViewError";

  readonly kind: "bad_id" | "not_web" | "not_open" | "unsupported" | "unavailable" | "system" | "ipc";

  constructor(kind: PageWebViewError["kind"], message: string) {
    super(message);
    this.kind = kind;
  }

  static from(error: unknown): PageWebViewError {
    if (error instanceof PageWebViewError) return error;
    if (typeof error === "object" && error !== null) {
      const { kind, message } = error as { kind?: unknown; message?: unknown };
      if (typeof kind === "string" && KINDS.has(kind)) {
        return new PageWebViewError(kind as PageWebViewError["kind"], typeof message === "string" ? message : kind);
      }
    }
    return new PageWebViewError("ipc", error instanceof Error ? error.message : String(error));
  }
}

const KINDS = new Set(["bad_id", "not_web", "not_open", "unsupported", "unavailable", "system", "ipc"]);

/** The part of Tauri's IPC the page webviews use (the tests give their own). */
export interface PageWebViewIpc {
  invoke<T>(command: string, args?: Record<string, unknown>): Promise<T>;
  /** A channel that hands what the core sends to `onMessage`; it is passed as a command's argument. */
  channel<T>(onMessage: (message: T) => void): unknown;
}

export const tauriPageWebViewIpc: PageWebViewIpc = {
  invoke: (command, args) => invoke(command, args),
  channel: <T>(onMessage: (message: T) => void) => new Channel<T>(onMessage),
};

function command(name: string): string {
  return `plugin:${PROJECT_PLUGIN}|${name}`;
}

/** The core's page webviews over `ipc`. */
export function corePageWebViews(ipc: PageWebViewIpc = tauriPageWebViewIpc): PageWebViews {
  const call = async <T>(name: string, args?: Record<string, unknown>): Promise<T> => {
    try {
      return await ipc.invoke<T>(command(name), args);
    } catch (error) {
      throw PageWebViewError.from(error);
    }
  };
  return {
    capabilities: async () => {
      const answer = await call<{ screenshot?: unknown; tunnel?: unknown }>("web_capabilities");
      return { screenshot: answer?.screenshot === true, tunnel: answer?.tunnel === true };
    },
    create: (id, url, bounds, onEvent, remoteEngine) =>
      call<void>("web_create", {
        id,
        url,
        bounds: { ...bounds },
        events: ipc.channel<WebEvent>(onEvent),
        ...(remoteEngine === undefined ? {} : { remoteEngine }),
      }),
    setBounds: (id, bounds) => call<void>("web_bounds", { id, bounds: { ...bounds } }),
    show: (id) => call<void>("web_show", { id }),
    hide: (id) => call<void>("web_hide", { id }),
    navigate: (id, url) => call<void>("web_navigate", { id, url }),
    history: async (id, action) => (await call<boolean>("web_history", { id, action })) === true,
    close: (id) => call<void>("web_close", { id }),
    snapshot: async (id) => bytesOf(await call<unknown>("web_snapshot", { id })),
    forgetEngine: (engineId) => call<void>("web_forget_engine", { engine: engineId }),
  };
}

/** Tauri answers raw bytes as an `ArrayBuffer` (a number array from an older core). */
function bytesOf(answer: unknown): Uint8Array {
  if (answer instanceof Uint8Array) return answer;
  if (answer instanceof ArrayBuffer) return new Uint8Array(answer);
  if (ArrayBuffer.isView(answer)) return new Uint8Array(answer.buffer, answer.byteOffset, answer.byteLength);
  if (Array.isArray(answer)) return Uint8Array.from(answer as number[]);
  throw new PageWebViewError("ipc", "the snapshot is not bytes");
}

/** The longest page id the core takes. */
export const MAX_PAGE_ID_LENGTH = 100;

/**
 * The page webview id of a session's page: its session id with only `A-Z a-z 0-9 - _`, and a hash of its engine,
 * so the same session id on two engines has two pages.
 */
export function pageIdOf(ref: SessionRef): string {
  const session = ref.sessionId.replace(/[^A-Za-z0-9_-]/g, "_").slice(0, MAX_PAGE_ID_LENGTH - 10);
  return `${session}-${fnv1a(refKey(ref)).toString(16).padStart(8, "0")}`;
}

function fnv1a(text: string): number {
  let hash = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) {
    hash ^= text.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  return hash >>> 0;
}

/** The console line of a failed load, as the iPhone writes it (`WebPageLoadState.recordLoadFailure`). */
export function loadFailureMessage(event: Extract<WebEvent, { kind: "load_failed" }>): string {
  return `Navigation failed: ${event.message} [${event.domain} ${event.code}]`;
}

/**
 * Puts what a page webview tells into its console: what the page wrote, and a failed load as an
 * `error` the page never got to write.
 */
export function recordInConsole(console: WebConsole, event: WebEvent, now: () => number = Date.now): void {
  switch (event.kind) {
    case "console":
      for (const entry of event.entries) {
        console.add({
          level: typeof entry.level === "string" && entry.level !== "" ? entry.level : "log",
          message: typeof entry.message === "string" ? entry.message : String(entry.message),
          timestamp: Number.isFinite(entry.timestamp) ? entry.timestamp : now(),
        });
      }
      return;
    case "load_failed":
      console.add({ level: "error", message: loadFailureMessage(event), timestamp: now() });
      return;
    default:
      return;
  }
}
