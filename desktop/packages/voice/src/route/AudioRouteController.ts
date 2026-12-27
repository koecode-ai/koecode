import { TransitionLog } from "../history/TransitionLog";
import { type ReadonlyState, StateValue } from "../state/StateValue";
import type { MonotonicClock } from "../time/MonotonicClock";
import type { TimerScheduler } from "../time/TimerScheduler";
import { AudioRouteContext } from "./AudioRouteContext";
import { type AudioRouteEffect, type AudioRouteTimer, audioRouteTimerDelayMs, audioRouteTimerKindKey } from "./AudioRouteEffect";
import type { AudioRouteEffectHandler } from "./AudioRouteEffectHandler";
import type { AudioRouteEvent } from "./AudioRouteEvent";
import { AudioRouteState } from "./AudioRouteState";
import { AudioRouteTransitions } from "./AudioRouteTransitions";

/** Keys on the shared scheduler are namespaced so they never clash with other users of it. */
function schedulerKey(kindKey: string): string {
  return `audioRoute.${kindKey}`;
}

/** One arming of a timer: the callback fires only if its arming is still the pending one. */
interface ArmedTimer {
  readonly timer: AudioRouteTimer;
}

/**
 * The audio route machine (Swift's `AudioRouteController`): it runs each event through {@link AudioRouteTransitions},
 * keeps the state, the context and the timers, records a bounded history and hands the other effects to its
 * {@link handler}.
 *
 * The timer rule: every timer armed is cancelled when the state changes. That single rule replaces the generation
 * counters and their guards: a zombie restart cannot fire because its timer died when the state that armed it was
 * left. The timers are armed on the {@link TimerScheduler} it is given, never with real waits of its own.
 *
 * Not reentrant from other loops, on purpose, like Swift's `@MainActor`: every call comes from the voice loop, and the
 * timers fire on it.
 *
 * Android's `route/AudioRouteController.kt` (its `StateFlow`s are {@link ReadonlyState}s).
 */
export class AudioRouteController {
  private readonly stateValue = new StateValue<AudioRouteState>(AudioRouteState.Idle);
  private readonly contextValue = new StateValue<AudioRouteContext>(AudioRouteContext.Initial);
  private readonly clock: MonotonicClock;
  private readonly timers: TimerScheduler;

  /** The timers armed and not yet fired, by kind key. */
  private readonly pendingTimers = new Map<string, ArmedTimer>();

  /**
   * Whether losing the Bluetooth route to another device arms the 30 s reclaim cooldown (the iPhone's defence against
   * the "AirPods war"). Off by default, as on Android, until it is seen to be needed on the desktop.
   */
  readonly reclaimCooldownEnabled: boolean;

  /** Runs the effects; null until the capture sets it (Swift's weak `delegate`). */
  handler: AudioRouteEffectHandler | null;

  /** Transitions (up to 100) and ignored events (up to 50), for diagnosis. */
  readonly history: TransitionLog<AudioRouteState, AudioRouteEvent, AudioRouteEffect>;

  /**
   * @param clock the instant compared with the reclaim cooldown, and the timestamps of the history.
   * @param timers where the timers are armed. It may be shared: this controller only touches its own keys.
   * @param reclaimCooldownEnabled see {@link reclaimCooldownEnabled}; off by default.
   * @param handler runs the effects; null until the capture sets it.
   */
  constructor(
    clock: MonotonicClock,
    timers: TimerScheduler,
    reclaimCooldownEnabled: boolean = false,
    handler: AudioRouteEffectHandler | null = null,
  ) {
    this.clock = clock;
    this.timers = timers;
    this.reclaimCooldownEnabled = reclaimCooldownEnabled;
    this.handler = handler;
    this.history = new TransitionLog<AudioRouteState, AudioRouteEvent, AudioRouteEffect>(clock);
  }

  /** The current state. */
  get state(): ReadonlyState<AudioRouteState> {
    return this.stateValue;
  }

  /** The current context. */
  get context(): ReadonlyState<AudioRouteContext> {
    return this.contextValue;
  }

  /** The kind keys of the timers armed (Swift's `activeTimerKinds`, for tests and diagnosis). A copy. */
  get activeTimerKinds(): Set<string> {
    return new Set(this.pendingTimers.keys());
  }

  /** Runs `event` through the table. Returns true if there was a transition (staying included), false if ignored. */
  send(event: AudioRouteEvent): boolean {
    const oldState = this.stateValue.value;
    const result = AudioRouteTransitions.transition(
      oldState,
      event,
      this.contextValue.value,
      this.clock.nowMs(),
      this.reclaimCooldownEnabled,
    );
    if (result === null) {
      this.history.recordIgnored(oldState, event);
      return false;
    }

    const newState = result.newState ?? oldState;

    // The rule: changing state kills every timer of the previous one.
    if (newState !== oldState) this.cancelAllTimers();

    this.stateValue.set(newState);
    if (result.contextUpdate) this.updateContext(result.contextUpdate);

    this.history.recordTransition(oldState, newState, event, result.effects);

    for (const effect of result.effects) this.execute(effect);
    return true;
  }

  /** Timers, cooldown and snapshot are handled here; the rest go to the handler in the table's order. */
  private execute(effect: AudioRouteEffect): void {
    switch (effect.kind) {
      case "ArmTimer":
        this.armTimer(effect.timer);
        return;
      case "ArmReclaimCooldown":
        this.updateContext((c) =>
          c.copy({ reclaimCooldownUntilMs: this.clock.nowMs() + AudioRouteTransitions.RECLAIM_COOLDOWN_MS }),
        );
        return;
      case "ClearReclaimCooldown":
        this.updateContext((c) => c.copy({ reclaimCooldownUntilMs: null }));
        return;
      case "SnapshotBluetoothInputs":
        this.updateContext((c) =>
          c.copy({ knownBluetoothInputIds: new Set(this.handler?.bluetoothInputIds(this) ?? []) }),
        );
        return;
      default:
        this.handler?.execute(this, effect);
    }
  }

  private updateContext(update: (context: AudioRouteContext) => AudioRouteContext): void {
    this.contextValue.set(update(this.contextValue.value));
  }

  private armTimer(timer: AudioRouteTimer): void {
    const key = audioRouteTimerKindKey(timer);
    const armed: ArmedTimer = { timer };
    this.pendingTimers.set(key, armed);
    // The scheduler replaces a pending timer with the same key: arming Retry(2) replaces Retry(1).
    this.timers.schedule(schedulerKey(key), audioRouteTimerDelayMs(timer), () => {
      // Not fired if it was cancelled or re-armed after its callback was queued: a stale Retry(1) must not consume
      // the pending Retry(2) and fire early. Swift checks the key only.
      if (this.pendingTimers.get(key) !== armed) return;
      this.pendingTimers.delete(key);
      this.handler?.onTimerFired(this, timer);
    });
  }

  private cancelAllTimers(): void {
    for (const key of this.pendingTimers.keys()) this.timers.cancel(schedulerKey(key));
    this.pendingTimers.clear();
  }
}
