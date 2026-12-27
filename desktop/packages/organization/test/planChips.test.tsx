/*
 * The plans' chips in the project's bar, painted in the window's slot `session.projectBar`
 * against the fake engine's plans domain: which plans, in which order, what each says, its colour, and
 * where a click goes.
 */
import { FakeEngine, KoeWireFixtures } from "@koe/testing";
import { type Plan } from "@koecode/koewire";
import { cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { chipTint, planChips } from "../src/index";
import { FakePlans, fakePlans, plan, planStep, summaryOf } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
const P2 = "22222222-2222-4222-8222-222222222222";
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const S_OTHER = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const S_EMPTY = "dddddddd-dddd-4ddd-8ddd-dddddddddddd";

const id = (prefix: string, n: number) => `${prefix}-0000-4000-8000-${n.toString().padStart(12, "0")}`;
const PLAN = (n: number) => id("0000aaaa", n);
/** Running, 2 of its 5 steps done. */
function runningPlan(): Plan {
  return plan({
    id: PLAN(1),
    projectId: P1,
    number: 1,
    title: "Una migración con un título bastante más largo de lo que cabe en un chip",
    status: "running",
    startedAt: 1_000,
    steps: [1, 2, 3, 4, 5].map((number) => planStep({ number, status: number <= 2 ? "done" : "pending" })),
  });
}

const attentionPlan = () => plan({ id: PLAN(2), projectId: P1, number: 2, title: "Motor", status: "needs_attention", startedAt: 1_000 });
const draftingPlan = () => plan({ id: PLAN(3), projectId: P1, number: 3, title: "Escritorio", status: "drafting" });
const archivedPlan = () => plan({ id: PLAN(4), projectId: P1, number: 4, title: "Antiguo", status: "archived" });

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
});

async function mount(plans: readonly Plan[]): Promise<{ m: Mounted; fake: FakePlans }> {
  const fake = fakePlans({ plans });
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: [{ ...KoeWireFixtures.project(P1, { name: "koecode app" }), mainSessionId: S_MAIN }, KoeWireFixtures.project(P2, { name: "vacío" })],
    sessions: [
      KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }),
      KoeWireFixtures.session(S_OTHER, { name: "otra", projectId: P1, sortOrder: 1 }),
      KoeWireFixtures.session(S_EMPTY, { name: "vacía", projectId: P2, sortOrder: 2 }),
    ],
    domains: [fake],
  });
  mounted = await mountApp(engine);
  return { m: mounted, fake };
}

const bar = (m: Mounted) => one(m.container, '[data-slot="session.projectBar"]');
const chips = (m: Mounted) => all(bar(m), ".koe-plan-chip:not(.koe-plan-chip-more)");
const selectedTab = (m: Mounted) => one(m.container, '.koe-session-rail [aria-selected="true"]').getAttribute("data-tab");

describe("the plans' chips", () => {
  it("show two open plans, the one needing the user first, and «+1» naming the hidden one", async () => {
    const { m } = await mount([runningPlan(), attentionPlan(), draftingPlan(), archivedPlan()]);
    await m.open(S_OTHER, "agent");
    expect(textsOf(bar(m), ".koe-plan-chip-title")).toEqual(["Motor", runningPlan().title]);
    expect(textsOf(bar(m), ".koe-plan-chip-status")).toEqual(["Necesita atención", "En marcha"]);
    // «terminados/total» only on a plan with steps.
    expect(chips(m).map((chip) => chip.querySelector(".koe-plan-chip-count")?.textContent ?? null)).toEqual([null, "2/5"]);
    expect(chips(m).map((chip) => chip.getAttribute("data-tint"))).toEqual(["attention", "running"]);
    // The title is cut by the chip; its help says it all.
    expect(chips(m)[1]!.title).toBe(runningPlan().title);
    const more = one(bar(m), ".koe-plan-chip-more");
    expect(more.textContent).toBe("+1");
    expect(more.title).toBe("Más planes abiertos: Escritorio · En definición");
    expect(more.getAttribute("data-tint")).toBe("secondary");
    // The archived plan is nowhere.
    expect(bar(m).textContent).not.toContain("Antiguo");
  });

  it("open the Plan tab on their plan in the session on screen, and «+N» as it was", async () => {
    const { m } = await mount([runningPlan(), attentionPlan(), draftingPlan()]);
    await m.open(S_OTHER, "agent");
    fireEvent.click(chips(m)[1]!);
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual({ engineId: "own", sessionId: S_OTHER });
    expect(selectedTab(m)).toBe("plan");
    expect(one(m.container, ".koe-plan-header .koe-plan-title").textContent).toBe(runningPlan().title);

    await m.open(S_OTHER, "agent");
    fireEvent.click(one(bar(m), ".koe-plan-chip-more"));
    await m.settle();
    expect(selectedTab(m)).toBe("plan");
    // As it was: still the plan chosen with the chip.
    expect(one(m.container, ".koe-plan-header .koe-plan-title").textContent).toBe(runningPlan().title);
  });

  it("follow the engine: a plan that ends or needs the user changes them", async () => {
    const { m, fake } = await mount([runningPlan(), draftingPlan()]);
    await m.open(S_MAIN, "agent");
    expect(textsOf(bar(m), ".koe-plan-chip-status")).toEqual(["En marcha", "En definición"]);
    fake.upsert({ ...draftingPlan(), status: "needs_attention" });
    await m.settle();
    expect(textsOf(bar(m), ".koe-plan-chip-title")).toEqual(["Escritorio", runningPlan().title]);
    fake.upsert({ ...runningPlan(), status: "completed" });
    fake.upsert({ ...draftingPlan(), status: "merged" });
    await m.settle();
    expect(all(bar(m), ".koe-plan-chips")).toEqual([]);
  });

  it("add nothing without open plans", async () => {
    const { m } = await mount([runningPlan(), archivedPlan()]);
    await m.open(S_EMPTY, "agent");
    expect(all(m.container, ".koe-plan-chips")).toEqual([]);
  });
});

describe("planChips and chipTint", () => {
  it("keep the Mac's order and colours", () => {
    const summaries = [draftingPlan(), runningPlan(), attentionPlan(), archivedPlan(), { ...draftingPlan(), id: PLAN(9), number: 9, status: "paused" as const }].map(summaryOf);
    const { shown, hidden } = planChips(summaries);
    expect(shown.map((item) => item.status)).toEqual(["needs_attention", "running"]);
    expect(hidden.map((item) => item.status)).toEqual(["paused", "drafting"]);
    expect(chipTint(["drafting", "running"])).toBe("running");
    expect(chipTint(["running", "needs_attention"])).toBe("attention");
    expect(chipTint(["paused", "drafting"])).toBe("secondary");
  });
});

describe("the project in the project's bar", () => {
  it("comes first, with its badge and name, and opens the project's main session on the Agent tab (the Mac's ProjectBarView)", async () => {
    const { m } = await mount([runningPlan()]);
    await m.open(S_OTHER, "plan");
    const name = one(bar(m), '[data-action="open-project"]');
    expect(bar(m).firstElementChild?.contains(name)).toBe(true);
    expect(one(name, ".koe-project-bar-name-text").textContent).toBe("koecode app");
    expect(name.querySelector(".koe-badge")).not.toBeNull();
    expect(name.getAttribute("title")).toBe("Ver proyecto");

    fireEvent.click(name);
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual({ engineId: "own", sessionId: S_MAIN });
    expect(selectedTab(m)).toBe("agent");
  });
});
