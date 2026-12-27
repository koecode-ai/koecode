/*
 * Android's `core/state` `PlansStateTest`, case by case with the same names: a project's plans in the state
 * (the plans' cards and chips), `plan.list`, its events, and the counts loaded again.
 *
 * What changes: the list is a held list of @koe/state's registry (`planLists`), so `state.planLists[scope]` is
 * `state.heldList(planLists, scope)`, `staleLists` gives entries (their keys are compared).
 */
import { ActionResult, EngineState } from "@koe/state";
import { FakeHost, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import { type Frame, type PlanListResult, type PlanStatus, type PlanSummary, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { PlanList, type PlanScopeRef, planLists } from "../src/index";

const OTHER_PROJECT = "9b2f0c3e-5d6a-4e7b-8c9d-0e1f2a3b4c5d";
const scope: PlanScopeRef = { projectId: KoeWire.P1 };

function summary(
  id: string,
  o: { status?: PlanStatus; title?: string; steps?: number; done?: number; projectId?: string } = {},
): PlanSummary {
  return {
    id,
    projectId: o.projectId ?? KoeWire.P1,
    number: 1,
    title: o.title ?? `Plan ${id}`,
    status: o.status ?? "running",
    createdAt: 0,
    stepCount: o.steps ?? 4,
    doneStepCount: o.done ?? 1,
  };
}

function upsert(id: string, status: PlanStatus, o: { title?: string; stepIds?: readonly string[]; seq?: number } = {}): Frame {
  return KoeWire.event(
    {
      type: "plan.upsert",
      projectId: KoeWire.P1,
      plan: {
        id,
        projectId: KoeWire.P1,
        number: 2,
        title: o.title ?? `Plan ${id}`,
        goal: "",
        status,
        createdAt: 0,
      },
      stepIds: o.stepIds ?? ["t1", "t2"],
    },
    o.seq,
  );
}

const listOf = (r: StoreRig): PlanList | undefined => r.store.state.value.heldList(planLists, scope);

async function rig(): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.seq = 10;
  host.plans = new Map([[KoeWire.P1, { plans: [summary("a", { done: 1 })] }]]);
  return storeRig(host);
}

function withPlans(state: EngineState, result: PlanListResult, asOfSeq: number): EngineState {
  return state.withHeldList(planLists, scope, result, asOfSeq);
}

describe("PlansStateTest", () => {
  it("the open plans are the unfinished ones, the one needing the user first", () => {
    const list = PlanList.of(scope, {
      plans: [
        summary("running"),
        summary("merged", { status: "merged" }),
        summary("help", { status: "needs_attention" }),
        summary("draft", { status: "drafting" }),
        summary("other", { projectId: OTHER_PROJECT }),
      ],
    });
    // Only the project's.
    expect(list.plans.map((plan) => plan.id)).toEqual(["running", "merged", "help", "draft"]);
    expect(list.open.map((plan) => plan.id)).toEqual(["help", "running", "draft"]);
  });

  it("an upsert applies its own fields at once and leaves the counts to plan list", () => {
    const held = withPlans(new EngineState("engine-1"), { plans: [summary("a", { steps: 4, done: 1 })] }, 5);
    const state = held.reduceAll([
      upsert("a", "needs_attention", { title: "Renombrado", stepIds: ["t1", "t2", "t3"], seq: 6 }),
      upsert("b", "drafting", { seq: 7 }),
    ]);
    const list = state.heldList(planLists, scope)!;
    // A new plan goes first.
    expect(list.plans.map((plan) => plan.id)).toEqual(["b", "a"]);
    const a = list.plans.at(-1)!;
    expect(a.status).toBe("needs_attention");
    expect(a.title).toBe("Renombrado");
    expect(a.stepCount).toBe(3);
    // Kept until plan.list counts it.
    expect(a.doneStepCount).toBe(1);
    expect(list.stale).toBe(true);
    expect(state.staleLists.map((entry) => entry.key)).toEqual([scope]);

    const removed = state.reduce(KoeWire.event({ type: "plan.removed", projectId: KoeWire.P1, planId: "b" }, 8)).heldList(planLists, scope)!;
    expect(removed.plans.map((plan) => plan.id)).toEqual(["a"]);
  });

  it("events already in the list, and those of a project not held, change nothing", () => {
    const empty = new EngineState("engine-1");
    // No list held: nothing kept.
    expect(empty.reduce(upsert("a", "running"))).toBe(empty);
    const held = withPlans(empty, { plans: [summary("a")] }, 5);
    // At the list's as_of_seq: already in it.
    expect(held.reduce(upsert("a", "paused", { seq: 5 }))).toBe(held);
    expect(held.reduce(upsert("a", "paused", { seq: 6 })).heldList(planLists, { projectId: OTHER_PROJECT })).toBeUndefined();
  });

  it("a plan event makes the store count the list again with plan list", async () => {
    const r = await rig();
    expect(await r.dispatcher.loadList("engine-1", planLists, scope)).toEqual(ActionResult.done(undefined));
    expect(listOf(r)?.plans[0]?.doneStepCount).toBe(1);

    r.host.plans = new Map([[KoeWire.P1, { plans: [summary("a", { status: "running", done: 3 })] }]]);
    r.host.calls.length = 0;
    r.session.emit(upsert("a", "running", { seq: 11 }));
    await settle();
    expect(r.host.calls.map((call) => call.method)).toEqual([RpcMethods.PlanList.name]);
    expect(listOf(r)?.plans[0]?.doneStepCount).toBe(3);
    expect(listOf(r)?.stale).toBe(false);
  });
});
