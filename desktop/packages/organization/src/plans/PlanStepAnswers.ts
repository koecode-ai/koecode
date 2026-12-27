/*
 * Answering a stopped step, and giving a step up (the Mac's `PlanStopOffer` and `PlanStopForm`): what its box offers,
 * which is what the engine says it takes and no other, and what is sent and when. One answer is on its way at a time,
 * what the engine took is not sent again while the plan still lists the same stop, and what was written is kept until
 * the engine takes it, also while its field or the whole detail is closed.
 */
import { StateValue } from "@koe/koewire-client";
import { type ActionProblem, actionProblem, type ActionResult } from "@koe/state";
import { type PlanContract, type PlanStep, type PlanStop, type PlanStopAnswer, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { approvesContract } from "./PlanSteps";

/** What an answer without a text does to a stop: it goes on as it is, which reads differently for each reason. */
export type PlainAnswer = "approve_contract" | "accept" | "take_as_is" | "deliver_as_is" | "retry" | "retry_unanswered" | "go_on";

/** The answers offered for a stop. `plain`: letting it go on without a text, as what that does to it. */
export interface StopOffer {
  readonly plain?: PlainAnswer;
  readonly text: boolean;
}

function plainAnswer(stop: PlanStop): PlainAnswer {
  switch (stop.reason) {
    case "approval":
      return approvesContract(stop) ? "approve_contract" : "accept";
    case "rounds":
      return "take_as_is";
    case "ownership":
      return "deliver_as_is";
    case "cut_off":
    case "agent":
    case "git":
      return "retry";
    case "question":
    case "cannot":
    case "growth":
      return "retry_unanswered";
    default:
      return "go_on";
  }
}

/** An engine that does not tell its answers is offered all of them: it refuses the one it does not take, in its own words. */
export function offerOf(stop: PlanStop): StopOffer {
  const takes = (answer: PlanStopAnswer) => stop.answers === undefined || stop.answers.includes(answer);
  return { ...(takes("as_is") ? { plain: plainAnswer(stop) } : {}), text: takes("text") };
}

/** A contract is answered on what the detail shows of it: not before it is read, nor on a reading of the step as it was. */
function canGoOn(stop: PlanStop, contract: PlanContract | undefined): boolean {
  return !approvesContract(stop) || contract !== undefined;
}

/** What is being written for a step and what was sent of it. */
export interface StopForm {
  readonly draft: string;
  /** The field to write in is open, in place of the buttons. */
  readonly open: boolean;
  /** Something was sent and the engine has not answered yet. */
  readonly inFlight: boolean;
  /** What the engine took an answer or a skip for: the key of the stop, or of the step itself when it was not stopped. */
  readonly taken?: string;
}

export const EMPTY_FORM: StopForm = { draft: "", open: false, inFlight: false };

/** A value of KoeWire as a text that is the same when the value is: a plan loaded again brings its steps as new objects. */
export function wireKey(value: unknown): string {
  return JSON.stringify(value, (_key, item: unknown) => (item instanceof Map ? [...item.entries()] : typeof item === "bigint" ? String(item) : item)) ?? "";
}

const NOT_STOPPED = "not_stopped";
const keyOf = (stop: PlanStop | undefined) => (stop === undefined ? NOT_STOPPED : wireKey(stop));

/** A text is being written for `stop`: one that takes none is answered by its buttons, whatever was being written for another. */
export function isWriting(form: StopForm, stop: PlanStop): boolean {
  return form.open && offerOf(stop).text;
}

/** The field to write in can be opened: a contract is sent back once it is shown. */
export function canWrite(form: StopForm, stop: PlanStop, contract: PlanContract | undefined): boolean {
  return !form.inFlight && form.taken !== keyOf(stop) && offerOf(stop).text && canGoOn(stop, contract);
}

/** Whether `answer` can be sent for `stop` now. Going on as it is never sends what was written, so not while it is being written. */
export function canSend(form: StopForm, answer: "as_is" | "text", stop: PlanStop, contract: PlanContract | undefined): boolean {
  if (form.inFlight || form.taken === keyOf(stop) || !canGoOn(stop, contract)) return false;
  return answer === "text" ? isWriting(form, stop) && form.draft.trim() !== "" : offerOf(stop).plain !== undefined && !isWriting(form, stop);
}

/** Whether giving the step up can be sent now. */
export function canSkipNow(form: StopForm, step: PlanStep): boolean {
  return !form.inFlight && form.taken !== keyOf(step.stop);
}

/** The calls it makes: the app's {@link ClientDispatcher}. */
export interface StepCalls {
  request<P, R>(engineId: string, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
}

/** The answers to the steps of an engine's plans. It outlives each step's detail, and with it what was being written. */
export class PlanStepAnswers {
  /** The form of each step that has one, by the step's id. */
  readonly forms = new StateValue<ReadonlyMap<string, StopForm>>(new Map());
  /** The last answer or skip that was not done, and of which step, until it is dismissed or another is sent. */
  readonly problem = new StateValue<{ readonly stepId: string; readonly problem: ActionProblem } | null>(null);
  private readonly calls: StepCalls;
  private readonly engineId: string;

  constructor(calls: StepCalls, engineId: string) {
    this.calls = calls;
    this.engineId = engineId;
  }

  form(stepId: string): StopForm {
    return this.forms.value.get(stepId) ?? EMPTY_FORM;
  }

  /** Opens the field to write in, with what was written before. */
  write(step: PlanStep, contract: PlanContract | undefined): void {
    if (step.stop !== undefined && canWrite(this.form(step.id), step.stop, contract)) this.change(step.id, { open: true });
  }

  /** Back to the buttons, with what was written kept for the next time. */
  stopWriting(stepId: string): void {
    if (!this.form(stepId).inFlight) this.change(stepId, { open: false });
  }

  draft(stepId: string, draft: string): void {
    this.change(stepId, { draft });
  }

  /** Answers the stop of `step`, with what is written or as it is. `contract`: the one its detail shows. */
  async answer(planId: string, step: PlanStep, answer: "as_is" | "text", contract: PlanContract | undefined): Promise<void> {
    const form = this.form(step.id);
    if (step.stop === undefined || !canSend(form, answer, step.stop, contract)) return;
    const params = { planId, stepId: step.id, ...(answer === "text" ? { answer: form.draft.trim() } : {}) };
    await this.send(step, () => this.calls.request(this.engineId, RpcMethods.PlanAnswerStep, params));
  }

  /** Gives the step up. */
  async skip(planId: string, step: PlanStep): Promise<void> {
    if (!canSkipNow(this.form(step.id), step)) return;
    await this.send(step, () => this.calls.request(this.engineId, RpcMethods.PlanSkipStep, { planId, stepId: step.id }));
  }

  dismissProblem(): void {
    this.problem.set(null);
  }

  private async send(step: PlanStep, call: () => Promise<ActionResult<unknown>>): Promise<void> {
    this.change(step.id, { inFlight: true });
    this.problem.set(null);
    try {
      const problem = actionProblem(await call());
      // A refusal leaves what was written, to send it again.
      if (problem === null) this.change(step.id, { draft: "", open: false, taken: keyOf(step.stop) });
      else this.problem.set({ stepId: step.id, problem });
    } finally {
      this.change(step.id, { inFlight: false });
    }
  }

  private change(stepId: string, change: Partial<StopForm>): void {
    this.forms.set(new Map(this.forms.value).set(stepId, { ...this.form(stepId), ...change }));
  }
}
