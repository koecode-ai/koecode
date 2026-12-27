// The notice of engines out of view, the Mac's `ProEngines.hiddenNotice`.
// Whenever a paired engine is hidden that the app has not told of, whatever hid it, one notice, until «OK»; never for the
// service unreachable or a wrong clock. Over a real registry and a feature store in memory.
import { EngineRegistry, InMemoryEngineStore, StateValue } from "@koe/koewire-client";
import { FeatureStores, MemoryFiles } from "@koe/shell";
import { describe, expect, it } from "vitest";
import { HiddenEnginesNotice, type ProState, allowsSeveralEngines, hiddenEngineIds, hiddenNotice } from "../src/index";

const STUDIO = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: 1 };
const LAB = { id: "engine-lab", name: "lab", hosts: ["10.0.0.8"], port: 8767, spkiPin: "41".repeat(32), addedAt: 2 };

async function world(state: ProState, engines = [STUDIO, LAB]) {
  const registry = await EngineRegistry.load(new InMemoryEngineStore(engines));
  const files = new MemoryFiles();
  const stores = await FeatureStores.open(files, ["account"]);
  const pro = new StateValue<ProState>(state);
  // The boot's: the lock follows the state.
  pro.subscribe((next) => registry.allowSeveral(allowsSeveralEngines(next)));
  const make = async () => {
    await stores.flush();
    const again = await FeatureStores.open(files, ["account"]);
    return new HiddenEnginesNotice({ state: pro, entries: registry.entries, store: again.store("account") });
  };
  const notice = new HiddenEnginesNotice({ state: pro, entries: registry.entries, store: stores.store("account") });
  return { registry, pro, notice, relaunch: make };
}

describe("the rule", () => {
  it("tells of every hidden engine once, whatever hid it, and never for the service out of reach or a wrong clock", () => {
    const sets = [[], ["a"], ["a", "b"]];
    for (const state of ["signed_out", "pro", "no_pro", "unreachable", "clock_wrong"] as const) {
      for (const told of sets) {
        for (const hidden of sets) {
          const decided = hiddenNotice(told, hidden, state);
          const step = `${state}, told ${told.length}, hidden ${hidden.length}`;
          if (state === "unreachable" || state === "clock_wrong") {
            expect(decided, step).toEqual({ told, notice: false });
          } else {
            const notice = !hidden.every((id) => told.includes(id));
            expect(decided, step).toEqual({ told: notice ? hidden : told.filter((id) => hidden.includes(id)), notice });
          }
        }
      }
    }
  });

  it("hides the paired engines without Pro, as the registry decides, never the own one", async () => {
    const { registry } = await world("signed_out");
    expect(hiddenEngineIds(registry.entries.value, "signed_out")).toEqual([STUDIO.id, LAB.id]);
    expect(hiddenEngineIds(registry.entries.value, "unreachable")).toEqual([STUDIO.id, LAB.id]);
    expect(hiddenEngineIds(registry.entries.value, "pro")).toEqual([]);
  });
});

describe("the notice", () => {
  it("tells of engines paired before the lock, signed out and never with Pro, once, across launches", async () => {
    const { notice, relaunch } = await world("signed_out");
    expect(notice.notice.value, "nothing before the account has read its record").toBe(false);
    notice.start();
    expect(notice.notice.value).toBe(true);

    const pending = await relaunch();
    expect(pending.notice.value, "not dismissed: there again at the next launch").toBe(true);
    pending.start();
    pending.dismiss();
    expect(pending.notice.value).toBe(false);

    const again = await relaunch();
    again.start();
    expect(again.notice.value, "once").toBe(false);
  });

  it("follows the service's answer: the service down or a wrong clock say nothing, the end of Pro and signing out do", async () => {
    const { notice, pro } = await world("unreachable");
    notice.start();
    expect(notice.notice.value, "the service down hides the engines, with no notice").toBe(false);
    pro.set("pro");
    expect(notice.notice.value).toBe(false);
    pro.set("unreachable");
    pro.set("clock_wrong");
    expect(notice.notice.value).toBe(false);
    pro.set("no_pro");
    expect(notice.notice.value, "Pro ended").toBe(true);
    notice.dismiss();

    pro.set("pro");
    pro.set("signed_out");
    expect(notice.notice.value, "signing out hides them too").toBe(true);
    notice.dismiss();
    pro.set("no_pro");
    expect(notice.notice.value, "the same engines, already told of").toBe(false);
  });

  it("is not shown with no paired engine, and Pro back takes a notice not dismissed away", async () => {
    const empty = await world("signed_out", []);
    empty.notice.start();
    expect(empty.notice.notice.value).toBe(false);

    const { notice, pro } = await world("no_pro");
    notice.start();
    expect(notice.notice.value).toBe(true);
    pro.set("pro");
    expect(notice.notice.value).toBe(false);
  });
});
