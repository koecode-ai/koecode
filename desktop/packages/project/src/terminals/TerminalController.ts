/*
 * What a terminal view does, apart from React: it follows one terminal through the app's
 * `Terminals`, paints its frames in the emulator and applies the rule of a terminal open on one device:
 *
 * - only the user's gesture takes the terminal ({@link TerminalController.take}: the Terminal button before the view
 *   opens, `drive` on its subscription; «Abrir aquí» on it, `terminal.drive` at the view's size); opening the view
 *   and a reconnection take nothing;
 * - open on this device, the view shows it and drives its size;
 * - open on another device, the view shows «Abierta en ‹dispositivo›» instead, with «Abrir aquí» (unless its session
 *   decides whether it is on screen: the agent's); nothing is typed meanwhile;
 * - open on no device, the view shows it at its size and takes nothing (typing opens it here, the engine's rule):
 *   taking it whenever another device let it go made the size bounce between devices;
 * - a relayout is one `terminal.resize` once the size stops changing (~150 ms), never a `terminal.drive`; the
 *   registry sends it only while this view drives, and only keeps it otherwise;
 * - no size of 0 is ever sent: a view without a size (hidden) waits for one.
 */
import type { CallError, ConnectionLogger } from "@koe/koewire-client";
import { NO_LOGGER, StateValue } from "@koe/koewire-client";
import type { TerminalClosedReason } from "@koecode/koewire";
import { type TerminalEmulator, type TerminalSize, pastedText } from "./TerminalEmulator";
import { type TerminalDevice, type TerminalDriverInfo, type TerminalFrame, type TerminalKey, TerminalSlot } from "./TerminalFeed";
import type { Paste, SendImages, TerminalInput } from "./TerminalInput";
import type { TerminalHandle, Terminals } from "./Terminals";

/** How long the view's size must stay still before it is sent. */
export const RESIZE_SETTLE_MS = 150;

/**
 * Where a terminal view is:
 * - `waiting`: not subscribed yet (its view has no size, or its engine is not in the registry);
 * - `loading`: subscribed, its buffer not painted yet («Cargando terminal…»);
 * - `live`: painting its output;
 * - `closed`: the PTY ended (`terminal.closed`): the last screen stays, nothing can be typed;
 * - `failed`: the engine refused `terminal.subscribe`.
 */
export type TerminalPhase = "waiting" | "loading" | "live" | "closed" | "failed";

/** The device a terminal is open on, when it is not this view's (undefined: the engine does not name it). */
export interface TerminalOpenElsewhere {
  readonly device: TerminalDevice | undefined;
}

export interface TerminalViewState {
  readonly phase: TerminalPhase;
  /**
   * The terminal is open on another device: nothing is typed, and the view shows where, with «Abrir aquí», instead
   * of the terminal.
   */
  readonly openElsewhere?: TerminalOpenElsewhere | undefined;
  /** Why `terminal.subscribe` failed (phase `failed`). */
  readonly error?: CallError;
  /** Why the PTY closed (phase `closed`). */
  readonly closedReason?: TerminalClosedReason;
}

/** The system a terminal view uses: the clipboard and the browser. */
export interface TerminalSystem {
  copy(text: string): Promise<void>;
  /** The clipboard's text. */
  paste(): Promise<string>;
  /** The clipboard's images: its image files, or its picture when it holds no text. Empty when what it holds is not one. */
  images(): Promise<File[]>;
  /** Opens an `http(s)` URL in the system's browser. */
  open(url: string): Promise<void>;
}

/** The keyboard the shortcuts follow: ⌘ on macOS, Ctrl+Shift for the terminal's copy and paste elsewhere. */
export type KeyboardStyle = "mac" | "pc";

export interface TerminalControllerOptions {
  readonly terminals: Terminals;
  readonly engineId: string;
  readonly terminalKey: TerminalKey;
  readonly emulator: TerminalEmulator;
  readonly system: TerminalSystem;
  readonly keyboard: KeyboardStyle;
  /** The user's take, just before the view opened (the Terminal button): its subscription takes the terminal. */
  readonly take?: boolean;
  /**
   * The clipboard's images, to send to the terminal of a session on another computer, whose programs cannot read this
   * one's clipboard; undefined when it holds none. Without it, a paste is the clipboard's text.
   */
  readonly readImages?: () => Promise<SendImages | undefined>;
  readonly onClosed?: (reason: TerminalClosedReason) => void;
  readonly onFailed?: (error: CallError) => void;
  /** Opens a web link: where the session's links go (the view's `openSessionLink`); the system's browser unless given. */
  readonly openLink?: (url: string) => Promise<unknown>;
  readonly logger?: ConnectionLogger;
  /** For the tests: the timer of the relayout's wait. */
  readonly setTimer?: (run: () => void, ms: number) => unknown;
  readonly clearTimer?: (timer: unknown) => void;
}

const WEB_LINK = /^https?:\/\//i;

export class TerminalController {
  /** What the view paints over the emulator. */
  readonly state = new StateValue<TerminalViewState>({ phase: "waiting" });

  private readonly o: TerminalControllerOptions;
  private readonly emulator: TerminalEmulator;
  /** The user took the terminal before it was followed: its subscription takes it. */
  private takeNext: boolean;
  private readonly encoder = new TextEncoder();
  private readonly stops: (() => void)[] = [];
  private handle: TerminalHandle | undefined;
  /** The view's size, as last measured and told (undefined while it has none). */
  private viewSize: TerminalSize | undefined;
  private timer: unknown;
  private connected = true;
  /** The next output is the buffer of a (new) subscription: it ends the loading. */
  private awaitingBuffer = true;
  /** A `terminal.drive` was sent and its `terminal.driver` has not come yet (a second press sends nothing). */
  private drivePending = false;
  private disposed = false;
  private readonly typing: TerminalInput;

  constructor(options: TerminalControllerOptions) {
    this.o = options;
    this.emulator = options.emulator;
    this.takeNext = options.take === true;
    this.typing = options.terminals.input(options.engineId, options.terminalKey);
    this.stops.push(this.emulator.onData((data) => this.input(data)));
    this.emulator.onKey((event) => this.key(event));
    this.emulator.onLink((event, uri) => this.link(event, uri));
    this.emulator.setInputEnabled(false);
  }

  /** The view's element is laid out: subscribes at its size (or waits for one). */
  start(): void {
    this.layout();
  }

  /** The view's size may have changed (a window resized, a divider moved): looked at once it settles. */
  relayout(): void {
    if (this.disposed) return;
    const clear = this.o.clearTimer ?? ((timer) => clearTimeout(timer as ReturnType<typeof setTimeout>));
    const set = this.o.setTimer ?? ((run, ms) => setTimeout(run, ms));
    if (this.timer !== undefined) clear(this.timer);
    this.timer = set(() => {
      this.timer = undefined;
      this.layout();
    }, RESIZE_SETTLE_MS);
  }

  /** The engine's connection came or went: without it nothing is typed, and the view says so. */
  setConnected(connected: boolean): void {
    this.connected = connected;
    this.updateInput();
    // Not subscribed yet (its engine was not in the registry): try again now.
    if (connected && this.handle === undefined) this.layout();
  }

  /**
   * The user's gesture that brings the terminal to this view: before it is followed, its subscription takes it;
   * open on another device («Abrir aquí»), `terminal.drive` at the view's size.
   */
  take(): void {
    if (this.disposed) return;
    if (this.handle === undefined) {
      this.takeNext = true;
      return;
    }
    if (this.state.value.openElsewhere !== undefined) this.takeDriving();
  }

  /** The view leaves: the terminal is unsubscribed once no other view shows it. */
  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    if (this.timer !== undefined) (this.o.clearTimer ?? ((timer) => clearTimeout(timer as ReturnType<typeof setTimeout>)))(this.timer);
    for (const stop of this.stops) stop();
    this.handle?.close();
    this.handle = undefined;
  }

  // --- The size --------------------------------------------------------------------------------

  private layout(): void {
    if (this.disposed) return;
    const size = this.emulator.measure();
    // A view without a size (hidden) sends nothing: never a size of 0.
    if (size === undefined) return;
    if (this.handle === undefined) {
      this.viewSize = size;
      this.subscribe(size);
      return;
    }
    if (this.viewSize !== undefined && sameSize(this.viewSize, size)) return;
    this.viewSize = size;
    if (this.drives()) this.emulator.resize(size.cols, size.rows);
    // `terminal.resize` while this view drives; only kept by the registry (and the engine) otherwise.
    this.handle.resize(size.cols, size.rows);
  }

  private subscribe(size: TerminalSize): void {
    const handle = this.o.terminals.attach(this.o.engineId, this.o.terminalKey, { frame: (frame) => this.frame(frame) }, size.cols, size.rows, { take: this.takeNext });
    if (handle === undefined) return;
    this.takeNext = false;
    this.handle = handle;
    this.emulator.resize(size.cols, size.rows);
    this.awaitingBuffer = true;
    this.set({ phase: "loading" });
  }

  private drives(): boolean {
    return this.handle?.driver?.isMe === true;
  }

  /** `terminal.drive` at the view's size, once until the engine says who drives. */
  private takeDriving(): void {
    const size = this.viewSize;
    if (this.handle === undefined || size === undefined || !this.connected || this.drivePending) return;
    const phase = this.state.value.phase;
    if (phase !== "loading" && phase !== "live") return;
    this.drivePending = true;
    this.handle.drive(size.cols, size.rows);
  }

  private applyDriver(driver: TerminalDriverInfo | undefined): void {
    if (driver === undefined) return;
    this.drivePending = false;
    if (driver.isMe) {
      const size = this.viewSize;
      if (size !== undefined) {
        this.emulator.resize(size.cols, size.rows);
        // It drives at a size the view no longer has (a relayout while another drove): the view's size.
        if (driver.cols !== size.cols || driver.rows !== size.rows) this.handle?.resize(size.cols, size.rows);
      }
    } else this.emulator.resize(driver.cols, driver.rows);
    const openOn = driver.openOn;
    this.set({ openElsewhere: openOn.kind === "elsewhere" ? { device: openOn.device } : undefined });
  }

  // --- The frames ------------------------------------------------------------------------------

  private async frame(frame: TerminalFrame): Promise<void> {
    if (this.disposed) return;
    switch (frame.kind) {
      case "output": {
        const first = this.awaitingBuffer;
        this.awaitingBuffer = false;
        if (first) this.applyDriver(this.handle?.driver);
        await this.emulator.write(frame.bytes);
        if (first && this.state.value.phase === "loading") this.set({ phase: "live" });
        return;
      }
      case "resubscribed":
        // The buffer from scratch follows: what was painted goes, nothing is painted twice.
        this.emulator.reset();
        this.awaitingBuffer = true;
        this.drivePending = false;
        this.set({ phase: "loading" });
        return;
      case "driver":
        this.applyDriver(frame);
        return;
      case "closed":
        this.set({ phase: "closed", closedReason: frame.reason, openElsewhere: undefined });
        this.o.onClosed?.(frame.reason);
        return;
      case "failed":
        this.set({ phase: "failed", error: frame.error, openElsewhere: undefined });
        this.o.onFailed?.(frame.error);
        return;
    }
  }

  // --- What the user does ----------------------------------------------------------------------

  /** What the emulator makes of keys and pastes: in order ({@link TerminalInput}); nothing without connection. */
  private input(data: string): void {
    if (this.canType() && this.handle !== undefined) this.typing.type(this.encoder.encode(data));
  }

  /** The copy and paste shortcuts; every other key goes to the emulator (Ctrl+C is `\u0003`). */
  private key(event: KeyboardEvent): boolean {
    const action = shortcutOf(event, this.o.keyboard);
    if (action === undefined) return !this.agentPaste(event);
    if (event.type !== "keydown") return false;
    event.preventDefault();
    if (action === "copy") this.copySelection();
    else this.pasteClipboard();
    return false;
  }

  /**
   * Ctrl+V is an agent's own key for the clipboard's image, which it would look for on its computer: the images of this
   * one's go instead, and the key only when there are none. A shell's Ctrl+V is no paste (vim's block selection).
   */
  private agentPaste(event: KeyboardEvent): boolean {
    if (this.o.readImages === undefined || this.o.terminalKey.slot !== TerminalSlot.AGENT || !isCtrlV(event)) return false;
    if (event.type !== "keydown") return true;
    event.preventDefault();
    if (this.canType()) this.paste(this.o.readImages, async () => CTRL_V);
    return true;
  }

  /** Pastes the clipboard's images, or else `text`, in order with what is typed ({@link TerminalInput}). */
  private paste(readImages: () => Promise<SendImages | undefined>, text: () => Promise<string>): void {
    const read = async (): Promise<Paste | undefined> => (await readImages()) ?? this.encoder.encode(await text());
    this.typing.paste(
      read().catch((e: unknown) => {
        this.log("terminal_paste_failed", e);
        return undefined;
      }),
    );
  }

  /** Whether some text is selected (the context menu's «Copiar»). */
  hasSelection(): boolean {
    return this.emulator.selection() !== "";
  }

  /** Whether a paste would reach the terminal now (the context menu's «Pegar»). */
  canPaste(): boolean {
    return this.canType();
  }

  /** Copies the selection to the system's clipboard; nothing without one. */
  copySelection(): void {
    const selected = this.emulator.selection();
    if (selected !== "") void this.o.system.copy(selected).catch((e: unknown) => this.log("terminal_copy_failed", e));
  }

  /** Pastes the system's clipboard: its images where they can be, or its text; nothing while it cannot type. */
  pasteClipboard(): void {
    if (!this.canType()) return;
    if (this.o.readImages !== undefined) {
      // The view may be gone when the clipboard answers: nothing then depends on its emulator.
      const bracketed = this.emulator.bracketsPastes;
      this.paste(this.o.readImages, async () => {
        const text = await this.o.system.paste();
        return text === "" ? "" : pastedText(text, bracketed);
      });
      return;
    }
    void this.o.system
      .paste()
      .then((text) => {
        if (text !== "" && this.canType()) this.emulator.paste(text);
      })
      .catch((e: unknown) => this.log("terminal_paste_failed", e));
  }

  /** A web link with the system's modifier (Ctrl, ⌘ on macOS) opens as it is, where {@link TerminalControllerOptions.openLink} says. */
  private link(event: MouseEvent, uri: string): void {
    const modifier = this.o.keyboard === "mac" ? event.metaKey : event.ctrlKey;
    if (!modifier || !WEB_LINK.test(uri)) return;
    const open = this.o.openLink ?? ((url: string) => this.o.system.open(url));
    void open(uri).catch((e: unknown) => this.log("terminal_open_link_failed", e));
  }

  /** Whether what is typed reaches the terminal: connected, painting, and not open on another device. */
  private canType(): boolean {
    const phase = this.state.value.phase;
    return !this.disposed && this.connected && (phase === "live" || phase === "loading") && this.state.value.openElsewhere === undefined;
  }

  private updateInput(): void {
    this.emulator.setInputEnabled(this.canType());
  }

  private set(change: Partial<TerminalViewState>): void {
    const next: TerminalViewState = { ...this.state.value, ...change };
    if (next.phase !== "failed") delete (next as { error?: CallError }).error;
    if (next.phase !== "closed") delete (next as { closedReason?: TerminalClosedReason }).closedReason;
    if (next.openElsewhere === undefined) delete (next as { openElsewhere?: TerminalOpenElsewhere }).openElsewhere;
    this.state.set(next);
    this.updateInput();
  }

  private log(event: string, error: unknown): void {
    (this.o.logger ?? NO_LOGGER)(event, { engine_id: this.o.engineId, session_id: this.o.terminalKey.sessionId, slot: this.o.terminalKey.slot, error: String(error) });
  }
}

const CTRL_V = "\u0016";

function isCtrlV(event: Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">): boolean {
  if (!event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return false;
  return event.code === "KeyV" || event.key.toLowerCase() === "v";
}

/** The terminal's copy or paste shortcut `event` is, if any: ⌘C/⌘V on macOS, Ctrl+Shift+C/V elsewhere. */
export function shortcutOf(event: Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">, keyboard: KeyboardStyle): "copy" | "paste" | undefined {
  if (event.altKey) return undefined;
  const pressed = keyboard === "mac" ? event.metaKey && !event.ctrlKey && !event.shiftKey : event.ctrlKey && event.shiftKey && !event.metaKey;
  if (!pressed) return undefined;
  const letter = event.code === "KeyC" || event.code === "KeyV" ? event.code.slice(3).toLowerCase() : event.key.toLowerCase();
  if (letter === "c") return "copy";
  if (letter === "v") return "paste";
  return undefined;
}

function sameSize(a: TerminalSize, b: TerminalSize): boolean {
  return a.cols === b.cols && a.rows === b.rows;
}
