import type { PermissionPrompt, VoiceContext, VoiceSessionSnapshot } from "./VoiceContext";
import { VoiceEffect, voiceEffectEquals, voiceEffectShortName } from "./VoiceEffect";
import { VoiceEvent, type VoiceEventOf } from "./VoiceEvent";
import { VoiceState } from "./VoiceState";

const {
  CancelAgentOperation,
  ConfigureVadForPermission,
  ConfigureVadNormal,
  InitializeServices,
  MarkMessageSent,
  MarkProcessingStarted,
  PauseAllServices,
  PauseTts,
  PauseVad,
  PlayReadyTone,
  PlaySentTone,
  PlayToolTone,
  ProcessPermissionTranscription,
  ResumeTts,
  ResumeVad,
  KeepDictation,
  SendPermissionResponse,
  SendToAgent,
  ShowError,
  SpeakCompactingMessage,
  SpeakPermissionPrompt,
  SpeakResponse,
  StartProcessingFeedback,
  StartVad,
  StopAllServices,
  StopProcessingFeedback,
  StopTts,
  TranscribeAudio,
} = VoiceEffect;
const { AwaitingPermission, Capturing, Inactive, Initializing, ListeningReady, Speaking, Transcribing, WaitingForAgent } =
  VoiceState;

/** A context change of a transition. */
export type VoiceContextUpdate = (context: VoiceContext) => VoiceContext;

/**
 * The outcome of a transition (Swift's `TransitionResult`): the new state, the effects to run in order and the context
 * change, if any. Equal by state and effects ({@link equals}), as Swift's `==`: the context change is a function and
 * does not take part.
 *
 * Android's `VoiceTransition` of `fsm/VoiceTransitions.kt`.
 */
export class VoiceTransition {
  readonly newState: VoiceState;
  readonly effects: readonly VoiceEffect[];
  readonly contextUpdate: VoiceContextUpdate | null;

  constructor(newState: VoiceState, effects: readonly VoiceEffect[] = [], contextUpdate: VoiceContextUpdate | null = null) {
    this.newState = newState;
    this.effects = effects;
    this.contextUpdate = contextUpdate;
  }

  equals(other: unknown): boolean {
    return (
      other instanceof VoiceTransition &&
      this.newState === other.newState &&
      this.effects.length === other.effects.length &&
      this.effects.every((effect, index) => voiceEffectEquals(effect, other.effects[index]!))
    );
  }

  toString(): string {
    return `VoiceTransition(${this.newState.rawValue}, [${this.effects.map(voiceEffectShortName).join(", ")}])`;
  }
}

/** Shorthand for the table's cases. */
function goTo(newState: VoiceState, effects: readonly VoiceEffect[] = [], update: VoiceContextUpdate | null = null): VoiceTransition {
  return new VoiceTransition(newState, effects, update);
}

function chaining(result: VoiceTransition, extra: VoiceContextUpdate): VoiceTransition {
  const update = result.contextUpdate;
  return new VoiceTransition(result.newState, result.effects, (context) => extra(update ? update(context) : context));
}

const identity: VoiceContextUpdate = (context) => context;

/**
 * A case that matched: its transition, or null when it ignores the event (no later case is tried). Kotlin's private
 * value class `Matched`.
 */
interface Matched {
  readonly transition: VoiceTransition | null;
}

function matched(transition: VoiceTransition | null): Matched {
  return { transition };
}

/** States `AudioInterrupted` leaves as they are. */
const INTERRUPTIBLE_IN_PLACE: ReadonlySet<VoiceState> = new Set([
  Initializing,
  Transcribing,
  WaitingForAgent,
  Speaking,
  AwaitingPermission,
]);

/** States `AudioRecovered` leaves as they are. */
const RECOVERABLE_IN_PLACE: ReadonlySet<VoiceState> = new Set([Initializing, Transcribing, WaitingForAgent, Speaking]);

/** The tool of the session's pending permission, when it has one (Swift's `isWaitingPermission, let tool`). */
function pendingTool(session: VoiceSessionSnapshot): string | null {
  return session.isWaitingPermission ? session.pendingPermissionTool : null;
}

/**
 * Reads the prompt of the permission for `tool` after `lead`; its end leads to awaitingPermission. While a call or
 * another app has the audio it waits there, unheard, until `AudioRecovered`.
 */
function speakPermissionPrompt(
  session: VoiceSessionSnapshot,
  tool: string,
  requestId: string | null,
  toolUseId: string | null,
  allowAlways: boolean,
  lead: readonly VoiceEffect[] = [],
  extra: VoiceContextUpdate = identity,
): VoiceTransition {
  const asked = (prompt: PermissionPrompt): VoiceContextUpdate => (it) => extra(it).withPermission(true, tool, requestId, toolUseId, prompt);
  if (session.isAudioInterrupted) return new VoiceTransition(AwaitingPermission, [...lead, ConfigureVadForPermission], asked("unheard"));
  return new VoiceTransition(Speaking, [...lead, ConfigureVadForPermission, SpeakPermissionPrompt(tool, allowAlways)], asked("reading"));
}

/** The user silenced Koe with a permission pending: its tone, then the answer is listened for. */
function backToPendingPermission(context: VoiceContext): VoiceTransition {
  return goTo(AwaitingPermission, [StopTts, ConfigureVadForPermission, PlayReadyTone], (it) =>
    it.withPermission(true, context.pendingPermissionTool, context.pendingPermissionRequestId, context.pendingPermissionToolUseId, "heard"),
  );
}

/** `speaking` + `ttsFinishedSpeaking` (also reached by `ttsCut` and `ttsFailed`, but for a prompt: {@link Case.speechCut}). */
function speakingFinished(context: VoiceContext, session: VoiceSessionSnapshot): VoiceTransition {
  const tool = context.pendingPermissionTool;
  if (context.isWaitingPermission && tool !== null) {
    const requestId = context.pendingPermissionRequestId;
    const toolUseId = context.pendingPermissionToolUseId;
    // Speaker muted: straight to awaitingPermission with the VAD on.
    if (session.isSpeakerMuted) {
      return goTo(AwaitingPermission, [ConfigureVadForPermission, ResumeVad], (it) =>
        it.withPermission(true, tool, requestId, toolUseId, "heard"),
      );
    }
    // The prompt was not read yet: read it and stay speaking.
    if (context.permissionPrompt === "unheard") {
      return speakPermissionPrompt(session, tool, requestId, toolUseId, session.pendingPermissionAllowAlways);
    }
    // The prompt was read: play the tone and stay speaking.
    return goTo(Speaking, [PlayReadyTone], (it) => it.withPermissionPrompt("heard"));
  }
  // The agent still working: wait for more replies (except in a background turn: that one is not waited for, the user
  // is listened to).
  if (session.isProcessing && !context.isBackgroundTurn) {
    return goTo(WaitingForAgent, [PauseVad, StartProcessingFeedback]);
  }
  // Stay speaking while the ready tone sounds; the VAD opens when it ends (readyToneCompleted).
  return goTo(Speaking, [PlayReadyTone]);
}

/**
 * `speaking` + `UserSkippedTts`, and a barge-in that asked Koe to be quiet, with no permission left to read: the one
 * pending, the agent's next reply, or listening.
 */
function ttsSkipped(context: VoiceContext, session: VoiceSessionSnapshot): VoiceTransition {
  // A pending permission: awaitingPermission.
  if (context.isWaitingPermission) return backToPendingPermission(context);
  // The agent still working: wait for more replies.
  if (session.isProcessing && !context.isBackgroundTurn) {
    return goTo(WaitingForAgent, [StopTts, PauseVad, StartProcessingFeedback]);
  }
  // The VAD resumes when the tone ends (readyToneCompleted).
  return goTo(ListeningReady, [StopTts, PlayReadyTone]);
}

/** A barge-in that was not the user (Koe's echo, a filler): Koe goes on from where it was held. */
function bargeInResumed(): VoiceTransition {
  return goTo(Speaking, [ResumeTts], (it) => it.withBargeIn(false));
}

/**
 * A barge-in's utterance that leaves capturing/transcribing any other way than {@link bargeInResumed} ends Koe's
 * held speech: the user took the floor.
 */
function endingBargeIn(context: VoiceContext, result: VoiceTransition): VoiceTransition {
  if (!context.isBargeIn || result.newState === Capturing || result.newState === Transcribing) return result;
  const handled = result.effects.some((effect) => effect.kind === "StopTts" || effect.kind === "ResumeTts");
  const ended = chaining(result, (it) => it.withBargeIn(false));
  return handled ? ended : new VoiceTransition(ended.newState, [StopTts, ...ended.effects], ended.contextUpdate);
}

/**
 * `speaking`/`awaitingPermission` + an answer to a permission, sent here if it did not go yet. Ignored when that
 * permission is no longer the one pending: another one may have replaced it since the user heard it.
 */
function permissionAnswered(event: VoiceEventOf<"UserRespondedPermission" | "PermissionAnswerSent">, context: VoiceContext): Matched {
  if (!context.isWaitingPermission || event.requestId !== context.pendingPermissionRequestId) return matched(null);
  const send = event.kind === "UserRespondedPermission" ? [SendPermissionResponse(event.granted, event.granted && event.always, event.requestId)] : [];
  if (event.granted) {
    // Granted: the agent is about to work.
    return matched(
      goTo(WaitingForAgent, [StopTts, PlaySentTone, ConfigureVadNormal, PauseVad, ...send, StartProcessingFeedback], (it) =>
        it.withPermission(false, null).withProcessing(true),
      ),
    );
  }
  // Denied: straight to listening. Not waitingForAgent: its userCancelled would send a second Escape.
  return matched(
    goTo(ListeningReady, [StopTts, PlaySentTone, ConfigureVadNormal, ...send, PlayReadyTone], (it) => it.withPermission(false, null)),
  );
}

/** The tool that asked for the permission finished: the permission was granted from the terminal. */
function permissionAnsweredFromTerminal(): VoiceTransition {
  return goTo(WaitingForAgent, [StopTts, ConfigureVadNormal, PauseVad, StartProcessingFeedback], (it) =>
    it.withPermission(false, null).withProcessing(true),
  );
}

/**
 * Whether `event` is the end of the tool whose permission is pending: by tool use id when both have one, else by tool
 * name when the permission has no id (providers without tool use ids).
 */
function finishedToolIsPending(event: VoiceEventOf<"ToolFinished">, context: VoiceContext): boolean {
  const pendingId = context.pendingPermissionToolUseId;
  const finishedId = event.toolUseId;
  if (pendingId !== null && finishedId !== null) return pendingId === finishedId;
  if (pendingId === null) return event.tool === context.pendingPermissionTool;
  return false;
}

/** What a case reads: the event in its state, the context, and the session with the mutes (Kotlin's `Case`). */
class Case {
  readonly state: VoiceState;
  readonly event: VoiceEvent;
  readonly context: VoiceContext;
  readonly session: VoiceSessionSnapshot;

  constructor(state: VoiceState, event: VoiceEvent, context: VoiceContext, session: VoiceSessionSnapshot) {
    this.state = state;
    this.event = event;
    this.context = context;
    this.session = session;
  }

  get isMicMuted(): boolean {
    return this.session.isMicMuted;
  }

  get isSpeakerMuted(): boolean {
    return this.session.isSpeakerMuted;
  }

  ofState(): Matched | null {
    switch (this.state) {
      case Inactive:
        return this.inactive();
      case Initializing:
        return this.initializing();
      case ListeningReady:
        return this.listeningReady();
      case Capturing:
        return this.capturing();
      case Transcribing:
        return this.transcribing();
      case WaitingForAgent:
        return this.waitingForAgent();
      case Speaking:
        return this.speaking();
      case AwaitingPermission:
        return this.awaitingPermission();
      default:
        // VoiceState.Error: only the cases for any state.
        return null;
    }
  }

  /** The held replies, while the user has the floor: checked before each state's own cases. */
  heldReplies(): Matched | null {
    const { state, event, context } = this;
    if (event.kind === "BackgroundTurnStarted" && state.userHasFloor && !context.isSuspended) {
      // A suspended controller holds nothing: its user is in another session, and on return the adapter's auto-read
      // reads the last unheard reply once. Holding as well read it twice.
      return matched(goTo(state, [], (it) => it.withBackgroundTurnStarted()));
    }

    if (
      (state === ListeningReady && event.kind === "AgentProcessingStarted" && context.isBackgroundTurn) ||
      (state === Transcribing && event.kind === "AgentProcessingStarted")
    ) {
      // A background turn never takes the mic; while transcribing, the user's own message is about to go out.
      return matched(goTo(state, [], (it) => it.withProcessing(true)));
    }

    if (event.kind === "AgentResponseReceived" && state.userHasFloor) {
      const text = event.text;
      if (context.isSuspended) return matched(goTo(state, [], (it) => it.withAgentResponse(text)));
      // Only the final reply of a background turn is read; any other reply waits until the user is quiet.
      if (context.isBackgroundTurn) return matched(goTo(state, [], (it) => it.withBackgroundTurnResponse(text)));
      return matched(goTo(state, [], (it) => it.withAgentResponse(text).withHeldResponse(text)));
    }

    if (event.kind === "AgentProcessingFinished" && state.userHasFloor) {
      return matched(
        goTo(state, [], (it) => {
          const finished = it.withProcessing(false);
          return finished.isBackgroundTurn ? finished.withBackgroundTurnEnded() : finished;
        }),
      );
    }

    if (state === ListeningReady && event.kind === "HeldResponsesFlushDue") {
      if (!context.hasUnsentNotice && context.heldResponses.length === 0) return matched(null);
      if (this.isSpeakerMuted) return matched(goTo(ListeningReady, [], (it) => it.withoutHeldResponses()));
      // ttsStartedSpeaking takes the machine to speaking; the TTS queues the replies and reads them in order.
      return matched(
        new VoiceTransition(ListeningReady, [PauseVad, ...(context.hasUnsentNotice ? [VoiceEffect.SpeakUnsentNotice] : []), ...context.heldResponses.map((text) => SpeakResponse(text))], (it) =>
          it.withoutHeldResponses(),
        ),
      );
    }

    if (state === ListeningReady && event.kind === "TtsFailed") {
      // The held replies' speak failed before sounding: give the mic back.
      return matched(goTo(ListeningReady, [ResumeVad]));
    }

    if ((state === Capturing || state === Transcribing) && event.kind === "UserPromptSubmitted") {
      // A prompt that is not this dictation (one typed elsewhere, or the ack of an earlier voice message the CLI took
      // from its queue): the capture goes on.
      return matched(goTo(state, [], (it) => it.withProcessing(true)));
    }

    if ((state === Capturing || state === Transcribing) && event.kind === "ToolStarted") return matched(null);

    if (state === ListeningReady && event.kind === "ToolStarted" && context.isBackgroundTurn) return matched(null);

    if (state === ListeningReady && event.kind === "AgentCompactingStarted" && context.isBackgroundTurn) {
      return matched(goTo(ListeningReady, [], (it) => it.withCompacting(true)));
    }

    if (state === ListeningReady && event.kind === "AgentCompactingFinished" && context.isBackgroundTurn) {
      return matched(goTo(ListeningReady, [], (it) => it.withCompacting(false)));
    }

    if (state === Speaking && event.kind === "AgentResponseReceived" && context.isBackgroundTurn) {
      // Reading held replies while another background turn runs.
      const text = event.text;
      return matched(goTo(Speaking, [], (it) => it.withBackgroundTurnResponse(text)));
    }

    if (state === Speaking && event.kind === "AgentProcessingFinished" && context.isBackgroundTurn) {
      return matched(goTo(Speaking, [], (it) => it.withProcessing(false).withBackgroundTurnEnded()));
    }
    return null;
  }

  /** Voice off. */
  inactive(): Matched | null {
    const { event } = this;
    // A suspend while initializing went inactive suspended: turning voice on starts afresh.
    if (event.kind === "UserActivatedVoice") {
      return matched(goTo(Initializing, [InitializeServices], (it) => it.withSuspended(false)));
    }

    // Session ready but voice off: nothing to update, the session is read directly.
    if (event.kind === "SessionReady") return matched(goTo(Inactive));

    // Mute toggles are ignored while voice is off (their buttons are not reachable).
    if (event.kind === "UserToggledMute" || event.kind === "UserToggledSpeakerMute") return matched(null);
    return null;
  }

  /** Loading the services and playing the ready tone. */
  initializing(): Matched | null {
    const { event } = this;
    // Stay and play the tone; the VAD starts when it ends (readyToneCompleted).
    if (event.kind === "ServicesReady") return matched(goTo(Initializing, [PlayReadyTone]));

    // The tone ended: catch up with the session, the VAD started (deaf until the machine opens it).
    if (event.kind === "ReadyToneCompleted") {
      return matched(
        this.catchUpWithSession({
          lead: [StartVad],
          processing: [StartVad, PauseVad, StartProcessingFeedback],
          idle: goTo(ListeningReady, [StartVad, ResumeVad]),
        }),
      );
    }

    if (event.kind === "InitializationFailed") {
      const error = event.error;
      return matched(goTo(VoiceState.Error, [ShowError(error)], (it) => it.withError(error)));
    }

    if (event.kind === "UserDeactivatedVoice") return matched(goTo(Inactive, [StopAllServices]));

    // The mute is already in the snapshot. No effects while initializing (the VAD is not active yet).
    if (event.kind === "UserToggledMute") return matched(goTo(Initializing));

    // Suspended while initializing: go inactive so the (async) ready tone does not move the state on. The adapter
    // records whether voice was on before the suspend, so handing voice over still works.
    if (event.kind === "SessionSuspended") return matched(goTo(Inactive, [], (it) => it.withSuspended(true)));

    if (event.kind === "SessionResumed") return matched(goTo(Initializing, [], (it) => it.withSuspended(false)));
    return null;
  }

  /** Listening, the VAD open. */
  listeningReady(): Matched | null {
    const { event } = this;
    // For when listeningReady is reached with a tone pending.
    if (event.kind === "ReadyToneCompleted") return matched(goTo(ListeningReady, [StartVad, ResumeVad]));

    if (event.kind === "SpeechStarted") return matched(goTo(Capturing, [], (it) => it.withUtterance(false)));

    // The snapshot already has the new mute.
    if (event.kind === "UserToggledMute") {
      return matched(this.isMicMuted ? goTo(ListeningReady, [PauseVad]) : goTo(ListeningReady, [ResumeVad]));
    }

    if (event.kind === "UserDeactivatedVoice") return matched(goTo(Inactive, [StopAllServices]));

    // The agent started: pause the VAD and start watching the silence.
    if (event.kind === "AgentProcessingStarted") {
      return matched(
        goTo(WaitingForAgent, [PauseVad, MarkProcessingStarted, StartProcessingFeedback], (it) =>
          it.withNewTurn(),
        ),
      );
    }

    // TTS started without going through waitingForAgent (the auto-read when coming back to a session with an unheard
    // reply). Without it the mic stayed open capturing the TTS itself and the UI offered no skip.
    if (event.kind === "TtsStartedSpeaking") return matched(goTo(Speaking, [PauseVad]));

    if (event.kind === "AgentRequestedPermission") {
      return matched(this.permissionRequested(event, [PauseVad], [ConfigureVadForPermission]));
    }

    if (event.kind === "AgentCompactingStarted") {
      return matched(
        new VoiceTransition(WaitingForAgent, [PauseVad, ...(this.isSpeakerMuted ? [] : [SpeakCompactingMessage])], (it) =>
          it.withCompacting(true),
        ),
      );
    }

    // The session ended (a clear): voice stays on for the new session, which may come at once.
    if (event.kind === "SessionEnded") {
      return matched(goTo(ListeningReady, [], (it) => it.withProcessing(false).withAgentResponse(null)));
    }

    if (event.kind === "SessionSuspended") return matched(goTo(ListeningReady, [PauseVad], (it) => it.withSuspended(true)));

    // Resumed: catch up with the session.
    if (event.kind === "SessionResumed") {
      return matched(
        this.catchUpWithSession({
          processing: [PauseVad, StartProcessingFeedback],
          idle: goTo(ListeningReady, [PlayReadyTone, ResumeVad], (it) => it.withSuspended(false)),
          extra: (it) => it.withSuspended(false),
        }),
      );
    }
    return null;
  }

  /** An utterance under way. */
  capturing(): Matched | null {
    const { event, context } = this;
    if (event.kind === "SpeechEnded") return matched(goTo(Transcribing, [PauseVad, TranscribeAudio(event.audio)]));

    // The speech was dropped: listen again, silently, with the VAD still open; a permission prompt the dictation held
    // back is read now, one already read is listened for again. A barge-in that came to nothing lets Koe go on.
    if (event.kind === "SpeechDiscarded") {
      if (context.isBargeIn) return matched(bargeInResumed());
      if (!context.isWaitingPermission) return matched(goTo(ListeningReady));
      return matched(context.permissionPrompt === "heard" ? goTo(AwaitingPermission) : this.askHeldPermission());
    }

    // Muted while capturing: drop the capture and pause the VAD; a permission it held back is read.
    if (event.kind === "UserToggledMute") return matched(this.utteranceDropped());

    if (event.kind === "UserDeactivatedVoice") return matched(goTo(Inactive, [StopAllServices]));

    // Cancel the capture; the VAD resumes when the tone ends. A pending permission is denied if it was heard.
    if (event.kind === "UserCancelled") return matched(this.cancelledWhileTalking());

    // A permission asked mid-utterance: keep it without cutting the capture. When it ends (speechEnded → transcribing
    // → transcriptionCompleted) the prompt is read: the text is no answer to something the user had not heard, and goes
    // to the text field. Dropped, the agent would wait forever.
    if (event.kind === "AgentRequestedPermission") return matched(this.permissionHeldDuringDictation(event.tool));

    // Suspended while capturing: the audio is lost when the VAD pauses; back to listeningReady.
    if (event.kind === "SessionSuspended") return matched(goTo(ListeningReady, [PauseVad], (it) => it.withSuspended(true)));

    // A clear mid-dictation: the CLI session dies and is reborn with another id. Without this the capture kept pointing
    // at the dead session and the transcription landed on the new one's start. Same as the suspension: drop it and
    // listen again.
    if (event.kind === "SessionEnded") return matched(goTo(ListeningReady, [PauseVad]));

    // The agent started (a prompt typed in the terminal) while the user dictates. The capture goes on,
    // and the CLI queues the prompt this transcription produces.
    if (event.kind === "AgentProcessingStarted") return matched(goTo(Capturing, [], (it) => it.withProcessing(true)));

    // A TTS started outside the machine while the user speaks (the auto-read timer firing just as the user starts). The
    // user has the floor: silence it and keep the capture; the text stays in the chat. Letting it play would also feed
    // it to the VAD.
    if (event.kind === "TtsStartedSpeaking") return matched(goTo(Capturing, [StopTts]));
    return null;
  }

  /** Its transcription under way. */
  transcribing(): Matched | null {
    const { event, context } = this;
    // Escape during a (maybe stuck) transcription: same as while capturing.
    if (event.kind === "UserCancelled") return matched(this.cancelledWhileTalking());

    // A permission asked while transcribing: keep it without stopping. On transcriptionCompleted the prompt is read, as
    // while capturing.
    if (event.kind === "AgentRequestedPermission") return matched(this.permissionHeldDuringDictation(event.tool));

    // The answer to a prompt that is gone (another device answered it) answers nothing and is no message either.
    if (context.isAnsweringPrompt && !context.isWaitingPermission && (event.kind === "TranscriptionCompleted" || event.kind === "TranscriptionFailed")) {
      return matched(this.session.isProcessing ? goTo(WaitingForAgent, [StartProcessingFeedback]) : goTo(ListeningReady, [PlayReadyTone]));
    }

    if (context.mutedDuringTranscription && context.isAnsweringPrompt &&
        (event.kind === "TranscriptionCompleted" || event.kind === "TranscriptionFailed")) {
      return matched(this.utteranceDropped(this.isMicMuted ? [] : [ResumeVad]));
    }

    // A barge-in: the transcription says whether it was the user.
    if (context.isBargeIn && event.kind === "TranscriptionCompleted") {
      const intent = event.bargeIn ?? "message";
      if (intent === "echo") return matched(bargeInResumed());
      if (intent === "stop") return matched(chaining(this.quieted(), (it) => it.withBargeIn(false)));
      // The user's next message: sent as any other, and Koe stops (endingBargeIn).
    }
    if (context.isBargeIn && event.kind === "TranscriptionFailed") return matched(bargeInResumed());

    if (event.kind === "TranscriptionCompleted") {
      const text = event.text;
      // Said before the prompt was heard, so it is no answer to it. A dictation waits in the text field; the answer to
      // a prompt that this one replaced has nothing left to say.
      if (context.isWaitingPermission && context.permissionPrompt !== "heard") {
        return matched(this.askHeldPermission(context.isAnsweringPrompt ? [] : [KeepDictation(text)]));
      }
      if (context.isWaitingPermission) {
        // Waiting for a permission answer: take it as one.
        return matched(goTo(AwaitingPermission, [ProcessPermissionTranscription(text)], (it) => it.withTranscription(text)));
      }
      // A request voice does not ask, as one Koe has, waits all the same.
      if (context.mutedDuringTranscription || this.session.hasPendingRequest) {
        return matched(goTo(ListeningReady, [KeepDictation(text), PlayReadyTone], (it) => it.withTranscription(text)));
      }
      // Send it to the agent. The new message supersedes the held replies: read after its answer they were stale (the
      // chat keeps them).
      return matched(
        goTo(WaitingForAgent, [PlaySentTone, SendToAgent(text), StartProcessingFeedback], (it) =>
          it.withTranscription(text).withNewTurn().withHeldStateReset(),
        ),
      );
    }

    if (event.kind === "TranscriptionFailed") {
      const error = event.error;
      if (context.isWaitingPermission && context.permissionPrompt !== "heard") return matched(this.askHeldPermission());
      if (context.isWaitingPermission) {
        // A pending permission: same path as an unintelligible answer.
        return matched(goTo(AwaitingPermission, [ProcessPermissionTranscription("")], (it) => it.withError(error)));
      }
      // Listen again; the VAD resumes when the tone ends (readyToneCompleted).
      return matched(goTo(ListeningReady, [PlayReadyTone, ShowError(error)], (it) => it.withError(error)));
    }

    if (event.kind === "UserDeactivatedVoice") return matched(goTo(Inactive, [StopAllServices]));

    // The VAD is already paused. Unmuting cannot authorize sending this utterance.
    if (event.kind === "UserToggledMute") return matched(goTo(Transcribing, [], (it) => it.withMutedTranscription()));

    // Self-loop: the transcription goes on and is used on return.
    if (event.kind === "SessionSuspended") return matched(goTo(Transcribing, [], (it) => it.withSuspended(true)));

    if (event.kind === "SessionResumed") return matched(goTo(Transcribing, [], (it) => it.withSuspended(false)));
    return null;
  }

  /** The agent working on what was sent. */
  waitingForAgent(): Matched | null {
    const { event, context } = this;
    if (event.kind === "AgentResponseReceived") {
      const text = event.text;
      // Speaker muted and the agent done: back to listening.
      if (this.isSpeakerMuted && !context.isAgentProcessing) {
        return matched(
          goTo(ListeningReady, [StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone], (it) =>
            it.withAgentResponse(text).withProcessing(false),
          ),
        );
      }
      // Speaker muted and the agent still working: keep waiting.
      if (this.isSpeakerMuted) return matched(goTo(WaitingForAgent, [], (it) => it.withAgentResponse(text)));
      // Ask to speak, but stay until the TTS actually sounds.
      return matched(
        goTo(WaitingForAgent, [SpeakResponse(text)], (it) => it.withAgentResponse(text).withAwaitingTtsStart(true)),
      );
    }

    // The TTS actually started: stop the processing feedback.
    if (event.kind === "TtsStartedSpeaking") {
      return matched(goTo(Speaking, [StopProcessingFeedback], (it) => it.withAwaitingTtsStart(false)));
    }

    if (event.kind === "AgentProcessingFinished") {
      // procEnd came before agent.response (HTTP vs file I/O timing): keep waiting for the reply.
      if (context.lastAgentResponse === null) {
        return matched(goTo(WaitingForAgent, [StopProcessingFeedback], (it) => it.withProcessing(false)));
      }
      // A speakResponse was asked for and its ttsStartedSpeaking has not come (synthesis under way or the event
      // queued). The tone here sounded as the message landed in the chat, with the agent still to speak. The TTS cycle
      // (started → finished, or ttsFailed) closes the turn.
      if (context.isAwaitingTtsStart) {
        return matched(goTo(WaitingForAgent, [StopProcessingFeedback], (it) => it.withProcessing(false)));
      }
      // The reply is in: listen; the VAD resumes when the tone ends.
      return matched(goTo(ListeningReady, [StopProcessingFeedback, PlayReadyTone], (it) => it.withProcessing(false)));
    }

    // The prompt waited on will never reach the agent (refused, or given up by the outbox): no turn and no reply come
    // for it, so the user has the floor again. A reply already being voiced closes the turn through the TTS cycle.
    if (event.kind === "PromptNotSent") {
      if (context.isAwaitingTtsStart) return matched(null);
      return matched(goTo(ListeningReady, [StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone], (it) => it.withProcessing(false)));
    }

    if (event.kind === "AgentRequestedPermission") {
      return matched(
        this.permissionRequested(event, [StopProcessingFeedback], [StopProcessingFeedback, ConfigureVadForPermission, ResumeVad]),
      );
    }

    if (event.kind === "AgentCompactingStarted") {
      return matched(
        new VoiceTransition(WaitingForAgent, this.isSpeakerMuted ? [] : [SpeakCompactingMessage], (it) => it.withCompacting(true)),
      );
    }

    if (event.kind === "AgentCompactingFinished") return matched(goTo(WaitingForAgent, [], (it) => it.withCompacting(false)));

    if (event.kind === "UserDeactivatedVoice") return matched(goTo(Inactive, [StopProcessingFeedback, StopAllServices]));

    // The VAD resumes when the tone ends (readyToneCompleted).
    if (event.kind === "UserCancelled") {
      return matched(
        goTo(ListeningReady, [StopProcessingFeedback, CancelAgentOperation, PlayReadyTone], (it) => it.withProcessing(false)),
      );
    }

    // The snapshot already has the new mute; the agent goes on.
    if (event.kind === "UserToggledMute") return matched(goTo(WaitingForAgent));

    // The session ended while waiting (a "continue with clear" in plan mode): listeningReady, not inactive, so voice
    // stays on for the new session, which may come at once.
    if (event.kind === "SessionEnded") {
      return matched(
        goTo(ListeningReady, [StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone], (it) =>
          it.withProcessing(false).withAgentResponse(null),
        ),
      );
    }

    // Self-loop: pause the feedback but keep the state for the return.
    if (event.kind === "SessionSuspended") {
      return matched(goTo(WaitingForAgent, [StopProcessingFeedback, PauseVad], (it) => it.withSuspended(true)));
    }

    // Catch up with the session: still working, keep waiting; done, listen.
    if (event.kind === "SessionResumed") {
      return matched(
        this.catchUpWithSession({
          lead: [StopProcessingFeedback],
          processing: [StartProcessingFeedback],
          idle: goTo(ListeningReady, [StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone], (it) =>
            it.withSuspended(false).withProcessing(false),
          ),
          extra: (it) => it.withSuspended(false),
        }),
      );
    }

    // speakResponse failed before sounding: ttsStartedSpeaking will never come. If the agent is done, listen again.
    if (event.kind === "TtsFailed") {
      if (context.isAgentProcessing) return matched(goTo(WaitingForAgent, [], (it) => it.withAwaitingTtsStart(false)));
      return matched(goTo(ListeningReady, [StopProcessingFeedback, PlayReadyTone], (it) => it.withAwaitingTtsStart(false)));
    }
    return null;
  }

  /** The TTS reading a reply or a permission prompt (or the ready tone after it). */
  speaking(): Matched | null {
    const { state, event, context, session } = this;
    if (event.kind === "TtsFinishedSpeaking") return matched(speakingFinished(context, session));

    // The user talked over Koe (barge-in): hold it where it is and capture; the transcription says whether it was the
    // user (Koe stops) or not (Koe goes on).
    if (event.kind === "UserBargedIn") {
      return matched(goTo(Capturing, [PauseTts], (it) => it.withBargeIn(true).withUtterance(it.isWaitingPermission && it.permissionPrompt === "heard")));
    }

    if (event.kind === "TtsCut" || event.kind === "TtsFailed") return matched(this.speechCut());

    // A new chunk started sounding while already speaking (a multi-message reply queued during the ready tone).
    // Re-anchor the gating: pauseVAD is idempotent and makes sure a resumeVAD slipped in by an unexpected path does not
    // leave the mic open with the TTS sounding.
    if (event.kind === "TtsStartedSpeaking") return matched(goTo(Speaking, [PauseVad]));

    // The ready tone ended: now open the VAD and go where we belong.
    if (event.kind === "ReadyToneCompleted") {
      return matched(
        context.isWaitingPermission
          ? goTo(AwaitingPermission, [ConfigureVadForPermission, ResumeVad])
          : goTo(ListeningReady, [ConfigureVadNormal, ResumeVad]),
      );
    }

    if (event.kind === "UserSkippedTts") return matched(this.quieted());

    if (event.kind === "UserDeactivatedVoice") return matched(goTo(Inactive, [StopTts, StopAllServices]));

    // The snapshot already has the new mute; the TTS goes on.
    if (event.kind === "UserToggledMute") return matched(goTo(Speaking));

    if (event.kind === "AgentRequestedPermission") {
      // A permission already pending: ignore (the dispatcher queued it).
      if (context.isWaitingPermission) return matched(goTo(Speaking));
      // Do not cut the TTS: keep the permission; ttsFinishedSpeaking deals with it.
      const tool = event.tool;
      const requestId = session.pendingPermissionRequestId;
      const toolUseId = session.pendingPermissionToolUseId;
      return matched(goTo(Speaking, [], (it) => it.withPermission(true, tool, requestId, toolUseId)));
    }

    if (event.kind === "UserPromptSubmitted" && this.isStillAsked) return matched(goTo(Speaking));

    // Answered while the prompt is read: cut the TTS.
    if (event.kind === "UserRespondedPermission" || event.kind === "PermissionAnswerSent") return permissionAnswered(event, context);

    // The agent finished while the TTS still speaks.
    if (event.kind === "AgentProcessingFinished") return matched(goTo(Speaking, [], (it) => it.withProcessing(false)));

    // A new reply while speaking: queue it in the TTS (or, speaker muted, just remember it).
    if (event.kind === "AgentResponseReceived") {
      const text = event.text;
      if (this.isSpeakerMuted) return matched(goTo(Speaking, [], (it) => it.withAgentResponse(text)));
      return matched(goTo(Speaking, [SpeakResponse(text)], (it) => it.withAgentResponse(text)));
    }

    // The session ended while speaking (a "continue with clear" in plan mode): stop the TTS, drop the permission and
    // listen (not inactive, so voice stays on for the new session).
    if (event.kind === "SessionEnded") {
      return matched(
        goTo(ListeningReady, [StopTts, ConfigureVadNormal, PlayReadyTone], (it) =>
          it.withPermission(false, null).withProcessing(false).withAgentResponse(null),
        ),
      );
    }

    // Suspended while speaking: stop the TTS and move on (no point speaking with the TTS stopped).
    if (event.kind === "SessionSuspended") {
      const target = context.isWaitingPermission ? AwaitingPermission : context.isAgentProcessing ? WaitingForAgent : ListeningReady;
      return matched(goTo(target, [StopTts, PauseVad], (it) => it.withSuspended(true)));
    }

    // Should not happen (sessionSuspended takes the machine out of speaking); just in case, listen.
    if (event.kind === "SessionResumed") return matched(goTo(ListeningReady, [PlayReadyTone], (it) => it.withSuspended(false)));

    if (event.kind === "ToolFinished") {
      if (context.isWaitingPermission && finishedToolIsPending(event, context)) return matched(permissionAnsweredFromTerminal());
      // A parallel tool, or no permission pending: ignore.
      return matched(goTo(state));
    }
    return null;
  }

  /** A permission prompt read, its answer awaited. */
  awaitingPermission(): Matched | null {
    const { event, context } = this;
    if (event.kind === "UserRespondedPermission" || event.kind === "PermissionAnswerSent") return permissionAnswered(event, context);

    // The user started speaking the answer: stop the TTS if it was repeating the question.
    if (event.kind === "SpeechStarted") return matched(goTo(Capturing, [StopTts], (it) => it.withUtterance(it.permissionPrompt === "heard")));

    if (event.kind === "UserDeactivatedVoice") return matched(goTo(Inactive, [StopTts, StopAllServices]));

    // Cancelling denies the permission; the VAD resumes when the tone ends.
    if (event.kind === "UserCancelled") {
      return matched(
        goTo(
          ListeningReady,
          [StopTts, ConfigureVadNormal, SendPermissionResponse(false, false, context.pendingPermissionRequestId), PlayReadyTone],
          (it) => it.withPermission(false, null),
        ),
      );
    }

    // A repeat blocked by a call is due when audio returns.
    if (event.kind === "TtsFailed") {
      // No audio started, so there is no echo to wait out.
      return matched(this.session.isAudioInterrupted ? this.askHeldPermission() : goTo(AwaitingPermission, [ResumeVad]));
    }

    // The prompt was read: play the tone; the VAD opens when it ends, so it does not take the TTS's echo for the user.
    if (event.kind === "TtsFinishedSpeaking" || event.kind === "TtsCut") return matched(goTo(AwaitingPermission, [PlayReadyTone]));

    // The tone ended: now listen for the answer.
    if (event.kind === "ReadyToneCompleted") return matched(goTo(AwaitingPermission, [ResumeVad]));

    // The TTS started (the next AskUserQuestion question, a repeated prompt): speaking pauses the VAD against the echo;
    // its ttsFinishedSpeaking comes back here through the ready tone.
    if (event.kind === "TtsStartedSpeaking") return matched(goTo(Speaking, [PauseVad]));

    if (event.kind === "UserPromptSubmitted" && this.isStillAsked) return matched(goTo(AwaitingPermission));

    // The agent started on something else (answered in the terminal), or a prompt was sent from the terminal (answered
    // by keyboard).
    if (event.kind === "AgentProcessingStarted" || event.kind === "UserPromptSubmitted") {
      return matched(
        goTo(WaitingForAgent, [StopTts, ConfigureVadNormal, PauseVad, StartProcessingFeedback], (it) =>
          it.withPermission(false, null).withNewTurn(),
        ),
      );
    }

    // Denied from the terminal (escape): the agent stopped.
    if (event.kind === "AgentProcessingFinished") {
      return matched(
        goTo(ListeningReady, [StopTts, ConfigureVadNormal, PlayReadyTone], (it) => it.withPermission(false, null)),
      );
    }

    if (event.kind === "ToolFinished") {
      if (finishedToolIsPending(event, context)) return matched(permissionAnsweredFromTerminal());
      // A parallel tool: self-loop.
      return matched(goTo(AwaitingPermission));
    }

    // The snapshot already has the new mute: pause the VAD (the permission stays pending) or resume it to hear the
    // answer.
    if (event.kind === "UserToggledMute") {
      return matched(this.isMicMuted ? goTo(AwaitingPermission, [PauseVad]) : goTo(AwaitingPermission, [ResumeVad]));
    }

    // The session ended while waiting for the answer (a "continue with clear" in plan mode): drop the permission and
    // listen (not inactive); the new session may come at once with sessionReady.
    if (event.kind === "SessionEnded") {
      return matched(
        goTo(ListeningReady, [StopTts, StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone], (it) =>
          it.withPermission(false, null).withProcessing(false).withAgentResponse(null),
        ),
      );
    }

    // Self-loop: pause the services but keep the state and the permission.
    if (event.kind === "SessionSuspended") {
      return matched(goTo(AwaitingPermission, [StopTts, PauseVad], (it) => it.withSuspended(true)));
    }

    // Resumed: the prompt is read, also one that came or was cut short while the user was away, so their first answer
    // counts.
    if (event.kind === "SessionResumed") {
      const back = new Case(this.state, event, context.withSuspended(false), this.session);
      return matched(chaining(back.askHeldPermission(), (it) => it.withSuspended(false)));
    }
    return null;
  }

  /** The cases for any state (Swift's global ones), after the state's own. */
  anyState(): VoiceTransition | null {
    const { state, event, context } = this;

    // ============================================================
    // AUDIO INTERRUPTION (any active state)
    // ============================================================

    // Another app took the mic, or the capture died silently. A capture in progress is lost.
    if (state === ListeningReady && event.kind === "AudioInterrupted") return goTo(ListeningReady, [PauseVad]);
    if (state === Capturing && event.kind === "AudioInterrupted") return this.utteranceDropped();

    // A prompt cut halfway was not heard: it is read whole once the audio is back.
    if (state === Speaking && context.permissionPrompt === "reading" && this.session.isAudioInterrupted && event.kind === "AudioInterrupted") {
      return this.askHeldPermission([StopTts]);
    }

    // Self-loop: the VAD is already paused or does not apply.
    if (INTERRUPTIBLE_IN_PLACE.has(state) && event.kind === "AudioInterrupted") return goTo(state);

    // The mic is back. Restarting the audio destroyed an utterance in progress: no point waiting in capturing for a
    // speechEnded that will not come; listen afresh, for the answer if a permission is pending.
    if (state === Capturing && context.isWaitingPermission && event.kind === "AudioRecovered") return this.utteranceDropped([ResumeVad]);
    if ((state === ListeningReady || state === Capturing) && event.kind === "AudioRecovered") return goTo(ListeningReady, [PlayReadyTone, ResumeVad]);

    // A pending permission: read if the user has not heard it, else resume the VAD to hear the answer.
    if (state === AwaitingPermission && event.kind === "AudioRecovered") {
      return context.permissionPrompt === "heard" ? goTo(AwaitingPermission, [ResumeVad]) : this.askHeldPermission();
    }

    // Self-loop: the VAD resumes when the machine needs it.
    if (RECOVERABLE_IN_PLACE.has(state) && event.kind === "AudioRecovered") return goTo(state);

    // Recovery failed for good (retries exhausted, or the mic held by another app): error, so the UI shows it and the
    // user can retry. Staying "listening" would leave a dead mic forever.
    if (event.kind === "AudioRecoveryFailed") {
      if (state === Inactive || state === VoiceState.Error) return null;
      const reason = event.reason;
      return goTo(VoiceState.Error, [StopProcessingFeedback, PauseAllServices, ShowError(reason)], (it) =>
        it.withError(reason),
      );
    }

    // ============================================================
    // MIC MUTE (global toggle, like the speaker mute)
    // ============================================================
    // The mute lives in the snapshot, not in the context. The states with an active VAD are dealt with above
    // (listeningReady, capturing, awaitingPermission); the rest self-loop with no effects.

    if (event.kind === "UserToggledMute") return goTo(state);

    // ============================================================
    // ERROR
    // ============================================================

    if (state === VoiceState.Error && event.kind === "RetryRequested") {
      return goTo(Initializing, [InitializeServices], (it) => it.withError(null));
    }

    // Retry straight from the error (one tap on the voice button initializes the services again).
    if (state === VoiceState.Error && event.kind === "UserActivatedVoice") {
      return goTo(Initializing, [InitializeServices], (it) => it.withError(null));
    }

    // An audio error only paused the services (models kept for a retry): turning voice off frees them.
    if (state === VoiceState.Error && event.kind === "UserDeactivatedVoice") {
      return goTo(Inactive, [StopAllServices], (it) => it.withError(null));
    }

    // ============================================================
    // SPEAKER MUTE (any active state)
    // ============================================================

    // Muting the speaker while the TTS speaks: stop it and move on. The mute is already in the snapshot; here only the
    // effects and the transition.
    if (state === Speaking && event.kind === "UserToggledSpeakerMute" && event.muted) {
      if (context.isWaitingPermission) return backToPendingPermission(context);
      if (context.isAgentProcessing && !context.isBackgroundTurn) {
        return goTo(WaitingForAgent, [StopTts, ConfigureVadNormal, PauseVad]);
      }
      return goTo(ListeningReady, [StopTts, ConfigureVadNormal, PlayReadyTone]);
    }

    // Anywhere else the speaker mute changes nothing: the snapshot has it and nobody else reacts.
    if (event.kind === "UserToggledSpeakerMute") return goTo(state);

    // ============================================================
    // TOOL STARTED (global, for the tool tone)
    // ============================================================

    // No tones while voice is off.
    if (state === Inactive && event.kind === "ToolStarted") return null;

    // A tool started while waiting (or while speaking an intermediate reply): forget the last reply so procEnd knows a
    // final one may still come after the tool.
    if ((state === WaitingForAgent || state === Speaking) && event.kind === "ToolStarted") {
      return goTo(state, [PlayToolTone], (it) => it.withAgentResponse(null));
    }

    if (event.kind === "ToolStarted") return goTo(state, [PlayToolTone]);

    // ============================================================
    // USER PROMPT SUBMITTED (global, except inactive)
    // ============================================================

    // Ignored while voice is off, so sending text from the desktop does not turn voice back on.
    if (state === Inactive && event.kind === "UserPromptSubmitted") return null;

    // A prompt was sent: pause the VAD and stop the TTS if speaking. Like a sent dictation, it supersedes the held
    // replies.
    if (event.kind === "UserPromptSubmitted") {
      const sent = [PauseVad, MarkMessageSent, StartProcessingFeedback];
      return new VoiceTransition(WaitingForAgent, state === Speaking ? [StopTts, ...sent] : sent, (it) =>
        it.withNewTurn().withHeldStateReset(),
      );
    }

    // Not handled in this state: ignore.
    return null;
  }

  /**
   * Catching up with the session after the machine was away from it (the ready tone, a suspend): its pending
   * permission is read after `lead`; with the agent working, `processing` and wait for it; otherwise `idle`. `extra` is
   * the caller's own context change, applied first.
   */
  catchUpWithSession(options: {
    lead?: readonly VoiceEffect[];
    processing: readonly VoiceEffect[];
    idle: VoiceTransition;
    extra?: VoiceContextUpdate;
  }): VoiceTransition {
    const { lead = [], processing, idle, extra = identity } = options;
    const { session } = this;
    const tool = pendingTool(session);
    if (tool !== null) {
      return speakPermissionPrompt(session, tool, session.pendingPermissionRequestId, session.pendingPermissionToolUseId, session.pendingPermissionAllowAlways, lead, extra);
    }
    // The user does not get the floor while the agent works.
    if (session.isProcessing) return new VoiceTransition(WaitingForAgent, processing, (it) => extra(it).withProcessing(true));
    return idle;
  }

  /**
   * `listeningReady`/`waitingForAgent` + `agentRequestedPermission`: its prompt is read after `lead`; with the speaker
   * muted or the session suspended there is nothing to say, so `unspoken` and straight to awaitingPermission. A
   * permission already pending ignores it (the dispatcher queued it).
   */
  permissionRequested(
    event: VoiceEventOf<"AgentRequestedPermission">,
    lead: readonly VoiceEffect[],
    unspoken: readonly VoiceEffect[],
  ): VoiceTransition {
    const { context } = this;
    const requestId = this.session.pendingPermissionRequestId;
    const toolUseId = this.session.pendingPermissionToolUseId;
    if (context.isWaitingPermission) return goTo(this.state);
    if (this.isSpeakerMuted || context.isSuspended) {
      const prompt = context.isSuspended ? "unheard" : "heard";
      return new VoiceTransition(AwaitingPermission, unspoken, (it) => it.withPermission(true, event.tool, requestId, toolUseId, prompt));
    }
    return speakPermissionPrompt(this.session, event.tool, requestId, toolUseId, event.allowAlways, lead);
  }

  /**
   * The permission this machine holds is still what the session waits for: a prompt that reaches the agent meanwhile (the
   * user's own dictation, or one sent from elsewhere) did not answer it.
   */
  get isStillAsked(): boolean {
    const { context, session } = this;
    return context.isWaitingPermission && session.isWaitingPermission && session.pendingPermissionRequestId === context.pendingPermissionRequestId;
  }

  /**
   * `speaking` + a speech that did not sound whole. A prompt was not heard then: what the user says next answers nothing
   * and has it read again, and so does the audio coming back. Not read again at once: a voice that keeps failing would
   * never give the mic back. Any other speech ends all the same.
   */
  speechCut(): VoiceTransition {
    const { context, session } = this;
    if (context.permissionPrompt !== "reading" || this.isSpeakerMuted) return speakingFinished(context, session);
    return session.isAudioInterrupted ? this.askHeldPermission() : goTo(AwaitingPermission, [PlayReadyTone]);
  }

  /**
   * The user cut Koe short: a permission whose reading had not begun is read, and otherwise as {@link ttsSkipped}.
   */
  quieted(): VoiceTransition {
    const { context } = this;
    if (context.isWaitingPermission && context.permissionPrompt === "unheard") return this.askHeldPermission([StopTts]);
    return ttsSkipped(context, this.session);
  }

  /**
   * `capturing`/`transcribing` + `userCancelled`: back to listening, denying a pending permission the user was
   * answering. One they have not heard is no part of what they cancel: only the utterance goes, and the prompt is read.
   * The pause drops the utterance also when the ready tone is silenced and does not make the VAD deaf.
   */
  cancelledWhileTalking(): VoiceTransition {
    const { context } = this;
    if (!context.isWaitingPermission) return goTo(ListeningReady, [PauseVad, PlayReadyTone]);
    if (context.permissionPrompt !== "heard") return this.askHeldPermission();
    return goTo(ListeningReady, [PauseVad, PlayReadyTone, ConfigureVadNormal, SendPermissionResponse(false, false, context.pendingPermissionRequestId)], (it) =>
      it.withPermission(false, null),
    );
  }

  /**
   * The utterance is lost with no cancel of the user's (the mic muted or taken): a permission they have not heard is
   * read, and one they were answering is still waited for, after `answering`.
   */
  utteranceDropped(answering: readonly VoiceEffect[] = []): VoiceTransition {
    const { context } = this;
    if (!context.isWaitingPermission) return goTo(ListeningReady, [PauseVad]);
    return context.permissionPrompt === "heard" ? goTo(AwaitingPermission, [PauseVad, ...answering]) : this.askHeldPermission();
  }

  /**
   * The pending question `requestId` asks its next part, not heard yet. What the user is saying began for the part
   * before, so it answers nothing: the new one is read once they finish. One still waiting for a reply to be read goes on
   * waiting: its turn reads the part there is then.
   */
  nextQuestionPart(requestId: string): VoiceTransition | null {
    const { state, context } = this;
    if (!context.isWaitingPermission || context.pendingPermissionRequestId !== requestId) return null;
    if (state === Capturing || state === Transcribing) return goTo(state, [], (it) => it.withPermissionPrompt("unheard"));
    if (state === Speaking && context.permissionPrompt === "unheard") return goTo(Speaking);
    return state === Speaking || state === AwaitingPermission ? this.askHeldPermission([StopTts]) : null;
  }

  /**
   * A permission pending that the user has not heard yet, once they are not talking: its prompt is read, or, with the
   * speaker muted or the session suspended, its answer is listened for. `first` goes before; the pause drops what is
   * left of the utterance.
   */
  askHeldPermission(first: readonly VoiceEffect[] = []): VoiceTransition {
    const { context } = this;
    const requestId = context.pendingPermissionRequestId;
    const toolUseId = context.pendingPermissionToolUseId;
    const tool = context.pendingPermissionTool ?? "";
    if (this.isSpeakerMuted || context.isSuspended) {
      const prompt = context.isSuspended ? "unheard" : "heard";
      return goTo(AwaitingPermission, [...first, PauseVad, ConfigureVadForPermission, ResumeVad], (it) => it.withPermission(true, tool, requestId, toolUseId, prompt));
    }
    return speakPermissionPrompt(this.session, tool, requestId, toolUseId, this.session.pendingPermissionAllowAlways, [...first, PauseVad]);
  }

  /** `capturing`/`transcribing` + `agentRequestedPermission`: keep the permission and the dictation going. */
  permissionHeldDuringDictation(tool: string): VoiceTransition {
    if (this.context.isWaitingPermission) return goTo(this.state);
    const requestId = this.session.pendingPermissionRequestId;
    const toolUseId = this.session.pendingPermissionToolUseId;
    return goTo(this.state, [], (it) => it.withPermission(true, tool, requestId, toolUseId));
  }
}

/**
 * The transition table of the voice state machine, translated case by case from Android's `VoiceTransitions` (itself
 * Swift's `VoiceTransitionTable`, apple/Shared/FSM): the cases keep Swift's order, which matters because the first one
 * that matches wins, and each one asks for the same effects in the same order. Each of Swift's state blocks is one
 * method of `Case`, tried after the held replies and before the cases for any state; the branches Swift repeats share
 * the helpers (`permissionAnswered`, `permissionAnsweredFromTerminal`,
 * `cancelledWhileTalking`, `askHeldPermission`, `speakingFinished`, `finishedToolIsPending`, `speakPermissionPrompt`,
 * `catchUpWithSession`, `permissionRequested`, `backToPendingPermission`).
 *
 * An answer is bound to the prompt the user heard: the permission, by its request id, or the part of the question. What
 * they said before hearing a prompt whole never answers it nor is lost: a dictation is kept (`KeepDictation`).
 *
 * Pure: it reads no clock, thread or global state. What Swift reads from the active session and from `AppState` (the
 * mutes) comes in {@link VoiceSessionSnapshot}.
 *
 * Swift's `TransitionResult.stay` (an `.inactive` that the controller reads as "keep the state") is not ported: the
 * table never uses it. `VoiceController` keeps Swift's rule that reads it, so a future port of a case that uses it
 * behaves the same.
 *
 * Android's `fsm/VoiceTransitions.kt`.
 */
export const VoiceTransitions = {
  /**
   * The transition for `event` in `state`, or null when the event is ignored there (Swift's `nil`). For
   * `UserToggledMute`, {@link VoiceSessionSnapshot.isMicMuted} is already the new value.
   */
  transition(state: VoiceState, event: VoiceEvent, context: VoiceContext, session: VoiceSessionSnapshot): VoiceTransition | null {
    if (event.kind === "PermissionCleared") {
      // Keep any utterance in flight and never send a second answer.
      const clear = (it: VoiceContext) => it.withPermission(false, null).withProcessing(session.isProcessing);
      if (state !== Speaking && state !== AwaitingPermission) return goTo(state, [ConfigureVadNormal], clear);
      return session.isProcessing
        ? goTo(WaitingForAgent, [StopTts, ConfigureVadNormal, PauseVad, StartProcessingFeedback], clear)
        : goTo(ListeningReady, [StopTts, ConfigureVadNormal, PlayReadyTone], clear);
    }
    if (event.kind === "NextQuestionPart") return new Case(state, event, context, session).nextQuestionPart(event.requestId);
    const base = baseTransition(state, event, context, session);
    // Final failures only. Hold one notice through capture and playback.
    if (event.kind === "PromptNotSent" && state !== Inactive && !context.isSuspended &&
        !session.isSpeakerMuted && !session.isAudioInterrupted) {
      return chaining(base ?? goTo(state), (it) => it.withUnsentNotice(true));
    }
    if (base === null) return null;
    const moved = endingBargeIn(context, base);
    // Whatever takes voice out of a prompt before its end leaves it unheard; one a barge-in holds may still go on.
    const result =
      context.permissionPrompt === "reading" && moved.newState !== Speaking
        ? chaining(moved, (it) => (it.permissionPrompt === "reading" && !it.isBargeIn ? it.withPermissionPrompt("unheard") : it))
        : moved;

    switch (event.kind) {
      // Held replies belong to the session and the voice run they were held in: leaving either drops them (the chat
      // keeps them).
      case "SessionEnded":
      case "SessionSuspended":
      case "UserDeactivatedVoice":
        return chaining(result, (it) => it.withHeldStateReset().withUnsentNotice(false));
      case "AudioInterrupted":
      case "UserToggledSpeakerMute":
        return chaining(result, (it) => it.withUnsentNotice(false));
      // The user has to answer it, so the turn is no longer in the background; its reply so far is superseded by the
      // prompt.
      case "AgentRequestedPermission":
        return chaining(result, (it) => it.withBackgroundTurnDropped());
      // A background turn only lives while the user keeps the floor or hears held replies. Carried into a wait, its
      // stale reply got queued later and the next user turn was taken for background.
      default:
        if (result.newState === WaitingForAgent || result.newState === AwaitingPermission) {
          return chaining(result, (it) => it.withBackgroundTurnDropped());
        }
        return result;
    }
  },
};

/**
 * Swift's cases in Swift's order: the held replies, then the cases of `state` (each state's block of Swift's table, in
 * its order), then the ones for any state.
 */
function baseTransition(
  state: VoiceState,
  event: VoiceEvent,
  context: VoiceContext,
  session: VoiceSessionSnapshot,
): VoiceTransition | null {
  const thisCase = new Case(state, event, context, session);
  const found = thisCase.heldReplies() ?? thisCase.ofState();
  if (found === null) return thisCase.anyState();
  return found.transition;
}
