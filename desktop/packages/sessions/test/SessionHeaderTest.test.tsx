/*
 * The session's header in the strip over the centre (the Mac's toolbar, SessionTitleBar.swift): the title, an island of
 * two parts pressed apart, «Project» and «Session ▾» (the session's part alone outside a project), each opening its own
 * actions: the project's («Nueva sesión» and its row's menu) and the session's (its row's own, «Cerrar sesión» with its
 * shortcut, asking first while the agent works); no list of other sessions. After it, one island pairing the view
 * button, which shows where it goes (the terminal from the chat, the chat from the terminal; back to Agent from another
 * main tab), and clear context. Texts in English and Spanish. Over the app's window with its doubles
 * of two engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type WindowChrome } from "../../shell/src/index";
import { type Mounted, P_APP, S_APP_2, S_LOOSE, SHARED, all, mount, twoEngines } from "../../shell/test/support";
import { projectSessionsTab, sessionsFeature } from "../src/index";

/** A project tab other than Agent to open (the Sesiones tab, which the app no longer registers). */
const withSessionsTab = { ...sessionsFeature, tabs: [...(sessionsFeature.tabs ?? []), projectSessionsTab] };

afterEach(cleanup);

const es = createTexts("es").t;
const en = createTexts("en").t;

const APP_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const APP_TESTS = sessionRef(OWN_ENGINE_ID, S_APP_2);
const LOOSE = sessionRef(OWN_ENGINE_ID, S_LOOSE);

const header = (m: Mounted): HTMLElement | null => m.container.querySelector(".koe-session-header");
const title = (m: Mounted): HTMLElement | null => m.container.querySelector('.koe-session-header [data-island="title"]');
const part = (m: Mounted, name: "project" | "session"): HTMLButtonElement | null => title(m)?.querySelector<HTMLButtonElement>(`[data-part="${name}"]`) ?? null;
const actions = (m: Mounted): string[] => all(m.container, ".koe-session-header-actions button").map((button) => button.dataset.action ?? "");
const view = (m: Mounted): HTMLButtonElement | null => action(m, "toggle-view");
let shown = ".koe-session-actions";
const menu = (): HTMLElement | null => document.body.querySelector<HTMLElement>(shown);
/** The open menu's items, by `data-session` (a session) or `data-action` (an action); `-` for a separator. */
const menuEntries = (): string[] =>
  all(menu() ?? document.createElement("div"), '[role^="menuitem"], [role="separator"]').map((item) =>
    item.getAttribute("role") === "separator" ? "-" : (item.dataset.session ?? item.dataset.action ?? ""),
  );
const menuItem = (key: string): HTMLElement | null => menu()?.querySelector<HTMLElement>(`[data-action="${key}"], [data-session="${key}"]`) ?? null;

async function openTitleMenu(m: Mounted): Promise<void> {
  shown = ".koe-session-actions";
  fireEvent.click(part(m, "session") as HTMLElement);
  await m.settle();
}

async function openProjectMenu(m: Mounted): Promise<void> {
  shown = ".koe-project-actions";
  fireEvent.click(part(m, "project") as HTMLElement);
  await m.settle();
}

async function chooseInMenu(m: Mounted, key: string): Promise<void> {
  fireEvent.click(menuItem(key) as HTMLElement);
  await m.settle();
}

const WINDOWS: WindowChrome = { os: "windows", effect: "none", buttons: { left: [], right: ["minimize", "maximize", "close"] } };
const action = (m: Mounted, name: string): HTMLButtonElement | null => m.container.querySelector(`.koe-session-header-actions [data-action="${name}"]`);

async function select(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

async function emit(m: Mounted, ...sessions: Session[]): Promise<void> {
  act(() => {
    for (const session of sessions) m.engines.own.link.current.emit(KoeWire.upsert(session));
  });
  await m.settle();
}

function appTests(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(S_APP_2, { name: "app tests", projectId: P_APP, sortOrder: 1, rev }), ...changes };
}

function appMain(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(SHARED, { name: "app main", projectId: P_APP, sortOrder: 0, rev }), ...changes };
}

const closeCalls = (m: Mounted): string[] => m.engines.own.host.callsOf(RpcMethods.SessionClose.name).map((call) => call.paramsOf(RpcMethods.SessionClose).sessionId);

describe("SessionHeaderTest", () => {
  it("has no header without a session", async () => {
    const m = await mount({ features: [sessionsFeature] });
    expect(header(m)).toBeNull();
    // The row has the screen's title instead (shell/test/screenTitle.test.tsx).
    expect(m.container.querySelector(".koe-screen-title")?.textContent).toBe("KoeCode");
  });

  it("titles a project's session with two parts, «Project › Session ▾», and a loose one with the session's part alone", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await select(m, APP_MAIN);
    expect(header(m)?.dataset.ref).toBe(refKey(APP_MAIN));
    // Two buttons in one island, «›» between them, each opening its own menu.
    expect(all(title(m) as HTMLElement, "button").map((button) => button.dataset.part)).toEqual(["project", "session"]);
    expect(part(m, "project")?.querySelector(".koe-session-title-project")?.textContent).toBe("koecode app");
    expect(title(m)?.querySelector(".koe-session-avatar .koe-badge-frame")).not.toBeNull();
    // A project image or symbol can have transparent areas. Only Koe needs a disc behind the artwork.
    expect(title(m)?.querySelector(".koe-session-avatar > svg > circle[fill]")).toBeNull();
    expect(part(m, "project")?.nextElementSibling?.classList.contains("koe-session-title-separator")).toBe(true);
    expect(part(m, "session")?.querySelector(".koe-session-title-name")?.textContent).toBe("app main");
    expect(part(m, "session")?.querySelector(".koe-session-title-chevron")).not.toBeNull();
    for (const name of ["project", "session"] as const) {
      expect(part(m, name)?.getAttribute("aria-haspopup")).toBe("menu");
      expect(part(m, name)?.getAttribute("aria-expanded")).toBe("false");
    }
    expect(part(m, "project")?.getAttribute("title")).toBe(es("project_actions"));
    expect(part(m, "session")?.getAttribute("title")).toBe(es("session_actions"));

    await select(m, LOOSE);
    expect(part(m, "project")).toBeNull();
    expect(title(m)?.querySelector(".koe-session-title-separator")).toBeNull();
    expect(part(m, "session")?.textContent).toBe("scratch");
  });

  it("puts Koe's fox before its name, and no fox on another session", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await emit(m, { ...KoeWireFixtures.session(S_LOOSE, { name: "Koe", rev: 50 }), role: "orchestrator", isOrchestrator: true });
    await select(m, LOOSE);
    // Not kept still: it lives as in the Mac's toolbar title (SharedSessionTitleView's KoePixelView).
    const fox = title(m)!.querySelector<SVGElement>("svg.koe-session-title-fox:not([data-still])")!;
    expect(fox.getAttribute("width")).toBe("16");
    const ring = title(m)!.querySelector(".koe-session-avatar > svg")!;
    const stroke = Number(ring.getAttribute("stroke-width"));
    const diameter = 2 * Number(ring.querySelector("[pathLength]")!.getAttribute("r")) + stroke;
    expect(diameter).toBeCloseTo(16 * 38 / 24);
    expect(stroke).toBeCloseTo(diameter * 2 / 38);
    expect(Number(ring.querySelector("[fill]")!.getAttribute("r")) * 2).toBeCloseTo(diameter * 31 / 38);
    expect(title(m)?.textContent).toBe("Koe");
    // Koe has no project: one part, its own.
    expect(all(title(m) as HTMLElement, "button").map((button) => button.dataset.part)).toEqual(["session"]);

    await select(m, APP_MAIN);
    expect(title(m)?.querySelector(".koe-session-title-fox")).toBeNull();
  });

  it("the session's part opens the session's actions, as its row's menu, with the shortcut of «Cerrar sesión»", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await select(m, APP_MAIN);
    await openTitleMenu(m);
    // The part whose menu is open is marked; the other is not.
    expect(part(m, "session")?.getAttribute("aria-expanded")).toBe("true");
    expect(part(m, "project")?.getAttribute("aria-expanded")).toBe("false");
    expect(menu()?.classList.contains("koe-island-menu")).toBe(true);
    // No other session running: only the actions, its row's own («Llévala tú, Koe»; «Hecho», as it awaits a reply), «Limpiar contexto»
    // and «Eliminar» after a separator.
    expect(menuEntries()).toEqual(["koe-give", "dismiss", "duplicate", "close", "-", "clear", "delete"]);
    expect(menuItem("close")?.textContent).toContain(es("close_session"));
    // On macOS the Window menu's ⌃Q.
    expect(menuItem("close")?.querySelector(".koe-ui-menu-shortcut")?.textContent).toBe("⌃Q");
    expect(menuItem("duplicate")?.querySelector(".koe-ui-menu-shortcut")).toBeNull();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    await m.settle();

    // Another session of the project running: still only actions, no list of sessions to go to (the sidebar's).
    await emit(m, appTests(2, { status: "running" }));
    await select(m, APP_TESTS);
    await openTitleMenu(m);
    expect(menuEntries()).toEqual(["koe-give", "duplicate", "close", "-", "clear", "delete"]);
  });

  it("on Windows and Linux the shortcut of «Cerrar sesión» is Ctrl+Shift+W, in the app's language", async () => {
    const m = await mount({ features: [sessionsFeature], windowChrome: WINDOWS });
    await select(m, APP_MAIN);
    await openTitleMenu(m);
    expect(menuItem("close")?.querySelector(".koe-ui-menu-shortcut")?.textContent).toBe("Ctrl+Mayús+W");
    cleanup();

    const english = await mount({ features: [sessionsFeature], windowChrome: WINDOWS, language: "en" });
    await select(english, APP_MAIN);
    await openTitleMenu(english);
    expect(menuItem("close")?.querySelector(".koe-ui-menu-shortcut")?.textContent).toBe("Ctrl+Shift+W");
  });

  it("the project's part opens the project's actions: «Nueva sesión» in it, then its row's menu; no sessions to go to", async () => {
    const e = await twoEngines();
    e.own.host.projects = [{ ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), mainSessionId: SHARED, rootDirectory: "/Users/dev/app main" }];
    e.own.store.reload();
    const m = await mount({ features: [sessionsFeature], engines: e });
    await m.settle();
    await select(m, APP_MAIN);
    await emit(m, appTests(2, { status: "running" }));
    await openProjectMenu(m);
    expect(part(m, "project")?.getAttribute("aria-expanded")).toBe("true");
    expect(part(m, "session")?.getAttribute("aria-expanded")).toBe("false");
    expect(menu()?.classList.contains("koe-island-menu")).toBe(true);
    expect(menu()?.dataset.projectId).toBe(P_APP);
    // The sidebar row's own entries after «Nueva sesión» (its colour submenu has no action of its own).
    expect(menuEntries().filter((entry) => entry !== "")).toEqual(["new-session", "-", "rename", "icon", "agent", "-", "open-folder", "-", "delete"]);
    expect(menuItem(SHARED)).toBeNull();
    expect(menuItem(S_APP_2)).toBeNull();
    await chooseInMenu(m, "new-session");
    expect(part(m, "project")?.getAttribute("aria-expanded")).toBe("false");
    expect(document.body.querySelector(".koe-new-session")).not.toBeNull();
    expect(document.body.querySelector(".koe-new-session")?.textContent).toContain(es("new_session_in_project", "koecode app"));
  });

  it("closes from the title's menu, asking first while the agent works, as the row's menu does", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await select(m, APP_MAIN);
    await emit(m, appMain(5, { activity: "working" }));
    await openTitleMenu(m);
    await chooseInMenu(m, "close");
    expect(document.body.querySelector(".koe-confirm")).not.toBeNull();
    expect(closeCalls(m)).toEqual([]);
    fireEvent.click(document.body.querySelector(".koe-confirm .koe-ui-dialog-primary") as HTMLElement);
    await m.settle();
    expect(closeCalls(m)).toEqual([SHARED]);
  });

  it("closes an idle session at once from the menu, and clears its context from the button beside the view", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await select(m, APP_MAIN);
    fireEvent.click(action(m, "clear-context") as HTMLElement);
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.SessionClear.name).map((call) => call.paramsOf(RpcMethods.SessionClear).sessionId)).toEqual([SHARED]);
    await openTitleMenu(m);
    await chooseInMenu(m, "clear");
    expect(m.engines.own.host.callsOf(RpcMethods.SessionClear.name)).toHaveLength(2);
    await openTitleMenu(m);
    await chooseInMenu(m, "close");
    expect(document.body.querySelector(".koe-confirm")).toBeNull();
    expect(closeCalls(m)).toEqual([SHARED]);
  });

  it("after the title, with the agent's panel focused, the view button and clear context in the island's capsule with a line between them; no close button, no «…»", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await select(m, APP_MAIN);
    expect(header(m)?.dataset.focusTab).toBe("agent");
    expect(actions(m)).toEqual(["toggle-view", "clear-context"]);
    const pair = m.container.querySelector('.koe-session-header [data-island="capsule"]');
    expect(pair?.getAttribute("role")).toBe("group");
    expect(all(pair as HTMLElement, "button, .koe-session-pair-separator, .koe-session-capsule-mark").map((child) => child.dataset.action ?? child.className)).toEqual([
      "toggle-view",
      "koe-session-pair-separator",
      "clear-context",
    ]);
    // No agent terminal contributed here: the chat is shown, and the button points at the terminal, disabled.
    expect(view(m)?.dataset.view).toBe("terminal");
    expect(view(m)?.querySelector('[data-icon="koe.prompt"]')).not.toBeNull();
    expect(view(m)?.getAttribute("title")).toBe(es("view_terminal"));
    expect(view(m)?.getAttribute("aria-label")).toBe(es("view_terminal"));
    expect(view(m)?.disabled).toBe(true);
    expect(action(m, "clear-context")?.getAttribute("title")).toBe(es("clear_context"));
    expect(action(m, "clear-context")?.disabled).toBe(false);
    // Working: it cannot take a message, so no clearing.
    await emit(m, appMain(5, { activity: "working" }));
    expect(action(m, "clear-context")?.disabled).toBe(true);
  });

  it("the Window menu's «Close session» does what the title's menu does, confirmation included, whatever the main tab", async () => {
    const m = await mount({ features: [withSessionsTab] });
    await select(m, APP_MAIN);
    fireEvent.click(m.container.querySelector('.koe-session-rail [data-tab="sessions"]') as HTMLElement);
    await m.settle();
    expect(header(m)?.dataset.focusTab).toBe("sessions");
    await emit(m, appMain(5, { activity: "working" }));
    act(() => void m.app.windowActions.run("close_session"));
    await m.settle();
    expect(document.body.querySelector(".koe-confirm")).not.toBeNull();
    expect(closeCalls(m)).toEqual([]);
    fireEvent.click(document.body.querySelector(".koe-confirm .koe-ui-dialog-primary") as HTMLElement);
    await m.settle();
    expect(closeCalls(m)).toEqual([SHARED]);
  });

  it("the title, the view and clear context are islands together in the row's centre, and no other button is in the header", async () => {
    const m = await mount({ features: [sessionsFeature], windowChrome: WINDOWS });
    await select(m, APP_MAIN);
    const islands = all(m.container, ".koe-session-header .koe-session-islands [data-island]").map((island) => island.dataset.island);
    expect(islands).toEqual(["title", "capsule"]);
    // Every button of the header is in an island: nothing to the right of them (the window's own buttons are the frame's).
    const loose = all(m.container, ".koe-session-header button").filter((button) => button.closest("[data-island]") === null);
    expect(loose).toEqual([]);
    expect(header(m)?.querySelector('[data-action="close-session"], [data-action="session-actions"], [data-action="koe-footprint"]')).toBeNull();
  });

  it("with another tab focused alone, the agent's buttons leave the island: a view of the project's data has no capsule", async () => {
    const m = await mount({ features: [withSessionsTab] });
    await select(m, APP_MAIN);
    fireEvent.click(m.container.querySelector('.koe-session-rail [data-tab="sessions"]') as HTMLElement);
    await m.settle();
    expect(header(m)?.dataset.focusTab).toBe("sessions");
    expect(actions(m)).toEqual([]);
    expect(m.container.querySelector('.koe-session-header [data-island="capsule"]')).toBeNull();
    // Back to the agent by its rail tab: its buttons come back.
    fireEvent.click(m.container.querySelector('.koe-session-rail [data-tab="agent"]') as HTMLElement);
    await m.settle();
    expect(header(m)?.dataset.focusTab).toBe("agent");
    expect(actions(m)).toEqual(["toggle-view", "clear-context"]);
  });

  it("says its names in English too", async () => {
    const m = await mount({ features: [sessionsFeature], language: "en" });
    await select(m, APP_MAIN);
    expect(action(m, "clear-context")?.getAttribute("title")).toBe(en("clear_context"));
    expect(view(m)?.getAttribute("title")).toBe(en("view_terminal"));
    expect(en("view_terminal")).not.toBe(es("view_terminal"));
    expect(part(m, "project")?.getAttribute("title")).toBe(en("project_actions"));
    expect(part(m, "session")?.getAttribute("title")).toBe(en("session_actions"));
    expect(en("session_actions")).not.toBe(es("session_actions"));
    await openTitleMenu(m);
    expect(menuItem("close")?.textContent).toContain(en("close_session"));
  });

  it("a session whose agent has no terminal (Codex, an ACP agent) has Terminal disabled, saying why in Spanish and English; Claude Code does not", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await select(m, APP_TESTS);
    await emit(m, appTests(2, { provider: "codex", providerCapabilities: ["resume"] }));
    expect(view(m)?.disabled).toBe(true);
    expect(view(m)?.hasAttribute("data-chat-only")).toBe(true);
    expect(view(m)?.title).toBe(es("chat_only_help"));

    await emit(m, appTests(3, { provider: "acp", agent: "fake-acp", providerCapabilities: ["resume"] }));
    expect(view(m)?.hasAttribute("data-chat-only")).toBe(true);
    await emit(m, appTests(4, { provider: "claude_code", providerCapabilities: ["pty_terminal", "agent_terminal", "resume"] }));
    expect(view(m)?.hasAttribute("data-chat-only")).toBe(false);
    expect(view(m)?.title).toBe(es("view_terminal"));
    cleanup();

    const english = await mount({ features: [sessionsFeature], language: "en" });
    await select(english, APP_TESTS);
    await emit(english, appTests(2, { provider: "codex", providerCapabilities: ["resume"] }));
    expect(view(english)?.title).toBe(en("chat_only_help"));
    expect(en("chat_only_help")).not.toBe(es("chat_only_help"));
  });

  it("a chat-only Terminal follows the engine's agent_terminal signal", async () => {
    const m = await mount({ features: [sessionsFeature], engines: await twoEngines() });
    await select(m, APP_TESTS);
    const chatOnly = (): boolean => view(m)?.hasAttribute("data-chat-only") === true;
    // OpenCode with its pty but no agent terminal announced: chat only.
    await emit(m, appTests(2, { provider: "opencode", providerCapabilities: ["pty_terminal", "resume"] }));
    expect(chatOnly()).toBe(true);
    // With agent_terminal it has its terminal.
    await emit(m, appTests(3, { provider: "opencode", providerCapabilities: ["pty_terminal", "agent_terminal", "resume"] }));
    expect(chatOnly()).toBe(false);
    await emit(m, appTests(4, { provider: "codex", providerCapabilities: ["ask_user_question", "permission_mode_switch"] }));
    expect(chatOnly()).toBe(true);
  });
});
