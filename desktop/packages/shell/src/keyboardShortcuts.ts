/*
 * The keyboard shortcuts window's table (Linux and Windows; window/MainMenu.tsx): what the window answers to, from the
 * same pieces that run it. The main menu's entries with a shortcut, the main menu's own key, the way back in
 * Settings, the session moves of `windowActions`, the panels' commands (`PANEL_COMMANDS`) and the editing keys, which
 * the page and the terminal answer themselves.
 */
import type { App } from "./app";
import type { TextKey } from "./feature";
import { MAIN_MENU_KEY, WINDOW_TEXTS, mainMenuModel } from "./menu";
import { PANEL_COMMANDS } from "./panelCommands";
import { type Shortcut, WINDOW_ACTIONS, backShortcut, shortcutLabel, windowShortcut } from "./windowActions";

/** One line of the table: what it does and its keys; several combinations are alternatives («Esc» or «Alt+←»). */
export interface ShortcutRow {
  readonly id: string;
  /** Already translated. */
  readonly text: string;
  /** Each one a combination written for the system, its keys joined with `+` (`Ctrl+Shift+Tab`). */
  readonly keys: readonly string[];
}

export interface ShortcutGroup {
  readonly id: "general" | "sessions" | "panels" | "edit";
  /** Already translated. */
  readonly title: string;
  readonly rows: readonly ShortcutRow[];
}

const ctrl = (key: string, shift = false): Shortcut => ({ key, ctrl: true, meta: false, shift });

/** The editing keys: the page's (the WebView edits with them, with no menu) and the terminal's copy and paste. */
export const EDIT_KEYS: readonly { readonly id: string; readonly text: TextKey; readonly shortcut: Shortcut }[] = [
  { id: "undo", text: "edit_undo", shortcut: ctrl("z") },
  { id: "redo", text: "edit_redo", shortcut: ctrl("z", true) },
  { id: "cut", text: "edit_cut", shortcut: ctrl("x") },
  { id: "copy", text: "edit_copy", shortcut: ctrl("c") },
  { id: "paste", text: "edit_paste", shortcut: ctrl("v") },
  { id: "selectAll", text: "edit_select_all", shortcut: ctrl("a") },
  // In a terminal Ctrl+C reaches the process (`TerminalController.shortcutOf`).
  { id: "terminalCopy", text: "shortcuts_terminal_copy", shortcut: ctrl("c", true) },
  { id: "terminalPaste", text: "shortcuts_terminal_paste", shortcut: ctrl("v", true) },
];

/** The table of the keyboard shortcuts window: general, sessions, panels and editing, Shift named in the app's language. */
export function keyboardShortcutGroups(app: App): ShortcutGroup[] {
  const { t } = app.texts;
  const os = app.windowChrome.os;
  const label = (shortcut: Shortcut): string => shortcutLabel(shortcut, os, t("key_shift"));
  const menu = mainMenuModel(app);
  const withShortcut = menu.filter((entry) => entry.shortcut !== undefined && entry.id !== "quit");
  const quit = menu.find((entry) => entry.id === "quit");
  const general: ShortcutRow[] = [
    ...withShortcut.map((entry) => ({ id: entry.id, text: entry.text, keys: [entry.shortcut?.label ?? ""] })),
    { id: "main_menu", text: t("main_menu"), keys: [MAIN_MENU_KEY] },
    { id: "back", text: t("back"), keys: ["Esc", backShortcut(os)] },
    ...(quit?.shortcut === undefined ? [] : [{ id: quit.id, text: quit.text, keys: [quit.shortcut.label] }]),
  ];
  return [
    { id: "general", title: t("shortcuts_general"), rows: general },
    {
      id: "sessions",
      title: t("sessions"),
      rows: WINDOW_ACTIONS.map((action) => ({ id: action, text: t(WINDOW_TEXTS[action]), keys: [label(windowShortcut(action, os).shortcut)] })),
    },
    { id: "panels", title: t("shortcuts_panels"), rows: PANEL_COMMANDS.map((command) => ({ id: command.id, text: t(command.text), keys: [label(command.shortcut)] })) },
    { id: "edit", title: t("edit_menu"), rows: EDIT_KEYS.map((row) => ({ id: row.id, text: t(row.text), keys: [label(row.shortcut)] })) },
  ];
}
