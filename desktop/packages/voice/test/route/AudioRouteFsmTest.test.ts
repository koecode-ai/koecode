/*
 * Android's `route/AudioRouteFsmTest.kt`, itself the translation of `apple/macOSTests/AudioRouteFSMTests.swift`: its
 * tests, in the same order, with the same events and the same checks on state, context, timers and effects. Each one
 * names its Kotlin test, and its Swift origin when it has one, in a comment above it. They are the canonical scenarios
 * for audio routing: if a test cannot pass without changing the table, the table is
 * wrong, not the scenario.
 *
 * The desktop adds what Android left out: scenario 13 (the system's sleep and wake) and
 * scenario 14 in its original Swift form, with the default input device change, both translated from Swift; and
 * Android's adaptation of scenario 14 stays too. The last block checks the other desktop rows recovered from Swift,
 * which have no original test.
 *
 * Swift's controller always arms the reclaim cooldown, so the Swift tests run with `reclaimCooldownEnabled = true`;
 * the tests near the end cover the default, off. Android has no cooldown: scenarios 3 and 11, which test it,
 * are Swift's here, and Android's theft without it is the test with the option off. The timers do not run on their own: like Swift's tests,
 * these send the timer events by hand, and the scheduler is a FakeTimerScheduler that only fires when told to.
 */
import { beforeEach, describe, expect, it } from "vitest";
import {
  AudioFailureReason,
  AudioInputSelection,
  AudioInterruptionCause,
  AudioRouteContext,
  AudioRouteController,
  AudioRouteEffect,
  AudioRouteEvent,
  AudioRouteFailureMessage,
  AudioRouteState,
  AudioRouteTimer,
  AudioRouteTransitions,
  AudioStartOrigin,
  AudioSuspensionCause,
  type TimerScheduler,
} from "../../src/index";
import { FakeTimerScheduler, RecordingAudioRouteEffects } from "../../testFixtures/index";

const {
  ArmReclaimCooldown,
  DeactivateSession,
  NotifyHeadphonesLost,
  NotifyInterrupted,
  NotifyRecovered,
  NotifyRecoveryFailed,
  PlayReadyTone,
  ReleaseCaptureResources,
  SetPreferredInput,
  StartCapture,
  TeardownEngine,
} = AudioRouteEffect;
const {
  AppBecameActive,
  BtHandoffCheckFired,
  CoalesceTimerFired,
  EngineConfigChanged,
  InputDeviceChanged,
  InputDeviceDied,
  InterruptionBegan,
  InterruptionEnded,
  MediaServicesReset,
  MicPermissionRevoked,
  RetryTimerFired,
  RouteDeviceLost,
  RouteNewDeviceAvailable,
  SampleRateChanged,
  SettleTimerFired,
  StartFailed,
  StartRequested,
  StartSucceeded,
  StopRequested,
  SystemDidWake,
  SystemWillSleep,
  TeardownCompleted,
  WatchdogTapStale,
} = AudioRouteEvent;
const { Capturing, Failed, Idle, Restarting, SettlingRouteLoss, Starting, Suspended } = AudioRouteState;

describe("AudioRouteFsmTest", () => {
  let timers: FakeTimerScheduler;
  let mock: RecordingAudioRouteEffects;
  let controller: AudioRouteController;

  const newController = (reclaimCooldownEnabled: boolean): AudioRouteController =>
    new AudioRouteController(timers.clock, timers, reclaimCooldownEnabled, mock);

  beforeEach(() => {
    timers = new FakeTimerScheduler();
    mock = new RecordingAudioRouteEffects();
    controller = newController(true);
  });

  const state = (): AudioRouteState => controller.state.value;
  const context = (): AudioRouteContext => controller.context.value;
  const send = (event: AudioRouteEvent): boolean => controller.send(event);
  const kinds = (...names: string[]): Set<string> => new Set(names);

  // Helpers

  /** From idle to capturing with a start by the user. */
  const startToCapturing = (routeHasBluetooth: boolean = true): void => {
    send(StartRequested(AudioStartOrigin.User));
    expect(state()).toBe(Starting);
    send(StartSucceeded(routeHasBluetooth));
    expect(state()).toBe(Capturing);
    mock.reset();
  };

  /** A whole restart cycle: teardown, retry, start OK. */
  const completeRestart = (routeHasBluetooth: boolean = true): void => {
    expect(state()).toBe(Restarting);
    send(TeardownCompleted);
    send(RetryTimerFired);
    send(StartSucceeded(routeHasBluetooth));
    expect(state()).toBe(Capturing);
  };

  const settleOutcome = (remainingBluetooth: boolean, hasTakeover: boolean, stopVoicePreferred: boolean): AudioRouteEvent =>
    SettleTimerFired({ remainingBluetooth, hasTakeover, stopVoicePreferred });

  const interruption = Suspended(AudioSuspensionCause.Interruption);
  const call = InterruptionBegan(AudioInterruptionCause.Call);
  const airPodsLost = RouteDeviceLost(["airpods"], []);

  // Scenario 1: getting in the car (the cascade coalesced into ONE restart).
  // Desktop: a new Bluetooth input in the device list.

  it("car entry coalesces cascade into one restart", () => {
    startToCapturing();

    // The car shows up: "the last one wins", the newcomer is preferred.
    send(RouteNewDeviceAvailable("car-hfp", ["airpods", "car-hfp"]));
    expect(state()).toBe(Capturing);
    expect(mock.has(SetPreferredInput(AudioInputSelection.Port("car-hfp")))).toBe(true);
    expect(mock.has(NotifyInterrupted)).toBe(true);
    expect(controller.activeTimerKinds).toEqual(kinds("coalesce"));

    // The cascade goes on (the recorder dies, the link settles): it re-arms, it does not restart.
    send(EngineConfigChanged(false));
    send(RouteNewDeviceAvailable(null, ["airpods", "car-hfp"]));
    expect(state()).toBe(Capturing);
    expect(controller.activeTimerKinds).toEqual(kinds("coalesce"));
    expect(mock.count(TeardownEngine), "No restart until the cascade settles").toBe(0);

    // It settles: ONE restart (before, 2-3 link cycles and the car announced "connected" several times).
    send(CoalesceTimerFired);
    expect(state()).toBe(Restarting);
    expect(mock.count(TeardownEngine)).toBe(1);

    completeRestart();
    expect(mock.count(TeardownEngine)).toBe(1);
    expect(mock.count(StartCapture(true))).toBe(1);
    expect(mock.has(NotifyRecovered)).toBe(true);
  });

  // Scenario 2: putting the AirPods away inside the car.

  it("storing AirPods in car keeps voice on car", () => {
    startToCapturing();

    send(InterruptionBegan(AudioInterruptionCause.RouteDisconnected));
    expect(state()).toBe(SettlingRouteLoss);
    expect(mock.has(SetPreferredInput(AudioInputSelection.None))).toBe(true);
    expect(controller.activeTimerKinds).toEqual(kinds("settle"));

    // Restarts frozen while it settles.
    expect(send(EngineConfigChanged(false))).toBe(false);

    // Once settled the car remains (a handover): a normal restart, WITHOUT cooldown.
    send(settleOutcome(true, true, false));
    expect(state()).toBe(Restarting);
    expect(mock.has(ArmReclaimCooldown)).toBe(false);
    expect(context().reclaimCooldownUntilMs).toBeNull();

    send(TeardownCompleted);
    send(RetryTimerFired);
    // The start goes WITH Bluetooth allowed (it will pick the car).
    expect(mock.has(StartCapture(true))).toBe(true);
  });

  // Scenario 3: AirPods stolen by another device (the war).

  it("AirPods stolen arms cooldown and starts without Bluetooth", () => {
    startToCapturing();

    send(airPodsLost);
    expect(state()).toBe(SettlingRouteLoss);
    expect(context().bluetoothLeaverIds).toEqual(new Set(["airpods"]));

    // Once settled no Bluetooth is left: another device took them.
    send(settleOutcome(false, false, false));
    expect(state()).toBe(Restarting);
    expect(context().reclaimCooldownUntilMs, "Cooldown armed").not.toBeNull();

    send(TeardownCompleted);
    send(RetryTimerFired);
    // Without Bluetooth: starting with it counted as a high-priority claim and stole the AirPods back (the war).
    expect(mock.has(StartCapture(false))).toBe(true);
    send(StartSucceeded(false));
    expect(state()).toBe(Capturing);

    // During the cooldown a new Bluetooth input is NOT set as the preference.
    mock.reset();
    send(RouteNewDeviceAvailable("airpods", ["airpods"]));
    expect(mock.has(SetPreferredInput(AudioInputSelection.Port("airpods")))).toBe(false);
    expect(mock.has(SetPreferredInput(AudioInputSelection.FirstAvailableBluetooth))).toBe(false);
  });

  // Scenario 4: taking the AirPods off.

  it("taking AirPods off auto continues on speaker", () => {
    startToCapturing();
    send(airPodsLost);

    // The leaver is still available (still paired to this device): a normal restart, carrying on through the
    // speaker (a product decision).
    send(settleOutcome(true, false, false));
    expect(state()).toBe(Restarting);
    expect(context().reclaimCooldownUntilMs).toBeNull();
    expect(mock.has(NotifyHeadphonesLost)).toBe(false);
  });

  it("taking AirPods off stops voice with setting enabled", () => {
    startToCapturing();
    send(airPodsLost);

    send(settleOutcome(true, false, true));
    expect(state()).toBe(Idle);
    expect(mock.has(NotifyHeadphonesLost)).toBe(true);
    expect(mock.has(TeardownEngine)).toBe(true);
  });

  // Scenario 5: a phone call or the assistant. Kept for parity: the desktop may have no producer.

  it("phone call suspends and resumes", () => {
    startToCapturing();

    send(call);
    expect(state()).toBe(interruption);
    expect(mock.has(NotifyInterrupted)).toBe(true);

    // Frozen: recorder and watchdog events are dropped; the route loss only rebases the snapshot (stay), with no
    // restart.
    send(airPodsLost);
    expect(state()).toBe(interruption);
    expect(mock.count(TeardownEngine)).toBe(0);
    expect(send(EngineConfigChanged(false))).toBe(false);
    expect(send(WatchdogTapStale)).toBe(false);

    send(InterruptionEnded(true, true));
    expect(state()).toBe(Restarting);
  });

  it("interruption ended in background defers to foreground", () => {
    startToCapturing();
    send(call);

    send(InterruptionEnded(true, false));
    expect(state()).toBe(interruption);
    expect(context().resumeOnForeground).toBe(true);

    send(AppBecameActive);
    expect(state()).toBe(Restarting);
  });

  it("interruption ended restarts regardless of shouldResume", () => {
    startToCapturing();
    send(call);

    // Frozen behaviour: Swift only logs shouldResume and restarts whenever there was capture (gating on it is future
    // work).
    send(InterruptionEnded(false, true));
    expect(state()).toBe(Restarting);
  });

  it("hung suspension rescued by became active", () => {
    // An interruption whose end never comes (the assistant): AppBecameActive rescues it.
    startToCapturing();
    send(call);
    send(AppBecameActive);
    expect(state()).toBe(Restarting);
  });

  it("call during user start does not reopen mic after end", () => {
    // A call while a start by the USER is in flight (not capturing yet): when the call ends it does not start again.
    // Reopening the mic would leave voice off for the user but capturing.
    send(StartRequested(AudioStartOrigin.User));
    expect(state()).toBe(Starting);
    send(call);
    expect(state()).toBe(interruption);
    expect(context().wasRecordingAtSuspension).toBe(false);

    send(InterruptionEnded(true, true));
    expect(state(), "No restart after a call that cut a failed activation").toBe(Idle);
  });

  it("call during internal restart reopens mic after end", () => {
    // An internal restart lives wholly in restarting (never in starting, which is always a start by the user). There
    // was capture before, so a call counts as "live" and it restarts at the end.
    startToCapturing();
    send(WatchdogTapStale); // → restarting (internal restart)
    expect(state()).toBe(Restarting);
    send(call);
    expect(context().wasRecordingAtSuspension).toBe(true);
    send(InterruptionEnded(true, true));
    expect(state()).toBe(Restarting);
  });

  it("unpaired interruption ended while capturing restarts", () => {
    // An end with no begin processed (the app was paused halfway): the recorder may be dead, so restart now instead
    // of waiting 5-10 s for the watchdog.
    startToCapturing();
    send(InterruptionEnded(true, true));
    expect(state()).toBe(Restarting);
    expect(mock.has(TeardownEngine)).toBe(true);
  });

  // Scenario 6: media services reset.

  it("media services reset rebuilds", () => {
    startToCapturing();
    send(MediaServicesReset);
    expect(state()).toBe(Restarting);
    expect(mock.has(TeardownEngine)).toBe(true);
  });

  // Scenario 7: the watchdog (no frame for more than 5 s while capturing; absolute silence for 10 s with the
  // permission revoked).

  it("watchdog tap stale restarts", () => {
    startToCapturing();
    send(WatchdogTapStale);
    expect(state()).toBe(Restarting);
  });

  it("mic permission revoked fails", () => {
    startToCapturing();
    send(MicPermissionRevoked);
    expect(state()).toBe(Failed(AudioFailureReason.PermissionRevoked));
    expect(mock.has(NotifyRecoveryFailed(AudioRouteFailureMessage.MicPermissionRevoked))).toBe(true);
    // A full stop: release the watchdog and the pending transcription, not only the recorder (otherwise the watchdog
    // kept firing forever).
    expect(mock.has(ReleaseCaptureResources)).toBe(true);
  });

  it("silence related events are inert outside capturing", () => {
    // Silence with the permission granted is no event at all. Neither the revoked permission nor the
    // stale tap fire by mistake in frozen states.
    startToCapturing();
    send(call);
    expect(state()).toBe(interruption);
    mock.reset();
    expect(send(MicPermissionRevoked), "Suspended: the watchdog's findings are dropped").toBe(false);
    expect(mock.executedEffects).toEqual([]);
  });

  // Scenario 8: the microphone held by another app.

  it("mic held by other app fails without retries", () => {
    send(StartRequested(AudioStartOrigin.User));
    send(StartFailed(true));
    expect(state()).toBe(Failed(AudioFailureReason.MicHeldByOtherApp));
    // Nothing will tell its recovery, so voice does not wait for one.
    expect(controller.context.value.isInterrupted).toBe(false);
    expect(controller.activeTimerKinds, "No retries: they do not help until it lets go of the mic").toEqual(kinds());

    // Only a new activation by the user leaves failed.
    expect(send(AppBecameActive)).toBe(false);
    send(StartRequested(AudioStartOrigin.User));
    expect(state()).toBe(Starting);
  });

  // Scenario 9: stopping kills everything (no zombie restarts). The user turns voice off.

  it("stop from capturing cancels pending coalesce", () => {
    startToCapturing();
    send(RouteNewDeviceAvailable("car", ["car"]));
    expect(controller.activeTimerKinds).toEqual(kinds("coalesce"));

    send(StopRequested);
    expect(state()).toBe(Idle);
    expect(controller.activeTimerKinds, "Leaving the state cancels its timers").toEqual(kinds());
    expect(mock.has(TeardownEngine)).toBe(true);
    expect(mock.has(DeactivateSession)).toBe(true);
  });

  it("stop from settling cancels settle timer", () => {
    startToCapturing();
    send(airPodsLost);
    expect(controller.activeTimerKinds).toEqual(kinds("settle"));

    send(StopRequested);
    expect(state()).toBe(Idle);
    expect(controller.activeTimerKinds).toEqual(kinds());
  });

  // Scenario 10: the retry loop (StartFailed from a capture that does not start).

  it("retry loop exhausts after three attempts", () => {
    // Only INTERNAL restarts retry: get there through the watchdog.
    startToCapturing();
    send(WatchdogTapStale);
    send(TeardownCompleted);
    send(RetryTimerFired);

    for (let attempt = 1; attempt <= 3; attempt++) {
      send(StartFailed(false));
      expect(state()).toBe(Restarting);
      expect(context().retryCount).toBe(attempt);
      expect(controller.activeTimerKinds).toEqual(kinds("retry"));
      send(RetryTimerFired);
    }

    send(StartFailed(false));
    expect(state()).toBe(Failed(AudioFailureReason.RetriesExhausted));
    expect(mock.has(NotifyRecoveryFailed(AudioRouteFailureMessage.AudioRecoveryFailed))).toBe(true);
  });

  it("user start failure does not retry in background", () => {
    // A failed start by the user returns with the error and that is all: retrying in the background would open the
    // mic with voice off.
    send(StartRequested(AudioStartOrigin.User));
    send(StartFailed(false));
    expect(state()).toBe(Failed(AudioFailureReason.RetriesExhausted));
    expect(controller.activeTimerKinds, "No pending retry").toEqual(kinds());
    expect(mock.has(NotifyRecoveryFailed(AudioRouteFailureMessage.AudioRecoveryFailed))).toBe(false);
  });

  // Scenario 11: an activation by the user clears the cooldown.

  it("user start clears reclaim cooldown", () => {
    // Reach an armed cooldown (theft) and stop.
    startToCapturing();
    send(airPodsLost);
    send(settleOutcome(false, false, false));
    expect(context().reclaimCooldownUntilMs).not.toBeNull();
    send(StopRequested);
    expect(context().reclaimCooldownUntilMs, "Stopping does not forgive the cooldown").not.toBeNull();

    // An explicit activation: reclaiming is legitimate again.
    mock.reset();
    send(StartRequested(AudioStartOrigin.User));
    expect(context().reclaimCooldownUntilMs).toBeNull();
    expect(mock.has(StartCapture(true))).toBe(true);
  });

  // Scenario 12: the safety net of the handoff race.

  it("Bluetooth handoff safety net only on user starts", () => {
    // A start by the user that lands on the speaker arms the 3 s check.
    send(StartRequested(AudioStartOrigin.User));
    send(StartSucceeded(false));
    expect(controller.activeTimerKinds).toEqual(kinds("btHandoffCheck"));

    // The other device let go of the AirPods: restart on Bluetooth with the ready tone.
    mock.reset();
    send(BtHandoffCheckFired(true));
    expect(state()).toBe(Restarting);
    expect(mock.has(SetPreferredInput(AudioInputSelection.FirstAvailableBluetooth))).toBe(true);
    expect(context().pendingReadyTone).toBe(true);

    send(TeardownCompleted);
    send(RetryTimerFired);
    send(StartSucceeded(true));
    expect(mock.has(PlayReadyTone)).toBe(true);
    expect(context().pendingReadyTone).toBe(false);

    // Internal restarts do NOT re-arm it (it stole the AirPods in a loop).
    expect(controller.activeTimerKinds).toEqual(kinds());
  });

  // Scenario 13: the system's sleep and wake. Android did not port it; the desktop sleeps like the Mac.

  it("Mac sleep tears down and wake does not auto restart", () => {
    startToCapturing();

    send(SystemWillSleep);
    expect(state()).toBe(Suspended(AudioSuspensionCause.SystemSleep));
    expect(mock.has(TeardownEngine)).toBe(true);

    mock.reset();
    send(SystemDidWake);
    expect(state()).toBe(Idle);
    expect(mock.count(StartCapture(true)), "On waking up it does not restart by itself").toBe(0);
  });

  // Scenario 14: chained device notifications coalesce, in Swift's form: the default input device change, the sample
  // rate change and the dead device, as a desktop produces them when a device leaves.

  it("Mac chained device notifications coalesce", () => {
    startToCapturing();

    send(InputDeviceChanged);
    send(SampleRateChanged);
    send(InputDeviceDied);
    expect(state()).toBe(Capturing);
    expect(controller.activeTimerKinds, "The chain re-arms one single timer").toEqual(kinds("coalesce"));
    expect(mock.count(TeardownEngine)).toBe(0);

    send(CoalesceTimerFired);
    expect(state()).toBe(Restarting);
    expect(mock.count(TeardownEngine), "One single restart for the whole chain").toBe(1);
  });

  // Scenario 14 as Android adapted it, with the recorder events only (InputDeviceDied instead of the default input
  // device change, which shares its table row).

  it("chained device notifications coalesce", () => {
    startToCapturing();

    send(InputDeviceDied);
    send(SampleRateChanged);
    send(InputDeviceDied);
    expect(state()).toBe(Capturing);
    expect(controller.activeTimerKinds, "The chain re-arms one single timer").toEqual(kinds("coalesce"));
    expect(mock.count(TeardownEngine)).toBe(0);

    send(CoalesceTimerFired);
    expect(state()).toBe(Restarting);
    expect(mock.count(TeardownEngine), "One single restart for the whole chain").toBe(1);
  });

  // Invariants

  it("timers are cancelled on every state exit", () => {
    // The settle timer armed while settling; a call comes halfway through the window.
    startToCapturing();
    send(airPodsLost);
    expect(controller.activeTimerKinds).toEqual(kinds("settle"));

    send(call);
    expect(state()).toBe(interruption);
    expect(controller.activeTimerKinds, "The settle timer cannot fire while suspended").toEqual(kinds());
  });

  it("route loss during restart freezes retries", () => {
    startToCapturing();
    send(WatchdogTapStale);
    expect(state()).toBe(Restarting);
    send(TeardownCompleted);
    expect(controller.activeTimerKinds).toEqual(kinds("retry"));

    // A Bluetooth handover halfway through the restart: freeze (the pending retry dies).
    send(airPodsLost);
    expect(state()).toBe(SettlingRouteLoss);
    expect(controller.activeTimerKinds, "The retry died when restarting was left").toEqual(kinds("settle"));
  });

  it("snapshot stays current while frozen", () => {
    // The diff base of known Bluetooth inputs is rebased even when the event is absorbed.
    startToCapturing();
    send(call);

    send(RouteNewDeviceAvailable("car", ["car"]));
    expect(state()).toBe(interruption);
    expect(context().knownBluetoothInputIds).toEqual(new Set(["car"]));
  });

  it("stop is idempotent from idle", () => {
    expect(send(StopRequested)).toBe(true);
    expect(state()).toBe(Idle);
    expect(mock.executedEffects, "Stopping in idle tears nothing down").toEqual([]);
  });

  // Android: the reclaim cooldown option and the injected clock and timers

  it("reclaim cooldown is not armed when disabled (scenario 3 with the controller's default)", () => {
    controller = new AudioRouteController(timers.clock, timers, undefined, mock);
    expect(controller.reclaimCooldownEnabled).toBe(false);
    startToCapturing();

    send(airPodsLost);
    send(settleOutcome(false, false, false));
    expect(state()).toBe(Restarting);
    expect(context().reclaimCooldownUntilMs, "No cooldown with the option off").toBeNull();
    expect(
      controller.history.transitions.every((t) => !t.effects.some((e) => e.kind === ArmReclaimCooldown.kind)),
      "The table never asks for it",
    ).toBe(true);

    send(TeardownCompleted);
    send(RetryTimerFired);
    expect(mock.has(StartCapture(true))).toBe(true);
    expect(mock.has(StartCapture(false))).toBe(false);
    send(StartSucceeded(false));

    // The AirPods come back: "the last one wins" as usual.
    mock.reset();
    send(RouteNewDeviceAvailable("airpods", ["airpods"]));
    expect(mock.has(SetPreferredInput(AudioInputSelection.Port("airpods")))).toBe(true);
  });

  // The desktop's own: Android dropped the cooldown (and this test); the desktop keeps it as an option.
  it("reclaim cooldown expires after thirty seconds of the injected clock", () => {
    startToCapturing();
    send(airPodsLost);
    send(settleOutcome(false, false, false));
    expect(context().reclaimCooldownUntilMs).toBe(timers.clock.timeMs + AudioRouteTransitions.RECLAIM_COOLDOWN_MS);
    completeRestart(false);

    timers.advanceBy(AudioRouteTransitions.RECLAIM_COOLDOWN_MS - 1);
    mock.reset();
    send(RouteNewDeviceAvailable("airpods", ["airpods"]));
    expect(mock.has(SetPreferredInput(AudioInputSelection.Port("airpods"))), "Still in cooldown").toBe(false);

    timers.advanceBy(1);
    mock.reset();
    send(RouteNewDeviceAvailable("airpods", ["airpods"]));
    expect(mock.has(SetPreferredInput(AudioInputSelection.Port("airpods"))), "Cooldown over").toBe(true);
  });

  it("timers fire as events through the scheduler, with Swift's delays and only when due", () => {
    mock.timerEvent = (timer) => {
      switch (timer.kind) {
        case "Coalesce":
          return CoalesceTimerFired;
        case "Retry":
          return RetryTimerFired;
        default:
          return null;
      }
    };
    startToCapturing();

    send(RouteNewDeviceAvailable("car", ["car"]));
    expect(timers.pendingKeys).toEqual(kinds("audioRoute.coalesce"));
    timers.advanceBy(999);
    expect(state()).toBe(Capturing);
    timers.advanceBy(1);
    expect(state(), "Coalesce fires after 1 s").toBe(Restarting);
    expect(mock.firedTimers).toEqual([AudioRouteTimer.Coalesce]);

    // The start chained to the teardown waits 0.5 s.
    send(TeardownCompleted);
    expect(timers.dueMs("audioRoute.retry")).toBe(timers.clock.timeMs + 500);
    timers.advanceBy(500);
    expect(mock.count(StartCapture(true))).toBe(1);

    // Failed retries wait 1, 2 and 3 s.
    for (let attempt = 1; attempt <= 3; attempt++) {
      send(StartFailed(false));
      expect(timers.dueMs("audioRoute.retry")).toBe(timers.clock.timeMs + attempt * 1_000);
      timers.advanceBy(attempt * 1_000);
      expect(mock.count(StartCapture(true))).toBe(attempt + 1);
    }
  });

  it("stop leaves no timer on the scheduler (no zombie restart)", () => {
    mock.timerEvent = (timer) => {
      if (timer.kind === "Settle") throw new Error("zombie settle");
      return null;
    };
    startToCapturing();
    send(airPodsLost);
    expect(timers.pendingKeys).toEqual(kinds("audioRoute.settle"));

    send(StopRequested);
    expect(timers.pendingKeys).toEqual(kinds());
    timers.advanceBy(10_000);
    expect(mock.firedTimers).toEqual([]);
    expect(state()).toBe(Idle);
  });

  it("a stale timer callback does not fire (a stale Retry(1) neither fires early nor swallows Retry(2))", () => {
    // A callback already queued when its timer is re-armed (a real scheduler may lose that race).
    const queued: (() => void)[] = [];
    const racyTimers: TimerScheduler = {
      schedule: (_key, _delayMs, fire) => {
        queued.push(fire);
      },
      cancel: () => {},
      cancelAll: () => {},
    };
    controller = new AudioRouteController(timers.clock, racyTimers, true, mock);
    startToCapturing();
    send(MediaServicesReset);
    send(TeardownCompleted);
    send(RetryTimerFired);
    queued.length = 0;

    send(StartFailed(false));
    send(StartFailed(false));
    expect(queued).toHaveLength(2);
    expect(controller.activeTimerKinds).toEqual(kinds("retry"));

    queued[0]!();
    expect(mock.firedTimers, "Retry(1) was replaced by Retry(2)").toEqual([]);
    expect(controller.activeTimerKinds).toEqual(kinds("retry"));

    queued[1]!();
    expect(mock.firedTimers).toEqual([AudioRouteTimer.Retry(2)]);
    expect(controller.activeTimerKinds).toEqual(kinds());
  });

  // The desktop: the other rows recovered from Swift, with no original test of their own.

  describe("the desktop rows recovered from Swift", () => {
    const sleeping = Suspended(AudioSuspensionCause.SystemSleep);

    it("the system's sleep tears down and freezes from starting, restarting and settling, as from capturing", () => {
      send(StartRequested(AudioStartOrigin.User));
      mock.reset();
      send(SystemWillSleep);
      expect(state()).toBe(sleeping);
      expect(mock.executedEffects).toEqual([TeardownEngine]);
      expect(context().wasRecordingAtSuspension).toBe(true);

      send(StopRequested);
      startToCapturing();
      send(WatchdogTapStale);
      send(TeardownCompleted);
      expect(controller.activeTimerKinds).toEqual(kinds("retry"));
      send(SystemWillSleep);
      expect(state()).toBe(sleeping);
      expect(controller.activeTimerKinds, "Sleeping cancels the pending retry").toEqual(kinds());

      send(StopRequested);
      startToCapturing();
      send(airPodsLost);
      send(SystemWillSleep);
      expect(state()).toBe(sleeping);
      expect(controller.activeTimerKinds, "Sleeping cancels the settle window").toEqual(kinds());
    });

    it("sleep is ignored where there is no capture, and waking only leaves a sleep suspension", () => {
      expect(send(SystemWillSleep), "Idle").toBe(false);
      expect(send(SystemDidWake), "Idle").toBe(false);

      startToCapturing();
      send(call);
      expect(send(SystemDidWake), "A call's suspension is not the system's sleep").toBe(false);
      expect(state()).toBe(interruption);
      expect(send(SystemWillSleep), "Already frozen").toBe(false);

      send(StopRequested);
      send(StartRequested(AudioStartOrigin.User));
      send(StartFailed(true));
      expect(send(SystemWillSleep), "Failed").toBe(false);
    });

    it("the default input device change is coalesced only while capturing", () => {
      send(StartRequested(AudioStartOrigin.User));
      expect(send(InputDeviceChanged), "A start in flight reads the final device").toBe(false);
      send(StartSucceeded(true));
      mock.reset();

      send(InputDeviceChanged);
      expect(state()).toBe(Capturing);
      expect(mock.executedEffects).toEqual([NotifyInterrupted]);
      expect(controller.activeTimerKinds).toEqual(kinds("coalesce"));
    });

    it("a sleep suspension keeps the rules of a suspension with capture: a stack reset rebuilds", () => {
      startToCapturing();
      send(SystemWillSleep);
      send(RouteDeviceLost([], ["car"]));
      expect(state()).toBe(sleeping);
      expect(context().knownBluetoothInputIds).toEqual(new Set(["car"]));

      send(MediaServicesReset);
      expect(state()).toBe(Restarting);
    });
  });
});
