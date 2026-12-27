/**
 * Which input to prefer when moving the route (Swift's `AudioInputSelection`), a union tagged by `kind`. Its debug
 * text is {@link audioInputSelectionDescription}.
 */
export type AudioInputSelection =
  /** The input that just arrived ("the last one wins": get in the car and the car takes the voice). */
  | { readonly kind: "Port"; readonly id: string }
  /** The first Bluetooth input available. */
  | { readonly kind: "FirstAvailableBluetooth" }
  /** Clear the preference: the system picks the route. */
  | { readonly kind: "None" };

export const AudioInputSelection = {
  Port: (id: string): AudioInputSelection => ({ kind: "Port", id }),
  FirstAvailableBluetooth: Object.freeze({ kind: "FirstAvailableBluetooth" }) as AudioInputSelection,
  None: Object.freeze({ kind: "None" }) as AudioInputSelection,
} as const;

/** Kotlin's `toString` of a selection: `port(<id>)`, `firstAvailableBluetooth`, `none`. */
export function audioInputSelectionDescription(selection: AudioInputSelection): string {
  switch (selection.kind) {
    case "Port":
      return `port(${selection.id})`;
    case "FirstAvailableBluetooth":
      return "firstAvailableBluetooth";
    case "None":
      return "none";
  }
}

function sameSelection(a: AudioInputSelection, b: AudioInputSelection): boolean {
  return a.kind === b.kind && (a.kind !== "Port" || a.id === (b as typeof a).id);
}

/**
 * The timers the controller owns (Swift's `AudioRouteTimer`), a union tagged by `kind`. Every timer armed is cancelled
 * when the state it was armed in is left.
 */
export type AudioRouteTimer =
  /** Groups the cascade of route changes into one restart. */
  | { readonly kind: "Coalesce" }
  /** The settle window after losing the Bluetooth route, before telling theft from handover. */
  | { readonly kind: "Settle" }
  /** A start retry; `attempt` 0 is the start chained to the teardown. */
  | { readonly kind: "Retry"; readonly attempt: number }
  /** The safety net of the handoff race: we started on the speaker before the other device let go. */
  | { readonly kind: "BtHandoffCheck" };

export const AudioRouteTimer = {
  Coalesce: Object.freeze({ kind: "Coalesce" }) as AudioRouteTimer,
  Settle: Object.freeze({ kind: "Settle" }) as AudioRouteTimer,
  Retry: (attempt: number): AudioRouteTimer => ({ kind: "Retry", attempt }),
  BtHandoffCheck: Object.freeze({ kind: "BtHandoffCheck" }) as AudioRouteTimer,
} as const;

/** Swift's delays, copied literally: 1 s, 2.5 s, 0.5/1/2/3 s and 3 s (Kotlin's `delayMs`). */
export function audioRouteTimerDelayMs(timer: AudioRouteTimer): number {
  switch (timer.kind) {
    case "Coalesce":
      return 1_000;
    case "Settle":
      return 2_500;
    case "Retry":
      return timer.attempt === 0 ? 500 : timer.attempt * 1_000;
    case "BtHandoffCheck":
      return 3_000;
  }
}

/** The replacement and cancellation key: arming `Retry(2)` replaces `Retry(1)` (Kotlin's `kindKey`). */
export function audioRouteTimerKindKey(timer: AudioRouteTimer): string {
  switch (timer.kind) {
    case "Coalesce":
      return "coalesce";
    case "Settle":
      return "settle";
    case "Retry":
      return "retry";
    case "BtHandoffCheck":
      return "btHandoffCheck";
  }
}

/** Kotlin's `==` of two timers. */
export function audioRouteTimerEquals(a: AudioRouteTimer, b: AudioRouteTimer): boolean {
  return a.kind === b.kind && (a.kind !== "Retry" || a.attempt === (b as typeof a).attempt);
}

/**
 * The failure shown to the user (Swift's `AudioRouteFailureMessage`). The machine knows no strings: the handler maps
 * each one to a text key. Each value is Swift's `rawValue`.
 */
export const AudioRouteFailureMessage = {
  MicInUseByOtherApp: "micInUseByOtherApp",
  AudioRecoveryFailed: "audioRecoveryFailed",
  MicPermissionRevoked: "micPermissionRevoked",
} as const;
export type AudioRouteFailureMessage = (typeof AudioRouteFailureMessage)[keyof typeof AudioRouteFailureMessage];

/**
 * What the audio route machine asks for (Swift's `AudioRouteEffect`), a union tagged by `kind`. `ArmTimer`,
 * `ArmReclaimCooldown`, `ClearReclaimCooldown` and `SnapshotBluetoothInputs` are handled by `AudioRouteController`
 * itself; the rest go to its `AudioRouteEffectHandler`, in the order the table emitted them. Compare two with
 * {@link audioRouteEffectEquals}.
 *
 * Android's `route/AudioRouteEffect.kt`.
 */
export type AudioRouteEffect =
  // Session and recorder (their completions come back as events)
  /**
   * Configure and activate the audio session and start the recorder. With `allowBluetooth` false (reclaim cooldown)
   * Bluetooth is not requested. Completes with `StartSucceeded` or `StartFailed`.
   */
  | { readonly kind: "StartCapture"; readonly allowBluetooth: boolean }
  /** Stop and release the recorder. Completes with `TeardownCompleted`. */
  | { readonly kind: "TeardownEngine" }
  /** Deactivate the audio session. */
  | { readonly kind: "DeactivateSession" }
  /** Release the capture resources other than the recorder (watchdog, pending transcription). Terminal failures only. */
  | { readonly kind: "ReleaseCaptureResources" }
  | { readonly kind: "SetPreferredInput"; readonly selection: AudioInputSelection }
  /** Rebase the known Bluetooth inputs of the context on the ones available now (controller). */
  | { readonly kind: "SnapshotBluetoothInputs" }
  // Timers and cooldown (controller)
  | { readonly kind: "ArmTimer"; readonly timer: AudioRouteTimer }
  | { readonly kind: "ArmReclaimCooldown" }
  | { readonly kind: "ClearReclaimCooldown" }
  // Outward
  | { readonly kind: "NotifyInterrupted" }
  | { readonly kind: "NotifyRecovered" }
  | { readonly kind: "NotifyRecoveryFailed"; readonly message: AudioRouteFailureMessage }
  | { readonly kind: "NotifyHeadphonesLost" }
  | { readonly kind: "PlayReadyTone" };

/** The tag of every effect. */
export type AudioRouteEffectKind = AudioRouteEffect["kind"];

/** The effect of kind `K`. */
export type AudioRouteEffectOf<K extends AudioRouteEffectKind> = Extract<AudioRouteEffect, { kind: K }>;

function constant<K extends AudioRouteEffectKind>(kind: K): AudioRouteEffectOf<K> {
  return Object.freeze({ kind }) as AudioRouteEffectOf<K>;
}

/** The effects: a constant for each one without payload, a builder for each one with. */
export const AudioRouteEffect = {
  StartCapture: (allowBluetooth: boolean): AudioRouteEffectOf<"StartCapture"> => ({ kind: "StartCapture", allowBluetooth }),
  TeardownEngine: constant("TeardownEngine"),
  DeactivateSession: constant("DeactivateSession"),
  ReleaseCaptureResources: constant("ReleaseCaptureResources"),
  SetPreferredInput: (selection: AudioInputSelection): AudioRouteEffectOf<"SetPreferredInput"> => ({
    kind: "SetPreferredInput",
    selection,
  }),
  SnapshotBluetoothInputs: constant("SnapshotBluetoothInputs"),
  ArmTimer: (timer: AudioRouteTimer): AudioRouteEffectOf<"ArmTimer"> => ({ kind: "ArmTimer", timer }),
  ArmReclaimCooldown: constant("ArmReclaimCooldown"),
  ClearReclaimCooldown: constant("ClearReclaimCooldown"),
  NotifyInterrupted: constant("NotifyInterrupted"),
  NotifyRecovered: constant("NotifyRecovered"),
  NotifyRecoveryFailed: (message: AudioRouteFailureMessage): AudioRouteEffectOf<"NotifyRecoveryFailed"> => ({
    kind: "NotifyRecoveryFailed",
    message,
  }),
  NotifyHeadphonesLost: constant("NotifyHeadphonesLost"),
  PlayReadyTone: constant("PlayReadyTone"),
} as const;

/** Short name for the debug log (Swift's `shortName`, the same strings). */
export function audioRouteEffectShortName(effect: AudioRouteEffect): string {
  switch (effect.kind) {
    case "StartCapture":
      return `startCapture(bt:${effect.allowBluetooth})`;
    case "TeardownEngine":
      return "teardownEngine";
    case "DeactivateSession":
      return "deactivateSession";
    case "ReleaseCaptureResources":
      return "releaseCaptureResources";
    case "SetPreferredInput":
      return `setPreferredInput(${audioInputSelectionDescription(effect.selection)})`;
    case "SnapshotBluetoothInputs":
      return "snapshotBluetoothInputs";
    case "ArmTimer":
      return `armTimer(${audioRouteTimerKindKey(effect.timer)})`;
    case "ArmReclaimCooldown":
      return "armReclaimCooldown";
    case "ClearReclaimCooldown":
      return "clearReclaimCooldown";
    case "NotifyInterrupted":
      return "notifyInterrupted";
    case "NotifyRecovered":
      return "notifyRecovered";
    case "NotifyRecoveryFailed":
      return `notifyRecoveryFailed(${effect.message})`;
    case "NotifyHeadphonesLost":
      return "notifyHeadphonesLost";
    case "PlayReadyTone":
      return "playReadyTone";
  }
}

/** Kotlin's `==` of two effects: the same kind and the same payload. */
export function audioRouteEffectEquals(a: AudioRouteEffect, b: AudioRouteEffect): boolean {
  if (a.kind !== b.kind) return false;
  switch (a.kind) {
    case "StartCapture":
      return a.allowBluetooth === (b as typeof a).allowBluetooth;
    case "SetPreferredInput":
      return sameSelection(a.selection, (b as typeof a).selection);
    case "ArmTimer":
      return audioRouteTimerEquals(a.timer, (b as typeof a).timer);
    case "NotifyRecoveryFailed":
      return a.message === (b as typeof a).message;
    default:
      return true;
  }
}
