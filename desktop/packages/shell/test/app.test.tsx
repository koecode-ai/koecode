/*
 * The composed app: the AppContext the features receive, `navigate` as the only way to move, the menu
 * and quitting through its question.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type AppContext, type Feature, type MenuGroup, type TextKey, installMenu, menuModel } from "../src/index";
import { P_APP, REMOTE, SHARED, buildApp, feature, mount, one, textsOf, twoEngines } from "./support";

afterEach(cleanup);

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const REMOTE_API = sessionRef(REMOTE, SHARED);

const sections = (): Feature =>
  feature(
    "test-settings",
    {
      settingsSections: [
        { id: "test.help", category: "help", order: 10, title: "test_section" as TextKey, scope: "app", render: (ctx) => <p data-section-ctx="help">{JSON.stringify(ctx)}</p> },
        { id: "test.general-b", category: "general", order: 20, title: "test_git" as TextKey, scope: "app", render: () => <p>{"b"}</p> },
        { id: "test.general-a", category: "general", order: 10, title: "test_files" as TextKey, scope: "engine", render: (ctx) => <p data-section-ctx="general">{JSON.stringify(ctx)}</p> },
      ],
    },
  );

describe("the app context", () => {
  it("gives a feature's start the client, the dispatcher, canCall, the events, navigate, its store and t", async () => {
    let got: AppContext | undefined;
    const events: string[] = [];
    let stopped = 0;
    const tap = feature("test-tap", {
      start(app) {
        got = app;
        const stop = app.onEvent("*", (engineId, event) => {
          if (event.kind === "event") events.push(`${engineId}:${String(event.frame.message.type)}`);
        });
        return () => {
          stop();
          stopped++;
        };
      },
    });
    const built = await buildApp({ features: [tap] });
    const stop = built.app.start();
    expect(got).toBe(built.app.context);
    const ctx = built.app.context;
    expect(ctx.client).toBe(built.engines.client);
    expect(ctx.dispatcher).toBe(built.engines.dispatcher);
    expect(ctx.t("settings")).toBe("Ajustes");
    // canCall is the state's: the own socket on Linux may stop its engine, a remote connection may not.
    expect(ctx.canCall(OWN_ENGINE_ID, "engine.shutdown")).toBe(true);
    expect(ctx.canCall(REMOTE, "engine.shutdown")).toBe(false);
    expect(ctx.canCall("nobody", "session.list")).toBe(false);

    built.engines.remote.link.current.emit(KoeWire.upsert(KoeWireFixtures.session(SHARED, { rev: 2, name: "renamed" })));
    await act(async () => {
      for (let i = 0; i < 200; i++) await Promise.resolve();
    });
    expect(events).toEqual([`${REMOTE}:session.upsert`]);

    // Each feature's store is its own file.
    ctx.store("test-tap").set("seen", true);
    ctx.store("shell").set("x", 1);
    await built.stores.flush();
    expect(built.files.json("store/test-tap.json")).toEqual({ seen: true });
    expect(built.files.json("store/shell.json")).toEqual({ x: 1 });

    stop();
    expect(stopped).toBe(1);
    expect(() => built.app.start()).not.toThrow();
  });

  it("starts the other features when one fails to start, and logs it", async () => {
    const started: string[] = [];
    const built = await buildApp({
      features: [
        feature("bad", {
          start: () => {
            throw new Error("no start");
          },
        }),
        feature("good", { start: () => void started.push("good") }),
      ],
    });
    built.app.start();
    expect(started).toEqual(["good"]);
    expect(built.log).toEqual([{ event: "feature_start_failed", fields: { feature: "bad", error: "Error: no start" } }]);
    expect(() => built.app.start()).toThrow(/already started/);
  });
});

describe("navigate", () => {
  it("selects a session by its SessionRef, and opens the tab asked", async () => {
    const tabs = feature("test-tabs", { tabs: [{ id: "git", icon: "arrow.triangle.branch", title: "test_git" as TextKey, projectTab: false, render: () => <p data-content="git">{"git"}</p> }] });
    const m = await mount({ features: [tabs] });
    let moved = false;
    act(() => void (moved = m.app.context.navigate({ kind: "session", ref: REMOTE_API })));
    expect(moved).toBe(true);
    expect(one(m.container, "main.koe-session").dataset["ref"]).toBe(refKey(REMOTE_API));
    expect(one(m.container, '[role="tab"][aria-selected="true"]').dataset["tab"]).toBe("agent");

    act(() => void m.app.context.navigate({ kind: "session", ref: OWN_MAIN, tab: "git" }));
    expect(one(m.container, "main.koe-session").dataset["ref"]).toBe(refKey(OWN_MAIN));
    expect(one(m.container, '[role="tab"][aria-selected="true"]').dataset["tab"]).toBe("git");
  });

  it("goes nowhere for a session that does not exist, or whose engine is gone: false, and nothing changes", async () => {
    const m = await mount();
    act(() => void m.app.context.navigate({ kind: "session", ref: OWN_MAIN }));
    expect(m.app.context.navigate({ kind: "session", ref: sessionRef(REMOTE, "no-such-session") })).toBe(false);
    expect(m.app.context.navigate({ kind: "session", ref: sessionRef("engine-gone", SHARED) })).toBe(false);
    expect(m.app.navigation.state.value.selected).toEqual(OWN_MAIN);
  });

  it("opens a registered target with its data; one nobody registered, or that says it is gone, is false", async () => {
    const opened: unknown[] = [];
    const plans = feature("test-plans", {
      notificationTargets: [
        {
          id: "plan",
          open: (data, app) => {
            opened.push(data);
            const { engineId, planId } = data as { engineId: string; planId: string };
            if (planId === "gone") return false;
            return app.navigate({ kind: "session", ref: sessionRef(engineId, SHARED) });
          },
        },
        {
          id: "broken",
          open: () => {
            throw new Error("target exploded");
          },
        },
      ],
    });
    const built = await buildApp({ features: [plans] });
    const { navigate } = built.app.context;
    expect(navigate({ kind: "target", targetId: "plan", data: { engineId: REMOTE, planId: "X" } })).toBe(true);
    expect(opened).toEqual([{ engineId: REMOTE, planId: "X" }]);
    expect(built.app.navigation.state.value.selected).toEqual(REMOTE_API);

    expect(navigate({ kind: "target", targetId: "plan", data: { engineId: REMOTE, planId: "gone" } })).toBe(false);
    expect(navigate({ kind: "target", targetId: "nobody", data: {} })).toBe(false);
    expect(navigate({ kind: "target", targetId: "broken", data: {} })).toBe(false);
    expect(built.log).toEqual([{ event: "notification_target_failed", fields: { target: "broken", error: "Error: target exploded" } }]);
    expect(built.app.navigation.state.value.selected).toEqual(REMOTE_API);
  });

  it("opens Settings on a category and about an engine", async () => {
    const m = await mount({ features: [sections()] });
    act(() => void m.app.context.navigate({ kind: "settings", category: "general", engineId: REMOTE }));
    expect(one(m.container, "main[data-category]").dataset["category"]).toBe("general");
    expect(one(m.container, '[data-section-ctx="general"]').textContent).toBe(JSON.stringify({ engineId: REMOTE }));
  });
});

describe("the menu", () => {
  const shape = (groups: readonly MenuGroup[]): unknown => groups.map((g) => ({ id: g.id, text: g.text, items: g.items.map((i) => [i.id, i.text, i.accelerator]) }));

  it("has Settings with Ctrl+, and Quit; without Help items there is no Help", async () => {
    const built = await buildApp();
    expect(shape(menuModel(built.app).slice(0, 1))).toEqual([
      {
        id: "app",
        text: "KoeCode",
        items: [
          ["settings", "Ajustes", "CmdOrCtrl+,"],
          ["quit", "Salir", "CmdOrCtrl+Q"],
        ],
      },
    ]);
    // Then Edit and Window (windowActions.test.tsx), and no Help.
    expect(menuModel(built.app).map((group) => group.id)).toEqual(["app", "edit", "window"]);
    const english = await buildApp({ language: "en" });
    expect(menuModel(english.app)[0]?.items.map((i) => i.text)).toEqual(["Settings", "Quit"]);
  });

  it("shows in Help the items the features registered, in their order, and runs them with the app", async () => {
    const ran: AppContext[] = [];
    const distribution = feature(
      "distribution",
      {
        helpMenu: [
          { id: "licenses", order: 20, title: "test_licenses" as TextKey, run: () => {} },
          {
            id: "about",
            order: 10,
            title: "test_about" as TextKey,
            shortcut: () => ({ accelerator: "F1", shortcut: { key: "f1", ctrl: false, meta: false, shift: false } }),
            run: (app) => void ran.push(app),
          },
          {
            id: "broken",
            order: 30,
            title: "test_section" as TextKey,
            run: () => {
              throw new Error("help exploded");
            },
          },
        ],
      },
    );
    const built = await buildApp({ features: [distribution] });
    const installed: MenuGroup[][] = [];
    await installMenu(built.app, { setAppMenu: async (groups) => void installed.push([...groups]) });
    expect(installed).toHaveLength(1);
    const help = installed[0]?.find((group) => group.id === "help") as MenuGroup;
    expect(shape([help])).toEqual([
      {
        id: "help",
        text: "Ayuda",
        items: [
          ["help.about", "Acerca de (prueba)", "F1"],
          ["help.licenses", "Licencias (prueba)", undefined],
          ["help.broken", "Sección (prueba)", undefined],
        ],
      },
    ]);
    help.items[0]?.run();
    expect(ran).toEqual([built.app.context]);
    help.items[2]?.run();
    expect(built.log).toEqual([{ event: "help_item_failed", fields: { item: "broken", error: "Error: help exploded" } }]);
  });

  it("Settings opens the Settings area, from the menu and with Ctrl+, in the window; the island goes back to the session", async () => {
    const m = await mount({ features: [sections()] });
    act(() => void m.app.context.navigate({ kind: "session", ref: OWN_MAIN }));
    const settings = menuModel(m.app)[0]?.items.find((item) => item.id === "settings");
    act(() => settings?.run());
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("settings");
    // The sidebar becomes the categories that have sections, in the Mac's order.
    expect(textsOf(m.container, "[data-settings-sidebar] [data-category]")).toEqual(["General", "Notificaciones", "Ayuda y acerca de"]);
    expect(m.container.querySelector(".koe-engine-group")).toBeNull();
    expect(all(m.container).sectionIds()).toEqual(["test.general-a", "test.general-b"]);

    fireEvent.click(m.getByRole("button", { name: "Ayuda y acerca de" }));
    expect(all(m.container).sectionIds()).toEqual(["test.help"]);
    expect(one(m.container, '[data-section-ctx="help"]').textContent).toBe("{}");

    fireEvent.click(m.getByRole("button", { name: "Volver a app main" }));
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("sessions");
    expect(one(m.container, "main.koe-session").dataset["ref"]).toBe(refKey(OWN_MAIN));

    fireEvent.keyDown(window, { key: ",", ctrlKey: true });
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("settings");
    // It comes back to the category it was on.
    expect(all(m.container).sectionIds()).toEqual(["test.help"]);
    act(() => m.app.navigation.showSessions());
    fireEvent.keyDown(window, { key: ",", metaKey: true });
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("settings");
    act(() => m.app.navigation.showSessions());
    fireEvent.keyDown(window, { key: "," });
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("sessions");
  });

  it("«Ajustes» at the foot of the sidebar is a full row with its gear, opens Settings and stays highlighted there", async () => {
    const m = await mount({ features: [sections()] });
    const footer = one(m.container, ".koe-sidebar-footer");
    const row = within(footer).getByRole("button", { name: "Ajustes" });
    expect(row.classList.contains("koe-sidebar-settings")).toBe(true);
    expect(row.querySelector("[data-icon='gearshape']")).not.toBeNull();
    expect(row.querySelector(".koe-sidebar-settings-text")?.textContent).toBe("Ajustes");
    expect(row.dataset["selected"]).toBeUndefined();
    // No loose icon buttons in the foot.
    expect(footer.querySelector(".koe-ui-icon-button")).toBeNull();
    fireEvent.click(row);
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("settings");
    // The foot stays in Settings, as the Mac's, with «Ajustes» highlighted.
    const shown = one(m.container, "[data-settings-sidebar] .koe-sidebar-footer .koe-sidebar-settings");
    expect(shown.dataset["selected"]).toBe("true");
    expect(shown.getAttribute("aria-current")).toBe("page");
    act(() => m.app.navigation.showSessions());
    expect(one(m.container, ".koe-sidebar-settings").dataset["selected"]).toBeUndefined();
  });

  it("Quit asks between «Salir» and «Salir y detener las sesiones» when the own engine can be stopped", async () => {
    const m = await mount();
    m.engines.own.host.handlers.set("engine.shutdown", () => new Map());
    const quit = menuModel(m.app)[0]?.items.find((item) => item.id === "quit");
    // The question is the shared Dialog, drawn in the overlay layer at the end of the document.
    const body = within(document.body);
    expect(body.queryByRole("alertdialog")).toBeNull();
    act(() => quit?.run());
    const dialog = body.getByRole("alertdialog", { name: "¿Salir de KoeCode?" });
    // «Salir y detener las sesiones» apart at the leading edge; Cancel left of «Salir», the default action.
    expect(textsOf(dialog, "button")).toEqual(["Salir y detener las sesiones", "Cancelar", "Salir"]);
    expect(one(dialog, ".koe-ui-dialog-primary").textContent).toBe("Salir");

    // Cancel: the app stays open.
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancelar" }));
    expect(body.queryByRole("alertdialog")).toBeNull();
    expect(m.exits.count).toBe(0);

    // «Salir»: the app closes and its engine is not asked anything.
    act(() => quit?.run());
    await act(async () => void fireEvent.click(within(body.getByRole("alertdialog")).getByRole("button", { name: "Salir" })));
    expect(m.exits.count).toBe(1);
    expect(m.engines.own.host.callsOf("engine.shutdown")).toHaveLength(0);

    // «Salir y detener las sesiones»: engine.shutdown, and the app closes when the engine has.
    act(() => quit?.run());
    await act(async () => void fireEvent.click(within(body.getByRole("alertdialog")).getByRole("button", { name: "Salir y detener las sesiones" })));
    await m.settle();
    expect(m.engines.own.host.callsOf("engine.shutdown")).toHaveLength(1);
    expect(m.exits.count).toBe(1);
    await act(async () => m.engines.own.link.drop());
    await m.settle();
    expect(m.exits.count).toBe(2);
  });

  it("Ctrl+Q in the window asks the same question as Quit, also when the menu's accelerator does not reach it", async () => {
    const m = await mount();
    m.engines.own.host.handlers.set("engine.shutdown", () => new Map());
    const body = within(document.body);
    fireEvent.keyDown(window, { key: "q", ctrlKey: true, shiftKey: true });
    fireEvent.keyDown(window, { key: "q" });
    expect(body.queryByRole("alertdialog")).toBeNull();
    // The window's chrome is the Mac's unless said: Quit is ⌘Q there (⌃Q is «Close session»).
    act(() => void fireEvent.keyDown(window, { key: "q", ctrlKey: true }));
    expect(body.queryByRole("alertdialog")).toBeNull();
    act(() => void fireEvent.keyDown(window, { key: "q", metaKey: true }));
    const dialog = body.getByRole("alertdialog", { name: "¿Salir de KoeCode?" });
    expect(textsOf(dialog, "button")).toEqual(["Salir y detener las sesiones", "Cancelar", "Salir"]);
    expect(within(dialog).getByRole("button", { name: "Salir y detener las sesiones" }).dataset["choice"]).toBe("quit_and_stop_sessions");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancelar" }));
    expect(m.exits.count).toBe(0);
  });

  it("the quit question takes the focus on «Salir», keeps it inside, quits with Enter and cancels with Escape", async () => {
    const m = await mount();
    m.engines.own.host.handlers.set("engine.shutdown", () => new Map());
    const quit = menuModel(m.app)[0]?.items.find((item) => item.id === "quit");
    const body = within(document.body);

    act(() => quit?.run());
    const dialog = body.getByRole("alertdialog");
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    const buttons = within(dialog).getAllByRole("button");
    const primary = within(dialog).getByRole("button", { name: "Salir" });
    // Initial focus: the default button.
    expect(document.activeElement).toBe(primary);
    // Tab from the last control comes back to the first, Shift+Tab from the first goes to the last.
    fireEvent.keyDown(document.activeElement!, { key: "Tab" });
    expect(document.activeElement).toBe(buttons[0]);
    fireEvent.keyDown(document.activeElement!, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(buttons[buttons.length - 1]);

    // Escape cancels.
    act(() => void fireEvent.keyDown(document.activeElement!, { key: "Escape" }));
    expect(body.queryByRole("alertdialog")).toBeNull();
    expect(m.exits.count).toBe(0);

    // Enter on the dialog (not on a button, which handles Enter itself) runs «Salir».
    act(() => quit?.run());
    const again = body.getByRole("alertdialog");
    again.focus();
    await act(async () => void fireEvent.keyDown(again, { key: "Enter" }));
    expect(m.exits.count).toBe(1);
    expect(m.engines.own.host.callsOf("engine.shutdown")).toHaveLength(0);
  });

  it("Quit just quits where the own engine cannot be stopped (macOS: the socket's role is cli)", async () => {
    const m = await mount({ engines: await twoEngines({ os: "macos" }) });
    const quit = menuModel(m.app)[0]?.items.find((item) => item.id === "quit");
    await act(async () => quit?.run());
    expect(m.queryByRole("alertdialog")).toBeNull();
    expect(m.exits.count).toBe(1);
    expect(m.engines.own.host.callsOf("engine.shutdown")).toHaveLength(0);
    expect(P_APP).toBeDefined();
  });
});

/** Small reader of the Settings sections painted. */
function all(container: Element): { sectionIds(): (string | undefined)[] } {
  return { sectionIds: () => [...container.querySelectorAll<HTMLElement>("section[data-section]")].map((s) => s.dataset["section"]) };
}
