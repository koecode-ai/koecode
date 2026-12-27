import { Popover as BasePopover } from "@base-ui/react/popover";
import {
  type ComponentPropsWithRef,
  type CSSProperties,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
  type RefObject,
  useCallback,
  useRef,
} from "react";
import { useOverlayPanel } from "./overlayRegistry";
import { tabbablesIn, trapTab } from "./tabbable";
import { useTransient } from "./transients";
import { assignRef, classes } from "./types";
import "./Popover.css";

/**
 * Which side of its anchor a popover opens on, before it flips for lack of room: `below` and `above` flip to each
 * other; `right` (the Mac's `arrowEdge: .trailing`) opens beside the anchor, vertically centred on it, and flips to
 * the left, never below or above it, so it does not cover the anchor.
 */
export type PopoverPlacement = "below" | "above" | "right";

export interface PopoverProps extends Omit<ComponentPropsWithRef<"div">, "role" | "children"> {
  /** Shown while true; while false nothing renders. */
  open: boolean;
  /** The popover asks to close: Escape, or a press outside it and its anchor. The caller sets `open` to false. */
  onClose: () => void;
  /** The element it hangs from, usually the button that opens it. */
  anchor: RefObject<HTMLElement | null>;
  /** The popover's accessible name. */
  label?: string | undefined;
  /** The width in px (the Mac's are 220–260); the content's own width unless said. */
  width?: number | undefined;
  /** `below` unless said; it flips to the opposite side when there is no room. */
  placement?: PopoverPlacement | undefined;
  /**
   * `center` unless said: centred on the anchor. `start`: its leading edge on the anchor's (beside it, its top on
   * the anchor's top, as a submenu opens next to its item), moved to stay inside the window.
   */
  align?: "center" | "start" | undefined;
  /**
   * An element around the anchor that it opens clear of, as a submenu opens past its menu (a row's popover past the
   * sidebar the row is in): the gap is counted from that element's edge, never over it. The anchor's own edge
   * unless said.
   */
  clearOf?: RefObject<Element | null> | undefined;
  children?: ReactNode;
}

/** The gap between the anchor and the popover. */
const POPOVER_ANCHOR_GAP = 6;

/** Base UI's side for each placement. */
const POPOVER_SIDES = { below: "bottom", above: "top", right: "right" } as const;

/** Beside the anchor: the other side when it does not fit, moved up or down to stay in the window, never below or above it. */
const BESIDE_COLLISIONS = { side: "flip", align: "shift", fallbackAxisSide: "none" } as const;

/** The space kept between an overlay and the window's edges. */
const OVERLAY_WINDOW_MARGIN = 8;

/** Base UI's own open requests (Escape, an outside press) are ignored: the caller owns `open`, and the rules
 * below run instead. */
function ignoreOpenChange(): void {}

/**
 * A small panel anchored to an element, like the status bar's popovers on the Mac
 * (apple/Shared/Views/SharedStatusBarView.swift): 14 px padding, radius 12, a hairline edge and the
 * popover shadow, centred under its anchor (or above it, or beside it on the right), flipped when there is no room
 * and kept 8 px inside the window; taller than the window, it scrolls inside. The Mac's arrow is not drawn.
 *
 * Built on Base UI's Popover, which portals it to the end of the body and places it. It is a non-modal `dialog`:
 * on opening, the focus goes to its first tabbable element, or to the panel; Tab and Shift+Tab cycle inside it;
 * Escape and a press outside it and its anchor close it, and the focus returns to the anchor. The press is not
 * swallowed, so it still reaches what it fell on. Opening a dialog closes it.
 *
 * `className`, the other attributes and `ref` go on the panel.
 */
export function Popover({
  open,
  onClose,
  anchor,
  label,
  width,
  placement = "below",
  align = "center",
  clearOf,
  children,
  className,
  style,
  ref,
  ...rest
}: PopoverProps) {
  const panel = useRef<HTMLDivElement | null>(null);
  const opener = useRef<HTMLElement | null>(null);
  const latestRef = useRef(ref);
  latestRef.current = ref;
  // A native view under it (the Web tab's page) hides while it falls on it.
  const coverPanel = useOverlayPanel(open);

  // The focus moves in as soon as the panel is in the document, in the same commit as the opening; what had it
  // before is recorded first, for a dialog opened from inside the popover.
  const setPanel = useCallback((node: HTMLDivElement | null) => {
    panel.current = node;
    assignRef(latestRef.current, node);
    coverPanel(node);
    if (node === null) return;
    const active = document.activeElement;
    opener.current = active instanceof HTMLElement && active !== document.body ? active : null;
    (tabbablesIn(node)[0] ?? node).focus({ preventScroll: true });
  }, [coverPanel]);

  const close = (giveFocusBack: boolean) => {
    onClose();
    if (giveFocusBack) anchor.current?.focus({ preventScroll: true });
  };

  useTransient(open, {
    panel: () => panel.current,
    anchor: () => anchor.current,
    returnFocus: () => (opener.current?.isConnected ? opener.current : anchor.current),
    onDismiss: () => {
      const popover = panel.current;
      close(popover !== null && popover.contains(document.activeElement));
    },
  });

  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const popover = panel.current;
    const native = event.nativeEvent;
    if (popover === null || native.isComposing || native.keyCode === 229) return;
    // A key of a menu or a dialog rendered inside this one bubbles here through React: it is theirs.
    if (!(event.target instanceof Node) || !popover.contains(event.target)) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close(true);
    } else if (event.key === "Tab" && !event.altKey && !event.ctrlKey && !event.metaKey) {
      event.stopPropagation();
      trapTab(native, popover);
    }
  };

  if (!open) return null;

  // The gap from the anchor's edge, or from `clearOf`'s on the side it opens.
  const sideOffset =
    clearOf === undefined
      ? POPOVER_ANCHOR_GAP
      : ({ side }: { side: string }) => {
          const from = anchor.current?.getBoundingClientRect();
          const edge = clearOf.current?.getBoundingClientRect();
          if (from === undefined || edge === undefined) return POPOVER_ANCHOR_GAP;
          const past = side === "left" || side === "inline-start" ? from.left - edge.left : side === "right" || side === "inline-end" ? edge.right - from.right : side === "top" ? from.top - edge.top : edge.bottom - from.bottom;
          return Math.max(0, past) + POPOVER_ANCHOR_GAP;
        };

  const panelStyle: CSSProperties | undefined =
    width === undefined ? style : { ...style, ["--koe-ui-popover-w" as string]: `${width}px` };

  return (
    <BasePopover.Root open onOpenChange={ignoreOpenChange} modal={false}>
      <BasePopover.Portal>
        <BasePopover.Positioner
          className="koe-ui-popover-positioner"
          anchor={anchor}
          side={POPOVER_SIDES[placement]}
          align={align}
          collisionAvoidance={placement === "right" ? BESIDE_COLLISIONS : undefined}
          sideOffset={sideOffset}
          collisionPadding={OVERLAY_WINDOW_MARGIN}
          positionMethod="fixed"
        >
          <BasePopover.Popup
            {...rest}
            ref={setPanel}
            className={classes("koe-ui-popover", className)}
            style={panelStyle}
            role="dialog"
            aria-label={label}
            tabIndex={-1}
            initialFocus={false}
            finalFocus={false}
            onKeyDown={onKeyDown}
          >
            {children}
          </BasePopover.Popup>
        </BasePopover.Positioner>
      </BasePopover.Portal>
    </BasePopover.Root>
  );
}
