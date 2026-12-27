/*
 * The detail of a step, painted in the window against the fake engine: where it opens and what closes it, its facts,
 * the answers to its stop and what is sent of them, giving it up, what there is to read of it, read again when the step
 * changes or the reading failed, and what it spent. What it says in each case is planStepDetail.test.ts's.
 */
import { FakeEngine, FakeRpcError, KoeWireFixtures, readParams } from "@koe/testing";
import { type Plan, type PlanOwnerKind, type PlanStep, type PlanStop, type PlanStopAnswer, type PlanStopReason, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { cleanup, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { type FakePlans, LONG_PLAN_CONTRACT, LONG_PLAN_FAILED_REVIEW, fakePlans, fakePower, longPlan, longStepId, plan, planStep, planUuid, stepUuid } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const PROJECT = "11111111-1111-4111-8111-111111111111";
const SESSION = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const PLAN = planUuid("aaaaaaaa", 1);
const NOW = Date.now();
const minutesAgo = (minutes: number) => NOW - minutes * 60_000 - 5_000;

/** The width the tab measures: jsdom lays nothing out. */
let width = 1200;
const realRect = Element.prototype.getBoundingClientRect;
let mounted: Mounted | null = null;
beforeEach(() => {
  width = 1200;
  Element.prototype.getBoundingClientRect = function (this: Element) {
    return this.classList.contains("koe-plan-split") ? new DOMRect(0, 0, width, 700) : realRect.call(this);
  };
});
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
  Element.prototype.getBoundingClientRect = realRect;
});

async function mount(...values: readonly Plan[]): Promise<{ m: Mounted; plans: FakePlans }> {
  const plans = fakePlans({ plans: values });
  mounted = await mountApp(
    new FakeEngine({
      name: "este-equipo",
      projects: [KoeWireFixtures.project(PROJECT, { name: "recetas" })],
      sessions: [KoeWireFixtures.session(SESSION, { name: "main", projectId: PROJECT, sortOrder: 0 })],
      domains: [plans, fakePower(false)],
    }),
  );
  await mounted.open(SESSION, "plan");
  return { m: mounted, plans };
}

const stop = (o: Partial<PlanStop> & { reason: PlanStopReason }): PlanStop => ({ text: { code: "sample", text: `Dice ${o.reason}.` }, at: minutesAgo(57), ...o });
const CONTRACT = { criteria: [{ text: "El total cuadra", check: "La prueba del recibo" }, { text: "Sin datos reales", check: "" }] };

/** A plan whose step 2 is `step`, between two others. */
function planWith(step: Partial<PlanStep>, o: Partial<Plan> & { owner?: PlanOwnerKind } = {}): Plan {
  const { owner = "user", ...rest } = o;
  return plan({
    id: PLAN,
    projectId: PROJECT,
    number: 1,
    status: "needs_attention",
    startedAt: minutesAgo(300),
    run: { branch: "plan/1", worktrees: [], owner },
    steps: [planStep({ number: 1, status: "done", startedAt: minutesAgo(200), finishedAt: minutesAgo(100) }), planStep({ number: 2, startedAt: minutesAgo(80), brief: "Haz el recibo.", ...step }), planStep({ number: 3 })],
    ...rest,
  });
}
const stoppedPlan = (value: PlanStop, o: Parameters<typeof planWith>[1] = {}, step: Partial<PlanStep> = {}) => planWith({ status: "stopped", stop: value, ...step }, o);
const contractPlan = (o: { owner?: PlanOwnerKind } = {}) =>
  stoppedPlan(stop({ reason: "approval", approval: "changed_contract", answers: ["as_is", "text"] }), o, { hasContract: true, contract: CONTRACT });

const panel = (m: Mounted) => m.container.querySelector<HTMLElement>(".koe-plan-step-panel");
const shown = (m: Mounted) => one(m.container, ".koe-plan-step-panel");
const row = (m: Mounted, number: number) => one(m.container, `.koe-plan-step-row[data-step="${number}"]`);
const button = (m: Mounted, answer: string) => one(shown(m), `[data-answer="${answer}"]`) as HTMLButtonElement;
const answersOf = (m: Mounted) => all(shown(m), "[data-answer]").map((element) => element.textContent);
const facts = (m: Mounted) => Object.fromEntries(all(shown(m), "[data-fact]").map((fact) => [fact.dataset["fact"], fact.textContent]));
const sent = <P,>(m: Mounted, method: RpcMethod<P, unknown>): P[] => m.engine.calls.filter((call) => call.rpc.method === method.name).map((call) => readParams(method, call.rpc.params));

async function press(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}
const open = (m: Mounted, number: number) => press(m, row(m, number));
async function write(m: Mounted, text: string): Promise<void> {
  fireEvent.change(one(shown(m), "textarea"), { target: { value: text } });
  await m.settle();
}

describe("where it opens", () => {
  it("beside the steps, with its row highlighted, and «×» closes it", async () => {
    const { m } = await mount(planWith({ status: "running" }, { status: "running" }));
    expect(panel(m)).toBeNull();
    await open(m, 2);
    expect(one(m.container, ".koe-plan-split").dataset["panel"]).toBe("beside");
    expect(one(m.container, ".koe-plan-page").hasAttribute("inert")).toBe(false);
    expect(one(shown(m), ".koe-plan-step-panel-kind").textContent).toBe("#2 · Trabajo");
    expect(row(m, 2).dataset["selected"]).toBe("true");
    await open(m, 3);
    expect(all(m.container, ".koe-plan-step-row[data-selected]").map((element) => element.dataset["step"])).toEqual(["3"]);
    await press(m, one(shown(m), '[data-action="close-step"]'));
    expect(panel(m)).toBeNull();
    expect(all(m.container, ".koe-plan-step-row[data-selected]")).toEqual([]);
  });

  it("over the tab where there is no room for both, and Escape closes it", async () => {
    width = 779;
    const { m } = await mount(planWith({ status: "running" }, { status: "running" }));
    await open(m, 2);
    expect(one(m.container, ".koe-plan-split").dataset["panel"]).toBe("over");
    expect(one(m.container, ".koe-plan-page").hasAttribute("inert")).toBe(true);
    fireEvent.keyDown(one(shown(m), '[data-action="close-step"]'), { key: "Escape" });
    await m.settle();
    expect(panel(m)).toBeNull();
    expect(one(m.container, ".koe-plan-page").hasAttribute("inert")).toBe(false);
  });

  it("a block with a stop of its own opens as well, and its steps say where they are", async () => {
    const steps = [
      planStep({ number: 1, title: "El cobro", hasContract: true, contract: CONTRACT, status: "stopped", stop: stop({ reason: "ownership", answers: ["as_is", "skip"] }) }),
      planStep({ number: 2, parentId: stepUuid(1) }),
    ];
    const { m } = await mount(planWith({}, { steps }));
    await open(m, 1);
    expect(one(shown(m), ".koe-plan-step-panel-kind").textContent).toBe("#1 · Bloque");
    expect(answersOf(m)).toEqual(["Entregar como está"]);
    await press(m, one(row(m, 1), '[data-action="toggle-block"]'));
    await open(m, 2);
    expect(one(shown(m), ".koe-plan-step-path").textContent).toBe("El cobro");
  });

  it("says that the step is gone, and closes when another plan is shown", async () => {
    const other = planWith({}, { id: planUuid("aaaaaaaa", 2), number: 2, title: "Otro", status: "drafting" });
    const { m, plans } = await mount(planWith({ status: "running" }, { status: "running" }), other);
    await open(m, 2);
    const value = planWith({}, { status: "running" });
    plans.upsert({ ...value, steps: value.steps!.filter((step) => step.number !== 2) });
    await m.settle();
    expect(one(shown(m), ".koe-plan-step-gone").textContent).toBe("El plan ya no tiene este paso.");
    await press(m, one(m.container, `.koe-plan-card[data-plan-id="${planUuid("aaaaaaaa", 2)}"]`));
    expect(panel(m)).toBeNull();
  });
});

describe("what it is", () => {
  it("says its state, its time, its round, its agent and who added it", async () => {
    const { m } = await mount(longPlan("running", { projectId: PROJECT, now: NOW }));
    const card = one(m.container, ".koe-plan-waiting-card button");
    await press(m, card);
    expect(one(shown(m), "[data-step-badge]").textContent).toBe("Por aprobar");
    // Until it stopped, and since when it waits.
    expect(facts(m)).toMatchObject({ elapsed: "Tardó 22 min", waiting: "espera desde hace 2 h 32 min" });
    expect(facts(m)).not.toHaveProperty("round");
    expect(one(shown(m), '[data-fact="elapsed"]').title).toMatch(/^Empezó /);

    const block = all(m.container, '.koe-plan-step-row[data-step="10"]')[0]!;
    await press(m, one(block, '[data-action="toggle-block"]'));
    await open(m, 19);
    expect(facts(m)).toMatchObject({ round: "Ronda 2", elapsed: "Tardó 38 min", "added-by": "Lo añadió el motor" });
    expect(facts(m)["agent"]).toContain("claude-opus-5-5");
  });

  it("says that the model of a step at work is the one it was asked to run", async () => {
    const { m } = await mount(planWith({ status: "running", launch: { agent: "claude_code", model: "claude-fable-5-2" }, metrics: { agents: 1, agent: "claude_code" } }, { status: "running" }));
    await open(m, 2);
    expect(facts(m)["agent"]).toBe("Claude Code · Previsto: claude-fable-5-2");
  });

  it("says what it is to run on before it starts", async () => {
    const { m } = await mount(planWith({ status: "pending", launch: { agent: "claude_code" } }, { status: "drafting" }));
    await open(m, 2);
    expect(facts(m)["agent"]).toBe("Previsto: Claude Code · Predeterminado");
  });

  it("the whole plan paused says so, with how it goes on", async () => {
    const { m } = await mount(planWith({ status: "running" }, { status: "paused" }));
    await open(m, 2);
    expect(one(shown(m), "[data-step-badge]").textContent).toBe("En pausa");
    expect(shown(m).textContent).toContain("sigue donde lo dejó cuando reanudes el plan con «Reanudar»");
  });
});

describe("its stop", () => {
  it("offers for each cause what the engine says it takes, in the words of that cause", async () => {
    const both: readonly PlanStopAnswer[] = ["as_is", "text"];
    const causes: [Partial<PlanStop> & { reason: PlanStopReason }, string, string[]][] = [
      [{ reason: "question", answers: both }, "Pregunta de su agente", ["Responder", "Reintentar sin responder"]],
      [{ reason: "question", answers: ["text"] }, "Pregunta de su agente", ["Responder"]],
      [{ reason: "cannot", answers: both }, "Su agente dice que no se puede hacer", ["Responder", "Reintentar sin responder"]],
      [{ reason: "growth", answers: both }, "Su agente pidió más pasos de los que admite el plan", ["Responder", "Reintentar sin responder"]],
      [{ reason: "approval", approval: "checkpoint", answers: both }, "Punto de control por aceptar", ["Aceptar", "Responder"]],
      [{ reason: "approval", answers: both }, "Aprobación pendiente", ["Aceptar", "Responder"]],
      [{ reason: "rounds", answers: both }, "Revisión con bloqueantes sin corregir", ["Aceptar como está", "Responder"]],
      [{ reason: "ownership", answers: both }, "Cambió archivos de otro paso", ["Entregar como está", "Responder"]],
      [{ reason: "cut_off", answers: both }, "Su agente se cortó dos veces", ["Reintentar", "Responder"]],
      [{ reason: "agent", answers: both }, "Su agente no se puede ejecutar", ["Reintentar", "Responder"]],
      [{ reason: "git", answers: ["as_is"] }, "Git falló en su copia de trabajo", ["Reintentar"]],
      [{ reason: "git", answers: ["skip"] }, "Git falló en su copia de trabajo", []],
      [{ reason: "de_mañana" as PlanStopReason }, "de_mañana", ["Seguir como está", "Responder"]],
      [{ reason: "approval", approval: "contract", answers: both }, "¿Apruebas este contrato?", ["Aprobar", "Pedir cambios"]],
      [{ reason: "approval", approval: "changed_contract", answers: ["as_is"] }, "¿Apruebas este contrato?", ["Aprobar"]],
    ];
    const { m, plans } = await mount(stoppedPlan(stop(causes[0]![0])));
    await open(m, 2);
    for (const [cause, title, buttons] of causes) {
      plans.upsert(stoppedPlan(stop(cause)));
      await m.settle();
      const box = one(shown(m), ".koe-plan-stop");
      expect([one(box, ".koe-plan-stop-title").textContent, answersOf(m)], title).toEqual([title, buttons]);
    }
  });

  it("waits for the person in orange, and for Koe in grey with the fox, with the same answers", async () => {
    const { m, plans } = await mount(contractPlan());
    await open(m, 2);
    const box = () => one(shown(m), ".koe-plan-stop");
    expect([box().dataset["waits"], all(box(), ".koe-plan-step-fox").length]).toEqual(["person", 0]);
    expect(answersOf(m)).toEqual(["Aprobar", "Pedir cambios"]);
    plans.upsert(contractPlan({ owner: "koe" }));
    await m.settle();
    expect([box().dataset["waits"], all(box(), ".koe-plan-step-fox").length]).toEqual(["koe", 1]);
    expect(answersOf(m)).toEqual(["Aprobar", "Pedir cambios"]);
  });

  it("a contract is approved once it is shown, with what that does, sending no text and only once", async () => {
    const { m, plans } = await mount(longPlan("running", { projectId: PROJECT, now: NOW }));
    const release = plans.hold(RpcMethods.PlanStep.name);
    await press(m, one(m.container, ".koe-plan-waiting-card button"));
    expect([button(m, "as_is").disabled, button(m, "write").disabled]).toEqual([true, true]);
    expect(all(shown(m), ".koe-plan-stop-says")).toEqual([]);
    release();
    await m.settle();
    expect(one(shown(m), ".koe-plan-stop-says").textContent).toMatch(/4 criterios.*Construcción/);
    expect(textsOf(shown(m), ".koe-plan-criteria > li")).toHaveLength(4);

    const answered = plans.hold(RpcMethods.PlanAnswerStep.name);
    fireEvent.click(button(m, "as_is"));
    fireEvent.click(button(m, "as_is"));
    await m.settle();
    expect([button(m, "as_is").disabled, button(m, "write").disabled]).toEqual([true, true]);
    answered();
    await m.settle();
    expect(sent(m, RpcMethods.PlanAnswerStep)).toEqual([{ planId: longPlan("running", { projectId: PROJECT }).id, stepId: longStepId(LONG_PLAN_CONTRACT) }]);
    expect(all(shown(m), ".koe-plan-stop")).toEqual([]);
    expect(one(shown(m), "[data-step-badge]").textContent).toBe("Hecho");
  });

  it("«Pedir cambios» keeps what was written while its field or the detail is closed, and «Aprobar» never sends it", async () => {
    const { m } = await mount(contractPlan());
    await open(m, 2);
    await press(m, button(m, "write"));
    expect(all(shown(m), '[data-answer="as_is"]')).toEqual([]);
    expect(button(m, "text").disabled).toBe(true);
    await write(m, "  Falta el caso pendiente. ");
    await press(m, button(m, "cancel"));
    await press(m, one(shown(m), '[data-action="close-step"]'));
    await open(m, 2);
    await press(m, button(m, "write"));
    expect((one(shown(m), "textarea") as HTMLTextAreaElement).value).toBe("  Falta el caso pendiente. ");
    await press(m, button(m, "cancel"));
    await press(m, button(m, "as_is"));
    expect(sent(m, RpcMethods.PlanAnswerStep)).toEqual([{ planId: PLAN, stepId: stepUuid(2) }]);
  });

  it("a refusal says why and keeps what was written, to send it again", async () => {
    const { m, plans } = await mount(stoppedPlan(stop({ reason: "question", answers: ["as_is", "text"] })));
    await open(m, 2);
    await press(m, button(m, "write"));
    await write(m, "Con IVA.");
    plans.refuse(RpcMethods.PlanAnswerStep.name, new FakeRpcError("conflict", "no", { detail: { code: "sample", text: "El plan está en pausa." } }));
    await press(m, button(m, "text"));
    expect(shown(m).textContent).toContain("El plan está en pausa.");
    expect((one(shown(m), "textarea") as HTMLTextAreaElement).value).toBe("Con IVA.");
    plans.accept(RpcMethods.PlanAnswerStep.name);
    await press(m, button(m, "text"));
    expect(sent(m, RpcMethods.PlanAnswerStep).map((params) => params.answer)).toEqual(["Con IVA.", "Con IVA."]);
    expect(shown(m).textContent).not.toContain("El plan está en pausa.");
    expect(all(shown(m), ".koe-plan-stop")).toEqual([]);
  });

  it("another stop of the same step is answered anew", async () => {
    const { m, plans } = await mount(stoppedPlan(stop({ reason: "cut_off", answers: ["as_is"] })));
    await open(m, 2);
    await press(m, button(m, "as_is"));
    plans.upsert(stoppedPlan(stop({ reason: "cut_off", answers: ["as_is"], at: NOW })));
    await m.settle();
    expect(button(m, "as_is").disabled).toBe(false);
    await press(m, button(m, "as_is"));
    expect(sent(m, RpcMethods.PlanAnswerStep)).toHaveLength(2);
  });
});

describe("«Omitir el paso»", () => {
  it("is only in «⋯», in red, and asks before it is sent", async () => {
    const { m } = await mount(stoppedPlan(stop({ reason: "question", answers: ["text", "skip"] })));
    await open(m, 2);
    expect(one(shown(m), ".koe-plan-step-page").textContent).not.toContain("Omitir");
    const choose = async () => {
      await press(m, one(shown(m), '[data-action="step-actions"]'));
      const item = one(document.body, '[data-menu="step-actions"] [data-action="skip-step"]');
      expect(item.outerHTML).toMatch(/destructive/);
      await press(m, item);
      return one(document.body, '[role="alertdialog"]');
    };
    const dialog = await choose();
    expect(dialog.textContent).toContain("¿Omitir el paso #2?");
    await press(m, all(dialog, "button").find((item) => item.textContent === "Cancelar")!);
    expect(sent(m, RpcMethods.PlanSkipStep)).toEqual([]);
    await press(m, all(await choose(), "button").find((item) => item.textContent === "Omitir el paso")!);
    expect(sent(m, RpcMethods.PlanSkipStep)).toEqual([{ planId: PLAN, stepId: stepUuid(2) }]);
    expect(one(shown(m), "[data-step-badge]").textContent).toBe("Omitido");
    expect(facts(m)["elapsed"]).toBeDefined();
    expect(all(shown(m), '[data-action="step-actions"]')).toEqual([]);
  });

  it("is not there where the engine does not take it", async () => {
    const { m, plans } = await mount(contractPlan());
    await open(m, 2);
    const offered = () => all(shown(m), '[data-action="step-actions"]').length;
    expect(offered()).toBe(0);
    plans.upsert(planWith({ status: "running" }, { status: "running" }));
    await m.settle();
    expect(offered()).toBe(1);
    plans.upsert(planWith({}, { status: "drafting" }));
    await m.settle();
    expect(offered()).toBe(0);
  });
});

describe("what there is to read", () => {
  const tabs = (m: Mounted) => all(shown(m), "[data-tab]").map((tab) => tab.textContent);
  const reads = (m: Mounted) => one(shown(m), "[data-reads]");

  it("a review that did not pass: what followed, its findings and first the criteria that are not met", async () => {
    const { m } = await mount(longPlan("running", { projectId: PROJECT, now: NOW }));
    await press(m, one(row(m, 10), '[data-action="toggle-block"]'));
    expect(sent(m, RpcMethods.PlanStep)).toEqual([]);
    await open(m, LONG_PLAN_FAILED_REVIEW);
    expect(one(shown(m), "[data-sequel]").textContent).toBe("Lo corrigió #18 en la ronda 2, y la revisión #19 pasa 4 de 4.");
    expect(tabs(m)).toEqual(["Veredicto", "Encargo"]);
    expect(one(reads(m), ".koe-plan-verdict-says").textContent).toBe("No pasa · 2 de 4 criterios · 2 bloqueantes · 1 nota");
    expect(all(reads(m), "[data-finding]").map((finding) => [finding.dataset["finding"], finding.dataset["blocks"]])).toEqual([
      ["blocking", "true"],
      ["blocking", "true"],
      ["note", undefined],
    ]);
    const criteria = all(reads(m), ".koe-plan-criteria > li");
    expect(criteria.map((item) => [item.dataset["met"], one(item, ".koe-plan-criterion-number").textContent])).toEqual([
      ["false", "2"],
      ["false", "4"],
      ["true", "1"],
      ["true", "3"],
    ]);
    expect(criteria[0]!.textContent).toContain("La búsqueda da los mismos resultados con y sin conexión");
    // The step, the block whose contract it judged and the review that followed.
    expect(sent(m, RpcMethods.PlanStep).map((params) => params.stepId)).toEqual([LONG_PLAN_FAILED_REVIEW, 10, 19].map(longStepId));
  });

  it("an outdated verdict says first that it covers nothing, and nothing of it is red", async () => {
    const value = longPlan("running", { projectId: PROJECT, now: NOW });
    const steps = value.steps!.map((step) =>
      step.number !== LONG_PLAN_FAILED_REVIEW ? step : { ...step, verdict: { ...step.verdict!, outdated: true }, metrics: { ...step.metrics!, outdated: true } },
    );
    const { m } = await mount({ ...value, steps });
    await press(m, one(row(m, 10), '[data-action="toggle-block"]'));
    await open(m, LONG_PLAN_FAILED_REVIEW);
    expect(one(shown(m), "[data-step-badge]").textContent).toBe("Caducada");
    expect(one(reads(m), '[data-verdict="outdated"]').textContent).toContain("Juzgó un contrato que se cambió después");
    expect(all(reads(m), "[data-blocks]")).toEqual([]);
  });

  it("a finished step: its handoff, its brief and what it spent", async () => {
    const usage = { wallClockMs: 11 * 60_000, turns: 38, inputTokens: 0, outputTokens: 0 };
    const handoff = { done: "El recibo.", deviations: "Ninguna.", doubts: "", next: "Falta la guía." };
    const { m } = await mount(
      planWith(
        { status: "done", finishedAt: minutesAgo(20), handoff, deliverable: "Un commit.", dependsOn: [stepUuid(1)], metrics: { agents: 1 }, usage, relaunched: true },
        { status: "running" },
      ),
    );
    await open(m, 2);
    expect(tabs(m)).toEqual(["Traspaso", "Encargo"]);
    expect(textsOf(reads(m), ".koe-plan-part-title")).toEqual(["Lo que hizo", "Lo que decidió por su cuenta", "Para el siguiente"]);
    await press(m, one(shown(m), '[data-tab="brief"]'));
    expect(textsOf(reads(m), ".koe-plan-part-title")).toEqual(["Encargo", "Lo que deja hecho"]);
    expect(one(reads(m), ".koe-plan-step-depends").textContent).toContain("#1 Paso 1");
    const spend = one(shown(m), ".koe-plan-step-spend");
    expect(all(spend, "[data-datum]").map((item) => item.dataset["datum"])).toEqual(["agents", "agent_time", "turns", "tokens"]);
    expect(spend.textContent).toContain("Su agente se cortó y se relanzó una vez");
  });

  it("says why a tab is empty and, at work, that what it spent is not known yet", async () => {
    const { m } = await mount(planWith({ status: "running" }, { status: "running" }));
    await open(m, 2);
    expect(reads(m).textContent).toBe("El traspaso llega cuando el agente cierre el paso.");
    expect(one(shown(m), ".koe-plan-step-spend").textContent).toContain("Se sabe cuando el agente cierre el paso.");
    await open(m, 3);
    expect(reads(m).textContent).toBe("Este paso aún no ha empezado.");
    expect(all(shown(m), ".koe-plan-step-spend")).toEqual([]);
  });

  it("is read again when the step changes, and nothing of the reading before is shown meanwhile", async () => {
    const { m, plans } = await mount(contractPlan());
    await open(m, 2);
    const readings = () => sent(m, RpcMethods.PlanStep).length;
    expect(readings()).toBe(1);
    // A change of another step reads nothing.
    const same = contractPlan();
    plans.upsert({ ...same, steps: same.steps!.map((step) => (step.number === 3 ? { ...step, title: "Otro" } : step)) });
    await m.settle();
    expect(readings()).toBe(1);
    const release = plans.hold(RpcMethods.PlanStep.name);
    plans.upsert(stoppedPlan(stop({ reason: "approval", approval: "changed_contract", answers: ["as_is", "text"], at: NOW }), {}, { hasContract: true, contract: { criteria: [CONTRACT.criteria[0]!] } }));
    await m.settle();
    expect(one(shown(m), '[data-state="reading"]')).toBeTruthy();
    expect(button(m, "as_is").disabled).toBe(true);
    release();
    await m.settle();
    expect(readings()).toBe(2);
    expect(all(reads(m), ".koe-plan-criteria > li")).toHaveLength(1);
    expect(button(m, "as_is").disabled).toBe(false);
  });

  it("a reading that failed says it and is tried again", async () => {
    const { m, plans } = await mount(contractPlan());
    plans.refuse(RpcMethods.PlanStep.name, new FakeRpcError("unavailable", "no"));
    await open(m, 2);
    const notice = () => m.container.querySelector<HTMLElement>('[data-notice="step-failed"]');
    expect(notice()!.textContent).toContain("No se pudo leer el paso");
    expect(button(m, "as_is").disabled).toBe(true);
    plans.accept(RpcMethods.PlanStep.name);
    await press(m, one(notice()!, '[data-action="read-step"]'));
    expect(notice()).toBeNull();
    expect(all(reads(m), ".koe-plan-criteria > li")).toHaveLength(2);
  });
});
