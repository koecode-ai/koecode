/*
 * The context menu and the window's guard, with the store's double: an element's own menu wins; a text field or
 * an editor gets the edit menu (read-only: copy and select all); anywhere else the browser's menu is stopped and
 * nothing shows. The window draws the menu with the app's one menu piece (`ContextMenuHost`, `ui/Menu`).
 */
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  AppProvider,
  type ContextMenuEntry,
  FakeContextMenu,
  Menu,
  contextMenuItems,
  installContextMenuGuard,
  useContextMenu,
} from "../src/index";
import { type Mounted, mount } from "./support";

afterEach(() => {
  cleanup();
  document.body.innerHTML = "";
});

const nativeMenu = (m: Mounted): FakeContextMenu => m.app.contextMenu as FakeContextMenu;

/** Puts `html` in the page and gives its first element. */
function place<T extends HTMLElement>(html: string): T {
  const holder = document.createElement("div");
  holder.innerHTML = html;
  document.body.append(holder);
  return holder.firstElementChild as T;
}

/** Right-clicks `element`: whether the browser would show its menu (the event was not prevented). */
const rightClick = (element: Element, at = { clientX: 10, clientY: 20 }): boolean => fireEvent.contextMenu(element, at);

function Owned({ entries }: { entries: () => readonly ContextMenuEntry[] }) {
  const handlers = useContextMenu(entries);
  return (
    <div data-testid="owned" tabIndex={0} {...handlers}>
      <input data-testid="inner-field" />
    </div>
  );
}

describe("the window's guard", () => {
  it("a text field gets the edit menu, localized, with the Mac's edit symbols", async () => {
    const m = await mount();
    const field = place<HTMLInputElement>('<input type="text" value="hola">');
    expect(rightClick(field)).toBe(false);
    expect(nativeMenu(m).ids()).toEqual(["cut", "copy", "paste", "-", "selectAll"]);
    expect(nativeMenu(m).texts()).toEqual(["Cortar", "Copiar", "Pegar", "Seleccionar todo"]);
    expect(nativeMenu(m).last?.point).toEqual({ x: 10, y: 20 });
    expect(["cut", "copy", "paste", "selectAll"].map((id) => nativeMenu(m).item(id)?.icon)).toEqual(["scissors", "doc.on.doc", "doc.on.clipboard", "selection.pin.in.out"]);
  });

  it("in English too", async () => {
    const m = await mount({ language: "en" });
    rightClick(place("<textarea></textarea>"));
    expect(nativeMenu(m).texts()).toEqual(["Cut", "Copy", "Paste", "Select All"]);
  });

  it("a read-only or disabled field, or a read-only editor, offers only copy and select all", async () => {
    const m = await mount();
    for (const html of [
      "<input readonly value='x'>",
      "<textarea readonly></textarea>",
      "<input disabled>",
      '<div class="monaco-editor"><textarea readonly></textarea><div class="view-lines"><span>code</span></div></div>',
    ]) {
      nativeMenu(m).dismiss();
      const element = place(html);
      const target = element.querySelector("span") ?? element;
      expect(rightClick(target)).toBe(false);
      expect(nativeMenu(m).ids(), html).toEqual(["copy", "-", "selectAll"]);
    }
  });

  it("an editable editor (Monaco's text, contenteditable) gets the whole edit menu", async () => {
    const m = await mount();
    rightClick(place('<div class="monaco-editor"><textarea></textarea><div class="view-lines"><span>x</span></div></div>').querySelector("span")!);
    expect(nativeMenu(m).ids()).toEqual(["cut", "copy", "paste", "-", "selectAll"]);
    nativeMenu(m).dismiss();
    rightClick(place('<div contenteditable="true"><b>texto</b></div>').querySelector("b")!);
    expect(nativeMenu(m).ids()).toEqual(["cut", "copy", "paste", "-", "selectAll"]);
  });

  it("anywhere else the browser's menu is stopped and no menu shows", async () => {
    const m = await mount();
    for (const html of ["<p>texto</p>", "<input type='checkbox'>", "<button>OK</button>", '<div contenteditable="false">no</div>']) {
      expect(rightClick(place(html)), html).toBe(false);
    }
    expect(rightClick(m.container)).toBe(false);
    expect(nativeMenu(m).shown).toEqual([]);
  });

  it("an element's own menu wins, also over a field inside it, and opens from the keyboard at its corner", async () => {
    const m = await mount();
    const run = vi.fn();
    const view = render(
      <AppProvider app={m.app}>
        <Owned entries={() => [{ kind: "item", id: "mine", text: "Mío", run }]} />
      </AppProvider>,
    );
    expect(rightClick(view.getByTestId("inner-field"))).toBe(false);
    expect(nativeMenu(m).ids()).toEqual(["mine"]);
    expect(nativeMenu(m).shown).toHaveLength(1);
    act(() => nativeMenu(m).choose("mine"));
    expect(run).toHaveBeenCalledTimes(1);
    expect(nativeMenu(m).last).toBeNull();

    const owned = view.getByTestId("owned");
    fireEvent.keyDown(owned, { key: "F10", shiftKey: true });
    const rect = owned.getBoundingClientRect();
    expect(nativeMenu(m).last?.point).toEqual({ x: rect.left, y: rect.bottom });
    fireEvent.keyDown(owned, { key: "ContextMenu" });
    expect(nativeMenu(m).shown).toHaveLength(3);
  });

  it("an element whose menu has nothing shows none, and the browser's neither", async () => {
    const m = await mount();
    const view = render(
      <AppProvider app={m.app}>
        <Owned entries={() => [{ kind: "separator" }]} />
      </AppProvider>,
    );
    expect(rightClick(view.getByTestId("owned"))).toBe(false);
    expect(nativeMenu(m).shown).toEqual([]);
  });

  it("the edit items act on the field through the DOM and the clipboard where the system's do not reach", async () => {
    const m = await mount();
    const writeText = vi.fn(() => Promise.resolve());
    const readText = vi.fn(() => Promise.resolve("pegado"));
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText, readText } });
    const field = place<HTMLInputElement>('<input value="hola mundo">');
    field.setSelectionRange(0, 4);
    rightClick(field);
    act(() => nativeMenu(m).choose("copy"));
    expect(writeText).toHaveBeenCalledWith("hola");

    rightClick(field);
    act(() => nativeMenu(m).choose("selectAll"));
    expect([field.selectionStart, field.selectionEnd]).toEqual([0, 10]);
    expect(document.activeElement).toBe(field);

    rightClick(field);
    await act(async () => nativeMenu(m).choose("paste"));
    expect(readText).toHaveBeenCalledTimes(1);
    expect(field.value).toBe("pegado");
  });

  it("in a same-origin frame, the menu opens at the frame's offset in the window", async () => {
    const m = await mount();
    const frame = document.createElement("iframe");
    document.body.append(frame);
    const inner = frame.contentWindow!;
    const remove = installContextMenuGuard(m.app, inner, () => ({ x: 100, y: 50 }));
    const area = inner.document.createElement("textarea");
    inner.document.body.append(area);
    const event = new (inner as unknown as typeof globalThis).MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 6 });
    area.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    expect(nativeMenu(m).last?.point).toEqual({ x: 105, y: 56 });
    expect(nativeMenu(m).ids()).toEqual(["cut", "copy", "paste", "-", "selectAll"]);
    remove();
  });
});

describe("the entries as a web menu", () => {
  it("paints the same entries as MenuItems and separators, a submenu at its side as the system's menu does", async () => {
    const m = await mount();
    const run = vi.fn();
    const entries: ContextMenuEntry[] = [
      { kind: "item", id: "a", text: "Uno", icon: "trash", destructive: true, data: { "data-action": "a" }, run },
      { kind: "separator" },
      { kind: "item", id: "b", text: "Dos", checked: true, enabled: false, run },
      { kind: "submenu", id: "c", text: "Más", items: [{ kind: "item", id: "d", text: "Tres", run }] },
    ];
    render(
      <AppProvider app={m.app}>
        <Menu open anchor={{ x: 0, y: 0 }} label="Menú" onClose={() => {}}>
          {contextMenuItems(entries)}
        </Menu>
      </AppProvider>,
    );
    const menu = document.body.querySelector<HTMLElement>('[role="menu"]')!;
    const items = () => Array.from(menu.querySelectorAll<HTMLElement>('[role^="menuitem"]'));
    // The submenu's items are not in the menu until it opens: 3 rows, not a flat list after a separator.
    expect(items().map((item) => item.textContent)).toEqual(["Uno", "Dos", "Más"]);
    expect(items()[0]?.getAttribute("data-action")).toBe("a");
    expect(items()[0]?.hasAttribute("data-destructive")).toBe(true);
    expect(items()[1]?.getAttribute("aria-checked")).toBe("true");
    expect(items()[1]?.getAttribute("aria-disabled")).toBe("true");
    expect(menu.querySelectorAll('[role="separator"]')).toHaveLength(1);
    const more = items()[2]!;
    expect(more.getAttribute("aria-haspopup")).toBe("menu");
    expect(more.getAttribute("aria-expanded")).toBe("false");

    // The keyboard: Down to «Más» (skipping the disabled one), Right opens it with the focus on «Tres», Left goes back.
    expect(document.activeElement).toBe(items()[0]);
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(more);
    fireEvent.keyDown(document.activeElement!, { key: "ArrowRight" });
    const sub = document.getElementById(more.getAttribute("aria-controls")!)!;
    expect(sub.getAttribute("role")).toBe("menu");
    expect(more.getAttribute("aria-expanded")).toBe("true");
    expect(document.activeElement?.textContent).toBe("Tres");
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement?.textContent).toBe("Tres");
    fireEvent.keyDown(document.activeElement!, { key: "ArrowLeft" });
    expect(document.activeElement).toBe(more);
    expect(more.getAttribute("aria-expanded")).toBe("false");

    // The pointer: resting on «Más» opens it, on «Uno» closes it; a click in it chooses.
    fireEvent.mouseMove(more);
    expect(more.getAttribute("aria-expanded")).toBe("true");
    fireEvent.mouseMove(items()[0]!);
    expect(more.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(more);
    fireEvent.click(Array.from(document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')).find((item) => item.textContent === "Tres")!);
    expect(run).toHaveBeenCalledTimes(1);
  });
});

describe("the window's context menu (ContextMenuHost)", () => {
  const shownMenu = (): HTMLElement | null => document.body.querySelector<HTMLElement>('[role="menu"]');
  const entries = (run: () => void): ContextMenuEntry[] => [
    { kind: "item", id: "rename", text: "Renombrar", icon: "pencil", run },
    { kind: "separator" },
    { kind: "item", id: "delete", text: "Eliminar", icon: "trash", destructive: true, run },
  ];

  it("draws the right button's menu with the app's menu piece, at the point, the same rows as a «⋯» menu", async () => {
    const m = await mount();
    const run = vi.fn();
    const owner = place<HTMLDivElement>('<div tabindex="0">fila</div>');
    act(() => nativeMenu(m).popup(entries(run), { x: 40, y: 60 }));
    const menu = shownMenu();
    expect(menu?.classList.contains("koe-ui-menu")).toBe(true);
    expect(menu?.hasAttribute("data-icons")).toBe(true);
    const items = Array.from(menu!.querySelectorAll<HTMLElement>('[role="menuitem"]'));
    expect(items.map((item) => item.querySelector(".koe-ui-menu-label")?.textContent)).toEqual(["Renombrar", "Eliminar"]);
    expect(items.map((item) => item.querySelector(".koe-ui-menu-icon svg") !== null)).toEqual([true, true]);
    expect(items[1]?.hasAttribute("data-destructive")).toBe(true);
    expect(menu!.querySelectorAll('[role="separator"]')).toHaveLength(1);
    // Choosing closes it and then runs the entry.
    fireEvent.click(items[0]!);
    await act(async () => {});
    expect(run).toHaveBeenCalledTimes(1);
    expect(shownMenu()).toBeNull();
    expect(nativeMenu(m).last).toBeNull();
    owner.remove();
  });

  it("a menu asked for while another is open takes its place; Escape closes it", async () => {
    const m = await mount();
    act(() => nativeMenu(m).popup(entries(() => {}), { x: 40, y: 60 }));
    act(() => nativeMenu(m).popup([{ kind: "item", id: "other", text: "Otra", run: () => {} }], { x: 80, y: 90 }));
    expect(document.body.querySelectorAll('[role="menu"]')).toHaveLength(1);
    expect(Array.from(shownMenu()!.querySelectorAll(".koe-ui-menu-label")).map((label) => label.textContent)).toEqual(["Otra"]);
    fireEvent.keyDown(shownMenu()!, { key: "Escape" });
    await act(async () => {});
    expect(shownMenu()).toBeNull();
  });

  it("highlights nothing when the pointer opened it, and its first item when the keyboard did, as the system's menus", async () => {
    const m = await mount();
    const owner = place<HTMLDivElement>('<div tabindex="0">fila</div>');
    fireEvent.pointerDown(owner, { button: 2 });
    act(() => nativeMenu(m).popup(entries(() => {}), { x: 40, y: 60 }));
    expect(document.activeElement).toBe(shownMenu());
    // The arrows start from the first item.
    fireEvent.keyDown(shownMenu()!, { key: "ArrowDown" });
    expect(document.activeElement?.textContent).toBe("Renombrar");
    act(() => nativeMenu(m).dismiss());
    fireEvent.keyDown(owner, { key: "F10", shiftKey: true });
    act(() => nativeMenu(m).popup(entries(() => {}), { x: 40, y: 60 }));
    expect(document.activeElement?.textContent).toBe("Renombrar");
    owner.remove();
  });
});
