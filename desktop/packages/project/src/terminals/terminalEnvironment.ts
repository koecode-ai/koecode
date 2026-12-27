/*
 * What the terminal views of an app paint with and talk to: the emulator (xterm.js), the system's clipboard and
 * browser (through the core, `@koe/platform`) and the keyboard's style. A test gives its own with
 * `setTerminalEnvironment` (the headless emulator, a clipboard double).
 */
import { clipboardImages, copyText, openUrl } from "@koe/platform";
import type { ClientStore } from "@koe/state";
import type { KeyboardStyle, TerminalSystem } from "./TerminalController";
import type { TerminalEmulatorFactory } from "./TerminalEmulator";
import { XtermEmulator } from "./XtermEmulator";

export interface TerminalEnvironment {
  readonly emulator: TerminalEmulatorFactory;
  readonly system: TerminalSystem;
  readonly keyboard: KeyboardStyle;
  /** The timer of a relayout's wait (the tests' clock; `setTimeout` otherwise). */
  readonly timers: TerminalTimers;
}

export interface TerminalTimers {
  set(run: () => void, ms: number): unknown;
  clear(timer: unknown): void;
}

/** `setTimeout` and `clearTimeout`. */
export const SYSTEM_TIMERS: TerminalTimers = {
  set: (run, ms) => setTimeout(run, ms),
  clear: (timer) => clearTimeout(timer as ReturnType<typeof setTimeout>),
};

/** The system's clipboard and browser: copy and open through the core, paste from the web view's clipboard. */
export const SYSTEM_TERMINAL: TerminalSystem = {
  copy: (text) => copyText(text),
  paste: () => navigator.clipboard.readText(),
  images: async () => {
    const files = await clipboardImages();
    if (files.length > 0) return files;
    // On Windows the core gives only files: a picture comes from the web view.
    try {
      if ((await navigator.clipboard.readText()) !== "") return [];
      const pictures: File[] = [];
      for (const item of await navigator.clipboard.read()) {
        const type = item.types.find((type) => type.startsWith("image/"));
        if (type !== undefined) pictures.push(new File([await item.getType(type)], "clipboard", { type }));
      }
      return pictures;
    } catch {
      // An empty clipboard, or a web view that gives no pictures.
      return [];
    }
  },
  open: (url) => openUrl(url),
};

/** ⌘ on macOS (development), Ctrl+Shift elsewhere (Linux, Windows). */
export function systemKeyboard(): KeyboardStyle {
  return typeof navigator !== "undefined" && /Mac/i.test(navigator.platform || navigator.userAgent) ? "mac" : "pc";
}

const byClient = new WeakMap<ClientStore, Partial<TerminalEnvironment>>();

/** The terminal environment of the app whose state is `client`: the system's, with what a test replaced. */
export function terminalEnvironmentOf(client: ClientStore): TerminalEnvironment {
  const given = byClient.get(client) ?? {};
  return {
    emulator: given.emulator ?? (() => new XtermEmulator()),
    system: given.system ?? SYSTEM_TERMINAL,
    keyboard: given.keyboard ?? systemKeyboard(),
    timers: given.timers ?? SYSTEM_TIMERS,
  };
}

/** Gives the app whose state is `client` another terminal environment (the tests' doubles). */
export function setTerminalEnvironment(client: ClientStore, environment: Partial<TerminalEnvironment>): void {
  byClient.set(client, { ...byClient.get(client), ...environment });
}
