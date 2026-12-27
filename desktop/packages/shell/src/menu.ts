import type { DesktopOs } from "@koe/state";
import type { IconName } from "./icons/symbols";
import type { App } from "./app";
import { type EditCommand, runEditCommand } from "./contextMenuGuard";
import type { MenuItem, TextKey } from "./feature";
import { type Shortcut, type WindowAction, WINDOW_ACTIONS, windowShortcut } from "./windowActions";

/** The app's name: a brand, the same in every language. */
export const APP_NAME = "KoeCode";

export interface MenuEntry {
  readonly id: string;
  /** Already translated. */
  readonly text: string;
  /** Tauri's accelerator syntax (`CmdOrCtrl+,`). */
  readonly accelerator?: string;
  /**
   * The system's own edit item (macOS, where it reaches the focused field and brings its shortcut); `run` acts
   * through the DOM everywhere else.
   */
  readonly predefined?: "Undo" | "Redo" | "Cut" | "Copy" | "Paste" | "SelectAll";
  /** A separator goes before it. */
  readonly separatorBefore?: boolean;
  run(): void;
}

export interface MenuGroup {
  readonly id: "app" | "edit" | "window" | "help";
  readonly text: string;
  readonly items: readonly MenuEntry[];
}

const EDIT_ITEMS: readonly { readonly id: EditCommand; readonly text: TextKey; readonly predefined: NonNullable<MenuEntry["predefined"]>; readonly separatorBefore?: boolean }[] = [
  { id: "undo", text: "edit_undo", predefined: "Undo" },
  { id: "redo", text: "edit_redo", predefined: "Redo" },
  { id: "cut", text: "edit_cut", predefined: "Cut", separatorBefore: true },
  { id: "copy", text: "edit_copy", predefined: "Copy" },
  { id: "paste", text: "edit_paste", predefined: "Paste" },
  { id: "selectAll", text: "edit_select_all", predefined: "SelectAll" },
];

/** The Window menu's names of the session moves (the Mac's), also the shortcuts window's. */
export const WINDOW_TEXTS: Readonly<Record<WindowAction, TextKey>> = {
  next_session: "next_session",
  previous_session: "previous_session",
  next_session_needing_you: "next_session_needing_you",
  close_session: "close_session",
};

/**
 * The app's menu in the menu bar of macOS (`installMenu`; Linux and Windows have the window's main menu,
 * `mainMenuModel`): Settings (`Cmd+,`) and Quit, which goes through the question of quitting; Edit with the system's
 * items (undo, redo, cut, copy, paste, select all); Window with the Mac's session moves (`windowActions`) and their
 * shortcuts; and Help with what the features registered (`Feature.helpMenu`), left out when it has nothing.
 *
 * The Edit items carry no accelerator of their own: on macOS the system's items bring theirs, and anywhere else a
 * native Ctrl+C would take the key from the terminal, where it must reach the process as ^C.
 */
export function menuModel(app: App): MenuGroup[] {
  const { t } = app.texts;
  const groups: MenuGroup[] = [
    {
      id: "app",
      text: APP_NAME,
      items: [
        { id: "settings", text: t("settings"), accelerator: "CmdOrCtrl+,", run: () => app.navigation.openSettings() },
        { id: "quit", text: t("quit_confirm_quit"), accelerator: "CmdOrCtrl+Q", run: () => void app.requestQuit() },
      ],
    },
    {
      id: "edit",
      text: t("edit_menu"),
      items: EDIT_ITEMS.map((item) => ({
        id: `edit.${item.id}`,
        text: t(item.text),
        predefined: item.predefined,
        ...(item.separatorBefore === true ? { separatorBefore: true } : {}),
        run: () => void runEditCommand(item.id, app),
      })),
    },
    {
      id: "window",
      text: t("window_menu"),
      items: WINDOW_ACTIONS.map((action) => ({
        id: `window.${action}`,
        text: t(WINDOW_TEXTS[action]),
        accelerator: windowShortcut(action, app.windowChrome.os).accelerator,
        ...(action === "close_session" ? { separatorBefore: true } : {}),
        run: () => void app.windowActions.run(action),
      })),
    },
  ];
  const help = app.composition.helpMenu;
  if (help.length > 0) {
    groups.push({
      id: "help",
      text: t("help"),
      items: help.map((item) => {
        const accelerator = item.shortcut?.(app.windowChrome.os)?.accelerator;
        return {
          id: `help.${item.id}`,
          text: t(item.title),
          ...(accelerator === undefined ? {} : { accelerator }),
          run: () => runHelpItem(app, item),
        };
      }),
    });
  }
  return groups;
}

/** Runs a Help item with the app; one that throws is logged, never passed on to the menu that ran it. */
function runHelpItem(app: App, item: MenuItem): void {
  try {
    item.run(app.context);
  } catch (e) {
    app.log("help_item_failed", { item: item.id, error: String(e) });
  }
}

/** A shortcut as the window catches it (`shortcut`) and as a menu or the shortcuts window writes it (`label`). */
export interface AppShortcut {
  readonly label: string;
  readonly shortcut: Shortcut;
}

/** Settings: Ctrl+, (GNOME's and Windows' preferences). */
export const SETTINGS_SHORTCUT: AppShortcut = { label: "Ctrl+,", shortcut: { key: ",", ctrl: true, meta: false, shift: false } };
/**
 * The keyboard shortcuts window: Ctrl+?, written as GNOME writes it (the `?` already says Shift, which every layout
 * needs for it).
 */
export const KEYBOARD_SHORTCUTS_SHORTCUT: AppShortcut = { label: "Ctrl+?", shortcut: { key: "?", ctrl: true, meta: false, shift: true } };
/** Quit: Ctrl+Q, with the focus anywhere, the terminal included, as the menu bar's accelerator did. */
export const QUIT_SHORTCUT: AppShortcut = { label: "Ctrl+Q", shortcut: { key: "q", ctrl: true, meta: false, shift: false } };
/** The key that opens the main menu, as in GNOME's apps (F10) and Windows' menus. */
export const MAIN_MENU_KEY = "F10";

/** An entry of the main menu (Linux and Windows): already translated, with its shortcut, if it has one. */
export interface MainMenuEntry {
  readonly id: string;
  readonly text: string;
  /** Its symbol, where the system's menus show icons (ui/Menu). */
  readonly icon?: IconName;
  readonly shortcut?: AppShortcut;
  /** A separator goes before it. */
  readonly separatorBefore?: boolean;
  run(): void;
}

/**
 * Whether the window draws its own main menu: on Linux and Windows, which have no menu bar (GNOME's apps have none,
 * and a classic one is not Windows 11's); on macOS the menu is the system's, in the menu bar of the screen.
 */
export function hasMainMenu(os: DesktopOs): boolean {
  return os !== "macos";
}

/**
 * The main menu of Linux and Windows (the button over the sidebar, window/MainMenu.tsx), from the same pieces as the
 * macOS menu bar (`menuModel`): Settings, the keyboard shortcuts and the Help items with `mainMenu: "help"` (the
 * guide); then those with `mainMenu: "app"` (What's new, updates, «Acerca de»); and Quit apart at the end, because
 * closing the window may only hide it in the tray. Edit and Window have no entries: the page edits with the keys
 * itself, the window runs the session moves on their keys, and the shortcuts window lists them.
 */
export function mainMenuModel(app: App): MainMenuEntry[] {
  const { t } = app.texts;
  const os = app.windowChrome.os;
  const help = (section: "help" | "app"): MainMenuEntry[] =>
    app.composition.helpMenu
      .filter((item) => item.mainMenu === section)
      .map((item, index) => {
        const shortcut = item.shortcut?.(os);
        return {
          id: `help.${item.id}`,
          text: t(item.title),
          ...(item.icon === undefined ? {} : { icon: item.icon }),
          ...(shortcut === undefined ? {} : { shortcut: { label: shortcut.accelerator, shortcut: shortcut.shortcut } }),
          ...(section === "app" && index === 0 ? { separatorBefore: true } : {}),
          run: () => runHelpItem(app, item),
        };
      });
  return [
    { id: "settings", text: t("settings"), icon: "gearshape", shortcut: SETTINGS_SHORTCUT, run: () => app.navigation.openSettings() },
    { id: "keyboard_shortcuts", text: t("keyboard_shortcuts"), icon: "keyboard", shortcut: KEYBOARD_SHORTCUTS_SHORTCUT, run: () => app.showKeyboardShortcuts() },
    ...help("help"),
    ...help("app"),
    { id: "quit", text: t("quit_confirm_quit"), icon: "power", shortcut: QUIT_SHORTCUT, separatorBefore: true, run: () => void app.requestQuit() },
  ];
}

/** Whatever shows the menu: the system's (Tauri), or a test's double. */
export interface MenuBackend {
  setAppMenu(groups: readonly MenuGroup[]): Promise<void>;
}

/**
 * The native menu, built with Tauri's menu API (`core:menu`, part of `core:default`). `predefinedEdit` says whether
 * the system's edit items reach the WebView (macOS); elsewhere they are plain items that act through the DOM.
 */
export function tauriMenuBackend(options: { readonly predefinedEdit: boolean }): MenuBackend {
  return {
    async setAppMenu(groups) {
      const { Menu, MenuItem, PredefinedMenuItem, Submenu } = await import("@tauri-apps/api/menu");
      const native = async (item: MenuEntry) =>
        item.predefined !== undefined && options.predefinedEdit
          ? PredefinedMenuItem.new({ item: item.predefined, text: item.text })
          : MenuItem.new({
              id: item.id,
              text: item.text,
              action: () => item.run(),
              ...(item.accelerator === undefined ? {} : { accelerator: item.accelerator }),
            });
      const submenus = await Promise.all(
        groups.map(async (group) => {
          const items = [];
          for (const item of group.items) {
            if (item.separatorBefore === true) items.push(await PredefinedMenuItem.new({ item: "Separator" }));
            items.push(await native(item));
          }
          return Submenu.new({ id: group.id, text: group.text, items });
        }),
      );
      const menu = await Menu.new({ items: submenus });
      await menu.setAsAppMenu();
    },
  };
}

/**
 * Shows the app's menu in the menu bar of macOS. Called once by the app's entry, after composing. On Linux and
 * Windows nothing is installed: the window has its main menu (`mainMenuModel`) instead of a menu bar.
 */
export function installMenu(app: App, backend: MenuBackend = tauriMenuBackend({ predefinedEdit: app.windowChrome.os === "macos" })): Promise<void> {
  if (hasMainMenu(app.windowChrome.os)) return Promise.resolve();
  return backend.setAppMenu(menuModel(app));
}
