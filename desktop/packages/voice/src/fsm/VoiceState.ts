/**
 * The states of the voice conversation (Swift's `VoiceConversationState`, apple/Shared/FSM). Muting the mic is not a
 * state: it is global and reaches the table in `VoiceSessionSnapshot.isMicMuted`.
 *
 * Kotlin's enum: one instance per state ({@link VoiceState.entries}), compared by identity. The names users see
 * («Inactivo», «Escuchando»…) are not here: the app maps each state to a text key.
 *
 * Android's `fsm/VoiceState.kt`.
 */
export class VoiceState {
  /** Voice off. VAD off, TTS off. */
  static readonly Inactive = new VoiceState("Inactive", "inactive");

  /** Loading the services and playing the ready tone. VAD loading or paused, TTS idle. */
  static readonly Initializing = new VoiceState("Initializing", "initializing");

  /** Waiting for the user to speak. VAD active, TTS idle. */
  static readonly ListeningReady = new VoiceState("ListeningReady", "listeningReady");

  /** The user is speaking: capturing audio. VAD detecting, TTS idle. */
  static readonly Capturing = new VoiceState("Capturing", "capturing");

  /** Turning the captured audio into text. VAD paused, TTS idle. */
  static readonly Transcribing = new VoiceState("Transcribing", "transcribing");

  /** The agent is working on the message. VAD paused, TTS idle. */
  static readonly WaitingForAgent = new VoiceState("WaitingForAgent", "waitingForAgent");

  /** Reading a reply aloud. VAD paused, TTS speaking. */
  static readonly Speaking = new VoiceState("Speaking", "speaking");

  /** Waiting for a spoken answer to a permission (yes, no, always). Quick VAD, TTS may speak. */
  static readonly AwaitingPermission = new VoiceState("AwaitingPermission", "awaitingPermission");

  /** A recoverable error. VAD off, TTS may speak (the error message). */
  static readonly Error = new VoiceState("Error", "error");

  /** Every state, in declaration order (Kotlin's `entries`). */
  static readonly entries: readonly VoiceState[] = [
    VoiceState.Inactive,
    VoiceState.Initializing,
    VoiceState.ListeningReady,
    VoiceState.Capturing,
    VoiceState.Transcribing,
    VoiceState.WaitingForAgent,
    VoiceState.Speaking,
    VoiceState.AwaitingPermission,
    VoiceState.Error,
  ];

  /** Kotlin's enum name. */
  readonly name: string;

  /** Swift's `rawValue`, used by the debug log ({@link toString}). */
  readonly rawValue: string;

  private constructor(name: string, rawValue: string) {
    this.name = name;
    this.rawValue = rawValue;
  }

  /** Whether the VAD processes audio. */
  get isVadActive(): boolean {
    return this === VoiceState.ListeningReady || this === VoiceState.Capturing || this === VoiceState.AwaitingPermission;
  }

  /** Whether the VAD is paused (audio captured but not processed). */
  get isVadPaused(): boolean {
    return (
      this === VoiceState.Initializing ||
      this === VoiceState.Transcribing ||
      this === VoiceState.WaitingForAgent ||
      this === VoiceState.Speaking
    );
  }

  /** Whether TTS may speak. */
  get canTtsSpeak(): boolean {
    return this === VoiceState.Speaking || this === VoiceState.AwaitingPermission || this === VoiceState.Error;
  }

  /** Whether voice is on (neither inactive nor in error). */
  get isActive(): boolean {
    return this !== VoiceState.Inactive && this !== VoiceState.Error;
  }

  /** Whether the user's voice is taken as input. */
  get canReceiveUserInput(): boolean {
    return this === VoiceState.ListeningReady || this === VoiceState.Capturing || this === VoiceState.AwaitingPermission;
  }

  /** Whether something is being processed (not interruptible by voice). */
  get isProcessing(): boolean {
    return this === VoiceState.Initializing || this === VoiceState.Transcribing || this === VoiceState.WaitingForAgent;
  }

  /**
   * Voice is on and not idle listening: starting, capturing, transcribing, waiting for the agent, speaking or asking a
   * permission (the voice exchange with Koe, `session.voice_exchange`, lasts while it is).
   */
  get isBusy(): boolean {
    return this.isActive && this !== VoiceState.ListeningReady;
  }

  /**
   * The states where the user has the floor: replies are held, not spoken, and background turns leave the mic alone
   * (the table's private `userHasFloor` in Swift).
   */
  get userHasFloor(): boolean {
    return this === VoiceState.ListeningReady || this === VoiceState.Capturing || this === VoiceState.Transcribing;
  }

  toString(): string {
    return this.rawValue;
  }

  /** Swift's `debugDescription`. */
  get debugDescription(): string {
    const vad = this.isVadActive ? "active" : this.isVadPaused ? "paused" : "off";
    const tts = this.canTtsSpeak ? "can speak" : "idle";
    return `VoiceConversationState.${this.rawValue} [VAD: ${vad}, TTS: ${tts}]`;
  }
}
