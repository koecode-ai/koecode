/**
 * One-shot timers by key, the only way the voice controllers wait: the state machines ask for a timer as an effect
 * and the controller arms it here (Swift's `pendingTimers` of `AudioRouteController`).
 *
 * Like the controllers, it is not reentrant from other loops: it is used from the voice loop only, and
 * {@link schedule}'s `fire` runs on that loop. In the tests, `FakeTimerScheduler` fires them when its `FakeClock` is
 * advanced, with no real waiting.
 *
 * Android's `time/TimerScheduler.kt`.
 */
export interface TimerScheduler {
  /** Arms `key` to fire after `delayMs`, replacing a pending timer with the same key. */
  schedule(key: string, delayMs: number, fire: () => void): void;

  /** Cancels the pending timer `key`, if any. */
  cancel(key: string): void;

  /**
   * Cancels every pending timer, whoever armed it: only the scheduler's owner calls it (when the voice shuts down).
   * A controller cancels its own timers by key.
   */
  cancelAll(): void;
}
