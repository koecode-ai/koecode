/*
 * What the Plan tab shows around the table of a plan made of steps, painted in the window against the fake engine: its
 * header and the one action due, the orange cards of what waits for the person, integrating it, «Más datos del plan»,
 * its card among others and its chip, and the number on the tab.
 */
import { FakeEngine, KoeWireFixtures, readParams } from "@koe/testing";
import { type Plan, type PlanOwnerKind, type PlanStep, type PlanStop, type PlanStopReason, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type FakePlans, fakePlans, fakePower, longPlan, plan, planStep, planUuid, stepUuid } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const PROJECT = "11111111-1111-4111-8111-111111111111";
const SESSION = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const NOW = Date.now();
const minutesAgo = (minutes: number) => NOW - minutes * 60_000 - 5_000;

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
  vi.restoreAllMocks();
});

function engineOf(plans: FakePlans, o: { id?: string } = {}): FakeEngine {
  return new FakeEngine({
    name: "este-equipo",
    ...(o.id === undefined ? {} : { engineId: o.id }),
    projects: [KoeWireFixtures.project(PROJECT, { name: "recetas" })],
    sessions: [KoeWireFixtures.session(SESSION, { name: "main", projectId: PROJECT, sortOrder: 0 })],
    domains: [plans, fakePower(false)],
  });
}

async function mount(values: readonly Plan[], tab: "plan" | "agent" = "plan"): Promise<{ m: Mounted; plans: FakePlans }> {
  const plans = fakePlans({ plans: values });
  mounted = await mountApp(engineOf(plans));
  await mounted.open(SESSION, tab);
  return { m: mounted, plans };
}

/** A stop as the engine gives it; its text is the engine's own, with no code of this app's catalogue. */
const stop = (o: Partial<PlanStop> & { reason: PlanStopReason }): PlanStop => ({ text: { code: "sample", text: `Dice ${o.reason}.` }, at: minutesAgo(57), ...o });
const stopped = (number: number, o: Partial<PlanStep> & { stop: PlanStop }): PlanStep => planStep({ number, status: "stopped", startedAt: minutesAgo(80), ...o });

function stepPlan(o: Partial<Plan> & { number?: number; owner?: PlanOwnerKind } = {}): Plan {
  const { owner, number = 1, ...rest } = o;
  return plan({
    id: planUuid("aaaaaaaa", number),
    projectId: PROJECT,
    number,
    title: `Plan ${number}`,
    status: "needs_attention",
    startedAt: minutesAgo(331),
    run: { branch: `plan/${number}`, worktrees: [], ...(owner === undefined ? {} : { owner }) },
    steps: [planStep({ number: 1, status: "done", startedAt: minutesAgo(300), finishedAt: minutesAgo(100) }), stopped(2, { stop: stop({ reason: "question" }) })],
    ...rest,
  });
}

const header = (m: Mounted) => one(m.container, ".koe-plan-header");
const pill = (m: Mounted) => one(header(m), "[data-plan-status]");
const controls = (m: Mounted) => all(header(m), "[data-control]").map((button) => button.getAttribute("data-control"));
const facts = (m: Mounted) => Object.fromEntries(all(header(m), "[data-fact]").map((fact) => [fact.getAttribute("data-fact"), fact.textContent]));
const cards = (m: Mounted) => all(m.container, ".koe-plan-waiting-card");
const badge = (m: Mounted) => textsOf(m.container, '.koe-session-rail [data-tab="plan"] .koe-ui-badge');
const sent = <P,>(m: Mounted, method: RpcMethod<P, unknown>): P[] => m.engine.calls.filter((call) => call.rpc.method === method.name).map((call) => readParams(method, call.rpc.params));

async function press(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}

async function menuOf(m: Mounted): Promise<(string | null)[]> {
  await press(m, one(header(m), '[data-action="plan-actions"]'));
  return all(document.body, '[data-menu="plan-actions"] [data-action]').map((item) => item.getAttribute("data-action"));
}

describe("the header of a plan made of steps", () => {
  it("says the steps finished, its time without seconds, who works and what waits, and none of the old totals", async () => {
    const { m } = await mount([longPlan("running", { projectId: PROJECT, now: NOW })]);
    expect(facts(m)).toEqual({ steps: "27 de 42 pasos", elapsed: "Lleva 10 h 20 min", working: "1 trabajando", waiting: "1 te espera" });
    expect(all(header(m), "[data-total]")).toEqual([]);
    // A dot, not an activity indicator: only the row of the step at work has one.
    expect(all(header(m), ".koe-ui-spinner")).toEqual([]);
    expect(m.container.querySelector('[data-fact="waiting"]')!.className).toContain("koe-plan-waits");
  });

  it("a completed plan with nothing to review says it, with its corrections, and what it took", async () => {
    const { m, plans } = await mount([longPlan("completed", { projectId: PROJECT, now: NOW })]);
    expect(facts(m)).toEqual({ steps: "42 de 42 pasos", elapsed: "Tardó 10 h 00 min", reviewed: "Todo revisado · 1 ronda de corrección" });
    plans.upsert({ ...longPlan("completed", { projectId: PROJECT, now: NOW }), unreviewed: true });
    await m.settle();
    expect(facts(m)).not.toHaveProperty("reviewed");
    expect(one(header(m), "[data-unreviewed]").textContent).toBe("Sin revisar");
  });

  it("has one action beside its status, and aborting, archiving and deleting in «⋯»", async () => {
    const { m, plans } = await mount([stepPlan()]);
    const expected: Readonly<Record<string, readonly [readonly string[], readonly string[]]>> = {
      drafting: [["start"], ["archive", "delete"]],
      running: [["pause"], ["abort", "archive", "delete"]],
      needs_attention: [["pause"], ["abort", "archive", "delete"]],
      paused: [["resume"], ["abort", "archive", "delete"]],
      merged: [[], ["archive", "delete"]],
    };
    for (const [status, [actions, menu]] of Object.entries(expected)) {
      plans.upsert(stepPlan({ status: status as Plan["status"], steps: [planStep({ number: 1 })] }));
      await m.settle();
      expect(controls(m), status).toEqual(actions);
      expect(await menuOf(m), status).toEqual(menu);
      // The button closes it too.
      await press(m, one(header(m), '[data-action="plan-actions"]'));
    }
  });

  it("has its state and its action on a line of their own, under the title, where its table is narrow", async () => {
    let width = 560;
    const realRect = Element.prototype.getBoundingClientRect;
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
      return this.classList.contains("koe-plan-header") ? new DOMRect(0, 0, width, 100) : realRect.call(this);
    });
    const line = (m: Mounted, row: string) => all(header(m), `${row} :is(.koe-plan-title, [data-plan-status], [data-unreviewed], [data-control], [data-action="plan-actions"])`).map((piece) => piece.textContent);
    const { m } = await mount([stepPlan({ unreviewed: true })]);
    expect(line(m, ".koe-plan-title-row")).toEqual(["Plan 1", "Necesita atención", "Sin revisar", "Pausar", ""]);
    expect(all(header(m), ".koe-plan-state-row")).toEqual([]);
    mounted?.stop();
    cleanup();
    width = 559;
    const { m: narrow } = await mount([stepPlan({ unreviewed: true })]);
    expect(line(narrow, ".koe-plan-title-row")).toEqual(["Plan 1", ""]);
    expect(line(narrow, ".koe-plan-state-row")).toEqual(["Necesita atención", "Sin revisar", "Pausar"]);
  });

  it("launches a plan of steps, and aborts it from «⋯» only after confirming", async () => {
    const { m } = await mount([stepPlan({ status: "drafting", steps: [planStep({ number: 1 })] })]);
    const start = one(header(m), '[data-control="start"]') as HTMLButtonElement;
    expect(start.disabled).toBe(false);
    await press(m, start);
    expect(sent(m, RpcMethods.PlanStart)).toHaveLength(1);
    expect(controls(m)).toEqual(["pause"]);
    await menuOf(m);
    await press(m, one(document.body, '[data-menu="plan-actions"] [data-action="abort"]'));
    expect(sent(m, RpcMethods.PlanAbort)).toEqual([]);
    await press(m, all(document.body, '[role="alertdialog"] button').find((button) => button.textContent === "Abortar")!);
    expect(sent(m, RpcMethods.PlanAbort)).toHaveLength(1);
  });

  it("the status is orange only when it needs the person, and grey paused or when it needs Koe", async () => {
    const { m, plans } = await mount([stepPlan()]);
    const tint = () => pill(m).getAttribute("style") ?? "";
    expect(tint()).toContain("orange");
    plans.upsert(stepPlan({ owner: "koe" }));
    await m.settle();
    expect(tint()).not.toContain("orange");
    expect(facts(m)).not.toHaveProperty("waiting");
    plans.upsert(stepPlan({ status: "paused" }));
    await m.settle();
    expect(tint()).not.toContain("orange");
  });

  it("cuts the goal to two lines, its paragraphs one after another, and shows it whole with «Ver todo»", async () => {
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(80);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(40);
    const { m } = await mount([stepPlan({ goal: "Primera parte. Y sigue.\n\nOtro párrafo." })]);
    const goal = () => one(header(m), ".koe-plan-goal");
    expect(one(goal(), "p").textContent).toBe("Primera parte. Y sigue. Otro párrafo.");
    await press(m, one(goal(), "button"));
    expect(goal().dataset["expanded"]).toBe("true");
    expect(one(goal(), "button").textContent).toBe("Ver menos");
  });

  it("a goal that fits has no «Ver todo»", async () => {
    const { m } = await mount([stepPlan({ goal: "Corto.\n\nY claro." })]);
    expect(all(header(m), ".koe-plan-goal button")).toEqual([]);
  });
});

describe("what waits for the person", () => {
  it("has a card per stop, with its block, its cause, the engine's words, since when and what its button opens", async () => {
    const { m } = await mount([longPlan("running", { projectId: PROJECT, now: NOW })]);
    expect(cards(m)).toHaveLength(1);
    const card = cards(m)[0]!;
    expect(one(card, ".koe-plan-waiting-title").textContent).toBe("Bloque 4 · La web, con la misma búsqueda y las mismas colecciones: contrato por aprobar");
    expect(one(card, ".koe-plan-waiting-says").textContent).toContain("Número de criterios: 4.");
    expect(one(card, ".koe-plan-waiting-since").textContent).toBe("espera desde hace 2 h 32 min");
    expect(one(card, "button").textContent).toBe("Revisar contrato");
    await press(m, one(card, "button"));
    // The step opens: its row is on the table, inside its block.
    expect(one(m.container, ".koe-plan-step-row[data-selected]").dataset["step"]).toBe("36");
  });

  it("says each cause of a stop in its own words", async () => {
    const causes: [Partial<PlanStop> & { reason: PlanStopReason }, string, string][] = [
      [{ reason: "question" }, "pregunta de su agente", "Responder"],
      [{ reason: "cannot" }, "su agente dice que no se puede hacer", "Revisar"],
      [{ reason: "approval", approval: "contract" }, "contrato por aprobar", "Revisar contrato"],
      [{ reason: "approval", approval: "changed_contract" }, "contrato por aprobar", "Revisar contrato"],
      [{ reason: "approval", approval: "checkpoint" }, "punto de control por aceptar", "Revisar"],
      [{ reason: "approval" }, "aprobación pendiente", "Revisar"],
      [{ reason: "cut_off" }, "su agente se cortó dos veces", "Revisar"],
      [{ reason: "agent" }, "su agente no se puede ejecutar", "Revisar"],
      [{ reason: "git" }, "git falló en su copia de trabajo", "Revisar"],
      [{ reason: "rounds" }, "revisión con bloqueantes sin corregir", "Revisar"],
      [{ reason: "ownership" }, "cambió archivos de otro paso", "Revisar"],
      [{ reason: "growth" }, "su agente pidió más pasos de los que admite el plan", "Revisar"],
      [{ reason: "de_mañana" as PlanStopReason }, "de_mañana", "Revisar"],
    ];
    const { m } = await mount([stepPlan({ steps: causes.map(([cause], index) => stopped(index + 1, { stop: stop(cause) })) })]);
    expect(cards(m).map((card) => [one(card, ".koe-plan-waiting-title").textContent, one(card, "button").textContent])).toEqual(
      causes.map(([, says, button], index) => [`#${index + 1} Paso ${index + 1}: ${says}`, button]),
    );
    expect(textsOf(cards(m)[0]!, ".koe-plan-waiting-says")).toEqual(["Dice question."]);
    expect(textsOf(cards(m)[0]!, ".koe-plan-waiting-since")).toEqual(["espera desde hace 57 min"]);
  });

  it("a plan of Koe's has no cards: it integrates from the header", async () => {
    const { m, plans } = await mount([stepPlan({ owner: "koe" })]);
    expect(cards(m)).toEqual([]);
    plans.upsert(stepPlan({ owner: "koe", status: "completed", finishedAt: NOW, steps: [planStep({ number: 1, status: "done" })] }));
    await m.settle();
    expect(cards(m)).toEqual([]);
    expect(controls(m)).toEqual(["integrate"]);
  });
});

describe("integrating a completed plan", () => {
  const completed = (o: Partial<Plan> = {}) => stepPlan({ status: "completed", finishedAt: NOW, steps: [planStep({ number: 1, status: "done" }), planStep({ number: 2, status: "done" })], ...o });

  it("the person does it from its card, and not from the header", async () => {
    const { m } = await mount([completed()]);
    expect(cards(m).map((card) => one(card, ".koe-plan-waiting-title").textContent)).toEqual(["Hecho y revisado: te toca integrarlo"]);
    expect(cards(m)[0]!.textContent).toContain("Al integrarlo, la rama plan/1 entra en la tuya.");
    expect(all(header(m), ".koe-plan-title-row [data-control]")).toEqual([]);
    await press(m, one(cards(m)[0]!, '[data-control="integrate"]'));
    expect(sent(m, RpcMethods.PlanIntegrate)).toEqual([{ planId: planUuid("aaaaaaaa", 1) }]);
    expect(pill(m).textContent).toBe("Integrado");
    expect(cards(m)).toEqual([]);
  });

  it("one with changes no review covers integrates only once the person accepts it, and leaves it when they cancel", async () => {
    const { m } = await mount([completed({ unreviewed: true, unreviewedSteps: [stepUuid(2)] })]);
    expect(one(cards(m)[0]!, ".koe-plan-waiting-title").textContent).toBe("Hecho: te toca integrarlo");
    const ask = () => press(m, one(cards(m)[0]!, '[data-control="integrate"]'));
    const notice = () => m.container.querySelector<HTMLElement>('[data-notice="unreviewed"]');
    expect(notice()).toBeNull();
    await ask();
    expect(pill(m).dataset["planStatus"]).toBe("completed");
    expect(textsOf(notice()!, "li")).toEqual(["#2 Paso 2"]);
    // It is asked, not told as a failure.
    expect(all(m.container, "[data-problem]")).toEqual([]);
    await press(m, one(notice()!, '[data-action="cancel-integrate"]'));
    expect(notice()).toBeNull();
    await ask();
    await press(m, one(notice()!, '[data-action="integrate-unreviewed"]'));
    expect(sent(m, RpcMethods.PlanIntegrate).map((params) => params.acceptUnreviewed)).toEqual([undefined, undefined, true]);
    expect(pill(m).dataset["planStatus"]).toBe("merged");
    expect(notice()).toBeNull();
  });
});

describe("«Más datos del plan»", () => {
  const data = (m: Mounted) => Object.fromEntries(all(m.container, "[data-datum]").map((row) => [row.dataset["datum"], [one(row, "dt").textContent, one(row, "dd").textContent]]));

  it("is folded, with the branch, the worktrees, the agents and the cost", async () => {
    const { m } = await mount([longPlan("running", { projectId: PROJECT, now: NOW })]);
    expect(data(m)).toEqual({});
    await press(m, one(m.container, '[data-action="more-data"]'));
    const shown = data(m);
    expect(Object.keys(shown)).toEqual(["branch", "worktrees", "agents", "cost"]);
    expect(shown["branch"]).toEqual(["Rama", "plan/21-biblioteca-en-todos-los-dispositivos"]);
    expect(shown["worktrees"]).toEqual(["Worktrees", "3: el del plan y uno por cada bloque en paralelo"]);
    expect(shown["agents"]![1]).toMatch(/^\d+, con .* de agente y [\d.]+ turnos$/);
    expect(shown["cost"]![0]).toBe("Coste (según los agentes)");
    expect(shown["cost"]![1]).toMatch(/^\d+,\d\d\sUSD$/);
  });

  it("leaves out what the engine did not give, and is not there when it gave nothing", async () => {
    const { m, plans } = await mount([stepPlan({ spend: { agents: 2, usage: { wallClockMs: 90 * 60_000, turns: 0, inputTokens: 0, outputTokens: 0 } } })]);
    await press(m, one(m.container, '[data-action="more-data"]'));
    expect(data(m)).toEqual({ branch: ["Rama", "plan/1"], agents: ["Agentes", "2, con 1 h 30 min de agente"] });
    const { run: _run, spend: _spend, ...bare } = stepPlan({ status: "drafting" });
    plans.upsert(bare);
    await m.settle();
    expect(all(m.container, '[data-action="more-data"]')).toEqual([]);
  });
});

describe("a plan of steps among others", () => {
  it("its card counts steps and says who works and what waits, also when another one is shown; one that needs Koe is grey", async () => {
    const { m } = await mount([stepPlan({ number: 1 }), stepPlan({ number: 2, owner: "koe" }), stepPlan({ number: 3, status: "drafting", steps: [planStep({ number: 1 })] })]);
    const card = (number: number) => one(m.container, `.koe-plan-card[data-plan-id="${planUuid("aaaaaaaa", number)}"]`);
    expect(one(card(1), ".koe-plan-card-count").textContent).toBe("1/2");
    expect(one(card(1), ".koe-plan-card-foot").textContent).toBe("1 te espera");
    expect(one(card(1), "[data-plan-status]").getAttribute("style")).toContain("orange");
    expect(one(card(2), ".koe-plan-card-foot").textContent).toBe("1 de 2 pasos terminados");
    expect(one(card(2), "[data-plan-status]").getAttribute("style")).not.toContain("orange");
    expect(one(card(3), ".koe-plan-card-foot").textContent).toBe("0 de 1 pasos terminados");
  });

  it("its chip counts steps, and one that needs Koe does not stand out", async () => {
    const { m } = await mount([stepPlan({ number: 1 }), stepPlan({ number: 2, owner: "koe" })], "agent");
    const chips = all(m.container, ".koe-plan-chip").map((chip) => [one(chip, ".koe-plan-chip-title").textContent, chip.dataset["tint"], one(chip, ".koe-plan-chip-count").textContent]);
    expect(chips).toEqual([
      ["Plan 2", "secondary", "1/2"],
      ["Plan 1", "attention", "1/2"],
    ]);
  });
});

describe("the number on the Plan tab", () => {
  it("counts the stops of every open plan that wait for the person, with the tab closed, and follows each plan", async () => {
    const two = [stopped(1, { stop: stop({ reason: "question" }) }), stopped(2, { stop: stop({ reason: "git" }) })];
    const { m, plans } = await mount([stepPlan({ number: 1 }), stepPlan({ number: 2, steps: two }), stepPlan({ number: 3, owner: "koe" })], "agent");
    expect(badge(m)).toEqual(["3"]);
    expect(one(m.container, '.koe-session-rail [data-tab="plan"] .koe-ui-badge').getAttribute("style")).toContain("orange");
    // Any of them changes it.
    plans.upsert(stepPlan({ number: 2, status: "running", steps: [planStep({ number: 1, status: "running", startedAt: NOW }), two[1]!] }));
    await m.settle();
    expect(badge(m)).toEqual(["2"]);
    plans.upsert(stepPlan({ number: 4, steps: two }));
    await m.settle();
    expect(badge(m)).toEqual(["4"]);
    // One that ends, or is gone, counts no more.
    plans.upsert(stepPlan({ number: 4, status: "aborted", steps: two }));
    plans.remove(planUuid("aaaaaaaa", 2));
    await m.settle();
    expect(badge(m)).toEqual(["1"]);
    plans.upsert(stepPlan({ number: 1, status: "running", steps: [planStep({ number: 1, status: "running", startedAt: NOW })] }));
    await m.settle();
    expect(badge(m)).toEqual([]);
  });

  it("stays with the Plan tab open: the plan shown may not be the one that waits", async () => {
    const { m } = await mount([stepPlan({ number: 1 }), stepPlan({ number: 2 })], "plan");
    expect(one(m.container, '.koe-session-rail [data-tab="plan"]').dataset["state"]).toBe("selected");
    expect(badge(m)).toEqual(["2"]);
  });

  it("is there for a session of a remote engine too", async () => {
    const { m } = await mount([], "agent");
    expect(badge(m)).toEqual([]);
    const id = "99999999-9999-4999-8999-999999999999";
    const remote = await m.addRemote(engineOf(fakePlans({ plans: [stepPlan()] }), { id }));
    await m.open(SESSION, "agent", remote);
    expect(badge(m)).toEqual(["1"]);
  });
});
