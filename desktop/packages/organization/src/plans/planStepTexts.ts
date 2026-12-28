/*
 * The words of a plan made of steps (the Mac's `Plan+StepsLocalization.swift`): what a step is, where it is, whom it
 * waits for and what a review found. What a stop says is the engine's own text.
 */
import type { Tint } from "@koe/shell";
import type { Language, TextKey, Translate } from "@koe/texts";
import type { PlanContract, PlanFindingKind, PlanStep, PlanStepVerdict, PlanStop } from "@koecode/koewire";
import { type PlanDatum, costText } from "./PlanOverview";
import type { PlainAnswer } from "./PlanStepAnswers";
import { type ReviewSequel, type StepAbsence, type StepTab, criteriaMet, tokensTold } from "./PlanStepDetail";
import { modelName } from "@koe/shell";
import type { AgentCatalog } from "@koe/sessions";
import { type Elapsed, type StepAgent, stepDuration } from "./PlanStepRows";
import { type ReviewOutcome, type StepNode, type StepState, type StepTree, type StepType, type StopWaiter, approvesContract, isSettled, reviewOutcome, sizeOf, stepTitle } from "./PlanSteps";

const TYPE_KEYS: Readonly<Partial<Record<string, TextKey>>> = {
  work: "plan_step_type_work",
  contract: "plan_step_type_contract",
  review: "plan_step_type_review",
  planner: "plan_step_type_planner",
  build: "plan_step_type_build",
  fix: "plan_step_type_fix",
  block: "plan_step_type_block",
  parallel: "plan_step_type_parallel",
};

/** What a step is; a type this app does not know, as the engine names it. */
export function stepTypeText(t: Translate, type: StepType): string {
  const key = TYPE_KEYS[type];
  return key === undefined ? type : t(key);
}

const STATE_KEYS: Readonly<Partial<Record<string, TextKey>>> = {
  done: "plan_step_status_done",
  skipped: "plan_step_status_skipped",
  ready: "plan_step_status_ready",
  pending: "plan_step_status_pending",
  working: "plan_step_status_running",
  underway: "plan_step_status_running",
  paused: "plan_status_paused",
  stopped: "plan_step_status_stopped",
};

/** Where a step is; a status this app does not know, as the engine names it. */
export function stepStateText(t: Translate, state: StepState, reason?: PlanStep["readyReason"]): string {
  if (state === "ready") {
    switch (reason) {
      case "preparing": return t("plan_step_ready_preparing");
      case "busy": return t("plan_step_ready_busy");
      case "project": return t("plan_step_ready_project");
      case "total": return t("plan_step_ready_total");
      case "load": return t("plan_step_ready_load");
      case "disk": return t("plan_step_ready_disk");
      case "network": return t("plan_step_ready_network");
      case "quota": return t("plan_step_ready_quota");
      case "service": return t("plan_step_ready_service");
      case "credentials": return t("plan_step_ready_credentials");
      case "unavailable": return t("plan_step_ready_unavailable");
    }
  }
  const key = STATE_KEYS[state];
  return key === undefined ? state : t(key);
}

/** What a stopped step waits for, by whom it waits for: for the person, the contract they approve is told apart. */
function stepWaitsText(t: Translate, stop: PlanStop | undefined, waiter: StopWaiter): string {
  if (waiter === "koe") return t("plan_step_waits_koe");
  return t(stop !== undefined && approvesContract(stop) ? "plan_step_waits_approval" : "plan_step_waits_person");
}

const STOP_KEYS: Readonly<Partial<Record<string, TextKey>>> = {
  question: "plan_step_stop_question",
  cannot: "plan_step_stop_cannot",
  cut_off: "plan_step_stop_cut_off",
  agent: "plan_step_stop_agent",
  git: "plan_step_stop_git",
  rounds: "plan_step_stop_rounds",
  ownership: "plan_step_stop_ownership",
  growth: "plan_step_stop_growth",
};

const APPROVAL_KEYS: Readonly<Partial<Record<string, TextKey>>> = {
  contract: "plan_step_stop_contract",
  changed_contract: "plan_step_stop_contract",
  checkpoint: "plan_step_stop_checkpoint",
};

/**
 * Why a step is stopped, in a few words. What an approval is of is the engine's to say (`PlanStop.approval`), never read
 * from the kind of the step; a cause this app does not know, as the engine names it.
 */
export function stopReasonText(t: Translate, stop: PlanStop): string {
  const { reason, approval } = stop;
  const key = reason !== "approval" ? STOP_KEYS[reason] : approval === undefined ? "plan_step_stop_approval" : APPROVAL_KEYS[approval];
  return key === undefined ? (approval ?? reason) : t(key);
}

/** A step by its number and its title. */
export function stepReference(step: PlanStep, language: Language): string {
  return `#${step.number} ${stepTitle(step, language)}`;
}

/** A piece of a line about a step. `waiting`: it waits for the person, and nothing else has that colour. */
export interface StepTextPiece {
  readonly text: string;
  readonly tone?: "good" | "bad" | "waiting";
}

/** What a row says of where its step is. `repeatsIcon`: only what its icon says already, which the narrowest table leaves out. */
export interface StepRowText {
  readonly pieces: readonly StepTextPiece[];
  readonly repeatsIcon: boolean;
}

/** A text after something else on the same line: «3 de 5 · te espera». */
export function midLine(text: string): string {
  return text.charAt(0).toLowerCase() + text.slice(1);
}

/** Whether a review passed, and its findings by kind without the kinds it has none of; of one that is outdated, only that. */
function reviewPieces(t: Translate, outcome: ReviewOutcome): StepTextPiece[] {
  if (outcome.outdated) return [{ text: t("plan_review_outdated") }];
  return [
    outcome.passed ? { text: t("plan_review_passed"), tone: "good" } : { text: t("plan_review_not_passed"), tone: "bad" },
    ...(outcome.blocking > 0 ? [{ text: t("plan_findings_blocking", outcome.blocking) }] : []),
    ...(outcome.notes > 0 ? [{ text: t("plan_findings_notes", outcome.notes) }] : []),
    ...(outcome.preexisting > 0 ? [{ text: t("plan_findings_preexisting", outcome.preexisting) }] : []),
  ];
}

/** The states an icon says whole. */
const DRAWN: ReadonlySet<StepState> = new Set<StepState>(["done", "skipped", "ready", "pending", "working"]);

/** What the row of `node` says of where it is, from the plan's list alone; empty for a parallel step that is not stopped, whose steps say it. */
export function stepRowText(t: Translate, node: StepNode): StepRowText {
  const { step, rowClass, count, state, waitsFor } = node;
  const waits = (inLine: boolean): StepTextPiece[] => {
    if (waitsFor === undefined) return [];
    const text = stepWaitsText(t, step.stop, waitsFor);
    return [{ text: inLine ? midLine(text) : text, ...(waitsFor === "person" ? { tone: "waiting" as const } : {}) }];
  };
  const says = (...pieces: StepTextPiece[]): StepRowText => ({ pieces, repeatsIcon: false });
  if (rowClass === "parallel") return says(...waits(false));
  if (rowClass === "block") {
    return count === undefined || count.total === 0 ? says(...waits(false)) : says({ text: t("thread_plan_progress", count.done, count.total) }, ...waits(true));
  }
  if (rowClass === "split" && count !== undefined && step.stop === undefined && !isSettled(step)) {
    return says({ text: t("plan_pieces_progress", count.done, count.total) }, ...(state === "paused" ? [{ text: midLine(stepStateText(t, state, step.readyReason)) }] : []));
  }
  const outcome = reviewOutcome(step);
  if (outcome !== undefined) return says(...reviewPieces(t, outcome), ...waits(true));
  if (waitsFor !== undefined) return says(...waits(false));
  return { pieces: [{ text: stepStateText(t, state, step.readyReason) }], repeatsIcon: DRAWN.has(state) && step.readyReason === undefined };
}

/** The time of a row: what it took, how long it has been going, or how long ago it stopped. */
export function stepElapsedText(t: Translate, elapsed: Elapsed): string {
  const duration = stepDuration(t, elapsed.ms);
  if (elapsed.says === "took") return duration;
  return t(elapsed.says === "going" ? "plan_time_going" : "plan_time_waiting", duration);
}

/** The steps the table's heading counts and, when it has any, their blocks: «40 en 5 bloques». */
export function stepsSizeText(t: Translate, tree: StepTree): string {
  const { steps, blocks } = sizeOf(tree);
  return blocks === 0 ? String(steps) : t("plan_steps_in_blocks", steps, blocks);
}

// --------------------------------------------------------------------------------------------- the detail

/** The type and the number that head a step's detail: «#11 · Contrato». */
export function detailTitle(t: Translate, node: StepNode): string {
  return `#${node.step.number} · ${stepTypeText(t, node.type)}`;
}

/** A step's label in its detail: whom it waits for, that a review did not pass or is outdated, or its state. */
export function stepBadge(t: Translate, node: StepNode): { readonly text: string; readonly tint: Tint } {
  const { step, state, waitsFor } = node;
  const plain: Tint = "var(--koe-text-secondary)";
  if (waitsFor !== undefined) return { text: stepWaitsText(t, step.stop, waitsFor), tint: waitsFor === "person" ? "orange" : plain };
  const outcome = reviewOutcome(step);
  if (outcome?.outdated === true) return { text: t("plan_review_outdated"), tint: plain };
  if (outcome?.passed === false) return { text: t("plan_review_not_passed"), tint: "red" };
  return { text: stepStateText(t, state, step.readyReason), tint: state === "done" ? "green" : state === "working" || state === "underway" ? "blue" : plain };
}

/** A step's model as it is shown: «Default» when its agent runs its own and has not said which. */
export function stepModelText(t: Translate, agent: StepAgent): string | undefined {
  return agent.model ?? (agent.modelPlanned ? t("model_default") : undefined);
}

/**
 * «Claude Code · Opus 5.5», with the agent's name. What no agent has told yet says it is planned: both before the step
 * starts, and its model while it goes on.
 */
export function stepAgentText(t: Translate, agent: StepAgent, name: string | undefined): string {
  const shown = stepModelText(t, agent);
  const model = shown !== undefined && agent.modelPlanned && !agent.planned ? t("plan_step_planned", shown) : shown;
  const line = [name, model].filter((part) => part !== undefined).join(" · ");
  return agent.planned ? t("plan_step_planned", line) : line;
}

/** Who added a step that whoever planned did not put: the step whose agent added it, or the engine. */
export function addedByText(t: Translate, step: PlanStep, tree: StepTree): string | undefined {
  if (step.addedBy === undefined) return step.auto ? t("plan_step_added_by_engine") : undefined;
  const adder = tree.node(step.addedBy);
  return adder === undefined ? t("plan_step_added_by_agent") : t("plan_step_added_by", adder.step.number);
}

const TAB_KEYS: Readonly<Record<StepTab, TextKey>> = {
  contract: "plan_step_contract",
  verdict: "plan_step_verdict",
  handoff: "plan_step_handoff",
  brief: "plan_step_brief",
};

export function stepTabText(t: Translate, tab: StepTab, contract: PlanContract | undefined): string {
  return tab === "contract" && contract !== undefined ? counted(t(TAB_KEYS[tab]), contract.criteria.length) : t(TAB_KEYS[tab]);
}

const LATER_KEYS: Readonly<Record<StepTab, TextKey>> = {
  contract: "plan_step_contract_later",
  verdict: "plan_step_verdict_later",
  handoff: "plan_step_handoff_later",
  brief: "plan_step_no_brief",
};

/** What a tab says while there is nothing to read in it. */
export function absenceText(t: Translate, absence: StepAbsence, tab: StepTab): string {
  if (tab === "brief" || absence === "to_come") return t(LATER_KEYS[tab]);
  return t(absence === "not_started" ? "plan_step_not_started" : "plan_step_nothing_left");
}

/** A heading with how many there are of what it heads: «Notas · 3». */
export function counted(title: string, count: number | string): string {
  return `${title} · ${count}`;
}

/** Under «¿Apruebas este contrato?»: how long it is and what approving it does. `next`: the step that starts then. */
export function approvalText(t: Translate, stop: PlanStop, criteria: number, next: string | undefined): string {
  const does = stop.approval === "contract" && next !== undefined ? t("plan_contract_approve_starts", next) : t("plan_step_changed_contract_hint");
  return `${t("plan_contract_criteria", criteria)} ${does}`;
}

const PLAIN_KEYS: Readonly<Record<PlainAnswer, TextKey>> = {
  approve_contract: "plan_step_approve_contract",
  accept: "plan_step_accept",
  take_as_is: "plan_step_take_as_is",
  deliver_as_is: "plan_step_deliver_as_is",
  retry: "plan_step_retry",
  retry_unanswered: "plan_step_retry_unanswered",
  go_on: "plan_step_go_on",
};

/** The button that answers a stop without a text. */
export function plainAnswerText(t: Translate, answer: PlainAnswer): string {
  return t(PLAIN_KEYS[answer]);
}

const FINDING_KEYS: Readonly<Partial<Record<string, TextKey>>> = {
  blocking: "plan_findings_blocking_title",
  note: "plan_findings_notes_title",
  preexisting: "plan_findings_preexisting_title",
};

/** A kind of finding; one this app does not know, as the engine names it. */
export function findingKindText(t: Translate, kind: PlanFindingKind): string {
  const key = FINDING_KEYS[kind];
  return key === undefined ? kind : t(key);
}

/**
 * What a verdict found, in a line: whether it passed, how many criteria it found met and its findings; or, in an
 * outdated one, that it judged the contract before, whose criteria count for nothing now.
 */
export function verdictPieces(t: Translate, verdict: PlanStepVerdict): StepTextPiece[] {
  if (verdict.outdated === true) return [{ text: t("plan_step_verdict_outdated_judged") }];
  const count = (kind: PlanFindingKind) => verdict.findings.filter((finding) => finding.kind === kind).length;
  const blocking = count("blocking");
  const [result, ...findings] = reviewPieces(t, { blocking, notes: count("note"), preexisting: count("preexisting"), passed: blocking === 0, outdated: false });
  const { done, total } = criteriaMet(verdict);
  return [result!, ...(total > 0 ? [{ text: t("plan_step_criteria_met", done, total) }] : []), ...findings];
}

/** What followed a review that did not pass. */
export function sequelText(t: Translate, { fix, review, criteria, passed }: ReviewSequel): string {
  const round = review.metrics?.round;
  if (criteria !== undefined && round !== undefined) {
    return t(passed ? "plan_review_fix_passed" : "plan_review_fix_not_passed", fix.number, review.number, round, criteria.done, criteria.total);
  }
  return t(fix.status === "done" ? "plan_review_fix_done" : "plan_review_fix_going", fix.number, review.number);
}

/** A moment of a step: its time of today, and its day too for any other. */
export function momentText(language: string, at: number, now: number): string {
  const today = new Date(at).toDateString() === new Date(now).toDateString();
  return new Intl.DateTimeFormat(language, today ? { timeStyle: "short" } : { dateStyle: "medium", timeStyle: "short" }).format(at);
}

const TOKEN_KEYS = { input: "plan_tokens_input", output: "plan_tokens_output", cacheRead: "plan_tokens_cache_read", cacheWrite: "plan_tokens_cache_write" } as const;

/** What a step's agents spent, a row for each thing the engine gave; empty while none has ended. */
export function spendRows(t: Translate, language: string, step: PlanStep, catalog?: AgentCatalog): PlanDatum[] {
  const { metrics, usage } = step;
  if (metrics === undefined || metrics.agents === 0 || usage === undefined) return [];
  const number = new Intl.NumberFormat(language);
  const compact = new Intl.NumberFormat(language, { notation: "compact" });
  const id = metrics.agent ?? step.launch?.agent ?? step.agent;
  const options = catalog?.agents.find((agent) => agent.id === id)?.models;
  const models = [...new Set((usage.models ?? []).map((value) => modelName(options, value)))];
  const { counts, toldBy } = tokensTold(step);
  const told = counts.map(([kind, count]) => t(TOKEN_KEYS[kind], compact.format(count))).join(" · ");
  return [
    { kind: "agents", label: t("plan_data_agents"), value: [number.format(metrics.agents), ...models].join(" · ") },
    { kind: "agent_time", label: t("plan_step_agent_time"), value: stepDuration(t, usage.wallClockMs) },
    ...(usage.turns > 0 ? [{ kind: "turns" as const, label: t("plan_step_turns"), value: number.format(usage.turns) }] : []),
    {
      kind: "tokens",
      label: t("plan_tokens"),
      value: told === "" ? t("plan_tokens_untold") : toldBy === undefined ? told : `${told} (${t("plan_tokens_told_by", toldBy, metrics.agents)})`,
      help: t("plan_tokens_help"),
    },
    ...(usage.costMicroUsd === undefined ? [] : [{ kind: "cost" as const, label: t("plan_step_cost"), value: costText(language, usage.costMicroUsd), help: t("plan_total_cost_help") }]),
  ];
}
