/*
 * The Tareas tab's board in use, against the fake engine with
 * this package's tasks domain: moving by dragging and by the card's menu (and back when the engine refuses),
 * reordering, the detail, and the narrow panel.
 *
 * The drags are pointer events only, as the app's window delivers them: no HTML5 drag event (dragstart, dragover,
 * drop) is fired, because the app's window never delivers those (Tauri's native drag and drop handler takes them),
 * which is why dragging a card did nothing in the app while the earlier HTML5 tests passed.
 */
import { FakeEngine, FakeRpcError, Gate, KoeWireFixtures, readParams, resultFields } from "@koe/testing";
import { RpcMethods, type Session, type Task, type TaskPriority, type TaskStatus } from "@koecode/koewire";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { FakeTasks, fakeTasks } from "../src/testing";
import type { FakeContextMenu } from "@koe/shell";
import { type Mounted, all, mountApp, one, textsOf } from "./support";
import { optionTexts, pickOption } from "./selects";

const P1 = "11111111-1111-4111-8111-111111111111";
/** The project's main session: no area. */
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
/** A session of the project whose area is «web». */
const S_WEB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";

const id = (n: string) => `00000000-0000-4000-8000-00000000000${n}`;

function task(n: string, o: { title?: string; status?: TaskStatus; priority?: TaskPriority; area?: string; notes?: string; resolution?: string } = {}): Task {
  const { status = "pending", priority = "none", title = `Tarea ${n}`, ...rest } = o;
  return { id: id(n), title, status, priority, createdAt: 0, ...rest };
}

/** The engine's order: A, B (app), C, D, all pending without priority; one in each other column. */
const TASKS: readonly Task[] = [
  task("1", { title: "A", area: "web" }),
  task("2", { title: "B", area: "app" }),
  task("3", { title: "C", area: "web" }),
  task("4", { title: "D", area: "web", notes: "El requisito" }),
  task("5", { title: "E", status: "in_progress" }),
  task("6", { title: "F", status: "done", resolution: "Hecho." }),
  task("7", { title: "G", status: "verified" }),
];

function sessions(): Session[] {
  return [KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }), { ...KoeWireFixtures.session(S_WEB, { name: "web", projectId: P1, sortOrder: 1 }), taskArea: "web" }];
}

// jsdom lays nothing out: before each drag the board's columns, cards and selector segments get a rectangle in
// `data-rect` ("x y width height"), which the pointer's hit test reads.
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

let mounted: Mounted | null = null;
afterEach(async () => {
  cleanup();
  mounted?.stop();
  mounted = null;
  vi.unstubAllGlobals();
  // After a drag dnd-kit swallows clicks for 50 ms: let that time pass before the next test.
  await new Promise((done) => setTimeout(done, 60));
});

async function mount(): Promise<{ m: Mounted; tasks: FakeTasks }> {
  const tasks = fakeTasks({ [P1]: TASKS });
  const engine = new FakeEngine({ name: "este-equipo", projects: [KoeWireFixtures.project(P1, { name: "koecode app" })], sessions: sessions(), domains: [tasks] });
  mounted = await mountApp(engine);
  return { m: mounted, tasks };
}

/** The engine answers `method` as the domain does, once `gate` opens (or with `answer`'s result instead). */
function holdUntil(m: Mounted, tasks: FakeTasks, method: string, gate: Gate, answer?: () => unknown): void {
  const original = tasks.methods[method]!;
  m.engine.onRpc(method, async (params, ctx) => {
    await gate.opened;
    return answer === undefined ? original(params, ctx) : answer();
  });
}

const column = (m: Mounted, name: string) => one(m.container, `.koe-task-column[data-column="${name}"]`);
const titles = (m: Mounted, name: string) => textsOf(column(m, name), ".koe-task-title");
const card = (m: Mounted, title: string) => all(m.container, ".koe-task-card").find((element) => one(element, ".koe-task-title").textContent === title)!;
const sent = (m: Mounted, method: string) => m.engine.calls.filter((call) => call.rpc.method === method).map((call) => call.rpc.params);
const updates = (m: Mounted) => sent(m, "task.update").map((params) => readParams(RpcMethods.TaskUpdate, params));

/**
 * Lays the board out: columns 280 wide every 300 px and 800 high, their cards 50 high every 60 px from y 50, and the
 * narrow selector's segments 100 wide at y 900.
 */
function layOut(m: Mounted): void {
  all(m.container, ".koe-task-column").forEach((element, i) => {
    element.setAttribute("data-rect", `${i * 300} 0 280 800`);
    all(element, ".koe-task-card").forEach((cardElement, j) => cardElement.setAttribute("data-rect", `${i * 300 + 10} ${50 + j * 60} 260 50`));
  });
  all(m.container, '.koe-task-columns-picker [role="radio"]').forEach((element, i) => element.setAttribute("data-rect", `${i * 100} 900 100 30`));
}

function centre(element: Element): { x: number; y: number } {
  const rect = element.getBoundingClientRect();
  return { x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 };
}

const pointer = { pointerId: 1, isPrimary: true, pointerType: "mouse" };
const moveTo = (x: number, y: number) => fireEvent.pointerMove(document, { ...pointer, buttons: 1, clientX: x, clientY: y });

/** Presses the mouse on `from` and moves it, in steps as a real pointer does, past the drag threshold to `to`. */
function grab(m: Mounted, from: HTMLElement, to: HTMLElement | { x: number; y: number }): { x: number; y: number } {
  layOut(m);
  const start = centre(from);
  const end = to instanceof HTMLElement ? centre(to) : to;
  fireEvent.pointerDown(from, { ...pointer, button: 0, buttons: 1, clientX: start.x, clientY: start.y });
  moveTo(start.x + 6, start.y);
  moveTo(start.x + 12, start.y + 2);
  moveTo((start.x + end.x) / 2, (start.y + end.y) / 2);
  moveTo(end.x, end.y);
  return end;
}

/** Drags `from` with the mouse and drops it on `to` (an element or a point). */
async function drag(m: Mounted, from: HTMLElement, to: HTMLElement | { x: number; y: number }): Promise<void> {
  const end = grab(m, from, to);
  fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: end.x, clientY: end.y });
  await m.settle();
}

/** The drag marks on the board: the dragged card, the column and the card under the pointer. */
function marks(m: Mounted): string[] {
  const found: string[] = [];
  for (const element of all(m.container, "[data-dragging]")) found.push(`dragging:${one(element, ".koe-task-title").textContent}`);
  for (const element of all(m.container, ".koe-task-column[data-drop-over]")) found.push(`column:${element.dataset.column}`);
  for (const element of all(m.container, ".koe-task-card[data-drop-before]")) found.push(`before:${one(element, ".koe-task-title").textContent}`);
  for (const element of all(m.container, '.koe-task-columns-picker [data-targeted="true"]')) found.push(`segment:${element.dataset.column}`);
  return found;
}

function openMenu(m: Mounted, title: string): HTMLElement {
  fireEvent.click(within(card(m, title)).getByRole("button", { name: "Acciones de la tarea" }));
  return m.getByRole("menu");
}

/** A group of the card's menu (`move`, `priority`, `area`): its items, in order. */
const group = (menu: HTMLElement, name: string) => all(menu, `[data-group="${name}"]`);
/** The item of a group that does something: the menu also lists the current column, checked and disabled. */
const actions = (menu: HTMLElement, name: string) => group(menu, name).filter((item) => item.getAttribute("aria-disabled") !== "true");
const checks = (menu: HTMLElement, name: string) => group(menu, name).map((item) => [item.textContent, item.getAttribute("aria-checked")]);
const item = (menu: HTMLElement, name: string, label: string) => actions(menu, name).find((element) => element.textContent === label)!;

/** The detail's controls in order: the title and the menus by name, the text fields by field, the buttons by text. */
function detailOrder(detail: HTMLElement): (string | null)[] {
  return all(detail, "textarea, [role='combobox'], button:not([role='combobox'])").map((element) => {
    const field = element.closest<HTMLElement>("[data-field]");
    if (field !== null) return field.dataset.field ?? null;
    return element.getAttribute("aria-label") ?? element.textContent;
  });
}

/** Opens the detail of the card titled `title` with a click on `where` (the card itself unless said). */
async function openDetail(m: Mounted, title: string, where?: (card: HTMLElement) => HTMLElement): Promise<HTMLElement> {
  const element = card(m, title);
  fireEvent.click(where === undefined ? element : where(element));
  await m.settle();
  return m.getByRole("dialog", { name: title });
}

describe("the board: moving, reordering, the detail and the narrow panel", () => {
  it("dragging a card to En curso sends task.update {status}, shows it there at once, and the engine's event keeps it", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    const gate = new Gate();
    holdUntil(m, tasks, "task.update", gate);

    await drag(m, card(m, "A"), column(m, "in_progress"));
    expect(updates(m)).toEqual([{ scope: "project", scopeId: P1, taskId: id("1"), status: "in_progress" }]);
    // Before the answer: already in En curso.
    expect(titles(m, "pending")).toEqual(["B", "C", "D"]);
    expect(titles(m, "in_progress")).toEqual(["A", "E"]);

    gate.open();
    await m.settle();
    expect(tasks.tasks(P1)[0]?.status).toBe("in_progress");
    expect(titles(m, "in_progress")).toEqual(["A", "E"]);
    expect(m.queryByRole("alert")).toBeNull();
  });

  it("a card dragged with the mouse goes to each other column and back to Pendiente", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    const status = () => tasks.tasks(P1).find((item) => item.title === "B")?.status;
    await drag(m, card(m, "B"), column(m, "done"));
    expect(status()).toBe("done");
    expect(titles(m, "done")).toEqual(["B", "F", "G"]);
    await drag(m, card(m, "B"), column(m, "pending"));
    expect(status()).toBe("pending");
    expect(titles(m, "pending")).toContain("B");
    expect(updates(m).map((update) => update.status)).toEqual(["done", "pending"]);
    expect(marks(m)).toEqual([]);
  });

  it("while dragging, the column under the pointer is marked and the card dimmed; over a pending card, that card", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    // Over En curso, below its card.
    grab(m, card(m, "D"), { x: 450, y: 600 });
    await m.settle();
    expect(marks(m)).toEqual(["dragging:D", "column:in_progress"]);
    // The card's face follows the pointer.
    expect(textsOf(m.container, "[data-drag-face] .koe-task-title")).toEqual(["D"]);
    // Over A, the first pending card: the line goes above A.
    moveTo(140, 75);
    await m.settle();
    expect(marks(m)).toEqual(["dragging:D", "column:pending", "before:A"]);
    // Released on A: right above it, without a status change.
    fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: 140, clientY: 75 });
    await m.settle();
    expect(marks(m)).toEqual([]);
    expect(all(m.container, "[data-drag-face]")).toEqual([]);
    expect(titles(m, "pending")).toEqual(["D", "A", "B", "C"]);
    expect(sent(m, "task.update")).toEqual([]);
  });

  it("Escape, a release outside the board and a release on its own column send nothing and leave no mark", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    grab(m, card(m, "A"), column(m, "in_progress"));
    await m.settle();
    expect(marks(m)).toEqual(["dragging:A", "column:in_progress"]);
    fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
    await m.settle();
    expect(marks(m)).toEqual([]);

    await drag(m, card(m, "A"), { x: 2000, y: 2000 });
    // On Pendiente below its cards: its own column, outside a card.
    await drag(m, card(m, "A"), { x: 140, y: 700 });
    expect(marks(m)).toEqual([]);
    expect(titles(m, "pending")).toEqual(["A", "B", "C", "D"]);
    expect(titles(m, "in_progress")).toEqual(["E"]);
    expect(sent(m, "task.update")).toEqual([]);
    expect(sent(m, "task.reorder")).toEqual([]);
  });

  it("the card's right click opens, drawn by the window with the app's menu piece, the «…» menu's entries, and choosing one runs it", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    const native = m.app.contextMenu as FakeContextMenu;
    const rightClick = () => fireEvent.contextMenu(card(m, "C"), { clientX: 5, clientY: 6 });
    rightClick();
    expect(native.isDrawn()).toBe(true);
    expect(native.last?.point).toEqual({ x: 5, y: 6 });
    const contextTexts = native.texts();
    act(() => native.dismiss());
    const web = openMenu(m, "C");
    const webTexts = all(web, '[role="menuitem"], [role="menuitemcheckbox"]').map((element) => element.textContent);
    expect(contextTexts).toEqual(webTexts);
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    rightClick();
    act(() => native.chooseText("Finalizado"));
    await m.settle();
    expect(titles(m, "done")).toContain("C");
  });

  it("«Mover a…» in the card's menu moves it, and when the engine refuses the card goes back with the error localized", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    const gate = new Gate();
    holdUntil(m, tasks, "task.update", gate, () => new FakeRpcError("conflict", "changed"));

    const menu = openMenu(m, "C");
    expect(actions(menu, "move").map((element) => element.textContent)).toEqual(["En curso", "Finalizado"]);
    fireEvent.click(item(menu, "move", "Finalizado"));
    await m.settle();
    expect(m.queryByRole("menu")).toBeNull();
    expect(titles(m, "done")).toEqual(["C", "F", "G"]);

    gate.open();
    await m.settle();
    expect(m.getByRole("alert").textContent).toContain("Ha cambiado mientras tanto. Vuelve a intentarlo.");
    expect(titles(m, "done")).toEqual(["F", "G"]);
    expect(titles(m, "pending")).toEqual(["A", "B", "C", "D"]);
    expect(tasks.tasks(P1).find((item) => item.title === "C")?.status).toBe("pending");
  });

  it("reordering with an area filter sends the visible pending tasks in their new order, and the others keep their places", async () => {
    const { m, tasks } = await mount();
    await m.open(S_WEB, "tasks");
    expect(titles(m, "pending")).toEqual(["A", "C", "D"]);

    // D dropped on A: right above it.
    await drag(m, card(m, "D"), card(m, "A"));
    expect(sent(m, "task.reorder").map((params) => readParams(RpcMethods.TaskReorder, params))).toEqual([{ scope: "project", scopeId: P1, taskIds: [id("4"), id("1"), id("3")] }]);
    expect(tasks.tasks(P1).map((item) => item.title)).toEqual(["D", "B", "A", "C", "E", "F", "G"]);
    expect(titles(m, "pending")).toEqual(["D", "A", "C"]);
    // No status change: a reorder is not a move.
    expect(sent(m, "task.update")).toEqual([]);
  });

  it("with reordered: false the board goes back to the engine's order", async () => {
    const { m, tasks } = await mount();
    await m.open(S_WEB, "tasks");
    const gate = new Gate();
    holdUntil(m, tasks, "task.reorder", gate, () => resultFields(RpcMethods.TaskReorder, { reordered: false }));

    await drag(m, card(m, "C"), card(m, "A"));
    // Shown at once in the new order…
    expect(titles(m, "pending")).toEqual(["C", "A", "D"]);
    gate.open();
    await m.settle();
    // …and back to the engine's, without an error.
    expect(titles(m, "pending")).toEqual(["A", "C", "D"]);
    expect(m.queryByRole("alert")).toBeNull();
  });

  it("a write the engine refuses: the banner over the board says it with the reason, and the field and the card are back as the engine has them", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    m.engine.onRpc("task.update", async () => new FakeRpcError("conflict", "changed"));
    m.engine.onRpc("task.create", async () => new FakeRpcError("conflict", "changed"));
    const detail = await openDetail(m, "F");
    const title = within(detail).getByRole("textbox", { name: "Título" }) as HTMLTextAreaElement;
    fireEvent.change(title, { target: { value: "F cambiada" } });
    fireEvent.blur(title);
    await m.settle();
    const banner = one(m.container, ".koe-tasks [data-problem]");
    expect(banner.getAttribute("role")).toBe("alert");
    expect(one(banner, "[data-problem-text]").textContent).toBe("No se ha podido guardar en el motor: Ha cambiado mientras tanto. Vuelve a intentarlo.");
    expect(title.value, "the title is the engine's again").toBe("F");
    expect(titles(m, "done")).toEqual(["F", "G"]);
    expect(tasks.tasks(P1).find((item) => item.id === id("6"))?.title).toBe("F");
    fireEvent.keyDown(title, { key: "Escape" });
    await m.settle();

    // Creating fails too: the banner, and no new card.
    fireEvent.click(within(one(m.container, ".koe-tasks [data-problem]")).getByRole("button", { name: "Cerrar" }));
    await m.settle();
    expect(all(m.container, ".koe-tasks [data-problem]")).toEqual([]);
    const add = one(m.container, ".koe-task-add input") as HTMLInputElement;
    fireEvent.change(add, { target: { value: "Nueva" } });
    fireEvent.keyDown(add, { key: "Enter" });
    await m.settle();
    expect(one(m.container, ".koe-tasks [data-problem-text]").textContent).toContain("Ha cambiado mientras tanto.");
    expect(titles(m, "pending")).toEqual(["A", "B", "C", "D"]);
  });

  it("the detail edits title, priority, area, notes and resolution, each with only the changed fields, and deletes", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    fireEvent.click(within(card(m, "F")).getByRole("button", { name: "F" }));
    await m.settle();
    const detail = m.getByRole("dialog", { name: "F" });
    // In the Mac's order: title, the three menus, notes, resolution (finished), then delete.
    expect(detailOrder(detail)).toEqual(["Título", "Mover a…", "Prioridad", "Área", "notes", "resolution", "Eliminar tarea"]);
    const base = { scope: "project", scopeId: P1, taskId: id("6") };

    const title = within(detail).getByRole("textbox", { name: "Título" });
    fireEvent.change(title, { target: { value: "  F bien  " } });
    fireEvent.blur(title);
    await m.settle();
    pickOption(within(detail).getByRole("combobox", { name: "Prioridad" }), "high");
    await m.settle();
    pickOption(within(detail).getByRole("combobox", { name: "Área" }), "app");
    await m.settle();
    const notes = within(detail).getByRole("textbox", { name: "Notas" });
    fireEvent.change(notes, { target: { value: "Lo que se pidió" } });
    fireEvent.blur(notes);
    await m.settle();
    // «Finalizado»: the resolution is there.
    const resolution = within(detail).getByRole("textbox", { name: "Resolución" });
    expect((resolution as HTMLTextAreaElement).value).toBe("Hecho.");
    fireEvent.change(resolution, { target: { value: "Hecho y probado." } });
    fireEvent.blur(resolution);
    await m.settle();
    // Leaving a field that did not change sends nothing.
    fireEvent.blur(title);
    await m.settle();

    expect(updates(m)).toEqual([
      { ...base, title: "F bien" },
      { ...base, priority: "high" },
      { ...base, area: "app" },
      { ...base, notes: "Lo que se pidió" },
      { ...base, resolution: "Hecho y probado." },
    ]);
    expect(tasks.tasks(P1).find((item) => item.id === id("6"))).toMatchObject({ title: "F bien", priority: "high", area: "app", notes: "Lo que se pidió", resolution: "Hecho y probado." });
    expect(textsOf(card(m, "F bien"), ".koe-task-priority")).toEqual(["P1"]);

    fireEvent.click(within(m.getByRole("dialog", { name: "F bien" })).getByRole("button", { name: "Eliminar tarea" }));
    await m.settle();
    expect(sent(m, "task.delete").map((params) => readParams(RpcMethods.TaskDelete, params))).toEqual([{ scope: "project", scopeId: P1, taskIds: [id("6")] }]);
    expect(m.queryByRole("dialog")).toBeNull();
    expect(titles(m, "done")).toEqual(["G"]);
  });

  it("«Nueva…» takes the spelling the project already has, in the detail and in the card's menu", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    fireEvent.click(within(card(m, "E")).getByRole("button", { name: "E" }));
    await m.settle();
    const detail = m.getByRole("dialog", { name: "E" });
    const area = within(detail).getByRole("combobox", { name: "Área" });
    expect(optionTexts(area)).toEqual(["Sin área", "app", "web", "Nueva…"]);
    pickOption(area, "\u0000new");
    await m.settle();
    const name = within(detail).getByRole("textbox", { name: "Nombre del área" });
    fireEvent.change(name, { target: { value: " WEB " } });
    fireEvent.keyDown(name, { key: "Enter" });
    await m.settle();
    fireEvent.keyDown(within(detail).getByRole("textbox", { name: "Título" }), { key: "Escape" });
    await m.settle();
    expect(m.queryByRole("dialog")).toBeNull();

    // From the card's menu: a dialog asks the name.
    const menu = openMenu(m, "G");
    expect(checks(menu, "area")).toEqual([
      ["Sin área", "true"],
      ["app", "false"],
      ["web", "false"],
    ]);
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Nueva…" }));
    await m.settle();
    const dialog = m.getByRole("dialog", { name: "Nueva área" });
    fireEvent.change(within(dialog).getByRole("textbox", { name: "Nombre del área" }), { target: { value: "App" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Crear" }));
    await m.settle();
    expect(updates(m).map((update) => [update.taskId, update.area])).toEqual([
      [id("5"), "web"],
      [id("7"), "app"],
    ]);
  });

  it("the card's menu changes the priority and deletes", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    const menu = openMenu(m, "B");
    expect(checks(menu, "priority")).toEqual([
      ["P1", "false"],
      ["P2", "false"],
      ["Sin prioridad", "true"],
    ]);
    fireEvent.click(item(menu, "priority", "P2"));
    await m.settle();
    expect(titles(m, "pending")).toEqual(["B", "A", "C", "D"]);

    fireEvent.click(within(openMenu(m, "A")).getByRole("menuitem", { name: "Eliminar tarea" }));
    await m.settle();
    expect(tasks.tasks(P1).map((item) => item.title)).not.toContain("A");
    expect(titles(m, "pending")).toEqual(["B", "C", "D"]);
  });

  it("a panel under 640 px shows one column at a time with a selector that counts each, and a card moves from its menu", async () => {
    const observers: { callback: ResizeObserverCallback }[] = [];
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(callback: ResizeObserverCallback) {
          observers.push({ callback });
        }
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    );
    const resize = (width: number) =>
      act(async () => {
        for (const observer of observers) observer.callback([{ contentRect: { width } } as ResizeObserverEntry], {} as ResizeObserver);
      });
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    expect(all(m.container, ".koe-task-column").length).toBe(3);

    await resize(560);
    const picker = m.getByRole("radiogroup", { name: "Columnas" });
    const segments = () => within(picker).getAllByRole("radio");
    expect(segments().map((segment) => [textsOf(segment, ".koe-ui-segmented-count")[0], textsOf(segment, ".koe-ui-segmented-label")[0], segment.getAttribute("aria-checked")])).toEqual([
      ["4", "Pendiente", "true"],
      ["1", "En curso", "false"],
      ["2", "Finalizado", "false"],
    ]);
    expect(all(m.container, ".koe-task-column").map((element) => element.dataset.column)).toEqual(["pending"]);
    expect(titles(m, "pending")).toEqual(["A", "B", "C", "D"]);

    // From the menu, to En curso: the count changes, and the column on screen stays.
    fireEvent.click(item(openMenu(m, "B"), "move", "En curso"));
    await m.settle();
    expect(tasks.tasks(P1).find((item) => item.title === "B")?.status).toBe("in_progress");
    expect(segments().map((segment) => textsOf(segment, ".koe-ui-segmented-count")[0])).toEqual(["3", "2", "2"]);
    expect(titles(m, "pending")).toEqual(["A", "C", "D"]);

    fireEvent.click(within(picker).getByRole("radio", { name: "En curso 2" }));
    await m.settle();
    expect(all(m.container, ".koe-task-column").map((element) => element.dataset.column)).toEqual(["in_progress"]);
    expect(titles(m, "in_progress")).toEqual(["B", "E"]);

    // A card dragged onto a segment goes to that column.
    await drag(m, card(m, "E"), within(picker).getByRole("radio", { name: "Finalizado 2" }));
    expect(tasks.tasks(P1).find((item) => item.title === "E")?.status).toBe("done");

    await resize(900);
    expect(m.queryByRole("radiogroup", { name: "Columnas" })).toBeNull();
    expect(all(m.container, ".koe-task-column").length).toBe(3);
  });
});

describe("the detail: a popover beside its card (the Mac's TaskDetailView)", () => {
  it("opens as a 380 wide popover on the card's right, with no «Cerrar», the symbols inside the menus and a quiet delete", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    const detail = await openDetail(m, "A", (element) => within(element).getByRole("button", { name: "A" }));
    expect(detail.classList.contains("koe-ui-popover")).toBe(true);
    expect(detail.classList.contains("koe-task-detail")).toBe(true);
    expect(detail.style.getPropertyValue("--koe-ui-popover-w")).toBe("380px");
    expect(detail.getAttribute("data-side")).toBe("right");
    // Not inside the board, as the old side panel was: it hangs from the card.
    expect(column(m, "pending").contains(detail)).toBe(false);
    expect(within(detail).queryByRole("button", { name: "Cerrar" })).toBeNull();
    // Pendiente without notes: title, menus, notes, delete; no resolution.
    expect(detailOrder(detail)).toEqual(["Título", "Mover a…", "Prioridad", "Área", "notes", "Eliminar tarea"]);
    for (const name of ["Mover a…", "Prioridad", "Área"]) {
      const menu = within(detail).getByRole("combobox", { name }).closest(".koe-ui-select")!;
      expect(menu.getAttribute("data-size")).toBe("sm");
      expect(menu.querySelector(".koe-ui-select-control .koe-ui-select-icon svg")).not.toBeNull();
    }
    const remove = within(detail).getByRole("button", { name: "Eliminar tarea" });
    expect(remove.getAttribute("data-variant")).toBe("default");
    expect(remove.querySelector(".koe-ui-button-icon")).not.toBeNull();
  });

  it("Escape closes it, saves the title and the notes, and gives the focus back to the card", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    const detail = await openDetail(m, "C");
    fireEvent.change(within(detail).getByRole("textbox", { name: "Título" }), { target: { value: "C nueva" } });
    const notes = within(detail).getByRole("textbox", { name: "Notas" });
    fireEvent.change(notes, { target: { value: "Más detalle" } });
    fireEvent.keyDown(notes, { key: "Escape" });
    await m.settle();
    expect(m.queryByRole("dialog")).toBeNull();
    expect(updates(m)).toEqual([{ scope: "project", scopeId: P1, taskId: id("3"), title: "C nueva", notes: "Más detalle" }]);
    expect(tasks.tasks(P1).find((item) => item.id === id("3"))).toMatchObject({ title: "C nueva", notes: "Más detalle" });
    expect(document.activeElement).toBe(card(m, "C nueva"));
    // Opened again, it shows what was written.
    const again = await openDetail(m, "C nueva");
    expect((within(again).getByRole("textbox", { name: "Notas" }) as HTMLTextAreaElement).value).toBe("Más detalle");
  });

  it("the notes and the resolution grow with their text up to 200 px, then scroll inside", async () => {
    // jsdom lays nothing out: a text field's content is 16 px a line plus 16 of padding.
    Object.defineProperty(HTMLTextAreaElement.prototype, "scrollHeight", {
      configurable: true,
      get(this: HTMLTextAreaElement) {
        return this.value.split("\n").length * 16 + 16;
      },
    });
    try {
      const { m } = await mount();
      await m.open(S_MAIN, "tasks");
      const detail = await openDetail(m, "F");
      const notes = within(detail).getByRole("textbox", { name: "Notas" }) as HTMLTextAreaElement;
      const resolution = within(detail).getByRole("textbox", { name: "Resolución" }) as HTMLTextAreaElement;
      // Short: as tall as its text (the CSS minimum, 80 or 60, holds it up in the window).
      expect(notes.style.height).toBe("32px");
      expect(resolution.style.height).toBe("32px");
      const lines = (n: number) => Array.from({ length: n }, (_, i) => `Línea ${i + 1}`).join("\n");
      fireEvent.change(notes, { target: { value: lines(10) } });
      expect(notes.style.height).toBe("176px");
      fireEvent.change(notes, { target: { value: lines(30) } });
      expect(notes.style.height).toBe("200px");
      fireEvent.change(resolution, { target: { value: lines(20) } });
      expect(resolution.style.height).toBe("200px");
      // And back down when text goes.
      fireEvent.change(notes, { target: { value: lines(3) } });
      expect(notes.style.height).toBe("64px");
    } finally {
      // Back to the one every element inherits.
      delete (HTMLTextAreaElement.prototype as { scrollHeight?: number }).scrollHeight;
    }
  });

  it("a press outside closes it and saves", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    const detail = await openDetail(m, "E");
    fireEvent.change(within(detail).getByRole("textbox", { name: "Notas" }), { target: { value: "Desde fuera" } });
    fireEvent.pointerDown(column(m, "done"), { pointerType: "mouse", button: 0 });
    await m.settle();
    expect(m.queryByRole("dialog")).toBeNull();
    expect(updates(m)).toEqual([{ scope: "project", scopeId: P1, taskId: id("5"), notes: "Desde fuera" }]);
  });

  it("a click anywhere on the card but its buttons opens it: the footer does, the «…» button does not", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    fireEvent.click(within(card(m, "D")).getByRole("button", { name: "Acciones de la tarea" }));
    await m.settle();
    expect(m.queryByRole("dialog", { name: "D" })).toBeNull();
    fireEvent.keyDown(m.getByRole("menu"), { key: "Escape" });
    await m.settle();
    const detail = await openDetail(m, "D", (element) => one(element, ".koe-task-card-footer"));
    expect(within(detail).getByRole("textbox", { name: "Notas" })).toBeTruthy();
  });

  it("deleting closes it", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    const detail = await openDetail(m, "B");
    fireEvent.click(within(detail).getByRole("button", { name: "Eliminar tarea" }));
    await m.settle();
    expect(m.queryByRole("dialog")).toBeNull();
    expect(titles(m, "pending")).toEqual(["A", "C", "D"]);
  });

  it("closes when another client deletes its task, and stays with the new column when another client moves it", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    await openDetail(m, "A");
    tasks.upsert(P1, { ...TASKS[0]!, status: "in_progress" });
    await m.settle();
    const moved = m.getByRole("dialog", { name: "A" });
    expect(within(moved).getByRole("combobox", { name: "Mover a…" }).textContent).toBe("En curso");
    tasks.remove(P1, id("1"));
    await m.settle();
    expect(m.queryByRole("dialog")).toBeNull();
  });

  it("without its engine it is read only, without delete", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    const detail = await openDetail(m, "F");
    m.engine.dropConnections();
    await m.settle();
    expect((within(detail).getByRole("textbox", { name: "Título" }) as HTMLTextAreaElement).readOnly).toBe(true);
    expect((within(detail).getByRole("textbox", { name: "Notas" }) as HTMLTextAreaElement).readOnly).toBe(true);
    expect((within(detail).getByRole("combobox", { name: "Prioridad" }) as HTMLButtonElement).disabled).toBe(true);
    expect(within(detail).queryByRole("button", { name: "Eliminar tarea" })).toBeNull();
  });

  it("in the narrow board it is a sheet with the same content; Escape and a press outside close it and save", async () => {
    const observers: ResizeObserverCallback[] = [];
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(callback: ResizeObserverCallback) {
          observers.push(callback);
        }
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    );
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    await act(async () => {
      for (const observer of observers) observer([{ contentRect: { width: 560 } } as ResizeObserverEntry], {} as ResizeObserver);
    });
    expect(m.getByRole("radiogroup", { name: "Columnas" })).toBeTruthy();

    const sheet = await openDetail(m, "A", (element) => within(element).getByRole("button", { name: "A" }));
    expect(sheet.classList.contains("koe-ui-dialog")).toBe(true);
    expect(sheet.classList.contains("koe-ui-popover")).toBe(false);
    expect(sheet.getAttribute("aria-modal")).toBe("true");
    expect(sheet.style.getPropertyValue("--koe-ui-dialog-w")).toBe("380px");
    const content = one(sheet, '.koe-task-detail[data-presentation="sheet"]');
    // The popover's content in the popover's order; no «Cerrar» and no buttons of a dialog's own.
    expect(detailOrder(content)).toEqual(["Título", "Mover a…", "Prioridad", "Área", "notes", "Eliminar tarea"]);
    expect(detailOrder(sheet)).toEqual(detailOrder(content));
    expect(within(sheet).queryByRole("button", { name: "Cerrar" })).toBeNull();

    // Escape closes and saves.
    const notes = within(sheet).getByRole("textbox", { name: "Notas" });
    fireEvent.change(notes, { target: { value: "En la hoja" } });
    fireEvent.keyDown(notes, { key: "Escape" });
    await m.settle();
    expect(m.queryByRole("dialog")).toBeNull();
    expect(updates(m)).toEqual([{ scope: "project", scopeId: P1, taskId: id("1"), notes: "En la hoja" }]);

    // A press outside (on the backdrop) closes and saves too.
    const again = await openDetail(m, "B");
    expect((within(again).getByRole("textbox", { name: "Notas" }) as HTMLTextAreaElement).value).toBe("");
    fireEvent.change(within(again).getByRole("textbox", { name: "Título" }), { target: { value: "B nueva" } });
    fireEvent.pointerDown(one(document.body, ".koe-ui-dialog-backdrop"), { pointerType: "mouse", button: 0 });
    await m.settle();
    expect(m.queryByRole("dialog")).toBeNull();
    expect(tasks.tasks(P1).find((item) => item.id === id("2"))?.title).toBe("B nueva");

    // Moved from the sheet to a column the narrow board does not show, it stays open with the new column.
    const moving = await openDetail(m, "C");
    pickOption(within(moving).getByRole("combobox", { name: "Mover a…" }), "in_progress");
    await m.settle();
    expect(tasks.tasks(P1).find((item) => item.id === id("3"))?.status).toBe("in_progress");
    expect(within(m.getByRole("dialog", { name: "C" })).getByRole("combobox", { name: "Mover a…" }).textContent).toBe("En curso");
  });
});
