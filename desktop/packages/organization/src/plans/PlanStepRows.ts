/*
 * What a row of the steps' table says beside its class and its state (the Mac's `Plan+StepRows.swift`): which blocks
 * are unfolded, the time of a step, and the agent and the model that did it. Common to every app, with its cases in
 * assets/plan-table. Pure functions.
 */
import type { AgentCatalog } from "@koe/sessions";
import { modelName } from "@koe/shell";
import type { Translate } from "@koe/texts";
import type { Plan } from "@koecode/koewire";
import { holdsFolders } from "./PlanFacts";
import type { StepNode, StepTree } from "./PlanSteps";

// ---------------------------------------------------------------------------------------------- folding

/**
 * The blocks of the table that are unfolded, by their step's id, so it outlives every change of the plan. Every block
 * starts folded, the ones a later change brings too.
 */
export type Unfolded = ReadonlySet<string>;

const blocksOf = (tree: StepTree): string[] => tree.nodes.filter((node) => node.rowClass === "block").map((node) => node.step.id);

/** The rows to show: every step but those inside a folded block. */
export function visibleRows(tree: StepTree, unfolded: Unfolded): StepNode[] {
  let folded = Number.POSITIVE_INFINITY;
  return tree.nodes.filter((node) => {
    if (node.depth > folded) return false;
    folded = node.rowClass === "block" && !unfolded.has(node.step.id) ? node.depth : Number.POSITIVE_INFINITY;
    return true;
  });
}

/** Every block is unfolded, so what is left to offer is folding them all. */
export function allUnfolded(tree: StepTree, unfolded: Unfolded): boolean {
  return blocksOf(tree).every((id) => unfolded.has(id));
}

/** Folds an unfolded block, or the other way round. Nothing else folds. */
export function toggled(unfolded: Unfolded, node: StepNode): Unfolded {
  if (node.rowClass !== "block") return unfolded;
  const next = new Set(unfolded);
  if (!next.delete(node.step.id)) next.add(node.step.id);
  return next;
}

/** The detail shows `id`: the blocks it is in unfold, so its row is on the table. A block opened itself stays as it was. */
export function revealed(unfolded: Unfolded, tree: StepTree, id: string): Unfolded {
  const around = tree.blocksAround(id).filter((block) => block.step.id !== id);
  return around.every((block) => unfolded.has(block.step.id)) ? unfolded : new Set([...unfolded, ...around.map((block) => block.step.id)]);
}

export function unfoldedAll(tree: StepTree): Unfolded {
  return new Set(blocksOf(tree));
}

// ------------------------------------------------------------------------------------------------ times

/** How long something took, has been going or has been waiting, in ms, from the engine's times alone. */
export interface Elapsed {
  readonly says: "took" | "going" | "waiting";
  readonly ms: number;
}

/**
 * The one way the plan of steps writes a duration, in whole minutes: «24 min», «1 h 05 min», «1 d 2 h», and «<1 min»
 * for less than one, also for a time to come, which an engine whose clock is ahead gives.
 */
export function stepDuration(t: Translate, ms: number): string {
  const minutes = Math.floor(Math.max(0, ms) / 60_000);
  const hours = Math.floor(minutes / 60);
  if (hours >= 24) return `${t("engine_duration_days", Math.floor(hours / 24))} ${t("engine_duration_hours", hours % 24)}`;
  if (hours > 0) return `${t("engine_duration_hours", hours)} ${t("engine_duration_minutes", String(minutes % 60).padStart(2, "0"))}`;
  return t("engine_duration_minutes", minutes > 0 ? minutes : "<1");
}

/** The time a step's row says; undefined when there is none to say. */
export function stepElapsed(node: StepNode, now: number): Elapsed | undefined {
  const { step, state } = node;
  const going = (): Elapsed | undefined => (step.startedAt === undefined ? undefined : { says: "going", ms: now - step.startedAt });
  if (state === "done") {
    const took = stepTook(node);
    return took === undefined ? undefined : { says: "took", ms: took };
  }
  if (state === "working" || state === "underway") return going();
  if (state !== "stopped") return undefined;
  if (step.stop !== undefined) return node.waitsFor === undefined ? undefined : { says: "waiting", ms: now - step.stop.at };
  // It holds a step that waits: it is in course itself.
  return node.holdsSteps && node.planGoesOn ? going() : undefined;
}

/** What a step took, in ms: to its end or, in a stopped one, until it stopped; undefined while it is in course. */
export function stepTook({ step }: StepNode): number | undefined {
  const end = step.finishedAt ?? step.stop?.at;
  return step.startedAt === undefined || end === undefined ? undefined : end - step.startedAt;
}

/** Since the plan started, its stops and pauses included, or what it took when it ended. */
export function planElapsed(plan: Plan, now: number): Elapsed | undefined {
  if (plan.startedAt === undefined) return undefined;
  if (plan.finishedAt !== undefined) return { says: "took", ms: plan.finishedAt - plan.startedAt };
  return holdsFolders(plan.status) ? { says: "going", ms: now - plan.startedAt } : undefined;
}

// ---------------------------------------------------------------------------------- the agent and its model

/** Who did a step or is to do it, as the engine told it. */
export interface StepAgent {
  /** The agent launched, by its catalogue id, else the one to be launched. */
  readonly id?: string;
  /** The step has not started: its agent is the one the engine would launch now. */
  readonly planned: boolean;
  /** Agents launched for the step. */
  readonly launched: number;
  /** The model the agent said it ran on, else the one it is asked to run, by its name. */
  readonly model?: string;
  /**
   * No agent has said its model, which each says once it ends: `model` is the one asked for or, when there is none, the
   * agent's own default, which the engine does not know.
   */
  readonly modelPlanned: boolean;
}

/**
 * Undefined for a step that only holds others, and for one nobody has started when the engine does not say what it would
 * be launched with.
 */
export function stepAgent({ step, rowClass }: StepNode, catalog?: AgentCatalog): StepAgent | undefined {
  const launched = step.metrics?.agents ?? 0;
  if (rowClass === "block" || rowClass === "parallel") return undefined;
  if (step.launch === undefined && launched === 0 && step.startedAt === undefined) return undefined;
  // Without a launch to tell, what the step itself asks for, once it started.
  const asked: { readonly agent?: string; readonly model?: string } = step.launch ?? step;
  const id = step.metrics?.agent ?? asked.agent;
  // One agent after another: the last one to tell its model is the step's.
  const told = step.usage?.models?.at(-1);
  const model = told ?? asked.model;
  if (id === undefined && model === undefined) return undefined;
  return {
    ...(id === undefined ? {} : { id }),
    planned: step.metrics?.agent === undefined && id !== undefined,
    launched,
    ...(model === undefined ? {} : { model: modelName(catalog?.agents.find((agent) => agent.id === id)?.models, model) }),
    modelPlanned: told === undefined && (step.launch !== undefined || model !== undefined),
  };
}
