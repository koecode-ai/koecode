import type { TrayBackend, TrayEntry, TrayMenu } from "@koe/shell";
import { defaultWindowIcon } from "@tauri-apps/api/app";
import type { MenuItem, PredefinedMenuItem, Submenu } from "@tauri-apps/api/menu";
import { PlatformError, type PlatformIpc, command, tauriPlatformIpc } from "./ipc";

/** The id of the app's tray icon (one: a page that reloads finds it and changes its menu). */
export const TRAY_ID = "koecode";

/**
 * The system's tray: the icon and its menu with Tauri's tray and menu APIs (`core:tray`, `core:menu`,
 * part of `core:default`; the app's `tauri` has the `tray-icon` feature), with the app's icon (`defaultWindowIcon`,
 * which needs its own permission, `core:app:allow-default-window-icon`: without it the icon is never made), and from
 * the plugin `koe-platform`
 * whether this desktop has a tray (`tray_available`), what closing the window does (`keep_in_tray`) and the window
 * to the front (`focus`).
 */
export class TauriTray implements TrayBackend {
  private readonly ipc: PlatformIpc;

  constructor(ipc: PlatformIpc = tauriPlatformIpc) {
    this.ipc = ipc;
  }

  async available(): Promise<boolean> {
    return (await this.call<boolean>("tray_available")) === true;
  }

  async show(menu: TrayMenu): Promise<void> {
    const [{ Menu }, { TrayIcon }] = await Promise.all([import("@tauri-apps/api/menu"), import("@tauri-apps/api/tray")]);
    const built = await Menu.new({ items: await Promise.all(menu.items.map((entry) => nativeEntry(entry))) });
    const icon = await TrayIcon.getById(TRAY_ID);
    if (icon !== null) {
      await icon.setMenu(built);
      await icon.setTooltip(menu.tooltip);
      return;
    }
    const image = await defaultWindowIcon();
    await TrayIcon.new({
      id: TRAY_ID,
      menu: built,
      tooltip: menu.tooltip,
      // Linux's tray icons only open their menu; elsewhere the left button does the same.
      showMenuOnLeftClick: true,
      ...(image === null ? {} : { icon: image }),
    });
  }

  async keepInTray(enabled: boolean): Promise<void> {
    await this.call<void>("keep_in_tray", { enabled });
  }

  async focus(): Promise<void> {
    await this.call<void>("focus");
  }

  async remove(): Promise<void> {
    const { TrayIcon } = await import("@tauri-apps/api/tray");
    await TrayIcon.removeById(TRAY_ID);
  }

  private async call<T>(name: string, args?: Record<string, unknown>): Promise<T> {
    try {
      return await this.ipc.invoke<T>(command(name), args);
    } catch (e) {
      throw PlatformError.from(e);
    }
  }
}

/** One entry of the menu as Tauri's. */
async function nativeEntry(entry: TrayEntry): Promise<MenuItem | PredefinedMenuItem | Submenu> {
  const { MenuItem, PredefinedMenuItem, Submenu } = await import("@tauri-apps/api/menu");
  switch (entry.kind) {
    case "item":
      return MenuItem.new({ id: entry.id, text: entry.text, enabled: entry.enabled, action: () => entry.run() });
    case "separator":
      return PredefinedMenuItem.new({ item: "Separator" });
    case "submenu":
      return Submenu.new({ id: entry.id, text: entry.text, items: await Promise.all(entry.items.map((item) => nativeEntry(item))) });
  }
}

/** The double of the system's tray, for the tests: it keeps the menu shown and lets a test pick an entry. */
export class FakeTray implements TrayBackend {
  /** Whether this desktop has a tray. */
  hasTray: boolean;
  /** The menu on screen, or null without an icon. */
  menu: TrayMenu | null = null;
  /** Every menu shown, in order. */
  readonly menus: TrayMenu[] = [];
  /** Whether closing the window hides it (the app stays in the tray). */
  keepsInTray = false;
  /** How many times the window was brought up. */
  focused = 0;
  /** What showing the icon fails with (the system refuses it), or null: it shows. */
  showFails: Error | null = null;

  constructor(hasTray = true) {
    this.hasTray = hasTray;
  }

  available(): Promise<boolean> {
    return Promise.resolve(this.hasTray);
  }

  show(menu: TrayMenu): Promise<void> {
    if (this.showFails !== null) return Promise.reject(this.showFails);
    this.menu = menu;
    this.menus.push(menu);
    return Promise.resolve();
  }

  keepInTray(enabled: boolean): Promise<void> {
    this.keepsInTray = enabled;
    return Promise.resolve();
  }

  focus(): Promise<void> {
    this.focused++;
    return Promise.resolve();
  }

  remove(): Promise<void> {
    this.menu = null;
    return Promise.resolve();
  }

  /** The entry `id` of the menu on screen (in a submenu too), or undefined. */
  entry(id: string): TrayEntry | undefined {
    const find = (entries: readonly TrayEntry[]): TrayEntry | undefined => {
      for (const entry of entries) {
        if (entry.id === id) return entry;
        if (entry.kind === "submenu") {
          const inner = find(entry.items);
          if (inner !== undefined) return inner;
        }
      }
      return undefined;
    };
    return this.menu === null ? undefined : find(this.menu.items);
  }

  /** The user picks entry `id` of the menu. */
  pick(id: string): void {
    const entry = this.entry(id);
    if (entry?.kind !== "item") throw new Error(`no item ${id} in the tray's menu`);
    if (!entry.enabled) throw new Error(`the tray's item ${id} is disabled`);
    entry.run();
  }
}
