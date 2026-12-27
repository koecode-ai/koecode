/*
 * What a step's detail says of it, with nothing painted (the Mac's `PlanStepDetailTests.swift`): where the step is, its
 * times, its label, what there is to read by its type and why there is nothing, a verdict's order, what followed a
 * review that did not pass, where it can be given up and what it spent; and when an answer to its stop can be sent.
 */
import { createTexts } from "@koe/texts";
import type { Plan, PlanStep, PlanStepVerdict, PlanStop } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { EMPTY_FORM, type StopForm, canSend, canSkipNow, canWrite, isWriting, wireKey } from "../src/plans/PlanStepAnswers";
import {
  contractHolder,
  correctionOf,
  criteriaMet,
  criteriaToRead,
  findingsByKind,
  offersSkip,
  reviewSequel,
  stepAbsence,
  stepAfterContract,
  stepPath,
  stepTabs,
  stepTimes,
} from "../src/plans/PlanStepDetail";
import { type StepNode, type StepTree, stepTree } from "../src/plans/PlanSteps";
import { panelPlacement } from "../src/plans/PlanStepPanel";
import { absenceText, addedByText, momentText, sequelText, spendRows, stepBadge, stepTabText, verdictPieces } from "../src/plans/planStepTexts";
import { LONG_PLAN_CONTRACT, LONG_PLAN_FAILED_REVIEW, type LongPlanMoment, longPlan, longStepId, plan, planStep, planUuid, stepUuid } from "../src/testing";

const NOW = Date.UTC(2026, 4, 12, 12);
const MINUTE = 60_000;
const { t } = createTexts("es");

type Change = (step: PlanStep) => PlanStep;
const changed = (value: Plan, change: Change): Plan => ({ ...value, steps: value.steps!.map(change) });
const long = (o: { moment?: LongPlanMoment; change?: Change } = {}): StepTree => stepTree(changed(longPlan(o.moment ?? "running", { projectId: "p", now: NOW }), o.change ?? ((step) => step)));
const at = (tree: StepTree, number: number): StepNode => tree.node(longStepId(number))!;

/** A plan of steps of these tests' own. */
const planOf = (steps: readonly PlanStep[], o: Partial<Plan> = {}): Plan => plan({ id: planUuid("aaaaaaaa", 1), projectId: "p", number: 1, status: "needs_attention", run: { branch: "plan/1", worktrees: [] }, steps, ...o });
const treeOf = (steps: readonly PlanStep[], o: Partial<Plan> = {}): StepTree => stepTree(planOf(steps, o));
const only = (step: PlanStep, o: Partial<Plan> = {}): StepNode => treeOf([step], o).node(step.id)!;
const stop = (o: Partial<PlanStop> = {}): PlanStop => ({ reason: "question", text: { code: "sample", text: "¿Seguimos?" }, at: NOW - 60 * MINUTE, ...o });

describe("where it opens", () => {
  it("beside the steps with room for both, over them where there is none, and beside while it is not measured", () => {
    expect([1200, 780, 779, 500, 0].map(panelPlacement)).toEqual(["beside", "beside", "over", "over", "beside"]);
  });
});

describe("what it says of the step", () => {
  it("where it is: its block and, for a piece, the step that was split", () => {
    const tree = long();
    const path = (number: number) => stepPath(tree, at(tree, number)).map((step) => step.number);
    expect(path(LONG_PLAN_CONTRACT)).toEqual([35]);
    expect(path(33)).toEqual([28, 30]);
    expect(path(30)).toEqual([28]);
    expect(path(44)).toEqual([]);
    expect(path(1)).toEqual([]);
  });

  it("a stopped step took until it stopped, and has been waiting since; left by an aborted plan it waits for nobody", () => {
    const step = planStep({ number: 1, status: "stopped", startedAt: NOW - 80 * MINUTE, stop: stop() });
    expect(stepTimes(only(step), NOW)).toEqual({ spent: { says: "took", ms: 20 * MINUTE }, waiting: 60 * MINUTE });
    expect(stepTimes(only(step, { status: "aborted" }), NOW)).toEqual({ spent: { says: "took", ms: 20 * MINUTE } });
    const working = planStep({ number: 1, status: "running", startedAt: NOW - 80 * MINUTE });
    expect(stepTimes(only(working, { status: "running" }), NOW)).toEqual({ spent: { says: "going", ms: 80 * MINUTE } });
    const done = planStep({ number: 1, status: "done", startedAt: NOW - 80 * MINUTE, finishedAt: NOW - 36 * MINUTE });
    expect(stepTimes(only(done), NOW)).toEqual({ spent: { says: "took", ms: 44 * MINUTE } });
    expect(stepTimes(only(planStep({ number: 1 })), NOW)).toEqual({});
  });

  it("its label says the state or whom it waits for, and only the person's is orange", () => {
    const contract = planStep({ number: 1, kind: "contract", status: "stopped", stop: stop({ reason: "approval", approval: "contract" }) });
    const question = planStep({ number: 1, status: "stopped", stop: stop() });
    const run = (owner: "user" | "session" | "koe") => ({ run: { branch: "plan/1", worktrees: [], owner } });
    const plain = "var(--koe-text-secondary)";
    const badge = (step: PlanStep, o: Partial<Plan> = {}) => Object.values(stepBadge(t, only(step, o)));
    expect(badge(contract)).toEqual(["Por aprobar", "orange"]);
    expect(badge(contract, run("session"))).toEqual(["Por aprobar", "orange"]);
    expect(badge(contract, run("koe"))).toEqual(["Espera a Koe", plain]);
    expect(badge(question, run("user"))).toEqual(["Te espera", "orange"]);
    expect(badge(question, run("koe"))).toEqual(["Espera a Koe", plain]);
    expect(badge(planStep({ number: 1, status: "running" }), { status: "running" })).toEqual(["Trabajando", "blue"]);
    expect(badge(planStep({ number: 1, status: "running" }), { status: "paused" })).toEqual(["En pausa", plain]);
    expect(badge(planStep({ number: 1 }))).toEqual(["Pendiente", plain]);
    expect(badge(planStep({ number: 1, status: "done" }))).toEqual(["Hecho", "green"]);
    const findings = { blocking: 0, notes: 0, preexisting: 0 };
    const review = planStep({ number: 1, kind: "review", status: "done", finishedAt: NOW, metrics: { agents: 1, findings } });
    expect(badge(review)).toEqual(["Hecho", "green"]);
    expect(badge({ ...review, metrics: { agents: 1, findings: { ...findings, blocking: 1 } } })).toEqual(["No pasa", "red"]);
  });

  it("who added it, when whoever planned did not", () => {
    const tree = treeOf([
      planStep({ number: 1 }),
      planStep({ number: 2, addedBy: stepUuid(1) }),
      planStep({ number: 3, addedBy: stepUuid(99) }),
      planStep({ number: 4, auto: true }),
    ]);
    expect(tree.nodes.map((node) => addedByText(t, node.step, tree))).toEqual([undefined, "Lo añadió #1", "Lo añadió un agente", "Lo añadió el motor"]);
  });

  it("a moment of today by its time, and any other with its day", () => {
    expect(momentText("es", NOW - MINUTE, NOW)).toMatch(/^\d{1,2}:\d{2}$/);
    expect(momentText("es", NOW - 3 * 24 * 60 * MINUTE, NOW)).toMatch(/2026/);
  });
});

describe("a contract", () => {
  it("is followed by the next step beside it that is not settled", () => {
    const tree = long();
    expect(stepAfterContract(tree, at(tree, LONG_PLAN_CONTRACT).step)?.number).toBe(37);
    expect(stepAfterContract(tree, at(tree, 37).step)).toBeUndefined();
    const skipped = long({ change: (step) => (step.number === 37 ? { ...step, status: "skipped" } : step) });
    expect(stepAfterContract(skipped, at(skipped, LONG_PLAN_CONTRACT).step)?.number).toBe(38);
  });

  it("is that of the block for the step that writes it and for its reviews, and a step's own otherwise", () => {
    const tree = long();
    const holder = (number: number) => contractHolder(tree, at(tree, number).step)?.number;
    expect([LONG_PLAN_CONTRACT, LONG_PLAN_FAILED_REVIEW, 19, 35, 30, 44].map(holder)).toEqual([35, 10, 10, 35, undefined, undefined]);
  });

  it("steps that hold each other do not hang it", () => {
    const tree = treeOf([planStep({ number: 1, parentId: stepUuid(2) }), planStep({ number: 2, kind: "review", parentId: stepUuid(1) })]);
    for (const node of tree.nodes) expect(contractHolder(tree, node.step)).toBeUndefined();
  });
});

describe("giving it up", () => {
  it("is offered only where the engine takes it", () => {
    const offers = (step: PlanStep, launched = true) => offersSkip(only(step), launched);
    expect(offers(planStep({ number: 1 }))).toBe(true);
    expect(offers(planStep({ number: 1, status: "running" }))).toBe(true);
    expect(offers(planStep({ number: 1 }), false)).toBe(false);
    expect(offers(planStep({ number: 1, status: "done" }))).toBe(false);
    expect(offers(planStep({ number: 1, status: "skipped" }))).toBe(false);
    const stopped = (o: Partial<PlanStop>) => planStep({ number: 1, status: "stopped", stop: stop(o) });
    expect(offers(stopped({ answers: ["text", "skip"] }))).toBe(true);
    expect(offers(stopped({ answers: ["as_is", "text"] }))).toBe(false);
    expect(offers(stopped({}))).toBe(true);
    // The contract of a block, stopped or not.
    const tree = long();
    expect(offersSkip(at(tree, 40), true)).toBe(false);
    expect(offersSkip(at(tree, LONG_PLAN_CONTRACT), true)).toBe(false);
    expect(offersSkip(at(tree, 39), true)).toBe(true);
  });
});

describe("when an answer can be sent", () => {
  const contract = { criteria: [{ text: "a", check: "b" }] };
  const approval = stop({ reason: "approval", approval: "contract", answers: ["as_is", "text"] });
  const writing: StopForm = { ...EMPTY_FORM, open: true, draft: "Falta un caso" };

  it("a contract once it is read; anything else at once", () => {
    for (const answer of ["as_is", "text"] as const) {
      const form = answer === "text" ? writing : EMPTY_FORM;
      expect(canSend(form, answer, approval, undefined), answer).toBe(false);
      expect(canSend(form, answer, approval, contract), answer).toBe(true);
      expect(canSend(form, answer, stop(), undefined), answer).toBe(true);
    }
    expect(canWrite(EMPTY_FORM, approval, undefined)).toBe(false);
    expect(canWrite(EMPTY_FORM, approval, contract)).toBe(true);
  });

  it("going on as it is never while a text is being written, and a text only with something in it", () => {
    expect(canSend(writing, "as_is", stop(), undefined)).toBe(false);
    expect(canSend({ ...writing, open: false }, "as_is", stop(), undefined)).toBe(true);
    expect(canSend({ ...writing, open: false }, "text", stop(), undefined)).toBe(false);
    expect(canSend({ ...writing, draft: " \n" }, "text", stop(), undefined)).toBe(false);
  });

  it("only what the stop takes", () => {
    const plainOnly = stop({ answers: ["as_is"] });
    expect(isWriting(writing, plainOnly)).toBe(false);
    expect(canWrite(EMPTY_FORM, plainOnly, undefined)).toBe(false);
    expect(canSend(writing, "as_is", plainOnly, undefined)).toBe(true);
    expect(canSend(EMPTY_FORM, "as_is", stop({ answers: ["text"] }), undefined)).toBe(false);
  });

  it("one at a time, and not again for a stop the engine took an answer for, until another", () => {
    const step = (value: PlanStop) => planStep({ number: 1, status: "stopped", stop: value });
    const inFlight = { ...EMPTY_FORM, inFlight: true };
    expect([canSend(inFlight, "as_is", stop(), undefined), canWrite(inFlight, stop(), undefined), canSkipNow(inFlight, step(stop()))]).toEqual([false, false, false]);
    const taken = { ...EMPTY_FORM, taken: wireKey(stop()) };
    expect([canSend(taken, "as_is", stop(), undefined), canWrite(taken, stop(), undefined), canSkipNow(taken, step(stop()))]).toEqual([false, false, false]);
    const later = stop({ at: NOW });
    expect([canSend(taken, "as_is", later, undefined), canWrite(taken, later, undefined), canSkipNow(taken, step(later))]).toEqual([true, true, true]);
  });
});

describe("what there is to read", () => {
  it("is by its type", () => {
    const tree = long();
    const tabs = [LONG_PLAN_CONTRACT, LONG_PLAN_FAILED_REVIEW, 33, 30, 18, 41, 35, 20].map((number) => [number, stepTabs(at(tree, number))]);
    expect(tabs).toEqual([
      [36, ["contract", "handoff", "brief"]],
      [13, ["verdict", "brief"]],
      [33, ["handoff", "brief"]],
      [30, ["handoff", "brief"]],
      [18, ["handoff", "brief"]],
      [41, ["handoff", "brief"]],
      [35, ["contract", "brief"]],
      [20, ["brief"]],
    ]);
    expect(stepTabs(only(planStep({ number: 1, hasContract: true })))).toEqual(["contract", "handoff", "brief"]);
    expect(stepTabText(t, "contract", { criteria: [{ text: "a", check: "" }] })).toBe("Contrato · 1");
    expect(stepTabText(t, "contract", undefined)).toBe("Contrato");
  });

  it("an empty tab says why", () => {
    const says = (step: Partial<PlanStep>, tab: "contract" | "verdict" | "handoff" | "brief", status: Plan["status"] = "running") => absenceText(t, stepAbsence(only(planStep({ number: 1, ...step }), { status })), tab);
    const started = { startedAt: NOW - MINUTE };
    expect(says({}, "verdict")).toBe("Este paso aún no ha empezado.");
    expect(says({ ...started, status: "running" }, "handoff")).toBe("El traspaso llega cuando el agente cierre el paso.");
    expect(says({ ...started, status: "running" }, "handoff", "paused")).toBe("El traspaso llega cuando el agente cierre el paso.");
    expect(says({ ...started, status: "running" }, "verdict")).toBe("El veredicto llega cuando el revisor cierre el paso.");
    expect(says({ ...started, status: "stopped", stop: stop() }, "contract")).toBe("El contrato llega cuando el agente cierre el paso.");
    expect(says({ ...started, status: "done" }, "handoff")).toBe("Este paso terminó sin dejarlo.");
    expect(says({ status: "skipped" }, "handoff")).toBe("Este paso terminó sin dejarlo.");
    expect(says({}, "brief")).toBe("Solo contiene otros pasos: no tiene encargo propio.");
  });
});

describe("a verdict", () => {
  const verdict = long().nodes.find((node) => node.step.number === LONG_PLAN_FAILED_REVIEW)!.step.verdict!;

  it("puts first the criteria that are not met, with the contract's words, and the blocking findings", () => {
    const contract = { criteria: ["uno", "dos", "tres"].map((text) => ({ text, check: "" })) };
    expect(criteriaToRead(verdict, contract).map(({ index, met, text }) => [index, met, text])).toEqual([
      [1, false, "dos"],
      [3, false, undefined],
      [0, true, "uno"],
      [2, true, "tres"],
    ]);
    expect(criteriaMet(verdict)).toEqual({ done: 2, total: 4 });
    expect(findingsByKind(verdict).map(({ kind, texts }) => [kind, texts.length])).toEqual([
      ["blocking", 2],
      ["note", 1],
    ]);
    const mixed = { criteria: [], findings: ["de_mañana", "note", "blocking"].map((kind) => ({ kind, text: kind })) } as unknown as PlanStepVerdict;
    expect(findingsByKind(mixed).map(({ kind }) => kind)).toEqual(["blocking", "note", "de_mañana"]);
  });

  it("is summed up in a line, and an outdated one only says what it judged", () => {
    expect(verdictPieces(t, verdict).map((piece) => piece.text)).toEqual(["No pasa", "2 de 4 criterios", "2 bloqueantes", "1 nota"]);
    expect(verdictPieces(t, { ...verdict, outdated: true }).map((piece) => piece.text)).toEqual(["Lo que juzgó, con el contrato anterior"]);
  });
});

describe("what followed a review that did not pass", () => {
  const failed = LONG_PLAN_FAILED_REVIEW;
  const verdictOf = (tree: StepTree, number: number) => at(tree, number).step.verdict;
  const says = (tree: StepTree, next: PlanStepVerdict | undefined) => {
    const sequel = reviewSequel(tree, at(tree, failed).step, next);
    return sequel === undefined ? undefined : sequelText(t, sequel);
  };
  const inCourse = (fix: NonNullable<PlanStep["status"]>): Change => (step) => {
    if (step.number !== 18 && step.number !== 19) return step;
    const { finishedAt: _finishedAt, metrics: _metrics, ...rest } = step;
    return { ...rest, status: step.number === 18 ? fix : "pending" };
  };

  it("is its correction and how the second review found it, once that is read", () => {
    const tree = long();
    const next = correctionOf(tree, at(tree, failed).step)!;
    expect([next.fix.number, next.review.number]).toEqual([18, 19]);
    expect(says(tree, undefined)).toBeUndefined();
    expect(says(tree, verdictOf(tree, 19))).toBe("Lo corrigió #18 en la ronda 2, y la revisión #19 pasa 4 de 4.");
    const again = long({ change: (step) => (step.number === 19 ? { ...step, metrics: { ...step.metrics!, findings: { blocking: 1, notes: 0, preexisting: 0 } } } : step) });
    expect(says(again, verdictOf(again, failed))).toBe("Lo corrigió #18 en la ronda 2, y la revisión #19 no pasa: 2 de 4.");
  });

  it("is who is at it while there is no second verdict", () => {
    expect(says(long({ change: inCourse("running") }), undefined)).toBe("Lo corrige #18, y después lo juzga la revisión #19.");
    expect(says(long({ change: inCourse("done") }), undefined)).toBe("Lo corrigió #18, y lo juzga la revisión #19.");
  });

  it("is nothing after one that passed, nor when its correction was given up", () => {
    const tree = long();
    expect(correctionOf(tree, at(tree, 9).step)).toBeUndefined();
    expect(correctionOf(tree, at(tree, 18).step)).toBeUndefined();
    expect(says(long({ change: inCourse("skipped") }), undefined)).toBeUndefined();
  });
});

describe("what it spent", () => {
  const usage = { wallClockMs: 11 * MINUTE, turns: 38, inputTokens: 0, outputTokens: 0, models: ["claude-opus-5-5"] };
  const step = planStep({ number: 1, status: "done", usage, metrics: { agents: 3, tokens: { agents: 3, input: 1_000, output: 2_000 } } });
  const rows = (value: PlanStep) => Object.fromEntries(spendRows(t, "es", value).map((row) => [row.kind, row.value.replace(/\u00a0/g, " ")]));

  it("is only what its agents told, each count by its kind", () => {
    expect(rows(step)).toEqual({ agents: "3 · claude-opus-5-5", agent_time: "11 min", turns: "38", tokens: "1 mil entrada · 2 mil salida" });
    expect(rows({ ...step, usage: { ...usage, costMicroUsd: 3_920_000 } })["cost"]).toMatch(/^3,92\sUSD$/);
    expect(rows({ ...step, usage: { ...usage, turns: 0 }, metrics: { agents: 3 } })).toEqual({ agents: "3 · claude-opus-5-5", agent_time: "11 min", tokens: "Tokens sin informar" });
  });

  it("says how many told their tokens only when one that ended did not", () => {
    const told = { ...step, metrics: { agents: 3, tokens: { agents: 2, input: 1_000 } } };
    expect(rows(told)["tokens"]).toBe("1 mil entrada (según 2 de 3 agentes)");
    expect(rows({ ...told, status: "running" })["tokens"]).toBe("1 mil entrada");
  });

  it("is nothing while no agent has ended", () => {
    const { usage: _usage, ...working } = step;
    expect(spendRows(t, "es", working)).toEqual([]);
    expect(spendRows(t, "es", { ...step, metrics: { agents: 0 } })).toEqual([]);
  });
});
