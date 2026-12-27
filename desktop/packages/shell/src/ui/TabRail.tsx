import { Tabs } from "@base-ui/react/tabs";
import type { BaseUIEvent } from "@base-ui/react/types";
import { type ComponentPropsWithRef, type FocusEvent, type KeyboardEvent, type MouseEvent, type ReactNode, Fragment, useRef } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { Badge } from "./Badge";
import { type ContextMenuPoint, contextMenuPointOf, isContextMenuKey, revealInScroller } from "./roving";
import { type Tint, classes } from "./types";
import "./TabRail.css";

/** The px size of a rail tab's symbol. */
export const TAB_RAIL_ICON_SIZE = 16;

/** Where a tab is shown: `selected` in the focused panel, `side` in another panel. Without one it is at rest. */
export type TabRailItemState = "selected" | "side";

/** One tab of the rail. */
export interface TabRailItem {
  readonly id: string;
  readonly icon: IconName;
  /** Its name: the accessible name, and the tooltip unless `tooltip` says more. The rail draws no text. */
  readonly label: string;
  /** The tooltip, when it says more than the name (the gestures the tab takes). */
  readonly tooltip?: string | undefined;
  readonly state?: TabRailItemState | undefined;
  /**
   * Pending work, in a capsule at the bottom of the icon: orange unless `tint` says otherwise (the Mac's terminal
   * uses `"blue"`). Hidden at zero or less and, unless `whileOpen`, while the tab is selected.
   */
  readonly badge?: { readonly count: number; readonly tint?: Tint | undefined; readonly whileOpen?: boolean | undefined } | undefined;
  /** Draws the rail's group divider before this tab. */
  readonly separatorBefore?: boolean | undefined;
  /** `data-*` attributes for the tab's button: the caller's hooks (what the tab is, where it is shown). */
  readonly data?: Readonly<Record<`data-${string}`, string | undefined>> | undefined;
}

export interface TabRailProps extends Omit<ComponentPropsWithRef<"div">, "children" | "onSelect" | "onContextMenu"> {
  /** The tabs, in display order. */
  items: readonly TabRailItem[];
  /** The accessible name of the tab list. */
  label: string;
  /** A click, or Enter or Space on a focused tab. The event carries the modifiers. */
  onSelect: (id: string, event: MouseEvent<HTMLButtonElement> | KeyboardEvent<HTMLDivElement>) => void;
  /**
   * A right-click on a tab, with the pointer's position, or Shift+F10 or the ContextMenu key, with the tab's
   * bottom-left corner. The caller opens its `Menu` there.
   */
  onContextMenu?: ((id: string, point: ContextMenuPoint) => void) | undefined;
  /** Draws something around each tab button, such as a `DragItem` that lets the tab be dragged. */
  wrapTab?: ((item: TabRailItem, tab: ReactNode) => ReactNode) | undefined;
  /** Shown at the rail's foot, under the tabs (the session's «?», which opens the guide). */
  footer?: ReactNode;
}

const TAB_SELECTOR = "[data-rail-tab]";

type BaseUIKeyboardEvent<T extends Element> = BaseUIEvent<KeyboardEvent<T>>;

/** Base UI's tabs root drawn as no element of its own, so the tab list stays where it was in the layout. */
const rootWithoutBox = ({ children }: { children?: ReactNode }) => <>{children}</>;

/** The tab button an event came from, if any. */
function tabOf(target: EventTarget, rail: HTMLElement): HTMLButtonElement | null {
  if (!(target instanceof Element)) return null;
  const tab = target.closest<HTMLButtonElement>(TAB_SELECTOR);
  return tab !== null && rail.contains(tab) ? tab : null;
}

/**
 * The session's vertical tab rail (apple/Shared/Views/SharedSessionTabBar.swift): a 44 px column on
 * the window background with 36 × 36 icon tabs 4 px apart. The selected tab has its icon in the accent on the accent
 * at 15 %; a tab in a side panel its icon at 70 % on the accent at 8 %; hover is the text colour at 8 %. A selected
 * or side tab draws its symbol semibold. Tabs show a `Badge` with their pending work unless they are selected.
 *
 * A vertical `tablist` on Base UI's tabs, with a roving tab stop (the selected tab, else the first): Up/Down move
 * the focus and wrap, Home/End go to the ends, Enter or Space call `onSelect`. It scrolls when it is taller than
 * its room, and keeps the focused tab in view. Which tab is selected stays with the caller.
 *
 * `className`, the other attributes and `ref` go on the root `<div>`; the caller's `onKeyDown` and `onFocus` run
 * first, and a `preventDefault()` in `onKeyDown` skips the rail's own keys.
 */
export function TabRail({ items, label, onSelect, onContextMenu, wrapTab, footer, className, onKeyDown, onFocus, ...rest }: TabRailProps) {
  // A keyboard-opened menu is already shown; the contextmenu event some browsers send after the key is swallowed.
  const keyMenuOpened = useRef(false);
  const selectedId = items.find((item) => item.state === "selected")?.id ?? null;

  const handleKeyDown = (event: BaseUIKeyboardEvent<HTMLDivElement>) => {
    onKeyDown?.(event);
    keyMenuOpened.current = false;
    if (event.defaultPrevented) {
      event.preventBaseUIHandler();
      return;
    }
    const tab = tabOf(event.target, event.currentTarget);
    if (tab === null) return;
    const id = tab.dataset["railTab"] ?? "";

    if (isContextMenuKey(event)) {
      if (!onContextMenu) return;
      event.preventDefault();
      event.preventBaseUIHandler();
      keyMenuOpened.current = true;
      onContextMenu(id, contextMenuPointOf(tab));
      return;
    }
    if (event.key === "Enter" || event.key === " ") {
      // Selection stays with the caller, which gets the key's modifiers.
      event.preventDefault();
      event.preventBaseUIHandler();
      if (!event.repeat) onSelect(id, event);
    }
  };

  const handleFocus = (event: FocusEvent<HTMLDivElement>) => {
    onFocus?.(event);
    const tab = tabOf(event.target, event.currentTarget);
    if (tab !== null) revealInScroller(event.currentTarget, tab, "vertical");
  };

  return (
    // Which tab is selected stays with the caller: Base UI's own selection follows `state` and its changes are ignored.
    <Tabs.Root value={selectedId} orientation="vertical" render={rootWithoutBox}>
      <Tabs.List
        {...rest}
        className={classes("koe-ui-tab-rail", className)}
        aria-label={label}
        onKeyDown={handleKeyDown}
        onFocus={handleFocus}
      >
        {items.map((item) => {
          const selected = item.state === "selected";
          const badge = item.badge;
          const tab = (
            <Tabs.Tab
              {...item.data}
              key={item.id}
              value={item.id}
              className="koe-ui-tab-rail-tab"
              data-rail-tab={item.id}
              data-state={item.state}
              aria-label={item.label}
              title={item.tooltip ?? item.label}
              onClick={(event) => onSelect(item.id, event)}
              onPointerDown={() => {
                keyMenuOpened.current = false;
              }}
              onContextMenu={(event) => {
                if (!onContextMenu) return;
                event.preventDefault();
                if (keyMenuOpened.current) {
                  keyMenuOpened.current = false;
                  return;
                }
                onContextMenu(item.id, { x: event.clientX, y: event.clientY });
              }}
            >
              <Icon name={item.icon} size={TAB_RAIL_ICON_SIZE} weight={item.state ? "semibold" : "regular"} />
              {badge && (!selected || badge.whileOpen) ? (
                <Badge count={badge.count} tint={badge.tint} className="koe-ui-tab-rail-badge" />
              ) : null}
            </Tabs.Tab>
          );
          return [
            item.separatorBefore ? (
              <div key={`${item.id}:separator`} className="koe-ui-tab-rail-separator" role="none" />
            ) : null,
            wrapTab === undefined ? tab : <Fragment key={item.id}>{wrapTab(item, tab)}</Fragment>,
          ];
        })}
        {footer === undefined ? null : (
          <div className="koe-ui-tab-rail-footer" role="none">
            {footer}
          </div>
        )}
      </Tabs.List>
    </Tabs.Root>
  );
}
