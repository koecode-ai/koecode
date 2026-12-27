import { MONACO_HANDLERS, type MonacoHandler, type MonacoPage } from "./monacoPages";

/**
 * The bridge to the Mac's Monaco pages, the desktop's counterpart of the Mac's `MonacoBridge` and
 * `MonacoEditorView` coordinators. On the Mac the pages live in a WKWebView, post to
 * `window.webkit.messageHandlers.{monacoReady,monacoSave,monacoModified}` and are driven with `evaluateJavaScript`.
 * Here they live in a same-origin iframe, unchanged:
 *
 * - {@link MonacoBridge.connect}, when the frame has loaded, runs {@link messageHandlersSource} inside the frame:
 *   it defines `window.webkit.messageHandlers.X.postMessage(body)` as `parent.postMessage({ koeMonaco: X,
 *   channel, body })`. Then it calls the page's `initEditor(config)`, as the Mac does on `didFinish`.
 * - The bridge listens ({@link MonacoBridge.listen}) to the window's `message` events and keeps those of its own channel (a random id per
 *   bridge, so two editors never take each other's messages). `monacoReady` makes it ready; `monacoSave` and
 *   `monacoModified` go to its {@link MonacoEvents}.
 * - Calls are the page's own functions, called on the frame's window (same origin, plain arguments): `setContent`,
 *   `setLanguage`, `setTheme`, `revealLine`, `revealRange`, `getEditorState`, `getViewState`, and in the diff
 *   `setDiffContent`, `setSideBySide`, `navigateNextDiff`/`navigatePrevDiff`, `resetDiffNavigation`.
 *   The revision of `setContent` and `setDiffContent` comes back with each edit and each save. Before the
 *   page is ready the commands wait in order and run when it is; the questions answer `undefined`, as the Mac's
 *   answer nil.
 */

/** `initEditor`'s configuration: the Mac's `MonacoConfig`. */
export interface MonacoConfig {
  /** Monaco's language id (`monacoLanguageFor`). */
  language?: string;
  /** `vs-dark`, `vs` or `hc-black`. */
  theme?: string;
  lineNumbers?: boolean;
  minimap?: boolean;
  /** Read-only unless `false`, as in the pages. */
  readOnly?: boolean;
  fontSize?: number;
}

/** What the page tells the app. */
export interface MonacoEvents {
  /** The page has its editor (after `initEditor`). */
  onReady?(): void;
  /** Ctrl+S / ⌘S in the page: the editor's whole text (in the diff, the modified side's). */
  onSave?(content: string): void;
  /** The user edited the text on screen (not a `setContent`; in the diff, the modified side). */
  onModified?(): void;
}

/** The editor's state for `editor.state`: the page's `getEditorState`, the Mac's `MonacoEditorState`. */
export interface MonacoEditorState {
  line: number;
  column: number;
  selectionStartLine: number;
  selectionStartColumn: number;
  selectionEndLine: number;
  selectionEndColumn: number;
  selectedText: string;
  language: string;
}

/** Where the diff's navigation is: `index` of `total` changes, `-1` of `0` when there are none. */
export interface DiffPosition {
  index: number;
  total: number;
}

/** The frame as the bridge sees it: its window once loaded. A test gives a frame of its own. */
export interface MonacoFrame {
  /** Runs `source` as a script inside the frame, in its own realm. */
  run(source: string): void;
  /** Calls the page's global function `name` with `args`; what it returns. */
  call(name: string, ...args: unknown[]): unknown;
  /** Evaluates `expression` in the page's global scope (its `let` bindings included); its value. */
  evaluate(expression: string): unknown;
}

/** The window the pages post to, as the bridge sees it (the app's window). */
export interface MonacoHost {
  addEventListener(type: "message", listener: (event: MessageEvent) => void): void;
  removeEventListener(type: "message", listener: (event: MessageEvent) => void): void;
}

/** A message from a page, as {@link messageHandlersSource} posts it. */
export interface MonacoMessage {
  koeMonaco: MonacoHandler;
  channel: string;
  body: unknown;
}

/**
 * The script that stands in for WKWebView's `window.webkit.messageHandlers` inside the frame: every handler's
 * `postMessage(body)` posts `{ koeMonaco, channel, body }` to the parent window.
 */
export function messageHandlersSource(channel: string): string {
  return `(function (channel, names) {
  var handlers = {};
  names.forEach(function (name) {
    handlers[name] = {
      postMessage: function (body) {
        window.parent.postMessage({ koeMonaco: name, channel: channel, body: body }, "*");
      },
    };
  });
  window.webkit = { messageHandlers: handlers };
})(${JSON.stringify(channel)}, ${JSON.stringify(MONACO_HANDLERS)});`;
}

/** The frame of an iframe element of the window (its document has loaded). */
export function iframeFrame(iframe: HTMLIFrameElement): MonacoFrame {
  const page = () => {
    const window = iframe.contentWindow;
    if (!window) throw new Error("the Monaco frame has no window");
    return window as unknown as Record<string, unknown> & { eval(source: string): unknown };
  };
  return {
    run(source) {
      const document = iframe.contentDocument;
      if (!document) throw new Error("the Monaco frame has no document");
      const script = document.createElement("script");
      script.textContent = source;
      // A loaded page has its head; a frame whose page did not load (a test's) has an empty document.
      const parent = document.head ?? document.documentElement ?? document.appendChild(document.createElement("html"));
      parent.appendChild(script);
      script.remove();
    },
    call(name, ...args) {
      const fn = page()[name];
      if (typeof fn !== "function") throw new Error(`the Monaco page has no ${name}()`);
      return (fn as (...a: unknown[]) => unknown)(...args);
    },
    evaluate(expression) {
      return page().eval(expression);
    },
  };
}

/** Run in the page once it is ready: its editor, or its diff editor, without Monaco's own context menu. */
export const MONACO_NO_CONTEXT_MENU =
  '(typeof editor !== "undefined" && editor ? editor : typeof diffEditor !== "undefined" && diffEditor ? diffEditor : null)?.updateOptions({ contextmenu: false })';

let channels = 0;
function newChannel(): string {
  channels += 1;
  const random = globalThis.crypto?.randomUUID?.() ?? Math.random().toString(36).slice(2);
  return `monaco-${channels}-${random}`;
}

function isMonacoMessage(data: unknown): data is MonacoMessage {
  return typeof data === "object" && data !== null && "koeMonaco" in data && "channel" in data;
}

export class MonacoBridge {
  /** The channel of this bridge's messages. */
  readonly channel = newChannel();
  private frame: MonacoFrame | undefined;
  private isReady = false;
  private pending: (() => void)[] = [];
  /** The editor's text as {@link setContent} left it (Monaco makes its line endings one), until it is edited. */
  private placed: string | undefined;
  /** Which text the diff has: an edit of an earlier one may still be on its way. */
  private revision = 0;
  private readonly listener = (event: MessageEvent) => this.receive(event.data);
  readonly page: MonacoPage;
  private readonly host: MonacoHost;
  private readonly events: MonacoEvents;

  constructor(page: MonacoPage, host: MonacoHost, events: MonacoEvents = {}) {
    this.page = page;
    this.host = host;
    this.events = events;
  }

  /** Starts taking the page's messages from the host; the function returned stops. */
  listen(): () => void {
    this.host.addEventListener("message", this.listener);
    return () => this.host.removeEventListener("message", this.listener);
  }

  /** Whether the page has said `monacoReady` since the last {@link connect}. */
  get ready(): boolean {
    return this.isReady;
  }

  /**
   * The frame has loaded its page: the handlers go in and `initEditor(config)` runs. A frame that loads again (a
   * reload) is connected again, and the bridge waits for its `monacoReady` once more.
   */
  connect(frame: MonacoFrame, config: MonacoConfig = {}): void {
    this.frame = frame;
    this.isReady = false;
    this.placed = undefined;
    frame.run(messageHandlersSource(this.channel));
    frame.call("initEditor", { ...config });
  }

  /** Forgets the frame: the commands still waiting are dropped, and the bridge waits for a new {@link connect}. */
  disconnect(): void {
    this.frame = undefined;
    this.isReady = false;
    this.pending = [];
  }

  // --- the editor page ---------------------------------------------------------------------------------------------

  /** The text, without marking it modified, and the view state saved by {@link getViewState} if there is one. */
  setContent(content: string, viewState?: string): void {
    this.revision += 1;
    this.command("setContent", content, viewState ?? null, this.revision);
    this.pendingOrNow(() => {
      this.placed = this.text;
    });
  }

  /** Whether the editor has a text that is neither the one it was given nor `saved`: typed, whether or not {@link MonacoEvents.onModified} has said it yet. */
  hasTyped(saved: string): boolean {
    const text = this.text;
    return text !== undefined && text !== this.placed && text !== saved;
  }

  setLanguage(language: string): void {
    this.command("setLanguage", language);
  }

  setTheme(theme: string): void {
    this.command("setTheme", theme);
  }

  revealLine(line: number, column = 1): void {
    this.command("revealLine", line, column);
  }

  /** Selects the range and centers it; without its end, only the cursor (the page's `revealRange`). */
  revealRange(startLine: number, startColumn = 1, endLine?: number, endColumn?: number): void {
    if (startLine <= 0) return;
    this.command("revealRange", startLine, Math.max(1, startColumn), endLine ?? 0, endColumn ?? 0);
  }

  /** The cursor, the selection and the language; `undefined` before the page is ready. */
  async getEditorState(): Promise<MonacoEditorState | undefined> {
    const json = this.question("getEditorState");
    if (typeof json !== "string") return undefined;
    const raw = JSON.parse(json) as Record<string, unknown>;
    return {
      line: Number(raw["line"] ?? 1),
      column: Number(raw["column"] ?? 1),
      selectionStartLine: Number(raw["selection_start_line"] ?? 1),
      selectionStartColumn: Number(raw["selection_start_column"] ?? 1),
      selectionEndLine: Number(raw["selection_end_line"] ?? 1),
      selectionEndColumn: Number(raw["selection_end_column"] ?? 1),
      selectedText: String(raw["selected_text"] ?? ""),
      language: String(raw["language"] ?? "plaintext"),
    };
  }

  /** The cursor, selection and scroll as the page serializes them, for {@link setContent} later. */
  async getViewState(): Promise<string | undefined> {
    const state = this.question("getViewState");
    return typeof state === "string" ? state : undefined;
  }

  /** The text the user sees (with their unsaved edits). */
  async currentContent(): Promise<string | undefined> {
    return this.text;
  }

  private get text(): string | undefined {
    if (!this.isReady || !this.frame) return undefined;
    const content = this.frame.evaluate("editor ? editor.getValue() : null");
    return typeof content === "string" ? content : undefined;
  }

  // --- the diff page -----------------------------------------------------------------------------------------------

  setDiffContent(original: string, modified: string): void {
    this.revision += 1;
    this.command("setDiffContent", original, modified, this.revision);
    this.pendingOrNow(() => {
      this.placed = this.modifiedText;
    });
  }

  /** The diff's modified side as the user left it, whether or not {@link MonacoEvents.onModified} has said it yet; `undefined` while it is as it was given. */
  editedModifiedContent(): string | undefined {
    const text = this.modifiedText;
    return text === this.placed ? undefined : text;
  }

  /** The diff's modified side as the user sees it (with their unsaved edits); `undefined` before the page is ready. */
  async currentModifiedContent(): Promise<string | undefined> {
    return this.modifiedText;
  }

  private get modifiedText(): string | undefined {
    if (!this.isReady || !this.frame) return undefined;
    const content = this.frame.evaluate("typeof modifiedModel !== 'undefined' && modifiedModel ? modifiedModel.getValue() : null");
    return typeof content === "string" ? content : undefined;
  }

  /** Side by side (`true`) or inline. */
  setSideBySide(enabled: boolean): void {
    this.command("setSideBySide", enabled);
  }

  async navigateNextDiff(): Promise<DiffPosition> {
    return this.diffPosition(this.question("navigateNextDiff"));
  }

  async navigatePrevDiff(): Promise<DiffPosition> {
    return this.diffPosition(this.question("navigatePrevDiff"));
  }

  resetDiffNavigation(): void {
    this.command("resetDiffNavigation");
  }

  // --- the plumbing ------------------------------------------------------------------------------------------------

  /**
   * Turns Monaco's own context menu off (`contextmenu: false`): the window's edit menu is the one shown, as in any
   * other field. The pages keep their editor in a top-level `let` (`editor`, `diffEditor`), which the frame's global
   * `eval` sees.
   */
  private disableOwnContextMenu(): void {
    try {
      this.frame?.evaluate(MONACO_NO_CONTEXT_MENU);
    } catch {
      // A page without its editor (a test's frame): nothing to turn off.
    }
  }

  private receive(data: unknown): void {
    if (!isMonacoMessage(data) || data.channel !== this.channel) return;
    switch (data.koeMonaco) {
      case "monacoReady": {
        this.isReady = true;
        this.disableOwnContextMenu();
        const pending = this.pending;
        this.pending = [];
        for (const run of pending) run();
        this.events.onReady?.();
        break;
      }
      case "monacoSave":
        if (this.isOfShownText(data.body)) this.events.onSave?.(data.body.text);
        break;
      case "monacoModified":
        if (!this.isOfShownText(data.body)) break;
        this.placed = undefined;
        this.events.onModified?.();
        break;
    }
  }

  /** Whether an edit or a save was made on the text given last, not on the one before it (another file's). */
  private isOfShownText(body: unknown): body is { readonly text: string } {
    const told = body as { readonly text?: unknown; readonly revision?: unknown } | null;
    return typeof told?.text === "string" && told.revision === this.revision;
  }

  private command(name: string, ...args: unknown[]): void {
    this.pendingOrNow(() => {
      this.frame?.call(name, ...args);
    });
  }

  private pendingOrNow(run: () => void): void {
    if (this.isReady && this.frame) run();
    else this.pending.push(run);
  }

  private question(name: string): unknown {
    if (!this.isReady || !this.frame) return undefined;
    return this.frame.call(name);
  }

  private diffPosition(json: unknown): DiffPosition {
    if (typeof json !== "string") return { index: -1, total: 0 };
    const raw = JSON.parse(json) as Partial<DiffPosition>;
    return { index: Number(raw.index ?? -1), total: Number(raw.total ?? 0) };
  }
}
