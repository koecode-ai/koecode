/*
 * A plan made of steps in the state: the partial `plan.upsert` of
 * the plan on screen, the counts of the list and the title of a step the engine added. What a
 * step is and says is the common table's (planTableCases.test.ts).
 */
import { type PlanSummary, type PlanUpsert, Text, KoeValue } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { PlanList, planScope } from "../src/index";
import { PlanDetail } from "../src/plans/PlanDetail";
import { stepPulse, stepTitle, stepTree } from "../src/plans/PlanSteps";
import { longPlan, plan, planStep, planUuid, stepUuid } from "../src/testing";

const PROJECT = "11111111-1111-4111-8111-111111111111";
const ID = planUuid("aaaaaaaa", 1);
const S = stepUuid;

const base = plan({ id: ID, projectId: PROJECT, number: 1, status: "running", steps: [planStep({ number: 1 }), planStep({ number: 2 }), planStep({ number: 3 })] });

function upsert(steps: PlanUpsert["plan"]["steps"], stepIds: readonly string[]): PlanUpsert {
  return { type: "plan.upsert", projectId: PROJECT, plan: { ...base, title: "Nuevo", steps: steps ?? [] }, stepIds };
}

const detail = PlanDetail.of({ plan: base, overlaps: [] });
const titles = (value: PlanDetail) => value.plan.steps?.map((step) => step.title);

describe("a plan made of steps in the state", () => {
  it("an upsert changes the steps it carries and keeps the others, in the order of step_ids", () => {
    const next = detail.upsert(upsert([planStep({ number: 2, title: "Cambiado" }), planStep({ number: 4, title: "Añadido" })], [S(1), S(2), S(4), S(3)]));
    expect(next.plan.title).toBe("Nuevo");
    expect(titles(next)).toEqual(["Paso 1", "Cambiado", "Añadido", "Paso 3"]);
    expect(next.stale).toBe(false);
  });

  it("drops a step that is no longer in step_ids", () => {
    const next = detail.upsert(upsert([], [S(1), S(3)]));
    expect(titles(next)).toEqual(["Paso 1", "Paso 3"]);
    expect(next.stale).toBe(false);
  });

  it("loads the plan again when step_ids names a step it never had", () => {
    const next = detail.upsert(upsert([], [S(1), S(2), S(3), S(9)]));
    expect(titles(next)).toEqual(["Paso 1", "Paso 2", "Paso 3"]);
    expect(next.stale).toBe(true);
  });

  it("the list keeps how many steps a plan has and how many are done", () => {
    const summary: PlanSummary = { id: ID, projectId: PROJECT, number: 1, title: "", status: "running", createdAt: 0, stepCount: 3, doneStepCount: 2 };
    const list = PlanList.of(planScope(PROJECT), { plans: [summary] });
    expect(list.plans[0]).toMatchObject({ stepCount: 3, doneStepCount: 2 });
    const next = list.upsert(upsert([], [S(1), S(2), S(3), S(4)]));
    // How many are done is only the list's to say: it is kept, and the list loaded again.
    expect(next.plans[0]).toMatchObject({ stepCount: 4, doneStepCount: 2 });
    expect(next.stale).toBe(true);
    expect(list.upsert({ type: "plan.upsert", projectId: PROJECT, plan: { ...base, steps: [] } }).plans[0]).not.toHaveProperty("stepCount");
  });

  it("a step the engine added says its title in the app's language, and any other its own", () => {
    const titleText: Text = { code: "plan_step_correction_title", args: new Map([["review", KoeValue.int(4)]]), text: "Correct what review #4 found" };
    const added = planStep({ number: 5, title: "Correct what review #4 found", titleText, auto: true });
    expect(stepTitle(added, "es")).toBe("Corregir lo que encontró la revisión #4");
    expect(stepTitle(added, "en")).toBe("Correct what review #4 found");
    expect(stepTitle(planStep({ number: 6, title: "El suyo" }), "en")).toBe("El suyo");
  });

  it("the invented long plan says what its moment is", () => {
    expect(stepPulse(stepTree(longPlan("running", { projectId: PROJECT })))).toMatchObject({ total: 42, waiting: 1, working: 1 });
    expect(stepPulse(stepTree(longPlan("completed", { projectId: PROJECT })))).toMatchObject({ done: 42, total: 42, waiting: 0, working: 0 });
  });
});
