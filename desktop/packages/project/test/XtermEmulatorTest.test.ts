/*
 * The terminal's look: xterm's theme and font come from the design tokens,
 * the tokens hold the Mac's values, and no colour is written in the package's terminal code.
 */
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  TERMINAL_FONT_FAMILY_TOKEN,
  TERMINAL_FONT_SIZE_TOKEN,
  TERMINAL_THEME_TOKENS,
  XtermEmulator,
  terminalLook,
} from "../src/terminals/XtermEmulator";
import { Terminal as HeadlessTerminal } from "@xterm/headless";
import { pastedText } from "../src/terminals/TerminalEmulator";
import { edgeBackground } from "../src/terminals/terminalEdge";

const HERE = dirname(fileURLToPath(import.meta.url));
const TOKENS_CSS = join(HERE, "../../shell/src/theme/tokens.css");
const SRC = join(HERE, "../src");

/** The `--koe-*` declarations of tokens.css, comments left out. */
function tokens(): Map<string, string> {
  const css = readFileSync(TOKENS_CSS, "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
  const values = new Map<string, string>();
  for (const match of css.matchAll(/(--koe-[\w-]+)\s*:\s*([^;]+);/g)) if (!values.has(match[1]!)) values.set(match[1]!, match[2]!.trim());
  return values;
}

/** The value a token ends up with, following `var(--…)`. */
function resolved(values: Map<string, string>, token: string): string {
  const value = values.get(token) ?? "";
  const reference = /^var\((--koe-[\w-]+)\)$/.exec(value);
  return reference === null ? value : resolved(values, reference[1]!);
}

describe("the terminal's look", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    document.documentElement.removeAttribute("style");
    document.body.innerHTML = "";
  });

  it("maps every theme field and the font to its token", () => {
    const look = terminalLook((token) => `value of ${token}`);
    expect(look.theme).toEqual({
      background: "value of --koe-terminal-bg",
      foreground: "value of --koe-terminal-fg",
      cursor: "value of --koe-terminal-cursor",
      cursorAccent: "value of --koe-terminal-cursor-text",
      selectionBackground: "value of --koe-terminal-selection",
    });
    expect(look.fontFamily).toBe(`value of ${TERMINAL_FONT_FAMILY_TOKEN}`);
  });

  it("takes the size from the body size token, and the Mac's 13 when the tokens are not loaded", () => {
    expect(terminalLook((token) => (token === TERMINAL_FONT_SIZE_TOKEN ? "13px" : "")).fontSize).toBe(13);
    expect(terminalLook((token) => (token === TERMINAL_FONT_SIZE_TOKEN ? "14px" : "")).fontSize).toBe(14);
    const bare = terminalLook(() => "");
    expect(bare.fontSize).toBe(13);
    expect(bare.theme).toEqual({});
    expect(bare.fontFamily).toBeUndefined();
  });

  it("finds the Mac's terminal values in the tokens", () => {
    const values = tokens();
    for (const token of [...Object.values(TERMINAL_THEME_TOKENS), TERMINAL_FONT_FAMILY_TOKEN, TERMINAL_FONT_SIZE_TOKEN]) {
      expect(resolved(values, token), token).not.toBe("");
    }
    // apple/Shared/Terminal/RendererAwareTerminalView.swift, `applyAppearance`: Menlo 13 on rgb(0.102, 0.102, 0.118), text 0.898.
    expect(resolved(values, "--koe-terminal-bg")).toBe("#1a1a1e");
    expect(resolved(values, "--koe-terminal-fg")).toBe("#e5e5e5");
    expect(resolved(values, "--koe-terminal-cursor-text")).toBe("#e5e5e5");
    expect(resolved(values, TERMINAL_FONT_SIZE_TOKEN)).toBe("13px");
    expect(resolved(values, TERMINAL_FONT_FAMILY_TOKEN)).toContain("Menlo");
  });

  it("gives xterm the theme and font of the tokens its element sees when it opens", () => {
    const root = document.documentElement.style;
    root.setProperty("--koe-terminal-bg", "#1a1a1e");
    root.setProperty("--koe-terminal-fg", "#e5e5e5");
    root.setProperty("--koe-terminal-cursor", "#3f638b");
    root.setProperty("--koe-terminal-cursor-text", "#e5e5e5");
    root.setProperty("--koe-terminal-selection", "#00a6b2");
    root.setProperty("--koe-font-mono", "Menlo, monospace");
    root.setProperty("--koe-text-body", "13px");
    // xterm watches the device pixel ratio, which jsdom has no media queries for.
    vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
    const element = document.createElement("div");
    document.body.append(element);
    const emulator = new XtermEmulator();
    // The element inherits the root's tokens in a browser; jsdom does not cascade custom properties, so the element
    // carries them too.
    element.setAttribute("style", root.cssText);
    emulator.open(element);
    try {
      expect(emulator.look).toEqual({
        theme: { background: "#1a1a1e", foreground: "#e5e5e5", cursor: "#3f638b", cursorAccent: "#e5e5e5", selectionBackground: "#00a6b2" },
        fontFamily: "Menlo, monospace",
        fontSize: 13,
      });
    } finally {
      emulator.dispose();
    }
  });

  it("on the alternate screen the terminal's edges take the background a full-screen program paints (OpenCode's)", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
    const element = document.createElement("div");
    element.style.setProperty("--koe-terminal-bg", "#1a1a1e");
    document.body.append(element);
    const emulator = new XtermEmulator();
    emulator.open(element);
    const bytes = (text: string) => new TextEncoder().encode(text);
    try {
      expect(emulator.background).toBe("#1a1a1e");
      // OpenCode's start: the alternate screen, cleared on its own near-black.
      await emulator.write(bytes("\u001b[?1049h\u001b[48;2;10;10;10m\u001b[2J\u001b[H"));
      expect(emulator.background).toBe("#0a0a0a");
      expect(element.style.backgroundColor).toBe("rgb(10, 10, 10)");
      // Back on the normal screen (the program quit): the theme's again.
      await emulator.write(bytes("\u001b[0m\u001b[?1049l"));
      expect(emulator.background).toBe("#1a1a1e");
      expect(element.style.backgroundColor).toBe("");
    } finally {
      emulator.dispose();
    }
  });

  it("a paste written without the emulator is the one xterm.js makes, bracketed or not", async () => {
    vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
    const element = document.createElement("div");
    document.body.append(element);
    const emulator = new XtermEmulator();
    emulator.open(element);
    const data: string[] = [];
    emulator.onData((sent) => data.push(sent));
    const text = "uno\r\ndos\ntres\u001b[A";
    try {
      emulator.paste(text);
      expect(data).toEqual([pastedText(text, emulator.bracketsPastes)]);
      await emulator.write(new TextEncoder().encode("\u001b[?2004h"));
      expect(emulator.bracketsPastes).toBe(true);
      emulator.paste(text);
      expect(data[1]).toBe(pastedText(text, true));
    } finally {
      emulator.dispose();
    }
  });

  it("the edge colour: both right corners alike, true colour or the 256-colour palette, never the theme's 16", async () => {
    const terminal = new HeadlessTerminal({ cols: 20, rows: 5, allowProposedApi: true });
    const write = (text: string) => new Promise<void>((resolve) => terminal.write(text, resolve));
    const edge = () => edgeBackground(terminal.buffer.active, terminal.cols, terminal.rows);
    await write("\u001b[48;2;10;10;10m\u001b[2J");
    // The normal screen is the shell's: its history keeps the theme.
    expect(edge()).toBeUndefined();
    await write("\u001b[?1049h\u001b[48;5;234m\u001b[2J");
    expect(edge()).toBe("#1c1c1c");
    await write("\u001b[48;5;67m\u001b[2J");
    expect(edge()).toBe("#5f87af");
    await write("\u001b[44m\u001b[2J");
    expect(edge()).toBeUndefined();
    await write("\u001b[49m\u001b[2J");
    expect(edge()).toBeUndefined();
    // A panel only at the top: not the edges'.
    await write("\u001b[48;2;10;10;10m\u001b[2J\u001b[5;1H\u001b[49m\u001b[2K");
    expect(edge()).toBeUndefined();
    terminal.dispose();
  });

  it("writes no colour literal in the terminal code", () => {
    for (const folder of ["terminals", "tabs"]) {
      for (const name of readdirSync(join(SRC, folder))) {
        if (!/\.(ts|tsx)$/.test(name)) continue;
        const code = readFileSync(join(SRC, folder, name), "utf8");
        expect(code, `${folder}/${name}`).not.toMatch(/#[0-9a-fA-F]{3,8}\b|\b(?:rgba?|hsla?)\(/);
      }
    }
  });
});
