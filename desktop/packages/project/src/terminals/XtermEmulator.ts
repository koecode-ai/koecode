/*
 * The app's terminal emulator: xterm.js with its addons: fit (the size that fits the view), web links
 * (`http(s)://…` in the text), Unicode 11 (wide characters and emoji at the width Claude Code's TUI expects) and WebGL
 * (the renderer, below). It paints with the Mac's terminal colours and font, read from the design tokens when it is
 * opened. xterm.js does ANSI, 256 colours, true colour (SGR 38;2 / 48;2), the alternate screen and the history.
 *
 * The renderer is xterm's WebGL one wherever the web view has WebGL 2 (WebView2 has it without a GPU too, through
 * WARP): it draws the block elements and box drawing characters itself (its `customGlyphs` option, on by default),
 * whole cells that join, so Claude Code's logo and the TUIs' frames look solid whatever the font. Without WebGL 2, or when its context is lost,
 * it is xterm's DOM renderer, which draws them with the font (xterm.js 6 has no canvas renderer).
 */
import { FitAddon } from "@xterm/addon-fit";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebLinksAddon } from "@xterm/addon-web-links";
import { WebglAddon } from "@xterm/addon-webgl";
import { type ITheme, Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import type { TerminalEmulator, TerminalSize } from "./TerminalEmulator";
import { edgeBackground } from "./terminalEdge";

/** Lines of history a terminal keeps. */
export const TERMINAL_SCROLLBACK = 10_000;

/**
 * The design tokens (packages/shell/src/theme/tokens.css) the terminal paints with, by xterm theme field: the Mac's
 * colours (apple/Shared/Terminal/RendererAwareTerminalView.swift, `applyAppearance`). No colour is written in this package.
 */
export const TERMINAL_THEME_TOKENS = Object.freeze({
  background: "--koe-terminal-bg",
  foreground: "--koe-terminal-fg",
  cursor: "--koe-terminal-cursor",
  cursorAccent: "--koe-terminal-cursor-text",
  selectionBackground: "--koe-terminal-selection",
} as const satisfies Partial<Record<keyof ITheme, string>>);

/** The font: the mono stack at the body size (Menlo 13 on the Mac). */
export const TERMINAL_FONT_FAMILY_TOKEN = "--koe-font-mono";
export const TERMINAL_FONT_SIZE_TOKEN = "--koe-text-body";
/** The size when the tokens are not loaded: the Mac's 13. */
const FALLBACK_FONT_SIZE = 13;

/** Which of xterm's renderers paints the terminal. */
export type TerminalRenderer = "webgl" | "dom";

/** Reads a token's value ("" when it is not defined). */
export type TokenReader = (token: string) => string;

/** The tokens as `element` sees them. */
export function tokensOf(element: Element): TokenReader {
  const style = getComputedStyle(element);
  return (token) => style.getPropertyValue(token).trim();
}

/** What the terminal looks like: its theme and font, from the tokens. A token not defined leaves xterm's default. */
export interface TerminalLook {
  readonly theme: ITheme;
  readonly fontFamily: string | undefined;
  readonly fontSize: number;
}

export function terminalLook(read: TokenReader): TerminalLook {
  const theme: Record<string, string> = {};
  for (const [field, token] of Object.entries(TERMINAL_THEME_TOKENS)) {
    const value = read(token);
    if (value !== "") theme[field] = value;
  }
  const fontFamily = read(TERMINAL_FONT_FAMILY_TOKEN);
  const fontSize = Number.parseFloat(read(TERMINAL_FONT_SIZE_TOKEN));
  return {
    theme,
    fontFamily: fontFamily === "" ? undefined : fontFamily,
    fontSize: Number.isFinite(fontSize) && fontSize > 0 ? fontSize : FALLBACK_FONT_SIZE,
  };
}

export class XtermEmulator implements TerminalEmulator {
  private readonly terminal: Terminal;
  private readonly fit = new FitAddon();
  private element: HTMLElement | null = null;
  /** The theme of the tokens, and the background a full-screen program paints at its edges (`terminalEdge.ts`). */
  private theme: ITheme = {};
  private edge: string | undefined;
  private keyHandler: (event: KeyboardEvent) => boolean = () => true;
  private linkHandler: (event: MouseEvent, uri: string) => void = () => {};
  private webgl: WebglAddon | null = null;

  constructor() {
    this.terminal = new Terminal({
      allowProposedApi: true,
      scrollback: TERMINAL_SCROLLBACK,
      cursorBlink: true,
      macOptionIsMeta: true,
      // OSC 8 links go where the plain ones go.
      linkHandler: { activate: (event, uri) => this.linkHandler(event, uri), allowNonHttpProtocols: false },
    });
    this.terminal.loadAddon(this.fit);
    this.terminal.loadAddon(new WebLinksAddon((event, uri) => this.linkHandler(event, uri)));
    this.terminal.loadAddon(new Unicode11Addon());
    this.terminal.unicode.activeVersion = "11";
    this.terminal.attachCustomKeyEventHandler((event) => this.keyHandler(event));
  }

  /** Takes the look from the tokens `element` sees, before xterm measures its cells there. */
  open(element: HTMLElement): void {
    this.element = element;
    const look = terminalLook(tokensOf(element));
    this.theme = look.theme;
    this.terminal.options.theme = look.theme;
    if (look.fontFamily !== undefined) this.terminal.options.fontFamily = look.fontFamily;
    this.terminal.options.fontSize = look.fontSize;
    this.terminal.open(element);
    this.useWebgl();
  }

  /**
   * The WebGL renderer once the terminal is in the page; the DOM one stays when it cannot start or loses its context.
   * With transparency allowed, its glyph atlas draws on a canvas with alpha, so the text is antialiased in grey as the
   * rest of the app's and the DOM renderer's: on an opaque canvas Chromium antialiases it with colour fringes
   * (subpixel). The theme's background stays opaque.
   */
  private useWebgl(): void {
    this.terminal.options.allowTransparency = true;
    const addon = new WebglAddon();
    try {
      this.terminal.loadAddon(addon);
    } catch {
      // No WebGL 2 in this web view.
      addon.dispose();
      return;
    }
    this.webgl = addon;
    // The GPU was reset or the page holds too many contexts: back to the DOM renderer, which repaints the screen.
    addon.onContextLoss(() => this.dropWebgl());
  }

  private dropWebgl(): void {
    const addon = this.webgl;
    this.webgl = null;
    addon?.dispose();
  }

  /** The renderer that paints the terminal now. */
  get renderer(): TerminalRenderer {
    return this.webgl === null ? "dom" : "webgl";
  }

  /** The look it was given (for the tests). */
  get look(): TerminalLook {
    const { theme, fontFamily, fontSize } = this.terminal.options;
    return { theme: { ...theme }, fontFamily, fontSize: fontSize ?? FALLBACK_FONT_SIZE };
  }

  get size(): TerminalSize {
    return { cols: this.terminal.cols, rows: this.terminal.rows };
  }

  measure(): TerminalSize | undefined {
    // A hidden view (no width or height) proposes the addon's minimum: never a size to send.
    if (this.element === null || this.element.clientWidth <= 0 || this.element.clientHeight <= 0) return undefined;
    const proposed = this.fit.proposeDimensions();
    if (proposed === undefined || !Number.isFinite(proposed.cols) || !Number.isFinite(proposed.rows)) return undefined;
    if (proposed.cols <= 0 || proposed.rows <= 0) return undefined;
    return { cols: proposed.cols, rows: proposed.rows };
  }

  resize(cols: number, rows: number): void {
    if (cols === this.terminal.cols && rows === this.terminal.rows) return;
    this.terminal.resize(cols, rows);
  }

  write(bytes: Uint8Array): Promise<void> {
    return new Promise((resolve) =>
      this.terminal.write(bytes, () => {
        this.extendEdges();
        resolve();
      }),
    );
  }

  /** The edges take the background a full-screen program paints, so it reaches the panel's edges; the theme's otherwise. */
  private extendEdges(): void {
    const edge = edgeBackground(this.terminal.buffer.active, this.terminal.cols, this.terminal.rows);
    if (edge === this.edge) return;
    this.edge = edge;
    this.terminal.options.theme = edge === undefined ? this.theme : { ...this.theme, background: edge };
    // What is left under the last whole row is the element's, not xterm's: the same colour.
    if (this.element !== null) this.element.style.backgroundColor = edge ?? "";
  }

  /** The background the terminal paints now: the theme's, or a full-screen program's (for the tests). */
  get background(): string | undefined {
    return this.terminal.options.theme?.background;
  }

  reset(): void {
    this.terminal.reset();
    this.extendEdges();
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
    return this.terminal.getSelection();
  }

  get bracketsPastes(): boolean {
    return this.terminal.modes.bracketedPasteMode;
  }

  paste(text: string): void {
    this.terminal.paste(text);
  }

  setInputEnabled(enabled: boolean): void {
    this.terminal.options.disableStdin = !enabled;
  }

  focus(): void {
    this.terminal.focus();
  }

  dispose(): void {
    this.dropWebgl();
    this.terminal.dispose();
    this.element = null;
  }
}
