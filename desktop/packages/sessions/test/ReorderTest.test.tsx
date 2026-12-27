/*
 * Reordering the sidebar by dragging: an engine's projects through
 * `project.reorder` (at once, and back with a notice when the engine refuses), a project's sessions in this app's
 * own store (main first, surviving a restart, new ones before the saved order, deleted ones dropped), and where a drag cannot go.
 * The drags are pointer events, as the app's window delivers them (dnd-kit's pointer sensor), over the app's window
 * with its doubles of two engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { SESSION_ORDER_STORE_ID, ManualOrders, userOrdersOf } from "@koe/shell";
import { Gate, KoeWire, KoeWireFixtures, readParams, resultFields } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type Project, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";
import { sidebarSessionOrder } from "../../shell/src/index";
import { type Mounted, P_APP, P_REMOTE, P_WEB, SHARED, S_APP_2, all, mount, one, twoEngines } from "../../shell/test/support";
import { noticesOf, sessionsFeature } from "../src/index";

const es = createTexts("es").t;

const P_DOCS = "44444444-4444-4444-8444-444444444444";
const S_APP_3 = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee";
const S_APP_4 = "ffffffff-ffff-4fff-8fff-ffffffffffff";
const S_APP_5 = "abababab-abab-4bab-8bab-abababababab";

// jsdom lays nothing out: before each drag the drop zones and the rows get a rectangle in `data-rect`
// ("x y width height"), which the pointer's hit test reads.
const realRect = Element.prototype.getBoundingClientRect;
beforeAll(() => {
  Element.prototype.getBoundingClientRect = function (this: Element) {
    const spec = this.getAttribute("data-rect");
    if (spec === null) return realRect.call(this);
    const [x = 0, y = 0, width = 0, height = 0] = spec.split(" ").map(Number);
    return { x, y, width, height, left: x, top: y, right: x + width, bottom: y + height, toJSON: () => ({}) } as DOMRect;
  };
});
afterAll(() => {
  Element.prototype.getBoundingClientRect = realRect;
});

afterEach(async () => {
  cleanup();
  // After a drag dnd-kit swallows clicks for 50 ms: let that time pass before the next test.
  await new Promise((done) => setTimeout(done, 60));
});

/** Each drop zone 900 high every 1000 px; its rows 40 high every 50 px. */
function layOut(m: Mounted): void {
  all(m.container, ".koe-ui-drop-zone").forEach((zone, i) => {
    zone.setAttribute("data-rect", `0 ${i * 1000} 300 900`);
    all(zone, ".koe-sidebar-drag").forEach((row, j) => row.setAttribute("data-rect", `0 ${i * 1000 + j * 50} 300 40`));
  });
}

function centre(element: Element): { x: number; y: number } {
  const rect = element.getBoundingClientRect();
  return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
}

const pointer = { pointerId: 1, isPrimary: true, pointerType: "mouse" };
const moveTo = (x: number, y: number) => fireEvent.pointerMove(document, { ...pointer, buttons: 1, clientX: x, clientY: y });

/** Drags `from` with the mouse, in steps past the drag threshold, and drops it on `to`. */
async function drag(m: Mounted, from: HTMLElement, to: HTMLElement): Promise<void> {
  layOut(m);
  const start = centre(from);
  const end = centre(to);
  fireEvent.pointerDown(from, { ...pointer, button: 0, buttons: 1, clientX: start.x, clientY: start.y });
  moveTo(start.x + 6, start.y);
  moveTo(start.x + 12, start.y + 2);
  moveTo((start.x + end.x) / 2, (start.y + end.y) / 2);
  moveTo(end.x, end.y);
  fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: end.x, clientY: end.y });
  await m.settle();
}

/** Projects «koecode app», «web» and «docs», in this order (`sort_order` 1 to 3), on an engine that keeps their order. */
function threeProjects(): Project[] {
  return [
    { ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), sortOrder: 1, mainSessionId: SHARED },
    { ...KoeWireFixtures.project(P_WEB, { name: "web" }), sortOrder: 2 },
    { ...KoeWireFixtures.project(P_DOCS, { name: "docs" }), sortOrder: 3 },
  ];
}

/**
 * Two engines; the own one with three projects and, in «koecode app», its main session and three more. Its
 * `project.reorder` does what the engine does: renumbers, sends `project.upsert` for each one and answers.
 */
async function rig(o: { files?: Mounted["files"] } = {}): Promise<Mounted> {
  const e = await twoEngines();
  const host = e.own.host;
  host.projects = threeProjects();
  host.sessions = [
    ...host.sessions,
    KoeWireFixtures.session(S_APP_3, { name: "app docs", projectId: P_APP, sortOrder: 4 }),
    KoeWireFixtures.session(S_APP_4, { name: "app lint", projectId: P_APP, sortOrder: 5 }),
  ];
  host.handlers.set(RpcMethods.ProjectReorder.name, (params) => {
    const { projectIds } = readParams(RpcMethods.ProjectReorder, params);
    const projects = projectIds.map((id, index) => {
      const project = host.projects.find((candidate) => candidate.id === id)!;
      return { ...project, sortOrder: index + 1, rev: project.rev + 1 };
    });
    host.projects = projects;
    for (const project of projects) e.own.link.current.emit(KoeWire.event({ type: "project.upsert", project }));
    return resultFields(RpcMethods.ProjectReorder, { projects });
  });
  e.own.store.reload();
  const m = await mount({ features: [sessionsFeature], engines: e, ...(o.files === undefined ? {} : { files: o.files }) });
  await m.settle();
  return m;
}

/** The project rows of engine `engineId` in the projects list, by name. */
function projectNames(m: Mounted, engineId: string = OWN_ENGINE_ID): string[] {
  const group = one(m.container, `[data-engine-id="${engineId}"]`);
  return all(group, ".koe-project-list .koe-project-row-name").map((element) => element.textContent ?? "");
}

const projectRow = (m: Mounted, projectId: string) => one(m.container, `.koe-project-row[data-project-id="${projectId}"]`).closest<HTMLElement>(".koe-sidebar-drag")!;

/** The session rows of the open project, by name: its main one first. */
function sessionNames(m: Mounted): string[] {
  return all(m.container, '[data-list="project"] .koe-session-name').map((element) => element.textContent ?? "");
}

const sessionRow = (m: Mounted, name: string) =>
  all(m.container, '[data-list="project"] .koe-sidebar-drag').find((element) => element.querySelector(".koe-session-name")?.textContent === name)!;

const reorders = (m: Mounted) => m.engines.own.host.callsOf(RpcMethods.ProjectReorder).map((call) => call.paramsOf(RpcMethods.ProjectReorder));

describe("ReorderTest: projects", () => {
  it("dragging the third project to the top sends the whole list, shows it at once and keeps the engine's order", async () => {
    const m = await rig();
    expect(projectNames(m)).toEqual(["koecode app", "web", "docs"]);
    const gate = new Gate();
    m.engines.own.host.gates.set(RpcMethods.ProjectReorder.name, gate);
    await drag(m, projectRow(m, P_DOCS), projectRow(m, P_APP));
    expect(reorders(m)).toEqual([{ projectIds: [P_DOCS, P_APP, P_WEB] }]);
    expect(projectNames(m), "the new order shows before the engine answers").toEqual(["docs", "koecode app", "web"]);
    gate.open();
    await m.settle();
    expect(projectNames(m), "the engine's upserts keep it").toEqual(["docs", "koecode app", "web"]);
    expect(userOrdersOf(m.app.context).orderOf(OWN_ENGINE_ID).projects, "nothing pending once the engine answered").toBeUndefined();
    // Dragging down takes the target's place: «docs» after «web».
    await drag(m, projectRow(m, P_DOCS), projectRow(m, P_WEB));
    expect(reorders(m).at(-1)).toEqual({ projectIds: [P_APP, P_WEB, P_DOCS] });
    expect(projectNames(m)).toEqual(["koecode app", "web", "docs"]);
  });

  it("another client's order (the engine's upserts) moves the list too", async () => {
    const m = await rig();
    const moved = threeProjects().map((project) => ({ ...project, sortOrder: 4 - project.sortOrder!, rev: project.rev + 1 }));
    act(() => {
      for (const project of moved) m.engines.own.link.current.emit(KoeWire.event({ type: "project.upsert", project }));
    });
    await m.settle();
    expect(projectNames(m)).toEqual(["docs", "web", "koecode app"]);
  });

  it("when project.reorder fails, the engine's order comes back with a notice", async () => {
    const m = await rig();
    m.engines.own.host.failing.set(RpcMethods.ProjectReorder.name, "invalid_params");
    await drag(m, projectRow(m, P_DOCS), projectRow(m, P_APP));
    expect(reorders(m)).toHaveLength(1);
    expect(projectNames(m)).toEqual(["koecode app", "web", "docs"]);
    expect(noticesOf(m.app.client).state.value.map((notice) => [notice.level, notice.content])).toContainEqual([
      "error",
      { kind: "app", text: es("project_reorder_failed_title") },
    ]);
  });

  it("a disconnected engine does not let projects move", async () => {
    const m = await rig();
    act(() => m.engines.own.link.drop());
    await m.settle();
    await drag(m, projectRow(m, P_DOCS), projectRow(m, P_APP));
    expect(reorders(m)).toEqual([]);
    expect(projectNames(m)).toEqual(["koecode app", "web", "docs"]);
  });

  it("a project only lands among its own engine's projects", async () => {
    const m = await rig();
    await drag(m, projectRow(m, P_DOCS), projectRow(m, P_REMOTE));
    expect(reorders(m)).toEqual([]);
    expect(m.engines.remote.host.callsOf(RpcMethods.ProjectReorder)).toEqual([]);
    expect(projectNames(m)).toEqual(["koecode app", "web", "docs"]);
    expect(projectNames(m, m.engines.remote.host.engineId)).toEqual(["backend"]);
  });
});

describe("ReorderTest: sessions", () => {
  const enter = async (m: Mounted) => {
    act(() => m.app.navigation.enterProject(OWN_ENGINE_ID, P_APP));
    await m.settle();
  };

  it("a session dragged in its project stays there, the main one first, and the order survives a restart", async () => {
    const m = await rig();
    await enter(m);
    expect(sessionNames(m)).toEqual(["app main", "app tests", "app docs", "app lint"]);
    expect(all(m.container, '[data-list="project"] .koe-project-main .koe-sidebar-drag'), "the main session does not move").toEqual([]);
    await drag(m, sessionRow(m, "app lint"), sessionRow(m, "app tests"));
    expect(sessionNames(m)).toEqual(["app main", "app lint", "app tests", "app docs"]);
    expect(m.app.context.store(SESSION_ORDER_STORE_ID).get(`${OWN_ENGINE_ID}/${P_APP}`)).toEqual([S_APP_4, S_APP_2, S_APP_3]);
    // Nothing goes to the engine: it has no call for the sessions' order.
    expect(m.engines.own.host.calls.map((call) => call.method)).not.toContain(RpcMethods.ProjectReorder.name);
    await m.stores.flush();
    const files = m.files;
    cleanup();

    const again = await rig({ files });
    await enter(again);
    expect(sessionNames(again)).toEqual(["app main", "app lint", "app tests", "app docs"]);
  });

  it("a new session follows the main session, a deleted one leaves the saved order (edge cases)", async () => {
    const m = await rig();
    await enter(m);
    await drag(m, sessionRow(m, "app lint"), sessionRow(m, "app tests"));
    act(() => m.engines.own.link.current.emit(KoeWire.upsert(KoeWireFixtures.session(S_APP_5, { name: "app new", projectId: P_APP, sortOrder: 0 }))));
    await m.settle();
    expect(sessionNames(m)).toEqual(["app main", "app new", "app lint", "app tests", "app docs"]);
    act(() => m.engines.own.link.current.emit(KoeWire.removed(S_APP_2)));
    await m.settle();
    expect(sessionNames(m)).toEqual(["app main", "app new", "app lint", "app docs"]);
    expect(m.app.context.store(SESSION_ORDER_STORE_ID).get(`${OWN_ENGINE_ID}/${P_APP}`)).toEqual([S_APP_4, S_APP_3]);
  });

  it("the person's order also leads the Window menu's next session; only the other sessions move", async () => {
    const m = await rig();
    await enter(m);
    await drag(m, sessionRow(m, "app lint"), sessionRow(m, "app tests"));
    const order = m.app.windowActions.userOrder(OWN_ENGINE_ID)?.sessions?.(P_APP);
    expect(order).toEqual([S_APP_4, S_APP_2, S_APP_3]);
    const next = sidebarSessionOrder(m.app.client.state.value, (engineId) => m.app.windowActions.userOrder(engineId)).filter((ref) => ref.engineId === OWN_ENGINE_ID);
    expect(next.slice(0, 4).map((ref) => ref.sessionId)).toEqual([SHARED, S_APP_4, S_APP_2, S_APP_3]);
    // Only the project's sessions but its main one are draggable rows; Koe's band is apart (KoeBandTest).
    expect(all(m.container, ".koe-sidebar-drag")).toHaveLength(3);
  });

  it("a saved order with no sessions left is removed", () => {
    const kept = new Map<string, unknown>();
    const orders = new ManualOrders({
      get: <T,>(key: string) => kept.get(key) as T | undefined,
      set: (key, value) => void kept.set(key, value),
      delete: (key) => void kept.delete(key),
    });
    orders.saveSessions(OWN_ENGINE_ID, P_APP, [S_APP_2, S_APP_3]);
    orders.prune(OWN_ENGINE_ID, P_APP, new Set([S_APP_3]));
    expect(orders.sessions(OWN_ENGINE_ID, P_APP)).toEqual([S_APP_3]);
    orders.prune(OWN_ENGINE_ID, P_APP, new Set());
    expect(kept.has(`${OWN_ENGINE_ID}/${P_APP}`)).toBe(false);
  });
});
