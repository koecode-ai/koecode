import { type FakeDomain, type FakeEngine, type FakeEngineContext, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import {
  type Plan,
  type PlanFolderOverlap,
  type PlanStatus,
  type PlanStep,
  type PlanUpsert,
  type RpcMethod,
  RpcMethods,
} from "@koecode/koewire";
import { holdsFolders } from "../plans/PlanFacts";
import { isSettled } from "../plans/PlanSteps";
import { listedStep, summaryOf } from "./planFixtures";

export interface FakePlansSeed {
  readonly plans?: readonly Plan[];
  /** The overlaps `plan.get` gives with each plan, by plan id. */
  readonly overlaps?: Readonly<Record<string, readonly PlanFolderOverlap[]>>;
}

/** The fake engine's plans; {@link FakePlans.plan}, {@link FakePlans.upsert} and the rest for the tests. */
export class FakePlans implements FakeDomain {
  readonly id = "plans";
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  private readonly plans = new Map<string, Plan>();
  private readonly overlaps = new Map<string, readonly PlanFolderOverlap[]>();
  private readonly refusals = new Map<string, FakeRpcError>();
  private readonly holds = new Map<string, Promise<void>>();
  private engine: FakeEngine | null = null;

  constructor(seed: FakePlansSeed = {}) {
    for (const value of seed.plans ?? []) this.plans.set(value.id, value);
    for (const [id, overlaps] of Object.entries(seed.overlaps ?? {})) this.overlaps.set(id, overlaps);
    const M = RpcMethods;
    this.methods = {
      [M.PlanList.name]: this.method(M.PlanList, ({ projectId }) => ({
        plans: [...this.plans.values()].filter((value) => value.projectId === projectId).sort((a, b) => b.number - a.number).map(summaryOf),
      })),
      [M.PlanGet.name]: this.method(M.PlanGet, ({ planId }) => {
        const value = this.plans.get(planId);
        if (value === undefined) return notFound();
        return { plan: listedPlan(value), overlaps: this.overlaps.get(planId) ?? [] };
      }),
      [M.PlanStart.name]: this.method(M.PlanStart, ({ planId }, ctx) => {
        const value = this.plans.get(planId);
        if (value === undefined) return notFound();
        if (value.status !== "drafting") return conflict(`plan ${value.number} is ${value.status}`);
        if ((value.steps ?? []).length === 0) return new FakeRpcError("invalid_params", `plan ${value.number} has nothing to do`);
        const branch = `plan/${value.number}`;
        const started = this.put(ctx, { ...value, status: "running", startedAt: ctx.engine.clock(), run: { branch, worktrees: [] } });
        return { plan: summaryOf(started), branch, worktrees: [] };
      }),
      [M.PlanPause.name]: this.transition(M.PlanPause, ["running", "needs_attention"], "paused"),
      [M.PlanResume.name]: this.transition(M.PlanResume, ["paused"], "running"),
      [M.PlanAbort.name]: this.transition(M.PlanAbort, ["drafting", "running", "paused", "needs_attention"], "aborted"),
      [M.PlanIntegrate.name]: this.method(M.PlanIntegrate, ({ planId, acceptUnreviewed }, ctx) => {
        const value = this.plans.get(planId);
        if (value === undefined) return notFound();
        if (value.status !== "completed") return conflict(`plan ${value.number} is ${value.status}`);
        if (value.unreviewed === true && acceptUnreviewed !== true) {
          return new FakeRpcError("conflict", "unreviewed", { detail: { code: "plan_error_unreviewed", text: "Steps of the plan changed files that no review covers." } });
        }
        return { plan: summaryOf(this.put(ctx, { ...value, status: "merged", finishedAt: ctx.engine.clock() })) } as never;
      }),
      [M.PlanStep.name]: this.method(M.PlanStep, ({ planId, stepId }) => {
        const step = this.plans.get(planId)?.steps?.find((item) => item.id === stepId);
        return step === undefined ? notFound() : { planId, stepId, step };
      }),
      [M.PlanAnswerStep.name]: this.method(M.PlanAnswerStep, ({ planId, stepId, answer }, ctx) => {
        const value = this.plans.get(planId);
        const step = value?.steps?.find((item) => item.id === stepId);
        if (value === undefined || step === undefined) return notFound();
        if (step.stop === undefined) return conflict(`step ${step.number} is not stopped`);
        const { stop, ...rest } = step;
        // An approval ends the step; any other answer, and a text, launch a fresh agent for it.
        const ended = answer === undefined && stop.reason === "approval";
        return { plan: summaryOf(this.put(ctx, withStep(value, { ...rest, ...(ended ? { status: "done", finishedAt: ctx.engine.clock() } : { status: "running" }) }))) };
      }),
      [M.PlanSkipStep.name]: this.method(M.PlanSkipStep, ({ planId, stepId }, ctx) => {
        const value = this.plans.get(planId);
        const step = value?.steps?.find((item) => item.id === stepId);
        if (value === undefined || step === undefined) return notFound();
        if (!holdsFolders(value.status) || isSettled(step)) return conflict(`step ${step.number} cannot be skipped`);
        const { stop: _stop, ...rest } = step;
        return { plan: summaryOf(this.put(ctx, withStep(value, { ...rest, status: "skipped", skippedAt: ctx.engine.clock() }))) };
      }),
      [M.PlanArchive.name]: this.transition(M.PlanArchive, ["drafting", "needs_attention", "completed", "merged", "aborted"], "archived"),
      [M.PlanDelete.name]: this.method(M.PlanDelete, ({ planId }, ctx) => {
        const value = this.plans.get(planId);
        if (value === undefined) return notFound();
        if (value.status === "running" || value.status === "paused") return conflict(`plan ${value.number} is ${value.status}`);
        this.plans.delete(planId);
        ctx.emit({ type: "plan.removed", projectId: value.projectId, planId });
        return { planId };
      }),
    };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  /** The plan as the engine holds it now. */
  plan(planId: string): Plan | undefined {
    return this.plans.get(planId);
  }

  /** A change made elsewhere (an agent, another client): `value` stored, with its `plan.upsert` (only the `changed` steps, all unless said). */
  upsert(value: Plan, o: { changed?: readonly string[] } = {}): Plan {
    const stored = value;
    this.plans.set(stored.id, stored);
    this.engine?.emit(upsertOf(stored, o.changed));
    return stored;
  }

  /** A plan deleted elsewhere, with its `plan.removed`. */
  remove(planId: string): void {
    const value = this.plans.get(planId);
    if (value === undefined) return;
    this.plans.delete(planId);
    this.engine?.emit({ type: "plan.removed", projectId: value.projectId, planId });
  }

  /** The overlaps `plan.get` gives from now on. */
  setOverlaps(planId: string, overlaps: readonly PlanFolderOverlap[]): void {
    this.overlaps.set(planId, overlaps);
  }

  /** Every call of `method` is refused with `error` until {@link accept}. */
  refuse(method: string, error: FakeRpcError): void {
    this.refusals.set(method, error);
  }

  accept(method: string): void {
    this.refusals.delete(method);
  }

  /** The calls of `method` wait until the returned function is called (to see an action «en curso»). */
  hold(method: string): () => void {
    let release: () => void = () => {};
    this.holds.set(method, new Promise<void>((resolve) => (release = resolve)));
    return () => {
      this.holds.delete(method);
      release();
    };
  }

  /** `method`'s handler, behind its refusal and its hold. */
  private method<P, R>(method: RpcMethod<P, R>, handler: (params: P, ctx: FakeEngineContext) => R | FakeRpcError): FakeMethodHandler {
    return fakeMethod(method, async (params, ctx) => {
      await this.holds.get(method.name);
      return this.refusals.get(method.name) ?? handler(params, ctx);
    });
  }

  /** A run control: from one of `from` to `to`, `conflict` from any other status. */
  private transition<P extends { planId: string }>(method: RpcMethod<P, unknown>, from: readonly PlanStatus[], to: PlanStatus): FakeMethodHandler {
    return this.method(method as RpcMethod<P, never>, ({ planId }, ctx) => {
      const value = this.plans.get(planId);
      if (value === undefined) return notFound();
      if (!from.includes(value.status)) return conflict(`plan ${value.number} is ${value.status}`);
      const ended = to === "aborted" || to === "merged" ? { finishedAt: ctx.engine.clock() } : {};
      return { plan: summaryOf(this.put(ctx, { ...value, status: to, ...ended })) } as never;
    });
  }

  /** Stores the plan and sends its `plan.upsert` with every step. */
  private put(ctx: FakeEngineContext, value: Plan): Plan {
    const stored = value;
    this.plans.set(stored.id, stored);
    ctx.emit(upsertOf(stored));
    return stored;
  }
}

/** The plans domain of the fake engine. */
export function fakePlans(seed: FakePlansSeed = {}): FakePlans {
  return new FakePlans(seed);
}

/** The engine's power (`engine.power`); {@link FakePower.set} changes it and sends `engine.power_changed`. */
export class FakePower implements FakeDomain {
  readonly id = "power";
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  private onBattery: boolean;
  private engine: FakeEngine | null = null;

  constructor(onBattery = false) {
    this.onBattery = onBattery;
    this.methods = { [RpcMethods.EnginePower.name]: fakeMethod(RpcMethods.EnginePower, () => ({ onBattery: this.onBattery })) };
  }

  start(engine: FakeEngine): void {
    this.engine = engine;
  }

  set(onBattery: boolean): void {
    if (onBattery === this.onBattery) return;
    this.onBattery = onBattery;
    this.engine?.emit({ type: "engine.power_changed", onBattery });
  }
}

export function fakePower(onBattery = false): FakePower {
  return new FakePower(onBattery);
}

function notFound(): FakeRpcError {
  return new FakeRpcError("not_found", "plan not found");
}

function conflict(message: string): FakeRpcError {
  return new FakeRpcError("conflict", message);
}

/** The plan as `plan.get` gives it: its steps without what only `plan.step` gives. */
function listedPlan(value: Plan): Plan {
  return value.steps === undefined ? value : { ...value, steps: value.steps.map(listedStep) };
}

/** The `plan.upsert` of `value`, with its `changed` steps, all unless said. */
function upsertOf(value: Plan, changed?: readonly string[]): PlanUpsert {
  const carried = ({ id }: { readonly id: string }) => changed === undefined || changed.includes(id);
  const { steps, ...rest } = listedPlan(value);
  return {
    type: "plan.upsert",
    projectId: value.projectId,
    plan: { ...rest, ...(steps === undefined ? {} : { steps: steps.filter(carried) }) },
    ...(steps === undefined ? {} : { stepIds: steps.map((step) => step.id) }),
  };
}

/** The plan with `step` changed; what was stopped only for holding it, and the plan itself, go on once nothing else is. */
function withStep(value: Plan, step: PlanStep): Plan {
  let steps = (value.steps ?? []).map((item) => (item.id === step.id ? step : item));
  const byId = new Map(steps.map((item) => [item.id, item]));
  const holds = (holder: PlanStep, item: PlanStep): boolean => {
    for (let id = item.parentId; id !== undefined; id = byId.get(id)?.parentId) if (id === holder.id) return true;
    return false;
  };
  const stops = steps.filter((item) => item.stop !== undefined);
  steps = steps.map((item) => (item.status === "stopped" && item.stop === undefined && !stops.some((stop) => holds(item, stop)) ? { ...item, status: "running" } : item));
  return { ...value, steps, status: value.status === "needs_attention" && stops.length === 0 ? "running" : value.status };
}
