/*
 * A plan made of steps, as its tab reads it (the Mac's `Plan+Steps.swift`): the plan's flat list as a tree, and what
 * each step is (its row's class, its type, where it is, whom it waits for and how many of the steps it holds are
 * done). The rule is common to every app, with its cases in assets/plan-table; nothing of it is read from a step's
 * title, and no step of the list is left out. Pure functions.
 */
import { engineText } from "@koe/shell";
import type { Language } from "@koe/texts";
import type { Plan, PlanStatus, PlanStep, PlanStepKind, PlanStepMode, PlanStepStatus, PlanStop } from "@koecode/koewire";
import { holdsFolders } from "./PlanFacts";

/** Whom a stopped step waits for: the plan's owner, as the app tells it apart. Only what waits for the person stands out. */
export type StopWaiter = "person" | "koe";

/**
 * Who answers for the plan: what it stops for, and integrating it. Koe for the plans it owns. A session's plan, the
 * user's, and one whose owner the engine does not tell or this app does not know wait for the person: what waits is
 * never hidden.
 */
export function answersTo(plan: Plan): StopWaiter {
  return plan.run?.owner === "koe" ? "koe" : "person";
}

/** Whom a stop of `plan` waits for; undefined when the plan is not launched, whose stops wait for nobody. */
export function stopsWaitFor(plan: Plan): StopWaiter | undefined {
  return holdsFolders(plan.status) ? answersTo(plan) : undefined;
}

/**
 * How the table draws a step. `block`: it holds steps, and folds. `parallel`: it runs the steps it holds at once, a
 * label over them that does not fold. `split`: its own agent split it into the steps inside it, its `piece`s.
 */
export type StepRowClass = "block" | "parallel" | "split" | "piece" | "step";

/** What a step is. A kind or a mode this app does not know is its own type, as the engine names it. */
export type StepType = "work" | "contract" | "review" | "planner" | "build" | "fix" | "block" | "parallel" | Exclude<PlanStepKind | PlanStepMode, "serial">;

/**
 * Where a step is, as its row tells it. `working`: an agent works on it now, the only state with an activity
 * indicator. `underway`: it holds steps that have started. `paused`: started, in a paused plan. `stopped`: it waits,
 * or it was left there by a plan that is no longer launched. A status this app does not know is its own state.
 */
export type StepState = Exclude<PlanStepStatus, "running"> | "working" | "underway" | "paused" | "";

/** How many of some steps are settled: done or skipped. */
export interface StepCount {
  readonly done: number;
  readonly total: number;
}

/** A step in its place of the tree. */
export interface StepNode {
  readonly step: PlanStep;
  /** How many steps hold it. */
  readonly depth: number;
  readonly holdsSteps: boolean;
  readonly rowClass: StepRowClass;
  readonly type: StepType;
  readonly state: StepState;
  /**
   * Whom it waits for: the plan's owner in a step with a stop of its own; in a block without one, the person when a
   * step inside waits for them. What waits for Koe inside a block is told in its own row alone.
   */
  readonly waitsFor?: StopWaiter;
  /**
   * A block's and a parallel step's: the steps inside, however deep, that hold none. A split step's: its pieces.
   */
  readonly count?: StepCount;
  /** The plan is launched and not paused: what has started in it goes on. */
  readonly planGoesOn: boolean;
  /** It left changes that no review covers (`Plan.unreviewed_steps`). */
  readonly unreviewed: boolean;
}

/** The steps of a plan, each right before the steps it holds, which keep the engine's order. */
export interface StepTree {
  readonly nodes: readonly StepNode[];
  node(id: string): StepNode | undefined;
  /** The blocks `id` is in, its own when it is one, the nearest first. */
  blocksAround(id: string): StepNode[];
}

/** The plan at a glance: every step of it, those settled, the stops that wait for the person and the agents at work. */
export interface StepPulse extends StepCount {
  readonly waiting: number;
  readonly working: number;
}

/** A step's title for a person: the engine's text in the app's language for a step the engine added, the planner's own otherwise. */
export function stepTitle(step: PlanStep, language: Language): string {
  return step.titleText === undefined ? step.title : engineText(step.titleText, language);
}

/** Done or skipped: the plan counts on nothing more of it. */
export function isSettled(step: PlanStep): boolean {
  return step.status === "done" || step.status === "skipped";
}

/** The steps of `plan` as a tree, with what only the plan says of them. Built once per plan and handed on. */
export function stepTree(plan: Plan): StepTree {
  const steps = plan.steps ?? [];
  const waiter = stopsWaitFor(plan);
  const unreviewed = new Set(plan.unreviewedSteps);
  const ids = new Set(steps.map((step) => step.id));
  const held = new Map<string | undefined, PlanStep[]>();
  for (const step of steps) {
    // A step whose holder is not in the list is shown at the top, never dropped.
    const holder = step.parentId !== undefined && step.parentId !== step.id && ids.has(step.parentId) ? step.parentId : undefined;
    const beside = held.get(holder);
    if (beside === undefined) held.set(holder, [step]);
    else beside.push(step);
  }

  const nodes: StepNode[] = [];
  const positions = new Map<string, number>();
  const place = (step: PlanStep, depth: number, holder?: StepNode): void => {
    if (positions.has(step.id)) return;
    const position = nodes.length;
    const inside = held.get(step.id) ?? [];
    const rowClass = classOf(step, inside, holder);
    const node: StepNode = {
      step,
      depth,
      holdsSteps: inside.length > 0,
      rowClass,
      type: typeOf(step, rowClass, holder?.step, holder === undefined ? [] : (held.get(holder.step.id) ?? [])),
      state: stateOf(step, inside.length > 0, plan.status),
      ...(step.stop === undefined || waiter === undefined ? {} : { waitsFor: waiter }),
      planGoesOn: waiter !== undefined && plan.status !== "paused",
      unreviewed: unreviewed.has(step.id),
    };
    positions.set(step.id, position);
    nodes.push(node);
    for (const other of inside) place(other, depth + 1, node);
    if (inside.length === 0) return;
    // What it holds was placed right after it.
    const under = nodes.slice(position + 1);
    const counted = under.filter((other) => (rowClass === "split" ? other.depth === depth + 1 : !other.holdsSteps));
    const waits = rowClass === "block" && node.waitsFor === undefined && under.some((other) => other.waitsFor === "person");
    nodes[position] = { ...node, count: { done: counted.filter((other) => isSettled(other.step)).length, total: counted.length }, ...(waits ? { waitsFor: "person" } : {}) };
  };
  for (const step of held.get(undefined) ?? []) place(step, 0);
  // Steps that hold each other (the engine refuses them) hang from no step at the top.
  for (const step of steps) place(step, 0);

  return {
    nodes,
    node(id) {
      const position = positions.get(id);
      return position === undefined ? undefined : nodes[position];
    },
    blocksAround(id) {
      const position = positions.get(id);
      if (position === undefined) return [];
      const blocks: StepNode[] = [];
      let depth = nodes[position]!.depth + 1;
      // Up the list, each row less deep than the last one found holds it.
      for (const node of nodes.slice(0, position + 1).reverse()) {
        if (node.depth >= depth) continue;
        depth = node.depth;
        if (node.rowClass === "block") blocks.push(node);
      }
      return blocks;
    },
  };
}

function classOf(step: PlanStep, inside: readonly PlanStep[], holder: StepNode | undefined): StepRowClass {
  if (inside.length === 0) return holder?.rowClass === "split" ? "piece" : "step";
  if (inside.some((other) => other.addedBy === step.id)) return "split";
  return step.mode === "parallel" ? "parallel" : "block";
}

function typeOf(step: PlanStep, rowClass: StepRowClass, holder: PlanStep | undefined, beside: readonly PlanStep[]): StepType {
  if (rowClass === "parallel") return "parallel";
  if (rowClass === "block") return step.mode === "serial" ? "block" : step.mode;
  if (step.kind !== "work") return step.kind;
  if (step.planner) return "planner";
  if (step.reviewId !== undefined) return "fix";
  // The work a contract asks for; `has_contract` is true only once the contract is written.
  return holder?.hasContract === true || beside.some((other) => other.kind === "contract") ? "build" : "work";
}

function stateOf(step: PlanStep, holdsSteps: boolean, plan: PlanStatus): StepState {
  if (step.status !== "running") return step.status ?? "";
  if (!holdsFolders(plan)) return "stopped";
  if (plan === "paused") return "paused";
  return holdsSteps ? "underway" : "working";
}

/** What the table's heading counts: the steps that hold none, which are the plan's work, and the blocks in no other block. */
export function sizeOf(tree: StepTree): { readonly steps: number; readonly blocks: number } {
  const blocks = tree.nodes.filter((node) => node.rowClass === "block" && tree.blocksAround(node.step.id).length === 1);
  return { steps: tree.nodes.filter((node) => !node.holdsSteps).length, blocks: blocks.length };
}

/** The plan at a glance, in steps. */
export function stepPulse(tree: StepTree): StepPulse {
  const count = (is: (node: StepNode) => boolean) => tree.nodes.filter(is).length;
  return {
    done: count((node) => isSettled(node.step)),
    total: tree.nodes.length,
    waiting: count((node) => node.step.stop !== undefined && node.waitsFor === "person"),
    working: count((node) => node.state === "working"),
  };
}

/** What a review found, as the plan's list says it (`PlanStepMetrics.findings`): the verdict itself travels only in `plan.step`. */
export interface ReviewOutcome {
  readonly blocking: number;
  readonly notes: number;
  readonly preexisting: number;
  /** It has no blocking finding. */
  readonly passed: boolean;
  /** The contract it judged was changed since: what it found covers nothing, so it reads neither as passed nor as not passed. */
  readonly outdated: boolean;
}

/**
 * What a review step found. Undefined for a step of another kind, for a review not judged yet, and for one that is
 * being judged again, whose findings are still those of the verdict before.
 */
export function reviewOutcome(step: PlanStep): ReviewOutcome | undefined {
  const findings = step.metrics?.findings;
  if (step.kind !== "review" || findings === undefined || (step.finishedAt === undefined && step.stop?.reason !== "rounds")) return undefined;
  const { blocking, notes, preexisting } = findings;
  return { blocking, notes, preexisting, passed: blocking === 0, outdated: step.metrics?.outdated === true };
}

/** It waits for the approval of a contract: the one a contract step wrote, or one the plan's owner changed. */
export function approvesContract(stop: PlanStop): boolean {
  return stop.approval === "contract" || stop.approval === "changed_contract";
}
