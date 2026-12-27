/*
 * The terminal's renderer: xterm's WebGL one, which draws the block elements and box drawing characters itself so
 * Claude Code's logo looks solid whatever the font, and the DOM one when WebGL 2 is missing or its context is lost.
 * jsdom has no WebGL: the addon is a double that starts or fails as each case asks.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const webgl = vi.hoisted(() => ({
  /** Whether the next addon finds WebGL 2 when xterm activates it. */
  available: true,
  addons: [] as FakeWebglAddon[],
}));

class FakeWebglAddon {
  disposed = 0;
  /** Whether the terminal allowed transparency when the addon started (grey antialiasing in its glyph atlas). */
  transparency: boolean | undefined;
  private readonly lossListeners: (() => void)[] = [];
  constructor() {
    webgl.addons.push(this);
  }
  activate(terminal: { options: { allowTransparency?: boolean } }): void {
    this.transparency = terminal.options.allowTransparency;
    if (!webgl.available) throw new Error("WebGL2 not supported");
  }
  onContextLoss = (listener: () => void) => {
    this.lossListeners.push(listener);
    return { dispose: () => {} };
  };
  loseContext(): void {
    for (const listener of this.lossListeners) listener();
  }
  dispose(): void {
    this.disposed++;
  }
}

vi.mock("@xterm/addon-webgl", () => ({ WebglAddon: FakeWebglAddon }));

const { XtermEmulator } = await import("../src/terminals/XtermEmulator");

function opened(): InstanceType<typeof XtermEmulator> {
  const element = document.createElement("div");
  document.body.append(element);
  const emulator = new XtermEmulator();
  emulator.open(element);
  return emulator;
}

describe("the terminal's renderer", () => {
  beforeEach(() => {
    webgl.available = true;
    webgl.addons.length = 0;
    // xterm watches the device pixel ratio, which jsdom has no media queries for.
    vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    document.body.innerHTML = "";
  });

  it("paints with WebGL once the terminal is in the page, so block and box characters are xterm's own", () => {
    const emulator = opened();
    try {
      expect(emulator.renderer).toBe("webgl");
      expect(webgl.addons).toHaveLength(1);
      // Its text antialiased in grey, as the rest of the app's, not with colour fringes.
      expect(webgl.addons[0]!.transparency).toBe(true);
    } finally {
      emulator.dispose();
    }
    expect(webgl.addons[0]!.disposed).toBeGreaterThan(0);
  });

  it("keeps the DOM renderer when the web view has no WebGL 2", () => {
    webgl.available = false;
    const emulator = opened();
    try {
      expect(emulator.renderer).toBe("dom");
      expect(webgl.addons[0]!.disposed).toBe(1);
    } finally {
      emulator.dispose();
    }
  });

  it("goes back to the DOM renderer when the WebGL context is lost", () => {
    const emulator = opened();
    try {
      webgl.addons[0]!.loseContext();
      expect(emulator.renderer).toBe("dom");
      expect(webgl.addons[0]!.disposed).toBe(1);
    } finally {
      emulator.dispose();
    }
  });
});
