import { Menu as BaseMenu } from "@base-ui/react/menu";
import {
  Children,
  type ComponentPropsWithRef,
  createContext,
  Fragment,
  isValidElement,
  type KeyboardEvent as ReactKeyboardEvent,
  type MouseEvent as ReactMouseEvent,
  type ReactNode,
  type RefObject,
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { lastInputWasKeyboard } from "./inputModality";
import { useOverlayPanel } from "./overlayRegistry";
import { useTransient } from "./transients";
import type { ContextMenuPoint } from "./roving";
import { assignRef, classes } from "./types";
import "./Menu.css";

/** The size of a menu item's icon and of its checkmark. */
export const MENU_ICON_SIZE = 14;

/** Where a menu opens: at a point in client coordinates (a context menu), or under an element (a menu button). */
export type MenuAnchor = ContextMenuPoint | RefObject<HTMLElement | null>;

export interface MenuProps extends Omit<ComponentPropsWithRef<"div">, "role" | "children"> {
  /** Shown while true and while it has an enabled item; otherwise nothing renders and nothing opens. */
  open: boolean;
  /** The menu asks to close: an item was chosen, Escape, or a press outside it. The caller sets `open` to false. */
  onClose: () => void;
  anchor: MenuAnchor;
  /** The menu's accessible name. */
  label?: string | undefined;
  /** Under an element: lined up with its start (the default) or centred under it. */
  align?: "start" | "center" | undefined;
  /** An arrow pointing at the element it opens under (a popover's); the stylesheet says where it shows. */
  arrow?: boolean | undefined;
  /** `MenuItem` and `MenuSeparator` elements, directly or inside fragments. */
  children?: ReactNode;
}

export interface MenuItemProps {
  label: string;
  icon?: IconName | undefined;
  /** When set, the item is a `menuitemcheckbox` and shows a checkmark while true. */
  checked?: boolean | undefined;
  /** Dimmed; the keyboard skips it and a click does nothing. */
  disabled?: boolean | undefined;
  /** An action that cannot be undone, in the system red. */
  destructive?: boolean | undefined;
  /** Runs after the menu has closed and given the focus back to its trigger. */
  onSelect?: (() => void) | undefined;
  className?: string | undefined;
  /** `data-*` attributes for the item: the caller's hooks (which action it is). */
  data?: Readonly<Record<`data-${string}`, string | undefined>> | undefined;
  /** The item's keyboard shortcut, already written for the system (`Ctrl+Shift+W`, `⌃Q`), at its trailing edge. */
  shortcut?: string | undefined;
}

export interface MenuSubmenuProps {
  label: string;
  icon?: IconName | undefined;
  /** `MenuItem` and `MenuSeparator` elements, directly or inside fragments. */
  children?: ReactNode;
  data?: Readonly<Record<`data-${string}`, string | undefined>> | undefined;
}

/** The submenu that is open: its trigger's id, and whether its first item takes the focus (the keyboard opened it). */
interface OpenSubmenu {
  readonly id: string;
  readonly focus: boolean;
}

interface MenuContextValue {
  /** Closes the menu, gives the focus back, then runs the item's action. */
  readonly activate: (onSelect: (() => void) | undefined) => void;
  /** The pointer is over an item: it takes the highlight (the focus), or clears it when it is disabled. */
  readonly hover: (item: HTMLElement | null) => void;
  /** The submenu open, if any. */
  readonly submenu: OpenSubmenu | null;
  /** Opens the submenu of trigger `id` (null: none). */
  readonly openSubmenu: (submenu: OpenSubmenu | null) => void;
}

const MenuContext = createContext<MenuContextValue | null>(null);

/** Items the keyboard stops at; a caller's `menuitemradio` choices (a palette of swatches) are among them. */
const ITEM = "[role='menuitem'], [role='menuitemcheckbox'], [role='menuitemradio']";

/** The items of `menu` (the menu or one of its submenus' panels) the keyboard can stop at, in order; not a submenu's. */
function enabledItems(menu: HTMLElement): HTMLElement[] {
  return Array.from(menu.querySelectorAll<HTMLElement>(ITEM)).filter(
    (item) => item.getAttribute("aria-disabled") !== "true" && item.parentElement?.closest("[role='menu']") === menu,
  );
}

/** The `MenuItem` elements among the children, looking inside fragments; a submenu counts as one item, enabled while one of its own is. */
function itemsOf(children: ReactNode): MenuItemProps[] {
  const items: MenuItemProps[] = [];
  Children.forEach(children, (child) => {
    if (!isValidElement(child)) return;
    if (child.type === Fragment) items.push(...itemsOf((child.props as { children?: ReactNode }).children));
    else if (child.type === MenuItem) items.push(child.props as MenuItemProps);
    else if (child.type === MenuSubmenu) {
      const props = child.props as MenuSubmenuProps;
      items.push({ label: props.label, icon: props.icon, disabled: !itemsOf(props.children).some((item) => !item.disabled) });
    }
  });
  return items;
}

/** The menu panel `element` is in: a submenu's or the menu's. */
function listOf(element: Element | null, menu: HTMLElement): HTMLElement {
  const list = element?.closest<HTMLElement>("[role='menu']");
  return list !== null && list !== undefined && menu.contains(list) ? list : menu;
}

function isPoint(anchor: MenuAnchor): anchor is ContextMenuPoint {
  return "x" in anchor && "y" in anchor;
}

/** The gap between a menu button and the menu it opens. */
const ANCHOR_GAP = 4;
/** Under an element with an arrow: the arrow's height between them. */
const ARROW_GAP = 10;

/** The space kept between a menu and the window's edges. */
const WINDOW_MARGIN = 8;

/** Base UI's own open requests (Escape, an outside press) are ignored: the caller owns `open`, and the rules
 * below run instead. */
function ignoreOpenChange(): void {}

/** A point in client coordinates as an element Base UI can place the menu next to. */
function pointAnchor(point: ContextMenuPoint) {
  return {
    getBoundingClientRect: () =>
      ({ x: point.x, y: point.y, left: point.x, top: point.y, right: point.x, bottom: point.y, width: 0, height: 0 }) as DOMRect,
  };
}

/**
 * A menu like the Mac's context menus (apple/macOS/Views/Rows/MacSessionContextMenu.swift): items with a leading icon, separators between groups,
 * destructive items in the system red and a checkmark on the current choice, on a panel with the popover's radius
 * and shadow. It opens at a point (a context menu) or under an element, flipped or shifted so that it stays 8 px
 * inside the window.
 *
 * Built on Base UI's Menu, which portals it to the end of the body (after any dialog it opens from, so it paints
 * above it) and places it. The items and their keys are this component's, so the rules below hold exactly.
 *
 * A menu with no enabled item renders nothing. Keys: on opening, the focus goes to the first enabled item; Down and
 * Up move between enabled items and wrap, Home and End go to the ends, Enter or Space choose the item (the menu
 * closes, the focus returns to the trigger, then the item's `onSelect` runs), Escape closes it and gives the focus
 * back, and Tab stays in the menu. A press outside closes it without choosing anything; the press is not swallowed.
 * The pointer highlights the item it is over, the same highlight the keyboard moves. Opening a dialog closes it.
 *
 * `className`, the other attributes and `ref` go on the menu's panel.
 */
export function Menu({ open, onClose, anchor, label, align = "start", arrow = false, children, className, ref, ...rest }: MenuProps) {
  const panel = useRef<HTMLDivElement | null>(null);
  const opener = useRef<HTMLElement | null>(null);
  const items = itemsOf(children);
  const hasEnabled = items.some((item) => !item.disabled);
  const checkable = items.some((item) => item.checked !== undefined);
  const withIcons = items.some((item) => item.icon !== undefined);
  const shown = open && hasEnabled;
  const [submenu, setSubmenu] = useState<OpenSubmenu | null>(null);
  useEffect(() => {
    if (!shown) setSubmenu(null);
  }, [shown]);
  const openSubmenu = useCallback((next: OpenSubmenu | null) => {
    setSubmenu((current) => (current?.id === next?.id && current?.focus === next?.focus ? current : next));
  }, []);

  // On opening, in the same commit: remember who had the focus, then take it. Opened from the keyboard, the first
  // enabled item takes it, highlighted; opened with the pointer, the panel does and nothing is highlighted until the
  // pointer or the arrows move, as in the system's menus (the arrows then start from the first or the last item).
  const latestRef = useRef(ref);
  latestRef.current = ref;
  // A native view under it (the Web tab's page) hides while it falls on it.
  const coverPanel = useOverlayPanel(shown);
  const setPanel = useCallback((node: HTMLDivElement | null) => {
    panel.current = node;
    assignRef(latestRef.current, node);
    coverPanel(node);
    if (node === null) return;
    const active = document.activeElement;
    opener.current = active instanceof HTMLElement && active !== document.body ? active : null;
    ((lastInputWasKeyboard() ? enabledItems(node)[0] : undefined) ?? node).focus({ preventScroll: true });
  }, [coverPanel]);

  const anchorElement = (): HTMLElement | null => (isPoint(anchor) ? null : anchor.current);

  /** Where the focus goes back: what had it when the menu opened, else the element the menu hangs from. */
  const returnTarget = (): HTMLElement | null => (opener.current?.isConnected ? opener.current : anchorElement());

  const giveFocusBack = () => {
    returnTarget()?.focus({ preventScroll: true });
  };

  const close = () => {
    onClose();
    giveFocusBack();
  };

  useTransient(shown, {
    panel: () => panel.current,
    anchor: anchorElement,
    returnFocus: returnTarget,
    onDismiss: () => {
      const menu = panel.current;
      const inside = menu !== null && menu.contains(document.activeElement);
      onClose();
      if (inside) giveFocusBack();
    },
  });

  const move = (key: string) => {
    const menu = panel.current;
    if (menu === null) return;
    const list = enabledItems(listOf(document.activeElement, menu));
    if (list.length === 0) return;
    const current = list.indexOf(document.activeElement as HTMLElement);
    let next: number;
    if (key === "Home") next = 0;
    else if (key === "End") next = list.length - 1;
    else if (current < 0) next = key === "ArrowDown" ? 0 : list.length - 1;
    else if (key === "ArrowDown") next = (current + 1) % list.length;
    else next = (current - 1 + list.length) % list.length;
    list[next]?.focus({ preventScroll: false });
  };

  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement> & { preventBaseUIHandler?: () => void }) => {
    const menu = panel.current;
    const native = event.nativeEvent;
    if (menu === null || native.isComposing || native.keyCode === 229) return;
    // Base UI's list navigation has no items to move through: these keys are the menu's own.
    event.preventBaseUIHandler?.();
    const key = event.key;
    if (key === "ArrowDown" || key === "ArrowUp" || key === "Home" || key === "End") {
      event.preventDefault();
      event.stopPropagation();
      move(key);
    } else if (key === "Enter" || key === " ") {
      event.preventDefault();
      event.stopPropagation();
      const active = document.activeElement;
      if (event.repeat || !(active instanceof HTMLElement) || !menu.contains(active) || !active.matches(ITEM)) return;
      active.click();
    } else if (key === "ArrowRight") {
      event.preventDefault();
      event.stopPropagation();
      const active = document.activeElement;
      if (active instanceof HTMLElement && menu.contains(active) && active.getAttribute("aria-haspopup") === "menu") active.click();
    } else if (key === "ArrowLeft" || key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      const list = listOf(document.activeElement, menu);
      if (list !== menu) {
        // Back to the submenu's trigger, the menu stays open.
        openSubmenu(null);
        menu.querySelector<HTMLElement>(`[aria-controls='${list.id}']`)?.focus({ preventScroll: true });
      } else if (key === "Escape") close();
    } else if (key === "Tab") {
      event.preventDefault();
      event.stopPropagation();
    }
  };

  if (!shown) return null;

  const context: MenuContextValue = {
    activate: (onSelect) => {
      setSubmenu(null);
      close();
      onSelect?.();
    },
    submenu,
    openSubmenu,
    hover: (item) => {
      const menu = panel.current;
      // Over the menu's own items, the pointer opens the submenu it is on and closes any other.
      if (item !== null && menu !== null && listOf(item, menu) === menu) {
        const id = item.getAttribute("aria-haspopup") === "menu" ? item.id : null;
        openSubmenu(id === null ? null : { id, focus: false });
      }
      if (item !== null) {
        if (document.activeElement !== item) item.focus({ preventScroll: true });
      } else if (menu !== null && menu.contains(document.activeElement) && document.activeElement !== menu) {
        menu.focus({ preventScroll: true });
      }
    },
  };

  const point = isPoint(anchor);

  return (
    <BaseMenu.Root open onOpenChange={ignoreOpenChange} modal={false}>
      <BaseMenu.Portal>
        <BaseMenu.Positioner
          className="koe-ui-menu-positioner"
          anchor={point ? pointAnchor(anchor) : anchor}
          side="bottom"
          align={point ? "start" : align}
          sideOffset={point ? 0 : arrow ? ARROW_GAP : ANCHOR_GAP}
          collisionPadding={WINDOW_MARGIN}
          positionMethod="fixed"
        >
          <BaseMenu.Popup
            {...rest}
            ref={setPanel}
            className={classes("koe-ui-menu", className)}
            role="menu"
            aria-label={label}
            aria-orientation="vertical"
            tabIndex={-1}
            finalFocus={false}
            data-checkable={checkable ? "" : undefined}
            data-icons={withIcons ? "" : undefined}
            onKeyDown={onKeyDown}
            onMouseLeave={(event) => {
              // Into a submenu's panel (a descendant drawn outside) is not leaving.
              if (event.relatedTarget instanceof Node && panel.current?.contains(event.relatedTarget)) return;
              context.hover(null);
            }}
            onContextMenu={(event) => event.preventDefault()}
          >
            {arrow && !point && <BaseMenu.Arrow className="koe-ui-menu-arrow" />}
            <MenuContext.Provider value={context}>{children}</MenuContext.Provider>
          </BaseMenu.Popup>
        </BaseMenu.Positioner>
      </BaseMenu.Portal>
    </BaseMenu.Root>
  );
}

/**
 * An item of a `Menu`: a leading icon and the label, in the system red when destructive, dimmed when disabled, with
 * a checkmark in the leading gutter when `checked` is true (the item is then a `menuitemcheckbox`).
 */
export function MenuItem({ label, icon, checked, disabled, destructive, onSelect, className, data, shortcut }: MenuItemProps) {
  const menu = useContext(MenuContext);
  const choose = (event: ReactMouseEvent<HTMLDivElement>) => {
    event.preventDefault();
    if (disabled) return;
    menu?.activate(onSelect);
  };
  return (
    <div
      {...data}
      className={classes("koe-ui-menu-item", className)}
      role={checked === undefined ? "menuitem" : "menuitemcheckbox"}
      aria-checked={checked === undefined ? undefined : checked}
      aria-disabled={disabled ? "true" : undefined}
      tabIndex={-1}
      data-destructive={destructive ? "" : undefined}
      onClick={choose}
      onMouseMove={(event) => {
        if (menu === null) return;
        menu.hover(disabled ? null : event.currentTarget);
      }}
    >
      <span className="koe-ui-menu-check" aria-hidden="true">
        {checked ? <Icon name="checkmark" size={MENU_ICON_SIZE} weight="semibold" /> : null}
      </span>
      <span className="koe-ui-menu-icon" aria-hidden="true">
        {icon ? <Icon name={icon} size={MENU_ICON_SIZE} /> : null}
      </span>
      <span className="koe-ui-menu-label">{label}</span>
      {shortcut ? (
        <span className="koe-ui-menu-shortcut" aria-hidden="true">
          {shortcut}
        </span>
      ) : null}
    </div>
  );
}

/** The gap kept between a submenu and its menu's edge (it overlaps the menu's padding, as the Mac's). */
const SUBMENU_OVERLAP = 2;

/**
 * An item that opens a submenu at its side, as the Mac's `Menu` inside a context menu (apple/macOS/Views/Rows/
 * MacProjectContextMenu.swift: «Color», «Icono»): the pointer opens it by resting on it, Right, Enter or Space open it
 * with the focus on its first item, Left or Escape close it and give the focus back to it. Choosing in it closes the
 * whole menu. It opens to the right, or to the left when the window has no room; shifted up to stay inside.
 */
export function MenuSubmenu({ label, icon, children, data }: MenuSubmenuProps) {
  const menu = useContext(MenuContext);
  const id = useId();
  const panelId = `${id}-menu`;
  const trigger = useRef<HTMLDivElement | null>(null);
  const subPanel = useRef<HTMLDivElement | null>(null);
  const open = menu?.submenu?.id === id;
  const focusFirst = open && menu?.submenu?.focus === true;
  const items = itemsOf(children);
  const disabled = !items.some((item) => !item.disabled);
  const checkable = items.some((item) => item.checked !== undefined);
  const withIcons = items.some((item) => item.icon !== undefined);

  useLayoutEffect(() => {
    const node = subPanel.current;
    const from = trigger.current;
    if (!open || node === null || from === null) return;
    const anchor = from.getBoundingClientRect();
    const outer = from.closest<HTMLElement>(".koe-ui-menu")?.getBoundingClientRect() ?? anchor;
    const size = node.getBoundingClientRect();
    const roomRight = window.innerWidth - WINDOW_MARGIN - (outer.right - SUBMENU_OVERLAP);
    const left = roomRight >= size.width ? outer.right - SUBMENU_OVERLAP : Math.max(WINDOW_MARGIN, outer.left + SUBMENU_OVERLAP - size.width);
    const padding = Number.parseFloat(getComputedStyle(node).paddingTop) || 0;
    const top = Math.max(WINDOW_MARGIN, Math.min(anchor.top - padding - 1, window.innerHeight - WINDOW_MARGIN - size.height));
    node.style.left = `${left}px`;
    node.style.top = `${top}px`;
    node.style.visibility = "visible";
    if (focusFirst) (enabledItems(node)[0] ?? node).focus({ preventScroll: true });
  }, [open, focusFirst]);

  return (
    <div className="koe-ui-menu-submenu">
      <div
        {...data}
        ref={trigger}
        id={id}
        className="koe-ui-menu-item koe-ui-menu-submenu-trigger"
        role="menuitem"
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? panelId : undefined}
        aria-disabled={disabled ? "true" : undefined}
        data-open={open ? "" : undefined}
        tabIndex={-1}
        onClick={(event) => {
          event.preventDefault();
          if (!disabled) menu?.openSubmenu({ id, focus: true });
        }}
        onMouseMove={(event) => menu?.hover(disabled ? null : event.currentTarget)}
      >
        <span className="koe-ui-menu-check" aria-hidden="true" />
        <span className="koe-ui-menu-icon" aria-hidden="true">
          {icon ? <Icon name={icon} size={MENU_ICON_SIZE} /> : null}
        </span>
        <span className="koe-ui-menu-label">{label}</span>
        <span className="koe-ui-menu-submenu-arrow" aria-hidden="true">
          <Icon name="chevron.right" size={MENU_ICON_SIZE * 0.75} weight="semibold" />
        </span>
      </div>
      {open ? (
        <div
          ref={subPanel}
          id={panelId}
          className="koe-ui-menu koe-ui-menu-sub"
          role="menu"
          aria-label={label}
          aria-orientation="vertical"
          tabIndex={-1}
          data-checkable={checkable ? "" : undefined}
          data-icons={withIcons ? "" : undefined}
        >
          {children}
        </div>
      ) : null}
    </div>
  );
}

/** A line between two groups of menu items. */
export function MenuSeparator() {
  return <div className="koe-ui-menu-separator" role="separator" />;
}
