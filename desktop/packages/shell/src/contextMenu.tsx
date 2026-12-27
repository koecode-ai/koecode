/*
 * The context menu: the only way to give an element a right-click menu, as the Mac's `.contextMenu`. The entries are
 * data, computed when the menu opens so the state never goes stale, and they are drawn by the app's one menu piece,
 * `ui/Menu` (`contextMenuItems`), on every system: the same rows, alignment, icons and highlight as every other menu
 * of the app, the «⋯» ones and the main menu included. The system's own menu is not used: Win32's and GTK's draw text
 * only, in their own look, beside the app's menus that have icons. A menu holds only rows: what needs more (the
 * project's grid of icons) opens from an item in a popover of its own.
 */
import { type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type ReactNode, useCallback, useMemo, useSyncExternalStore } from "react";
import type { App } from "./app";
import { useApp } from "./hooks";
import type { IconName } from "./icons/symbols";
import { Menu, MenuItem, MenuSeparator, MenuSubmenu } from "./ui/Menu";
import { type ContextMenuPoint, contextMenuPointOf, isContextMenuKey } from "./ui/roving";

/** One entry of a context menu. */
export type ContextMenuEntry =
  | {
      readonly kind: "item";
      readonly id: string;
      /** Already translated. */
      readonly text: string;
      /** Its symbol; `ui/Menu` shows it where the system's menus have icons (not on Linux, as GNOME's). */
      readonly icon?: IconName | undefined;
      /** Enabled unless false. */
      readonly enabled?: boolean | undefined;
      /** A check mark when defined. */
      readonly checked?: boolean | undefined;
      /** In the system red. */
      readonly destructive?: boolean | undefined;
      /** Extra attributes of the item (`data-action`…). */
      readonly data?: Readonly<Record<`data-${string}`, string | undefined>> | undefined;
      /** The item's keyboard shortcut, already written for the system, at the item's end. */
      readonly shortcut?: string | undefined;
      run(): void;
    }
  | { readonly kind: "separator" }
  | { readonly kind: "submenu"; readonly id: string; readonly text: string; readonly icon?: IconName | undefined; readonly items: readonly ContextMenuEntry[] };

/** A context menu asked for: its entries and the point it opens at (client coordinates, logical pixels). */
export interface ShownContextMenu {
  readonly entries: readonly ContextMenuEntry[];
  readonly point: ContextMenuPoint;
}

/**
 * The window's context menu: the one open, if any, which `ContextMenuHost` draws with `ui/Menu`. A new one replaces
 * it; choosing an item or dismissing it closes it.
 */
export class ContextMenuStore {
  private readonly listeners = new Set<() => void>();
  private open: ShownContextMenu | null = null;

  /** The menu on screen: the last one shown, until an entry is chosen or it is dismissed. */
  get last(): ShownContextMenu | null {
    return this.open;
  }

  /** Shows `entries` at `point`, in place of the menu open. */
  popup(entries: readonly ContextMenuEntry[], point: ContextMenuPoint): void {
    this.open = { entries, point };
    this.changed();
  }

  /** Closes the menu without choosing. */
  dismiss(): void {
    if (this.open === null) return;
    this.open = null;
    this.changed();
  }

  /** Called when a menu is shown or closed. */
  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private changed(): void {
    for (const listener of this.listeners) listener();
  }
}

/** The store for the tests and the screenshot harness: it also keeps every menu shown and lets one pick an entry. */
export class FakeContextMenu extends ContextMenuStore {
  /** Every menu shown, in order. */
  readonly shown: ShownContextMenu[] = [];

  override popup(entries: readonly ContextMenuEntry[], point: ContextMenuPoint): void {
    super.popup(entries, point);
    if (this.last !== null) this.shown.push(this.last);
  }

  /** The ids of the last menu's items, submenus' included, in order (separators as `-`). */
  ids(): string[] {
    return flatten(this.last?.entries ?? []).map((entry) => (entry.kind === "separator" ? "-" : entry.id));
  }

  /** The texts of the last menu's items, in order (separators left out); empty with no menu open. */
  texts(): string[] {
    return flatten(this.last?.entries ?? []).flatMap((entry) => (entry.kind === "separator" ? [] : [entry.text]));
  }

  /** Picks the last menu's item whose text is `text` (`choose` by its id). */
  chooseText(text: string): void {
    const found = flatten(this.last?.entries ?? []).find((entry) => entry.kind === "item" && entry.text === text);
    if (found?.kind !== "item") throw new Error(`no item «${text}» in the context menu (${this.texts().join(", ")})`);
    this.choose(found.id);
  }

  /**
   * Whether the window draws the open menu as it is (its rows' texts, in order; a submenu's own closed), or draws
   * none while none is open: `ContextMenuHost` with the app's menu piece.
   */
  isDrawn(): boolean {
    const drawn = typeof document === "undefined" ? [] : Array.from(document.querySelectorAll<HTMLElement>('.koe-ui-menu[role="menu"]'));
    const open = this.last;
    if (open === null) return drawn.length === 0;
    const rows = open.entries.flatMap((entry) => (entry.kind === "separator" ? [] : [entry.text]));
    return drawn.some(
      (menu) => Array.from(menu.querySelectorAll(":scope > [role^='menuitem'], :scope > .koe-ui-menu-submenu > [role='menuitem']")).map((item) => item.querySelector(".koe-ui-menu-label")?.textContent ?? "").join("\n") === rows.join("\n"),
    );
  }

  /** The last menu's item `id`, or undefined. */
  item(id: string): Extract<ContextMenuEntry, { kind: "item" }> | undefined {
    const found = flatten(this.last?.entries ?? []).find((entry) => entry.kind === "item" && entry.id === id);
    return found?.kind === "item" ? found : undefined;
  }

  /** Picks the last menu's item `id`, as a click on it would; fails when it is not there or is disabled. */
  choose(id: string): void {
    const item = this.item(id);
    if (item === undefined) throw new Error(`no item ${id} in the context menu (${this.ids().join(", ")})`);
    if (item.enabled === false) throw new Error(`item ${id} of the context menu is disabled`);
    this.dismiss();
    item.run();
  }

}

function flatten(entries: readonly ContextMenuEntry[]): ContextMenuEntry[] {
  return entries.flatMap((entry) => (entry.kind === "submenu" ? [entry, ...flatten(entry.items)] : [entry]));
}

/** Shows `entries` at `point` as the window's context menu; nothing when there are none. */
export function openContextMenu(app: App, entries: readonly ContextMenuEntry[], point: ContextMenuPoint): void {
  if (!entries.some((entry) => entry.kind !== "separator")) return;
  app.contextMenu.popup(entries, point);
}

/** `openContextMenu` bound to the app, for whoever already receives a `ContextMenuPoint` (TabRail, TabStrip, FileTree). */
export function useOpenContextMenu(): (entries: readonly ContextMenuEntry[], point: ContextMenuPoint) => void {
  const app = useApp();
  return useCallback((entries, point) => openContextMenu(app, entries, point), [app]);
}

/** The window's context menu, drawn with the app's menu piece at the point it was asked for. Mounted once by the window. */
export function ContextMenuHost() {
  const store = useApp().contextMenu;
  const shown = useSyncExternalStore(
    (listener) => store.subscribe(listener),
    () => store.last,
  );
  const close = useCallback(() => store.dismiss(), [store]);
  if (shown === null) return null;
  // A new menu is a new `Menu`: its focus and its place start again.
  return (
    <Menu key={`${shown.point.x},${shown.point.y},${shown.entries.length}`} open onClose={close} anchor={shown.point}>
      {contextMenuItems(shown.entries)}
    </Menu>
  );
}

/** The handlers `useContextMenu` gives an element. */
export interface ContextMenuHandlers {
  onContextMenu(event: ReactMouseEvent<HTMLElement>): void;
  onKeyDown(event: ReactKeyboardEvent<HTMLElement>): void;
}

/**
 * Gives an element its context menu: the right button, and from the keyboard the Menu key or Shift+F10 (at the
 * element's bottom-left corner). `entries` is called when the menu opens. The browser's menu never shows: an
 * element inside that already opened its own (`defaultPrevented`) wins.
 */
export function useContextMenu(entries: () => readonly ContextMenuEntry[]): ContextMenuHandlers {
  const open = useOpenContextMenu();
  return useMemo(
    () => ({
      onContextMenu(event) {
        if (event.defaultPrevented) return;
        event.preventDefault();
        open(entries(), { x: event.clientX, y: event.clientY });
      },
      onKeyDown(event) {
        if (event.defaultPrevented || !isContextMenuKey(event)) return;
        event.preventDefault();
        open(entries(), contextMenuPointOf(event.currentTarget));
      },
    }),
    [entries, open],
  );
}

/**
 * The entries as `MenuItem`s, for the context menu (`ContextMenuHost`) and for a «⋯» menu that offers the same
 * entries: a submenu is a `MenuSubmenu` at its side. A function, not a component: `Menu` reads its items directly.
 */
export function contextMenuItems(entries: readonly ContextMenuEntry[]): ReactNode {
  return entries.map((entry, index) => {
    switch (entry.kind) {
      case "separator":
        return <MenuSeparator key={`separator-${index}`} />;
      case "submenu":
        return (
          <MenuSubmenu key={entry.id} label={entry.text} icon={entry.icon} data={{ "data-submenu": entry.id }}>
            {contextMenuItems(entry.items)}
          </MenuSubmenu>
        );
      case "item":
        return (
          <MenuItem
            key={entry.id}
            label={entry.text}
            icon={entry.icon}
            checked={entry.checked}
            disabled={entry.enabled === false}
            destructive={entry.destructive}
            data={entry.data}
            shortcut={entry.shortcut}
            onSelect={() => entry.run()}
          />
        );
    }
  });
}
