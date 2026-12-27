import type { Plan, PlanStatus, PlanStep, PlanSummary } from "@koecode/koewire";
import { isSettled } from "../plans/PlanSteps";

/** A lower-case UUID made of `n` (tests name their plans and steps with numbers). */
export function planUuid(prefix: string, n: number): string {
  const hex = n.toString(16).padStart(12, "0");
  return `${prefix.padEnd(8, "0").slice(0, 8)}-0000-4000-8000-${hex}`;
}

/** A step of a plan: serial work that has not started unless said. */
export function planStep(o: Partial<PlanStep> & { number: number }): PlanStep {
  return {
    id: stepUuid(o.number),
    title: `Paso ${o.number}`,
    kind: "work",
    mode: "serial",
    dependsOn: [],
    checkpoint: false,
    planner: false,
    workspace: false,
    auto: false,
    hasContract: false,
    status: "pending",
    ...o,
  };
}

/** The id {@link planStep} gives the step `number`. */
export function stepUuid(number: number): string {
  return `00000000-0000-1000-8000-${String(number).padStart(12, "0")}`;
}

/** A step as the plan lists it: without what only `plan.step` gives. */
export function listedStep({ brief: _brief, deliverable: _deliverable, paths: _paths, contract: _contract, handoff: _handoff, verdict: _verdict, ...listed }: PlanStep): PlanStep {
  return listed;
}

export function plan(o: Partial<Plan> & { id: string; projectId: string; number: number; status?: PlanStatus }): Plan {
  return { title: `Plan ${o.number}`, goal: "", status: "drafting", createdAt: o.number * 1_000, ...o };
}

/** What `plan.list` says of a plan. */
export function summaryOf(value: Plan): PlanSummary {
  return {
    id: value.id,
    projectId: value.projectId,
    number: value.number,
    title: value.title,
    status: value.status,
    createdAt: value.createdAt,
    ...(value.finishedAt === undefined ? {} : { finishedAt: value.finishedAt }),
    ...(value.steps === undefined || value.steps.length === 0 ? {} : { stepCount: value.steps.length, doneStepCount: value.steps.filter(isSettled).length }),
  };
}
