/*
 * The terminal emulator of the component tests: xterm.js's own parser without a screen (`@xterm/headless`), so what a
 * test reads is what xterm.js made of the bytes (colours, the alternate screen, the history). jsdom lays nothing out:
 * the size that "fits" the view is the one the test gives (`fits`), and keys, pastes and link clicks are played by
 * the test (`press`, `typeText`, `clickLink`, `select`).
 */
import { Terminal } from "@xterm/headless";
import { type TerminalEmulator, type TerminalSize, pastedText } from "../terminals/TerminalEmulator";
import type { TerminalTimers } from "../terminals/terminalEnvironment";

/** A clock the tests move by hand: the relayout's wait of the terminal views (`TerminalEnvironment.timers`). */
export class ManualTimers implements TerminalTimers {
  private now = 0;
  private next = 0;
  private readonly due = new Map<number, { at: number; run: () => void }>();

  set(run: () => void, ms: number): unknown {
    const id = ++this.next;
    this.due.set(id, { at: this.now + ms, run });
    return id;
  }

  clear(timer: unknown): void {
    this.due.delete(timer as number);
  }

  /** Moves the clock `ms` forward, running what falls due, in order. */
  advance(ms: number): void {
    this.now += ms;
    for (;;) {
      const ready = [...this.due.entries()].filter(([, t]) => t.at <= this.now).sort((a, b) => a[1].at - b[1].at || a[0] - b[0])[0];
      if (ready === undefined) return;
      this.due.delete(ready[0]);
      ready[1].run();
    }
  }
}

export class HeadlessEmulator implements TerminalEmulator {
  readonly terminal: Terminal;
  /** What the view measures: undefined plays a hidden view. */
  fits: TerminalSize | undefined;
  /** Every size it was given, in order. */
  readonly sizes: TerminalSize[] = [];
  /** How many times it was emptied for a new buffer. */
  resets = 0;
  disposed = false;
  /** Writes xterm.js has not parsed yet (it parses on a timer): the tests wait for 0. */
  writing = 0;
  inputEnabled = true;
  element: HTMLElement | null = null;
  private keyHandler: (event: KeyboardEvent) => boolean = () => true;
  private linkHandler: (event: MouseEvent, uri: string) => void = () => {};
  private selected = "";

  constructor(fits: TerminalSize | undefined = { cols: 100, rows: 30 }) {
    this.fits = fits;
    this.terminal = new Terminal({ allowProposedApi: true, scrollback: 10_000, cols: 80, rows: 24 });
  }

  open(element: HTMLElement): void {
    this.element = element;
  }

  get size(): TerminalSize {
    return { cols: this.terminal.cols, rows: this.terminal.rows };
  }

  measure(): TerminalSize | undefined {
    return this.fits;
  }

  resize(cols: number, rows: number): void {
    if (cols === this.terminal.cols && rows === this.terminal.rows) return;
    this.sizes.push({ cols, rows });
    this.terminal.resize(cols, rows);
  }

  write(bytes: Uint8Array): Promise<void> {
    this.writing++;
    return new Promise((resolve) =>
      this.terminal.write(bytes, () => {
        this.writing--;
        resolve();
      }),
    );
  }

  reset(): void {
    this.resets++;
    this.terminal.reset();
  }

  onData(listener: (data: string) => void): () => void {
    const subscription = this.terminal.onData(listener);
    return () => subscription.dispose();
  }

  onKey(handler: (event: KeyboardEvent) => boolean): void {
    this.keyHandler = handler;
  }

  onLink(handler: (event: MouseEvent, uri: string) => void): void {
    this.linkHandler = handler;
  }

  selection(): string {
    return this.selected;
  }

  get bracketsPastes(): boolean {
    return this.terminal.modes.bracketedPasteMode;
  }

  paste(text: string): void {
    this.terminal.input(pastedText(text, this.bracketsPastes), true);
  }

  setInputEnabled(enabled: boolean): void {
    this.inputEnabled = enabled;
  }

  /** How many times the view gave it the keyboard focus. */
  focused = 0;

  focus(): void {
    this.focused++;
  }

  dispose(): void {
    this.disposed = true;
    this.terminal.dispose();
  }

  // --- What the tests play -----------------------------------------------------------------------

  /** The user types `text` (as xterm.js turns keys into data): nothing while input is off. */
  typeText(text: string): void {
    if (this.inputEnabled) this.terminal.input(text, true);
  }

  /**
   * A key with its modifiers, through the view's key handler first: a key it lets through comes out as xterm.js
   * makes it (a letter as itself, Ctrl+letter as its control character, Enter as `\r`). Returns whether the
   * emulator handled it.
   */
  press(key: string, modifiers: { ctrlKey?: boolean; shiftKey?: boolean; metaKey?: boolean; altKey?: boolean } = {}): boolean {
    const code = key.length === 1 && /[a-z]/i.test(key) ? `Key${key.toUpperCase()}` : key;
    const event = new KeyboardEvent("keydown", { key, code, cancelable: true, ...modifiers });
    if (!this.keyHandler(event)) return false;
    if (modifiers.metaKey === true) return false;
    if (key === "Enter") this.typeText("\r");
    else if (modifiers.ctrlKey === true && /^[a-z]$/i.test(key)) this.typeText(String.fromCharCode(key.toUpperCase().charCodeAt(0) - 64));
    else if (key.length === 1) this.typeText(key);
    return true;
  }

  /** The user selects `text` in the terminal. */
  select(text: string): void {
    this.selected = text;
  }

  /** The user clicks a link of the terminal, with these modifiers. */
  clickLink(uri: string, modifiers: { ctrlKey?: boolean; metaKey?: boolean } = {}): void {
    this.linkHandler(new MouseEvent("click", modifiers), uri);
  }

  /** The text of the active screen's lines, from the top of the history, trailing spaces trimmed. */
  lines(): string[] {
    const buffer = this.terminal.buffer.active;
    const lines: string[] = [];
    for (let i = 0; i < buffer.length; i++) lines.push((buffer.getLine(i)?.translateToString(true) ?? "").trimEnd());
    while (lines.length > 0 && lines.at(-1) === "") lines.pop();
    return lines;
  }

  /** The active screen's text, its lines joined. */
  text(): string {
    return this.lines().join("\n");
  }
}
