/** Where a start request comes from (Swift's `AudioStartOrigin`). Each value is Swift's `rawValue`. */
export const AudioStartOrigin = {
  /**
   * An explicit activation by the user: it clears the Bluetooth reclaim cooldown (asking for voice here makes
   * reclaiming the headphones legitimate again) and arms the handoff safety net.
   */
  User: "user",
  /** An internal restart (route change, watchdog): it respects the cooldown and arms no safety net. */
  InternalRestart: "internalRestart",
} as const;
export type AudioStartOrigin = (typeof AudioStartOrigin)[keyof typeof AudioStartOrigin];

/** Why an interruption began (Swift's `AudioInterruptionCause`). Each value is Swift's `rawValue`. */
export const AudioInterruptionCause = {
  /** A call or another app with priority: it may or may not end (`AppBecameActive` rescues). */
  Call: "call",
  /** The route was taken away from us (the communication device was lost). It never ends. */
  RouteDisconnected: "routeDisconnected",
} as const;
export type AudioInterruptionCause = (typeof AudioInterruptionCause)[keyof typeof AudioInterruptionCause];

/**
 * What the settle window after losing the Bluetooth route found (Swift's `BluetoothSettleOutcome`). The handler works
 * it out when the settle timer fires, when the device list is reliable, not when it is armed.
 */
export interface BluetoothSettleOutcome {
  /** Some Bluetooth input is still available. */
  readonly remainingBluetooth: boolean;
  /** A Bluetooth input other than the ones that left is available: a real handover (the car). */
  readonly hasTakeover: boolean;
  /** The "stop voice when the headphones are lost" setting is on: with no handover, voice stops. */
  readonly stopVoicePreferred: boolean;
}

/**
 * The inputs of the audio route machine (Swift's `AudioRouteEvent`). What produces each one on Linux and on macOS is
 * in crates/koe-voice/src/routes; the mobile events (calls, `AppBecameActive`) stay for parity and may have no
 * producer.
 *
 * Kotlin's sealed interface as a union tagged by `kind`, as `VoiceEvent`: the events without payload are constants
 * (`AudioRouteEvent.StopRequested`), the others are built by a function of the same name
 * (`AudioRouteEvent.StartRequested(AudioStartOrigin.User)`). Compare two with {@link audioRouteEventEquals}.
 *
 * Bluetooth inputs are identified by an id (Swift's port UID; on the desktop, the id the device producer chooses),
 * always the same for the same device.
 *
 * Android's `route/AudioRouteEvent.kt`, with Swift's desktop events recovered: `InputDeviceChanged`,
 * `SystemWillSleep` and `SystemDidWake`.
 */
export type AudioRouteEvent =
  // User
  | { readonly kind: "StartRequested"; readonly origin: AudioStartOrigin }
  | { readonly kind: "StopRequested" }
  // System
  /**
   * A new input device appeared. `justArrivedId` is the Bluetooth input that was not in the previous snapshot ("the
   * last one wins"); `snapshotIds` are the Bluetooth inputs available now, to rebase the context even when the event
   * is absorbed.
   */
  | {
      readonly kind: "RouteNewDeviceAvailable";
      readonly justArrivedId: string | null;
      readonly snapshotIds: ReadonlySet<string>;
    }
  /**
   * An input device of the route left. `bluetoothLeaverIds` are the Bluetooth inputs of the route that died (empty if
   * there was none); `snapshotIds` are the Bluetooth inputs available now: without rebasing them here, the one that
   * left would stay "known" and would not count as just arrived when it comes back.
   */
  | {
      readonly kind: "RouteDeviceLost";
      readonly bluetoothLeaverIds: ReadonlySet<string>;
      readonly snapshotIds: ReadonlySet<string>;
    }
  | { readonly kind: "InterruptionBegan"; readonly cause: AudioInterruptionCause }
  | { readonly kind: "InterruptionEnded"; readonly shouldResume: boolean; readonly appActive: boolean }
  | { readonly kind: "AppBecameActive" }
  | { readonly kind: "MediaServicesReset" }
  /** The audio configuration changed under the recorder. */
  | { readonly kind: "EngineConfigChanged"; readonly engineRunning: boolean }
  /** The default input device changed (Swift's macOS-only event, recovered for the desktop). */
  | { readonly kind: "InputDeviceChanged" }
  /** The input device died. */
  | { readonly kind: "InputDeviceDied" }
  /** The sample rate changed under the recorder. */
  | { readonly kind: "SampleRateChanged" }
  /** The system is about to sleep, or another user takes the session (Swift's macOS-only event, recovered). */
  | { readonly kind: "SystemWillSleep" }
  /** The system woke up (Swift's macOS-only event, recovered). */
  | { readonly kind: "SystemDidWake" }
  // Internal (the handler and the timers)
  | { readonly kind: "StartSucceeded"; readonly routeHasBluetooth: boolean }
  | { readonly kind: "StartFailed"; readonly micHeld: boolean }
  | { readonly kind: "TeardownCompleted" }
  | { readonly kind: "CoalesceTimerFired" }
  | { readonly kind: "SettleTimerFired"; readonly outcome: BluetoothSettleOutcome }
  | { readonly kind: "RetryTimerFired" }
  | { readonly kind: "BtHandoffCheckFired"; readonly idleBluetoothAvailable: boolean }
  /** The watchdog saw no audio delivered for too long while capturing. */
  | { readonly kind: "WatchdogTapStale" }
  /**
   * The microphone permission was revoked while capturing, found by the watchdog through absolute silence. Silence
   * with the permission granted produces no event.
   */
  | { readonly kind: "MicPermissionRevoked" };

/** The tag of every event. */
export type AudioRouteEventKind = AudioRouteEvent["kind"];

/** The event of kind `K`. */
export type AudioRouteEventOf<K extends AudioRouteEventKind> = Extract<AudioRouteEvent, { kind: K }>;

function constant<K extends AudioRouteEventKind>(kind: K): AudioRouteEventOf<K> {
  return Object.freeze({ kind }) as AudioRouteEventOf<K>;
}

/** The events: a constant for each one without payload, a builder for each one with. */
export const AudioRouteEvent = {
  // User
  StartRequested: (origin: AudioStartOrigin): AudioRouteEventOf<"StartRequested"> => ({ kind: "StartRequested", origin }),
  StopRequested: constant("StopRequested"),
  // System
  RouteNewDeviceAvailable: (
    justArrivedId: string | null,
    snapshotIds: Iterable<string>,
  ): AudioRouteEventOf<"RouteNewDeviceAvailable"> => ({
    kind: "RouteNewDeviceAvailable",
    justArrivedId,
    snapshotIds: new Set(snapshotIds),
  }),
  RouteDeviceLost: (
    bluetoothLeaverIds: Iterable<string>,
    snapshotIds: Iterable<string>,
  ): AudioRouteEventOf<"RouteDeviceLost"> => ({
    kind: "RouteDeviceLost",
    bluetoothLeaverIds: new Set(bluetoothLeaverIds),
    snapshotIds: new Set(snapshotIds),
  }),
  InterruptionBegan: (cause: AudioInterruptionCause): AudioRouteEventOf<"InterruptionBegan"> => ({
    kind: "InterruptionBegan",
    cause,
  }),
  InterruptionEnded: (shouldResume: boolean, appActive: boolean): AudioRouteEventOf<"InterruptionEnded"> => ({
    kind: "InterruptionEnded",
    shouldResume,
    appActive,
  }),
  AppBecameActive: constant("AppBecameActive"),
  MediaServicesReset: constant("MediaServicesReset"),
  EngineConfigChanged: (engineRunning: boolean): AudioRouteEventOf<"EngineConfigChanged"> => ({
    kind: "EngineConfigChanged",
    engineRunning,
  }),
  InputDeviceChanged: constant("InputDeviceChanged"),
  InputDeviceDied: constant("InputDeviceDied"),
  SampleRateChanged: constant("SampleRateChanged"),
  SystemWillSleep: constant("SystemWillSleep"),
  SystemDidWake: constant("SystemDidWake"),
  // Internal
  StartSucceeded: (routeHasBluetooth: boolean): AudioRouteEventOf<"StartSucceeded"> => ({
    kind: "StartSucceeded",
    routeHasBluetooth,
  }),
  StartFailed: (micHeld: boolean): AudioRouteEventOf<"StartFailed"> => ({ kind: "StartFailed", micHeld }),
  TeardownCompleted: constant("TeardownCompleted"),
  CoalesceTimerFired: constant("CoalesceTimerFired"),
  SettleTimerFired: (outcome: BluetoothSettleOutcome): AudioRouteEventOf<"SettleTimerFired"> => ({
    kind: "SettleTimerFired",
    outcome,
  }),
  RetryTimerFired: constant("RetryTimerFired"),
  BtHandoffCheckFired: (idleBluetoothAvailable: boolean): AudioRouteEventOf<"BtHandoffCheckFired"> => ({
    kind: "BtHandoffCheckFired",
    idleBluetoothAvailable,
  }),
  WatchdogTapStale: constant("WatchdogTapStale"),
  MicPermissionRevoked: constant("MicPermissionRevoked"),
} as const;

/** Short name for the debug log (Swift's `shortName`, the same strings). */
export function audioRouteEventShortName(event: AudioRouteEvent): string {
  switch (event.kind) {
    case "StartRequested":
      return `startRequested(${event.origin})`;
    case "StopRequested":
      return "stopRequested";
    case "RouteNewDeviceAvailable":
      return `routeNewDevice(${event.justArrivedId ?? "none"})`;
    case "RouteDeviceLost":
      return `routeDeviceLost(bt:${event.bluetoothLeaverIds.size})`;
    case "InterruptionBegan":
      return `interruptionBegan(${event.cause})`;
    case "InterruptionEnded":
      return `interruptionEnded(resume:${event.shouldResume},active:${event.appActive})`;
    case "AppBecameActive":
      return "appBecameActive";
    case "MediaServicesReset":
      return "mediaServicesReset";
    case "EngineConfigChanged":
      return `engineConfigChanged(running:${event.engineRunning})`;
    case "InputDeviceChanged":
      return "inputDeviceChanged";
    case "InputDeviceDied":
      return "inputDeviceDied";
    case "SampleRateChanged":
      return "sampleRateChanged";
    case "SystemWillSleep":
      return "systemWillSleep";
    case "SystemDidWake":
      return "systemDidWake";
    case "StartSucceeded":
      return `startSucceeded(bt:${event.routeHasBluetooth})`;
    case "StartFailed":
      return `startFailed(micHeld:${event.micHeld})`;
    case "TeardownCompleted":
      return "teardownCompleted";
    case "CoalesceTimerFired":
      return "coalesceTimerFired";
    case "SettleTimerFired":
      return "settleTimerFired";
    case "RetryTimerFired":
      return "retryTimerFired";
    case "BtHandoffCheckFired":
      return `btHandoffCheckFired(idle:${event.idleBluetoothAvailable})`;
    case "WatchdogTapStale":
      return "watchdogTapStale";
    case "MicPermissionRevoked":
      return "micPermissionRevoked";
  }
}

function sameSet(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  return a.size === b.size && [...a].every((id) => b.has(id));
}

/** Kotlin's `==` of two events: the same kind and the same payload (sets by content). */
export function audioRouteEventEquals(a: AudioRouteEvent, b: AudioRouteEvent): boolean {
  if (a.kind !== b.kind) return false;
  switch (a.kind) {
    case "StartRequested":
      return a.origin === (b as typeof a).origin;
    case "RouteNewDeviceAvailable": {
      const other = b as typeof a;
      return a.justArrivedId === other.justArrivedId && sameSet(a.snapshotIds, other.snapshotIds);
    }
    case "RouteDeviceLost": {
      const other = b as typeof a;
      return sameSet(a.bluetoothLeaverIds, other.bluetoothLeaverIds) && sameSet(a.snapshotIds, other.snapshotIds);
    }
    case "InterruptionBegan":
      return a.cause === (b as typeof a).cause;
    case "InterruptionEnded": {
      const other = b as typeof a;
      return a.shouldResume === other.shouldResume && a.appActive === other.appActive;
    }
    case "EngineConfigChanged":
      return a.engineRunning === (b as typeof a).engineRunning;
    case "StartSucceeded":
      return a.routeHasBluetooth === (b as typeof a).routeHasBluetooth;
    case "StartFailed":
      return a.micHeld === (b as typeof a).micHeld;
    case "SettleTimerFired": {
      const x = a.outcome;
      const y = (b as typeof a).outcome;
      return (
        x.remainingBluetooth === y.remainingBluetooth &&
        x.hasTakeover === y.hasTakeover &&
        x.stopVoicePreferred === y.stopVoicePreferred
      );
    }
    case "BtHandoffCheckFired":
      return a.idleBluetoothAvailable === (b as typeof a).idleBluetoothAvailable;
    default:
      return true;
  }
}
