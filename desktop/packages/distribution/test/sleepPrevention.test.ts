import { memoryStores } from "@koe/shell";
import { describe, expect, it } from "vitest";
import type { DistributionApi, SleepPrevention } from "../src/distribution";
import { sleepModesOf } from "../src/distribution";
import { SLEEP_PREVENTION_KEY, SleepPreventionSetting } from "../src/sleepPrevention";

function fakeApi(refuse = false): DistributionApi & { held: SleepPrevention[] } {
  const held: SleepPrevention[] = [];
  return {
    held,
    sleepModes: () => Promise.resolve(["never", "idle_only"]),
    setSleepPrevention: (mode: SleepPrevention) => {
      if (refuse && mode !== "never") return Promise.reject(new Error("refused"));
      held.push(mode);
      return Promise.resolve();
    },
  } as unknown as DistributionApi & { held: SleepPrevention[] };
}

describe("prevent sleep", () => {
  it("is «Nunca» by default, kept and held when chosen, and let go on Never", async () => {
    const store = (await memoryStores()).store("distribution");
    const api = fakeApi();
    const setting = new SleepPreventionSetting(store, () => api);
    expect(setting.state.value.mode).toBe("never");
    await setting.apply();
    expect(api.held).toEqual([]);

    await setting.choose("idle_only");
    expect(store.get(SLEEP_PREVENTION_KEY)).toBe("idle_only");
    expect(api.held).toEqual(["idle_only"]);

    // The next run holds it again.
    const next = new SleepPreventionSetting(store, () => api);
    await next.apply();
    expect(api.held).toEqual(["idle_only", "idle_only"]);

    await next.choose("never");
    expect(next.state.value.mode).toBe("never");
    expect(store.get(SLEEP_PREVENTION_KEY)).toBeUndefined();
    expect(api.held.at(-1)).toBe("never");
  });

  it("a mode the system refuses goes back to «Nunca» with the error", async () => {
    const store = (await memoryStores()).store("distribution");
    const setting = new SleepPreventionSetting(store, () => fakeApi(true));
    await setting.choose("always");
    expect(setting.state.value).toEqual({ mode: "never", error: "refused" });
    expect(store.get(SLEEP_PREVENTION_KEY)).toBeUndefined();
  });

  it("offers only the modes the system can hold, «Nunca» always", async () => {
    expect(sleepModesOf(["idle_only"])).toEqual(["never", "idle_only"]);
    expect(sleepModesOf(null)).toEqual(["never"]);
    const store = (await memoryStores()).store("distribution");
    const withoutCore = new SleepPreventionSetting(store, () => ({}) as DistributionApi);
    expect(await withoutCore.modes()).toEqual(["never"]);
  });
});
