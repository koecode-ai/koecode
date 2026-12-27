/**
 * How far a permission's prompt was read: `unheard`, not at all or cut before its end; `heard`, to its end, or silenced
 * by the user (the speaker muted, a skip). Only `heard` does what the user says answer it.
 */
export type PermissionPrompt = "unheard" | "reading" | "heard";

/** The fields of a {@link VoiceContext}, each with its default in {@link VoiceContext.Initial}. */
export interface VoiceContextFields {
  /** Id of the agent session. */
  readonly agentSessionId: string | null;
  /** Whether a session is active and ready. */
  readonly isSessionReady: boolean;
  /** Whether the agent is working. */
  readonly isAgentProcessing: boolean;
  /** Whether a permission request is pending. */
  readonly isWaitingPermission: boolean;
  /** The tool that asked for the permission. */
  readonly pendingPermissionTool: string | null;
  /** The tool use that asked for the permission. */
  readonly pendingPermissionRequestId: string | null;
  readonly pendingPermissionToolUseId: string | null;
  /** How far the pending permission's prompt (of a question, the part it asks) was read aloud. */
  readonly permissionPrompt: PermissionPrompt;
  /**
   * Whether what the user is saying began as an answer to a prompt they had heard, and not as a dictation. If another
   * prompt takes that one's place meanwhile, the words are neither its answer nor a message.
   */
  readonly isAnsweringPrompt: boolean;
  readonly mutedDuringTranscription: boolean;
  /** Whether the agent is compacting. */
  readonly isCompacting: boolean;
  /** Whether the session is suspended (the user is in another session). */
  readonly isSuspended: boolean;
  /**
   * A `SpeakResponse` was asked for and its `TtsStartedSpeaking` has not come yet. Without it, an
   * `AgentProcessingFinished` slipping into that window (synthesis under way, or the TTS event still queued) played
   * the ready tone with the reply about to sound.
   */
  readonly isAwaitingTtsStart: boolean;
  /**
   * The utterance under way started by talking over Koe (barge-in): the TTS is held until its transcription says
   * whether Koe goes on or stops.
   */
  readonly isBargeIn: boolean;
  /** The last error message. */
  readonly lastError: string | null;
  /** The last transcription. */
  readonly lastTranscription: string | null;
  /** The last reply of the agent. */
  readonly lastAgentResponse: string | null;
  /** The agent turn in progress was not opened by the user: it never takes the mic, and only its final reply is read, later. */
  readonly isBackgroundTurn: boolean;
  /** Latest reply of the background turn; queued when the turn ends. */
  readonly backgroundTurnResponse: string | null;
  /** Replies waiting for the user to be quiet, oldest first, read in order once listeningReady lasts. */
  readonly heldResponses: readonly string[];
  readonly hasUnsentNotice: boolean;
  /** Transitions since the start. */
  readonly transitionCount: number;
}

const DEFAULTS: VoiceContextFields = {
  agentSessionId: null,
  isSessionReady: false,
  isAgentProcessing: false,
  isWaitingPermission: false,
  pendingPermissionTool: null,
  pendingPermissionRequestId: null,
  pendingPermissionToolUseId: null,
  permissionPrompt: "unheard",
  isAnsweringPrompt: false,
  mutedDuringTranscription: false,
  isCompacting: false,
  isSuspended: false,
  isAwaitingTtsStart: false,
  isBargeIn: false,
  lastError: null,
  lastTranscription: null,
  lastAgentResponse: null,
  isBackgroundTurn: false,
  backgroundTurnResponse: null,
  heldResponses: [],
  hasUnsentNotice: false,
  transitionCount: 0,
};

/**
 * What the voice table needs besides the state to decide a transition (Swift's `VoiceContext`). Immutable: each
 * `with…` returns a copy with the change and {@link transitionCount} advanced, as Swift's builders do.
 *
 * Swift's `lastTransitionTimestamp` (a `Date()` taken by every builder) is not here: the transition functions read
 * no clock. The controller's history records when each transition happened.
 *
 * The mic and speaker mutes are not here either: they are global and come in {@link VoiceSessionSnapshot}.
 *
 * Android's `fsm/VoiceContext.kt` (a data class: compare two with `toEqual`).
 */
export class VoiceContext implements VoiceContextFields {
  /** Safety cap: beyond it the oldest held replies are dropped (the chat keeps them). */
  static readonly MAX_HELD_RESPONSES = 30;

  /** The empty context voice starts with. */
  static readonly Initial = new VoiceContext();

  readonly agentSessionId: string | null;
  readonly isSessionReady: boolean;
  readonly isAgentProcessing: boolean;
  readonly isWaitingPermission: boolean;
  readonly pendingPermissionTool: string | null;
  readonly pendingPermissionRequestId: string | null;
  readonly pendingPermissionToolUseId: string | null;
  readonly permissionPrompt: PermissionPrompt;
  readonly isAnsweringPrompt: boolean;
  readonly mutedDuringTranscription: boolean;
  readonly isCompacting: boolean;
  readonly isSuspended: boolean;
  readonly isAwaitingTtsStart: boolean;
  readonly isBargeIn: boolean;
  readonly lastError: string | null;
  readonly lastTranscription: string | null;
  readonly lastAgentResponse: string | null;
  readonly isBackgroundTurn: boolean;
  readonly backgroundTurnResponse: string | null;
  readonly heldResponses: readonly string[];
  readonly hasUnsentNotice: boolean;
  readonly transitionCount: number;

  constructor(fields: Partial<VoiceContextFields> = {}) {
    const all: VoiceContextFields = { ...DEFAULTS, ...fields };
    this.agentSessionId = all.agentSessionId;
    this.isSessionReady = all.isSessionReady;
    this.isAgentProcessing = all.isAgentProcessing;
    this.isWaitingPermission = all.isWaitingPermission;
    this.pendingPermissionTool = all.pendingPermissionTool;
    this.pendingPermissionRequestId = all.pendingPermissionRequestId;
    this.pendingPermissionToolUseId = all.pendingPermissionToolUseId;
    this.permissionPrompt = all.permissionPrompt;
    this.isAnsweringPrompt = all.isAnsweringPrompt;
    this.mutedDuringTranscription = all.mutedDuringTranscription;
    this.isCompacting = all.isCompacting;
    this.isSuspended = all.isSuspended;
    this.isAwaitingTtsStart = all.isAwaitingTtsStart;
    this.isBargeIn = all.isBargeIn;
    this.lastError = all.lastError;
    this.lastTranscription = all.lastTranscription;
    this.lastAgentResponse = all.lastAgentResponse;
    this.isBackgroundTurn = all.isBackgroundTurn;
    this.backgroundTurnResponse = all.backgroundTurnResponse;
    this.heldResponses = all.heldResponses;
    this.hasUnsentNotice = all.hasUnsentNotice;
    this.transitionCount = all.transitionCount;
  }

  /** Kotlin's `copy`: the same context with `change` applied, the counter untouched. */
  copy(change: Partial<VoiceContextFields>): VoiceContext {
    return new VoiceContext({ ...this.fields(), ...change });
  }

  /** Copy with `change` applied and the transition counter advanced (Swift's private `updated`). */
  private updated(change: Partial<VoiceContextFields>): VoiceContext {
    return this.copy({ ...change, transitionCount: this.transitionCount + 1 });
  }

  withSession(agentSessionId: string | null, isReady: boolean): VoiceContext {
    return this.updated({ agentSessionId, isSessionReady: isReady });
  }

  withSuspended(suspended: boolean): VoiceContext {
    return this.updated({ isSuspended: suspended });
  }

  withProcessing(isProcessing: boolean): VoiceContext {
    return this.updated({ isAgentProcessing: isProcessing });
  }

  withPermission(
    isWaiting: boolean,
    tool: string | null = null,
    requestId: string | null = null,
    toolUseId: string | null = null,
    prompt: PermissionPrompt = "unheard",
  ): VoiceContext {
    return this.updated({
      isWaitingPermission: isWaiting,
      pendingPermissionTool: tool,
      pendingPermissionRequestId: requestId,
      pendingPermissionToolUseId: toolUseId,
      permissionPrompt: prompt,
    });
  }

  /** An utterance starts: the answer to a prompt the user heard, or a dictation. */
  withUtterance(isAnswer: boolean): VoiceContext {
    return this.updated({ isAnsweringPrompt: isAnswer, mutedDuringTranscription: false });
  }

  withMutedTranscription(): VoiceContext {
    return this.updated({ mutedDuringTranscription: true });
  }

  /** The pending permission's prompt was read as far as `prompt`. */
  withPermissionPrompt(prompt: PermissionPrompt): VoiceContext {
    return this.updated({ permissionPrompt: prompt });
  }

  withCompacting(isCompacting: boolean): VoiceContext {
    return this.updated({ isCompacting });
  }

  withError(error: string | null): VoiceContext {
    return this.updated({ lastError: error });
  }

  withTranscription(text: string | null): VoiceContext {
    return this.updated({ lastTranscription: text });
  }

  withAgentResponse(text: string | null): VoiceContext {
    return this.updated({ lastAgentResponse: text });
  }

  withAwaitingTtsStart(awaiting: boolean): VoiceContext {
    return this.updated({ isAwaitingTtsStart: awaiting });
  }

  withBargeIn(bargeIn: boolean): VoiceContext {
    return this.updated({ isBargeIn: bargeIn });
  }

  /**
   * A turn of the agent starts: processing, no reply yet, and none awaiting its TTS. A previous turn may have left that
   * flag set (cancelled, or the session ended, with a reply about to be read): it would keep this turn, with the speaker
   * muted, waiting for a TTS that never starts (Android's `withNewTurn`; Swift has the same gap).
   */
  withNewTurn(): VoiceContext {
    return this.withProcessing(true).withAgentResponse(null).withAwaitingTtsStart(false);
  }

  /** Marks the start of a turn the user did not open. */
  withBackgroundTurnStarted(): VoiceContext {
    return this.updated({ isBackgroundTurn: true, backgroundTurnResponse: null });
  }

  /** Keeps the latest reply of the background turn (its final one wins). */
  withBackgroundTurnResponse(text: string): VoiceContext {
    return this.updated({ backgroundTurnResponse: text });
  }

  /** Ends the background turn, queueing its final reply if it had one. */
  withBackgroundTurnEnded(): VoiceContext {
    const final = this.backgroundTurnResponse;
    return this.updated({
      isBackgroundTurn: false,
      backgroundTurnResponse: null,
      heldResponses: final !== null ? appendHeld(this.heldResponses, final) : this.heldResponses,
    });
  }

  /** Queues a reply to read when the user is quiet. */
  withHeldResponse(text: string): VoiceContext {
    return this.updated({ heldResponses: appendHeld(this.heldResponses, text) });
  }

  /** Empties the queue after reading it. A background turn in progress keeps going. */
  withoutHeldResponses(): VoiceContext {
    return this.updated({ heldResponses: [], hasUnsentNotice: false });
  }

  withUnsentNotice(hasUnsentNotice: boolean): VoiceContext {
    return this.updated({ hasUnsentNotice });
  }

  /**
   * Ends the background turn without queueing its reply, which is superseded (the user took part in the turn, or the
   * machine now waits for the agent). Held replies stay. Unchanged (counter included) when there is no background
   * turn.
   */
  withBackgroundTurnDropped(): VoiceContext {
    if (!this.isBackgroundTurn && this.backgroundTurnResponse === null) return this;
    return this.updated({ isBackgroundTurn: false, backgroundTurnResponse: null });
  }

  /**
   * Forgets held replies and the background turn: the session ended or was left, voice was turned off, or the user
   * sent a new prompt (the chat keeps the replies).
   */
  withHeldStateReset(): VoiceContext {
    return this.updated({ heldResponses: [], isBackgroundTurn: false, backgroundTurnResponse: null });
  }

  /** Advances the transition counter with no other change. */
  incrementTransition(): VoiceContext {
    return this.updated({});
  }

  /** Swift's `description`, for the debug log. */
  toString(): string {
    const parts: string[] = [];
    if (this.agentSessionId !== null) parts.push(`session:${this.agentSessionId.slice(0, 8)}`);
    if (this.isSessionReady) parts.push("ready");
    if (this.isAgentProcessing) parts.push("processing");
    if (this.isWaitingPermission) parts.push(`permission:${this.pendingPermissionTool ?? "?"}`);
    if (this.isCompacting) parts.push("compacting");
    if (this.isAwaitingTtsStart) parts.push("awaitingTTS");
    if (this.isBargeIn) parts.push("bargeIn");
    if (this.isBackgroundTurn) parts.push("backgroundTurn");
    if (this.heldResponses.length > 0) parts.push(`held:${this.heldResponses.length}`);
    if (this.lastError !== null) parts.push(`error:${this.lastError.slice(0, 20)}`);
    return `Context[${parts.join(", ")}]`;
  }

  private fields(): VoiceContextFields {
    return { ...this };
  }
}

function appendHeld(held: readonly string[], text: string): readonly string[] {
  return [...held, text].slice(-VoiceContext.MAX_HELD_RESPONSES);
}

/**
 * What the voice table and its controller read from the app (Swift's `SessionSnapshot` of the active session and the
 * mutes of `AppState`), passed in explicitly.
 *
 * Unlike Swift's `session: SessionSnapshot?`, it is never null: the mutes are global and must reach the table with no
 * active session, and the defaults are exactly what Swift reads from a nil session (`session?.isProcessing ?? false`,
 * `session?.pendingPermissionAllowAlways ?? true`…). {@link VoiceSessionSnapshot.None} is "no active session, nothing
 * muted". Kotlin's `copy(…)` is a spread: `{ ...snapshot, isMicMuted: true }`.
 */
export interface VoiceSessionSnapshot {
  /** The active session's agent is working. */
  readonly isProcessing: boolean;
  /** The active session has a pending permission. */
  readonly isWaitingPermission: boolean;
  /** The active session waits on a request, also one voice does not ask because Koe has it: nothing dictated goes. */
  readonly hasPendingRequest: boolean;
  /** The tool of the pending permission. */
  readonly pendingPermissionTool: string | null;
  /** The tool use of the pending permission. */
  readonly pendingPermissionRequestId: string | null;
  readonly pendingPermissionToolUseId: string | null;
  /** Whether the pending permission offers "always". */
  readonly pendingPermissionAllowAlways: boolean;
  /** The mic is muted (global). For `UserToggledMute` it is already the new value. */
  readonly isMicMuted: boolean;
  /** The speaker is muted (global). */
  readonly isSpeakerMuted: boolean;
  /** A call or another app has the audio until `AudioRecovered` (global): no permission is read meanwhile. */
  readonly isAudioInterrupted: boolean;
}

export const VoiceSessionSnapshot = {
  /** No active session, nothing muted. */
  None: Object.freeze({
    isProcessing: false,
    isWaitingPermission: false,
    hasPendingRequest: false,
    pendingPermissionTool: null,
    pendingPermissionRequestId: null,
    pendingPermissionToolUseId: null,
    pendingPermissionAllowAlways: true,
    isMicMuted: false,
    isSpeakerMuted: false,
    isAudioInterrupted: false,
  }) as VoiceSessionSnapshot,

  /** A snapshot with `fields` and the defaults of {@link VoiceSessionSnapshot.None} for the rest. */
  of(fields: Partial<VoiceSessionSnapshot>): VoiceSessionSnapshot {
    return { ...VoiceSessionSnapshot.None, ...fields };
  },
} as const;
