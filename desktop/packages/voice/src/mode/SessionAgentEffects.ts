import {
  type ActionResult,
  type ClientState,
  type PermissionDecision,
  type SessionRef,
  currentQuestion,
  isQuestion,
  parseRefKey,
  refKey,
  actionProblem,
} from "@koe/state";
import type { PendingPermission, QuestionItem } from "@koecode/koewire";
import type { AgentEffects } from "../adapter/AgentEffects";
import type { VoiceLoop } from "../adapter/VoiceLoop";
import { SpokenAnswers } from "../answer/SpokenAnswers";
import type { VoiceController } from "../fsm/VoiceController";
import { VoiceEvent } from "../fsm/VoiceEvent";
import type { VoiceAgent } from "./VoiceAgent";
import { VoiceError } from "./VoiceError";
import { VoiceModeLog } from "./VoiceModeLog";
import type { SpokenPhrases } from "./VoicePhrases";
import { VoiceSessionReader } from "./VoiceSessionReader";

export interface SessionAgentEffectsOptions {
  readonly agent: VoiceAgent;
  /** The sessions of every engine, as they are now. */
  readonly state: () => ClientState;
  /** The session of each machine (null once it is gone). */
  readonly refOf: (controller: VoiceController) => SessionRef | null;
  readonly phrases: SpokenPhrases;
  /** The voice's language as BCP 47 (`es-ES`), for `voice` and the answer words. */
  readonly language: () => string;
  /** Reads a text aloud outside the machine's effects (the adapter's TTS queue). */
  readonly speak: (text: string) => void;
  /** A failure for the voice bar. */
  readonly report: (error: VoiceError) => void;
  /** The voice loop: an event for a machine is posted to it, never sent from inside its effect. */
  readonly loop: VoiceLoop;
  readonly log?: VoiceModeLog;
}

/** Part `index` of the question `requestId`. */
interface Part {
  readonly requestId: string;
  readonly index: number;
}

/**
 * The agent half of voice (Swift's `VoiceServicesAdapter`, its agent effects, and the callbacks
 * `VoiceServicesContainer` wired to the session): what a session's voice machine asks of its session goes to the
 * {@link VoiceAgent}, the app's dispatcher.
 *
 * - **Sending.** The dictated phrase goes with `voice {language}`, the voice's language, through the dispatcher's send
 *   queue (a prompt dictated while its engine is down waits there like a typed one, and a retry keeps `voice`).
 *   While the session waits for a permission or a question nothing dictated is sent: it stays in the text field.
 * - **Permissions and questions.** An answer goes only to the prompt the user heard, by its `request_id`, and only
 *   while the session still waits on it; one already answered is never answered again (the chat card tapped with voice on, or the last part of a question). A spoken answer is read by
 *   {@link processPermissionTranscription}: «yes», «no», «always», or an option of a question by its number or label
 *   ({@link SpokenAnswers}). It answers the part of the question that was read, whatever part the engine is at; the
 *   machine then asks the next one (`NextQuestionPart`).
 * - **Failures** go to `report`, for the voice bar. A prompt whose answer the engine did not take is asked again while the
 *   session still waits on it ({@link answerNotTaken}), whoever gave the answer.
 *
 * Voice loop, like the controllers: an event for a machine is posted, never sent from inside its effect.
 *
 * Android's `voice/AgentEffectsImpl.kt`.
 */
export class SessionAgentEffects implements AgentEffects {
  private readonly options: SessionAgentEffectsOptions;
  private readonly log: VoiceModeLog;
  /** The prompt of each session already answered from here, by its identity (key: `refKey`): never answered twice. */
  private readonly answered = new Map<string, string>();
  /** The part each session's question asks (key: `refKey`). It can be ahead of the session's own: the engine tells an answer later. */
  private readonly parts = new Map<string, Part>();

  constructor(options: SessionAgentEffectsOptions) {
    this.options = options;
    this.log = options.log ?? VoiceModeLog.NONE;
  }

  sendToAgent(controller: VoiceController, text: string): void {
    const ref = this.options.refOf(controller);
    if (ref === null) return;
    const id = this.options.agent.send(ref, text, { language: this.options.language() });
    const finished = (messageId: string | null) => {
      if (messageId === null) {
        this.post(() => controller.send(VoiceEvent.PromptNotSent));
        if (!(id instanceof Promise)) this.options.report(VoiceError.action({ kind: "unavailable" }));
      } else this.log.log("voice_sent", { engine_id: ref.engineId, session_id: ref.sessionId, message_id: messageId });
    };
    if (id instanceof Promise) void id.then(finished, () => finished(null));
    else finished(id);
  }

  keepDictation(controller: VoiceController, text: string): void {
    const ref = this.options.refOf(controller);
    if (ref === null) return;
    this.options.agent.keepDictation(ref, text);
    this.log.log("voice_dictation_kept", { engine_id: ref.engineId, session_id: ref.sessionId });
  }

  sendPermissionResponse(controller: VoiceController, granted: boolean, always: boolean, requestId: string | null): void {
    const ref = this.options.refOf(controller);
    if (ref === null) return;
    const pending = this.pendingFor(ref, requestId);
    if (pending === null || this.answered.get(refKey(ref)) === pending.requestId) {
      // Answered meanwhile (here, in the chat, on another device): nothing to send.
      this.log.log("voice_permission_skipped", { engine_id: ref.engineId, session_id: ref.sessionId, granted });
      return;
    }
    let decision: PermissionDecision;
    if (!granted) decision = "deny";
    // A question's options are chosen with question.answer; «allow» does not answer it.
    else if (isQuestion(pending)) return;
    else decision = always && pending.allowAlways ? "allow_always" : "allow";
    this.answered.set(refKey(ref), pending.requestId);
    this.perform(this.options.agent.answerPermission(ref, pending.requestId, decision), () => this.answerNotTaken(ref, controller, pending.requestId, null));
  }

  processPermissionTranscription(controller: VoiceController, text: string): void {
    const ref = this.options.refOf(controller);
    if (ref === null) return;
    // The machine may hear of another prompt before the answer posted here reaches it.
    const asked = controller.context.value.pendingPermissionRequestId;
    const pending = this.pendingFor(ref, asked);
    const current = pending === null ? null : this.partAsked(ref, pending);
    if (pending !== null && current !== null) {
      if (this.answered.get(refKey(ref)) === pending.requestId) {
        // Its last part was answered on the card while the user spoke.
        this.post(() => controller.send(VoiceEvent.PermissionAnswerSent(true, pending.requestId)));
        return;
      }
      const index = this.partOf(ref, pending);
      const labels = current.options.map((option) => option.label);
      const reply = SpokenAnswers.interpretQuestion(text, labels, this.options.language(), index > 0);
      switch (reply.kind) {
        case "Option":
          this.partAnswered(controller, ref, pending, index);
          this.perform(this.options.agent.answerQuestion(ref, pending.requestId, index, reply.index), () =>
            this.answerNotTaken(ref, controller, pending.requestId, index),
          );
          break;
        case "Cancel":
          this.post(() => controller.send(VoiceEvent.UserRespondedPermission(false, false, asked)));
          break;
        case "NotUnderstood":
          this.options.speak(this.options.phrases.question(current.question, labels));
          break;
      }
      return;
    }
    const allowAlways = pending?.allowAlways ?? true;
    const reply = SpokenAnswers.interpretPermission(text, this.options.language(), allowAlways);
    switch (reply.kind) {
      case "Granted":
        this.post(() => controller.send(VoiceEvent.UserRespondedPermission(true, reply.always, asked)));
        break;
      case "Denied":
        this.post(() => controller.send(VoiceEvent.UserRespondedPermission(false, false, asked)));
        break;
      case "NotUnderstood":
        if (controller.context.value.pendingPermissionTool !== null) {
          this.options.speak(this.options.phrases.permissionNotUnderstood(allowAlways));
        }
        break;
    }
  }

  /** A card already sent the answer to `ref`'s prompt `requestId`: nothing the user says answers it again. */
  permissionAnsweredByTouch(ref: SessionRef, requestId: string): void {
    this.answered.set(refKey(ref), requestId);
  }

  /**
   * Part `index` of the question `requestId` was answered by touch (the chat's card; the answer is already sent). If it
   * is the one `controller` asks: as when spoken, the next part is read or, the last one, the machine moves on. What the user is saying meanwhile
   * was for that part, so it answers no other.
   */
  questionAnsweredByTouch(controller: VoiceController, requestId: string, index: number): void {
    const ref = this.options.refOf(controller);
    if (ref === null || controller.context.value.pendingPermissionRequestId !== requestId) return;
    const pending = this.pendingFor(ref, requestId);
    if (pending !== null && isQuestion(pending)) this.partAnswered(controller, ref, pending, index);
  }

  /**
   * The engine did not take the answer to `ref`'s prompt `requestId` (`part` of it, for a question's), spoken or tapped:
   * the prompt is as not answered, and if the session still waits on it, `controller`, its machine, which had moved on,
   * asks it again. A machine that still holds it (the tap never moved it) goes on as it was.
   */
  answerNotTaken(ref: SessionRef, controller: VoiceController | null, requestId: string, part: number | null): void {
    const key = refKey(ref);
    if (this.answered.get(key) === requestId) this.answered.delete(key);
    const pending = this.pendingFor(ref, requestId);
    if (pending === null) return;
    // Back to the part not taken, unless the engine is past it.
    const known = this.parts.get(key);
    const index = Math.max(part ?? 0, pending.question?.currentIndex ?? 0);
    const wentOn = part !== null && known?.requestId === requestId && known.index > index;
    if (wentOn) this.parts.set(key, { requestId, index });
    if (controller === null) return;
    if (controller.context.value.isWaitingPermission) {
      if (wentOn) controller.send(VoiceEvent.NextQuestionPart(requestId));
      return;
    }
    const asked = VoiceSessionReader.request(this.options.state().session(ref));
    if (asked !== null) controller.send(asked);
  }

  /**
   * `controller`'s session changed: if its question is at a later part than the one voice asks (answered on another
   * device), voice asks that one.
   */
  followQuestion(controller: VoiceController): void {
    const ref = this.options.refOf(controller);
    if (ref === null) return;
    const key = refKey(ref);
    const pending = this.options.state().session(ref)?.pendingPermission;
    if (pending?.question === undefined) {
      this.parts.delete(key);
      return;
    }
    const at: Part = { requestId: pending.requestId, index: pending.question.currentIndex };
    const known = this.parts.get(key);
    const isSame = known?.requestId === at.requestId;
    if (isSame && known.index >= at.index) return;
    this.parts.set(key, at);
    if (isSame) controller.send(VoiceEvent.NextQuestionPart(at.requestId));
  }

  /**
   * Forgets the prompts answered from here that their session no longer waits on (`state`, a new state of the
   * sessions): the same prompt asked again later (an engine that starts over, a reconnection that lost the answer) is
   * answered anew instead of being taken for the one already answered.
   */
  forgetGone(state: ClientState): void {
    for (const [key, identity] of this.answered) {
      const ref = parseRefKey(key);
      const pending = ref === null ? undefined : state.session(ref)?.pendingPermission;
      if (pending === undefined || pending.requestId !== identity) this.answered.delete(key);
    }
  }

  cancelAgentOperation(controller: VoiceController): void {
    const ref = this.options.refOf(controller);
    if (ref === null) return;
    this.perform(this.options.agent.cancel(ref));
  }

  /** The bar follows the machine's state, not these messages. */
  notifyLiveActivity(_controller: VoiceController, _state: string, _message: string | null): void {}

  showError(_controller: VoiceController, message: string): void {
    this.options.report(VoiceError.message(message));
  }

  permissionPrompt(controller: VoiceController, tool: string, allowAlways: boolean): string {
    const ref = this.options.refOf(controller);
    const pending = ref === null ? undefined : this.options.state().session(ref)?.pendingPermission;
    const current = ref === null || pending === undefined ? null : this.partAsked(ref, pending);
    if (current !== null) {
      return this.options.phrases.question(
        current.question,
        current.options.map((option) => option.label),
      );
    }
    return this.options.phrases.permissionPrompt(tool, allowAlways);
  }

  compactingMessage(_controller: VoiceController): string {
    return this.options.phrases.compacting();
  }

  /** The part the question `pending` of `ref` asks. */
  private partOf(ref: SessionRef, pending: PendingPermission): number {
    const at = pending.question?.currentIndex ?? 0;
    const known = this.parts.get(refKey(ref));
    return known?.requestId === pending.requestId ? Math.max(at, known.index) : at;
  }

  /** What that part asks; null when `pending` is no question. */
  private partAsked(ref: SessionRef, pending: PendingPermission): QuestionItem | null {
    if (!isQuestion(pending)) return null;
    return pending.question?.questions[this.partOf(ref, pending)] ?? currentQuestion(pending);
  }

  /** Part `index` of `ref`'s question was answered: the next part is asked, or the question is done. */
  private partAnswered(controller: VoiceController, ref: SessionRef, pending: PendingPermission, index: number): void {
    // An earlier part, tapped again before its card moved on.
    if (index < this.partOf(ref, pending)) return;
    if (index + 1 >= (pending.question?.questions.length ?? 0)) {
      // The last part: the question is answered, the machine moves on.
      this.answered.set(refKey(ref), pending.requestId);
      this.post(() => controller.send(VoiceEvent.PermissionAnswerSent(true, pending.requestId)));
    } else {
      this.parts.set(refKey(ref), { requestId: pending.requestId, index: index + 1 });
      this.post(() => controller.send(VoiceEvent.NextQuestionPart(pending.requestId)));
    }
  }

  /**
   * The prompt `ref` waits on, if it is still `requestId`. Another prompt (the first one answered elsewhere and a new
   * one come) is not answered with what the user said to the first.
   */
  private pendingFor(ref: SessionRef, requestId: string | null): PendingPermission | null {
    const pending = this.options.state().session(ref)?.pendingPermission;
    return pending !== undefined && pending.requestId === requestId ? pending : null;
  }

  /** Waits for `call` off the voice loop; what went wrong is reported, and `refused` runs on the voice loop. */
  private perform(call: Promise<ActionResult<void>>, refused: () => void = () => {}): void {
    const failed = (error: VoiceError) => {
      this.options.report(error);
      this.post(refused);
    };
    void call.then(
      (result) => {
        const problem = actionProblem(result);
        if (problem !== null) failed(VoiceError.action(problem));
      },
      () => failed(VoiceError.action({ kind: "failed" })),
    );
  }

  private post(task: () => void): void {
    this.options.loop.post(task);
  }
}

