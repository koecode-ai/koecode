// Menu: its items (icons, checkmarks, disabled, destructive), the keyboard, closing and giving the focus back, an
// empty menu, placement inside the window (Base UI's positioner, measured against mocked boxes), and its portal
// after a dialog's.
import { TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { type ReactElement, type ReactNode, useRef, useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Dialog, Menu, type MenuAnchor, MenuItem, MenuSeparator } from "../../src/index";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function withTexts(ui: ReactElement) {
  return <TextsProvider texts={createTexts("en")}>{ui}</TextsProvider>;
}

interface Actions {
  rename: () => void;
  pin: () => void;
  archive: () => void;
  remove: () => void;
}

function items(actions: Actions): ReactNode {
  return (
    <>
      <MenuItem label="Rename" icon="pencil" onSelect={actions.rename} />
      <MenuItem label="Pinned" icon="link" checked onSelect={actions.pin} />
      <MenuSeparator />
      <MenuItem label="Archive" icon="folder" disabled onSelect={actions.archive} />
      <MenuItem label="Delete" icon="trash" destructive onSelect={actions.remove} />
    </>
  );
}

/** A trigger button that opens a menu under it; the menu closes through `onClose` like a real caller's. */
function Harness({ actions, children, point }: { actions: Actions; children?: ReactNode; point?: { x: number; y: number } }) {
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement | null>(null);
  const anchor: MenuAnchor = point ?? trigger;
  return (
    <>
      <button type="button" ref={trigger} onClick={() => setOpen(true)}>
        Actions
      </button>
      <button type="button">Elsewhere</button>
      <Menu open={open} onClose={() => setOpen(false)} anchor={anchor} label="Session">
        {children ?? items(actions)}
      </Menu>
    </>
  );
}

function setup(options: { children?: ReactNode; point?: { x: number; y: number } } = {}) {
  const actions: Actions = { rename: vi.fn(), pin: vi.fn(), archive: vi.fn(), remove: vi.fn() };
  render(withTexts(<Harness actions={actions} {...options} />));
  const trigger = screen.getByRole("button", { name: "Actions" });
  trigger.focus();
  fireEvent.click(trigger);
  return { actions, trigger };
}

function key(name: string, init: KeyboardEventInit = {}) {
  fireEvent.keyDown(document.activeElement ?? document.body, { key: name, ...init });
}

function focusedName(): string | null {
  return document.activeElement?.textContent ?? null;
}

describe("Menu", () => {
  it("is a named menu of items with icons, a separator, a checked, a disabled and a destructive item", () => {
    setup();
    const menu = screen.getByRole("menu", { name: "Session" });
    expect(menu.classList.contains("koe-ui-menu")).toBe(true);
    expect(menu.querySelectorAll("[role='separator']")).toHaveLength(1);
    const rename = screen.getByRole("menuitem", { name: "Rename" });
    expect(rename.querySelector("[data-icon='pencil']")).not.toBeNull();
    const pinned = screen.getByRole("menuitemcheckbox", { name: "Pinned" });
    expect(pinned.getAttribute("aria-checked")).toBe("true");
    expect(pinned.querySelector(".koe-ui-menu-check [data-icon='checkmark']")).not.toBeNull();
    expect(rename.querySelector(".koe-ui-menu-check svg")).toBeNull();
    expect(screen.getByRole("menuitem", { name: "Archive" }).getAttribute("aria-disabled")).toBe("true");
    expect(screen.getByRole("menuitem", { name: "Delete" }).hasAttribute("data-destructive")).toBe(true);
    // The gutters are kept for every item, so the labels line up.
    expect(menu.hasAttribute("data-checkable")).toBe(true);
    expect(menu.hasAttribute("data-icons")).toBe(true);
  });

  it("puts the caller's data-* hooks on an item", () => {
    setup({ children: <MenuItem label="Clear" icon="arrow.counterclockwise" data={{ "data-action": "clear" }} /> });
    expect(screen.getByRole("menuitem", { name: "Clear" }).dataset["action"]).toBe("clear");
  });

  it("writes an item's shortcut at its end, out of its accessible name; an item without one has none", () => {
    setup({
      children: (
        <>
          <MenuItem label="Close session" icon="xmark.circle" shortcut="Ctrl+Shift+W" />
          <MenuItem label="Duplicate" icon="doc.on.doc" />
        </>
      ),
    });
    const close = screen.getByRole("menuitem", { name: "Close session" });
    expect(close.querySelector(".koe-ui-menu-shortcut")?.textContent).toBe("Ctrl+Shift+W");
    expect(close.lastElementChild?.classList.contains("koe-ui-menu-shortcut")).toBe(true);
    expect(screen.getByRole("menuitem", { name: "Duplicate" }).querySelector(".koe-ui-menu-shortcut")).toBeNull();
  });

  it("exposes aria-checked=false on an unchecked checkable item, without a checkmark", () => {
    setup({ children: <MenuItem label="Show hidden files" checked={false} /> });
    const item = screen.getByRole("menuitemcheckbox", { name: "Show hidden files" });
    expect(item.getAttribute("aria-checked")).toBe("false");
    expect(item.querySelector("[data-icon='checkmark']")).toBeNull();
  });

  it("renders in a portal at the end of the body, on the overlay layer, with no backdrop", () => {
    setup();
    const menu = screen.getByRole("menu");
    const portal = menu.closest("[data-base-ui-portal]");
    expect(portal).not.toBeNull();
    expect(document.body.lastElementChild).toBe(portal);
    expect(menu.parentElement?.classList.contains("koe-ui-menu-positioner")).toBe(true);
    expect(document.body.querySelector(".koe-ui-dialog-backdrop")).toBeNull();
  });

  it("focuses the first enabled item on opening", () => {
    setup({
      children: (
        <>
          <MenuItem label="Disabled first" disabled />
          <MenuSeparator />
          <MenuItem label="First enabled" />
        </>
      ),
    });
    expect(focusedName()).toBe("First enabled");
  });

  it("moves with Down and Up, skipping separators and disabled items, and wraps", () => {
    setup();
    expect(focusedName()).toBe("Rename");
    key("ArrowDown");
    expect(focusedName()).toBe("Pinned");
    key("ArrowDown");
    expect(focusedName()).toBe("Delete");
    key("ArrowDown");
    expect(focusedName()).toBe("Rename");
    key("ArrowUp");
    expect(focusedName()).toBe("Delete");
    key("ArrowUp");
    expect(focusedName()).toBe("Pinned");
  });

  it("goes to the first and last enabled items with Home and End", () => {
    setup();
    key("End");
    expect(focusedName()).toBe("Delete");
    key("Home");
    expect(focusedName()).toBe("Rename");
  });

  it("keeps the arrow keys from reaching the window", () => {
    setup();
    const seen = vi.fn();
    window.addEventListener("keydown", seen);
    key("ArrowDown");
    window.removeEventListener("keydown", seen);
    expect(seen).not.toHaveBeenCalled();
  });

  it("chooses the focused item with Enter: it closes, gives the focus back, then runs the action once", () => {
    const { actions, trigger } = setup();
    let focusAtAction: Element | null = null;
    vi.mocked(actions.pin).mockImplementation(() => {
      focusAtAction = document.activeElement;
    });
    key("ArrowDown");
    key("Enter");
    expect(actions.pin).toHaveBeenCalledTimes(1);
    expect(focusAtAction).toBe(trigger);
    expect(screen.queryByRole("menu")).toBeNull();
    expect(document.activeElement).toBe(trigger);
    expect(actions.rename).not.toHaveBeenCalled();
  });

  it("chooses the focused item with Space", () => {
    const { actions, trigger } = setup();
    key("End");
    key(" ");
    expect(actions.remove).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("menu")).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });

  it("ignores a repeated Enter", () => {
    const { actions } = setup();
    key("Enter", { repeat: true });
    expect(actions.rename).not.toHaveBeenCalled();
    expect(screen.getByRole("menu")).toBeTruthy();
  });

  it("chooses an item with a click, and ignores a click on a disabled one", () => {
    const { actions } = setup();
    fireEvent.click(screen.getByRole("menuitem", { name: "Archive" }));
    expect(actions.archive).not.toHaveBeenCalled();
    expect(screen.getByRole("menu")).toBeTruthy();
    fireEvent.click(screen.getByRole("menuitem", { name: "Rename" }));
    expect(actions.rename).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("closes with Escape without choosing anything, and gives the focus back to the trigger", () => {
    const { actions, trigger } = setup();
    key("ArrowDown");
    key("Escape");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(document.activeElement).toBe(trigger);
    expect(Object.values(actions).every((action) => vi.mocked(action).mock.calls.length === 0)).toBe(true);
  });

  it("gives the focus back to its anchor when nothing had it on opening (a mouse click in WebKit)", () => {
    const actions: Actions = { rename: vi.fn(), pin: vi.fn(), archive: vi.fn(), remove: vi.fn() };
    render(withTexts(<Harness actions={actions} />));
    const trigger = screen.getByRole("button", { name: "Actions" });
    fireEvent.click(trigger);
    expect(focusedName()).toBe("Rename");
    key("Escape");
    expect(document.activeElement).toBe(trigger);
  });

  it("closes on a press outside without choosing anything, and lets the press through", () => {
    const { actions } = setup();
    const elsewhere = screen.getByRole("button", { name: "Elsewhere" });
    const delivered = fireEvent.pointerDown(elsewhere);
    expect(delivered).toBe(true);
    expect(screen.queryByRole("menu")).toBeNull();
    expect(Object.values(actions).every((action) => vi.mocked(action).mock.calls.length === 0)).toBe(true);
  });

  it("stays open on a press inside it or on its anchor", () => {
    const { trigger } = setup();
    fireEvent.pointerDown(screen.getByRole("menuitem", { name: "Archive" }));
    fireEvent.pointerDown(trigger);
    expect(screen.getByRole("menu")).toBeTruthy();
  });

  it("keeps Tab inside the menu", () => {
    setup();
    const before = document.activeElement;
    const event = new KeyboardEvent("keydown", { key: "Tab", bubbles: true, cancelable: true });
    document.activeElement?.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(before);
  });

  it("moves the highlight with the pointer, and drops it over a disabled item", () => {
    setup();
    const remove = screen.getByRole("menuitem", { name: "Delete" });
    fireEvent.mouseMove(remove);
    expect(document.activeElement).toBe(remove);
    fireEvent.mouseMove(screen.getByRole("menuitem", { name: "Archive" }));
    expect(document.activeElement).toBe(screen.getByRole("menu"));
    key("ArrowDown");
    expect(focusedName()).toBe("Rename");
  });

  it("renders nothing and opens nothing in the layer when it has no items, or only disabled ones", () => {
    setup({ children: <></> });
    expect(screen.queryByRole("menu")).toBeNull();
    expect(document.body.querySelector("[data-base-ui-portal]")).toBeNull();
    cleanup();
    setup({ children: <MenuItem label="Nothing to do" disabled /> });
    expect(screen.queryByRole("menu")).toBeNull();
    expect(document.body.querySelector("[data-base-ui-portal]")).toBeNull();
  });

  it("renders nothing while closed", () => {
    render(
      withTexts(
        <Menu open={false} onClose={() => {}} anchor={{ x: 10, y: 10 }}>
          <MenuItem label="Rename" />
        </Menu>,
      ),
    );
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("takes the caller's class and attributes on its panel", () => {
    render(
      withTexts(
        <Menu open onClose={() => {}} anchor={{ x: 10, y: 10 }} className="mine" data-testid="menu">
          <MenuItem label="Rename" className="item" />
        </Menu>,
      ),
    );
    const menu = screen.getByTestId("menu");
    expect(menu.className).toBe("koe-ui-menu mine");
    expect(screen.getByRole("menuitem").className).toBe("koe-ui-menu-item item");
  });

  it("opens at a point near the bottom-right corner entirely inside the window, 8 px from its edges", async () => {
    vi.spyOn(document.documentElement, "clientWidth", "get").mockReturnValue(window.innerWidth);
    vi.spyOn(document.documentElement, "clientHeight", "get").mockReturnValue(window.innerHeight);
    vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockImplementation(function (this: HTMLElement) {
      return this.classList.contains("koe-ui-menu-positioner") ? 200 : 0;
    });
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (this: HTMLElement) {
      return this.classList.contains("koe-ui-menu-positioner") ? 150 : 0;
    });
    setup({ point: { x: window.innerWidth - 20, y: window.innerHeight - 10 } });
    // Base UI places it after a frame.
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    const positioner = screen.getByRole("menu").parentElement as HTMLElement;
    const match = /translate\((-?[\d.]+)px, (-?[\d.]+)px\)/.exec(positioner.style.transform);
    const left = Number(match?.[1]);
    const top = Number(match?.[2]);
    const margin = 8;
    expect(left).toBeGreaterThanOrEqual(margin);
    expect(top).toBeGreaterThanOrEqual(margin);
    expect(left + 200).toBeLessThanOrEqual(window.innerWidth - margin);
    expect(top + 150).toBeLessThanOrEqual(window.innerHeight - margin);
  });

  it("opened inside a dialog comes in a later portal, gets the keys and leaves the dialog open", () => {
    const onCancel = vi.fn();
    function InDialog() {
      const [open, setOpen] = useState(false);
      const trigger = useRef<HTMLButtonElement | null>(null);
      return (
        <Dialog open title="Settings" cancel={{ onAction: onCancel }}>
          <button type="button" ref={trigger} onClick={() => setOpen(true)}>
            More
          </button>
          <Menu open={open} onClose={() => setOpen(false)} anchor={trigger}>
            <MenuItem label="Rename" />
          </Menu>
        </Dialog>
      );
    }
    render(withTexts(<InDialog />));
    const trigger = screen.getByRole("button", { name: "More" });
    trigger.focus();
    fireEvent.click(trigger);
    const dialogPortal = screen.getByRole("dialog").closest("[data-base-ui-portal]") as Element;
    const menuPortal = screen.getByRole("menu").closest("[data-base-ui-portal]") as Element;
    expect(dialogPortal.compareDocumentPosition(menuPortal) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    key("Escape");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(onCancel).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog")).toBeTruthy();
    expect(document.activeElement).toBe(trigger);
  });

  it("is closed when a dialog opens", () => {
    function Opener() {
      const [menu, setMenu] = useState(true);
      const [dialog, setDialog] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setDialog(true)}>
            Open dialog
          </button>
          <Menu open={menu} onClose={() => setMenu(false)} anchor={{ x: 10, y: 10 }}>
            <MenuItem label="Rename" />
          </Menu>
          <Dialog open={dialog} title="Rename" cancel={{ onAction: () => setDialog(false) }} />
        </>
      );
    }
    render(withTexts(<Opener />));
    expect(screen.getByRole("menu")).toBeTruthy();
    act(() => {
      screen.getByRole("button", { name: "Open dialog", hidden: true }).click();
    });
    expect(screen.queryByRole("menu")).toBeNull();
    expect(screen.getByRole("dialog")).toBeTruthy();
  });
});
