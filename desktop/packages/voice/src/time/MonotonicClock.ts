/**
 * The clock the voice controllers read, injected so the tests drive it (`FakeClock` in testFixtures). Monotonic
 * milliseconds: an instant of it is only comparable with another of the same clock, never a time of day.
 *
 * The transition functions never read it: whatever they need of the time comes in the event or the context.
 *
 * Android's `time/MonotonicClock.kt`.
 */
export interface MonotonicClock {
  nowMs(): number;
}
