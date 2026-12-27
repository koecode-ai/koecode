/**
 * Why capture is suspended (Swift's `AudioSuspensionCause`, apple/Shared/AudioFSM). Kotlin's enum as its raw values:
 * each value is Swift's `rawValue`, the one the debug log prints.
 *
 * Android's `route/AudioRouteState.kt`, with Swift's `systemSleep` recovered for the desktop: a
 * desktop computer sleeps and switches users, like the Mac.
 */
export const AudioSuspensionCause = {
  /** Another app took the audio (a call, the assistant, an app with priority). */
  Interruption: "interruption",
  /** The system went to sleep, or another user took the session (Swift's macOS-only cause). */
  SystemSleep: "systemSleep",
} as const;
export type AudioSuspensionCause = (typeof AudioSuspensionCause)[keyof typeof AudioSuspensionCause];

/** Why capture failed; only a new activation by the user gets out of it (Swift's `AudioFailureReason`). */
export const AudioFailureReason = {
  /** Another app holds the microphone. */
  MicHeldByOtherApp: "micHeldByOtherApp",
  /** The 3 start retries ran out. */
  RetriesExhausted: "retriesExhausted",
  /** The microphone permission was revoked with voice on. */
  PermissionRevoked: "permissionRevoked",
} as const;
export type AudioFailureReason = (typeof AudioFailureReason)[keyof typeof AudioFailureReason];

/** The tag of every state. */
export type AudioRouteStateKind =
  | "Idle"
  | "Starting"
  | "Capturing"
  | "Restarting"
  | "Suspended"
  | "SettlingRouteLoss"
  | "Failed";

/**
 * The states of the audio route machine: the life cycle of the capture (session, recorder, restarts, Bluetooth).
 * Swift's `AudioRouteState`.
 *
 * Kotlin's sealed interface as one instance per state: the states without payload are constants
 * (`AudioRouteState.Idle`), `Suspended(cause)` and `Failed(reason)` give the same instance for the same payload, so
 * two equal states are always the same object (`===`), as Kotlin's `==`. {@link toString} is Swift's `description`
 * (`idle`, `suspended(interruption)`…).
 *
 * Android's `route/AudioRouteState.kt`.
 */
export class AudioRouteState {
  /** Voice off, audio session inactive. */
  static readonly Idle = new AudioRouteState("Idle", "idle", null, null);

  /**
   * A start in flight (configure the session and start the recorder, asynchronous). It absorbs the route events that
   * arrive halfway through the start.
   */
  static readonly Starting = new AudioRouteState("Starting", "starting", null, null);

  /** The recorder runs and delivers audio. */
  static readonly Capturing = new AudioRouteState("Capturing", "capturing", null, null);

  /** Teardown and restart retries in progress. */
  static readonly Restarting = new AudioRouteState("Restarting", "restarting", null, null);

  /**
   * The 2.5 s window after losing the Bluetooth route: restarts are frozen until the disconnection cascade settles and
   * it can be told whether another device stole it (cooldown) or the user handed over or took the headphones off.
   */
  static readonly SettlingRouteLoss = new AudioRouteState("SettlingRouteLoss", "settlingRouteLoss", null, null);

  private static readonly suspended = new Map<AudioSuspensionCause, AudioRouteState>();
  private static readonly failed = new Map<AudioFailureReason, AudioRouteState>();

  /** Frozen by an interruption (a call) or by the system's sleep: every route, recorder and watchdog event is dropped. */
  static Suspended(cause: AudioSuspensionCause): AudioRouteState {
    let state = AudioRouteState.suspended.get(cause);
    if (state === undefined) {
      state = new AudioRouteState("Suspended", `suspended(${cause})`, cause, null);
      AudioRouteState.suspended.set(cause, state);
    }
    return state;
  }

  /** A terminal failure; only a new activation by the user recovers from it. */
  static Failed(reason: AudioFailureReason): AudioRouteState {
    let state = AudioRouteState.failed.get(reason);
    if (state === undefined) {
      state = new AudioRouteState("Failed", `failed(${reason})`, null, reason);
      AudioRouteState.failed.set(reason, state);
    }
    return state;
  }

  readonly kind: AudioRouteStateKind;

  /** The cause of a `Suspended` state, null in the others. */
  readonly cause: AudioSuspensionCause | null;

  /** The reason of a `Failed` state, null in the others. */
  readonly reason: AudioFailureReason | null;

  /** Swift's `description`. */
  private readonly description: string;

  private constructor(
    kind: AudioRouteStateKind,
    description: string,
    cause: AudioSuspensionCause | null,
    reason: AudioFailureReason | null,
  ) {
    this.kind = kind;
    this.description = description;
    this.cause = cause;
    this.reason = reason;
  }

  /** Whether capture is alive or trying to be. */
  get isActive(): boolean {
    return this.kind !== "Idle" && this.kind !== "Failed";
  }

  /** Whether route and recorder events are ignored (restarts frozen). */
  get isFrozen(): boolean {
    return this.kind === "Suspended" || this.kind === "SettlingRouteLoss";
  }

  toString(): string {
    return this.description;
  }
}
