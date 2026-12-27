/*
 * What the Plan tab says of a plan made of steps around its table (the Mac's `Plan+Overview.swift`): the action of its
 * header, what waits for the person above the steps, and the plan's data below them. Pure functions.
 */
import type { Translate } from "@koe/texts";
import type { Plan, PlanRunInfo, PlanStatus } from "@koecode/koewire";
import { type PlanControl, isOpen } from "./PlanFacts";
import { stepDuration } from "./PlanStepRows";
import { type StepNode, type StepTree, type StopWaiter, answersTo, stopsWaitFor } from "./PlanSteps";

/** It needs somebody and that is Koe, so it does not stand out as what waits for the person. */
export function needsKoe(plan: Plan): boolean {
  return plan.status === "needs_attention" && answersTo(plan) === "koe";
}

/**
 * The one action beside the plan's status; aborting, archiving and deleting are in «⋯». `integrates`: who integrates a
 * completed plan, undefined while the plan has not come. The person does it from its card ({@link waitingCards}).
 */
export function headerAction(status: PlanStatus, integrates: StopWaiter | undefined): PlanControl | undefined {
  switch (status) {
    case "drafting":
      return "start";
    case "running":
    case "needs_attention":
      return "pause";
    case "paused":
      return "resume";
    case "completed":
      return integrates === "koe" ? "integrate" : undefined;
    default:
      return undefined;
  }
}

/**
 * Something of the plan that waits for the person. `stop`: a stopped step, in the nearest block that holds it (the
 * block itself when it is the one that stopped). `integrate`: the plan is completed and the person integrates it.
 */
export type WaitingCard = { readonly kind: "stop"; readonly node: StepNode; readonly block?: StepNode } | { readonly kind: "integrate"; readonly reviewed: boolean };

/** What waits for the person, in the plan's order. None in a plan of Koe's. */
export function waitingCards(plan: Plan, tree: StepTree): WaitingCard[] {
  if (answersTo(plan) !== "person") return [];
  if (plan.status === "completed") return [{ kind: "integrate", reviewed: plan.unreviewed !== true }];
  return tree.nodes
    .filter((node) => node.step.stop !== undefined && node.waitsFor === "person")
    .map((node) => {
      const block = tree.blocksAround(node.step.id)[0];
      return { kind: "stop", node, ...(block === undefined ? {} : { block }) };
    });
}

/** How many stops of `plans` wait for the person, of those still open: the number on the Plan tab. */
export function stopsForPerson(plans: readonly Plan[]): number {
  return plans
    .filter((plan) => isOpen(plan.status) && stopsWaitFor(plan) === "person")
    .reduce((sum, plan) => sum + (plan.steps ?? []).filter((step) => step.stop !== undefined).length, 0);
}

/**
 * How many times what a review found was corrected, in a plan that ended with nothing left to review; undefined in any
 * other, which cannot say that all is reviewed.
 */
export function correctionRounds(plan: Plan, tree: StepTree): number | undefined {
  if ((plan.status !== "completed" && plan.status !== "merged") || plan.unreviewed === true || tree.nodes.length === 0) return undefined;
  return tree.nodes.filter((node) => node.type === "fix" && node.state === "done").length;
}

/** A label and what the engine told of it. */
export interface PlanDatum {
  readonly kind: "branch" | "worktrees" | "agents" | "agent_time" | "turns" | "tokens" | "cost";
  readonly label: string;
  readonly value: string;
  /** More of it, under the pointer. */
  readonly help?: string;
}

/** How many worktrees the plan has, and of what: one per repository, and one more for each block that works beside others. */
function worktreesText(t: Translate, run: PlanRunInfo): string {
  const own = run.worktrees.length;
  const lanes = run.lanes?.length ?? 0;
  if (own > 1) return lanes > 0 ? t("plan_worktrees_repositories_lanes", own + lanes) : t("plan_worktrees_repositories", own);
  return lanes > 0 ? t("plan_worktrees_lanes", own + lanes) : t("plan_worktree_own");
}

/** A cost the agents reported, with its currency by its code, not its symbol. */
export function costText(language: string, microUsd: number): string {
  return new Intl.NumberFormat(language, { style: "currency", currency: "USD", currencyDisplay: "code" }).format(microUsd / 1_000_000);
}

/**
 * The plan's branch, its worktrees, its agents and their cost. What the engine did not give is left out, and the cost
 * is told nowhere else but in each step's detail.
 */
export function moreData(t: Translate, language: string, plan: Plan): PlanDatum[] {
  const rows: PlanDatum[] = [];
  const { run, spend } = plan;
  if (run !== undefined) {
    if (run.branch !== "") rows.push({ kind: "branch", label: t("plan_data_branch"), value: run.branch });
    const paths = [...run.worktrees, ...(run.lanes ?? [])].map((worktree) => worktree.path);
    if (paths.length > 0) rows.push({ kind: "worktrees", label: t("plan_data_worktrees", paths.length), value: worktreesText(t, run), help: paths.join("\n") });
  }
  if (spend !== undefined && spend.agents > 0) {
    const { agents, usage } = spend;
    const number = new Intl.NumberFormat(language);
    const worked = (ms: number, turns: number) =>
      turns > 0 ? t("plan_agents_worked_turns", agents, stepDuration(t, ms), number.format(turns)) : t("plan_agents_worked", agents, stepDuration(t, ms));
    rows.push({ kind: "agents", label: t("plan_data_agents"), value: usage === undefined ? number.format(agents) : worked(usage.wallClockMs, usage.turns), help: t("plan_spend_agents_help") });
    if (usage?.costMicroUsd !== undefined) rows.push({ kind: "cost", label: t("plan_data_cost"), value: costText(language, usage.costMicroUsd), help: t("plan_total_cost_help") });
  }
  return rows;
}
