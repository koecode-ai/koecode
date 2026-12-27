import type { MonotonicClock } from "../../src/time/MonotonicClock";
import type { TimerScheduler } from "../../src/time/TimerScheduler";

/**
 * A clock the test moves by hand (Kotlin's `var nowMs`, here {@link timeMs}, since `nowMs()` is the clock's method).
 * Usually moved by {@link FakeTimerScheduler.advanceBy}, which fires timers too.
 */
export class FakeClock implements MonotonicClock {
  timeMs: number;

  constructor(timeMs: number = 0) {
    this.timeMs = timeMs;
  }

  nowMs(): number {
    return this.timeMs;
  }
}

interface Pending {
  readonly key: string;
  readonly dueMs: number;
  readonly order: number;
  readonly fire: () => void;
}

/**
 * Timers that fire only when the test moves time with {@link advanceBy}: in due order, ties in the order they were
 * armed, each with the {@link clock} set to its due instant. A timer armed while firing another one fires in the same
 * {@link advanceBy} if it falls due within it. No real waiting.
 *
 * Android's `time/FakeTimers.kt` (testFixtures).
 */
export class FakeTimerScheduler implements TimerScheduler {
  readonly clock: FakeClock;

  private readonly pending = new Map<string, Pending>();
  private armed = 0;

  constructor(clock: FakeClock = new FakeClock()) {
    this.clock = clock;
  }

  /** The keys of the timers armed and not yet fired nor cancelled. */
  get pendingKeys(): Set<string> {
    return new Set(this.pending.keys());
  }

  /** When `key` falls due, or null if it is not pending. */
  dueMs(key: string): number | null {
    return this.pending.get(key)?.dueMs ?? null;
  }

  schedule(key: string, delayMs: number, fire: () => void): void {
    this.pending.set(key, { key, dueMs: this.clock.timeMs + delayMs, order: this.armed++, fire });
  }

  cancel(key: string): void {
    this.pending.delete(key);
  }

  cancelAll(): void {
    this.pending.clear();
  }

  /** Moves time forward by `ms`, firing in order every timer that falls due on the way. */
  advanceBy(ms: number): void {
    if (!(ms >= 0)) throw new RangeError("time only moves forward");
    const end = this.clock.timeMs + ms;
    for (;;) {
      let next: Pending | undefined;
      for (const timer of this.pending.values()) {
        if (timer.dueMs > end) continue;
        if (next === undefined || timer.dueMs < next.dueMs || (timer.dueMs === next.dueMs && timer.order < next.order)) {
          next = timer;
        }
      }
      if (next === undefined) break;
      this.pending.delete(next.key);
      this.clock.timeMs = Math.max(this.clock.timeMs, next.dueMs);
      next.fire();
    }
    this.clock.timeMs = end;
  }
}
