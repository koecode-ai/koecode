/*
 * What a step's detail says beside what its row does (the Mac's `Plan+StepDetail.swift`): where the step is, how long
 * it took and since when it waits, what there is to read of it, what a verdict puts first, what followed a review that
 * did not pass, whether it can be given up and what it spent. Pure functions.
 */
import type { PlanContract, PlanFindingKind, PlanStep, PlanStepVerdict, PlanTokens } from "@koecode/koewire";
import { type Elapsed, stepElapsed, stepTook } from "./PlanStepRows";
import { type StepCount, type StepNode, type StepTree, isSettled, reviewOutcome } from "./PlanSteps";

/** What a step's detail has to read, one at a time. */
export type StepTab = "contract" | "verdict" | "handoff" | "brief";

/**
 * By what the step is: a contract step has the contract it writes, a review its verdict, any other step an agent does
 * its handoff, and a step with a contract of its own that contract. A block has no agent, and so no handoff.
 */
export function stepTabs({ step, rowClass }: StepNode): readonly StepTab[] {
  if (step.kind === "contract") return ["contract", "handoff", "brief"];
  if (step.kind === "review") return ["verdict", "brief"];
  const holdsOnly = rowClass === "block" || rowClass === "parallel";
  return [...(step.hasContract === true ? (["contract"] as const) : []), ...(holdsOnly ? [] : (["handoff"] as const)), "brief"];
}

/** Why there is nothing to read in a tab: the step has not started, is still to be closed, or ended without leaving it. */
export type StepAbsence = "not_started" | "to_come" | "nothing_left";

export function stepAbsence({ step, state }: StepNode): StepAbsence {
  if (state === "done" || state === "skipped") return "nothing_left";
  if (state === "working" || state === "underway" || state === "paused" || state === "stopped") return "to_come";
  return step.startedAt === undefined ? "not_started" : "to_come";
}

/** How long it took, or has been going: a stopped step, until it stopped, with how long it has been waiting since apart, in ms. */
export function stepTimes(node: StepNode, now: number): { readonly spent?: Elapsed; readonly waiting?: number } {
  const elapsed = stepElapsed(node, now);
  const took = node.step.stop === undefined ? undefined : stepTook(node);
  const spent: Elapsed | undefined = took === undefined ? undefined : { says: "took", ms: took };
  if (elapsed?.says === "waiting") return { ...(spent === undefined ? {} : { spent }), waiting: elapsed.ms };
  const shown = elapsed ?? spent;
  return shown === undefined ? {} : { spent: shown };
}

/** The step that holds `step` in the tree. */
function holderOf(tree: StepTree, step: PlanStep): PlanStep | undefined {
  return step.parentId === undefined || step.parentId === step.id ? undefined : tree.node(step.parentId)?.step;
}

/** The block that holds a step and, for a piece, the step that was split: from the outside in, without the step itself. */
export function stepPath(tree: StepTree, node: StepNode): PlanStep[] {
  const block = tree.blocksAround(node.step.id).find((other) => other.step.id !== node.step.id)?.step;
  const split = node.rowClass === "piece" ? holderOf(tree, node.step) : undefined;
  return [block, split].filter((step) => step !== undefined);
}

/** The step that starts once the contract `step` writes is approved: the next one beside it. */
export function stepAfterContract(tree: StepTree, step: PlanStep): PlanStep | undefined {
  const holder = step.kind === "contract" ? holderOf(tree, step) : undefined;
  if (holder === undefined) return undefined;
  const beside = tree.nodes.map((node) => node.step).filter((other) => other.parentId === holder.id);
  return beside.slice(beside.findIndex((other) => other.id === step.id) + 1).find((other) => !isSettled(other));
}

/**
 * The step whose contract `step` is about: the one that holds a contract step, whose agent writes it; the nearest one
 * with a contract that holds a review step, whose agent judges it; and the step itself otherwise, when it has one.
 */
export function contractHolder(tree: StepTree, step: PlanStep): PlanStep | undefined {
  if (step.kind === "contract") return holderOf(tree, step);
  if (step.kind !== "review") return step.hasContract === true ? step : undefined;
  let holder = holderOf(tree, step);
  // No deeper than the tree: steps that hold each other must not hang the app.
  for (let i = 0; holder !== undefined && i < tree.nodes.length; i++) {
    if (holder.hasContract === true) return holder;
    holder = holderOf(tree, holder);
  }
  return undefined;
}

/**
 * The plan can go on without it (`plan.skip_step`), in a plan that is `launched`. A stopped step says whether the
 * engine takes that; of another one, the engine refuses a step that is settled, and the one that writes a block's
 * contract, without which nothing of the block is built.
 */
export function offersSkip({ step }: StepNode, launched: boolean): boolean {
  if (step.stop !== undefined) return step.stop.answers === undefined || step.stop.answers.includes("skip");
  return launched && !isSettled(step) && !(step.kind === "contract" && step.parentId !== undefined);
}

// ------------------------------------------------------------------------------------------------ a review

/** The step that corrects what `review` found and the one that judges that correction, both by `PlanStep.review_id`. */
export function correctionOf(tree: StepTree, review: PlanStep): { readonly fix: PlanStep; readonly review: PlanStep } | undefined {
  if (review.kind !== "review") return undefined;
  const following = tree.nodes.map((node) => node.step).filter((step) => step.reviewId === review.id);
  const fix = following.find((step) => step.kind === "work");
  const next = following.find((step) => step.kind === "review");
  return fix === undefined || fix.status === "skipped" || next === undefined ? undefined : { fix, review: next };
}

/** What followed a review that did not pass. `criteria`: how many the second review found met, once its verdict is read. */
export interface ReviewSequel {
  readonly fix: PlanStep;
  readonly review: PlanStep;
  readonly criteria?: StepCount;
  /** The correction was judged and is good. */
  readonly passed: boolean;
}

/** Undefined while there is nothing to tell: no correction, or a second verdict still to be read. */
export function reviewSequel(tree: StepTree, review: PlanStep, nextVerdict: PlanStepVerdict | undefined): ReviewSequel | undefined {
  const outcome = reviewOutcome(review);
  const next = outcome === undefined || outcome.passed ? undefined : correctionOf(tree, review);
  if (next === undefined) return undefined;
  const judged = reviewOutcome(next.review);
  // Not judged yet, or judged against a contract that changed since.
  if (judged === undefined || judged.outdated) return { ...next, passed: false };
  return nextVerdict === undefined ? undefined : { ...next, criteria: criteriaMet(nextVerdict), passed: judged.passed };
}

/** How many criteria of the contract a verdict found met. */
export function criteriaMet(verdict: PlanStepVerdict): StepCount {
  return { done: verdict.criteria.filter((criterion) => criterion.met).length, total: verdict.criteria.length };
}

/** A criterion as a verdict judged it, with its place in the contract and, once the contract is read, its words. */
export interface JudgedCriterion {
  readonly index: number;
  readonly met: boolean;
  readonly evidence: string;
  readonly text?: string;
}

/** The criteria of a verdict, those not met first. They go in the contract's order. */
export function criteriaToRead(verdict: PlanStepVerdict, contract: PlanContract | undefined): JudgedCriterion[] {
  const all = verdict.criteria.map(({ met, evidence }, index): JudgedCriterion => {
    const text = contract?.criteria[index]?.text;
    return { index, met, evidence, ...(text === undefined ? {} : { text }) };
  });
  return [...all.filter((criterion) => !criterion.met), ...all.filter((criterion) => criterion.met)];
}

/** The findings of a verdict by kind, the blocking ones first and the kinds this app does not know last, each in the verdict's order. */
export function findingsByKind(verdict: PlanStepVerdict): { readonly kind: PlanFindingKind; readonly texts: readonly string[] }[] {
  const kinds = new Set<PlanFindingKind>(["blocking", "note", "preexisting", ...verdict.findings.map((finding) => finding.kind)]);
  return [...kinds]
    .map((kind) => ({ kind, texts: verdict.findings.filter((finding) => finding.kind === kind).map((finding) => finding.text) }))
    .filter((group) => group.texts.length > 0);
}

// -------------------------------------------------------------------------------------------- what it spent

/** The token counts the agents told, as they split them, and how many of the agents told any when one that ended did not. */
export interface TokensTold {
  readonly counts: readonly (readonly ["input" | "output" | "cacheRead" | "cacheWrite", number])[];
  readonly toldBy?: number;
}

/**
 * The tokens of `step`, never added up. An agent still at work has told none yet: fewer tellers than agents is said
 * only when the one at work cannot explain it.
 */
export function tokensTold(step: PlanStep): TokensTold {
  const tokens: PlanTokens | undefined = step.metrics?.tokens;
  if (tokens === undefined) return { counts: [] };
  const counts = (["input", "output", "cacheRead", "cacheWrite"] as const).flatMap((kind) => {
    const count = tokens[kind];
    return count === undefined ? [] : [[kind, count] as const];
  });
  const ended = (step.metrics?.agents ?? 0) - (step.status === "running" ? 1 : 0);
  return { counts, ...(tokens.agents < ended ? { toldBy: tokens.agents } : {}) };
}
