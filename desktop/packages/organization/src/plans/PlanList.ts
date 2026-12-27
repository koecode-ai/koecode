import type { HeldListKind } from "@koe/state";
import {
  type PlanListParams,
  type PlanListResult,
  type PlanStatus,
  type PlanSummary,
  type PlanUpsert,
  RpcMethods,
} from "@koecode/koewire";

/** Whose plans: a project's (`plan.list {project_id}`). Android's `PlanScopeRef`. */
export interface PlanScopeRef {
  readonly projectId: string;
}

export function planScope(projectId: string): PlanScopeRef {
  return { projectId };
}

/**
 * A project's plans as this app holds them, newest first, as `plan.list` gives them: summaries, without
 * their steps. Immutable; events change it through {@link planLists}.
 *
 * A `plan.upsert` carries only the steps that changed, so it cannot say how many are
 * done. It applies the title, status and number of steps at once and leaves the list
 * {@link stale}, for the store to load it again with `plan.list`.
 */
export class PlanList {
  /** The statuses of a plan still open (the launched ones and the one being defined). */
  static readonly OPEN: ReadonlySet<PlanStatus> = new Set<PlanStatus>(["drafting", "running", "paused", "needs_attention"]);

  readonly plans: readonly PlanSummary[];
  /** An event changed what only `plan.list` can count: the list is loaded again. */
  readonly stale: boolean;

  constructor(plans: readonly PlanSummary[], stale = false) {
    this.plans = plans;
    this.stale = stale;
  }

  /** The result of `plan.list` for `scope`: only that project's. */
  static of(scope: PlanScopeRef, result: PlanListResult): PlanList {
    return new PlanList(result.plans.filter((plan) => plan.projectId === scope.projectId));
  }

  /** The plans still open (drafting, running, paused, needing the user), the one needing the user first. */
  get open(): PlanSummary[] {
    const open = this.plans.filter((plan) => PlanList.OPEN.has(plan.status));
    // A stable sort: the rest keep the list's order.
    return [...open].sort((a, b) => Number(a.status !== "needs_attention") - Number(b.status !== "needs_attention"));
  }

  /** `plan.upsert`: the plan's own fields applied in place (a new one goes first), and the counts to reload. */
  upsert(event: PlanUpsert): PlanList {
    const plan = event.plan;
    const current = this.plans.find((item) => item.id === plan.id);
    const summary: PlanSummary = {
      id: plan.id,
      projectId: plan.projectId,
      number: plan.number,
      title: plan.title,
      status: plan.status,
      createdAt: plan.createdAt,
      ...(plan.finishedAt === undefined ? {} : { finishedAt: plan.finishedAt }),
      ...(event.stepIds === undefined ? {} : { stepCount: event.stepIds.length, doneStepCount: current?.doneStepCount ?? 0 }),
    };
    const plans = current === undefined ? [summary, ...this.plans] : this.plans.map((item) => (item.id === plan.id ? summary : item));
    return new PlanList(plans, true);
  }

  /** `plan.removed`. */
  remove(planId: string): PlanList {
    return new PlanList(this.plans.filter((plan) => plan.id !== planId), this.stale);
  }

  /** As it is while `plan.list` loads it again: no longer stale. */
  reloading(): PlanList {
    return this.stale ? new PlanList(this.plans, false) : this;
  }
}

/** The plans of a project as a held list of the engine's state: `plan.list`, `plan.upsert` and `plan.removed`. */
export const planLists: HeldListKind<PlanScopeRef, PlanListParams, PlanListResult, PlanList> = {
  id: "organization.plans",
  method: RpcMethods.PlanList,
  keyOf: (scope) => scope.projectId,
  params: (scope) => ({ projectId: scope.projectId }),
  fromResult: (result, scope) => PlanList.of(scope, result),
  reduce(list, frame, scope) {
    const message = frame.message;
    switch (message.type) {
      case "plan.upsert":
        return message.projectId === scope.projectId ? list.upsert(message) : null;
      case "plan.removed":
        return message.projectId === scope.projectId ? list.remove(message.planId) : null;
      default:
        return null;
    }
  },
  stale: (list) => list.stale,
  reloading: (list) => list.reloading(),
};
