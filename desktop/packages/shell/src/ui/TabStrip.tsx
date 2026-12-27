import { Tabs } from "@base-ui/react/tabs";
import type { BaseUIEvent } from "@base-ui/react/types";
import { useText } from "@koe/texts";
import {
  type ComponentPropsWithRef,
  type FocusEvent,
  type KeyboardEvent,
  type ReactNode,
  useCallback,
  useLayoutEffect,
  useRef,
} from "react";
import { Icon } from "../icons/Icon";
import { type ContextMenuPoint, contextMenuPointOf, isContextMenuKey, revealInScroller } from "./roving";
import { useSlidingRow } from "./slidingRow";
import { StatusDot, type StatusDotState } from "./StatusDot";
import { assignRef, classes } from "./types";
import "./TabStrip.css";

/** `regular` is the file editor's strip (36 px, 12 px text); `small` the processes panel's (22 px tabs, 11 px text). */
export type TabStripSize = "regular" | "small";

/** The px size of the close button's `xmark` (the Mac's 8 pt symbol). */
export const TAB_STRIP_CLOSE_ICON_SIZE = 12;

/** One tab of a strip. */
export interface TabStripItem {
  readonly id: string;
  /** Its text, which ends in an ellipsis when it is too long. It is also the tab's accessible name. */
  readonly label: string;
  /** The tooltip, such as a process's state. */
  readonly tooltip?: string | undefined;
  /** Content before the label, such as a file's icon. */
  readonly leading?: ReactNode;
  /** A 7 px status dot before the label, such as a process's state. */
  readonly status?: StatusDotState | undefined;
  /** A modified file: a 6 px orange dot after the label. */
  readonly modified?: boolean | undefined;
  /** What assistive technology reads for the modified dot; without it the dot is decorative. */
  readonly modifiedLabel?: string | undefined;
  /** Shows a close button (an `xmark`) and lets a middle click close the tab. */
  readonly closable?: boolean | undefined;
  /** Red text, for a process that failed. */
  readonly error?: boolean | undefined;
}

export interface TabStripProps extends Omit<ComponentPropsWithRef<"div">, "children" | "onSelect" | "onContextMenu"> {
  size: TabStripSize;
  /** The tabs, in display order. */
  items: readonly TabStripItem[];
  selectedId?: string | undefined;
  /** A click, or Enter or Space on a focused tab. */
  onSelect: (id: string) => void;
  /** The close button or a middle click on a closable tab. The tab is not selected. */
  onClose?: ((id: string) => void) | undefined;
  /**
   * A right-click on a tab, with the pointer's position, or Shift+F10 or the ContextMenu key, with the tab's
   * bottom-left corner. The caller opens its `Menu` there.
   */
  onContextMenu?: ((id: string, point: ContextMenuPoint) => void) | undefined;
  /** The accessible name of the tab list. */
  label: string;
  /** The close buttons' accessible name and tooltip; the `close` text unless said. */
  closeLabel?: string | undefined;
}

const TAB_SELECTOR = "[data-strip-tab]";

type BaseUIKeyboardEvent<T extends Element> = BaseUIEvent<KeyboardEvent<T>>;

/** Base UI's tabs root drawn as no element of its own, so the tab list stays where it was in the layout. */
const rootWithoutBox = ({ children }: { children?: ReactNode }) => <>{children}</>;

/** The tab button an event came from, if any. */
function tabOf(target: EventTarget, strip: HTMLElement): HTMLButtonElement | null {
  if (!(target instanceof Element)) return null;
  const tab = target.closest<HTMLButtonElement>(TAB_SELECTOR);
  return tab !== null && strip.contains(tab) ? tab : null;
}

/**
 * A horizontal row of tabs. `regular` is the file editor's (apple/Shared/FileExplorer/Views/FileExplorerView.swift:
 * 457-514): a 36 px strip of tabs with 12 px text (medium when active), 160 px at most, 8 × 4 padding and radius 5,
 * the active one on the secondary colour at 18 %, a 6 px orange dot for a modified file and an `xmark` to close.
 * `small` is the processes panel's (apple/Shared/Processes/ProjectProcessesPanel.swift): 22 px tabs with 10 px
 * sides and radius 5, 11 px text (semibold when selected), a 7 px status dot, the selected one on the primary colour
 * at 9 %.
 *
 * A horizontal `tablist` on Base UI's tabs, with a roving tab stop (the selected tab, else the first): Left/Right
 * move the focus and wrap, Home/End go to the ends, Enter or Space select. The close button sits beside the tab
 * button, never inside it, and is not a tab stop; it and a middle click call `onClose` without selecting. The strip
 * slides sideways (`useSlidingRow`) and brings the selected tab into view when it changes.
 *
 * `className`, the other attributes and `ref` go on the root `<div>`; the caller's `onKeyDown` and `onFocus` run
 * first, and a `preventDefault()` in `onKeyDown` skips the strip's own keys.
 */
export function TabStrip({
  size,
  items,
  selectedId,
  onSelect,
  onClose,
  onContextMenu,
  label,
  closeLabel,
  className,
  ref,
  onKeyDown,
  onFocus,
  ...rest
}: TabStripProps) {
  const t = useText();
  const closeText = closeLabel ?? t("close");
  const keyMenuOpened = useRef(false);
  const strip = useRef<HTMLDivElement | null>(null);
  const setStrip = useCallback(
    (node: HTMLDivElement | null) => {
      strip.current = node;
      assignRef(ref, node);
    },
    [ref],
  );

  useSlidingRow(strip);

  useLayoutEffect(() => {
    const root = strip.current;
    if (root === null || selectedId === undefined) return;
    const tab = Array.from(root.querySelectorAll<HTMLElement>(TAB_SELECTOR)).find((el) => el.dataset["stripTab"] === selectedId);
    const holder = tab?.parentElement;
    if (holder) revealInScroller(root, holder, "horizontal");
  }, [selectedId]);

  const handleKeyDown = (event: BaseUIKeyboardEvent<HTMLDivElement>) => {
    onKeyDown?.(event);
    keyMenuOpened.current = false;
    if (event.defaultPrevented) {
      event.preventBaseUIHandler();
      return;
    }
    const tab = tabOf(event.target, event.currentTarget);
    if (tab === null) return;
    const id = tab.dataset["stripTab"] ?? "";

    if (isContextMenuKey(event)) {
      if (!onContextMenu) return;
      event.preventDefault();
      event.preventBaseUIHandler();
      keyMenuOpened.current = true;
      onContextMenu(id, contextMenuPointOf(tab));
      return;
    }
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      event.preventBaseUIHandler();
      if (!event.repeat) onSelect(id);
    }
  };

  const handleFocus = (event: FocusEvent<HTMLDivElement>) => {
    onFocus?.(event);
    const tab = tabOf(event.target, event.currentTarget);
    if (tab === null) return;
    if (tab.parentElement) revealInScroller(event.currentTarget, tab.parentElement, "horizontal");
  };

  return (
    // Selection stays with the caller: Base UI's own follows `selectedId` and its changes are ignored.
    <Tabs.Root value={selectedId ?? null} orientation="horizontal" render={rootWithoutBox}>
      <Tabs.List
        {...rest}
        ref={setStrip}
        className={classes("koe-ui-tab-strip koe-ui-sliding-row", className)}
        data-size={size}
        // Base UI leaves out the horizontal default; the strip says it.
        aria-orientation="horizontal"
        aria-label={label}
        onKeyDown={handleKeyDown}
        onFocus={handleFocus}
      >
        {items.map((item) => {
          const selected = item.id === selectedId;
          const closable = item.closable === true && onClose !== undefined;
          return (
            <div
              key={item.id}
              className="koe-ui-tab-strip-tab"
              role="none"
              data-selected={selected || undefined}
              data-error={item.error || undefined}
              data-closable={closable || undefined}
            >
              <Tabs.Tab
                value={item.id}
                className="koe-ui-tab-strip-button"
                data-strip-tab={item.id}
                title={item.tooltip}
                onClick={() => onSelect(item.id)}
                onMouseDown={(event) => {
                  // A middle press would start the platform's autoscroll.
                  if (event.button === 1 && closable) event.preventDefault();
                }}
                onAuxClick={(event) => {
                  if (event.button !== 1 || !closable) return;
                  event.preventDefault();
                  onClose(item.id);
                }}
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
                  onContextMenu(item.id, {
                    x: event.clientX,
                    y: event.clientY,
                  });
                }}
              >
                {item.status ? <StatusDot state={item.status} className="koe-ui-tab-strip-status" /> : null}
                {item.leading}
                <span className="koe-ui-tab-strip-label">{item.label}</span>
                {item.modified ? (
                  <StatusDot tint="orange" label={item.modifiedLabel} className="koe-ui-tab-strip-modified" />
                ) : null}
              </Tabs.Tab>
              {closable ? (
                <button
                  type="button"
                  className="koe-ui-tab-strip-close"
                  tabIndex={-1}
                  aria-label={closeText}
                  title={closeText}
                  onClick={() => onClose(item.id)}
                >
                  <Icon name="xmark" size={TAB_STRIP_CLOSE_ICON_SIZE} weight="semibold" />
                </button>
              ) : null}
            </div>
          );
        })}
      </Tabs.List>
    </Tabs.Root>
  );
}
