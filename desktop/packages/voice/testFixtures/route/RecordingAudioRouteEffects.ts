import type { AudioRouteController } from "../../src/route/AudioRouteController";
import { type AudioRouteEffect, audioRouteEffectEquals, type AudioRouteTimer } from "../../src/route/AudioRouteEffect";
import type { AudioRouteEffectHandler } from "../../src/route/AudioRouteEffectHandler";
import type { AudioRouteEvent } from "../../src/route/AudioRouteEvent";

/**
 * An {@link AudioRouteEffectHandler} that runs nothing and records everything, in order (Swift's
 * `MockAudioRouteDelegate` of `AudioRouteFSMTests.swift`).
 *
 * Like Swift's mock, a fired timer is only recorded: the test sends the timer's event itself. To let the timers drive
 * the machine instead (with `FakeTimerScheduler.advanceBy`), set {@link timerEvent}.
 *
 * Android's `testFixtures/…/route/RecordingAudioRouteEffects.kt`.
 */
export class RecordingAudioRouteEffects implements AudioRouteEffectHandler {
  /** The effects handed over, in the order they were run. */
  readonly executedEffects: AudioRouteEffect[] = [];

  /** The timers that fired, in order. */
  readonly firedTimers: AudioRouteTimer[] = [];

  /** What {@link bluetoothInputIds} answers (Swift's `bluetoothUIDs`). */
  bluetoothIds: ReadonlySet<string> = new Set();

  /** The event sent back to the controller when a timer fires; null sends nothing (Swift's mock). */
  timerEvent: (timer: AudioRouteTimer) => AudioRouteEvent | null = () => null;

  execute(_controller: AudioRouteController, effect: AudioRouteEffect): void {
    this.executedEffects.push(effect);
  }

  onTimerFired(controller: AudioRouteController, timer: AudioRouteTimer): void {
    this.firedTimers.push(timer);
    const event = this.timerEvent(timer);
    if (event !== null) controller.send(event);
  }

  bluetoothInputIds(_controller: AudioRouteController): ReadonlySet<string> {
    return this.bluetoothIds;
  }

  /** Forgets the effects and timers recorded so far. */
  reset(): void {
    this.executedEffects.length = 0;
    this.firedTimers.length = 0;
  }

  /** How many times `effect` was run (for the count checks). */
  count(effect: AudioRouteEffect): number {
    return this.executedEffects.filter((executed) => audioRouteEffectEquals(executed, effect)).length;
  }

  /** Whether `effect` was run (Kotlin's `effect in executedEffects`). */
  has(effect: AudioRouteEffect): boolean {
    return this.count(effect) > 0;
  }
}
