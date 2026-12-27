import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, WAITING_LIST, sessionRef } from "@koe/state";
import { KoeWireFixtures, settle } from "@koe/testing";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { createTexts } from "@koe/texts";
import { afterEach, describe, expect, it } from "vitest";
import { type MenuGroup, adjacentSession, inSettings, menuModel, nextNeedingYou, shortcutLabel, sidebarSessionOrder, windowActionOf, windowShortcut } from "../src/index";
import { REMOTE, SHARED, S_APP_2, S_LOOSE, S_WEB, buildApp, mount, twoEngines } from "./support";

afterEach(cleanup);

const own = (id: string): SessionRef => sessionRef(OWN_ENGINE_ID, id);
const A = own("a");
const B = own("b");
const C = sessionRef(REMOTE, "c");

describe("the Window menu's moves", () => {
  it("goes to the next and the previous session, wrapping at the ends", () => {
    expect(adjacentSession([A, B, C], B, true)).toEqual(C);
    expect(adjacentSession([A, B, C], B, false)).toEqual(A);
    expect(adjacentSession([A, B, C], C, true)).toEqual(A);
    expect(adjacentSession([A, B, C], A, false)).toEqual(C);
  });

  it("does nothing with an empty list or a single session already shown, and starts at an end without a selection", () => {
    expect(adjacentSession([], A, true)).toBeUndefined();
    expect(adjacentSession([A], A, true)).toBeUndefined();
    expect(adjacentSession([A], null, true)).toEqual(A);
    expect(adjacentSession([A, B, C], null, true)).toEqual(A);
    expect(adjacentSession([A, B, C], null, false)).toEqual(C);
    // A session another client deleted: the first one that exists.
    expect(adjacentSession([A, B, C], own("gone"), true)).toEqual(A);
  });

  it("goes to the session that waited longest, then the next one, cycling; nothing when none waits", () => {
    expect(nextNeedingYou([B, C], A)).toEqual(B);
    expect(nextNeedingYou([B, C], B)).toEqual(C);
    expect(nextNeedingYou([B, C], C)).toEqual(B);
    expect(nextNeedingYou([], A)).toBeUndefined();
    expect(nextNeedingYou([B], B)).toBeUndefined();
  });

  it("follows the sidebar's order across engines: the projects' sessions, then the loose ones, the own engine first", async () => {
    const built = await buildApp();
    expect(sidebarSessionOrder(built.engines.client.state.value)).toEqual([own(SHARED), own(S_APP_2), own(S_WEB), own(S_LOOSE), sessionRef(REMOTE, SHARED)]);
  });

  it("runs on the window's navigation: next, previous, from Settings to the session", async () => {
    const { app } = await buildApp();
    act(() => app.navigation.select(own(S_APP_2)));
    expect(app.windowActions.run("next_session")).toBe(true);
    expect(app.navigation.state.value.selected).toEqual(own(S_WEB));
    // Two runs of one action at once are one key seen by the native menu and the page.
    expect(app.windowActions.run("next_session")).toBe(false);
    expect(app.windowActions.run("previous_session")).toBe(true);
    expect(app.navigation.state.value.selected).toEqual(own(S_APP_2));
    act(() => app.navigation.openSettings());
    app.windowActions.run("next_session");
    expect(inSettings(app.navigation.state.value)).toBe(false);
  });

  it("opens the next session of «Lo que te espera», in the engines' list's order", async () => {
    const engines = await twoEngines();
    // The own engine's «app main» has an unread answer, but its engine lists only «web main» and «scratch».
    engines.own.host.waiting = [KoeWireFixtures.alert("A2", { sessionId: S_WEB, since: 2_000 }), KoeWireFixtures.alert("A1", { sessionId: S_LOOSE, since: 1_000 })];
    const built = await buildApp({ engines });
    await engines.dispatcher.loadList(OWN_ENGINE_ID, WAITING_LIST, null);
    await settle();
    expect(built.app.windowActions.run("next_session_needing_you")).toBe(true);
    expect(built.app.navigation.state.value.selected).toEqual(own(S_WEB));
    // Past the guard against one key seen twice.
    await new Promise((resolve) => setTimeout(resolve, 100));
    expect(built.app.windowActions.run("next_session_needing_you")).toBe(true);
    expect(built.app.navigation.state.value.selected).toEqual(own(S_LOOSE));
  });

  it("does nothing while a dialog covers the window", async () => {
    const { app } = await buildApp();
    act(() => app.navigation.select(own(S_APP_2)));
    app.windowActions.dialogOpen = () => true;
    expect(app.windowActions.run("next_session")).toBe(false);
    expect(app.windowActions.run("close_session")).toBe(false);
    expect(app.navigation.state.value.selected).toEqual(own(S_APP_2));
  });

  it("asks the session shown to close; nothing from Settings or without a session", async () => {
    const { app } = await buildApp();
    expect(app.windowActions.run("close_session")).toBe(false);
    act(() => app.navigation.select(own(S_WEB)));
    expect(app.windowActions.run("close_session")).toBe(true);
    expect(app.windowActions.closeRequests.value?.ref).toEqual(own(S_WEB));
    app.windowActions.closeHandled(app.windowActions.closeRequests.value?.seq ?? -1);
    expect(app.windowActions.closeRequests.value).toBeNull();
  });
});

describe("the shortcuts", () => {
  it("are written as each system's menus write them: the Mac's symbols, elsewhere Ctrl+… with the language's Shift", () => {
    const close = (os: "macos" | "linux" | "windows") => windowShortcut("close_session", os).shortcut;
    expect(shortcutLabel(close("macos"), "macos")).toBe("⌃Q");
    expect(shortcutLabel(close("windows"), "windows")).toBe("Ctrl+Shift+W");
    expect(shortcutLabel(close("linux"), "linux", "Mayús")).toBe("Ctrl+Mayús+W");
    expect(shortcutLabel(windowShortcut("next_session_needing_you", "macos").shortcut, "macos")).toBe("⇧⌘A");
    expect(shortcutLabel(windowShortcut("previous_session", "windows").shortcut, "windows")).toBe("Ctrl+Shift+Tab");
  });

  const key = (k: string, mods: { ctrl?: boolean; meta?: boolean; shift?: boolean; alt?: boolean } = {}) => ({
    key: k,
    ctrlKey: mods.ctrl === true,
    metaKey: mods.meta === true,
    shiftKey: mods.shift === true,
    altKey: mods.alt === true,
  });

  it("are the Mac's on macOS", () => {
    expect(["next_session", "previous_session", "next_session_needing_you", "close_session"].map((a) => windowShortcut(a as never, "macos").accelerator)).toEqual([
      "Ctrl+Tab",
      "Ctrl+Shift+Tab",
      "Cmd+Shift+A",
      "Ctrl+Q",
    ]);
    expect(windowActionOf(key("q", { ctrl: true }), "macos")).toBe("close_session");
    expect(windowActionOf(key("A", { meta: true, shift: true }), "macos")).toBe("next_session_needing_you");
  });

  it("are Ctrl variants on Linux and Windows that leave Quit, the terminal's copy and paste and editing alone", () => {
    for (const os of ["linux", "windows"] as const) {
      expect(windowActionOf(key("Tab", { ctrl: true }), os)).toBe("next_session");
      expect(windowActionOf(key("Tab", { ctrl: true, shift: true }), os)).toBe("previous_session");
      expect(windowActionOf(key("A", { ctrl: true, shift: true }), os)).toBe("next_session_needing_you");
      expect(windowActionOf(key("W", { ctrl: true, shift: true }), os)).toBe("close_session");
      for (const free of [key("q", { ctrl: true }), key("c", { ctrl: true }), key("C", { ctrl: true, shift: true }), key("V", { ctrl: true, shift: true }), key("v", { ctrl: true }), key("x", { ctrl: true }), key("a", { ctrl: true }), key("z", { ctrl: true })]) {
        expect(windowActionOf(free, os)).toBeUndefined();
      }
    }
  });

  it("work from a terminal or a field, and Ctrl+C goes on to it", async () => {
    const m = await mount();
    act(() => m.app.navigation.select(own(S_APP_2)));
    const field = document.createElement("textarea");
    m.container.appendChild(field);
    field.focus();
    const seen: string[] = [];
    field.addEventListener("keydown", (event) => seen.push(event.key));
    act(() => void fireEvent.keyDown(field, { key: "Tab", ctrlKey: true }));
    expect(m.app.navigation.state.value.selected).toEqual(own(S_WEB));
    act(() => void fireEvent.keyDown(field, { key: "c", ctrlKey: true }));
    // The Window shortcut never reached the field; Ctrl+C did, untouched.
    expect(seen).toEqual(["c"]);
  });
});

describe("the menu's groups", () => {
  const shape = (groups: readonly MenuGroup[]) => groups.map((g) => ({ id: g.id, text: g.text, items: g.items.map((i) => [i.id, i.text, i.accelerator ?? i.predefined]) }));

  it("has Edit with the system's items and Window with the session moves and their shortcuts", async () => {
    const built = await buildApp({ language: "en", windowChrome: { os: "linux", effect: "none", buttons: null } });
    const [, edit, window] = shape(menuModel(built.app));
    expect(edit).toEqual({
      id: "edit",
      text: "Edit",
      items: [
        ["edit.undo", "Undo", "Undo"],
        ["edit.redo", "Redo", "Redo"],
        ["edit.cut", "Cut", "Cut"],
        ["edit.copy", "Copy", "Copy"],
        ["edit.paste", "Paste", "Paste"],
        ["edit.selectAll", "Select All", "SelectAll"],
      ],
    });
    // On Linux the Edit items carry no accelerator: Ctrl+C stays the terminal's.
    expect(menuModel(built.app)[1]?.items.every((item) => item.accelerator === undefined)).toBe(true);
    expect(window).toEqual({
      id: "window",
      text: "Window",
      items: [
        ["window.next_session", "Next Session", "Ctrl+Tab"],
        ["window.previous_session", "Previous Session", "Ctrl+Shift+Tab"],
        ["window.next_session_needing_you", createTexts("en").t("next_session_needing_you"), "Ctrl+Shift+A"],
        ["window.close_session", "Close session", "Ctrl+Shift+W"],
      ],
    });
    const spanish = await buildApp({ windowChrome: { os: "macos", effect: "none", buttons: null } });
    expect(shape(menuModel(spanish.app))[2]?.items.map((i) => [i[1], i[2]])).toEqual([
      ["Siguiente sesión", "Ctrl+Tab"],
      ["Sesión anterior", "Ctrl+Shift+Tab"],
      ["Siguiente que te necesita", "Cmd+Shift+A"],
      ["Cerrar sesión", "Ctrl+Q"],
    ]);
    expect(shape(menuModel(spanish.app))[1]?.text).toBe("Edición");
  });

  it("runs the Window items on the navigation", async () => {
    const { app } = await buildApp();
    act(() => app.navigation.select(own(S_APP_2)));
    act(() => menuModel(app)[2]?.items.find((item) => item.id === "window.previous_session")?.run());
    expect(app.navigation.state.value.selected).toEqual(own(SHARED));
  });
});
