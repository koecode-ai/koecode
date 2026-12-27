/*
 * The edge cases common to the tabs of this package, in the window against the fake engine:
 * an engine that goes away with a tab open (readable, without actions, back by itself), the same ids on two engines (never mixed; a plan's
 * notification leads to its own engine), and a large plan (its upsert applied at once, repainting only the
 * step that changed).
 */
import { FakeNotificationSystem, NotificationService } from "@koe/platform";
import { FakeEngine, KoeWireFixtures } from "@koe/testing";
import type { KnowledgeEntry, Plan, Project, Session, Task } from "@koecode/koewire";
import { cleanup } from "@testing-library/react";
import { act } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { PLAN_TARGET_ID } from "../src/index";
import { FakePlans, FakeTasks, fakeKnowledge, fakePlans, fakeProject, fakeTasks, plan, planStep } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const S_LOOSE = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
const id = (prefix: string, n: number) => `${prefix}-0000-4000-8000-${n.toString().padStart(12, "0")}`;
const PLAN = id("0000aaaa", 1);
const TASK = (n: number) => id("0000eeee", n);
const ENTRY = id("0000bbbb", 1);

function project(name: string): Project {
  return { ...KoeWireFixtures.project(P1, { name }), rootDirectory: `/home/ana/${name}`, mainSessionId: S_MAIN };
}

function sessions(): Session[] {
  return [KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }), KoeWireFixtures.session(S_LOOSE, { name: "suelta", sortOrder: 1 })];
}

function task(title: string): Task {
  return { id: TASK(1), title, status: "pending", priority: "none", createdAt: 0 };
}

function entry(title: string): KnowledgeEntry {
  return { id: ENTRY, kind: "note", slug: "nota", title, description: "", tags: [], createdAt: 0, updatedAt: 0, author: "user", reviewed: true };
}

function openPlan(title: string): Plan {
  return plan({ id: PLAN, projectId: P1, number: 1, title, status: "drafting", steps: [planStep({ number: 1, title })] });
}

/** An engine with every domain of this package, and the same ids as any other built here. */
function engine(name: string): { engine: FakeEngine; tasks: FakeTasks; plans: FakePlans } {
  const tasks = fakeTasks({ [P1]: [task(`Tarea de ${name}`)] });
  const plans = fakePlans({ plans: [openPlan(`Plan de ${name}`)] });
  const knowledge = fakeKnowledge({ [P1]: [{ entry: entry(`Nota de ${name}`), body: `Cuerpo de ${name}`, files: [] }] });
  return {
    engine: new FakeEngine({ name, projects: [project(name)], sessions: sessions(), domains: [tasks, plans, knowledge, fakeProject()] }),
    tasks,
    plans,
  };
}

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
});

const count = (m: Mounted, method: string) => m.engine.calls.filter((call) => call.rpc.method === method).length;

describe("an engine that goes away with a tab open", () => {
  it("Tareas: the last board, readable and without actions; back, it loads again by itself", async () => {
    const { engine: e } = engine("este");
    mounted = await mountApp(e);
    const m = mounted;
    await m.open(S_MAIN, "tasks");
    expect(one(m.container, ".koe-tasks").getAttribute("data-offline")).toBeNull();
    expect(all(m.container, ".koe-task-add")).toHaveLength(1);
    const asked = count(m, "task.list");

    expect(all(m.container, '.koe-tasks [data-data-status="offline"]'), "no banner while connected").toEqual([]);

    m.engine.dropConnections();
    await m.settle();
    expect(one(m.container, ".koe-tasks").getAttribute("data-offline")).toBe("true");
    // The banner over the board: no connection, what shows may not be up to date.
    const banner = one(m.container, '.koe-tasks [data-data-status="offline"]');
    expect(banner.getAttribute("role")).toBe("note");
    expect(banner.textContent).toContain("Sin conexión con el motor");
    expect(banner.textContent).toContain("Lo que ves puede no estar al día.");
    expect(textsOf(m.container, ".koe-task-title")).toEqual(["Tarea de este"]);
    expect(all(m.container, ".koe-task-add")).toEqual([]);
    expect(one(m.container, ".koe-task-card").hasAttribute("data-drag-disabled")).toBe(true);

    m.connections.wakeUpAll();
    await m.settle();
    expect(one(m.container, ".koe-tasks").getAttribute("data-offline")).toBeNull();
    expect(all(m.container, '.koe-tasks [data-data-status="offline"]'), "the banner goes with the engine back").toEqual([]);
    expect(count(m, "task.list")).toBeGreaterThan(asked);
    expect(all(m.container, ".koe-task-add")).toHaveLength(1);
  });

  it("Plan: the last plan, readable and without controls; back, its actions return", async () => {
    const { engine: e } = engine("este");
    mounted = await mountApp(e);
    const m = mounted;
    await m.open(S_MAIN, "plan");
    expect(one(m.container, ".koe-plan").getAttribute("data-connected")).toBe("true");
    const controls = all(m.container, ".koe-plan-header [data-control]").length;
    expect(controls).toBeGreaterThan(0);

    m.engine.dropConnections();
    await m.settle();
    expect(one(m.container, ".koe-plan").getAttribute("data-connected")).toBe("false");
    expect(one(m.container, ".koe-plan-header .koe-plan-title").textContent).toBe("Plan de este");
    expect(all(m.container, ".koe-plan-header [data-control]")).toEqual([]);

    m.connections.wakeUpAll();
    await m.settle();
    expect(one(m.container, ".koe-plan").getAttribute("data-connected")).toBe("true");
    expect(all(m.container, ".koe-plan-header [data-control]")).toHaveLength(controls);
  });

  it("Contexto: the last list, readable, without «+ Añadir»; back, it returns", async () => {
    const { engine: e } = engine("este");
    mounted = await mountApp(e);
    const m = mounted;
    await m.open(S_MAIN, "context");
    const browser = () => one(m.container, ".koe-knowledge-browser");
    expect(browser().getAttribute("data-offline")).toBeNull();
    const add = () => one(browser(), ".koe-knowledge-new-button") as HTMLButtonElement;
    expect(add().disabled).toBe(false);

    m.engine.dropConnections();
    await m.settle();
    expect(browser().getAttribute("data-offline")).toBe("true");
    expect(textsOf(m.container, ".koe-knowledge-entry .koe-knowledge-row-title")).toEqual(["Nota de este"]);
    expect(add().disabled).toBe(true);

    m.connections.wakeUpAll();
    await m.settle();
    expect(browser().getAttribute("data-offline")).toBeNull();
    expect(add().disabled).toBe(false);
  });
});

describe("the same ids on two engines", () => {
  async function twoEngines() {
    const own = engine("este");
    const system = new FakeNotificationSystem();
    mounted = await mountApp(own.engine, { notifications: new NotificationService(system) });
    const remote = engine("servidor");
    const remoteId = await mounted.addRemote(remote.engine);
    return { m: mounted, own, remote, remoteId, system };
  }

  it("a task, a plan and an entry with the same id are each their engine's", async () => {
    const { m, remoteId } = await twoEngines();
    await m.open(S_MAIN, "tasks");
    expect(textsOf(m.container, ".koe-task-title")).toEqual(["Tarea de este"]);
    await m.open(S_MAIN, "tasks", remoteId);
    expect(textsOf(m.container, ".koe-task-title")).toEqual(["Tarea de servidor"]);

    await m.open(S_MAIN, "plan");
    expect(one(m.container, ".koe-plan-header .koe-plan-title").textContent).toBe("Plan de este");
    await m.open(S_MAIN, "plan", remoteId);
    expect(one(m.container, ".koe-plan-header .koe-plan-title").textContent).toBe("Plan de servidor");

    await m.open(S_MAIN, "context");
    expect(textsOf(m.container, ".koe-knowledge-entry .koe-knowledge-row-title")).toEqual(["Nota de este"]);
    await m.open(S_MAIN, "context", remoteId);
    expect(textsOf(m.container, ".koe-knowledge-entry .koe-knowledge-row-title")).toEqual(["Nota de servidor"]);
  });

  it("a change on one engine does not reach the other's task with that id", async () => {
    const { m, remote, remoteId } = await twoEngines();
    await m.open(S_MAIN, "tasks", remoteId);
    remote.tasks.upsert(P1, task("Cambiada en el servidor"));
    await m.settle();
    expect(textsOf(m.container, ".koe-task-title")).toEqual(["Cambiada en el servidor"]);
    await m.open(S_MAIN, "tasks");
    expect(textsOf(m.container, ".koe-task-title")).toEqual(["Tarea de este"]);
  });

  it("a notification about a plan leads to its own engine", async () => {
    const { m, remoteId, system } = await twoEngines();
    // The engine's alert about a plan names it with the destination «plan» (the same plan id on both engines).
    m.app.context.notifications.show({ id: "alert", title: "Plan", body: "", target: { kind: "target", targetId: PLAN_TARGET_ID, data: { engineId: remoteId, projectId: P1, planId: PLAN } } });
    await act(async () => system.click("alert"));
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual({ engineId: remoteId, sessionId: S_MAIN });
    expect(one(m.container, ".koe-plan-header .koe-plan-title").textContent).toBe("Plan de servidor");
  });
});

describe("a large plan", () => {
  /** Dozens of steps with a long goal: a plan.upsert of hundreds of KB. */
  function largePlan(): Plan {
    const steps = Array.from({ length: 60 }, (_, i) => planStep({ number: i + 1 }));
    return plan({ id: PLAN, projectId: P1, number: 1, title: "Grande", status: "drafting", goal: "Mucho. ".repeat(60_000), steps });
  }

  it("keeps the tab responsive and repaints only the step that changed", async () => {
    const big = largePlan();
    const plans = fakePlans({ plans: [big] });
    mounted = await mountApp(new FakeEngine({ name: "este", projects: [project("este")], sessions: sessions(), domains: [plans] }));
    const m = mounted;
    await m.open(S_MAIN, "plan");
    expect(all(m.container, ".koe-plan-step-row")).toHaveLength(60);

    const rows = new Map(all(m.container, ".koe-plan-step-row").map((row) => [row.getAttribute("data-step"), row]));
    const changed = { ...big.steps![41]!, title: "Paso 42, renombrado" };
    const updated = { ...big, steps: big.steps!.map((t) => (t.id === changed.id ? changed : t)) };
    // The whole plan goes out once more, as the engine's upsert can (hundreds of KB).
    expect(JSON.stringify(updated).length).toBeGreaterThan(300_000);

    const touched = new Set<Element>();
    const observer = new MutationObserver((records) => {
      for (const record of records) {
        const node = record.target instanceof Element ? record.target : record.target.parentElement;
        const row = node?.closest(".koe-plan-step-row");
        if (row !== null && row !== undefined) touched.add(row);
      }
    });
    observer.observe(one(m.container, ".koe-plan-steps-table"), { subtree: true, childList: true, characterData: true, attributes: true });
    const started = performance.now();
    plans.upsert(updated, { changed: [changed.id] });
    await m.settle();
    const took = performance.now() - started;
    observer.disconnect();

    expect(one(m.container, `.koe-plan-step-row[data-step="${changed.number}"] .koe-plan-step-open`).textContent).toBe("Paso 42, renombrado");
    expect([...touched].map((row) => row.getAttribute("data-step"))).toEqual([String(changed.number)]);
    // The other rows are the same elements, untouched.
    for (const row of all(m.container, ".koe-plan-step-row")) expect(row).toBe(rows.get(row.getAttribute("data-step")));
    expect(took).toBeLessThan(2_000);
  });
});
