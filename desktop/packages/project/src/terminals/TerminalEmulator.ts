/*
 * The emulator a terminal view paints with. The app's is xterm.js (`XtermEmulator`); the component tests
 * give one over `@xterm/headless`, the same parser without a screen (`src/testing/HeadlessEmulator.ts`).
 */

/** A terminal's size in cells. */
export interface TerminalSize {
  readonly cols: number;
  readonly rows: number;
}

/**
 * A terminal emulator: it parses what the PTY wrote (ANSI, 256 colours, true colour, the alternate screen), keeps
 * the history and turns what the user types or pastes into the bytes a terminal gets.
 */
export interface TerminalEmulator {
  /** Puts it in `element`, which it fills. */
  open(element: HTMLElement): void;

  /** Its size now. */
  readonly size: TerminalSize;

  /** The size that fits its element now; undefined when the element has no size (hidden, not laid out). */
  measure(): TerminalSize | undefined;

  resize(cols: number, rows: number): void;

  /** Parses and paints `bytes`; resolves once painted (the next output waits). */
  write(bytes: Uint8Array): Promise<void>;

  /** Empties the screen and the history: a terminal's buffer from scratch follows. */
  reset(): void;

  /** What the user types or pastes, as the text a PTY gets (Ctrl+C is `\u0003`, a paste may be bracketed). */
  onData(listener: (data: string) => void): () => void;

  /**
   * Looks at each key event before the emulator: `false` keeps the emulator from handling it (the copy and paste
   * shortcuts).
   */
  onKey(handler: (event: KeyboardEvent) => boolean): void;

  /** A link (`http(s)://…` in the text, or an OSC 8 link) was activated with the mouse. */
  onLink(handler: (event: MouseEvent, uri: string) => void): void;

  /** The selected text ("" when nothing is selected). */
  selection(): string;

  /** Whether the program asked for bracketed pastes ({@link pastedText}). */
  readonly bracketsPastes: boolean;

  /** Pastes `text` as the emulator does (bracketed when the program asked): it comes out through {@link onData}. */
  paste(text: string): void;

  /** Whether keys reach {@link onData} (false while it cannot type: closed, no connection). */
  setInputEnabled(enabled: boolean): void;

  focus(): void;

  dispose(): void;
}

/** `text` as an emulator pastes it (xterm.js's rule), for a paste that outlives its view: CR line ends, and `bracketed` when asked. */
export function pastedText(text: string, bracketed: boolean): string {
  const prepared = text.replace(/\r?\n/g, "\r");
  return bracketed ? `\u001b[200~${prepared}\u001b[201~` : prepared;
}

/** Makes the emulator of one terminal view. */
export type TerminalEmulatorFactory = () => TerminalEmulator;
