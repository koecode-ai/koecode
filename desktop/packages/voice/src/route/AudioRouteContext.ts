import { AudioStartOrigin } from "./AudioRouteEvent";

/** The fields of an {@link AudioRouteContext}, each with its default in {@link AudioRouteContext.Initial}. */
export interface AudioRouteContextFields {
  /** Start retries used (at most `AudioRouteTransitions.MAX_START_RETRIES`). */
  readonly retryCount: number;
  /** The interruption ended with the app in the background: the restart waits for `AppBecameActive`. */
  readonly resumeOnForeground: boolean;
  /**
   * Until when not to reclaim Bluetooth, in `MonotonicClock` milliseconds. Armed when another device took the
   * Bluetooth route; meanwhile starts go without Bluetooth and set no preference. A start by the user clears it.
   */
  readonly reclaimCooldownUntilMs: number | null;
  /** The Bluetooth inputs already known: the base of the "last one wins" diff. */
  readonly knownBluetoothInputIds: ReadonlySet<string>;
  /** The Bluetooth inputs of the route that died (while settling): a real handover is a different one. */
  readonly bluetoothLeaverIds: ReadonlySet<string>;
  /** Play the ready tone on the next successful start (a Bluetooth handoff restart). */
  readonly pendingReadyTone: boolean;
  /** Where the start in progress comes from: decides `NotifyRecovered` and the handoff safety net. */
  readonly startOrigin: AudioStartOrigin;
  /** Capture (or a restart) was running when the suspension came: decides whether its end restarts. */
  readonly wasRecordingAtSuspension: boolean;
  /** Voice was told `NotifyInterrupted` and the route is still to tell it `NotifyRecovered`. */
  readonly isInterrupted: boolean;
}

const DEFAULTS: AudioRouteContextFields = {
  retryCount: 0,
  resumeOnForeground: false,
  reclaimCooldownUntilMs: null,
  knownBluetoothInputIds: new Set<string>(),
  bluetoothLeaverIds: new Set<string>(),
  pendingReadyTone: false,
  startOrigin: AudioStartOrigin.User,
  wasRecordingAtSuspension: false,
  isInterrupted: false,
};

/**
 * What conditions the audio route transitions without being a state (Swift's `AudioRouteContext`). Immutable: the
 * transitions return a changed copy ({@link copy}).
 *
 * Android's `route/AudioRouteContext.kt` (a data class: compare two with `toEqual`).
 */
export class AudioRouteContext implements AudioRouteContextFields {
  /** The context the machine starts with. */
  static readonly Initial = new AudioRouteContext();

  readonly retryCount: number;
  readonly resumeOnForeground: boolean;
  readonly reclaimCooldownUntilMs: number | null;
  readonly knownBluetoothInputIds: ReadonlySet<string>;
  readonly bluetoothLeaverIds: ReadonlySet<string>;
  readonly pendingReadyTone: boolean;
  readonly startOrigin: AudioStartOrigin;
  readonly wasRecordingAtSuspension: boolean;
  readonly isInterrupted: boolean;

  constructor(fields: Partial<AudioRouteContextFields> = {}) {
    const all: AudioRouteContextFields = { ...DEFAULTS, ...fields };
    this.retryCount = all.retryCount;
    this.resumeOnForeground = all.resumeOnForeground;
    this.reclaimCooldownUntilMs = all.reclaimCooldownUntilMs;
    this.knownBluetoothInputIds = all.knownBluetoothInputIds;
    this.bluetoothLeaverIds = all.bluetoothLeaverIds;
    this.pendingReadyTone = all.pendingReadyTone;
    this.startOrigin = all.startOrigin;
    this.wasRecordingAtSuspension = all.wasRecordingAtSuspension;
    this.isInterrupted = all.isInterrupted;
  }

  /** Kotlin's `copy`: the same context with `change` applied. */
  copy(change: Partial<AudioRouteContextFields>): AudioRouteContext {
    return new AudioRouteContext({ ...this.fields(), ...change });
  }

  /** Whether the Bluetooth reclaim cooldown is still running at `nowMs`. */
  isInReclaimCooldown(nowMs: number): boolean {
    const until = this.reclaimCooldownUntilMs;
    if (until === null) return false;
    return nowMs < until;
  }

  private fields(): AudioRouteContextFields {
    return {
      retryCount: this.retryCount,
      resumeOnForeground: this.resumeOnForeground,
      reclaimCooldownUntilMs: this.reclaimCooldownUntilMs,
      knownBluetoothInputIds: this.knownBluetoothInputIds,
      bluetoothLeaverIds: this.bluetoothLeaverIds,
      pendingReadyTone: this.pendingReadyTone,
      startOrigin: this.startOrigin,
      wasRecordingAtSuspension: this.wasRecordingAtSuspension,
      isInterrupted: this.isInterrupted,
    };
  }
}
