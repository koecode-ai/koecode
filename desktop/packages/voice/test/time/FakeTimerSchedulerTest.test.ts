/* Android's `time/FakeTimerSchedulerTest.kt`. */
import { beforeEach, describe, expect, it } from "vitest";
import { FakeTimerScheduler } from "../../testFixtures/index";

describe("FakeTimerSchedulerTest", () => {
  let timers: FakeTimerScheduler;
  let fired: string[];

  beforeEach(() => {
    timers = new FakeTimerScheduler();
    fired = [];
  });

  const arm = (key: string, delayMs: number) => timers.schedule(key, delayMs, () => fired.push(`${key}@${timers.clock.nowMs()}`));

  it("firesDueTimersInOrderWithTheClockAtTheirInstant", () => {
    arm("b", 2_500);
    arm("a", 1_000);
    arm("c", 1_000);
    timers.advanceBy(2_000);
    expect(fired).toEqual(["a@1000", "c@1000"]);
    expect(timers.clock.nowMs()).toBe(2_000);
    expect(timers.pendingKeys).toEqual(new Set(["b"]));
    timers.advanceBy(500);
    expect(fired).toEqual(["a@1000", "c@1000", "b@2500"]);
  });

  it("armingTheSameKeyReplacesAndCancelForgets", () => {
    arm("retry", 500);
    arm("retry", 1_000);
    arm("other", 100);
    timers.cancel("other");
    timers.advanceBy(600);
    expect(fired).toEqual([]);
    timers.advanceBy(400);
    expect(fired).toEqual(["retry@1000"]);
    arm("x", 1);
    timers.cancelAll();
    timers.advanceBy(10);
    expect(fired).toHaveLength(1);
  });

  it("aTimerArmedWhileFiringFiresInTheSameAdvanceWhenDue", () => {
    timers.schedule("first", 100, () => {
      fired.push("first");
      arm("second", 200);
    });
    timers.advanceBy(300);
    expect(fired).toEqual(["first", "second@300"]);
  });
});
