import type { AudioRouteContext } from "./AudioRouteContext";
import {
  AudioInputSelection,
  AudioRouteEffect,
  audioRouteEffectEquals,
  audioRouteEffectShortName,
  AudioRouteFailureMessage,
  AudioRouteTimer,
} from "./AudioRouteEffect";
import {
  AudioInterruptionCause,
  type AudioRouteEvent,
  type AudioRouteEventOf,
  AudioStartOrigin,
} from "./AudioRouteEvent";
import { AudioFailureReason, AudioRouteState, AudioSuspensionCause } from "./AudioRouteState";

const {
  ArmReclaimCooldown,
  ArmTimer,
  ClearReclaimCooldown,
  DeactivateSession,
  NotifyHeadphonesLost,
  NotifyInterrupted,
  NotifyRecovered,
  NotifyRecoveryFailed,
  PlayReadyTone,
  ReleaseCaptureResources,
  SetPreferredInput,
  SnapshotBluetoothInputs,
  StartCapture,
  TeardownEngine,
} = AudioRouteEffect;
const { Capturing, Idle, Restarting, SettlingRouteLoss, Starting } = AudioRouteState;

/** A context change of a transition. */
export type AudioRouteContextUpdate = (context: AudioRouteContext) => AudioRouteContext;

/**
 * The outcome of a transition (Swift's `AudioRouteTransition`): the new state (null = stay in the current one), the
 * effects to run in order and the context change, if any. Equal by state and effects ({@link equals}), like
 * `VoiceTransition`: the context change is a function and does not take part.
 *
 * Android's `AudioRouteTransition` of `route/AudioRouteTransitions.kt`.
 */
export class AudioRouteTransition {
  readonly newState: AudioRouteState | null;
  readonly effects: readonly AudioRouteEffect[];
  readonly contextUpdate: AudioRouteContextUpdate | null;

  constructor(
    newState: AudioRouteState | null,
    effects: readonly AudioRouteEffect[] = [],
    contextUpdate: AudioRouteContextUpdate | null = null,
  ) {
    this.newState = newState;
    this.effects = effects;
    this.contextUpdate = contextUpdate;
  }

  /** A transition that keeps the current state (Swift's `.stay`). */
  static stay(effects: readonly AudioRouteEffect[] = [], contextUpdate: AudioRouteContextUpdate | null = null): AudioRouteTransition {
    return new AudioRouteTransition(null, effects, contextUpdate);
  }

  equals(other: unknown): boolean {
    return (
      other instanceof AudioRouteTransition &&
      this.newState === other.newState &&
      this.effects.length === other.effects.length &&
      this.effects.every((effect, index) => audioRouteEffectEquals(effect, other.effects[index]!))
    );
  }

  toString(): string {
    const state = this.newState === null ? "stay" : this.newState.toString();
    return `AudioRouteTransition(${state}, [${this.effects.map(audioRouteEffectShortName).join(", ")}])`;
  }
}

/** Shorthand for the table's cases that change state. */
function goTo(
  newState: AudioRouteState,
  effects: readonly AudioRouteEffect[] = [],
  update: AudioRouteContextUpdate | null = null,
): AudioRouteTransition {
  return new AudioRouteTransition(newState, effects, update);
}

const stay = AudioRouteTransition.stay;

/** Start retries before giving up. */
const MAX_START_RETRIES = 3;

/** How long the Bluetooth reclaim cooldown lasts (30 s). */
const RECLAIM_COOLDOWN_MS = 30_000;

/**
 * The transition table of the audio route machine, translated case by case from Android's
 * `route/AudioRouteTransitions.kt`, itself Swift's `AudioRouteTransitionTable` (apple/Shared/AudioFSM), which defines the shared scenarios.
 *
 * Deterministic and pure: (state, event, context, now) gives one outcome, and null means the event is ignored in that
 * state. It reads no clock: the instant comes in {@link transition}'s `nowMs`.
 *
 * Differences from Android, for the desktop: Swift's desktop rows are back, in Swift's places
 * (`SystemWillSleep` from starting, capturing, restarting and settling; `SystemDidWake` from a sleep suspension;
 * `InputDeviceChanged` coalesced with the other device notifications). As on Android, the reclaim cooldown is armed
 * only when the controller enables it.
 */
export const AudioRouteTransitions = {
  MAX_START_RETRIES,
  RECLAIM_COOLDOWN_MS,

  /**
   * The transition for `event` in `state`, or null if the event is ignored there.
   *
   * @param nowMs the controller's monotonic now, compared with the cooldown (Swift's `now`).
   * @param reclaimCooldownEnabled whether losing the Bluetooth route to another device arms the 30 s reclaim cooldown
   *   (the "AirPods war" defence). Off, the table never asks for it.
   */
  transition(
    state: AudioRouteState,
    event: AudioRouteEvent,
    context: AudioRouteContext,
    nowMs: number,
    reclaimCooldownEnabled: boolean,
  ): AudioRouteTransition | null {
    const result = baseTransition(state, event, context, nowMs, reclaimCooldownEnabled);
    if (result === null) return null;
    const isInterrupted = interruptedAfter(result.newState ?? state, result.effects, context);
    if (isInterrupted === context.isInterrupted) return result;
    const update = result.contextUpdate;
    return new AudioRouteTransition(result.newState, result.effects, (c) => (update ? update(c) : c).copy({ isInterrupted }));
  },
} as const;

/** Stopped or failed, the route has no recovery to tell. */
function interruptedAfter(state: AudioRouteState, effects: readonly AudioRouteEffect[], context: AudioRouteContext): boolean {
  if (state.kind === "Idle" || state.kind === "Failed" || effects.includes(NotifyRecovered)) return false;
  return context.isInterrupted || effects.includes(NotifyInterrupted);
}

function baseTransition(
  state: AudioRouteState,
  event: AudioRouteEvent,
  context: AudioRouteContext,
  nowMs: number,
  reclaimCooldownEnabled: boolean,
): AudioRouteTransition | null {
  // Stop: the same from every active state. Changing state cancels every timer, so no zombie restart can fire
  // afterwards.
  if (event.kind === "StopRequested") {
    if (state === Idle) return stay();
    return goTo(Idle, [TeardownEngine, DeactivateSession], (c) =>
      c.copy({
        retryCount: 0,
        resumeOnForeground: false,
        bluetoothLeaverIds: new Set(),
        pendingReadyTone: false,
        wasRecordingAtSuspension: false,
      }),
    );
  }

  switch (state.kind) {
    case "Idle":
      return event.kind === "StartRequested" ? startTransition(event.origin, context, nowMs) : null;
    case "Starting":
      return starting(event, context, nowMs);
    case "Capturing":
      return capturing(event, context, nowMs);
    case "Restarting":
      return restarting(event, context, nowMs);
    case "Suspended":
      return suspended(state, event, context);
    case "SettlingRouteLoss":
      return settlingRouteLoss(event, reclaimCooldownEnabled);
    case "Failed":
      return event.kind === "StartRequested" ? startTransition(event.origin, context, nowMs) : null;
  }
}

function starting(event: AudioRouteEvent, context: AudioRouteContext, nowMs: number): AudioRouteTransition | null {
  switch (event.kind) {
    case "StartSucceeded": {
      const effects: AudioRouteEffect[] = [SnapshotBluetoothInputs];
      if (context.pendingReadyTone) effects.push(PlayReadyTone);
      if (context.startOrigin === AudioStartOrigin.InternalRestart) effects.push(NotifyRecovered);
      // The handoff safety net: only on starts by the user that came up WITHOUT Bluetooth and with no cooldown
      // (re-arming it on internal restarts stole the headphones from whoever took them).
      if (!event.routeHasBluetooth && context.startOrigin === AudioStartOrigin.User && !context.isInReclaimCooldown(nowMs)) {
        effects.push(ArmTimer(AudioRouteTimer.BtHandoffCheck));
      }
      return goTo(Capturing, effects, (c) => c.copy({ retryCount: 0, pendingReadyTone: false }));
    }

    case "StartFailed":
      return startFailed(event, context);

    case "RetryTimerFired":
      return retryTimerFired(context, nowMs);

    // Starting is always a start by the USER (internal restarts live in restarting): it was not capturing yet, so the
    // end of the interruption does not restart.
    case "InterruptionBegan":
      return interruptionBeganTransition(event.cause, false, false);

    // Absorbed by the state, but the snapshot must stay current for the next diff.
    case "RouteNewDeviceAvailable":
      return stay([], (c) => snapshotUpdate(c, event.snapshotIds));

    // Bluetooth loss is detected even with a start in flight: freeze BEFORE the config change fires its own restart.
    case "RouteDeviceLost":
      if (event.bluetoothLeaverIds.size === 0) return stay([], (c) => snapshotUpdate(c, event.snapshotIds));
      return settleTransition(event, [ArmTimer(AudioRouteTimer.Settle)]);

    // The start in flight will read the final configuration.
    case "EngineConfigChanged":
      return stay();

    case "MediaServicesReset":
      return internalRestart(TeardownEngine);

    // Swift's desktop row: the system goes to sleep with a start in flight.
    case "SystemWillSleep":
      return sleepTransition();

    default:
      return null;
  }
}

function capturing(event: AudioRouteEvent, context: AudioRouteContext, nowMs: number): AudioRouteTransition | null {
  switch (event.kind) {
    case "RouteNewDeviceAvailable": {
      const effects: AudioRouteEffect[] = [];
      const arrived = event.justArrivedId;
      if (context.isInReclaimCooldown(nowMs)) {
        // We just lost Bluetooth to another device: setting a preference here was the other arm of the theft loop.
      } else if (arrived !== null) {
        // The last one wins: the Bluetooth just connected takes the voice even with the headphones still on, like a
        // real call.
        effects.push(SetPreferredInput(AudioInputSelection.Port(arrived)));
      } else {
        effects.push(SetPreferredInput(AudioInputSelection.FirstAvailableBluetooth));
      }
      // Warn before the restart: it cuts the speech in progress.
      effects.push(NotifyInterrupted);
      // Coalesce the cascade into ONE restart: one per event cycled the Bluetooth link 2-3 times.
      effects.push(ArmTimer(AudioRouteTimer.Coalesce));
      return stay(effects, (c) => snapshotUpdate(c, event.snapshotIds));
    }

    case "RouteDeviceLost":
      if (event.bluetoothLeaverIds.size === 0) {
        // No Bluetooth involved (a wired headset): clear the preference and coalesce a restart.
        return stay(
          [SetPreferredInput(AudioInputSelection.None), NotifyInterrupted, ArmTimer(AudioRouteTimer.Coalesce)],
          (c) => snapshotUpdate(c, event.snapshotIds),
        );
      }
      // Bluetooth LEFT us: freeze restarts until the cascade settles and decide then (theft or handover/taking them
      // off).
      return settleTransition(event, [
        SetPreferredInput(AudioInputSelection.None),
        NotifyInterrupted,
        ArmTimer(AudioRouteTimer.Settle),
      ]);

    case "EngineConfigChanged":
      return event.engineRunning ? null : stay([ArmTimer(AudioRouteTimer.Coalesce)]);

    case "CoalesceTimerFired":
      return internalRestart(TeardownEngine);

    case "InterruptionBegan":
      return interruptionBeganTransition(event.cause, true, true);

    // An end with no begin processed: the recorder may be dead. Restart now rather than wait for the watchdog.
    case "InterruptionEnded":
      return internalRestart(NotifyInterrupted, TeardownEngine);

    // Only a really dead recorder restarts; silence with the permission granted sends no event.
    case "WatchdogTapStale":
      return internalRestart(NotifyInterrupted, TeardownEngine);

    // Restarting does not help without the permission: full stop and terminal failure.
    case "MicPermissionRevoked":
      return goTo(AudioRouteState.Failed(AudioFailureReason.PermissionRevoked), [
        NotifyInterrupted,
        TeardownEngine,
        ReleaseCaptureResources,
        DeactivateSession,
        NotifyRecoveryFailed(AudioRouteFailureMessage.MicPermissionRevoked),
      ]);

    case "MediaServicesReset":
      return internalRestart(NotifyInterrupted, TeardownEngine);

    case "BtHandoffCheckFired":
      if (!event.idleBluetoothAvailable) return null;
      // The handoff race: we started on the speaker before the other device let go of the headphones. Restart on
      // Bluetooth with the ready tone so the user hears voice moved.
      return goTo(Restarting, [SetPreferredInput(AudioInputSelection.FirstAvailableBluetooth), TeardownEngine], (c) =>
        c.copy({ startOrigin: AudioStartOrigin.InternalRestart, retryCount: 0, pendingReadyTone: true }),
      );

    // Chained device notifications (they come 1-3 s apart when a device leaves): coalesce them instead of a restart
    // storm. Swift's row, with the desktop's InputDeviceChanged back.
    case "InputDeviceChanged":
    case "InputDeviceDied":
    case "SampleRateChanged":
      return stay([NotifyInterrupted, ArmTimer(AudioRouteTimer.Coalesce)]);

    // Swift's desktop row.
    case "SystemWillSleep":
      return sleepTransition();

    default:
      return null;
  }
}

function restarting(event: AudioRouteEvent, context: AudioRouteContext, nowMs: number): AudioRouteTransition | null {
  switch (event.kind) {
    // The start chained to the end of the teardown (attempt 0 = 0.5 s).
    case "TeardownCompleted":
      return stay([ArmTimer(AudioRouteTimer.Retry(0))]);

    case "StartSucceeded": {
      const effects: AudioRouteEffect[] = [SnapshotBluetoothInputs];
      if (context.pendingReadyTone) effects.push(PlayReadyTone);
      effects.push(NotifyRecovered);
      return goTo(Capturing, effects, (c) => c.copy({ retryCount: 0, pendingReadyTone: false }));
    }

    case "StartFailed":
      return startFailed(event, context);

    case "RetryTimerFired":
      return retryTimerFired(context, nowMs);

    // A Bluetooth handover halfway through a restart: freeze. Leaving restarting cancels the pending retry.
    case "RouteDeviceLost":
      if (event.bluetoothLeaverIds.size === 0) return stay([], (c) => snapshotUpdate(c, event.snapshotIds));
      return settleTransition(event, [ArmTimer(AudioRouteTimer.Settle)]);

    // The coming start will pick up the new route.
    case "RouteNewDeviceAvailable":
      return stay([], (c) => snapshotUpdate(c, event.snapshotIds));

    // A restart implies previous capture: it counts as live.
    case "InterruptionBegan":
      return interruptionBeganTransition(event.cause, false, true);

    case "MediaServicesReset":
      return stay([TeardownEngine]);

    // Swift's desktop row.
    case "SystemWillSleep":
      return sleepTransition();

    default:
      return null;
  }
}

function suspended(state: AudioRouteState, event: AudioRouteEvent, context: AudioRouteContext): AudioRouteTransition | null {
  switch (event.kind) {
    case "InterruptionEnded":
      if (!context.wasRecordingAtSuspension) return goTo(Idle);
      // Starting in the background fails: wait for AppBecameActive. (shouldResume is only logged: today it restarts
      // whenever there was capture, frozen behaviour.)
      if (!event.appActive) return stay([], (c) => c.copy({ resumeOnForeground: true }));
      return internalRestart(TeardownEngine);

    // Rescues both resumeOnForeground and a hung suspension (an interruption that never ended).
    case "AppBecameActive":
      return context.wasRecordingAtSuspension ? internalRestart(TeardownEngine) : null;

    // Swift's desktop row: on waking up it does NOT restart by itself; the voice layer decides whether to reactivate.
    case "SystemDidWake":
      return state.cause === AudioSuspensionCause.SystemSleep ? goTo(Idle) : null;

    case "InterruptionBegan":
      return stay([], (c) => c.copy({ wasRecordingAtSuspension: true }));

    // Frozen, but the snapshot stays current.
    case "RouteNewDeviceAvailable":
    case "RouteDeviceLost":
      return stay([], (c) => snapshotUpdate(c, event.snapshotIds));

    // The reset invalidates the half-done interruption: rebuild if there was capture.
    case "MediaServicesReset":
      return context.wasRecordingAtSuspension ? internalRestart(NotifyInterrupted, TeardownEngine) : goTo(Idle);

    default:
      return null;
  }
}

function settlingRouteLoss(event: AudioRouteEvent, reclaimCooldownEnabled: boolean): AudioRouteTransition | null {
  switch (event.kind) {
    case "SettleTimerFired": {
      const outcome = event.outcome;
      if (!outcome.hasTakeover && outcome.stopVoicePreferred) {
        // No handover and the setting on: taking the headphones off means "I stop for a moment", so voice stops
        // instead of moving to the speaker.
        return goTo(Idle, [NotifyHeadphonesLost, TeardownEngine, DeactivateSession], (c) =>
          c.copy({ bluetoothLeaverIds: new Set() }),
        );
      }
      const effects: AudioRouteEffect[] = [SetPreferredInput(AudioInputSelection.None)];
      if (!outcome.remainingBluetooth && reclaimCooldownEnabled) {
        // Bluetooth vanished: another device took it. Cooldown: the next start goes WITHOUT Bluetooth so as not to
        // steal it back. Only when the controller enables it.
        effects.push(ArmReclaimCooldown);
      }
      // With Bluetooth left (the car, or the leaver itself because the user took them off): a normal restart that
      // picks it; voice must not fall to the computer's speaker.
      effects.push(TeardownEngine);
      return goTo(Restarting, effects, (c) =>
        c.copy({ startOrigin: AudioStartOrigin.InternalRestart, retryCount: 0, bluetoothLeaverIds: new Set() }),
      );
    }

    // A real end came while waiting on a routeDisconnected: the interruption rules (leaving cancels the settle timer).
    case "InterruptionEnded":
      if (!event.appActive) {
        return goTo(AudioRouteState.Suspended(AudioSuspensionCause.Interruption), [], (c) =>
          c.copy({ resumeOnForeground: true, wasRecordingAtSuspension: true }),
        );
      }
      return internalRestart(TeardownEngine);

    case "InterruptionBegan":
      if (event.cause === AudioInterruptionCause.Call) {
        return goTo(AudioRouteState.Suspended(AudioSuspensionCause.Interruption), [], (c) =>
          c.copy({ wasRecordingAtSuspension: true }),
        );
      }
      // RouteDisconnected: already settling that very loss.
      return stay();

    // The whole stack died: the settle window no longer applies.
    case "MediaServicesReset":
      return internalRestart(NotifyInterrupted, TeardownEngine);

    // The pending check already decides; only rebase the snapshot.
    case "RouteDeviceLost":
    case "RouteNewDeviceAvailable":
      return stay([], (c) => snapshotUpdate(c, event.snapshotIds));

    // Swift's desktop row.
    case "SystemWillSleep":
      return sleepTransition();

    default:
      return null;
  }
}

// Rows shared by starting and restarting

function startFailed(event: AudioRouteEventOf<"StartFailed">, context: AudioRouteContext): AudioRouteTransition {
  if (event.micHeld) {
    // Retrying does not help until the other app lets go of the mic. A start by the user only notifies the
    // interruption; a restart gives up with recoveryFailed.
    const effects =
      context.startOrigin === AudioStartOrigin.User
        ? [NotifyInterrupted]
        : [NotifyRecoveryFailed(AudioRouteFailureMessage.MicInUseByOtherApp)];
    return goTo(AudioRouteState.Failed(AudioFailureReason.MicHeldByOtherApp), effects);
  }
  // A failed start by the USER does not retry: retrying in the background would open the mic after the error was
  // shown, with voice already off. Only internal restarts retry.
  if (context.startOrigin !== AudioStartOrigin.InternalRestart) {
    return goTo(AudioRouteState.Failed(AudioFailureReason.RetriesExhausted));
  }
  if (context.retryCount < MAX_START_RETRIES) {
    const nextAttempt = context.retryCount + 1;
    return stay([ArmTimer(AudioRouteTimer.Retry(nextAttempt))], (c) => c.copy({ retryCount: nextAttempt }));
  }
  return goTo(AudioRouteState.Failed(AudioFailureReason.RetriesExhausted), [
    NotifyRecoveryFailed(AudioRouteFailureMessage.AudioRecoveryFailed),
  ]);
}

function retryTimerFired(context: AudioRouteContext, nowMs: number): AudioRouteTransition {
  return stay([StartCapture(!context.isInReclaimCooldown(nowMs))]);
}

// Helpers

/** A start from idle or failed. */
function startTransition(origin: AudioStartOrigin, context: AudioRouteContext, nowMs: number): AudioRouteTransition {
  const effects: AudioRouteEffect[] = [];
  let allowBluetooth: boolean;
  if (origin === AudioStartOrigin.User) {
    // An explicit activation: reclaiming Bluetooth is legitimate again.
    effects.push(ClearReclaimCooldown);
    allowBluetooth = true;
  } else {
    allowBluetooth = !context.isInReclaimCooldown(nowMs);
  }
  effects.push(StartCapture(allowBluetooth));
  return goTo(Starting, effects, (c) =>
    c.copy({ retryCount: 0, startOrigin: origin, resumeOnForeground: false, wasRecordingAtSuspension: false }),
  );
}

/**
 * Entering a suspension for a system interruption. RouteDisconnected is not a call: the route was taken away, so it
 * settles. `wasLive` = there was real capture (or an internal restart) when it came; if not (a start by the USER still
 * in flight), the end of the interruption does not restart, because reopening the mic would leave voice off for the
 * user but capturing.
 */
function interruptionBeganTransition(cause: AudioInterruptionCause, notify: boolean, wasLive: boolean): AudioRouteTransition {
  const effects: AudioRouteEffect[] = notify ? [NotifyInterrupted] : [];
  switch (cause) {
    case AudioInterruptionCause.Call:
      return goTo(AudioRouteState.Suspended(AudioSuspensionCause.Interruption), effects, (c) =>
        c.copy({ wasRecordingAtSuspension: wasLive, resumeOnForeground: false }),
      );
    // A deliberate unification: the same path as a route loss seen by a route change.
    case AudioInterruptionCause.RouteDisconnected:
      return goTo(
        SettlingRouteLoss,
        [...effects, SetPreferredInput(AudioInputSelection.None), ArmTimer(AudioRouteTimer.Settle)],
        (c) => c.copy({ bluetoothLeaverIds: new Set() }),
      );
  }
}

/**
 * Swift's desktop rows for the system's sleep (from starting, capturing, restarting and settling): tear the recorder
 * down and freeze. Swift marks the capture as live in all four.
 */
function sleepTransition(): AudioRouteTransition {
  return goTo(AudioRouteState.Suspended(AudioSuspensionCause.SystemSleep), [TeardownEngine], (c) =>
    c.copy({ wasRecordingAtSuspension: true }),
  );
}

/** Entering the settle window after losing the Bluetooth route. */
function settleTransition(event: AudioRouteEventOf<"RouteDeviceLost">, effects: readonly AudioRouteEffect[]): AudioRouteTransition {
  return goTo(SettlingRouteLoss, effects, (c) =>
    c.copy({ bluetoothLeaverIds: event.bluetoothLeaverIds, knownBluetoothInputIds: event.snapshotIds }),
  );
}

/** Rebase the known Bluetooth inputs. */
function snapshotUpdate(context: AudioRouteContext, snapshot: ReadonlySet<string>): AudioRouteContext {
  return context.copy({ knownBluetoothInputIds: snapshot });
}

/** Into restarting as an internal restart, with `effects` (Swift's `internalRestartContext`). */
function internalRestart(...effects: AudioRouteEffect[]): AudioRouteTransition {
  return goTo(Restarting, effects, (c) =>
    c.copy({
      startOrigin: AudioStartOrigin.InternalRestart,
      retryCount: 0,
      resumeOnForeground: false,
      wasRecordingAtSuspension: false,
    }),
  );
}
