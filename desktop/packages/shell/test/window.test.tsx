/*
 * The window: the sidebar by engine, the session view with its tabs and panels, the named slots and
 * the replaceable views, painted over a state of two engines with test contributions.
 */
import { OWN_ENGINE_ID, StateValue } from "@koe/koewire-client";
import { ClientDispatcher, ClientStore, type EngineLinkEntry, type SessionRef, WAITING_LIST, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type ContextMenuEntry, FakeContextMenu, type Feature, MemoryFiles, SESSION_TABS, type SessionTabId, Slot, type TabContribution, type TextKey, footEngine, Navigation, SHELL_STORE_ID, slot, useSession, viewOverride } from "../src/index";
import { type Mounted, P_APP, P_WEB, REMOTE, SHARED, S_APP_2, S_LOOSE, S_WEB, all, feature, mount, one, sizedPanels, textsOf, twoEngines } from "./support";

/** Undoes the panels' size of a test that gave them one (`sizedPanels`). */
let unsize: (() => void) | undefined;
afterEach(() => {
  cleanup();
  unsize?.();
  unsize = undefined;
});
/** The panels measure `width` × `height` for this test. */
const sizePanels = (width: number, height: number): void => {
  unsize = sizedPanels(width, height).restore;
};

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const OWN_TESTS = sessionRef(OWN_ENGINE_ID, S_APP_2);
const OWN_LOOSE = sessionRef(OWN_ENGINE_ID, S_LOOSE);
const REMOTE_API = sessionRef(REMOTE, SHARED);

const group = (m: Mounted, engineId: string): HTMLElement => one(m.container, `[data-engine-id="${engineId}"]`);
const row = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-session-row[data-ref="${refKey(ref)}"]`);
const select = (m: Mounted, ref: SessionRef): void => void fireEvent.click(row(m, ref));

/** The window over two engines whose own one lists «app main» in «Lo que te espera» (the rows' bell). */
async function mountWaiting(): Promise<Mounted> {
  const engines = await twoEngines();
  engines.own.host.waiting = [KoeWireFixtures.alert("QXBwTWFpbg", { reason: "question", sessionId: SHARED, title: "app main" })];
  const m = await mount({ engines });
  await act(async () => void (await engines.dispatcher.loadList(OWN_ENGINE_ID, WAITING_LIST, null)));
  await m.settle();
  return m;
}
const tabButton = (m: Mounted, id: SessionTabId): HTMLElement => one(m.container, `[role="tab"][data-tab="${id}"]`);
/** The tab of each panel, in reading order: the main one first. */
const panels = (m: Mounted): (string | undefined)[] => all(m.container, '.koe-panel').map((panel) => panel.dataset["tab"]);
/** A leaf of a saved layout (assets/panel-layout/schema.json) showing `tab`. */
const leaf = (id: number, tab: string) => ({ type: "leaf", id, tabs: [tab], active: tab });
const session = (m: Mounted): HTMLElement => one(m.container, "main.koe-session");
/** The column right of the rail: panels, dock, project bar and bottom bar. */
const column = (m: Mounted): HTMLElement => one(session(m), ":scope > .koe-session-content");
/** The session's own parts, without the drag and drop's hidden screen-reader texts (dnd-kit's `Dnd…` elements). */
const sessionParts = (m: Mounted): string[] =>
  all(session(m), ":scope > *")
    .filter((e) => !e.id.startsWith("Dnd"))
    .map((e) => e.getAttribute("role") ?? e.className);
/** What the column holds, top to bottom: each slot by its id, anything else by its class. */
const columnParts = (m: Mounted): string[] => all(column(m), ":scope > *").map((e) => e.dataset["slot"] ?? e.className);
/** The open menu: menus live in the overlay layer at the end of the document. */
const openMenu = (): HTMLElement | null => document.body.querySelector('[role="menu"]');
const tabNames = (m: Mounted): (string | null)[] => all(m.container, '[role="tab"]').map((t) => t.getAttribute("aria-label"));
/** What each engine's dot says, to a screen reader and under the pointer, in the sidebar's order. */
const dots = (container: Element): (string | null)[] => all(container, ".koe-engine-header .koe-engine-dot").map((dot) => dot.getAttribute("aria-label"));
/** The pressable header of engine `engineId` (null while it has nothing to explain). */
const toggle = (m: Mounted, engineId: string): HTMLElement | null => group(m, engineId).querySelector<HTMLElement>('.koe-engine-header [data-action="explain-engine"]');
/** The explanation slot under engine `engineId`'s header, if shown. */
const explanation = (m: Mounted, engineId: string): HTMLElement | null => group(m, engineId).querySelector<HTMLElement>(`[data-explanation="${engineId}"]`);
/** What a feature puts in `engine.offlineExplanation`: a mark with the engine it was asked about. */
const explanationFeature = (): Feature =>
  feature("explanation", { slots: [slot("engine.offlineExplanation", { id: "mark", order: 10, render: ({ engineId }) => <p data-explanation={engineId}>{engineId}</p> })] });

/** The context menu's double (the app's default in the tests). */
const nativeMenu = (m: Mounted): FakeContextMenu => m.app.contextMenu as FakeContextMenu;

/** Opens the context menu of tab `id` and chooses the item with `text`. */
function tabMenu(m: Mounted, id: SessionTabId, text: string): void {
  fireEvent.contextMenu(tabButton(m, id));
  act(() => nativeMenu(m).chooseText(text));
}

function testTab(id: SessionTabId, title: string, o: Partial<TabContribution> = {}): TabContribution {
  return { id, icon: "folder", title: title as TextKey, projectTab: false, render: ({ ref }) => <p data-content={id}>{`${id}:${refKey(ref)}`}</p>, ...o };
}

/** Three test tabs: Files and Git, and Plan as a project tab. */
const tabsFeature = (): Feature =>
  feature("test-tabs", { tabs: [testTab("git", "test_git"), testTab("plan", "test_plan", { projectTab: true }), testTab("files", "test_files")] });

describe("the sidebar", () => {
  it("has a group per engine, the own one first, headed by its name and its state's dot, never the state in words", async () => {
    const m = await mount();
    expect(all(m.container, ".koe-engine-group").map((g) => g.dataset["engineId"])).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(textsOf(m.container, ".koe-engine-name")).toEqual(["Este equipo", "Servidor"]);
    expect(textsOf(m.container, ".koe-engine-header"), "nothing but the names").toEqual(["Este equipo", "Servidor"]);
    expect(m.container.querySelector(".koe-engine-group .koe-engine-status")).toBeNull();
    expect(all(m.container, ".koe-engine-header .koe-engine-dot").map((dot) => dot.dataset["status"])).toEqual(["connected", "connected"]);
    expect(m.container.querySelector('[data-action="explain-engine"]'), "a connected engine has nothing to explain").toBeNull();
    expect(m.getByRole("navigation", { name: "Sesiones" })).toBeDefined();
  });

  it("each dot says the engine's name and its state in words, to a screen reader and under the pointer, in the app's language", async () => {
    const es = await mount();
    expect(dots(es.container)).toEqual(["Este equipo: Motor conectado", "Servidor: Motor conectado"]);
    expect(all(es.container, ".koe-engine-header .koe-engine-dot").map((dot) => dot.getAttribute("title"))).toEqual(["Este equipo: Motor conectado", "Servidor: Motor conectado"]);
    expect(within(group(es, REMOTE)).getByRole("img", { name: "Servidor: Motor conectado" })).toBeDefined();
    cleanup();
    const en = await mount({ language: "en" });
    expect(textsOf(en.container, ".koe-engine-name")).toEqual(["This computer", "Servidor"]);
    expect(dots(en.container)).toEqual(["This computer: Engine connected", "Servidor: Engine connected"]);
  });

  it("groups each engine's sessions by project as the Mac does, the ones outside any project last", async () => {
    const m = await mount();
    const own = group(m, OWN_ENGINE_ID);
    expect(textsOf(own, ".koe-session-group-title")).toEqual(["koecode app", "web", "Otras sesiones"]);
    expect(all(own, ".koe-session-group").map((g) => g.dataset["projectId"])).toEqual([P_APP, P_WEB, undefined]);
    expect(textsOf(own, ".koe-session-name")).toEqual(["app main", "app tests", "web main", "scratch"]);
    expect(textsOf(within(own).getByRole("group", { name: "koecode app" }), ".koe-session-name")).toEqual(["app main", "app tests"]);
    expect(textsOf(group(m, REMOTE), ".koe-session-group-title")).toEqual(["backend"]);
    expect(textsOf(group(m, REMOTE), ".koe-session-name")).toEqual(["remote api"]);
  });

  it("shows on each row the project's badge, the name, whether it runs and whether it waits in «Lo que te espera»", async () => {
    const m = await mountWaiting();
    const main = row(m, OWN_MAIN);
    expect(one(main, ".koe-badge-frame").dataset["project"]).toBe(P_APP);
    expect(one(main, ".koe-session-name").textContent).toBe("app main");
    expect(within(main).getByRole("img", { name: "En marcha" })).toBeDefined();
    expect(within(main).getByRole("img", { name: "Te está esperando" })).toBeDefined();

    const stopped = row(m, OWN_TESTS);
    expect(within(stopped).getByRole("img", { name: "Parado" })).toBeDefined();
    expect(within(stopped).queryByRole("img", { name: "Te está esperando" })).toBeNull();
    // Without a project the badge is still there.
    expect(row(m, OWN_LOOSE).querySelector(".koe-badge")).not.toBeNull();
  });

  it("follows the engine: a session its engine lists in «Lo que te espera» gets its mark", async () => {
    const m = await mountWaiting();
    await act(async () => {
      m.engines.own.link.current.emit(KoeWire.upsert(KoeWireFixtures.session(S_WEB, { rev: 2, name: "web main", projectId: P_WEB, sortOrder: 2, awaitingSince: 5 })));
    });
    await m.settle();
    // An unread answer the engine does not list: no mark.
    expect(within(row(m, sessionRef(OWN_ENGINE_ID, S_WEB))).queryByRole("img", { name: "Te está esperando" })).toBeNull();
    await act(async () => {
      m.engines.own.link.current.emit(KoeWire.waitingChanged([KoeWireFixtures.alert("V2ViTWFpbg", { sessionId: S_WEB, since: 9_000 })]));
    });
    await m.settle();
    expect(within(row(m, sessionRef(OWN_ENGINE_ID, S_WEB))).getByRole("img", { name: "Te está esperando" })).toBeDefined();
  });

  it("an unreachable engine keeps its name and a dot of another colour, no state in words, its sessions in sight, undimmed, and the other group as it was", async () => {
    const m = await mount();
    const ownBefore = group(m, OWN_ENGINE_ID).outerHTML;
    expect(group(m, REMOTE).dataset["stale"]).toBeUndefined();
    const connectedColour = one(group(m, REMOTE), ".koe-engine-dot").getAttribute("style");

    await act(async () => m.engines.remote.link.drop());
    await m.settle();

    const remote = group(m, REMOTE);
    expect(one(remote, ".koe-engine-header").textContent).toBe("Servidor");
    expect(remote.querySelector(".koe-engine-status")).toBeNull();
    expect(one(remote, ".koe-engine-dot").dataset["status"]).toBe("failed");
    expect(one(remote, ".koe-engine-dot").getAttribute("style")).not.toBe(connectedColour);
    expect(one(remote, ".koe-engine-dot").getAttribute("aria-label")).toBe("Servidor: Sin conexión con el motor: No se puede conectar con el motor");
    expect(remote.dataset["stale"]).toBeUndefined();
    expect(textsOf(remote, ".koe-session-name")).toEqual(["remote api"]);
    expect(group(m, OWN_ENGINE_ID).outerHTML).toBe(ownBefore);
    expect(group(m, OWN_ENGINE_ID).dataset["stale"]).toBeUndefined();

    await act(async () => void m.engines.remote.link.connect({ transport: "tcp" }));
    await m.settle();
    expect(one(group(m, REMOTE), ".koe-engine-dot").getAttribute("aria-label")).toBe("Servidor: Motor conectado");
    expect(one(group(m, REMOTE), ".koe-engine-dot").getAttribute("style")).toBe(connectedColour);
    expect(group(m, REMOTE).dataset["stale"]).toBeUndefined();
  });

  it("does not count a second engine that never connected and lists nothing: no group, no header; once it connects, both are headed", async () => {
    const engines = await twoEngines({ connectRemote: false });
    const m = await mount({ engines });
    expect(all(m.container, ".koe-engine-group").map((g) => g.dataset["engineId"])).toEqual([OWN_ENGINE_ID]);
    expect(m.container.querySelector(".koe-engine-header")).toBeNull();
    await act(async () => void engines.remote.link.connect({ transport: "tcp" }));
    expect(all(m.container, ".koe-engine-group").map((g) => g.dataset["engineId"])).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(all(m.container, ".koe-engine-header")).toHaveLength(2);
    // Dropping, it keeps its rows (undimmed) and so still counts.
    await act(async () => engines.remote.link.state.set({ kind: "connecting" }));
    expect(one(group(m, REMOTE), ".koe-engine-dot").getAttribute("aria-label")).toBe("Servidor: Reconectando con el motor");
    expect(group(m, REMOTE).dataset["stale"]).toBeUndefined();
  });

  it("with no engine that counts, the registry's first one keeps its header, so the sidebar never stays empty", async () => {
    const engines = await twoEngines({ connectRemote: false });
    engines.entries.set(engines.entries.value.filter((entry) => entry.engineId === REMOTE));
    const m = await mount({ engines, features: [explanationFeature()] });
    expect(all(m.container, ".koe-engine-group").map((g) => g.dataset["engineId"])).toEqual([REMOTE]);
    expect(all(m.container, ".koe-engine-header")).toHaveLength(1);
    expect(dots(m.container), "its name and its dot").toEqual(["Servidor: Conectando con el motor"]);
    // Without connection: its explanation opens all the same.
    fireEvent.click(toggle(m, REMOTE)!);
    expect(explanation(m, REMOTE)).not.toBeNull();
  });

  it("pressing the header or the dot of an engine without connection, with the pointer, Enter or Space, shows its explanation under it; again, hides it", async () => {
    const m = await mount({ features: [explanationFeature()] });
    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(toggle(m, OWN_ENGINE_ID), "the connected one is not pressable").toBeNull();
    const header = toggle(m, REMOTE)!;
    expect(header.getAttribute("role")).toBe("button");
    expect(header.tabIndex).toBe(0);
    expect(header.getAttribute("aria-label"), "its name and its state").toBe("Servidor: Sin conexión con el motor: No se puede conectar con el motor");
    expect(header.getAttribute("title")).toBe("Servidor: Sin conexión con el motor: No se puede conectar con el motor");
    expect(header.getAttribute("aria-expanded")).toBe("false");
    expect(explanation(m, REMOTE)).toBeNull();

    fireEvent.click(header);
    expect(header.getAttribute("aria-expanded")).toBe("true");
    expect(explanation(m, REMOTE)?.textContent, "the slot is asked about this engine").toBe(REMOTE);
    expect(header.getAttribute("aria-controls")).toBe(explanation(m, REMOTE)!.closest(".koe-engine-explanation-host")!.id);
    expect(explanation(m, OWN_ENGINE_ID), "only under the one pressed").toBeNull();
    fireEvent.click(header);
    expect(explanation(m, REMOTE)).toBeNull();

    // From the keyboard.
    fireEvent.keyDown(header, { key: "Enter" });
    expect(explanation(m, REMOTE)).not.toBeNull();
    fireEvent.keyDown(header, { key: " " });
    expect(explanation(m, REMOTE)).toBeNull();
    fireEvent.keyDown(header, { key: " " });
    expect(explanation(m, REMOTE)).not.toBeNull();
    fireEvent.keyDown(header, { key: "a" });
    expect(explanation(m, REMOTE), "another key does nothing").not.toBeNull();
  });

  it("the explanation opens while connecting too, and goes once the engine connects; it does not come back by itself", async () => {
    const m = await mount({ features: [explanationFeature()] });
    await act(async () => m.engines.remote.link.state.set({ kind: "connecting" }));
    await m.settle();
    fireEvent.click(toggle(m, REMOTE)!);
    expect(explanation(m, REMOTE)).not.toBeNull();

    await act(async () => void m.engines.remote.link.connect({ transport: "tcp" }));
    await m.settle();
    expect(explanation(m, REMOTE), "nothing over a connected engine").toBeNull();
    expect(toggle(m, REMOTE)).toBeNull();

    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(toggle(m, REMOTE)?.getAttribute("aria-expanded")).toBe("false");
    expect(explanation(m, REMOTE)).toBeNull();
  });

  it("selects by SessionRef: of two sessions with the same id on two engines only the chosen one is selected", async () => {
    const m = await mount();
    expect(m.container.querySelector('[aria-current="true"]')).toBeNull();
    expect(session(m).dataset["empty"]).toBe("pick_session");

    select(m, REMOTE_API);
    expect(all(m.container, '.koe-session-row[data-selected="true"]').map((r) => r.dataset["ref"])).toEqual([refKey(REMOTE_API)]);
    expect(row(m, REMOTE_API).getAttribute("aria-current")).toBe("true");
    expect(row(m, OWN_MAIN).getAttribute("aria-current")).toBeNull();
    expect(session(m).dataset["ref"]).toBe(refKey(REMOTE_API));
    expect(one(session(m), '[data-field="session"]').textContent).toBe("remote api");
    expect(m.app.navigation.state.value.selected).toEqual(REMOTE_API);

    select(m, OWN_MAIN);
    expect(all(m.container, '.koe-session-row[data-selected="true"]').map((r) => r.dataset["ref"])).toEqual([refKey(OWN_MAIN)]);
    expect(one(session(m), '[data-field="session"]').textContent).toBe("app main");
  });

  it("has no engine header with one connected engine: its projects head the list with their icon and name", async () => {
    const engines = await twoEngines();
    engines.entries.set(engines.entries.value.filter((entry) => entry.engineId === OWN_ENGINE_ID));
    const m = await mount({ engines });
    const own = group(m, OWN_ENGINE_ID);
    expect(m.container.querySelector(".koe-engine-header")).toBeNull();
    expect(own.dataset["status"]).toBe("connected");
    expect(own.getAttribute("aria-label")).toBe("Este equipo");
    const header = one(own, '.koe-session-group[data-project-id="' + P_APP + '"] .koe-session-group-title');
    expect(one(header, ".koe-badge-frame").dataset["project"]).toBe(P_APP);
    expect(one(header, ".koe-session-group-name").textContent).toBe("koecode app");
  });

  it("heads a single engine that is not connected with its name and its dot, no state in words, its sessions undimmed, and explains it", async () => {
    const engines = await twoEngines();
    engines.entries.set(engines.entries.value.filter((entry) => entry.engineId === OWN_ENGINE_ID));
    const m = await mount({ engines, features: [explanationFeature()] });
    await act(async () => m.engines.own.link.drop());
    await m.settle();
    const own = group(m, OWN_ENGINE_ID);
    expect(textsOf(own, ".koe-engine-name")).toEqual(["Este equipo"]);
    expect(one(own, ".koe-engine-header").textContent).toBe("Este equipo");
    expect(own.querySelector(".koe-engine-status")).toBeNull();
    expect(one(own, ".koe-engine-dot").dataset["status"]).toBe("failed");
    expect(dots(own)).toEqual(["Este equipo: Sin conexión con el motor: No se puede conectar con el motor"]);
    fireEvent.click(toggle(m, OWN_ENGINE_ID)!);
    expect(explanation(m, OWN_ENGINE_ID)).not.toBeNull();
    expect(own.dataset["stale"]).toBeUndefined();
    expect(textsOf(own, ".koe-session-name")).toEqual(["app main", "app tests", "web main", "scratch"]);
  });

  it("draws each row as the shared ListRow, selected with the selected token", async () => {
    const m = await mountWaiting();
    select(m, OWN_TESTS);
    const selected = row(m, OWN_TESTS);
    expect(selected.classList.contains("koe-ui-list-row")).toBe(true);
    expect(selected.dataset["density"]).toBe("regular");
    expect(selected.dataset["selected"]).toBe("true");
    expect(row(m, OWN_MAIN).dataset["selected"]).toBeUndefined();
    // The bell is the Mac's bell.badge.fill in its orange circle; the dot the shared 8 px StatusDot.
    expect(one(row(m, OWN_MAIN), ".koe-session-bell svg")).toBeDefined();
    expect(one(row(m, OWN_MAIN), ".koe-ui-status-dot").getAttribute("aria-label")).toBe("En marcha");
  });

  it("moves the focus between rows with the arrows, across projects and engines, and selects with Enter", async () => {
    const m = await mount();
    const order = all(m.container, ".koe-session-row").map((r) => r.dataset["ref"]);
    expect(order).toEqual([refKey(OWN_MAIN), refKey(OWN_TESTS), refKey(sessionRef(OWN_ENGINE_ID, S_WEB)), refKey(OWN_LOOSE), refKey(REMOTE_API)]);
    row(m, OWN_MAIN).focus();
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row(m, OWN_TESTS));
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row(m, REMOTE_API));
    // At the last row it stays.
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement).toBe(row(m, REMOTE_API));
    fireEvent.keyDown(document.activeElement!, { key: "ArrowUp" });
    expect(document.activeElement).toBe(row(m, OWN_LOOSE));
    fireEvent.keyDown(document.activeElement!, { key: "Enter" });
    expect(m.app.navigation.state.value.selected).toEqual(OWN_LOOSE);
    expect(row(m, OWN_LOOSE).getAttribute("aria-current")).toBe("true");
  });

  it("shows a localized empty state with no engine at all, and no errors", async () => {
    const client = new ClientStore(new StateValue<readonly EngineLinkEntry[]>([]));
    const base = await twoEngines();
    const m = await mount({ engines: { ...base, client, dispatcher: new ClientDispatcher(client) } });
    expect(one(m.container, ".koe-sidebar-groups").textContent).toBe("Ningún motor disponible");
    expect(m.container.querySelector(".koe-engine-group")).toBeNull();
    expect(m.log).toEqual([]);
  });

  it("lets a feature replace the row and the body of a group, each with its context", async () => {
    const rows = feature("test-rows", { views: [viewOverride("sidebar.sessionRow", ({ ref }) => <RowOfTest sessionRef={ref} />)] });
    const m = await mount({ features: [rows] });
    expect(textsOf(group(m, REMOTE), "[data-test-row]")).toEqual([`fila ${refKey(REMOTE_API)} remote api`]);
    expect(all(m.container, "[data-test-row]")).toHaveLength(5);
    expect(m.container.querySelector(".koe-session-row")).toBeNull();
    cleanup();

    const body = feature("test-body", { views: [viewOverride("sidebar.engineGroupBody", ({ engineId }) => <p data-test-body="">{`cuerpo ${engineId}`}</p>)] });
    const replaced = await mount({ features: [body] });
    expect(textsOf(replaced.container, "[data-test-body]")).toEqual(["cuerpo own", "cuerpo engine-b"]);
    expect(replaced.container.querySelector(".koe-session-group")).toBeNull();
    // The group's name and state are still the shell's.
    expect(textsOf(replaced.container, ".koe-engine-name")).toEqual(["Este equipo", "Servidor"]);
  });

  it("keeps the shell's row when the one that replaces it fails to paint", async () => {
    const broken = feature("test-rows", {
      views: [
        viewOverride("sidebar.sessionRow", () => {
          throw new Error("row exploded");
        }),
      ],
    });
    const m = await mount({ features: [broken] });
    expect(textsOf(group(m, REMOTE), ".koe-session-name")).toEqual(["remote api"]);
    expect(m.log.some((entry) => entry.event === "contribution_failed" && entry.fields["what"] === "view:sidebar.sessionRow")).toBe(true);
  });

  it("changes its width with the divider, and remembers it", async () => {
    const files = new MemoryFiles();
    const m = await mount({ files });
    const divider = m.getByRole("separator", { name: "Ancho de la barra lateral" });
    expect(divider.getAttribute("aria-valuenow")).toBe("240");
    expect(divider.getAttribute("aria-valuemin")).toBe("200");
    expect(divider.getAttribute("aria-valuemax")).toBe("320");
    fireEvent.keyDown(divider, { key: "ArrowRight" });
    fireEvent.keyDown(divider, { key: "ArrowRight" });
    expect(one(m.container, ".koe-window-sidebar").style.width).toBe("272px");

    fireEvent.mouseDown(divider, { button: 0, clientX: 272 });
    fireEvent.mouseMove(window, { clientX: 300 });
    fireEvent.mouseUp(window);
    fireEvent.mouseMove(window, { clientX: 250 });
    expect(one(m.container, ".koe-window-sidebar").style.width).toBe("300px");

    // Dragging past the range stops at 320, the Mac's widest sidebar.
    fireEvent.mouseDown(divider, { button: 0, clientX: 300 });
    fireEvent.mouseMove(window, { clientX: 700 });
    fireEvent.mouseUp(window);
    expect(one(m.container, ".koe-window-sidebar").style.width).toBe("320px");
    fireEvent.mouseDown(divider, { button: 0, clientX: 320 });
    fireEvent.mouseMove(window, { clientX: 300 });
    fireEvent.mouseUp(window);

    await m.stores.flush();
    expect(files.json("store/shell.json")).toEqual({ sidebarWidth: 300 });
    cleanup();
    const again = await mount({ files, engines: m.engines });
    expect(one(again.container, ".koe-window-sidebar").style.width).toBe("300px");
  });
});

const groupIds = (m: Mounted): (string | undefined)[] => all(m.container, ".koe-engine-group").map((g) => g.dataset["engineId"]);
const showList = (m: Mounted, list: "projects" | "active" | "inbox"): void => act(() => m.app.navigation.setSidebarList(list));

/** Two engines with nothing to list: each one's lists come empty. */
async function twoEmptyEngines() {
  const engines = await twoEngines({ connectRemote: false });
  await act(async () => engines.own.link.drop());
  for (const each of [engines.own, engines.remote]) {
    each.host.projects = [];
    each.host.sessions = [];
  }
  await act(async () => {
    engines.own.link.connect();
    engines.remote.link.connect({ transport: "tcp" });
  });
  return engines;
}

describe("several engines in the sidebar, as the Mac's", () => {
  it("no engine filter over the lists, in any list: each group's header already says whose it is", async () => {
    const m = await mount();
    for (const list of ["projects", "active", "inbox"] as const) {
      showList(m, list);
      expect(m.container.querySelector(".koe-engine-filter"), list).toBeNull();
      expect(m.container.querySelector("[data-engine-filter]"), list).toBeNull();
    }
    showList(m, "projects");
    expect(groupIds(m)).toEqual([OWN_ENGINE_ID, REMOTE]);
  });

  it("shows each computer's symbol, title and name in the header", async () => {
    const m = await mount();
    const icons = all(m.container, ".koe-engine-header .koe-engine-icon");
    expect(icons.map((icon) => one(icon, "svg").getAttribute("data-icon"))).toEqual(["desktopcomputer", "server.rack"]);
    // This computer's says so under the pointer, which tells it apart from a remote engine of the same name.
    expect(icons.map((icon) => icon.getAttribute("title"))).toEqual(["Este equipo", null]);
    expect(textsOf(m.container, ".koe-engine-header")).toEqual(["Este equipo", "Servidor"]);
  });

  it("this computer's symbol is a laptop or a desktop as its engine says, and a desktop while it says none; a remote engine's is a server", async () => {
    const symbols = (m: Mounted): (string | null)[] => all(m.container, ".koe-engine-header .koe-engine-icon svg").map((svg) => svg.getAttribute("data-icon"));
    for (const [own, symbol] of [
      ["laptop", "laptopcomputer"],
      ["desktop", "desktopcomputer"],
      [undefined, "desktopcomputer"],
    ] as const) {
      const engines = await twoEngines({ machines: { ...(own === undefined ? {} : { own }), remote: "laptop" } });
      const m = await mount({ engines });
      expect(symbols(m), String(own)).toEqual([symbol, "server.rack"]);
      // Still this computer, under the pointer, whatever its symbol.
      expect(one(m.container, ".koe-engine-header .koe-engine-icon").getAttribute("title")).toBe("Este equipo");
      // What the engine said stays while it is not connected.
      await act(async () => engines.own.link.drop());
      await m.settle();
      expect(symbols(m), `${String(own)}, dropped`).toEqual([symbol, "server.rack"]);
      cleanup();
    }
  });

  it("an engine with a colour tints only its header's symbol", async () => {
    const engines = await twoEngines();
    engines.entries.set(engines.entries.value.map((entry) => (entry.engineId === REMOTE ? { ...entry, color: "purple" } : entry)));
    const m = await mount({ engines });
    const tag = one(group(m, REMOTE), ".koe-engine-tag");
    expect(tag.dataset["color"]).toBe("purple");
    expect(tag.style.getPropertyValue("--koe-engine-tint")).not.toBe("");
  });

  it("with nothing in any engine, one «Sin sesiones activas» under every header, never one per engine; «Sin sesiones» in the projects", async () => {
    const engines = await twoEmptyEngines();
    const m = await mount({ engines });
    await m.settle();
    const groups = one(m.container, ".koe-sidebar-groups");
    showList(m, "active");
    expect(groupIds(m)).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(all(m.container, ".koe-engine-header")).toHaveLength(2);
    const once = (text: string) => {
      expect(textsOf(groups, ".koe-empty")).toEqual([text]);
      expect(all(m.container, ".koe-engine-group .koe-empty")).toHaveLength(0);
      expect(groups.lastElementChild?.classList.contains("koe-empty"), "under the groups").toBe(true);
      // Apart from the last group as the groups are from each other, so it is not read as the last engine's.
      expect(groups.lastElementChild?.classList.contains("koe-sidebar-empty")).toBe(true);
    };
    once("Sin sesiones activas");
    act(() => engines.remote.link.drop());
    await m.settle();
    showList(m, "projects");
    once("Sin sesiones");
  });

  it("an engine with nothing beside one with sessions shows only its header: no empty text at all", async () => {
    const engines = await twoEngines({ connectRemote: false });
    engines.remote.host.projects = [];
    engines.remote.host.sessions = [];
    await act(async () => void engines.remote.link.connect({ transport: "tcp" }));
    const m = await mount({ engines });
    await m.settle();
    expect(groupIds(m)).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(all(m.container, ".koe-empty")).toHaveLength(0);
    expect(textsOf(group(m, REMOTE), ".koe-engine-header")).toEqual(["Servidor"]);
  });

  it("the foot engine is this computer's, else the registry's first", async () => {
    const engines = await twoEngines();
    const state = () => engines.client.state.value;
    expect(footEngine(state())?.engineId).toBe(OWN_ENGINE_ID);
    engines.entries.set([...engines.entries.value].reverse());
    expect(footEngine(state())?.engineId, "this computer's wherever it is in the registry").toBe(OWN_ENGINE_ID);
    engines.entries.set(engines.entries.value.filter((entry) => entry.engineId === REMOTE));
    expect(footEngine(state())?.engineId, "without this computer's engine").toBe(REMOTE);
  });

  const fold = (m: Mounted, engineId: string): HTMLElement => one(group(m, engineId), '.koe-engine-header[data-card] [data-action="fold-engine"]');

  it("a click anywhere on a card folds it, but on the notice of an engine without connection; its arrow is the only button for it", async () => {
    const m = await mount({ features: [explanationFeature()] });
    const card = () => one(group(m, REMOTE), ".koe-engine-header");
    const folded = () => fold(m, REMOTE).getAttribute("aria-expanded") === "false";
    let expected = false;
    const press = (selector?: string) => {
      fireEvent.click(selector === undefined ? card() : one(card(), selector));
      return folded();
    };
    for (const part of [undefined, ".koe-engine-icon", ".koe-engine-name", ".koe-engine-dot", ".koe-engine-fold", ".koe-engine-fold .koe-icon"]) {
      expected = !expected;
      expect(press(part), part ?? "the card itself").toBe(expected);
    }
    expect(all(card(), "button, [role=button]")).toHaveLength(1);

    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(press(".koe-engine-name"), "the notice does not fold").toBe(false);
    expect(explanation(m, REMOTE)).not.toBeNull();
    expect(press(".koe-engine-dot")).toBe(true);
    expect(press()).toBe(false);
    expect(explanation(m, REMOTE), "nor does the rest press the notice").not.toBeNull();
  });

  it("each engine's card folds its own projects with its arrow, says so to a screen reader, and stays so after a restart", async () => {
    const m = await mount();
    const rows = (engineId: string) => all(group(m, engineId), ".koe-session-row").length;
    const own = rows(OWN_ENGINE_ID);
    expect(Math.min(own, rows(REMOTE))).toBeGreaterThan(0);
    const arrow = fold(m, REMOTE);
    expect(arrow.tagName, "a button: the keyboard reaches it").toBe("BUTTON");
    expect([arrow.getAttribute("aria-label"), arrow.getAttribute("aria-expanded")]).toEqual(["Plegar Servidor", "true"]);
    expect(document.getElementById(arrow.getAttribute("aria-controls")!)).toBe(one(group(m, REMOTE), ".koe-engine-body"));

    fireEvent.click(arrow);
    expect([rows(OWN_ENGINE_ID), rows(REMOTE)]).toEqual([own, 0]);
    // The card after a folded one is close to it; after an unfolded one's rows, apart (styles.css).
    expect([OWN_ENGINE_ID, REMOTE].map((id) => group(m, id).hasAttribute("data-folded"))).toEqual([false, true]);
    expect([fold(m, REMOTE).getAttribute("aria-label"), fold(m, REMOTE).getAttribute("aria-expanded")]).toEqual(["Desplegar Servidor", "false"]);
    // In «Activas» too, and on the next launch.
    showList(m, "active");
    expect(rows(REMOTE)).toBe(0);
    expect(new Navigation(m.stores.store(SHELL_STORE_ID)).state.value.foldedEngines).toEqual([REMOTE]);

    fireEvent.click(fold(m, REMOTE));
    showList(m, "projects");
    expect(rows(REMOTE)).toBeGreaterThan(0);
  });

  it("an engine alone has no card and never folds, though it was folded among several", async () => {
    const m = await mount();
    fireEvent.click(fold(m, OWN_ENGINE_ID));
    act(() => m.engines.entries.set(m.engines.entries.value.filter((entry) => entry.engineId === OWN_ENGINE_ID)));
    await m.settle();
    expect(m.container.querySelector("[data-card], [data-action='fold-engine']")).toBeNull();
    expect(all(group(m, OWN_ENGINE_ID), ".koe-session-row").length).toBeGreaterThan(0);
  });

  it("a folded card carries the bell of a session it hides that waits for the user; unfolded, the row has it", async () => {
    const m = await mountWaiting();
    const bells = (engineId: string) => all(group(m, engineId), ".koe-engine-header .koe-session-bell").length;
    expect(bells(OWN_ENGINE_ID)).toBe(0);
    fireEvent.click(fold(m, REMOTE));
    fireEvent.click(fold(m, OWN_ENGINE_ID));
    expect([bells(OWN_ENGINE_ID), bells(REMOTE)]).toEqual([1, 0]);
  });

  it("a folded card has no bell that no row has once unfolded, and has that of a session that finished unseen", async () => {
    const m = await mountWaiting();
    const waits = async (reason: "permission" | "question" | "blocked" | "escalation" | null) => {
      const alerts = reason === null ? [] : [KoeWireFixtures.alert(reason, { reason, sessionId: SHARED, ...(reason === "escalation" ? { decisionId: "d1" } : {}) })];
      act(() => m.engines.own.link.current.emit(KoeWire.waitingChanged(alerts)));
      await m.settle();
    };
    const turn = async (activity: "working" | "idle") => {
      const session = m.app.client.state.value.session(OWN_MAIN)!;
      act(() => m.engines.own.link.current.emit(KoeWire.upsert({ ...session, rev: session.rev + 1, activity })));
      await m.settle();
    };
    /** The bells of the unfolded card's header and rows, then of the folded card. */
    const bells = async () => {
      const count = (selector: string) => all(group(m, OWN_ENGINE_ID), `${selector} .koe-session-bell`).length;
      const open = [count(".koe-engine-header"), count(".koe-session-row")];
      fireEvent.click(fold(m, OWN_ENGINE_ID));
      await m.settle();
      const folded = count(".koe-engine-header");
      fireEvent.click(fold(m, OWN_ENGINE_ID));
      await m.settle();
      return [...open, folded];
    };
    for (const reason of ["permission", "question", "blocked"] as const) {
      await waits(reason);
      expect(await bells(), reason).toEqual([0, 1, 1]);
    }
    await waits("escalation");
    expect(await bells(), "Koe's question").toEqual([0, 0, 0]);
    await waits(null);
    await turn("working");
    expect(await bells(), "working").toEqual([0, 0, 0]);
    await turn("idle");
    expect(await bells(), "finished").toEqual([0, 1, 1]);
    select(m, OWN_MAIN);
    expect(await bells(), "opened").toEqual([0, 0, 0]);
  });
});

function RowOfTest({ sessionRef: ref }: { sessionRef: SessionRef }) {
  const s = useSession(ref);
  return <span data-test-row="">{`fila ${refKey(ref)} ${s?.name ?? ""}`}</span>;
}

describe("the session view", () => {
  it("shows the registered tabs in the order of the Mac's SessionTab, whatever order they were registered in", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    expect(all(m.container, '[role="tab"]').map((t) => t.dataset["tab"])).toEqual(["agent", "files", "git", "plan"]);
    // Icons only: the name is the accessible name, and the tooltip starts with it (then the split gestures).
    expect(tabNames(m)).toEqual(["Agente", "Archivos (prueba)", "Git (prueba)", "Plan (prueba)"]);
    expect(all(m.container, '[role="tab"]').map((t) => t.title.split(" — ")[0])).toEqual(["Agente", "Archivos (prueba)", "Git (prueba)", "Plan (prueba)"]);
    expect(textsOf(m.container, '[role="tab"]')).toEqual(["", "", "", ""]);
    expect(SESSION_TABS.indexOf("files")).toBeLessThan(SESSION_TABS.indexOf("git"));
    expect(m.getByRole("tablist", { name: "Pestañas de la sesión" })).toBeDefined();
    expect(tabButton(m, "agent").getAttribute("aria-selected")).toBe("true");
  });

  it("hides the project's tabs on a session without a project", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_LOOSE);
    expect(all(m.container, '[role="tab"]').map((t) => t.dataset["tab"])).toEqual(["agent", "files", "git"]);
    select(m, OWN_MAIN);
    expect(all(m.container, '[role="tab"]').map((t) => t.dataset["tab"])).toContain("plan");
  });

  it("hides a tab that says it is not available for the session, asking canCall", async () => {
    const asked: string[] = [];
    const tabs = feature(
      "test-tabs",
      {
        tabs: [
          testTab("files", "test_files", {
            available: ({ ref, canCall }) => {
              asked.push(refKey(ref));
              return ref.engineId === REMOTE && canCall(ref.engineId, "session.list");
            },
          }),
        ],
      },
    );
    const m = await mount({ features: [tabs] });
    select(m, OWN_MAIN);
    expect(all(m.container, '[role="tab"]').map((t) => t.dataset["tab"])).toEqual(["agent"]);
    select(m, REMOTE_API);
    expect(all(m.container, '[role="tab"]').map((t) => t.dataset["tab"])).toEqual(["agent", "files"]);
    expect(asked).toContain(refKey(OWN_MAIN));
  });

  it("splits the focused panel from the rail's menu, to the right and then below: the three are seen at once", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    expect(panels(m)).toEqual(["agent"]);
    expect(session(m).querySelector('[role="separator"]')).toBeNull();

    tabMenu(m, "files", "Dividir a la derecha");
    expect(panels(m)).toEqual(["agent", "files"]);
    // Files has the focus now: «Dividir abajo» splits its panel.
    tabMenu(m, "git", "Dividir abajo");
    expect(panels(m)).toEqual(["agent", "files", "git"]);

    // The agent on the left; Files and Git stacked on the right.
    const outer = one(session(m), ".koe-panels > .koe-split");
    expect(outer.dataset["axis"]).toBe("horizontal");
    const [left, right] = all(outer, ":scope > .koe-split-pane");
    expect(left?.querySelector('[data-panel="0"]')).not.toBeNull();
    const stacked = one(right as HTMLElement, ":scope > .koe-split");
    expect(stacked.dataset["axis"]).toBe("vertical");
    expect(all(stacked, '.koe-panel').map((p) => p.dataset["panel"])).toEqual(["1", "2"]);

    // Each panel paints its tab with the selected SessionRef.
    expect(one(session(m), '[data-content="files"]').textContent).toBe(`files:${refKey(OWN_MAIN)}`);
    expect(one(session(m), '[data-content="git"]').textContent).toBe(`git:${refKey(OWN_MAIN)}`);
    expect(one(session(m), '[data-field="session"]').textContent).toBe("app main");
    expect(tabButton(m, "files").dataset["panel"]).toBe("1");
    expect(m.getByRole("group", { name: "Git (prueba)" }).dataset["panel"]).toBe("2");
  });

  it("splits and closes the panels from the rail's menu, as the Mac: «Dividir…» beside the focused panel, «Cerrar panel» the tab's", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    tabMenu(m, "files", "Dividir a la derecha");
    tabMenu(m, "git", "Dividir abajo");
    expect(panels(m)).toEqual(["agent", "files", "git"]);

    // Choosing in the bar a tab that is in another panel activates it there, with that panel's focus: no swap.
    fireEvent.click(tabButton(m, "files"));
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    expect(tabButton(m, "files").dataset["state"]).toBe("selected");

    // «Cerrar panel» on the first tab closes its panel like any other: the column on the right takes its room.
    tabMenu(m, "agent", "Cerrar panel");
    expect(panels(m)).toEqual(["files", "git"]);
    // «Dividir a la izquierda» splits the focused panel, Files, whichever it is.
    expect(tabButton(m, "files").dataset["state"]).toBe("selected");
    tabMenu(m, "agent", "Dividir a la izquierda");
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    expect(tabButton(m, "agent").dataset["state"]).toBe("selected");
    tabMenu(m, "git", "Cerrar panel");
    tabMenu(m, "files", "Cerrar panel");
    expect(panels(m)).toEqual(["agent"]);
    expect(session(m).querySelector('[role="separator"]')).toBeNull();
    tabMenu(m, "git", "Dividir arriba");
    expect(panels(m)).toEqual(["git", "agent"]);
    expect(one(session(m), ".koe-panels > .koe-split").dataset["axis"]).toBe("vertical");
  });

  it("offers in a tab's menu what the Mac's does: «Dividir…» toward the four edges, «Cerrar panel» for a tab on screen with two panels; disabled where it changes nothing or does not fit", async () => {
    // 1000 px of room across, 300 down: two panels fit side by side, never one over another (the agent's 200 and Files'
    // 160, or Files' 160 and Git's 160, need more than 300 with the divider).
    sizePanels(1000, 300);
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    /** The menu's texts, a disabled entry in brackets. */
    const textOf = (entry: ContextMenuEntry): string[] => {
      if (entry.kind === "submenu") return [`${entry.text}: ${entry.items.flatMap(textOf).join(", ")}`];
      return entry.kind === "item" ? [entry.enabled === false ? `(${entry.text})` : entry.text] : [];
    };
    const items = (id: SessionTabId): string[] => {
      nativeMenu(m).dismiss();
      fireEvent.contextMenu(tabButton(m, id));
      return (nativeMenu(m).last?.entries ?? []).flatMap(textOf);
    };
    const ACROSS = ["Dividir a la izquierda", "Dividir a la derecha", "(Dividir arriba)", "(Dividir abajo)"];
    const NONE = ["(Dividir a la izquierda)", "(Dividir a la derecha)", "(Dividir arriba)", "(Dividir abajo)"];
    /** The submenu of the whole window, with its four entries. */
    const whole = (sides: string[]): string => `Toda la ventana: ${sides.join(", ")}`;
    // The agent alone: splitting it beside itself changes nothing, and there is no panel to close.
    expect(items("agent")).toEqual(NONE);
    expect(items("files")).toEqual(ACROSS);
    // The window draws it with the app's menu piece.
    expect(nativeMenu(m).isDrawn()).toBe(true);
    nativeMenu(m).dismiss();

    tabMenu(m, "files", "Dividir a la derecha");
    expect(openMenu()).toBeNull();
    // Files has the focus: its own tab changes nothing there; the agent and Git fit beside its ~500 px.
    // The whole window takes each where it is not already, left or right: Files takes the right side, the agent the left.
    expect(items("files")).toEqual([...NONE, whole(["Dividir a la izquierda", "(Dividir a la derecha)", "(Dividir arriba)", "(Dividir abajo)"]), "Cerrar panel"]);
    expect(items("agent")).toEqual([...ACROSS, whole(["(Dividir a la izquierda)", "Dividir a la derecha", "(Dividir arriba)", "(Dividir abajo)"]), "Cerrar panel"]);
    expect(items("git")).toEqual([...ACROSS, whole(ACROSS)]);
    nativeMenu(m).dismiss();
    tabMenu(m, "git", "Dividir a la derecha");
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    // Beside Git's ~333 px the plan's 240 do not fit, but beside the three (963 across) they do; Git's panel still closes.
    expect(items("git")).toEqual([...NONE, whole(["Dividir a la izquierda", "(Dividir a la derecha)", "(Dividir arriba)", "(Dividir abajo)"]), "Cerrar panel"]);
    expect(items("plan")).toEqual([...NONE, whole(ACROSS)]);
    nativeMenu(m).dismiss();
  });

  it("moves the dividers, with the keyboard and by dragging, within the panels' minimums in pixels, and keeps them when let go", async () => {
    // 1000 px of room across, 600 down (a divider of 1 px in each split).
    sizePanels(1001, 601);
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    tabMenu(m, "files", "Dividir a la derecha");
    tabMenu(m, "git", "Dividir abajo");
    const dividers = within(session(m)).getAllByRole("separator");
    expect(dividers.map((d) => d.getAttribute("aria-orientation"))).toEqual(["vertical", "horizontal"]);
    const [columns, rows] = dividers as [HTMLElement, HTMLElement];
    expect(columns.getAttribute("aria-valuenow")).toBe("50");
    // The saved shares: the main panel's of the width, and the right panel's of the right column's height.
    const shares = (): [number, number] => {
      const root = m.app.navigation.layout(OWN_MAIN)?.root;
      const right = root?.type === "split" ? root.children[1] : undefined;
      return [root?.type === "split" ? (root.sizes[0] ?? 0) : 0, right?.type === "split" ? (right.sizes[0] ?? 0) : 0];
    };

    // An arrow moves a divider 5 % of its split's room.
    fireEvent.keyDown(columns, { key: "ArrowRight" });
    fireEvent.keyDown(rows, { key: "ArrowUp" });
    expect(shares()[0]).toBeCloseTo(0.55);
    expect(shares()[1]).toBeCloseTo(0.45);
    // As far as the minimums: the column keeps Git's 240 px across, Git its 160 px down.
    fireEvent.keyDown(columns, { key: "End" });
    expect(shares()[0]).toBeCloseTo(0.76);
    expect(columns.getAttribute("aria-valuenow")).toBe("76");
    fireEvent.keyDown(rows, { key: "Home" });
    expect(shares()[1]).toBeCloseTo(160 / 600);
    expect(rows.getAttribute("aria-valuenow")).toBe("27");
    expect([columns, rows].map((d) => [d.getAttribute("aria-valuemin"), d.getAttribute("aria-valuemax")])).toEqual([
      ["28", "76"],
      ["27", "73"],
    ]);

    // Dragging: the pointer's place within the panes is the new share, drawn while it moves and kept when let go.
    const outer = one(session(m), ".koe-panels > .koe-split");
    outer.getBoundingClientRect = () => ({ left: 100, top: 0, width: 1001, height: 601, right: 1101, bottom: 601, x: 100, y: 0, toJSON: () => ({}) });
    const [primaryPane, rightPane] = all(outer, ":scope > .koe-split-pane") as [HTMLElement, HTMLElement];
    fireEvent.mouseDown(columns, { button: 0, clientX: 900 });
    fireEvent.mouseMove(window, { clientX: 500 });
    expect(primaryPane.style.flexGrow).toBe("0.4");
    expect(shares()[0]).toBeCloseTo(0.76);
    // Past the agent's 280 px it stops.
    fireEvent.mouseMove(window, { clientX: 110 });
    expect(primaryPane.style.flexGrow).toBe("0.28");
    fireEvent.mouseUp(window);
    expect(shares()[0]).toBeCloseTo(0.28);
    fireEvent.mouseMove(window, { clientX: 700 });
    expect(shares()[0]).toBeCloseTo(0.28);

    expect(primaryPane.style.flexGrow).toBe("0.28");
    expect(rightPane.style.flexGrow).toBe("0.72");
  });

  it("each session recovers its main tab, its panels and its proportions when coming back to it", async () => {
    sizePanels(1001, 601);
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    tabMenu(m, "files", "Dividir a la derecha");
    tabMenu(m, "git", "Dividir abajo");
    fireEvent.keyDown(within(session(m)).getAllByRole("separator")[0] as HTMLElement, { key: "End" });

    select(m, REMOTE_API);
    expect(panels(m)).toEqual(["agent"]);
    fireEvent.click(tabButton(m, "git"));
    expect(panels(m)).toEqual(["git"]);
    expect(one(session(m), '[data-content="git"]').textContent).toBe(`git:${refKey(REMOTE_API)}`);

    select(m, OWN_MAIN);
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    expect((within(session(m)).getAllByRole("separator")[0] as HTMLElement).getAttribute("aria-valuenow")).toBe("76");
    select(m, REMOTE_API);
    expect(panels(m)).toEqual(["git"]);
  });

  it("recovers the selection and every layout after closing and opening the app", async () => {
    sizePanels(1001, 601);
    const files = new MemoryFiles();
    const first = await mount({ features: [tabsFeature()], files });
    select(first, REMOTE_API);
    fireEvent.click(tabButton(first, "git"));
    select(first, OWN_MAIN);
    tabMenu(first, "files", "Dividir a la derecha");
    tabMenu(first, "git", "Dividir abajo");
    fireEvent.keyDown(within(session(first)).getAllByRole("separator")[1] as HTMLElement, { key: "Home" });
    await first.stores.flush();
    cleanup();

    const second = await mount({ features: [tabsFeature()], files, engines: first.engines });
    expect(session(second).dataset["ref"]).toBe(refKey(OWN_MAIN));
    expect(all(second.container, '.koe-session-row[data-selected="true"]').map((r) => r.dataset["ref"])).toEqual([refKey(OWN_MAIN)]);
    expect(panels(second)).toEqual(["agent", "files", "git"]);
    expect((within(session(second)).getAllByRole("separator")[1] as HTMLElement).getAttribute("aria-valuenow")).toBe("27");
    select(second, REMOTE_API);
    expect(panels(second)).toEqual(["git"]);
  });

  it("opens Agent in place of a saved tab that nobody registers any more", async () => {
    const files = new MemoryFiles({
      "store/shell.json": JSON.stringify({ selected: refKey(OWN_MAIN), layouts: { [refKey(OWN_MAIN)]: { version: 1, root: { type: "split", axis: "horizontal", children: [leaf(1, "runs"), leaf(2, "files")], sizes: [0.6, 0.4] }, focus: 1 } } }),
    });
    const m = await mount({ features: [tabsFeature()], files });
    expect(panels(m)).toEqual(["agent", "files"]);
    expect(one(session(m), '[data-field="session"]').textContent).toBe("app main");
    cleanup();
    // Nobody registers Files either: its panel closes instead of showing Agent twice.
    const bare = await mount({ files, engines: m.engines });
    expect(panels(bare)).toEqual(["agent"]);
  });

  it("paints nothing in the centre while the selected session is not in the state, and shows it when it arrives", async () => {
    const late = sessionRef(REMOTE, "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee");
    const files = new MemoryFiles({ "store/shell.json": JSON.stringify({ selected: refKey(late) }) });
    const m = await mount({ files });
    expect(session(m).dataset["empty"]).toBe("pick_session");
    // The empty state, and no rail or panel yet.
    expect(within(session(m)).getByText("Ninguna sesión seleccionada")).toBeDefined();
    expect(session(m).querySelector('[role="tablist"], .koe-panel')).toBeNull();
    await act(async () => m.engines.remote.link.current.emit(KoeWire.upsert(KoeWireFixtures.session(late.sessionId, { name: "late one" }))));
    await m.settle();
    expect(session(m).dataset["ref"]).toBe(refKey(late));
    expect(one(session(m), '[data-field="session"]').textContent).toBe("late one");
  });

  it("without the other tasks' screens the Agent tab shows the session's name, project, engine and state, and nothing empty", async () => {
    const m = await mount();
    select(m, OWN_MAIN);
    expect(all(m.container, '[role="tab"]').map((t) => t.dataset["tab"])).toEqual(["agent"]);
    const agent = m.getByRole("group", { name: "Agente" });
    expect(textsOf(agent, "dt")).toEqual(["Sesión", "Proyecto", "Motor", "Estado"]);
    expect(textsOf(agent, "dd")).toEqual(["app main", "koecode app", "Este equipo", "Respuesta sin leer"]);
    // No empty tab, panel or slot, and no filler text.
    expect(all(session(m), '.koe-panel')).toHaveLength(1);
    expect(session(m).querySelector(".koe-slot")).toBeNull();
    for (const element of all(session(m), "p, dd, dt, span, button:not([role='tab'])")) expect(element.textContent).not.toBe("");
    // The rail's tabs are icons named by their tooltip.
    for (const tab of all(session(m), '[role="tab"]')) expect(tab.getAttribute("aria-label")).not.toBe("");

    select(m, OWN_TESTS);
    expect(textsOf(m.getByRole("group", { name: "Agente" }), "dd")).toEqual(["app tests", "koecode app", "Este equipo", "Parado"]);
    select(m, OWN_LOOSE);
    expect(textsOf(m.getByRole("group", { name: "Agente" }), "dt")).toEqual(["Sesión", "Motor", "Estado"]);
    expect(textsOf(m.getByRole("group", { name: "Agente" }), "dd")).toEqual(["scratch", "Este equipo", "Listo"]);

    select(m, REMOTE_API);
    expect(one(session(m), '[data-field="engine"]').textContent).toBe("Servidor");
    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(one(session(m), '[data-field="engine"]').textContent).toBe("Servidor: Sin conexión con el motor: No se puede conectar con el motor");
  });

  it("uses the Agent tab a feature registers instead of the shell's minimal one", async () => {
    const chat = feature("sessions", { tabs: [testTab("agent", "agent", { icon: "sparkles" })] });
    const m = await mount({ features: [chat] });
    select(m, OWN_MAIN);
    expect(all(m.container, '[role="tab"]').map((t) => t.dataset["tab"])).toEqual(["agent"]);
    expect(one(session(m), '[data-content="agent"]').textContent).toBe(`agent:${refKey(OWN_MAIN)}`);
    expect(session(m).querySelector(".koe-session-summary")).toBeNull();
  });

  it("a tab that fails to paint leaves its panel empty and the rest working", async () => {
    const tabs = feature(
      "test-tabs",
      {
        tabs: [
          testTab("files", "test_files", {
            render: () => {
              throw new Error("files exploded");
            },
          }),
          testTab("git", "test_git"),
        ],
      },
    );
    const m = await mount({ features: [tabs] });
    select(m, OWN_MAIN);
    tabMenu(m, "files", "Dividir a la derecha");
    expect(panels(m)).toEqual(["agent", "files"]);
    // The panel holds its view's host, empty: the view failed to paint.
    expect(one(session(m), 'section[data-panel="1"] .koe-panel-body > .koe-panel-view').childElementCount).toBe(0);
    expect(m.log.map((entry) => entry.fields["what"])).toContain("tab:files");
    fireEvent.click(tabButton(m, "git"));
    expect(one(session(m), '[data-content="git"]')).toBeDefined();
  });
});

describe("the tab rail", () => {
  const badgeOf = (m: Mounted, id: SessionTabId): HTMLElement | null => tabButton(m, id).querySelector<HTMLElement>(".koe-ui-badge");
  const tintOf = (badge: HTMLElement | null): string | undefined => badge?.style.getPropertyValue("--koe-ui-tint");

  it("is a vertical column of icon tabs with the focused panel's one, the other panels' ones and the rest told apart", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    const rail = m.getByRole("tablist", { name: "Pestañas de la sesión" });
    expect(rail.getAttribute("aria-orientation")).toBe("vertical");
    expect(rail.parentElement).toBe(session(m));
    expect(rail.classList.contains("koe-session-rail")).toBe(true);
    tabMenu(m, "files", "Dividir a la derecha");
    // The new panel, not the first one, has the focus: its tab is the selected one, the agent's wears the accent.
    expect(tabButton(m, "files").dataset["state"]).toBe("selected");
    expect(tabButton(m, "agent").dataset["state"]).toBe("side");
    expect(tabButton(m, "git").hasAttribute("data-state")).toBe(false);
    // A click inside the agent's panel gives it the focus, and the rail follows.
    fireEvent.focusIn(one(session(m), '.koe-panel[data-tab="agent"] .koe-panel-body'));
    expect(tabButton(m, "agent").dataset["state"]).toBe("selected");
    expect(tabButton(m, "files").dataset["state"]).toBe("side");
    for (const tab of all(rail, '[role="tab"]')) expect(tab.querySelector("svg")).not.toBeNull();
    // The project's tabs go after the divider.
    expect(one(rail, ".koe-ui-tab-rail-separator").nextElementSibling?.firstElementChild).toBe(tabButton(m, "plan"));
  });

  it("shows each tab's badge, capped at 99, orange unless asked, blue on the shell, never on the focused panel's tab", async () => {
    const counts: Partial<Record<SessionTabId, number>> = { files: 0, git: 5, plan: 150, shell: 3 };
    const badge = (id: SessionTabId, tint?: "red") => () => ({ count: counts[id] ?? 0, tint });
    const tabs = feature(
      "test-tabs",
      {
        tabs: [
          testTab("files", "test_files", { badge: badge("files") }),
          testTab("git", "test_git", { badge: badge("git") }),
          testTab("plan", "test_plan", { projectTab: true, badge: badge("plan", "red") }),
          testTab("shell", "test_about", { badge: badge("shell") }),
        ],
      },
    );
    const m = await mount({ features: [tabs] });
    select(m, OWN_MAIN);
    expect(badgeOf(m, "files")).toBeNull();
    expect(badgeOf(m, "git")?.textContent).toBe("5");
    expect(tintOf(badgeOf(m, "git"))).toBe("var(--koe-system-orange)");
    expect(badgeOf(m, "plan")?.textContent).toBe("99");
    expect(tintOf(badgeOf(m, "plan"))).toBe("var(--koe-system-red)");
    expect(tintOf(badgeOf(m, "shell"))).toBe("var(--koe-system-blue)");
    expect(badgeOf(m, "agent")).toBeNull();
    // The focused panel's tab hides its badge; in another panel it shows it.
    fireEvent.click(tabButton(m, "git"));
    expect(badgeOf(m, "git")).toBeNull();
    fireEvent.click(tabButton(m, "agent"));
    tabMenu(m, "git", "Dividir a la derecha");
    expect(badgeOf(m, "git")).toBeNull();
    fireEvent.click(tabButton(m, "agent"));
    expect(badgeOf(m, "git")?.textContent).toBe("5");
  });

  it("repaints a badge when its tab's watch says it changed", async () => {
    let count = 1;
    const listeners = new Set<() => void>();
    const tabs = feature(
      "test-tabs",
      {
        tabs: [
          testTab("git", "test_git", {
            badge: () => ({ count }),
            watch: (_app, changed) => {
              listeners.add(changed);
              return () => listeners.delete(changed);
            },
          }),
        ],
      },
    );
    const m = await mount({ features: [tabs] });
    select(m, OWN_MAIN);
    expect(badgeOf(m, "git")?.textContent).toBe("1");
    count = 7;
    act(() => {
      for (const changed of listeners) changed();
    });
    expect(badgeOf(m, "git")?.textContent).toBe("7");
    count = 0;
    act(() => {
      for (const changed of listeners) changed();
    });
    expect(badgeOf(m, "git")).toBeNull();
  });

  it("moves the focus with the arrows and makes the focused tab the main one with Enter or Space", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    const rail = m.getByRole("tablist", { name: "Pestañas de la sesión" });
    // Base UI's tab list moves the focus a frame after the arrow.
    const arrow = async (key: string) => {
      fireEvent.keyDown(document.activeElement as HTMLElement, { key });
      await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    };
    tabButton(m, "agent").focus();
    await arrow("ArrowDown");
    expect(document.activeElement).toBe(tabButton(m, "files"));
    await arrow("ArrowDown");
    expect(document.activeElement).toBe(tabButton(m, "git"));
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Enter" });
    expect(panels(m)).toEqual(["git"]);
    expect(tabButton(m, "git").getAttribute("aria-selected")).toBe("true");
    await arrow("ArrowUp");
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: " " });
    expect(panels(m)).toEqual(["files"]);
    expect(all(rail, '[role="tab"]').filter((tab) => tab.tabIndex === 0)).toHaveLength(1);
  });

  it("opens the context menu with its icons, also from the keyboard at the tab, and does what is chosen", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    tabMenu(m, "files", "Dividir a la derecha");
    const git = tabButton(m, "git");
    fireEvent.contextMenu(git, { clientX: 30, clientY: 40 });
    const shown = nativeMenu(m).last;
    expect(shown?.point).toEqual({ x: 30, y: 40 });
    const splits = ["Dividir a la izquierda", "Dividir a la derecha", "Dividir arriba", "Dividir abajo"];
    const whole = ["Toda la ventana", ...splits];
    expect(nativeMenu(m).texts()).toEqual([...splits, ...whole]);
    for (const entry of shown?.entries ?? []) expect(entry.kind !== "separator" && entry.icon !== undefined).toBe(true);
    expect(nativeMenu(m).isDrawn()).toBe(true);
    nativeMenu(m).dismiss();

    git.focus();
    fireEvent.keyDown(git, { key: "F10", shiftKey: true });
    expect(nativeMenu(m).texts()).toEqual([...splits, ...whole]);
    act(() => nativeMenu(m).choose("split_down"));
    expect(panels(m)).toEqual(["agent", "files", "git"]);
    nativeMenu(m).dismiss();

    // The Menu key opens it too.
    fireEvent.keyDown(git, { key: "ContextMenu" });
    expect(nativeMenu(m).texts()).toEqual([...splits, ...whole, "Cerrar panel"]);
    nativeMenu(m).dismiss();

    // A right click (its pointer goes down first) after the keyboard's menu.
    fireEvent.pointerDown(tabButton(m, "git"));
    fireEvent.contextMenu(tabButton(m, "git"));
    expect(nativeMenu(m).texts()).toEqual([...splits, ...whole, "Cerrar panel"]);
    nativeMenu(m).dismiss();
    expect(panels(m)).toEqual(["agent", "files", "git"]);

    // The submenu's «Dividir abajo»: Plan below them all, across the whole window, and said as a new panel.
    fireEvent.contextMenu(tabButton(m, "plan"));
    act(() => nativeMenu(m).choose("window_down"));
    expect(panels(m)).toEqual(["agent", "files", "git", "plan"]);
    expect(one(session(m), ".koe-panels > .koe-split").dataset["axis"]).toBe("vertical");
    expect(one(session(m), '[aria-live="polite"]').textContent).toMatch(/^Panel nuevo: /);
  });

  it("gives no panel a header of its own, as the Mac: no swap or close buttons over a side panel", async () => {
    const m = await mount({ features: [tabsFeature()] });
    select(m, OWN_MAIN);
    tabMenu(m, "files", "Dividir a la derecha");
    tabMenu(m, "git", "Dividir abajo");
    for (const panel of ["0", "1", "2"]) {
      const section = one(session(m), `section[data-panel="${panel}"]`);
      expect(section.querySelector(":scope > .koe-ui-panel-header")).toBeNull();
      expect(within(section).queryByRole("button", { name: "Cerrar panel" })).toBeNull();
    }
    expect(session(m).querySelector('[aria-label="Intercambiar con el principal"]')).toBeNull();
  });

  it("shows the localized empty state in the centre while no session is selected", async () => {
    const m = await mount();
    expect(session(m).dataset["empty"]).toBe("pick_session");
    const empty = one(session(m), ".koe-ui-empty-state");
    expect(empty.textContent).toContain("Ninguna sesión seleccionada");
    expect(empty.textContent).toContain("Elige una sesión en la barra lateral o crea una nueva.");
    expect(empty.querySelector("svg")).not.toBeNull();
  });
});

describe("the named slots", () => {
  /** A contribution that writes its id and the context it got. */
  const mark = (id: string, ctx: unknown): React.ReactNode => <span data-mark={id}>{JSON.stringify(ctx)}</span>;

  /** One contribution in every slot of the window (and `sidebar.top`); the two slots a tab places are placed by a test tab, as the chat and the terminal do. */
  const everySlot = (): Feature =>
    feature(
      "test-slots",
      {
        slots: [
          slot("sidebar.header", { id: "new", order: 1, render: (ctx) => mark("header", ctx) }),
          slot("sidebar.top", { id: "inbox", order: 1, render: (ctx) => mark("top", ctx) }),
          slot("sidebar.engineFooter", { id: "koe", order: 1, render: (ctx) => mark("engineFooter", ctx) }),
          slot("sidebar.sessionRowAccessory", { id: "git", order: 1, render: (ctx) => mark("rowAccessory", ctx) }),
          slot("sidebar.footer", { id: "devices", order: 1, render: (ctx) => mark("footer", ctx) }),
          slot("session.projectBar", { id: "processes", order: 1, render: (ctx) => mark("projectBar", ctx) }),
          slot("session.aboveBar", { id: "waiting", order: 1, render: (ctx) => mark("aboveBar", ctx) }),
          slot("session.statusBar", { id: "state", order: 1, render: (ctx) => mark("statusBar", ctx) }),
          slot("session.chatTail", { id: "voice", order: 1, render: (ctx) => mark("chatTail", ctx) }),
          slot("session.terminalAccessory", { id: "voice", order: 1, render: (ctx) => mark("terminalAccessory", ctx) }),
        ],
        tabs: [
          testTab("shell", "test_files", {
            render: ({ ref }) => (
              <div data-content="shell">
                <Slot id="session.chatTail" ctx={{ ref }} />
                <Slot id="session.terminalAccessory" ctx={{ ref, terminalId: "term-1" }} />
              </div>
            ),
          }),
        ],
      },
    );

  const marks = (root: Element, id: string): unknown[] => all(root, `[data-mark="${id}"]`).map((element) => JSON.parse(element.textContent ?? "null") as unknown);

  it("paint each contribution in its place with the context of that place", async () => {
    const m = await mount({ features: [everySlot()] });
    select(m, OWN_MAIN);
    fireEvent.click(tabButton(m, "shell"));
    const sidebar = one(m.container, "nav.koe-sidebar");

    // Above the groups, and at the foot of the sidebar beside the Settings button: no context.
    expect(marks(sidebar, "top")).toEqual([{}]);
    expect(one(sidebar, '[data-slot="sidebar.top"]').compareDocumentPosition(one(sidebar, ".koe-sidebar-groups")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const footer = one(sidebar, ".koe-sidebar-footer");
    expect(marks(footer, "footer")).toEqual([{}]);
    expect(within(footer).getByRole("button", { name: "Ajustes" })).toBeDefined();

    // The sidebar's header, after its title: no context.
    expect(marks(one(sidebar, ":scope > .koe-sidebar-header"), "header")).toEqual([{}]);

    // Every engine's foot with its engineId, this computer's first, pinned under the list (outside its scroll) and above
    // the footer.
    const pinned = one(sidebar, ":scope > .koe-sidebar-pinned");
    expect(marks(pinned, "engineFooter")).toEqual([{ engineId: OWN_ENGINE_ID }, { engineId: REMOTE }]);
    expect(marks(one(sidebar, ".koe-sidebar-groups"), "engineFooter")).toEqual([]);
    expect(all(sidebar, ":scope > *").map((element) => element.className)).toEqual(["koe-sidebar-header", "koe-slot", "koe-sidebar-groups", "koe-sidebar-pinned", "koe-sidebar-footer"]);

    // Each row: its SessionRef.
    expect(marks(row(m, OWN_MAIN), "rowAccessory")).toEqual([{ ref: OWN_MAIN }]);
    expect(marks(row(m, REMOTE_API), "rowAccessory")).toEqual([{ ref: REMOTE_API }]);
    expect(marks(sidebar, "rowAccessory")).toHaveLength(5);

    // The project's bar: the project and its engine. The session's bar, the line above it and the tab's slots: the
    // SessionRef.
    expect(marks(session(m), "projectBar")).toEqual([{ engineId: OWN_ENGINE_ID, projectId: P_APP }]);
    expect(marks(session(m), "statusBar")).toEqual([{ ref: OWN_MAIN }]);
    expect(marks(session(m), "aboveBar")).toEqual([{ ref: OWN_MAIN }]);
    expect(marks(session(m), "chatTail")).toEqual([{ ref: OWN_MAIN }]);
    expect(marks(session(m), "terminalAccessory")).toEqual([{ ref: OWN_MAIN, terminalId: "term-1" }]);
    // As on the Mac: the rail on the left; to its right the panels, the line above the bars, the project bar and the
    // session's bar at the very bottom.
    expect(sessionParts(m)).toEqual(["tablist", "koe-session-content"]);
    expect(columnParts(m)).toEqual(["koe-panels", "session.aboveBar", "session.projectBar", "session.statusBar"]);

    // Another session, another context.
    select(m, REMOTE_API);
    expect(marks(session(m), "statusBar")).toEqual([{ ref: REMOTE_API }]);
    expect(marks(session(m), "projectBar")).toEqual([{ engineId: REMOTE, projectId: expect.any(String) }]);
    // A session without a project has no project bar.
    select(m, OWN_LOOSE);
    expect(session(m).querySelector('[data-slot="session.projectBar"]')).toBeNull();
    expect(marks(session(m), "statusBar")).toEqual([{ ref: OWN_LOOSE }]);
  });

  it("paint two contributions to the same slot in the order they declare", async () => {
    const late = feature("test-late", { slots: [slot("session.statusBar", { id: "voice", order: 30, render: () => mark("voice", 0) }), slot("session.statusBar", { id: "state", order: 10, render: () => mark("state", 0) })] });
    const early = feature("test-early", { slots: [slot("session.statusBar", { id: "git", order: 20, render: () => mark("git", 0) })] });
    const m = await mount({ features: [late, early] });
    select(m, OWN_MAIN);
    expect(all(one(session(m), '[data-slot="session.statusBar"]'), "[data-mark]").map((e) => e.dataset["mark"])).toEqual(["state", "git", "voice"]);
  });

  it("place the dock right under the panels, only for a session with a project", async () => {
    const dock = feature("test-dock", { slots: [slot("session.dock", { id: "processes", order: 1, render: (ctx) => mark("dock", ctx) })] });
    const m = await mount({ features: [dock] });
    select(m, OWN_MAIN);
    expect(marks(session(m), "dock")).toEqual([{ ref: OWN_MAIN, engineId: OWN_ENGINE_ID, projectId: P_APP }]);
    expect(columnParts(m)).toEqual(["koe-panels", "session.dock"]);
    // A session without a project has no dock.
    select(m, OWN_LOOSE);
    expect(session(m).querySelector('[data-slot="session.dock"]')).toBeNull();
    expect(columnParts(m)).toEqual(["koe-panels"]);
  });

  it("leave no dock when nobody contributes to it", async () => {
    const m = await mount({ features: [feature("test-status", { slots: [slot("session.statusBar", { id: "state", order: 1, render: () => mark("state", 0) })] })] });
    select(m, OWN_MAIN);
    expect(session(m).querySelector('[data-slot="session.dock"]')).toBeNull();
    expect(columnParts(m)).toEqual(["koe-panels", "session.statusBar"]);
  });

  it("take no space when nobody contributes", async () => {
    const m = await mount();
    select(m, OWN_MAIN);
    expect(m.container.querySelector(".koe-slot")).toBeNull();
    expect(m.container.querySelector("[data-slot]")).toBeNull();
    // Only the rail and the panels in the session; only the Settings button in the foot.
    expect(sessionParts(m)).toEqual(["tablist", "koe-session-content"]);
    expect(columnParts(m)).toEqual(["koe-panels"]);
    expect(one(m.container, ".koe-sidebar-footer").childElementCount).toBe(1);
  });

  it("lose only the contribution that throws while painting: it goes to the app's log and the window goes on", async () => {
    const broken = feature("test-broken", {
      slots: [
        slot("session.statusBar", {
          id: "explodes",
          order: 15,
          render: () => {
            throw new Error("status exploded");
          },
        }),
        slot("session.statusBar", { id: "state", order: 10, render: () => mark("state", 0) }),
        slot("session.statusBar", { id: "git", order: 20, render: () => mark("git", 0) }),
        slot("sidebar.sessionRowAccessory", { id: "fragile", order: 1, render: ({ ref }) => <Fragile sessionRef={ref} /> }),
      ],
    });
    const m = await mount({ features: [broken] });
    select(m, OWN_MAIN);

    expect(all(one(session(m), '[data-slot="session.statusBar"]'), "[data-mark]").map((e) => e.dataset["mark"])).toEqual(["state", "git"]);
    expect(m.log).toContainEqual({ event: "contribution_failed", fields: { what: "slot:session.statusBar/explodes", error: "Error: status exploded" } });
    // The one that fails inside its own component, on one row only: the other rows keep theirs.
    expect(m.log).toContainEqual({ event: "contribution_failed", fields: { what: "slot:sidebar.sessionRowAccessory/fragile", error: "Error: row exploded" } });
    expect(all(m.container, "[data-fragile]").map((e) => e.textContent)).toEqual([refKey(OWN_MAIN), refKey(OWN_TESTS), refKey(sessionRef(OWN_ENGINE_ID, S_WEB)), refKey(OWN_LOOSE)]);

    // The window still works: selecting, tabs, state changes.
    select(m, REMOTE_API);
    expect(session(m).dataset["ref"]).toBe(refKey(REMOTE_API));
    expect(textsOf(m.container, ".koe-engine-name")).toEqual(["Este equipo", "Servidor"]);
    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(one(group(m, REMOTE), ".koe-engine-dot").getAttribute("aria-label")).toBe("Servidor: Sin conexión con el motor: No se puede conectar con el motor");
  });
});

function Fragile({ sessionRef: ref }: { sessionRef: SessionRef }) {
  if (ref.engineId === REMOTE) throw new Error("row exploded");
  return <span data-fragile="">{refKey(ref)}</span>;
}

it("publishes even a failure and recovery in one render batch, discarding pending changes on removal", async () => {
  const engines = await twoEngines({ connectRemote: false });
  const m = await mount({ engines });
  const region = one(m.container, `[data-announce-engine="${REMOTE}"]`);
  const frame = () => new Promise<void>(resolve => requestAnimationFrame(() => resolve()));
  await frame();
  expect(region.textContent).toBe("Servidor: Conectando con el motor");
  const messages: string[] = [];
  const observer = new MutationObserver(records => {
    for (const record of records) messages.push(record.addedNodes[0]!.textContent!);
  });
  observer.observe(region, { childList: true });
  const link = engines.remote.link;
  await act(async () => {
    link.drop();
    link.state.set({ kind: "connecting" });
    link.drop();
    link.connect({ transport: "tcp" });
  });
  await frame();
  await frame();
  expect(messages).toEqual(["Servidor: Sin conexión con el motor: No se puede conectar con el motor", "Servidor: Motor conectado"]);
  act(() => {
    link.drop();
    engines.entries.set(engines.entries.value.filter(entry => entry.engineId !== REMOTE));
  });
  await frame();
  expect(region.isConnected).toBe(false);
  expect(messages).toHaveLength(2);
  observer.disconnect();
});
