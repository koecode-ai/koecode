import { useText } from "@koe/texts";
import { AlertDialog as BaseAlertDialog } from "@base-ui/react/alert-dialog";
import { Dialog as BaseDialog } from "@base-ui/react/dialog";
import {
  type ComponentPropsWithRef,
  type CSSProperties,
  type KeyboardEvent as ReactKeyboardEvent,
  type MouseEvent as ReactMouseEvent,
  type ReactNode,
  type RefObject,
  useCallback,
  useLayoutEffect,
  useRef,
  useSyncExternalStore,
} from "react";
import { Button } from "./Button";
import { trapTab } from "./tabbable";
import { useOverlayWindow } from "./overlayRegistry";
import { dialogReturnTarget, dismissTransients } from "./transients";
import { assignRef, classes } from "./types";
import "./Dialog.css";

/** The default action of a dialog: the button at the trailing edge, run by Enter. */
export interface DialogPrimaryAction {
  readonly label: string;
  readonly onAction: () => void;
  /** Dims the button; Enter does not run it either. */
  readonly disabled?: boolean | undefined;
  /** An action that cannot be undone: the button is drawn in the system red, and the dialog is an `alertdialog`. */
  readonly destructive?: boolean | undefined;
}

/** The cancel action of a dialog, run by its button and by Escape. */
export interface DialogCancelAction {
  readonly onAction: () => void;
  /** The `cancel` text unless said. */
  readonly label?: string | undefined;
  /**
   * Escape only, with no button: for a dialog whose primary action is already its way out (an information
   * dialog's Close), so that it does not show two buttons that do the same.
   */
  readonly buttonless?: boolean | undefined;
}

/** Where Cancel goes: just before the default button (the Mac's sheets), or at the leading edge of the footer. */
export type DialogCancelPlacement = "beside-primary" | "leading";

export interface DialogProps extends Omit<ComponentPropsWithRef<"div">, "title" | "role"> {
  /** Shown while true; while false nothing renders. */
  open: boolean;
  /** The heading, and the dialog's accessible name. */
  title: string;
  /** The body, which scrolls when the dialog is taller than the window. */
  children?: ReactNode;
  primary?: DialogPrimaryAction | undefined;
  /** Without it Escape does nothing, so the caller must offer another way out. */
  cancel?: DialogCancelAction | undefined;
  cancelPlacement?: DialogCancelPlacement | undefined;
  /** Extra content at the leading edge of the footer, such as a link. */
  footerStart?: ReactNode;
  /** `alertdialog` when the primary action is destructive, `dialog` otherwise. */
  role?: "dialog" | "alertdialog" | undefined;
  /** The element that takes the focus when the dialog opens. */
  initialFocus?: RefObject<HTMLElement | null> | undefined;
  /** The width in px; --koe-dialog-w (440) unless said. */
  width?: number | undefined;
  /**
   * The title names the dialog but is not drawn, nor its separator: for a sheet whose body starts with its own
   * heading (a task's detail in the narrow board, the Mac's compact-width sheet).
   */
  titleHidden?: boolean | undefined;
  /**
   * A press on the backdrop runs it (a sheet that a press outside closes, as a popover); without it, a press on the
   * backdrop does nothing.
   */
  onBackdropPress?: (() => void) | undefined;
}

/** Elements that already do something with Enter: the dialog leaves it to them, so one press is never two actions. */
const OWNS_ENTER = [
  "button",
  "a[href]",
  "select",
  "textarea",
  "summary",
  "input[type='button']",
  "input[type='submit']",
  "input[type='reset']",
  "input[type='image']",
  "input[type='file']",
  "[contenteditable]:not([contenteditable='false'])",
  "[role='button']",
  "[role='link']",
  "[role='menuitem']",
  "[role='menuitemcheckbox']",
  "[role='menuitemradio']",
  "[role='option']",
  "[role='combobox']",
  "[role='tab']",
  "[role='treeitem']",
].join(",");

/** The fields that take the focus first: inputs a user types or picks in, text areas and pop-up menus. */
const FIELD =
  "input:not(:disabled):not([type='hidden']):not([type='checkbox']):not([type='radio']):not([type='button'])" +
  ":not([type='submit']):not([type='reset']):not([type='image']):not([type='file']):not([type='range'])" +
  ":not([type='color']), textarea:not(:disabled), select:not(:disabled)";

/**
 * The open dialogs, oldest first. Only the top one paints the backdrop, so stacked dialogs dim the window once and
 * the backdrop always sits right under the dialog that has the keys.
 */
let openDialogs: readonly symbol[] = [];
const dialogListeners = new Set<() => void>();

function setOpenDialogs(next: readonly symbol[]): void {
  openDialogs = next;
  for (const listener of dialogListeners) listener();
}

function subscribeDialogs(listener: () => void): () => void {
  dialogListeners.add(listener);
  return () => dialogListeners.delete(listener);
}

function topDialog(): symbol | undefined {
  return openDialogs[openDialogs.length - 1];
}

/** The press on the backdrop does nothing, and must not move the focus out of the dialog either. */
function holdFocusInDialog(event: ReactMouseEvent): void {
  event.preventDefault();
}

/** Base UI's own open requests (Escape, an outside press) are ignored: the caller owns `open`, and the dialog's
 * keys run its actions instead. */
function ignoreOpenChange(): void {}

function ownsEnter(target: EventTarget | null, dialog: HTMLElement): boolean {
  if (!(target instanceof Element)) return false;
  const owner = target.closest(OWNS_ENTER);
  return owner !== null && dialog.contains(owner);
}

/**
 * A modal dialog that behaves like a Mac sheet (apple/macOS/Views/NewSessionView.swift): a title3 semibold title, a separator, the body, a
 * separator, and a footer with Cancel (`.cancelAction`) left of the default button (`.defaultAction`) at the
 * trailing edge. 440 px wide unless said, with the sheet's shadow and radius, over one backdrop. Opening it
 * closes any open menu or popover.
 *
 * Built on Base UI's Dialog (AlertDialog for an `alertdialog`), which portals it to the end of the body, traps the
 * focus with its guards and makes the rest of the window inert while it is open. The caller owns `open`: Base UI's
 * own requests to close (Escape, a press outside) are ignored, and these rules run instead.
 *
 * Keys, while it is the top dialog:
 * - Enter runs the primary action once, unless it is disabled, the key is composing text or held with a modifier
 *   other than Shift, or the focus is on something that handles Enter itself (a button, a link, a pop-up menu, a
 *   text area, an editable region, a menu item, an option, a combo box, a tab);
 * - Escape runs the cancel action, and does nothing without one;
 * - Tab and Shift+Tab cycle through the dialog's own controls and wrap at the ends (Base UI's focus guards are
 *   the fallback for a focus that gets past them);
 * - with the focus lost (on the body), these keys still go to the top dialog.
 *
 * A press on the backdrop runs `onBackdropPress`, if any, else nothing, and keeps the focus where it is. On opening, the focus goes to
 * `initialFocus`, else the first field, else the primary button, else the dialog; on closing, it returns to the
 * element that had it before, or, when that was the entry of a menu that has closed since, to what the menu
 * gave the focus back to.
 *
 * `className`, the other attributes and `ref` go on the dialog's panel.
 */
export function Dialog({
  open,
  title,
  children,
  primary,
  cancel,
  cancelPlacement = "beside-primary",
  footerStart,
  role,
  initialFocus,
  width,
  titleHidden,
  onBackdropPress,
  className,
  style,
  ref,
  ...rest
}: DialogProps) {
  const t = useText();
  const panel = useRef<HTMLDivElement | null>(null);
  const primaryButton = useRef<HTMLButtonElement | null>(null);
  const opener = useRef<HTMLElement | null>(null);
  const identity = useRef<symbol | null>(null);
  identity.current ??= Symbol("dialog");

  const isTop = useSyncExternalStore(subscribeDialogs, () => topDialog() === identity.current);
  // A native view under it (the Web tab's page) hides while it is open: its backdrop covers the whole window.
  useOverlayWindow(open);

  useLayoutEffect(() => {
    if (!open) return;
    const self = identity.current;
    if (self === null) return;
    setOpenDialogs([...openDialogs, self]);
    dismissTransients();
    return () => setOpenDialogs(openDialogs.filter((other) => other !== self));
  }, [open]);

  // The focus moves in as soon as the panel is in the document, in the same commit as the opening (Base UI would
  // do it a frame later), and before that, what has the focus is recorded as where it goes back to. It goes back
  // when the panel leaves the document, once Base UI has let go of it, also when the caller unmounts the open
  // dialog. The callback is stable, so React calls it with null only then.
  const latest = useRef({ ref, initialFocus });
  latest.current = { ref, initialFocus };
  const setPanel = useCallback((node: HTMLDivElement | null) => {
    const previous = panel.current;
    panel.current = node;
    assignRef(latest.current.ref, node);
    if (node === null) {
      const active = document.activeElement;
      const focusWasInside =
        active === null || active === document.body || !active.isConnected || (previous?.contains(active) ?? true);
      const back = opener.current;
      opener.current = null;
      if (focusWasInside && back !== null && back.isConnected) back.focus({ preventScroll: true });
      return;
    }
    opener.current = dialogReturnTarget();
    const target =
      latest.current.initialFocus?.current ??
      node.querySelector<HTMLElement>(FIELD) ??
      (primaryButton.current?.disabled ? null : primaryButton.current) ??
      node;
    target.focus({ preventScroll: true });
  }, []);

  // A focus that lands outside while this is the top dialog (code that focuses something behind it) is brought back.
  // Menus, popovers and dialogs opened from it live in later portals: those keep it.
  useLayoutEffect(() => {
    if (!open || !isTop) return;
    const onFocusIn = (event: FocusEvent) => {
      const dialog = panel.current;
      const target = event.target;
      if (dialog === null || !(target instanceof Element) || dialog.contains(target)) return;
      const portal = target.closest("[data-base-ui-portal]");
      const own = dialog.closest("[data-base-ui-portal]");
      // Its own portal holds Base UI's focus guards, which do the trap; a portal after it opened on top of it.
      if (portal !== null && (portal === own || (own !== null && own.compareDocumentPosition(portal) & Node.DOCUMENT_POSITION_FOLLOWING))) {
        return;
      }
      (dialog.querySelector<HTMLElement>(FIELD) ?? (primaryButton.current?.disabled ? null : primaryButton.current) ?? dialog).focus({
        preventScroll: true,
      });
    };
    document.addEventListener("focusin", onFocusIn, true);
    return () => document.removeEventListener("focusin", onFocusIn, true);
  }, [open, isTop]);

  /** Base UI's own moves of the focus: none on opening (done above); on closing, to the same element, if any. */
  const focusFinal = (): HTMLElement | boolean => {
    const back = opener.current;
    return back !== null && back.isConnected ? back : true;
  };

  /**
   * The dialog's keys, for a key pressed inside its panel or, while it is the top dialog, with the focus lost.
   * Returns whether the key was the dialog's, so the caller stops it there.
   */
  const runKey = (event: KeyboardEvent, dialog: HTMLElement): boolean => {
    if (event.isComposing || event.keyCode === 229) return false;
    if (event.key === "Escape") {
      if (!event.repeat) cancel?.onAction();
      return true;
    }
    if (event.key === "Tab") {
      if (event.altKey || event.ctrlKey || event.metaKey) return false;
      trapTab(event, dialog);
      return true;
    }
    if (event.key !== "Enter" || event.altKey || event.ctrlKey || event.metaKey) return false;
    if (primary === undefined || primary.disabled || ownsEnter(event.target, dialog)) return false;
    if (!event.repeat) primary.onAction();
    return true;
  };
  const latestRunKey = useRef(runKey);
  latestRunKey.current = runKey;

  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const dialog = panel.current;
    // A key of a menu or a dialog rendered inside this one bubbles here through React: it is theirs.
    if (dialog === null || !(event.target instanceof Node) || !dialog.contains(event.target)) return;
    if (!runKey(event.nativeEvent, dialog)) return;
    event.preventDefault();
    event.stopPropagation();
  };

  // A key whose target is in no dialog, menu or popover (the focus was lost, say when the element that had it left
  // the document) belongs to the top dialog, as if the focus were in it: Escape still cancels and Tab goes back in.
  useLayoutEffect(() => {
    if (!open || !isTop) return;
    const onDocumentKeyDown = (event: KeyboardEvent) => {
      const dialog = panel.current;
      if (dialog === null || event.defaultPrevented) return;
      const target = event.target;
      if (target instanceof Element && target.closest("[data-base-ui-portal]") !== null) return;
      if (!latestRunKey.current(event, dialog)) return;
      event.preventDefault();
      event.stopPropagation();
    };
    document.addEventListener("keydown", onDocumentKeyDown);
    return () => document.removeEventListener("keydown", onDocumentKeyDown);
  }, [open, isTop]);

  const dialogRole = role ?? (primary?.destructive ? "alertdialog" : "dialog");
  const Parts = dialogRole === "alertdialog" ? BaseAlertDialog : BaseDialog;
  const panelStyle: CSSProperties | undefined =
    width === undefined ? style : { ...style, ["--koe-ui-dialog-w" as string]: `${width}px` };
  const cancelButton = cancel && !cancel.buttonless ? (
    <Button className="koe-ui-dialog-cancel" onClick={cancel.onAction}>
      {cancel.label ?? t("cancel")}
    </Button>
  ) : null;

  return (
    <Parts.Root open={open} onOpenChange={ignoreOpenChange} disablePointerDismissal>
      <Parts.Portal className="koe-ui-dialog-portal">
        {isTop ? (
          <Parts.Backdrop
            className="koe-ui-dialog-backdrop"
            onMouseDown={holdFocusInDialog}
            onPointerDown={onBackdropPress === undefined ? undefined : (event) => {
              if (event.button === 0) onBackdropPress();
            }}
          />
        ) : null}
        <Parts.Viewport className="koe-ui-dialog-viewport">
          <Parts.Popup
            {...rest}
            ref={setPanel}
            className={classes("koe-ui-dialog", className)}
            style={panelStyle}
            role={dialogRole}
            aria-modal="true"
            initialFocus={false}
            finalFocus={focusFinal}
            onKeyDown={onKeyDown}
          >
            <Parts.Title className="koe-ui-dialog-title" data-hidden={titleHidden ? "" : undefined}>
              {title}
            </Parts.Title>
            {/* An alert that is only its title and its buttons has no body: an empty one drew a blank band between two
                separators. */}
            {children === undefined || children === null || children === false ? null : <div className="koe-ui-dialog-body">{children}</div>}
            {primary === undefined && cancelButton === null && footerStart === undefined ? null : (
              <div className="koe-ui-dialog-footer">
                {cancelPlacement === "leading" ? cancelButton : null}
                {footerStart}
                <div className="koe-ui-dialog-actions">
                  {cancelPlacement === "leading" ? null : cancelButton}
                  {primary ? (
                    <Button
                      ref={primaryButton}
                      className="koe-ui-dialog-primary"
                      variant={primary.destructive ? "destructive" : "primary"}
                      disabled={primary.disabled}
                      onClick={primary.onAction}
                    >
                      {primary.label}
                    </Button>
                  ) : null}
                </div>
              </div>
            )}
          </Parts.Popup>
        </Parts.Viewport>
      </Parts.Portal>
    </Parts.Root>
  );
}
