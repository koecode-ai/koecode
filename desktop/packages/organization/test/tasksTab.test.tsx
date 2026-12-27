/*
 * The Tareas tab painted in the window, against the fake engine with
 * this package's tasks domain (`fakeTasks`): what it shows, and what it sends.
 */
import { FakeEngine, FakeRpcError, KoeWireFixtures, readParams } from "@koe/testing";
import { RpcMethods, type Session, type Task, type TaskPriority, type TaskStatus } from "@koecode/koewire";
import { cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { FakeTasks, fakeTasks } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
/** The project's main session: no area. */
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
/** A session of the project whose area is «WEB»: the project spells it «web». */
const S_WEB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
/** A session outside any project. */
const S_LOOSE = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";

function task(id: string, o: { status?: TaskStatus; priority?: TaskPriority; area?: string; notes?: string; resolution?: string; completedAt?: number } = {}): Task {
  const { status = "pending", priority = "none", ...rest } = o;
  return { id: `00000000-0000-4000-8000-${id.padStart(12, "0")}`, title: `Tarea ${id}`, status, priority, createdAt: 0, ...rest };
}

const TASKS: readonly Task[] = [
  task("1"),
  task("2", { priority: "medium", area: "web", notes: "El requisito" }),
  task("3", { priority: "high", area: "Web" }),
  task("4", { status: "in_progress", area: "app" }),
  task("5", { status: "done", resolution: "Hecho así.\nY comprobado." }),
  task("6", { status: "verified", area: "web" }),
  task("7", { status: "verified" }),
];

function sessions(): Session[] {
  return [
    KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }),
    { ...KoeWireFixtures.session(S_WEB, { name: "web", projectId: P1, sortOrder: 1 }), taskArea: "WEB" },
    KoeWireFixtures.session(S_LOOSE, { name: "suelta", sortOrder: 2 }),
  ];
}

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
});

async function mount(o: { seed?: Readonly<Record<string, readonly Task[]>> } = {}): Promise<{ m: Mounted; tasks: FakeTasks }> {
  const tasks = fakeTasks(o.seed ?? { [P1]: TASKS });
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: [KoeWireFixtures.project(P1, { name: "koecode app" })],
    sessions: sessions(),
    domains: [tasks],
  });
  mounted = await mountApp(engine);
  return { m: mounted, tasks };
}

const column = (m: Mounted, id: string) => one(m.container, `.koe-task-column[data-column="${id}"]`);
const titles = (m: Mounted, id: string) => textsOf(column(m, id), ".koe-task-title");
const filterChips = (m: Mounted) => all(m.container, ".koe-area-filter-chip");
const selectedFilter = (m: Mounted) => filterChips(m).filter((chip) => chip.getAttribute("aria-pressed") === "true").map((chip) => chip.textContent);
const tasksCalls = (m: Mounted, method: string) => m.engine.calls.filter((call) => call.rpc.method === method).map((call) => call.rpc.params);

describe("the Tareas tab", () => {
  it("is on every session of a project, never on one without (the Mac's hiddenTabs)", async () => {
    const { m } = await mount();
    for (const id of [S_MAIN, S_WEB]) {
      await m.open(id, "agent");
      expect(all(m.container, '.koe-session-rail [data-tab="tasks"]').map((tab) => tab.getAttribute("aria-label"))).toEqual(["Tareas"]);
    }
    await m.open(S_LOOSE, "agent");
    expect(all(m.container, '.koe-session-rail [data-tab="tasks"]')).toEqual([]);
  });

  it("its rail badge counts the pending tasks of the session's area, red with one of high priority, and goes on the main tab", async () => {
    const { m, tasks } = await mount();
    // No area: «Tarea 1» (none), «Tarea 2» (medium) and «Tarea 3» (high), with the tab closed.
    await m.open(S_MAIN, "agent");
    const badge = () => all(m.container, '.koe-session-rail [data-tab="tasks"] .koe-ui-badge');
    expect(badge().map((b) => b.textContent)).toEqual(["3"]);
    expect(badge()[0]!.getAttribute("style")).toContain("--koe-system-red");
    // Area «WEB»: «Tarea 2» and «Tarea 3».
    await m.open(S_WEB, "agent");
    expect(badge().map((b) => b.textContent)).toEqual(["2"]);
    // The main tab has none.
    await m.open(S_WEB, "tasks");
    expect(badge()).toEqual([]);
    // The engine's event changes it: «Tarea 3» done leaves «Tarea 2», of medium priority.
    await m.open(S_MAIN, "agent");
    tasks.upsert(P1, task("3", { status: "done", priority: "high", area: "Web" }));
    await m.settle();
    expect(badge().map((b) => b.textContent)).toEqual(["2"]);
    expect(badge()[0]!.getAttribute("style")).toContain("--koe-system-orange");
  });

  it("shows the three columns with their counts, pending by priority, on a session without an area under «Todas»", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    expect(textsOf(m.container, ".koe-task-column-title")).toEqual(["Pendiente", "En curso", "Finalizado"]);
    expect(textsOf(m.container, ".koe-task-column-count")).toEqual(["3", "1", "3"]);
    expect(titles(m, "pending")).toEqual(["Tarea 3", "Tarea 2", "Tarea 1"]);
    expect(textsOf(m.container, ".koe-area-filter-chip")).toEqual(["Todas", "General", "app", "web"]);
    expect(selectedFilter(m)).toEqual(["Todas"]);
  });

  it("a thousand tasks with long notes come by pages, and a task's texts when it is opened", async () => {
    const notes = "requisito ".repeat(2000).trim();
    const seed = Array.from({ length: 1000 }, (_, i) =>
      task(String(i), i < 600 ? { notes } : { status: "done", notes, resolution: "Hecho. ".repeat(100).trim(), completedAt: i }),
    );
    const { m, tasks } = await mount({ seed: { [P1]: seed } });
    await m.open(S_MAIN, "tasks");
    await m.settle();
    // The open ones, and the last finished: seven pages, for the tab and for its badge.
    expect(tasksCalls(m, "task.list").length).toBe(14);
    expect(textsOf(m.container, ".koe-task-column-count")).toEqual(["600", "0", "400"]);
    // The last finished first, with the start of what was done, and its notes' sign.
    expect(titles(m, "done")[0]).toBe("Tarea 999");
    expect(one(column(m, "done"), ".koe-task-resolution").textContent).toMatch(/^Hecho\. Hecho\./);
    expect(one(column(m, "pending"), ".koe-task-notes")).not.toBeNull();

    fireEvent.click(one(column(m, "pending"), ".koe-task-title"));
    await m.settle();
    const field = () => one(document.body, '.koe-task-detail [data-field="notes"] textarea') as HTMLTextAreaElement;
    expect(tasksCalls(m, "task.get").length).toBe(1);
    expect(field().value).toBe(notes);
    // Closed as it was: nothing is sent, so nothing it did not load is lost.
    fireEvent.keyDown(field(), { key: "Escape" });
    await m.settle();
    expect(tasksCalls(m, "task.update")).toEqual([]);
    expect(tasks.tasks(P1)[0]?.notes).toBe(notes);
  }, 30_000);

  it("a task whose texts do not come says so, asks again, and never saves over them", async () => {
    const { m, tasks } = await mount({ seed: { [P1]: [task("1", { notes: "importante" })] } });
    await m.open(S_MAIN, "tasks");
    m.engine.handle(RpcMethods.TaskGet, () => new FakeRpcError("internal", "no"));
    fireEvent.click(one(m.container, ".koe-task-title"));
    await m.settle();
    expect(one(document.body, "[data-task-texts]").getAttribute("data-task-texts")).toBe("failed");
    expect(all(document.body, '.koe-task-detail [data-field="notes"]')).toEqual([]);
    const title = one(document.body, ".koe-task-detail-title") as HTMLTextAreaElement;
    fireEvent.change(title, { target: { value: "Otro" } });
    fireEvent.blur(title);
    await m.settle();
    expect(tasksCalls(m, "task.update").map((params) => readParams(RpcMethods.TaskUpdate, params))).toEqual([
      { scope: "project", scopeId: P1, taskId: task("1").id, title: "Otro" },
    ]);
    expect(tasks.tasks(P1)[0]?.notes).toBe("importante");
  });

  it("opens on the session's area, and the filter shows General or each area", async () => {
    const { m } = await mount();
    await m.open(S_WEB, "tasks");
    // «WEB» matches «web» and «Web» ignoring case; the chip has the project's spelling (its first task's).
    expect(selectedFilter(m)).toEqual(["web"]);
    expect(titles(m, "pending")).toEqual(["Tarea 3", "Tarea 2"]);
    expect(titles(m, "done")).toEqual(["Tarea 6"]);
    // The area chip repeats what the filter says: not shown.
    expect(all(column(m, "pending"), "[data-area-chip]")).toEqual([]);

    fireEvent.click(filterChips(m).find((chip) => chip.textContent === "General")!);
    await m.settle();
    expect(titles(m, "pending")).toEqual(["Tarea 1"]);
    expect(titles(m, "done")).toEqual(["Tarea 5", "Tarea 7"]);
    expect(textsOf(m.container, ".koe-task-column-count")).toEqual(["1", "0", "2"]);

    fireEvent.click(filterChips(m).find((chip) => chip.textContent === "Todas")!);
    await m.settle();
    expect(textsOf(column(m, "pending"), "[data-area-chip]")).toEqual(["Web", "web"]);
  });

  it("paints each card with its title, priority, area and notes", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    const cards = all(column(m, "pending"), ".koe-task-card");
    expect(cards.map((card) => textsOf(card, ".koe-task-priority"))).toEqual([["P1"], ["P2"], []]);
    expect(cards.map((card) => textsOf(card, "[data-area-chip]"))).toEqual([["Web"], ["web"], []]);
    expect(cards.map((card) => all(card, ".koe-task-notes").map((mark) => mark.getAttribute("aria-label")))).toEqual([[], ["Tiene notas"], []]);
  });

  it("creates a task in the filter's area, and the board shows it with the engine's event", async () => {
    const { m, tasks } = await mount();
    await m.open(S_WEB, "tasks");
    const input = within(column(m, "pending")).getByPlaceholderText("Nueva tarea...");
    fireEvent.change(input, { target: { value: "  Desplegar  " } });
    fireEvent.keyDown(input, { key: "Enter" });
    await m.settle();
    // The session's «WEB» goes, and the engine keeps the project's spelling.
    expect(tasksCalls(m, "task.create").map((params) => readParams(RpcMethods.TaskCreate, params).area)).toEqual(["WEB"]);
    expect(tasks.tasks(P1)[0]).toMatchObject({ title: "Desplegar", area: "web", status: "pending" });
    expect((input as HTMLInputElement).value).toBe("");
    expect(titles(m, "pending")).toEqual(["Tarea 3", "Tarea 2", "Desplegar"]);

    // Under «General»: no area.
    fireEvent.click(filterChips(m).find((chip) => chip.textContent === "General")!);
    await m.settle();
    fireEvent.change(input, { target: { value: "Sin área" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await m.settle();
    expect(tasks.tasks(P1)[0]).toMatchObject({ title: "Sin área" });
    expect(tasks.tasks(P1)[0]?.area).toBeUndefined();
    // A blank title sends nothing.
    fireEvent.change(input, { target: { value: "   " } });
    fireEvent.keyDown(input, { key: "Enter" });
    await m.settle();
    expect(tasksCalls(m, "task.create").length).toBe(2);
  });

  it("«Finalizado» shows the start of the resolution, and a finished task has nothing left to do", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "tasks");
    const card = one(column(m, "done"), ".koe-task-card");
    expect(one(card, ".koe-task-resolution").textContent).toBe("Hecho así.\nY comprobado.");
    expect(within(card).getAllByRole("button").map((button) => button.getAttribute("aria-label") ?? button.textContent)).toEqual(["Tarea 5", "Acciones de la tarea"]);
  });

  it("«Finalizado» grows without end: the last ones first, the rest with «Ver más», and those of an area too", async () => {
    // 260 finished, the last ones without an area: web's 70 are the oldest.
    const seed = [task("1"), ...Array.from({ length: 260 }, (_, i) => task(String(1000 + i), { status: i % 2 ? "done" : "verified", completedAt: i, ...(i < 70 ? { area: "web" } : {}) }))];
    const { m, tasks } = await mount({ seed: { [P1]: seed } });
    const count = () => textsOf(m.container, ".koe-task-column-count")[2];
    const more = () => within(column(m, "done")).queryByRole("button", { name: "Ver más" });
    await m.open(S_MAIN, "tasks");
    await m.settle();
    // One page, for the tab and for its badge: the engine's 100, less the open one. The count is of them all, and so are the areas.
    expect(tasksCalls(m, "task.list").length).toBe(2);
    expect([titles(m, "done").length, titles(m, "done")[0], count()]).toEqual([99, "Tarea 1259", "260"]);
    expect(textsOf(m.container, ".koe-area-filter-chip")).toEqual(["Todas", "General", "web"]);

    fireEvent.click(more()!);
    await m.settle();
    expect([titles(m, "done").length, count()]).toEqual([199, "260"]);

    // Another filter has its first ones without asking for them.
    fireEvent.click(filterChips(m).find((chip) => chip.textContent === "web")!);
    await m.settle();
    expect([titles(m, "done").length, titles(m, "done")[0], count()]).toEqual([70, "Tarea 1069", "70"]);
    expect(more()).toBeNull();

    // What is not loaded is counted with the engine's events.
    fireEvent.click(filterChips(m).find((chip) => chip.textContent === "Todas")!);
    await m.settle();
    tasks.upsert(P1, task("1", { status: "done", completedAt: 999 }));
    await m.settle();
    expect([titles(m, "done").length, titles(m, "done")[0], count()]).toEqual([261, "Tarea 1", "261"]);
  });

  it("more finished tasks that do not come say so, and are asked for again", async () => {
    const seed = Array.from({ length: 150 }, (_, i) => task(String(1000 + i), { status: "done", completedAt: i }));
    const { m, tasks } = await mount({ seed: { [P1]: seed } });
    await m.open(S_MAIN, "tasks");
    await m.settle();
    const answer = tasks.methods[RpcMethods.TaskList.name]!;
    m.engine.onRpc(RpcMethods.TaskList.name, () => new FakeRpcError("internal", "no"));
    const more = () => within(column(m, "done")).getByRole("button", { name: "Ver más" });
    fireEvent.click(more());
    await m.settle();
    expect(m.getByRole("alert")).not.toBeNull();
    expect(titles(m, "done").length).toBe(100);
    m.engine.onRpc(RpcMethods.TaskList.name, answer);
    fireEvent.click(more());
    await m.settle();
    expect(titles(m, "done").length).toBe(150);
  });

  it("a change by another client shows at once, without asking for the list again", async () => {
    const { m, tasks } = await mount();
    await m.open(S_MAIN, "tasks");
    const asked = tasksCalls(m, "task.list").length;
    tasks.upsert(P1, { ...TASKS[0]!, status: "in_progress", title: "Movida en el iPhone" });
    await m.settle();
    expect(titles(m, "in_progress")).toEqual(["Movida en el iPhone", "Tarea 4"]);
    expect(tasksCalls(m, "task.list").length).toBe(asked);
  });

  it("an engine's refusal is shown localized, and the board stays as the engine has it", async () => {
    const { m } = await mount();
    m.engine.onRpc(RpcMethods.TaskUpdate.name, () => new FakeRpcError("conflict", "changed"));
    await m.open(S_MAIN, "tasks");
    fireEvent.click(one(column(m, "done"), '[data-action="task-menu"]'));
    fireEvent.click(one(document.body, '[data-menu="task"] [data-group="move"][data-value="pending"]'));
    await m.settle();
    expect(m.getByRole("alert").textContent).toContain("Ha cambiado mientras tanto. Vuelve a intentarlo.");
    expect(titles(m, "done")).toEqual(["Tarea 5", "Tarea 6", "Tarea 7"]);
    fireEvent.click(within(m.getByRole("alert")).getByRole("button", { name: "Cerrar" }));
    await m.settle();
    expect(m.queryByRole("alert")).toBeNull();
  });
});
