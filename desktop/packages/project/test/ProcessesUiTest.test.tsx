/*
 * The project's processes on screen: the chips in the project bar, the panel
 * with its rows, menu and the selected process's terminal, and the editor. The whole window with the sessions
 * and the project features, over its two engine doubles with the fake engine's processes and terminals, and
 * xterm.js's headless parser in place of the screen.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionsFeature } from "@koe/sessions";
import { type SessionRef, sessionRef } from "@koe/state";
import { FakeRpcError, resultFields, settle } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type Capability, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type FakeContextMenu, type ShownContextMenu } from "../../shell/src/index";
import { type Mounted, P_APP, P_REMOTE, REMOTE, SHARED, S_LOOSE, all, mount, one, twoEngines } from "../../shell/test/support";
import { DOCK_HEIGHT, type TerminalSystem, pageIdOf, processMenuItems, projectFeature, setPageWebViews, setTerminalEnvironment } from "../src/index";
import { FakePageWebViews, FakeProcesses, FakeTerminals, HeadlessEmulator, ManualTimers, catalogText, fakeProcess, installProcesses, installTerminals } from "../src/testing/index";

const es = createTexts("es").t;

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const REMOTE_MAIN = sessionRef(REMOTE, SHARED);
const LOOSE = sessionRef(OWN_ENGINE_ID, S_LOOSE);

const WEB = "0a000000-0000-4000-8000-000000000001";
const WORKER = "0a000000-0000-4000-8000-000000000002";
const BROKEN = "0a000000-0000-4000-8000-000000000003";
const API = "0a000000-0000-4000-8000-000000000004";

class QuietResizeObserver {
  observe(): void {}
  disconnect(): void {}
  unobserve(): void {}
}

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", QuietResizeObserver);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

interface Rig {
  readonly m: Mounted;
  readonly own: FakeProcesses;
  readonly remote: FakeProcesses;
  readonly emulators: HeadlessEmulator[];
  /** The core's page webviews (the Web tab's). */
  readonly pages: FakePageWebViews;
  /** Every URL the system's browser was asked to open. */
  readonly opened: string[];
  /** The engine's clock (ms): each run starts at its own time. */
  readonly clock: { now: number };
  settle(): Promise<void>;
  open(ref: SessionRef): Promise<void>;
  click(selector: string, within?: Element): Promise<void>;
}

async function setUp(o: { capabilities?: readonly Capability[]; seed?: boolean } = {}): Promise<Rig> {
  const engines = await twoEngines(o.capabilities === undefined ? {} : { capabilities: o.capabilities });
  const pages = new FakePageWebViews();
  setPageWebViews(engines.client, pages);
  const m = await mount({ features: [sessionsFeature, projectFeature], engines });
  const clock = { now: 5_000 };
  const own = installProcesses(m.engines.own.host, m.engines.own.link, new FakeProcesses({ terminals: installTerminals(m.engines.own.host, new FakeTerminals()), clock: () => clock.now }));
  const remote = installProcesses(m.engines.remote.host, m.engines.remote.link, new FakeProcesses({ terminals: installTerminals(m.engines.remote.host, new FakeTerminals()), clock: () => clock.now }));
  for (const host of [m.engines.own.host, m.engines.remote.host]) host.handlers.set(RpcMethods.SessionSetWebView.name, () => resultFields(RpcMethods.SessionSetWebView, {}));
  if (o.seed !== false) {
    own.seed([
      fakeProcess(WEB, P_APP, "web", "npm run dev", { url: "http://localhost:4200" }),
      fakeProcess(WORKER, P_APP, "worker", "npm run worker"),
      fakeProcess(BROKEN, P_APP, "broken", "make serve", { state: "failed", exitCode: 2 }),
    ]);
    // `web` is running: started through the engine, so that its terminal is the run's.
    await own.answers().find(([method]) => method.name === RpcMethods.ProcessStart.name)![1]({ projectId: P_APP, processId: WEB });
  }
  const emulators: HeadlessEmulator[] = [];
  const opened: string[] = [];
  const system: TerminalSystem = {
    copy: async () => {},
    paste: async () => "",
    images: async () => [],
    open: async (url) => void opened.push(url),
  };
  setTerminalEnvironment(m.app.client, {
    emulator: () => {
      const emulator = new HeadlessEmulator();
      emulators.push(emulator);
      return emulator;
    },
    system,
    keyboard: "pc",
    timers: new ManualTimers(),
  });
  const once = async () => {
    await settle();
    while (emulators.some((emulator) => emulator.writing > 0)) {
      await new Promise((resolve) => setTimeout(resolve, 0));
      await settle();
    }
  };
  const run = async () => {
    for (let i = 0; i < 3; i++) await act(once);
  };
  return {
    m,
    own,
    remote,
    emulators,
    pages,
    opened,
    clock,
    settle: run,
    async open(ref) {
      act(() => m.app.navigation.select(ref));
      await run();
    },
    async click(selector, within = m.container) {
      fireEvent.click(one(within as HTMLElement, selector));
      await run();
    },
  };
}

const bar = (r: Rig): HTMLElement | null => r.m.container.querySelector('[data-slot="session.projectBar"]');
const chips = (r: Rig) => all(r.m.container, ".koe-process-chip");
const chip = (r: Rig, id: string) => one(r.m.container, `.koe-process-chip[data-process="${id}"]`);
const panel = (r: Rig): HTMLElement | null => r.m.container.querySelector(".koe-process-dock");
/** A process's tab in the dock. */
const row = (r: Rig, id: string) => one(r.m.container, `.koe-process-tabs [data-strip-tab="${id}"]`);
const rows = (r: Rig) => all(r.m.container, ".koe-process-tabs [data-strip-tab]");
/** The context menu's double of the last rig that opened one. */
let native: FakeContextMenu | null = null;
/** The open context menu, which the window draws as it is with the app's menu piece. */
const menu = (): ShownContextMenu | null => {
  if (native !== null) expect(native.isDrawn()).toBe(true);
  return native?.last ?? null;
};
const menuItems = () => (menu() === null ? [] : native!.ids().filter((id) => id !== "-"));
/** The dock's column of actions, by item. */
const tools = (r: Rig) => all(one(r.m.container, ".koe-process-tools"), "[data-item]");
/** The process editor, which the shared Dialog draws in the overlay layer. */
const editor = (_r: Rig): HTMLElement | null => document.body.querySelector(".koe-process-editor");
const callsOf = (r: Rig, method: { name: string }, engine: "own" | "remote" = "own") => r.m.engines[engine].host.callsOf(method.name);
const paramsOf = <P,>(r: Rig, method: { name: string; params: unknown }, engine: "own" | "remote" = "own") =>
  callsOf(r, method, engine).map((call) => call.paramsOf(method as never) as P);
const lastLines = (r: Rig): string[] => r.emulators.at(-1)?.lines() ?? [];

/** Right-clicks `id`'s tab: its context menu. */
async function openMenu(r: Rig, id: string): Promise<void> {
  native = r.m.app.contextMenu as FakeContextMenu;
  fireEvent.contextMenu(row(r, id), { clientX: 40, clientY: 300 });
  await r.settle();
  expect(native.last?.point).toEqual({ x: 40, y: 300 });
}

async function chooseItem(r: Rig, item: string): Promise<void> {
  act(() => native!.choose(item));
  await r.settle();
}

/** Types `value` into the editor's field `name`. */
function type(r: Rig, name: string, value: string): void {
  fireEvent.change(one(editor(r)!, `input[name="${name}"]`), { target: { value } });
}

describe("ProcessesUiTest", () => {
  it("the project's bar shows a chip per process, the failed first and then the running, with its state and its start or stop button", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    // The sidebar's project rows hold every project's processes too (their badge): the bar's project is among them.
    expect(paramsOf(r, RpcMethods.ProcessList)).toContainEqual({ projectId: P_APP });
    expect(one(bar(r)!, ".koe-processes").dataset["project"]).toBe(P_APP);
    expect(chips(r).map((c) => c.querySelector(".koe-process-chip-name")?.textContent)).toEqual(["broken", "web", "worker"]);
    expect(chips(r).map((c) => c.querySelector(".koe-process-dot")?.getAttribute("data-color"))).toEqual(["red", "green", "gray"]);
    expect(chips(r).map((c) => c.querySelector(".koe-process-chip-open")?.getAttribute("title"))).toEqual([
      es("process_state_failed", "2"),
      es("process_state_running"),
      es("process_state_idle"),
    ]);
    expect(chips(r).map((c) => c.querySelector(".koe-process-chip-toggle")?.getAttribute("title"))).toEqual([es("process_start"), es("process_stop"), es("process_start")]);
    expect(chips(r).map((c) => c.querySelector(".koe-process-chip-toggle [data-icon]")?.getAttribute("data-icon"))).toEqual(["play.fill", "stop.fill", "play.fill"]);
    // With processes, the bar has no «Añadir proceso» (the Mac's ProjectBarView): the panel has it.
    expect(r.m.container.querySelector('.koe-process-chips [data-action="add-process"]')).toBeNull();
    expect(panel(r)).toBeNull();
  });

  it("the dock sits in the session between the content and the project bar, opens at 220 px with its first row, and its chevron closes it", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    expect(panel(r)).toBeNull();
    await r.click('[data-action="open-process"]', chip(r, WEB));
    const dock = panel(r)!;
    // In the session's dock slot, right under the panels; not in the project bar, over the content.
    expect(dock.parentElement?.dataset["slot"]).toBe("session.dock");
    expect(dock.parentElement?.previousElementSibling?.className).toBe("koe-panels");
    expect(bar(r)!.querySelector(".koe-process-dock")).toBeNull();
    expect(dock.style.height).toBe(`${DOCK_HEIGHT.initial}px`);
    // The first row: «Procesos» with its symbol, the small tab strip, «Añadir proceso» and the chevron that closes it.
    const first = one(dock, ".koe-process-dock-bar");
    expect(one(first, ".koe-process-dock-title").textContent).toBe(es("project_tab_processes"));
    expect(one(first, '.koe-process-dock-title [data-icon]').dataset["icon"]).toBe("play.rectangle");
    expect(one(first, '[role="tablist"]').dataset["size"]).toBe("small");
    expect(one(first, '[data-action="add-process"]').getAttribute("aria-label")).toBe(es("process_add"));
    expect(one(first, '[data-action="close-processes"] [data-icon]').dataset["icon"]).toBe("chevron.down");
    await r.click('[data-action="close-processes"]', first);
    expect(panel(r)).toBeNull();
    expect(chip(r, WEB).dataset["shown"]).toBe("false");
  });

  it("the dock's top edge resizes it between 120 and 700 px, never past what the window has, and the height stays when it opens again", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    const edge = () => one(panel(r)!, '.koe-process-dock-edge[role="separator"]');
    const height = () => panel(r)!.style.height;
    expect(edge().getAttribute("aria-label")).toBe(es("processes_resize"));

    // Dragged up by 100: 320. Far up: the Mac's 700. Far down: its 120.
    const drag = (from: number, to: number) => {
      fireEvent.mouseDown(edge(), { button: 0, clientY: from });
      fireEvent.mouseMove(window, { clientY: to });
      fireEvent.mouseUp(window, { clientY: to });
    };
    drag(500, 400);
    expect(height()).toBe("320px");
    drag(500, -2_000);
    expect(height()).toBe("700px");
    expect(edge().getAttribute("aria-valuenow")).toBe("700");
    drag(500, 2_000);
    expect(height()).toBe("120px");
    // The keyboard moves it too.
    fireEvent.keyDown(edge(), { key: "ArrowUp" });
    expect(height()).toBe("130px");

    // A short window: the dock is drawn 200 high and the content 270, 150 above its 120 minimum, so it grows to 350 at most.
    const panels = one(r.m.container, ".koe-panels");
    panels.style.minHeight = "120px";
    vi.spyOn(panels, "getBoundingClientRect").mockReturnValue(DOMRect.fromRect({ height: 270 }));
    vi.spyOn(panel(r)!, "getBoundingClientRect").mockReturnValue(DOMRect.fromRect({ height: 200 }));
    drag(500, 0);
    expect(height()).toBe("350px");
    vi.restoreAllMocks();

    // Closed and opened again, it keeps its height.
    await r.click('[data-action="close-processes"]');
    await r.click('[data-action="open-process"]', chip(r, WORKER));
    expect(height()).toBe("350px");
  });

  it("the column of actions: stop and restart or start, the URL's two, a line, edit and delete, each named; without the engine only the browser stays", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    expect(tools(r).map((tool) => [tool.dataset["item"], one(tool, "[data-icon]").dataset["icon"], tool.getAttribute("aria-label"), tool.getAttribute("title")])).toEqual([
      ["stop", "stop.fill", es("process_stop"), es("process_stop")],
      ["restart", "arrow.clockwise", es("process_restart"), es("process_restart")],
      ["open_url", "safari", es("process_open_url"), es("process_open_url")],
      ["open_webview", "globe", es("process_open_webview"), es("process_open_webview")],
      ["edit", "pencil", es("process_edit"), es("process_edit")],
      ["remove", "trash", es("delete"), es("delete")],
    ]);
    expect(one(r.m.container, ".koe-process-tools-separator").nextElementSibling?.getAttribute("data-item")).toBe("edit");
    // The output is the process's terminal, beside the column.
    expect(one(r.m.container, ".koe-process-tools").nextElementSibling?.className).toBe("koe-process-output");
    await r.click('.koe-process-tools [data-item="stop"]');
    expect(paramsOf(r, RpcMethods.ProcessStop)).toEqual([{ projectId: P_APP, processId: WEB }]);

    fireEvent.click(row(r, WORKER));
    await r.settle();
    expect(tools(r).map((tool) => tool.dataset["item"])).toEqual(["start", "edit", "remove"]);

    // The engine goes: every action that asks it is disabled; opening the browser is not.
    fireEvent.click(row(r, WEB));
    await act(async () => r.m.engines.own.link.drop());
    await r.settle();
    expect(tools(r).filter((tool) => !(tool as HTMLButtonElement).disabled).map((tool) => tool.dataset["item"])).toEqual(["open_url"]);
    expect((one(panel(r)!, '.koe-process-dock-bar [data-action="add-process"]') as HTMLButtonElement).disabled).toBe(true);
  });

  it("a chip's button starts or stops its process through the engine, and the chip changes only by process.upsert", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="start-process"]', chip(r, WORKER));
    expect(paramsOf(r, RpcMethods.ProcessStart)).toEqual([{ projectId: P_APP, processId: WORKER }]);
    expect(chip(r, WORKER).dataset["phase"]).toBe("running");

    // The engine answers `process.stop` but its events are lost: the chip stays as it was.
    r.own.emitTo(() => {});
    await r.click('[data-action="stop-process"]', chip(r, WEB));
    expect(paramsOf(r, RpcMethods.ProcessStop)).toEqual([{ projectId: P_APP, processId: WEB }]);
    expect(r.own.process(WEB)?.state).toBe("stopped");
    expect(chip(r, WEB).dataset["phase"]).toBe("running");
  });

  it("starting a process keeps the row still under the pointer; its place is taken again when a session comes on screen", async () => {
    const r = await setUp({ seed: false });
    r.own.seed([fakeProcess(WEB, P_APP, "web", "npm run dev"), fakeProcess(WORKER, P_APP, "worker", "npm run worker"), fakeProcess(API, P_APP, "api", "npm run api")]);
    const order = () => chips(r).map((c) => c.dataset["process"]);
    await r.open(OWN_MAIN);
    expect(order()).toEqual([WEB, WORKER, API]);
    await r.click('[data-action="start-process"]', chip(r, API));
    expect(chip(r, API).dataset["phase"]).toBe("running");
    expect(order()).toEqual([WEB, WORKER, API]);

    await r.open(LOOSE);
    await r.open(OWN_MAIN);
    expect(order()).toEqual([API, WEB, WORKER]);
  });

  it("the chips' row and the dock's tabs are the same sliding row: a mouse's wheel slides it and the ends with more say so", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    for (const row of [one(r.m.container, ".koe-process-chips"), one(r.m.container, ".koe-process-tabs")]) {
      expect(row.classList).toContain("koe-ui-sliding-row");
      // It fits (nothing has a size here): the wheel is left to what is under it.
      expect(fireEvent.wheel(row, { deltaY: 30 })).toBe(true);
      expect(row.dataset["more"]).toBe("");

      Object.defineProperties(row, { clientWidth: { value: 100 }, scrollWidth: { value: 300 } });
      expect(fireEvent.wheel(row, { deltaY: 30 })).toBe(false);
      expect(row.scrollLeft).toBe(30);
      fireEvent.scroll(row);
      expect(row.dataset["more"]).toBe("start end");
      row.scrollLeft = 200;
      fireEvent.scroll(row);
      expect(row.dataset["more"]).toBe("start");
      // A trackpad's sideways scroll is the browser's own.
      expect(fireEvent.wheel(row, { deltaX: 10, deltaY: 2 })).toBe(true);
    }
  });

  it("a project without processes shows «Añadir proceso»; a session without a project has no bar", async () => {
    const empty = await setUp({ seed: false });
    await empty.open(OWN_MAIN);
    expect(chips(empty)).toEqual([]);
    const add = one(empty.m.container, '.koe-process-chips [data-action="add-process"]');
    expect(add.textContent).toBe(es("process_add"));
    expect(one(add, "[data-icon]").dataset["icon"]).toBe("plus");
    await empty.click('.koe-process-chips [data-action="add-process"]');
    expect(one(editor(empty)!, "h2").textContent).toBe(es("process_add"));
    expect(one(panel(empty)!, ".koe-processes-empty").textContent).toBe(es("processes_empty"));

    await empty.open(LOOSE);
    expect(bar(empty)).toBeNull();
  });

  it("a chip opens the dock on its process, and closes it when it is the one shown; each tab has its dot, its name and its state in words as the tooltip", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WORKER));
    expect(panel(r)).not.toBeNull();
    expect(rows(r).map((item) => [item.textContent, item.getAttribute("title")])).toEqual([
      ["web", "En marcha"],
      ["worker", "Sin arrancar"],
      ["broken", "Falló (código 2)"],
    ]);
    expect(rows(r).map((item) => item.querySelector(".koe-process-dot")?.getAttribute("data-color"))).toEqual(["green", "gray", "red"]);
    // A failed process's tab is red (the strip's error tab).
    expect(all(r.m.container, ".koe-process-tabs [data-error]").map((tab) => tab.querySelector("[data-strip-tab]")?.getAttribute("data-strip-tab"))).toEqual([BROKEN]);
    expect(row(r, WORKER).getAttribute("aria-selected")).toBe("true");
    expect(chip(r, WORKER).dataset["shown"]).toBe("true");

    await r.click('[data-action="open-process"]', chip(r, WEB));
    expect(row(r, WEB).getAttribute("aria-selected")).toBe("true");
    await r.click('[data-action="open-process"]', chip(r, WEB));
    expect(panel(r)).toBeNull();
  });

  it("a tab's menu: «Parar» and «Reiniciar» while alive or «Arrancar», the URL's two, «Editar» and «Eliminar»; each goes to the engine", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    await openMenu(r, WEB);
    expect(menuItems()).toEqual(["stop", "restart", "open_url", "open_webview", "edit", "remove"]);
    expect(native!.texts()).toEqual([
      es("process_stop"),
      es("process_restart"),
      es("process_open_url"),
      es("process_open_webview"),
      es("process_edit"),
      es("delete"),
    ]);
    await chooseItem(r, "restart");
    expect(paramsOf(r, RpcMethods.ProcessRestart)).toEqual([{ projectId: P_APP, processId: WEB }]);
    expect(menu()).toBeNull();

    await openMenu(r, WORKER);
    expect(menuItems()).toEqual(["start", "edit", "remove"]);
    await chooseItem(r, "start");
    expect(paramsOf(r, RpcMethods.ProcessStart)).toEqual([{ projectId: P_APP, processId: WORKER }]);
    expect(one(row(r, WORKER), ".koe-process-dot").dataset["color"]).toBe("green");

    // Without `session.set_web_view`, no «Abrir en la vista web».
    expect(processMenuItems(fakeProcess(WEB, P_APP, "web", "x", { url: "http://localhost:1" }), { engineId: OWN_ENGINE_ID, webView: false })).toEqual(["start", "open_url", "edit", "remove"]);
  });

  it("«Eliminar» asks first with the Mac's text; «Cancelar» sends nothing, «Eliminar» sends process.remove and the tab goes by process.removed", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WORKER));
    await openMenu(r, WORKER);
    await chooseItem(r, "remove");
    const dialog = one(document.body, '.koe-process-delete[role="alertdialog"]');
    expect(dialog.querySelector("h2")?.textContent).toBe("¿Eliminar el proceso «worker»? Si está en marcha, se parará.");
    expect(document.activeElement).toBe(one(dialog, ".koe-ui-dialog-cancel"));
    await r.click(".koe-ui-dialog-cancel", dialog);
    expect(callsOf(r, RpcMethods.ProcessRemove)).toEqual([]);

    await openMenu(r, WORKER);
    await chooseItem(r, "remove");
    await r.click('.koe-process-delete .koe-ui-dialog-primary', document.body);
    expect(paramsOf(r, RpcMethods.ProcessRemove)).toEqual([{ projectId: P_APP, processId: WORKER }]);
    expect(rows(r).map((item) => item.dataset["stripTab"])).toEqual([WEB, BROKEN]);
    expect(chips(r).map((c) => c.dataset["process"])).toEqual([BROKEN, WEB]);
  });

  it("the editor checks as the Mac does and sends nothing; valid, it sends process.define and closes once the engine accepts", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    await r.click('.koe-process-dock-bar [data-action="add-process"]');
    const error = () => editor(r)?.querySelector('[role="alert"]')?.textContent;

    await r.click('.koe-ui-dialog-primary', editor(r)!);
    expect(error()).toBe(es("process_error_name_required"));
    type(r, "name", "  WEB ");
    await r.click('.koe-ui-dialog-primary', editor(r)!);
    expect(error()).toBe(es("process_error_command_required"));
    type(r, "command", "npm run api");
    await r.click('.koe-ui-dialog-primary', editor(r)!);
    expect(error()).toBe(es("process_error_name_taken", "WEB"));
    expect(callsOf(r, RpcMethods.ProcessDefine)).toEqual([]);

    type(r, "name", "api");
    type(r, "url", "http://localhost:3000");
    await r.click('.koe-ui-dialog-primary', editor(r)!);
    const [sent] = paramsOf<{ processId: string }>(r, RpcMethods.ProcessDefine);
    expect(sent).toEqual({ projectId: P_APP, processId: expect.any(String), name: "api", command: "npm run api", url: "http://localhost:3000" });
    expect(editor(r)).toBeNull();
    // The new process came by its `process.upsert`, and the panel shows it: never ran, so «Arrancar».
    expect(chips(r).map((c) => c.querySelector(".koe-process-chip-name")?.textContent)).toEqual(["broken", "web", "worker", "api"]);
    expect(row(r, sent!.processId).getAttribute("aria-selected")).toBe("true");
    expect(one(r.m.container, '[data-action="start-selected"]').textContent).toBe(es("process_start"));

    // «Editar» fills the editor and keeps the id.
    await openMenu(r, WORKER);
    await chooseItem(r, "edit");
    expect(one(editor(r)!, "h2").textContent).toBe(es("process_edit"));
    expect((one(editor(r)!, 'input[name="command"]') as HTMLInputElement).value).toBe("npm run worker");
    type(r, "command", "npm run worker -- --watch");
    await r.click('.koe-ui-dialog-primary', editor(r)!);
    expect(paramsOf(r, RpcMethods.ProcessDefine).at(-1)).toEqual({ projectId: P_APP, processId: WORKER, name: "worker", command: "npm run worker -- --watch" });
    expect(editor(r)).toBeNull();
    // The process came back by its `process.upsert`: «Editar» in the action column shows the new command.
    fireEvent.click(row(r, WORKER));
    await r.settle();
    await r.click('.koe-process-tools [data-item="edit"]');
    expect((one(editor(r)!, 'input[name="command"]') as HTMLInputElement).value).toBe("npm run worker -- --watch");
  });

  it("the editor is the shared sheet: 480 px, its title, Escape cancels and Enter in a field saves", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    await r.click('.koe-process-dock-bar [data-action="add-process"]');
    const sheet = editor(r)!;
    expect(sheet.classList.contains("koe-ui-dialog")).toBe(true);
    expect(sheet.style.getPropertyValue("--koe-ui-dialog-w")).toBe("480px");
    expect(document.activeElement).toBe(one(sheet, 'input[name="name"]'));
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    await r.settle();
    expect(editor(r)).toBeNull();
    expect(callsOf(r, RpcMethods.ProcessDefine)).toEqual([]);

    await r.click('.koe-process-dock-bar [data-action="add-process"]');
    type(r, "name", "api");
    type(r, "command", "npm run api");
    fireEvent.keyDown(one(editor(r)!, 'input[name="command"]'), { key: "Enter" });
    await r.settle();
    expect(paramsOf(r, RpcMethods.ProcessDefine)).toEqual([{ projectId: P_APP, processId: expect.any(String), name: "api", command: "npm run api" }]);
    expect(editor(r)).toBeNull();
  });

  it("a refusal of process.define shows the engine's reason in the app's language and keeps the editor and what was typed", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    await r.click('.koe-process-dock-bar [data-action="add-process"]');
    r.m.engines.own.host.handlers.set(RpcMethods.ProcessDefine.name, () => {
      throw new FakeRpcError("conflict", "taken", { detail: catalogText("process_error_name_taken", { name: "api" }) });
    });
    type(r, "name", "api");
    type(r, "command", "npm run api");
    await r.click('.koe-ui-dialog-primary', editor(r)!);
    const shown = editor(r)?.querySelector('[role="alert"]')?.textContent ?? "";
    expect(shown).toContain("api");
    expect(shown).not.toBe("");
    expect((one(editor(r)!, 'input[name="name"]') as HTMLInputElement).value).toBe("api");
    expect(rows(r)).toHaveLength(3);
  });

  it("an action the engine refuses shows the Mac's «No se pudo completar la acción» with the reason", async () => {
    const r = await setUp();
    r.own.launchFails = () => true;
    await r.open(OWN_MAIN);
    await r.click('[data-action="start-process"]', chip(r, WORKER));
    const dialog = one(document.body, ".koe-process-failed");
    expect(dialog.querySelector("h2")?.textContent).toBe(es("plan_action_failed"));
    expect(dialog.querySelector(".koe-ui-dialog-body")?.textContent).toContain("npm run worker");
    // The run that could not be launched came by its event.
    expect(chip(r, WORKER).dataset["phase"]).toBe("failed");
    await r.click(".koe-ui-dialog-primary", dialog);
    expect(document.body.querySelector(".koe-process-failed")).toBeNull();
  });

  it("the selected process's terminal is the shared view on slot process; one that never ran offers «Arrancar», one that ended keeps its screen without input, a new run follows after the separator", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    // The processes' subscriptions only: the Agent tab subscribes its agent's terminal as soon as the session opens.
    const subscribes = () => paramsOf(r, RpcMethods.TerminalSubscribe).map((p) => p as { sessionId: string; slot: string; drive?: boolean }).filter((p) => p.slot === "process");
    expect(subscribes()).toEqual([expect.not.objectContaining({ drive: true })]);
    expect(subscribes()).toEqual([expect.objectContaining({ sessionId: WEB, slot: "process" })]);
    const view = () => one(r.m.container, '.koe-process-output .koe-terminal[data-slot="process"]');
    expect(view().dataset["session"]).toBe(WEB);
    expect(view().dataset["phase"]).toBe("live");
    // The dock opens alongside the session. Its output never requests the keyboard.
    expect(r.emulators.find((item) => view().contains(item.element))?.focused).toBe(0);
    expect(lastLines(r).join("\n")).toContain("web ready on http://localhost:4200");

    // Never ran: «Arrancar», no terminal.
    fireEvent.click(row(r, WORKER));
    await r.settle();
    expect(r.m.container.querySelector(".koe-process-output .koe-terminal")).toBeNull();
    expect(paramsOf(r, RpcMethods.TerminalUnsubscribe)).toEqual([expect.objectContaining({ sessionId: WEB, slot: "process" })]);
    await r.click('[data-action="start-selected"]');
    expect(paramsOf(r, RpcMethods.ProcessStart).at(-1)).toEqual({ projectId: P_APP, processId: WORKER });
    expect(view().dataset["session"]).toBe(WORKER);
    expect(lastLines(r).join("\n")).toContain("worker ready");

    // It ends by itself: the last screen stays, nothing can be typed.
    act(() => r.own.finish(WORKER, 0));
    await r.settle();
    expect(view().dataset["phase"]).toBe("closed");
    expect(lastLines(r).join("\n")).toContain("worker ready");
    expect(row(r, WORKER).getAttribute("title")).toBe("Terminado");
    r.emulators.at(-1)!.typeText("x");
    await r.settle();
    expect(r.own.terminal(WORKER)?.typed()).toHaveLength(0);
    expect(r.m.engines.own.link.current.sent.filter((frame) => frame.message.type === "terminal.in")).toEqual([]);

    // A new run: subscribed again, the old screen, the engine's separator and the new run.
    r.clock.now += 60_000;
    await openMenu(r, WORKER);
    await chooseItem(r, "start");
    expect(view().dataset["phase"]).toBe("live");
    expect(subscribes().filter((p) => p.sessionId === WORKER)).toHaveLength(2);
    const text = lastLines(r).join("\n");
    expect(text).toContain("── Restarted");
    expect(text.indexOf("── Restarted")).toBeLessThan(text.lastIndexOf("worker ready"));
  });

  it("a process removed by another client leaves the dock and its terminal closes", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    expect(one(r.m.container, ".koe-process-output .koe-terminal").dataset["session"]).toBe(WEB);

    act(() => void r.own.remove(WEB));
    await r.settle();
    expect(rows(r).map((item) => item.dataset["stripTab"])).toEqual([WORKER, BROKEN]);
    // The engine closed its terminal when it removed it; the view is gone, and with it the subscription.
    expect(r.m.container.querySelector(`.koe-terminal[data-session="${WEB}"]`)).toBeNull();
    expect(r.own.terminal(WEB)).toBeUndefined();
    // The panel shows the next one: `worker`, which never ran.
    expect(row(r, WORKER).getAttribute("aria-selected")).toBe("true");
    expect(r.m.container.querySelector('[data-action="start-selected"]')).not.toBeNull();
  });

  it("«Abrir en el navegador» opens the URL as it is: the own engine's loopback and a remote engine's other hosts", async () => {
    const r = await setUp();
    r.remote.seed([fakeProcess(API, P_REMOTE, "api", "go run .", { url: "https://api.example.com/app?x=1" })]);
    await r.open(OWN_MAIN);
    await r.click('[data-action="open-process"]', chip(r, WEB));
    await openMenu(r, WEB);
    await chooseItem(r, "open_url");
    expect(r.opened).toEqual(["http://localhost:4200"]);

    await r.open(REMOTE_MAIN);
    await r.click('[data-action="open-process"]', chip(r, API));
    await openMenu(r, API);
    await chooseItem(r, "open_url");
    expect(r.opened).toEqual(["http://localhost:4200", "https://api.example.com/app?x=1"]);
    // Nothing went to the engine for it.
    expect(callsOf(r, RpcMethods.ProcessStart, "remote")).toEqual([]);
  });

  it("a remote engine's loopback process has no «Abrir en el navegador»: only «Abrir en la vista web», with a session of its project on screen", async () => {
    const r = await setUp({ capabilities: ["localhost_tunnel"] });
    r.remote.seed([fakeProcess(API, P_REMOTE, "api", "go run .", { url: "http://[::1]:4200/app" })]);
    await r.open(REMOTE_MAIN);
    await r.click('[data-action="open-process"]', chip(r, API));
    await openMenu(r, API);
    expect(menuItems()).toEqual(["start", "open_webview", "edit", "remove"]);
    expect(tools(r).map((tool) => tool.dataset["item"])).toEqual(["start", "open_webview", "edit", "remove"]);
    await chooseItem(r, "open_webview");
    expect(r.opened).toEqual([]);
    expect(r.pages.urlOf(pageIdOf(REMOTE_MAIN))).toBe("http://[::1]:4200/app");

    // Without a session of its project on screen, neither; the own engine's loopback keeps the browser.
    const remoteLoopback = fakeProcess(API, P_REMOTE, "api", "go run .", { url: "http://0.0.0.0:4200" });
    expect(processMenuItems(remoteLoopback, { engineId: REMOTE, webView: false })).toEqual(["start", "edit", "remove"]);
    expect(processMenuItems(remoteLoopback, { engineId: OWN_ENGINE_ID, webView: false })).toEqual(["start", "open_url", "edit", "remove"]);
  });

  it("a loopback link in a remote engine's process output opens in the Web tab of the session on screen, another in the browser", async () => {
    const r = await setUp({ capabilities: ["localhost_tunnel"] });
    r.remote.seed([fakeProcess(API, P_REMOTE, "api", "go run .", { url: "http://localhost:4200" })]);
    await r.remote.answers().find(([method]) => method.name === RpcMethods.ProcessStart.name)![1]({ projectId: P_REMOTE, processId: API });
    // The project feature gives the Web tab's opener when the app starts.
    const stop = r.m.app.start();
    await r.open(REMOTE_MAIN);
    await r.click('[data-action="open-process"]', chip(r, API));
    const output = r.emulators.at(-1)!;
    output.clickLink("http://127.0.0.1:4200/x?y=1", { ctrlKey: true });
    output.clickLink("https://example.com/", { ctrlKey: true });
    await r.settle();
    expect(r.opened).toEqual(["https://example.com/"]);
    expect(one(r.m.container, '.koe-panel[data-panel="0"]').dataset["tab"]).toBe("web");
    expect(r.pages.urlOf(pageIdOf(REMOTE_MAIN))).toBe("http://127.0.0.1:4200/x?y=1");
    expect(paramsOf(r, RpcMethods.SessionSetWebView, "remote")).toEqual([{ sessionId: SHARED, webView: { url: "http://127.0.0.1:4200/x?y=1" } }]);
    stop();
  });

  it("«Abrir en la vista web» loads the page in the session's Web tab and publishes it once with session.set_web_view, the URL as the process has it", async () => {
    const r = await setUp({ capabilities: ["localhost_tunnel"] });
    r.remote.seed([fakeProcess(API, P_REMOTE, "api", "go run .", { url: "http://localhost:4200" })]);
    await r.open(REMOTE_MAIN);
    await r.click('[data-action="open-process"]', chip(r, API));
    await openMenu(r, API);
    await chooseItem(r, "open_webview");
    expect(paramsOf(r, RpcMethods.SessionSetWebView, "remote")).toEqual([{ sessionId: SHARED, webView: { url: "http://localhost:4200" } }]);
    expect(callsOf(r, RpcMethods.SessionSetWebView)).toEqual([]);
    expect(r.opened).toEqual([]);
    // The Web tab shows it as it is: its loopback goes through the engine's tunnel.
    expect(one(r.m.container, '.koe-panel[data-panel="0"]').dataset["tab"]).toBe("web");
    expect(r.pages.urlOf(pageIdOf(REMOTE_MAIN))).toBe("http://localhost:4200");
  });
});

describe("ProcessesUiTest: the project row's badge", () => {
  /** The badge on project `projectId`'s row in the sidebar's projects list, if it shows. */
  const badge = (r: Rig, projectId: string) => r.m.container.querySelector<HTMLElement>(`.koe-project-row[data-project-id="${projectId}"] .koe-project-processes`);
  const start = async (r: Rig, processId: string) => {
    await r.own.answers().find(([method]) => method.name === RpcMethods.ProcessStart.name)![1]({ projectId: P_APP, processId });
    await r.settle();
  };

  it("a project row says how many processes run, live, and nothing without any", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.leaveProject());
    await r.settle();
    // `web` runs; `worker` never started and `broken` failed: they do not count.
    expect(badge(r, P_APP)?.getAttribute("aria-label")).toBe(es("processes_running", 1));
    expect(badge(r, P_APP)?.textContent).toBe("1");
    await start(r, WORKER);
    expect(badge(r, P_APP)?.getAttribute("aria-label")).toBe(es("processes_running", 2));
    expect(badge(r, P_APP)?.getAttribute("title")).toBe("2 procesos en marcha");
    act(() => r.own.finish(WEB, 0));
    await r.settle();
    expect(badge(r, P_APP)?.textContent).toBe("1");
    act(() => r.own.finish(WORKER, 0));
    await r.settle();
    expect(badge(r, P_APP), "no badge without running processes").toBeNull();
    // The other project has no processes at all.
    expect(all(r.m.container, ".koe-project-row").length).toBeGreaterThan(1);
    expect(r.m.container.querySelectorAll(".koe-project-processes")).toHaveLength(0);
  });
});
