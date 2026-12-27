/*
 * The main menu of Linux and Windows (window/MainMenu.tsx, menu.ts `mainMenuModel`): no menu bar, a button over the
 * sidebar (at the start of the strip while it is hidden), its entries and their keys, F10 and the keyboard shortcuts
 * window.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import {
  type AppContext,
  EDIT_KEYS,
  type MenuGroup,
  PANEL_COMMANDS,
  type Shortcut,
  type TextKey,
  WINDOW_ACTIONS,
  type WindowChrome,
  installMenu,
  keysOf,
  mainMenuModel,
  windowShortcut,
} from "../src/index";
import { S_APP_2, buildApp, feature, mount, one } from "./support";

afterEach(cleanup);

const GNOME: WindowChrome = { os: "linux", effect: "none", buttons: { left: [], right: ["minimize", "maximize", "close"] } };
const WINDOWS: WindowChrome = { os: "windows", effect: "mica", buttons: { left: [], right: ["minimize", "maximize", "close"] } };
const MACOS: WindowChrome = { os: "macos", effect: "vibrancy", buttons: null };

/** The Help items as the distribution registers them: the guide (F1), What's new, updates, «Acerca de», licenses. */
function helpFeature(ran: string[]) {
  const item = (id: string, order: number, mainMenu?: "help" | "app") => ({
    id,
    order,
    title: "test_about" as TextKey,
    ...(mainMenu === undefined ? {} : { mainMenu }),
    run: (_app: AppContext) => void ran.push(id),
  });
  return feature(
    "distribution",
    {
      helpMenu: [
        { ...item("guide", 1, "help"), title: "test_files" as TextKey, shortcut: () => ({ accelerator: "F1", shortcut: { key: "f1", ctrl: false, meta: false, shift: false } }) },
        { ...item("whats-new", 2, "app"), title: "test_git" as TextKey },
        { ...item("check-updates", 30, "app"), title: "test_plan" as TextKey },
        { ...item("about", 40, "app"), title: "test_about" as TextKey },
        { ...item("licenses", 50), title: "test_licenses" as TextKey },
      ],
    },
  );
}

const shape = (app: Parameters<typeof mainMenuModel>[0]) =>
  mainMenuModel(app).map((entry) => [entry.separatorBefore === true ? "—" : "", entry.id, entry.text, entry.shortcut?.label]);

describe("the main menu's entries", () => {
  it("are Settings, the shortcuts and the guide; What's new, updates and «Acerca de»; and Quit apart, in es and en", async () => {
    const { app } = await buildApp({ features: [helpFeature([])], windowChrome: GNOME });
    expect(shape(app)).toEqual([
      ["", "settings", "Ajustes", "Ctrl+,"],
      ["", "keyboard_shortcuts", "Atajos de teclado", "Ctrl+?"],
      ["", "help.guide", "Archivos (prueba)", "F1"],
      ["—", "help.whats-new", "Git (prueba)", undefined],
      ["", "help.check-updates", "Plan (prueba)", undefined],
      ["", "help.about", "Acerca de (prueba)", undefined],
      ["—", "quit", "Salir", "Ctrl+Q"],
    ]);
    const english = await buildApp({ features: [helpFeature([])], windowChrome: WINDOWS, language: "en" });
    expect(mainMenuModel(english.app).map((entry) => entry.text).filter((_, i) => i < 2)).toEqual(["Settings", "Keyboard Shortcuts"]);
    expect(mainMenuModel(english.app).at(-1)?.text).toBe("Quit");
  });

  it("installs no menu bar on Linux nor Windows; macOS keeps its own", async () => {
    for (const chrome of [GNOME, WINDOWS]) {
      const { app } = await buildApp({ windowChrome: chrome });
      const installed: MenuGroup[][] = [];
      await installMenu(app, { setAppMenu: async (groups) => void installed.push([...groups]) });
      expect(installed, chrome.os).toEqual([]);
    }
    const mac = await buildApp({ windowChrome: MACOS });
    const installed: MenuGroup[][] = [];
    await installMenu(mac.app, { setAppMenu: async (groups) => void installed.push([...groups]) });
    expect(installed[0]?.map((group) => group.id)).toEqual(["app", "edit", "window"]);
  });
});

describe("the main menu's button", () => {
  it("is over the sidebar beside the collapse button, and at the start of the strip, after it, while the sidebar is hidden", async () => {
    const m = await mount({ windowChrome: WINDOWS });
    const top = one(m.container, ".koe-window-card-top");
    expect(within(top).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual(["Menú principal", "Ocultar barra lateral"]);
    expect(within(top).getByRole("button", { name: "Menú principal" }).title).toBe("Menú principal (F10)");
    fireEvent.click(within(top).getByRole("button", { name: "Ocultar barra lateral" }));
    const strip = one(m.container, ".koe-window-main > .koe-window-strip");
    expect(within(strip).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual([
      "Mostrar barra lateral",
      "Menú principal",
      "Minimizar",
      "Maximizar",
      "Cerrar",
    ]);
  });

  it("is not on macOS, whose menu is the system's", async () => {
    const m = await mount({ windowChrome: MACOS });
    expect(m.queryByRole("button", { name: "Menú principal" })).toBeNull();
  });

  it("opens the menu, which runs what is chosen: Settings, the shortcuts window, a Help item", async () => {
    const ran: string[] = [];
    const m = await mount({ features: [helpFeature(ran)], windowChrome: GNOME });
    const button = m.getByRole("button", { name: "Menú principal" });
    fireEvent.click(button);
    expect(button.getAttribute("aria-expanded")).toBe("true");
    const menu = m.getByRole("menu", { name: "Menú principal" });
    expect(menu.classList.contains("koe-island-menu")).toBe(true);
    expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual([
      "AjustesCtrl+,",
      "Atajos de tecladoCtrl+?",
      "Archivos (prueba)F1",
      "Git (prueba)",
      "Plan (prueba)",
      "Acerca de (prueba)",
      "SalirCtrl+Q",
    ]);
    expect(within(menu).getAllByRole("separator")).toHaveLength(2);
    fireEvent.click(within(menu).getByRole("menuitem", { name: /Acerca de/u }));
    await m.settle();
    expect(ran).toEqual(["about"]);

    fireEvent.click(button);
    fireEvent.click(within(m.getByRole("menu")).getByRole("menuitem", { name: /Ajustes/u }));
    await m.settle();
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("settings");
  });

  it("opens with F10, unless what has the focus took the key (a terminal's program)", async () => {
    const m = await mount({ windowChrome: GNOME });
    act(() => void fireEvent.keyDown(window, { key: "F10" }));
    expect(m.getByRole("button", { name: "Menú principal" }).getAttribute("aria-expanded")).toBe("true");
    fireEvent.keyDown(m.getByRole("menu"), { key: "Escape" });
    await m.settle();
    expect(m.queryByRole("menu")).toBeNull();

    const terminal = document.createElement("textarea");
    m.container.appendChild(terminal);
    terminal.addEventListener("keydown", (event) => event.preventDefault());
    act(() => void fireEvent.keyDown(terminal, { key: "F10" }));
    expect(m.queryByRole("menu")).toBeNull();
    act(() => void fireEvent.keyDown(window, { key: "F10", shiftKey: true }));
    expect(m.queryByRole("menu")).toBeNull();
  });
});

describe("the main menu's keys", () => {
  it("work with the focus anywhere, a terminal that keeps its keys included: Ctrl+, Ctrl+? F1 and Ctrl+Q", async () => {
    const ran: string[] = [];
    const m = await mount({ features: [helpFeature(ran)], windowChrome: WINDOWS });
    act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, S_APP_2)));
    // A terminal takes every key it sees and stops it.
    const terminal = document.createElement("textarea");
    m.container.appendChild(terminal);
    const seen: string[] = [];
    terminal.addEventListener("keydown", (event) => {
      seen.push(event.key);
      event.preventDefault();
      event.stopPropagation();
    });
    terminal.focus();

    act(() => void fireEvent.keyDown(terminal, { key: ",", ctrlKey: true }));
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("settings");
    act(() => m.app.navigation.showSessions());

    // Ctrl+? as a Spanish keyboard sends it (Shift+'), and as a US one (Shift+/).
    act(() => void fireEvent.keyDown(terminal, { key: "?", ctrlKey: true, shiftKey: true }));
    expect(m.app.keyboardShortcuts.value).toBe(true);
    act(() => m.app.hideKeyboardShortcuts());
    act(() => void fireEvent.keyDown(terminal, { key: "/", ctrlKey: true, shiftKey: true }));
    expect(m.app.keyboardShortcuts.value).toBe(true);
    act(() => m.app.hideKeyboardShortcuts());

    act(() => void fireEvent.keyDown(terminal, { key: "F1" }));
    expect(ran).toEqual(["guide"]);

    act(() => void fireEvent.keyDown(terminal, { key: "q", ctrlKey: true }));
    await m.settle();
    expect(m.app.quitPrompt.value !== null || m.exits.count === 1).toBe(true);

    // None of them reached the terminal; Ctrl+C does, untouched.
    act(() => void fireEvent.keyDown(terminal, { key: "c", ctrlKey: true }));
    expect(seen).toEqual(["c"]);
  });

  it("are Ctrl's, not the system key's: Super+, does nothing on Linux", async () => {
    const m = await mount({ windowChrome: GNOME });
    act(() => void fireEvent.keyDown(window, { key: ",", metaKey: true }));
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("sessions");
  });
});

describe("the keyboard shortcuts window", () => {
  it("lists the general keys, the session moves, the panels' commands and editing, each key in its keycap, Shift in the app's language", async () => {
    const ran: string[] = [];
    const m = await mount({ features: [helpFeature(ran)], windowChrome: GNOME });
    fireEvent.click(m.getByRole("button", { name: "Menú principal" }));
    fireEvent.click(within(m.getByRole("menu")).getByRole("menuitem", { name: /Atajos de teclado/u }));
    await m.settle();
    const dialog = m.getByRole("dialog", { name: "Atajos de teclado" });
    const rows = (group: string) =>
      [...dialog.querySelectorAll<HTMLElement>(`[data-group="${group}"] .koe-shortcuts-row`)].map((row) => [
        row.querySelector("dt")?.textContent,
        [...row.querySelectorAll("kbd")].map((key) => key.textContent).join(" "),
      ]);
    expect([...dialog.querySelectorAll("h3")].map((title) => title.textContent)).toEqual(["General", "Sesiones", "Paneles", "Edición"]);
    expect(rows("general")).toEqual([
      ["Ajustes", "Ctrl ,"],
      ["Atajos de teclado", "Ctrl ?"],
      ["Archivos (prueba)", "F1"],
      ["Menú principal", "F10"],
      ["Atrás", "Esc Alt ←"],
      ["Salir", "Ctrl Q"],
    ]);
    expect(rows("sessions")).toEqual([
      ["Siguiente sesión", "Ctrl Tab"],
      ["Sesión anterior", "Ctrl Mayús Tab"],
      ["Siguiente que te necesita", "Ctrl Mayús A"],
      ["Cerrar sesión", "Ctrl Mayús W"],
    ]);
    // From the one table the window runs (PANEL_COMMANDS), in the second column with editing.
    expect(rows("panels")).toEqual([
      ["Panel de la izquierda", "Ctrl Alt ←"],
      ["Panel de la derecha", "Ctrl Alt →"],
      ["Panel de arriba", "Ctrl Alt ↑"],
      ["Panel de abajo", "Ctrl Alt ↓"],
      ["Dividir a la derecha", "Ctrl Alt Mayús →"],
      ["Dividir abajo", "Ctrl Alt Mayús ↓"],
      ["Cerrar panel", "Ctrl Alt W"],
    ]);
    expect([...dialog.querySelectorAll(".koe-shortcuts-column")].map((column) => [...column.querySelectorAll("[data-group]")].map((group) => (group as HTMLElement).dataset["group"]))).toEqual([
      ["general", "sessions"],
      ["panels", "edit"],
    ]);
    expect(rows("edit").slice(-2)).toEqual([
      ["Copiar en una terminal", "Ctrl Mayús C"],
      ["Pegar en una terminal", "Ctrl Mayús V"],
    ]);
    expect(dialog.querySelector('[data-shortcut="back"] .koe-shortcuts-or')?.textContent).toBe("o");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cerrar" }));
    await m.settle();
    expect(m.queryByRole("dialog", { name: "Atajos de teclado" })).toBeNull();
  });

  it("repeats no combination between the main menu, the session moves, the panels' commands and editing, on Linux and Windows", async () => {
    for (const windowChrome of [GNOME, WINDOWS]) {
      const { app } = await buildApp({ features: [helpFeature([])], windowChrome });
      const combination = (shortcut: Shortcut): string =>
        [shortcut.ctrl ? "ctrl" : "", shortcut.alt === true ? "alt" : "", shortcut.shift ? "shift" : "", shortcut.meta ? "meta" : "", shortcut.key === "/" ? "?" : shortcut.key].join("+");
      const all = [
        ...mainMenuModel(app).flatMap((entry) => (entry.shortcut === undefined ? [] : [entry.shortcut.shortcut])),
        ...WINDOW_ACTIONS.map((action) => windowShortcut(action, windowChrome.os).shortcut),
        // The way back in Settings: Alt+←.
        { key: "arrowleft", ctrl: false, alt: true, meta: false, shift: false },
        ...PANEL_COMMANDS.map((command) => command.shortcut),
        ...EDIT_KEYS.map((row) => row.shortcut),
      ].map(combination);
      expect(all.length).toBeGreaterThan(20);
      expect(new Set(all).size, all.join(" ")).toBe(all.length);
    }
  });

  it("splits a combination into its keys, a «+» key included", () => {
    expect(keysOf("Ctrl+Shift+Tab")).toEqual(["Ctrl", "Shift", "Tab"]);
    expect(keysOf("Ctrl++")).toEqual(["Ctrl", "+"]);
    expect(keysOf("F10")).toEqual(["F10"]);
  });
});
