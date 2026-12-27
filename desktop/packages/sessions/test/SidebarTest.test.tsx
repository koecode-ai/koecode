/*
 * The session list of the sidebar with two engines: this package's
 * `sidebar.engineGroupBody` and `sidebar.sessionRow` over the app's window and its fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, isRunning, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, resultFields, settle } from "@koe/testing";
import { type Language, createTexts } from "@koe/texts";
import { RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { MemoryByteFiles } from "../../shell/src/index";
import { type Mounted, P_APP, P_REMOTE, P_WEB, REMOTE, SHARED, type TwoEngines, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { sessionsFeature } from "../src/index";
import { sessionStatus } from "../src/sessionStatus";
import { MIDDLE_TAIL, MiddleTruncated, aggregateStatus, sessionFolder } from "../src/sidebar/SessionSidebar";
import { permission, question, session } from "./fixtures";

const stops: (() => void)[] = [];
afterEach(() => {
  for (const stop of stops.splice(0)) stop();
  cleanup();
});

const texts = (language: Language) => createTexts(language).t;
const es = texts("es");

const KOE = "0c0c0c0c-0000-4000-8000-000000000000";
const A_MAIN = "a0000000-0000-4000-8000-000000000001";
const A_TESTS = "a0000000-0000-4000-8000-000000000002";
const A_DOCS = "a0000000-0000-4000-8000-000000000003";
const W_MAIN = "b0000000-0000-4000-8000-000000000001";
const LOOSE = "c0000000-0000-4000-8000-000000000001";
const ORPHAN = "c0000000-0000-4000-8000-000000000002";
const R_TWO = "d0000000-0000-4000-8000-000000000001";
const P_EMPTY = "44444444-4444-4444-8444-444444444444";

/** Both engines read their lists again from their hosts, to the end. */
async function reload(e: TwoEngines): Promise<void> {
  e.client.store(OWN_ENGINE_ID)?.reload();
  e.client.store(REMOTE)?.reload();
  await settle();
}

const koe = (o: { projectId?: string } = {}): Session => ({ ...KoeWireFixtures.session(KOE, { name: "Koe", sortOrder: -1, ...o }), role: "orchestrator", isOrchestrator: true });

/**
 * The own engine: «koecode app» (its main session `A_MAIN` by `main_session_id`) with three sessions and
 * «web» with one, listed out of order; one session outside any project and one of a project not known; Koe.
 * The remote one: «backend» with two sessions, one of them with the id of a session of the own engine.
 */
async function engines(): Promise<TwoEngines> {
  const e = await twoEngines();
  e.own.host.projects = [
    { ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), mainSessionId: A_MAIN },
    // The default folder: its badge is the monogram.
    { ...KoeWireFixtures.project(P_WEB, { name: "web", color: "#3366FF" }), icon: "folder.fill" },
  ];
  e.own.host.sessions = [
    KoeWireFixtures.session(LOOSE, { name: "scratch", sortOrder: 5 }),
    KoeWireFixtures.session(A_DOCS, { name: "app docs", projectId: P_APP, sortOrder: 4 }),
    koe(),
    KoeWireFixtures.session(W_MAIN, { name: "web main", projectId: P_WEB, sortOrder: 3 }),
    KoeWireFixtures.session(A_TESTS, { name: "app tests", projectId: P_APP, sortOrder: 1, status: "stopped" }),
    KoeWireFixtures.session(A_MAIN, { name: "app main", projectId: P_APP, sortOrder: 2 }),
    KoeWireFixtures.session(ORPHAN, { name: "orphan", projectId: "99999999-9999-4999-8999-999999999999", sortOrder: 6 }),
  ];
  e.remote.host.sessions = [
    KoeWireFixtures.session(R_TWO, { name: "remote worker", projectId: P_REMOTE, sortOrder: 2 }),
    KoeWireFixtures.session(SHARED, { name: "remote api", projectId: P_REMOTE, sortOrder: 1 }),
  ];
  await reload(e);
  return e;
}

const withSessions = (o: { engines?: TwoEngines; language?: Language; imageCache?: MemoryByteFiles } = {}) =>
  mount({ features: [sessionsFeature], ...o });

const group = (m: Mounted, engineId: string): HTMLElement => one(m.container, `.koe-engine-group[data-engine-id="${engineId}"]`);
const row = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-session-row[data-ref="${refKey(ref)}"]`);
/** Session `id` of the own engine as the app holds it. */
const e2eSession = (m: Mounted, id: string): Session => {
  const found = m.app.client.state.value.engines.find((engine) => engine.engineId === OWN_ENGINE_ID)?.state.sessions.get(id);
  if (found === undefined) throw new Error(`no session ${id}`);
  return found;
};
const own = (id: string): SessionRef => sessionRef(OWN_ENGINE_ID, id);
const remote = (id: string): SessionRef => sessionRef(REMOTE, id);

describe("the sidebar's three lists", () => {
  const selector = (m: Mounted): HTMLElement => within(m.container).getByRole("radiogroup", { name: es("session_list_view_picker") });
  const segment = (m: Mounted, name: string): HTMLElement => within(selector(m)).getByRole("radio", { name });
  const choose = async (m: Mounted, name: string) => {
    act(() => fireEvent.click(segment(m, name)));
    await m.settle();
  };

  it("has «Sesiones», the three-segment selector on projects and «+» in its header, and nothing between it and the list", async () => {
    const m = await withSessions({ engines: await engines() });
    const header = one(m.container, ".koe-sidebar-header");
    expect(one(header, ".koe-sidebar-title").textContent).toBe("Sesiones");
    expect(header.contains(selector(m))).toBe(true);
    const segments = within(selector(m)).getAllByRole("radio");
    expect(segments.map((s) => s.getAttribute("title"))).toEqual(["Proyectos", "Activas", "Lo que te espera"]);
    expect(segments.map((s) => s.getAttribute("aria-checked"))).toEqual(["true", "false", "false"]);
    // The selected one wears the filled symbol.
    expect(segments.map((s) => one(s, ".koe-icon").dataset["icon"])).toEqual(["folder.fill", "bolt", "tray"]);
    expect(within(header).getByRole("button", { name: es("new_session") })).toBeDefined();
    // «Lo que te espera» is not stacked over the list.
    expect(m.container.querySelector(".koe-waiting")).toBeNull();
    expect(one(m.container, ".koe-sidebar-groups").dataset["list"]).toBe("projects");
  });

  it("shows only the running sessions in the active list, the main session first, then the loose ones", async () => {
    const e = await engines();
    const m = await withSessions({ engines: e });
    await choose(m, "Activas");
    expect(segment(m, "Activas").getAttribute("aria-checked")).toBe("true");
    const ownGroup = group(m, OWN_ENGINE_ID);
    // koecode app: its main session's row (with the stopped «app tests» in its chevron), then «app docs»; web has no
    // main session: a header with its name; then the loose ones.
    expect(textsOf(ownGroup, ".koe-session-name")).toEqual(["app main", "app docs", "web main", "orphan", "scratch"]);
    expect(textsOf(ownGroup, ".koe-active-project-header .koe-session-group-name")).toEqual(["web"]);
    const inactive = within(row(m, own(A_MAIN))).getByRole("button", { name: es("open_inactive_session") });
    act(() => fireEvent.click(inactive));
    const item = within(document.body).getByRole("menuitem", { name: "app tests" });
    act(() => fireEvent.click(item));
    expect(m.app.navigation.state.value.selected).toEqual(own(A_TESTS));

    // Nothing runs here but on the other engine: this group says nothing.
    e.own.host.sessions = e.own.host.sessions.map((s) => ({ ...s, status: "stopped" as const }));
    await reload(e);
    expect(all(m.container, ".koe-empty")).toHaveLength(0);
    // Nothing runs anywhere: «Sin sesiones activas», once, under every engine's header.
    e.remote.host.sessions = e.remote.host.sessions.map((s) => ({ ...s, status: "stopped" as const }));
    await reload(e);
    expect(all(m.container, ".koe-engine-group .koe-empty")).toHaveLength(0);
    expect(textsOf(m.container, ".koe-sidebar-groups > .koe-empty")).toEqual([es("no_active_sessions")]);
  });

  it("shows «Lo que te espera» only in its own list", async () => {
    const m = await withSessions({ engines: await engines() });
    await choose(m, "Lo que te espera");
    expect(m.container.querySelector(".koe-engine-group")).toBeNull();
    expect(one(m.container, ".koe-waiting").getAttribute("aria-label")).toBe(es("waiting_list"));
    expect(m.app.navigation.state.value.sidebarList).toBe("inbox");
    await choose(m, "Proyectos");
    expect(m.container.querySelector(".koe-waiting")).toBeNull();
    expect(m.container.querySelector(".koe-engine-group")).not.toBeNull();
  });
});

const projectRow = (m: Mounted, engineId: string, projectId: string): HTMLElement => one(group(m, engineId), `.koe-project-row[data-project-id="${projectId}"]`);
/** Goes into project `projectId` of `engineId` by clicking its row. */
async function enter(m: Mounted, engineId: string, projectId: string): Promise<void> {
  act(() => fireEvent.click(projectRow(m, engineId, projectId)));
  await m.settle();
}
const back = async (m: Mounted) => {
  act(() => fireEvent.click(one(m.container, '[data-action="leave-project"]')));
  await m.settle();
};

describe("the projects list", () => {
  it("lists every project as one row in the engine's order, with «N sesiones» and a chevron, then the loose sessions; no headers and not Koe", async () => {
    const e = await engines();
    e.own.host.projects = [...e.own.host.projects, KoeWireFixtures.project(P_EMPTY, { name: "empty" })];
    await reload(e);
    const m = await withSessions({ engines: e });
    const ownGroup = group(m, OWN_ENGINE_ID);
    expect(textsOf(ownGroup, ".koe-project-row-name")).toEqual(["koecode app", "web", "empty"]);
    expect(textsOf(ownGroup, ".koe-project-count")).toEqual(["3 sesiones", "1 sesión", "0 sesiones"]);
    for (const r of all(ownGroup, ".koe-project-row")) expect(one(r, '.koe-project-chevron[data-icon="chevron.right"]')).toBeDefined();
    // No project headers and no session rows under the projects: only the loose ones, the one of a project not known first.
    expect(ownGroup.querySelector(".koe-session-group-title")).toBeNull();
    expect(textsOf(ownGroup, ".koe-session-name")).toEqual(["orphan", "scratch"]);
    expect(projectRow(m, OWN_ENGINE_ID, P_APP).compareDocumentPosition(row(m, own(LOOSE))) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(textsOf(group(m, REMOTE), ".koe-project-row-name")).toEqual(["backend"]);
    expect(m.container.querySelector(`[data-ref="${refKey(own(KOE))}"]`)).toBeNull();
    // This computer's Koe is nowhere in its list: it is at the sidebar's foot.
    expect(ownGroup.textContent).not.toContain("Koe");
    // In English too.
    cleanup();
    const en = await withSessions({ engines: e, language: "en" });
    expect(textsOf(group(en, OWN_ENGINE_ID), ".koe-project-count")).toEqual(["3 sessions", "1 session", "0 sessions"]);
  });

  it("the anchor of a row's menu draws nothing and takes no place: the chevron and the dot keep to the edge, with or without a menu", async () => {
    // The harness measures it (`column right` in scripts/measure.ts); here the anchor's rule, which a test can read.
    const css = readFileSync(resolve(import.meta.dirname, "../src/sidebar/sidebar.css"), "utf8");
    const rule = /\.koe-project-row \.koe-project-menu, \.koe-session-row \.koe-session-menu-frame\s*\{([^}]*)\}/.exec(css)?.[1] ?? "";
    expect(rule).toMatch(/position:\s*absolute\s*;/);
    expect(rule).toMatch(/inset-inline-end:\s*0\s*;/);
    const accessory = /\.koe-project-row > \.koe-ui-list-row-accessory, \.koe-session-row > \.koe-ui-list-row-accessory\s*\{([^}]*)\}/.exec(css)?.[1] ?? "";
    expect(accessory).toMatch(/position:\s*relative\s*;/);
  });

  it("draws the picture, the non-default symbol in its colour, or the monogram on its colour, at 24 px", async () => {
    const hash = "c".repeat(64);
    const e = await engines();
    e.own.host.projects = [
      ...e.own.host.projects.map((p) => (p.id === P_APP ? { ...p, image: { hash, bytes: 3 } } : p)),
      { ...KoeWireFixtures.project(P_EMPTY, { name: "tools", color: "orange" }), icon: "terminal.fill" },
    ];
    e.own.host.handlers.set(RpcMethods.ProjectImage.name, () =>
      resultFields(RpcMethods.ProjectImage, { image: { hash, bytes: 3 }, data: new TextEncoder().encode("png") }),
    );
    await reload(e);
    const cache = new MemoryByteFiles();
    const m = await withSessions({ engines: e, imageCache: cache });
    await m.settle();
    await m.settle();
    expect(e.own.host.callsOf(RpcMethods.ProjectImage)).toHaveLength(1);
    expect(cache.files.has(`project-images/${hash}.png`)).toBe(true);
    const picture = one(projectRow(m, OWN_ENGINE_ID, P_APP), "img.koe-badge");
    expect(picture.getAttribute("src")).toBe("data:image/png;base64,cG5n");
    expect(picture.style.width).toBe("24px");
    expect(one(projectRow(m, OWN_ENGINE_ID, P_WEB), ".koe-badge-monogram").textContent).toBe("W");
    expect(one(projectRow(m, OWN_ENGINE_ID, P_EMPTY), ".koe-badge-symbol").dataset["symbol"]).toBe("terminal.fill");
    // Inside the project its main session wears the picture too; the other sessions no icon.
    await enter(m, OWN_ENGINE_ID, P_APP);
    expect(one(row(m, own(A_MAIN)), "img.koe-badge").getAttribute("src")).toBe("data:image/png;base64,cG5n");
    expect(row(m, own(A_TESTS)).querySelector(".koe-badge")).toBeNull();
    expect(e.own.host.callsOf(RpcMethods.ProjectImage)).toHaveLength(1);
  });

  it("gives a project the most urgent colour of its running sessions, and no dot when none runs", async () => {
    const e = await engines();
    e.own.host.projects = [...e.own.host.projects, KoeWireFixtures.project(P_EMPTY, { name: "empty" })];
    e.own.host.sessions = e.own.host.sessions.map((s) =>
      s.id === A_MAIN ? { ...s, activity: "working" as const } : s.id === A_DOCS ? { ...s, activity: "waiting_permission" as const, pendingPermission: permission() } : s.id === W_MAIN ? { ...s, status: "stopped" as const } : s,
    );
    await reload(e);
    const m = await withSessions({ engines: e });
    expect(one(projectRow(m, OWN_ENGINE_ID, P_APP), ".koe-project-dot").dataset["color"]).toBe("orange");
    expect(projectRow(m, OWN_ENGINE_ID, P_WEB).querySelector(".koe-project-dot")).toBeNull();
    expect(projectRow(m, OWN_ENGINE_ID, P_EMPTY).querySelector(".koe-project-dot")).toBeNull();
  });

  it("aggregates by the Mac's order: orange > purple > blue > green, only running sessions", () => {
    const of = (...states: Session[]) => aggregateStatus(states);
    const working = session("f0000000-0000-4000-8000-000000000001", { activity: "working", turnOrigin: "user" });
    const asking = session("f0000000-0000-4000-8000-000000000002", { activity: "waiting_permission", pending: permission() });
    const compacting = session("f0000000-0000-4000-8000-000000000003", { activity: "compacting" });
    const ready = session("f0000000-0000-4000-8000-000000000004", {});
    const stopped = session("f0000000-0000-4000-8000-000000000005", { status: "stopped" });
    expect(of(working, asking)).toBe("orange");
    expect(of(ready, compacting, working)).toBe("purple");
    expect(of(ready, working)).toBe("blue");
    expect(of(ready, stopped)).toBe("green");
    expect(of(stopped)).toBeUndefined();
    expect(of()).toBeUndefined();
  });

  it("shows a loose session's folder with «~», grey while stopped and in its colour while running", async () => {
    const e = await engines();
    e.own.host.sessions = e.own.host.sessions.map((s) =>
      s.id === LOOSE ? { ...s, path: "~/Code/scratch", fullPath: "/home/sam/Code/scratch", status: "stopped" as const } : s.id === ORPHAN ? { ...s, path: "~/orphan", fullPath: "/home/sam/orphan", activity: "working" as const } : s,
    );
    await reload(e);
    const m = await withSessions({ engines: e });
    const line = one(row(m, own(LOOSE)), ".koe-ui-list-row-subtitle .koe-session-folder");
    expect(line.textContent).toBe("~/Code/scratch");
    expect(line.title).toBe("~/Code/scratch");
    expect(one(row(m, own(LOOSE)), ".koe-session-dot").dataset["color"]).toBe("gray");
    expect(one(row(m, own(ORPHAN)), ".koe-session-dot").dataset["color"]).toBe("blue");
    // A path relative to the project's root is shown whole.
    expect(sessionFolder({ ...session("f0000000-0000-4000-8000-000000000006", {}), path: "docs", fullPath: "/home/sam/app/docs" })).toBe("/home/sam/app/docs");
  });

  it("says «Sin sesiones» once, under the groups, when no engine lists a project nor a session (Koe is at the foot)", async () => {
    const e = await engines();
    e.own.host.projects = [];
    e.own.host.sessions = [koe()];
    await reload(e);
    const m = await withSessions({ engines: e });
    // The other engine still lists its own: no empty text, not even in the empty group.
    expect(all(m.container, ".koe-empty")).toHaveLength(0);
    e.remote.host.projects = [];
    e.remote.host.sessions = [];
    await reload(e);
    expect(all(m.container, ".koe-engine-group .koe-empty")).toHaveLength(0);
    expect(textsOf(m.container, ".koe-sidebar-groups > .koe-empty")).toEqual([es("no_sessions")]);
  });
});

describe("inside a project", () => {
  it("goes in by click without starting anything: «‹ Proyectos», no selector, «+», the main session first and apart", async () => {
    const e = await engines();
    const m = await withSessions({ engines: e });
    await enter(m, OWN_ENGINE_ID, P_APP);
    expect(m.app.navigation.state.value.openProject).toEqual({ engineId: OWN_ENGINE_ID, projectId: P_APP });
    const header = one(m.container, ".koe-sidebar-header");
    expect(one(header, '[data-action="leave-project"]').textContent).toBe(es("projects"));
    expect(within(header).queryByRole("radiogroup")).toBeNull();
    expect(within(header).getByRole("button", { name: es("new_session") })).toBeDefined();
    expect(one(m.container, ".koe-sidebar-groups").dataset["list"]).toBe("project");
    // Only this project, with no engine header (two engines): its main session apart, then the rest by `sort_order`.
    expect(m.container.querySelector(".koe-engine-header")).toBeNull();
    expect(textsOf(one(m.container, ".koe-project-main"), ".koe-session-name")).toEqual(["app main"]);
    expect(textsOf(m.container, ".koe-sidebar-groups .koe-session-name")).toEqual(["app main", "app tests", "app docs"]);
    expect(m.container.querySelector(".koe-project-row")).toBeNull();
    expect(e.own.host.callsOf(RpcMethods.SessionStart)).toHaveLength(0);
    expect(m.app.navigation.state.value.selected).toBeNull();
  });

  it("goes in with Enter on the focused row and back to the projects at the same scroll position", async () => {
    const m = await withSessions({ engines: await engines() });
    const list = one(m.container, ".koe-sidebar-groups");
    let top = 0;
    Object.defineProperty(list, "scrollTop", { configurable: true, get: () => top, set: (value: number) => void (top = value) });
    top = 120;
    fireEvent.scroll(list);
    const web = projectRow(m, OWN_ENGINE_ID, P_WEB);
    web.focus();
    act(() => fireEvent.keyDown(web, { key: "Enter" }));
    await m.settle();
    expect(m.app.navigation.state.value.openProject).toEqual({ engineId: OWN_ENGINE_ID, projectId: P_WEB });
    expect(top).toBe(0);
    expect(textsOf(m.container, ".koe-sidebar-groups .koe-session-name")).toEqual(["web main"]);
    await back(m);
    expect(m.app.navigation.state.value.openProject).toBeNull();
    expect(one(m.container, ".koe-sidebar-header .koe-sidebar-title").textContent).toBe("Sesiones");
    expect(top).toBe(120);
    expect(textsOf(group(m, OWN_ENGINE_ID), ".koe-project-row-name")).toEqual(["koecode app", "web"]);
  });

  it("returns to the projects when the open project is deleted", async () => {
    const e = await engines();
    const m = await withSessions({ engines: e });
    await enter(m, OWN_ENGINE_ID, P_WEB);
    e.own.host.projects = e.own.host.projects.filter((p) => p.id !== P_WEB);
    await reload(e);
    await m.settle();
    expect(m.app.navigation.state.value.openProject).toBeNull();
    expect(one(m.container, ".koe-sidebar-groups").dataset["list"]).toBe("projects");
  });

  it("a project another client or Koe creates arrives with its main session, stopped, and shows it inside without reloading", async () => {
    const e = await engines();
    const m = await withSessions({ engines: e });
    const lists = e.own.host.callsOf(RpcMethods.SessionList).length + e.own.host.callsOf(RpcMethods.ProjectList).length;
    const project = "a0000000-0000-4000-8000-0000000000e1";
    const main = "a0000000-0000-4000-8000-0000000000e2";
    // What the engine sends for `project.create` or Koe's `create_project`: the main session, then the project.
    await act(async () => {
      e.own.link.current.emit(KoeWire.upsert(KoeWireFixtures.session(main, { name: "Ejemplo", projectId: project, status: "stopped" })));
      e.own.link.current.emit(KoeWire.event({ type: "project.upsert", project: { ...KoeWireFixtures.project(project, { name: "Ejemplo" }), mainSessionId: main } }));
    });
    await m.settle();
    await enter(m, OWN_ENGINE_ID, project);
    expect(textsOf(one(m.container, ".koe-project-main"), ".koe-session-name")).toEqual(["Ejemplo"]);
    expect(one(row(m, own(main)), ".koe-session-dot").dataset["color"]).toBe("gray");
    expect(m.container.querySelector(".koe-sidebar-groups .koe-empty")).toBeNull();
    expect(e.own.host.callsOf(RpcMethods.SessionList).length + e.own.host.callsOf(RpcMethods.ProjectList).length).toBe(lists);
  });

  it("keeps the order when a session starts working or stops, and gives each row its folder", async () => {
    const e = await engines();
    const m = await withSessions({ engines: e });
    await enter(m, OWN_ENGINE_ID, P_APP);
    const before = all(m.container, ".koe-session-row").map((r) => r.dataset["ref"]);
    await act(async () => {
      e.own.link.current.emit(KoeWire.patch(2, { activity: "working" }, { sessionId: A_DOCS }));
      e.own.link.current.emit(KoeWire.patch(2, { status: "stopped" }, { sessionId: A_MAIN }));
      e.own.link.current.emit(KoeWire.patch(2, { status: "running" }, { sessionId: A_TESTS }));
    });
    await m.settle();
    expect(one(row(m, own(A_DOCS)), ".koe-session-dot").dataset["color"]).toBe("blue");
    expect(one(row(m, own(A_MAIN)), ".koe-session-dot").dataset["color"]).toBe("gray");
    expect(all(m.container, ".koe-session-row").map((r) => r.dataset["ref"])).toEqual(before);
    for (const r of all(m.container, ".koe-session-row")) expect(one(r, ".koe-session-folder").textContent).not.toBe("");
  });

  it("Koe stays out also when the engine puts it in a project", async () => {
    const e = await engines();
    e.own.host.sessions = [...e.own.host.sessions.filter((s) => s.id !== KOE), koe({ projectId: P_APP })];
    await reload(e);
    const m = await withSessions({ engines: e });
    await enter(m, OWN_ENGINE_ID, P_APP);
    expect(m.container.querySelector(`[data-ref="${refKey(own(KOE))}"]`)).toBeNull();
  });
});

/** One session per state, by name. */
const STATES: readonly Session[] = [
  session("e0000000-0000-4000-8000-000000000001", { name: "stopped", status: "stopped" }),
  session("e0000000-0000-4000-8000-000000000002", { name: "starting", status: "starting" }),
  session("e0000000-0000-4000-8000-000000000003", { name: "ready" }),
  session("e0000000-0000-4000-8000-000000000004", { name: "working", activity: "working", turnOrigin: "user" }),
  session("e0000000-0000-4000-8000-000000000005", { name: "background", activity: "working", turnOrigin: "background" }),
  session("e0000000-0000-4000-8000-000000000006", { name: "compacting", activity: "compacting" }),
  session("e0000000-0000-4000-8000-000000000007", { name: "permission", activity: "waiting_permission", pending: permission() }),
  session("e0000000-0000-4000-8000-000000000008", { name: "question", activity: "waiting_permission", pending: question() }),
  {
    ...session("e0000000-0000-4000-8000-000000000009", { name: "blocked" }),
    state: "waiting_for_user",
    waitingFor: { kind: "blocked", signal: "protocol", reason: "usage_limit" },
  } satisfies Session,
  session("e0000000-0000-4000-8000-00000000000c", { name: "awaiting reply", awaitingSince: 10 }),
].map((s, index) => ({ ...s, sortOrder: index }));

describe("the state of each row", () => {
  it("has its own words for each state (said by the status bar, not the row)", () => {
    for (const language of ["es", "en"] as const) {
      const words = STATES.map((s) => texts(language)(sessionStatus(s).text));
      expect(new Set(words).size, words.join(" | ")).toBe(STATES.length);
    }
  });

  it("gives each row its state and its dot as the Mac's SessionStatusIndicators: grey while not running", async () => {
    const e = await twoEngines();
    e.own.host.projects = [];
    e.own.host.sessions = STATES;
    await reload(e);
    const m = await withSessions({ engines: e });
    for (const s of STATES) {
      const r = row(m, own(s.id));
      expect(r.dataset["status"]).toBe(sessionStatus(s).kind);
      expect(one(r, ".koe-session-dot").dataset["color"], s.name).toBe(isRunning(s) ? sessionStatus(s).color : "gray");
    }
    // A blocked session says «Bloqueada» and why in place of its folder; the others keep their folder.
    const blocked = row(m, own("e0000000-0000-4000-8000-000000000009"));
    expect(one(blocked, ".koe-session-block").textContent).toBe("Bloqueada: sin créditos o límite de uso");
    expect(blocked.querySelector(".koe-session-folder")).toBeNull();
    expect(row(m, own("e0000000-0000-4000-8000-000000000003")).querySelector(".koe-session-block")).toBeNull();
  });
});

describe("selecting a row", () => {
  it("selects the row's SessionRef: the same id on the other engine is another row", async () => {
    const e = await engines();
    e.own.host.sessions = [...e.own.host.sessions, KoeWireFixtures.session(SHARED, { name: "own twin", sortOrder: 9 })];
    await reload(e);
    const m = await withSessions({ engines: e });
    // The remote twin is inside «backend»; the own one is loose.
    fireEvent.click(row(m, own(SHARED)));
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(own(SHARED));
    await enter(m, REMOTE, P_REMOTE);
    expect(row(m, remote(SHARED)).dataset["selected"]).toBeUndefined();
    fireEvent.click(row(m, remote(SHARED)));
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(remote(SHARED));
    expect(row(m, remote(SHARED)).dataset["selected"]).toBe("true");
    await back(m);
    expect(row(m, own(SHARED)).dataset["selected"]).toBeUndefined();
    // Selecting does not start a stopped session.
    await enter(m, OWN_ENGINE_ID, P_APP);
    fireEvent.click(row(m, own(A_TESTS)));
    await m.settle();
    expect(e.own.host.callsOf(RpcMethods.SessionStart)).toHaveLength(0);
  });
});

describe("an engine that drops", () => {
  it("keeps its rows legible and marks failed sessions red; the other's and its open session stay as they were", async () => {
    const e = await engines();
    const m = await withSessions({ engines: e });
    fireEvent.click(row(m, own(LOOSE)));
    await m.settle();
    const ownBefore = all(group(m, OWN_ENGINE_ID), ".koe-ui-list-row").map((r) => r.outerHTML);
    const openBefore = one(m.container, "main.koe-session").outerHTML;

    await act(async () => e.remote.link.drop());
    await m.settle();

    expect(group(m, REMOTE).dataset["stale"]).toBeUndefined();
    expect(one(projectRow(m, REMOTE, P_REMOTE), ".koe-project-dot").dataset["color"]).toBe("red");
    expect(all(group(m, OWN_ENGINE_ID), ".koe-ui-list-row").map((r) => r.outerHTML)).toEqual(ownBefore);
    expect(m.app.navigation.state.value.selected).toEqual(own(LOOSE));
    expect(one(m.container, "main.koe-session").outerHTML).toBe(openBefore);
    // Its project can still be entered: its rows stay, not available, with a red dot.
    await enter(m, REMOTE, P_REMOTE);
    for (const id of [SHARED, R_TWO]) {
      expect(row(m, remote(id)).dataset["unavailable"]).toBe("true");
      expect(one(row(m, remote(id)), ".koe-session-dot").dataset["color"]).toBe("red");
    }

    // It comes back: its dots say their state again.
    await act(async () => void e.remote.link.connect({ transport: "tcp" }));
    await m.settle();
    expect(row(m, remote(SHARED)).dataset["unavailable"]).toBeUndefined();
    expect(one(row(m, remote(SHARED)), ".koe-session-dot").dataset["color"]).toBe("green");
  });
});

describe("the Mac's sidebar", () => {
  it("has a plus in its header that opens the «+» menu (then the new session's form), named and with its tooltip; no full-width button", async () => {
    for (const language of ["es", "en"] as const) {
      const m = await withSessions({ engines: await engines(), language });
      const header = one(m.container, "nav.koe-sidebar > .koe-sidebar-header");
      expect(one(header, ".koe-sidebar-title").textContent).toBe(texts(language)("sessions"));
      const plus = within(header).getByRole("button", { name: texts(language)("new_session") });
      expect(plus.classList.contains("koe-ui-icon-button")).toBe(true);
      expect(plus.title).toBe(texts(language)("new_session"));
      expect(plus.textContent).toBe("");
      expect(m.container.querySelectorAll('[data-action="new-menu"]')).toHaveLength(1);
      expect(document.body.querySelector(".koe-new-session")).toBeNull();
      fireEvent.click(plus);
      await m.settle();
      fireEvent.click(one(document.body, '[role="menu"] [data-action="new-session"]'));
      await m.settle();
      expect(one(document.body, ".koe-new-session").getAttribute("role")).toBe("dialog");
      cleanup();
    }
  });

  it("draws each row as the Mac's: the main session in the headline weight, others semibold when running, the folder on a second line, no «…»", async () => {
    const m = await withSessions({ engines: await engines() });
    await enter(m, OWN_ENGINE_ID, P_APP);
    const main = row(m, own(A_MAIN));
    expect(main.classList.contains("koe-ui-list-row")).toBe(true);
    expect(main.dataset["main"]).toBe("true");
    expect(main.dataset["strong"]).toBe("true");
    // Running, not the main one: semibold too; stopped: regular.
    expect(row(m, own(A_DOCS)).dataset["strong"]).toBe("true");
    expect(row(m, own(A_TESTS)).dataset["main"]).toBeUndefined();
    expect(row(m, own(A_TESTS)).dataset["strong"]).toBeUndefined();
    // The second line is the ListRow's caption subtitle: the folder, truncated in the middle, whole in its tooltip.
    const line = one(row(m, own(A_TESTS)), ".koe-ui-list-row-subtitle .koe-session-folder");
    const tests = e2eSession(m, A_TESTS);
    expect(line.textContent).toBe(sessionFolder(tests));
    expect(line.title).toBe(sessionFolder(tests));
    // No «…» button on any row.
    expect(within(m.container).queryAllByRole("button", { name: es("session_actions") })).toHaveLength(0);
  });

  it("truncates a long second line in the middle: its start and its end stay", () => {
    const text = "Waiting for the agent's terminal dialog";
    const view = render(<MiddleTruncated text={text} />);
    expect(one(view.container, ".koe-middle-truncated-head").textContent).toBe(text.slice(0, text.length - MIDDLE_TAIL));
    expect(one(view.container, ".koe-middle-truncated-tail").textContent).toBe(text.slice(-MIDDLE_TAIL));
    expect(view.container.textContent).toBe(text);
    const short = render(<MiddleTruncated text="Listo" />);
    expect(short.container.querySelector(".koe-middle-truncated-tail")).toBeNull();
  });

  it("keeps every space of a middle-truncated line: «Respuesta sin leer» never reads «Respuestasin leer»", () => {
    const text = es("awaiting_reply");
    expect(text).toBe("Respuesta sin leer");
    const view = render(<MiddleTruncated text={text} />);
    // The cut falls right after the space: the head ends with it and the tail starts after it.
    expect(one(view.container, ".koe-middle-truncated-head").textContent).toBe("Respuesta ");
    expect(one(view.container, ".koe-middle-truncated-tail").textContent).toBe("sin leer");
    expect(view.container.textContent).toBe(text);
    // A flex item drops the white space at its edges unless it is `pre`: both parts keep theirs.
    const css = readFileSync(resolve(import.meta.dirname, "../src/sidebar/sidebar.css"), "utf8");
    for (const part of ["head", "tail"]) {
      const rule = new RegExp(`\\.koe-middle-truncated-${part}\\s*\\{([^}]*)\\}`).exec(css)?.[1] ?? "";
      expect(rule, part).toMatch(/white-space:\s*pre\s*;/);
    }
  });

  it("puts the bell in its orange circle while the engine lists the session in «Lo que te espera», before the dot", async () => {
    const e = await engines();
    e.own.host.sessions = e.own.host.sessions.map((s) =>
      s.id === LOOSE ? { ...s, awaitingReplySince: 10 } : s.id === ORPHAN ? { ...s, pendingPermission: permission(), activity: "waiting_permission" as const } : s,
    );
    // The engine lists only the loose session; the orphan's permission the app would reckon is not in its list.
    e.own.host.waiting = [KoeWireFixtures.alert("TG9vc2U", { sessionId: LOOSE })];
    await reload(e);
    const m = await withSessions({ engines: e });
    // The sessions feature keeps the engine's list once started.
    stops.push(m.app.start());
    await m.settle();
    const accessory = one(row(m, own(LOOSE)), ".koe-ui-list-row-accessory");
    const bell = within(accessory).getByRole("img", { name: es("attention_waiting") });
    expect(bell.classList.contains("koe-session-bell")).toBe(true);
    expect(bell.compareDocumentPosition(one(accessory, ".koe-session-dot")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // Not in the engine's list: no bell.
    expect(row(m, own(ORPHAN)).querySelector(".koe-session-bell")).toBeNull();
    expect(one(row(m, own(ORPHAN)), ".koe-session-dot").dataset["color"]).toBe("orange");
  });

  it("puts the bell on a project's row, before its dot, while one of its sessions has it, on any engine", async () => {
    const e = await engines();
    // «app tests» does not run: its row has the bell all the same.
    e.own.host.waiting = [KoeWireFixtures.alert("QXBwVGVzdHM", { sessionId: A_TESTS })];
    e.remote.host.waiting = [KoeWireFixtures.alert("UmVtb3RlQXBp", { sessionId: SHARED })];
    await reload(e);
    const m = await withSessions({ engines: e });
    stops.push(m.app.start());
    await m.settle();
    const bell = (engineId: string, projectId: string) =>
      within(projectRow(m, engineId, projectId)).queryByRole("img", { name: es("attention_waiting") });
    for (const [engineId, projectId] of [[OWN_ENGINE_ID, P_APP], [REMOTE, P_REMOTE]] as const) {
      const dot = one(projectRow(m, engineId, projectId), ".koe-project-dot");
      expect(bell(engineId, projectId)!.compareDocumentPosition(dot) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
    expect(bell(OWN_ENGINE_ID, P_WEB)).toBeNull();

    act(() => e.own.link.current.emit(KoeWire.waitingChanged([])));
    await m.settle();
    expect(bell(OWN_ENGINE_ID, P_APP)).toBeNull();
    expect(bell(REMOTE, P_REMOTE)).not.toBeNull();
  });

  it("one rule for the bell of a session and its project: stopped waiting or finished unseen, never what Koe asks or a stopped plan", async () => {
    const e = await engines();
    const m = await withSessions({ engines: e });
    stops.push(m.app.start());
    await m.settle();
    const says = (element: HTMLElement): string | null => element.querySelector(".koe-session-bell")?.getAttribute("aria-label") ?? null;
    const show = async (alerts: Parameters<typeof KoeWire.waitingChanged>[0]) => {
      act(() => e.own.link.current.emit(KoeWire.waitingChanged(alerts)));
      await m.settle();
    };
    const turn = async (id: string, activity: "working" | "idle") => {
      act(() => e.own.link.current.emit(KoeWire.upsert({ ...e2eSession(m, id), rev: e2eSession(m, id).rev + 1, activity })));
      await m.settle();
    };
    const waits = es("attention_waiting");
    const finished = es("session_finished_while_away");
    // The rows of the sessions are inside their project; those of the projects, in the list.
    const inProject = async (open: boolean) => {
      act(() => (open ? m.app.navigation.enterProject(OWN_ENGINE_ID, P_APP) : m.app.navigation.leaveProject()));
      await m.settle();
    };
    const both = async (): Promise<(string | null)[]> => {
      await inProject(false);
      const project = says(projectRow(m, OWN_ENGINE_ID, P_APP));
      await inProject(true);
      return [says(row(m, own(A_DOCS))), project];
    };
    for (const reason of ["permission", "question", "blocked"] as const) {
      await show([KoeWireFixtures.alert(reason, { reason, sessionId: A_DOCS })]);
      expect(await both(), reason).toEqual([waits, waits]);
    }
    await show([
      KoeWireFixtures.alert("koe", { reason: "escalation", sessionId: A_DOCS, decisionId: "d1" }),
      KoeWireFixtures.alert("plan", { reason: "plan_needs_you", sessionId: A_DOCS, planId: "p1" }),
    ]);
    expect(await both(), "Koe's question and a stopped plan").toEqual([null, null]);

    await turn(A_DOCS, "working");
    expect(await both()).toEqual([null, null]);
    await turn(A_DOCS, "idle");
    expect(await both()).toEqual([finished, finished]);
    act(() => m.app.navigation.select(own(A_DOCS)));
    await m.settle();
    expect(await both(), "opened").toEqual([null, null]);
    // The one on screen finishes seen.
    await turn(A_DOCS, "working");
    await turn(A_DOCS, "idle");
    act(() => m.app.navigation.select(own(LOOSE)));
    await m.settle();
    expect(await both()).toEqual([null, null]);
  });

  it("moves between rows with the arrows and opens the focused one with Enter", async () => {
    const m = await withSessions({ engines: await engines() });
    await enter(m, OWN_ENGINE_ID, P_APP);
    row(m, own(A_MAIN)).focus();
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row(m, own(A_TESTS)));
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row(m, own(A_DOCS)));
    fireEvent.keyDown(document.activeElement!, { key: "ArrowUp" });
    expect(document.activeElement).toBe(row(m, own(A_TESTS)));
    fireEvent.keyDown(document.activeElement!, { key: "Enter" });
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(own(A_TESTS));
    expect(row(m, own(A_TESTS)).getAttribute("aria-current")).toBe("true");
    await back(m);
    // At the top level the arrows go from the project rows into the loose sessions.
    projectRow(m, OWN_ENGINE_ID, P_WEB).focus();
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row(m, own(ORPHAN)));
  });
});
