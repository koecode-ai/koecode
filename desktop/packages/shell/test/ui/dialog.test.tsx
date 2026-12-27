// Dialog on Base UI: Enter, Escape, the focus trap (its Tab keys, with Base UI's guards) and its return, one backdrop
// for stacked dialogs, and the menus and popovers a dialog closes when it opens.
import { TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { type ReactElement, type ReactNode, useRef, useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Dialog, type DialogProps, Menu, MenuItem, Popover, TextArea, TextField } from "../../src/index";

afterEach(cleanup);

function withTexts(ui: ReactElement, language: "en" | "es" = "en") {
  return <TextsProvider texts={createTexts(language)}>{ui}</TextsProvider>;
}

function renderDialog(props: Partial<DialogProps> = {}, body: ReactNode = <p>Body text</p>) {
  const onPrimary = vi.fn();
  const onCancel = vi.fn();
  const view = render(
    withTexts(
      <Dialog
        open
        title="New session"
        primary={{ label: "Create", onAction: onPrimary }}
        cancel={{ onAction: onCancel }}
        {...props}
      >
        {body}
      </Dialog>,
    ),
  );
  return { onPrimary, onCancel, view, dialog: () => document.querySelector<HTMLElement>(".koe-ui-dialog") as HTMLElement };
}

function backdrops(): Element[] {
  return Array.from(document.body.querySelectorAll(".koe-ui-dialog-backdrop"));
}

/** The Base UI portal a dialog renders in. */
function portalOf(panel: Element | null | undefined): Element | null {
  return panel?.closest("[data-base-ui-portal]") ?? null;
}

describe("Dialog", () => {
  it("is a modal dialog named by its title, with Cancel before the primary button in the footer", () => {
    const { dialog } = renderDialog();
    const panel = screen.getByRole("dialog", { name: "New session" });
    expect(panel).toBe(dialog());
    expect(panel.getAttribute("aria-modal")).toBe("true");
    expect(screen.getByRole("heading", { name: "New session" }).tagName).toBe("H2");
    const buttons = Array.from(panel.querySelectorAll(".koe-ui-dialog-footer button")).map((b) => b.textContent);
    expect(buttons).toEqual(["Cancel", "Create"]);
    expect(screen.getByRole("button", { name: "Create" }).dataset.variant).toBe("primary");
    expect(screen.getByRole("button", { name: "Cancel" }).dataset.variant).toBe("default");
  });

  it("renders nothing, and opens nothing in the layer, while closed", () => {
    renderDialog({ open: false });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.body.querySelector("[data-base-ui-portal]")).toBeNull();
    expect(backdrops()).toHaveLength(0);
  });

  it("renders in its own portal at the end of the body, with one backdrop right under its viewport", () => {
    const { dialog } = renderDialog();
    const portal = portalOf(dialog());
    expect(portal?.classList.contains("koe-ui-dialog-portal")).toBe(true);
    expect(document.body.lastElementChild).toBe(portal);
    expect(backdrops()).toHaveLength(1);
    const viewport = dialog().parentElement;
    expect(viewport?.classList.contains("koe-ui-dialog-viewport")).toBe(true);
    expect(viewport?.parentElement).toBe(portal);
    expect(viewport?.previousElementSibling).toBe(backdrops()[0]);
  });

  it("does nothing on a press of the backdrop, and the focus stays in the dialog", () => {
    const { onPrimary, onCancel } = renderDialog({}, <TextField aria-label="Name" />);
    const field = screen.getByRole("textbox", { name: "Name" });
    const backdrop = backdrops()[0] as Element;
    expect(fireEvent.mouseDown(backdrop)).toBe(false);
    fireEvent.pointerDown(backdrop);
    fireEvent.click(backdrop);
    expect(onPrimary).not.toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeTruthy();
    expect(document.activeElement).toBe(field);
  });

  it("is an alertdialog with a destructive button when the primary action is destructive", () => {
    renderDialog({ title: "Delete the session?", primary: { label: "Delete", onAction: () => {}, destructive: true } });
    const panel = screen.getByRole("alertdialog", { name: "Delete the session?" });
    expect(panel.getAttribute("aria-modal")).toBe("true");
    expect(screen.getByRole("button", { name: "Delete" }).dataset.variant).toBe("destructive");
  });

  it("takes the role it is given, and a width as an inline custom property", () => {
    const { dialog } = renderDialog({ role: "alertdialog", width: 520, className: "mine", "data-testid": "d" } as Partial<DialogProps>);
    expect(dialog().getAttribute("role")).toBe("alertdialog");
    expect(dialog().style.getPropertyValue("--koe-ui-dialog-w")).toBe("520px");
    expect(dialog().className).toBe("koe-ui-dialog mine");
    expect(dialog().dataset.testid).toBe("d");
  });

  it("reads the Cancel label from the catalog, unless the caller gives one", () => {
    render(withTexts(<Dialog open title="Nuevo" cancel={{ onAction: () => {} }} />, "es"));
    expect(screen.getByRole("button", { name: "Cancelar" })).toBeTruthy();
    cleanup();
    render(withTexts(<Dialog open title="Quit" cancel={{ onAction: () => {}, label: "Keep working" }} />));
    expect(screen.getByRole("button", { name: "Keep working" })).toBeTruthy();
  });

  it("puts Cancel at the leading edge when asked, before the footer's extra content", () => {
    renderDialog({ cancelPlacement: "leading", footerStart: <a href="#more">Learn more</a> });
    const footer = document.querySelector(".koe-ui-dialog-footer");
    const order = Array.from(footer?.querySelectorAll("button, a") ?? []).map((el) => el.textContent);
    expect(order).toEqual(["Cancel", "Learn more", "Create"]);
    expect(footer?.firstElementChild?.textContent).toBe("Cancel");
  });

  it("with a buttonless cancel shows only the primary button", () => {
    const { dialog } = renderDialog({ primary: { label: "Close", onAction: vi.fn() }, cancel: { onAction: vi.fn(), buttonless: true } });
    expect(Array.from(dialog().querySelectorAll(".koe-ui-dialog-footer button")).map((b) => b.textContent)).toEqual(["Close"]);
    expect(dialog().querySelector(".koe-ui-dialog-cancel")).toBeNull();
  });

  it("closes with Escape when its cancel is buttonless", () => {
    const onCancel = vi.fn();
    renderDialog({ cancel: { onAction: onCancel, buttonless: true } });
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("has no footer when its only action is a buttonless cancel", () => {
    renderDialog({ primary: undefined, cancel: { onAction: vi.fn(), buttonless: true } });
    expect(document.querySelector(".koe-ui-dialog-footer")).toBeNull();
  });

  it("has no footer without actions or extra content", () => {
    renderDialog({ primary: undefined, cancel: undefined });
    expect(document.querySelector(".koe-ui-dialog-footer")).toBeNull();
  });

  describe("Enter", () => {
    it("runs the primary action once from a single-line field", () => {
      const { onPrimary } = renderDialog({}, <TextField aria-label="Name" />);
      const field = screen.getByRole("textbox", { name: "Name" });
      const event = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
      field.dispatchEvent(event);
      expect(onPrimary).toHaveBeenCalledTimes(1);
      expect(event.defaultPrevented).toBe(true);
    });

    it("runs the primary action once from the body", () => {
      const { onPrimary, dialog } = renderDialog();
      fireEvent.keyDown(screen.getByText("Body text"), { key: "Enter" });
      expect(onPrimary).toHaveBeenCalledTimes(1);
      fireEvent.keyDown(dialog(), { key: "Enter" });
      expect(onPrimary).toHaveBeenCalledTimes(2);
    });

    it("is left to a text area, which inserts a new line", () => {
      const { onPrimary } = renderDialog({}, <TextArea aria-label="Notes" />);
      const event = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
      screen.getByRole("textbox", { name: "Notes" }).dispatchEvent(event);
      expect(onPrimary).not.toHaveBeenCalled();
      expect(event.defaultPrevented).toBe(false);
    });

    it("does not run a disabled primary action", () => {
      const onAction = vi.fn();
      renderDialog({ primary: { label: "Create", onAction, disabled: true } }, <TextField aria-label="Name" />);
      fireEvent.keyDown(screen.getByRole("textbox", { name: "Name" }), { key: "Enter" });
      expect(onAction).not.toHaveBeenCalled();
    });

    it("is left to a focused button, so Enter on Cancel never runs the primary action", () => {
      const { onPrimary } = renderDialog();
      const cancel = screen.getByRole("button", { name: "Cancel" });
      cancel.focus();
      fireEvent.keyDown(cancel, { key: "Enter" });
      expect(onPrimary).not.toHaveBeenCalled();
    });

    it("is ignored while composing, with Cmd, Ctrl or Alt, and when repeated", () => {
      const { onPrimary } = renderDialog({}, <TextField aria-label="Name" />);
      const field = screen.getByRole("textbox", { name: "Name" });
      fireEvent.keyDown(field, { key: "Enter", isComposing: true });
      fireEvent.keyDown(field, { key: "Enter", metaKey: true });
      fireEvent.keyDown(field, { key: "Enter", ctrlKey: true });
      fireEvent.keyDown(field, { key: "Enter", altKey: true });
      fireEvent.keyDown(field, { key: "Enter", repeat: true });
      expect(onPrimary).not.toHaveBeenCalled();
      fireEvent.keyDown(field, { key: "Enter", shiftKey: true });
      expect(onPrimary).toHaveBeenCalledTimes(1);
    });
  });

  describe("Escape", () => {
    it("runs the cancel action, and nothing behind the dialog sees it", () => {
      const behind = vi.fn();
      window.addEventListener("keydown", behind);
      const { onCancel, onPrimary } = renderDialog({}, <TextField aria-label="Name" />);
      fireEvent.keyDown(screen.getByRole("textbox", { name: "Name" }), { key: "Escape" });
      window.removeEventListener("keydown", behind);
      expect(onCancel).toHaveBeenCalledTimes(1);
      expect(onPrimary).not.toHaveBeenCalled();
      expect(behind).not.toHaveBeenCalled();
    });

    it("does nothing without a cancel action", () => {
      const { onPrimary, dialog } = renderDialog({ cancel: undefined });
      fireEvent.keyDown(dialog(), { key: "Escape" });
      expect(onPrimary).not.toHaveBeenCalled();
      expect(screen.getByRole("dialog")).toBeTruthy();
      expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    });
  });

  describe("focus", () => {
    it("goes to the initial element the caller marks", () => {
      function Marked() {
        const second = useRef<HTMLInputElement>(null);
        return (
          <Dialog open title="Rename" initialFocus={second} primary={{ label: "Save", onAction: () => {} }}>
            <TextField aria-label="First" />
            <TextField aria-label="Second" ref={second} />
          </Dialog>
        );
      }
      render(withTexts(<Marked />));
      expect(document.activeElement).toBe(screen.getByRole("textbox", { name: "Second" }));
    });

    it("goes to the first field when nothing is marked, skipping checkboxes and disabled fields", () => {
      renderDialog(
        {},
        <>
          <input type="checkbox" aria-label="Remember" />
          <TextField aria-label="Off" disabled />
          <TextField aria-label="Name" />
        </>,
      );
      expect(document.activeElement).toBe(screen.getByRole("textbox", { name: "Name" }));
    });

    it("goes to the primary button without fields, and to the dialog when that is disabled", () => {
      renderDialog();
      expect(document.activeElement).toBe(screen.getByRole("button", { name: "Create" }));
      cleanup();
      const { dialog } = renderDialog({ primary: { label: "Create", onAction: () => {}, disabled: true } });
      expect(document.activeElement).toBe(dialog());
    });

    // jsdom does not move the focus on Tab: the trap is Base UI's focus guards, which a real Tab reaches at either
    // end of the dialog and which send the focus round to the other end.
    it("cycles Tab and Shift+Tab inside the dialog only, through Base UI's focus guards", () => {
      render(
        <>
          <button type="button">Outside</button>
          {withTexts(
            <Dialog open title="New session" primary={{ label: "Create", onAction: () => {} }} cancel={{ onAction: () => {} }}>
              <TextField aria-label="Name" />
            </Dialog>,
          )}
        </>,
      );
      const field = screen.getByRole("textbox", { name: "Name" });
      const create = screen.getByRole("button", { name: "Create" });
      const panel = screen.getByRole("dialog");
      expect(document.activeElement).toBe(field);
      const before = panel.previousElementSibling as HTMLElement;
      const after = panel.nextElementSibling as HTMLElement;
      expect(before.hasAttribute("data-base-ui-focus-guard")).toBe(true);
      expect(after.hasAttribute("data-base-ui-focus-guard")).toBe(true);
      expect(before.tabIndex).toBe(0);
      expect(after.tabIndex).toBe(0);
      // jsdom has no layout, so Base UI finds nothing tabbable when a guard takes the focus: the wrap itself is
      // checked with real key input in WKWebView and WebKitGTK.
      expect(panel.contains(field) && panel.contains(create)).toBe(true);
      // What is behind the dialog is hidden from assistive technology and marked inert by Base UI.
      const outside = screen.getByRole("button", { name: "Outside", hidden: true });
      expect(outside.closest("[aria-hidden='true']")).not.toBeNull();
    });

    it("wraps Tab and Shift+Tab at the ends of the dialog with its own keys", () => {
      const onCancel = vi.fn();
      render(
        withTexts(
          <Dialog open title="New session" primary={{ label: "Create", onAction: () => {} }} cancel={{ onAction: onCancel }}>
            <TextField aria-label="Name" />
          </Dialog>,
        ),
      );
      const field = screen.getByRole("textbox", { name: "Name" });
      const cancel = screen.getByRole("button", { name: "Cancel" });
      const create = screen.getByRole("button", { name: "Create" });
      expect(document.activeElement).toBe(field);
      fireEvent.keyDown(field, { key: "Tab" });
      expect(document.activeElement).toBe(cancel);
      fireEvent.keyDown(cancel, { key: "Tab" });
      expect(document.activeElement).toBe(create);
      fireEvent.keyDown(create, { key: "Tab" });
      expect(document.activeElement).toBe(field);
      fireEvent.keyDown(field, { key: "Tab", shiftKey: true });
      expect(document.activeElement).toBe(create);
      expect(onCancel).not.toHaveBeenCalled();
    });

    it("takes Escape, Enter and Tab while the focus is lost", () => {
      const onCancel = vi.fn();
      const onCreate = vi.fn();
      render(
        withTexts(
          <Dialog open title="New session" primary={{ label: "Create", onAction: onCreate }} cancel={{ onAction: onCancel }}>
            <p>Body</p>
          </Dialog>,
        ),
      );
      act(() => (document.activeElement as HTMLElement).blur());
      expect(document.activeElement).toBe(document.body);
      fireEvent.keyDown(document.body, { key: "Enter" });
      expect(onCreate).toHaveBeenCalledTimes(1);
      fireEvent.keyDown(document, { key: "Escape" });
      expect(onCancel).toHaveBeenCalledTimes(1);
      fireEvent.keyDown(document.body, { key: "Tab" });
      expect(document.activeElement).toBe(screen.getByRole("button", { name: "Cancel" }));
    });

    it("is brought back into the dialog when it lands outside", () => {
      render(
        <>
          <button type="button">Outside</button>
          {withTexts(
            <Dialog open title="New session" primary={{ label: "Create", onAction: () => {} }}>
              <TextField aria-label="Name" />
            </Dialog>,
          )}
        </>,
      );
      act(() => screen.getByRole("button", { name: "Outside", hidden: true }).focus());
      expect(document.activeElement).toBe(screen.getByRole("textbox", { name: "Name" }));
    });

    it("returns to the button that opened the dialog when it closes", () => {
      function Opener() {
        const [open, setOpen] = useState(false);
        return (
          <>
            <button type="button" onClick={() => setOpen(true)}>
              New
            </button>
            <Dialog open={open} title="New session" cancel={{ onAction: () => setOpen(false) }}>
              <TextField aria-label="Name" />
            </Dialog>
          </>
        );
      }
      render(withTexts(<Opener />));
      const opener = screen.getByRole("button", { name: "New" });
      opener.focus();
      fireEvent.click(opener);
      const field = screen.getByRole("textbox", { name: "Name" });
      expect(document.activeElement).toBe(field);
      fireEvent.keyDown(field, { key: "Escape" });
      expect(screen.queryByRole("dialog")).toBeNull();
      expect(document.activeElement).toBe(opener);
      expect(document.body.querySelector("[data-base-ui-portal]")).toBeNull();
    });
  });

  describe("stacked dialogs", () => {
    function Stacked({ onLower, onUpper }: { onLower: () => void; onUpper: () => void }) {
      const [confirming, setConfirming] = useState(false);
      return withTexts(
        <>
          <Dialog
            open
            title="Settings"
            primary={{ label: "Save", onAction: onLower }}
            cancel={{ onAction: onLower }}
            footerStart={
              <button type="button" onClick={() => setConfirming(true)}>
                Reset
              </button>
            }
          >
            <TextField aria-label="Name" />
          </Dialog>
          <Dialog
            open={confirming}
            title="Reset everything?"
            primary={{ label: "Reset", onAction: onUpper, destructive: true }}
            cancel={{ onAction: () => setConfirming(false) }}
          />
        </>,
      );
    }

    it("keep one backdrop, under the top dialog, and only the top one reacts to keys", () => {
      const onLower = vi.fn();
      const onUpper = vi.fn();
      render(<Stacked onLower={onLower} onUpper={onUpper} />);
      const reset = screen.getByRole("button", { name: "Reset" });
      reset.focus();
      fireEvent.click(reset);

      expect(backdrops()).toHaveLength(1);
      const upper = screen.getByRole("alertdialog", { name: "Reset everything?" });
      const lower = portalOf(document.querySelector(".koe-ui-dialog"));
      const lowerViewport = document.querySelector(".koe-ui-dialog")?.parentElement;
      expect(upper.parentElement?.previousElementSibling).toBe(backdrops()[0]);
      expect(lower?.getAttribute("aria-hidden")).toBe("true");
      expect(lower?.hasAttribute("data-base-ui-inert")).toBe(true);
      expect(portalOf(upper)?.hasAttribute("aria-hidden")).toBe(false);
      expect(upper.contains(document.activeElement)).toBe(true);

      // Enter reaches the top dialog only; a focus that lands in the lower one is brought back up.
      const field = screen.getByRole("textbox", { name: "Name", hidden: true });
      fireEvent.keyDown(upper, { key: "Enter" });
      expect(onUpper).toHaveBeenCalledTimes(1);
      expect(onLower).not.toHaveBeenCalled();
      act(() => field.focus());
      expect(upper.contains(document.activeElement)).toBe(true);

      // Escape closes the top one: the backdrop moves under the lower one, which is live again.
      fireEvent.keyDown(document.activeElement ?? upper, { key: "Escape" });
      expect(screen.queryByRole("alertdialog")).toBeNull();
      expect(onLower).not.toHaveBeenCalled();
      expect(backdrops()).toHaveLength(1);
      expect(lowerViewport?.previousElementSibling).toBe(backdrops()[0]);
      expect(lower?.hasAttribute("data-base-ui-inert")).toBe(false);
      expect(lower?.hasAttribute("aria-hidden")).toBe(false);
      expect(document.activeElement).toBe(screen.getByRole("button", { name: "Reset" }));
    });
  });
});

describe("dialogs over menus and popovers", () => {
  it("closes an open popover and menu when a dialog opens, and puts the dialog's portal after theirs", () => {
    function All() {
      const [popover, setPopover] = useState(true);
      const [menu, setMenu] = useState(true);
      const [dialog, setDialog] = useState(false);
      const anchor = useRef<HTMLButtonElement | null>(null);
      return withTexts(
        <>
          <button type="button" ref={anchor}>
            Anchor
          </button>
          <Popover open={popover} onClose={() => setPopover(false)} anchor={anchor} label="Details">
            <button type="button" onClick={() => setDialog(true)}>
              Open dialog
            </button>
          </Popover>
          <Menu open={menu} onClose={() => setMenu(false)} anchor={{ x: 10, y: 10 }} label="Actions">
            <MenuItem label="Rename" />
          </Menu>
          <Dialog open={dialog} title="Confirm" />
        </>,
      );
    }
    render(<All />);
    const menuPortal = portalOf(screen.getByRole("menu"));
    expect(backdrops()).toHaveLength(0);
    act(() => {
      screen.getByRole("button", { name: "Open dialog" }).click();
    });
    expect(screen.queryByRole("menu")).toBeNull();
    expect(screen.queryByRole("dialog", { name: "Details" })).toBeNull();
    const portal = portalOf(screen.getByRole("dialog", { name: "Confirm" }));
    expect(portal).not.toBeNull();
    expect(menuPortal?.isConnected).toBe(false);
    expect(document.body.lastElementChild).toBe(portal);
    expect(backdrops()).toHaveLength(1);
  });

  it("gives the focus back to the menu's trigger when a dialog opened from a menu entry closes", () => {
    function FromMenu() {
      const [menu, setMenu] = useState(false);
      const [dialog, setDialog] = useState(false);
      const trigger = useRef<HTMLButtonElement | null>(null);
      return withTexts(
        <>
          <button type="button" ref={trigger} onClick={() => setMenu(true)}>
            Actions
          </button>
          <Menu open={menu} onClose={() => setMenu(false)} anchor={trigger}>
            <MenuItem label="Rename" onSelect={() => setDialog(true)} />
          </Menu>
          <Dialog open={dialog} title="Rename" cancel={{ onAction: () => setDialog(false) }} />
        </>,
      );
    }
    render(<FromMenu />);
    const actions = screen.getByRole("button", { name: "Actions" });
    actions.focus();
    fireEvent.click(actions);
    fireEvent.click(screen.getByRole("menuitem", { name: "Rename" }));
    expect(screen.queryByRole("menu")).toBeNull();
    const panel = screen.getByRole("dialog", { name: "Rename" });
    expect(panel.contains(document.activeElement)).toBe(true);
    fireEvent.keyDown(document.activeElement ?? panel, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(actions);
  });

  it("gives the focus back to what opened a popover when a dialog opened from inside the popover closes", () => {
    function FromPopover() {
      const [popover, setPopover] = useState(false);
      const [dialog, setDialog] = useState(false);
      const anchor = useRef<HTMLButtonElement | null>(null);
      return withTexts(
        <>
          <button type="button" ref={anchor} onClick={() => setPopover(true)}>
            Usage
          </button>
          <Popover open={popover} onClose={() => setPopover(false)} anchor={anchor} label="Usage details">
            <button type="button" onClick={() => setDialog(true)}>
              Reset usage
            </button>
          </Popover>
          <Dialog open={dialog} title="Reset" cancel={{ onAction: () => setDialog(false) }} />
        </>,
      );
    }
    render(<FromPopover />);
    const usage = screen.getByRole("button", { name: "Usage" });
    usage.focus();
    fireEvent.click(usage);
    const entry = screen.getByRole("button", { name: "Reset usage" });
    expect(document.activeElement).toBe(entry);
    act(() => entry.click());
    expect(screen.queryByRole("dialog", { name: "Usage details" })).toBeNull();
    const panel = screen.getByRole("dialog", { name: "Reset" });
    expect(panel.contains(document.activeElement)).toBe(true);
    fireEvent.keyDown(document.activeElement ?? panel, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(usage);
  });
});
