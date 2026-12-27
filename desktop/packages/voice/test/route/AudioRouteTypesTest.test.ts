/*
 * The desktop's own checks of the route machine's types, with no Kotlin original: what TypeScript writes by hand that
 * Kotlin gets from its sealed classes and data classes (the debug names of Swift, the timers' delays and keys, one
 * instance per state, the equalities), and the controller's history and context, which the scenarios only reach
 * through them.
 */
import { describe, expect, it } from "vitest";
import {
  AudioFailureReason,
  AudioInputSelection,
  audioInputSelectionDescription,
  AudioInterruptionCause,
  AudioRouteContext,
  AudioRouteController,
  AudioRouteEffect,
  audioRouteEffectEquals,
  audioRouteEffectShortName,
  AudioRouteEvent,
  audioRouteEventEquals,
  audioRouteEventShortName,
  AudioRouteFailureMessage,
  AudioRouteState,
  AudioRouteTimer,
  audioRouteTimerDelayMs,
  audioRouteTimerKindKey,
  AudioRouteTransition,
  AudioStartOrigin,
  AudioSuspensionCause,
} from "../../src/index";
import { FakeTimerScheduler, RecordingAudioRouteEffects } from "../../testFixtures/index";

describe("AudioRouteTypes", () => {
  it("states print Swift's description, are one instance per payload and keep their predicates", () => {
    expect(String(AudioRouteState.Idle)).toBe("idle");
    expect(String(AudioRouteState.SettlingRouteLoss)).toBe("settlingRouteLoss");
    expect(String(AudioRouteState.Suspended(AudioSuspensionCause.SystemSleep))).toBe("suspended(systemSleep)");
    expect(String(AudioRouteState.Failed(AudioFailureReason.MicHeldByOtherApp))).toBe("failed(micHeldByOtherApp)");
    expect(AudioRouteState.Suspended(AudioSuspensionCause.Interruption)).toBe(
      AudioRouteState.Suspended(AudioSuspensionCause.Interruption),
    );
    expect(AudioRouteState.Suspended(AudioSuspensionCause.Interruption)).not.toBe(
      AudioRouteState.Suspended(AudioSuspensionCause.SystemSleep),
    );
    expect(AudioRouteState.Idle.isActive).toBe(false);
    expect(AudioRouteState.Failed(AudioFailureReason.RetriesExhausted).isActive).toBe(false);
    expect(AudioRouteState.Restarting.isActive).toBe(true);
    expect(AudioRouteState.Suspended(AudioSuspensionCause.SystemSleep).isFrozen).toBe(true);
    expect(AudioRouteState.SettlingRouteLoss.isFrozen).toBe(true);
    expect(AudioRouteState.Capturing.isFrozen).toBe(false);
  });

  it("events and effects keep Swift's short names, the desktop ones included", () => {
    expect(audioRouteEventShortName(AudioRouteEvent.StartRequested(AudioStartOrigin.InternalRestart))).toBe(
      "startRequested(internalRestart)",
    );
    expect(audioRouteEventShortName(AudioRouteEvent.RouteNewDeviceAvailable(null, []))).toBe("routeNewDevice(none)");
    expect(audioRouteEventShortName(AudioRouteEvent.RouteDeviceLost(["a", "b"], []))).toBe("routeDeviceLost(bt:2)");
    expect(audioRouteEventShortName(AudioRouteEvent.InterruptionEnded(false, true))).toBe(
      "interruptionEnded(resume:false,active:true)",
    );
    expect(audioRouteEventShortName(AudioRouteEvent.InputDeviceChanged)).toBe("inputDeviceChanged");
    expect(audioRouteEventShortName(AudioRouteEvent.SystemWillSleep)).toBe("systemWillSleep");
    expect(audioRouteEventShortName(AudioRouteEvent.SystemDidWake)).toBe("systemDidWake");
    expect(audioRouteEffectShortName(AudioRouteEffect.SetPreferredInput(AudioInputSelection.Port("car")))).toBe(
      "setPreferredInput(port(car))",
    );
    expect(audioRouteEffectShortName(AudioRouteEffect.ArmTimer(AudioRouteTimer.Retry(2)))).toBe("armTimer(retry)");
    expect(
      audioRouteEffectShortName(AudioRouteEffect.NotifyRecoveryFailed(AudioRouteFailureMessage.MicInUseByOtherApp)),
    ).toBe("notifyRecoveryFailed(micInUseByOtherApp)");
    expect(audioInputSelectionDescription(AudioInputSelection.FirstAvailableBluetooth)).toBe("firstAvailableBluetooth");
  });

  it("timers keep Swift's delays and share a key by kind", () => {
    expect(audioRouteTimerDelayMs(AudioRouteTimer.Coalesce)).toBe(1_000);
    expect(audioRouteTimerDelayMs(AudioRouteTimer.Settle)).toBe(2_500);
    expect([0, 1, 2, 3].map((attempt) => audioRouteTimerDelayMs(AudioRouteTimer.Retry(attempt)))).toEqual([500, 1_000, 2_000, 3_000]);
    expect(audioRouteTimerDelayMs(AudioRouteTimer.BtHandoffCheck)).toBe(3_000);
    expect(audioRouteTimerKindKey(AudioRouteTimer.Retry(1))).toBe(audioRouteTimerKindKey(AudioRouteTimer.Retry(3)));
  });

  it("equalities compare the payload, sets by content", () => {
    expect(
      audioRouteEventEquals(AudioRouteEvent.RouteDeviceLost(["a", "b"], ["c"]), AudioRouteEvent.RouteDeviceLost(["b", "a"], ["c"])),
    ).toBe(true);
    expect(
      audioRouteEventEquals(AudioRouteEvent.RouteDeviceLost(["a"], ["c"]), AudioRouteEvent.RouteDeviceLost(["a"], [])),
    ).toBe(false);
    expect(
      audioRouteEventEquals(
        AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call),
        AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.RouteDisconnected),
      ),
    ).toBe(false);
    expect(
      audioRouteEffectEquals(AudioRouteEffect.ArmTimer(AudioRouteTimer.Retry(1)), AudioRouteEffect.ArmTimer(AudioRouteTimer.Retry(2))),
    ).toBe(false);
    expect(
      audioRouteEffectEquals(
        AudioRouteEffect.SetPreferredInput(AudioInputSelection.Port("x")),
        AudioRouteEffect.SetPreferredInput(AudioInputSelection.Port("x")),
      ),
    ).toBe(true);
    expect(
      new AudioRouteTransition(AudioRouteState.Idle, [AudioRouteEffect.TeardownEngine], () => AudioRouteContext.Initial).equals(
        new AudioRouteTransition(AudioRouteState.Idle, [AudioRouteEffect.TeardownEngine]),
      ),
    ).toBe(true);
    expect(String(AudioRouteTransition.stay([AudioRouteEffect.NotifyInterrupted]))).toBe(
      "AudioRouteTransition(stay, [notifyInterrupted])",
    );
  });

  it("the context starts empty and the cooldown ends at its instant", () => {
    const context = AudioRouteContext.Initial;
    expect(context.startOrigin).toBe(AudioStartOrigin.User);
    expect(context.isInReclaimCooldown(0)).toBe(false);
    const cooling = context.copy({ reclaimCooldownUntilMs: 100 });
    expect(cooling.isInReclaimCooldown(99)).toBe(true);
    expect(cooling.isInReclaimCooldown(100)).toBe(false);
    expect(context.reclaimCooldownUntilMs, "copy leaves the original alone").toBeNull();
  });

  it("the controller records transitions and ignored events, and snapshots the handler's Bluetooth inputs", () => {
    const timers = new FakeTimerScheduler();
    const handler = new RecordingAudioRouteEffects();
    handler.bluetoothIds = new Set(["airpods"]);
    const controller = new AudioRouteController(timers.clock, timers, false, handler);
    const seen: AudioRouteState[] = [];
    controller.state.subscribe((state) => seen.push(state));

    expect(controller.send(AudioRouteEvent.SystemDidWake)).toBe(false);
    controller.send(AudioRouteEvent.StartRequested(AudioStartOrigin.User));
    controller.send(AudioRouteEvent.StartSucceeded(true));

    expect(seen).toEqual([AudioRouteState.Starting, AudioRouteState.Capturing]);
    expect(controller.context.value.knownBluetoothInputIds).toEqual(new Set(["airpods"]));
    expect(controller.history.ignored.map((record) => record.event)).toEqual([AudioRouteEvent.SystemDidWake]);
    expect(controller.history.transitions.map((record) => String(record.toState))).toEqual(["starting", "capturing"]);
    expect(handler.executedEffects, "the snapshot and the cooldown stay in the controller").toEqual([
      AudioRouteEffect.StartCapture(true),
    ]);
  });
});
