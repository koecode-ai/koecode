/**
 * The editor's theme follows the window's: the app's Appearance when it forces one, else the system's scheme, and it
 * changes while the app runs.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { monacoTheme, watchMonacoTheme } from "../src/monaco/MonacoFrame";

const root = document.documentElement;

afterEach(() => {
  delete root.dataset["theme"];
  vi.unstubAllGlobals();
});

function systemDark(dark: boolean) {
  const listeners = new Set<() => void>();
  const media = {
    get matches() {
      return dark;
    },
    addEventListener: (_: string, listener: () => void) => listeners.add(listener),
    removeEventListener: (_: string, listener: () => void) => listeners.delete(listener),
  };
  vi.stubGlobal("matchMedia", () => media);
  return {
    set(value: boolean) {
      dark = value;
      for (const listener of listeners) listener();
    },
    listeners,
  };
}

describe("the editor's theme", () => {
  it("is the forced Appearance over the system's scheme", () => {
    systemDark(false);
    root.dataset["theme"] = "dark";
    expect(monacoTheme()).toBe("vs-dark");
    root.dataset["theme"] = "light";
    expect(monacoTheme()).toBe("vs");
  });

  it("is the system's scheme on System", () => {
    systemDark(true);
    root.dataset["theme"] = "system";
    expect(monacoTheme()).toBe("vs-dark");
  });

  it("tells each change of the Appearance or the system, once, until stopped", async () => {
    const system = systemDark(false);
    root.dataset["theme"] = "system";
    const seen: string[] = [];
    const stop = watchMonacoTheme((theme) => seen.push(theme));
    root.dataset["theme"] = "dark";
    await Promise.resolve();
    root.dataset["theme"] = "system";
    await Promise.resolve();
    system.set(true);
    system.set(true);
    stop();
    expect(seen).toEqual(["vs-dark", "vs", "vs-dark"]);
    expect(system.listeners.size).toBe(0);
  });
});
