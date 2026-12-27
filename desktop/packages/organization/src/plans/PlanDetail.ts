import type { HeldListKind } from "@koe/state";
import {
  type Plan,
  type PlanFolderOverlap,
  type PlanGetParams,
  type PlanGetResult,
  type PlanStatus,
  type PlanUpsert,
  RpcMethods,
} from "@koecode/koewire";

/** One plan of an engine: `plan.get {plan_id}`. */
export interface PlanRef {
  readonly planId: string;
}

/** The statuses whose plans hold their folders (worktrees): a plan being defined cannot launch over them. */
const HOLDS_FOLDERS: ReadonlySet<PlanStatus> = new Set<PlanStatus>(["running", "paused", "needs_attention"]);

/** The items of `order` as `changed` gives them or, in its absence, as `old` had them; one that neither has is left out. */
function merged<T extends { readonly id: string }>(order: readonly string[], changed: readonly T[], old: readonly T[]): T[] {
  const known = new Map([...old, ...changed].map((item) => [item.id, item]));
  return order.flatMap((id) => known.get(id) ?? []);
}

/**
 * A whole plan as this app holds it: what `plan.get` gave (the plan with every step, and the plans
 * whose folders overlap its own), kept by `plan.upsert`. Immutable.
 *
 * A `plan.upsert` carries only the changed steps and their full order in `step_ids`. The overlaps are not in the
 * event: the plan is {@link stale} (loaded again) when its own status changes, or another plan of the
 * project changes its status in a way that may change them.
 */
export class PlanDetail {
  readonly plan: Plan;
  readonly overlaps: readonly PlanFolderOverlap[];
  /** Something the event could not say changed: the store loads it again with `plan.get`. */
  readonly stale: boolean;
  /** `plan.removed`: the plan is no longer in the engine. */
  readonly removed: boolean;
  /** The last status seen of the project's other plans, to tell which of their events may move the overlaps. */
  private readonly others: ReadonlyMap<string, PlanStatus>;

  constructor(plan: Plan, overlaps: readonly PlanFolderOverlap[], o: { stale?: boolean; removed?: boolean; others?: ReadonlyMap<string, PlanStatus> } = {}) {
    this.plan = plan;
    this.overlaps = overlaps;
    this.stale = o.stale ?? false;
    this.removed = o.removed ?? false;
    this.others = o.others ?? new Map(overlaps.map((overlap) => [overlap.planId, overlap.status]));
  }

  static of(result: PlanGetResult): PlanDetail {
    return new PlanDetail(result.plan, result.overlaps);
  }

  /** `plan.upsert` of this plan: its fields replaced, the steps merged in the order the event gives. */
  upsert(event: PlanUpsert): PlanDetail {
    const steps = event.stepIds === undefined ? undefined : merged(event.stepIds, event.plan.steps ?? [], this.plan.steps ?? []);
    const plan: Plan = { ...event.plan, ...(steps === undefined ? {} : { steps }) };
    // Named in the order, and neither the event nor the plan has it: something was missed, load it again.
    const missing = (steps?.length ?? 0) < (event.stepIds?.length ?? 0);
    const stale = this.stale || missing || plan.status !== this.plan.status;
    return new PlanDetail(plan, this.overlaps, { stale, others: this.others });
  }

  /**
   * `plan.upsert` of another plan of the project. Its status decides the overlaps (a launched plan blocks a
   * launch, a completed one may conflict at integration): when it changes from what this plan knew, or a
   * plan this plan did not know turns up holding folders or completed, the plan is loaded again.
   */
  other(event: PlanUpsert): PlanDetail {
    const id = event.plan.id;
    const status = event.plan.status;
    const known = this.others.get(id);
    const matters = known === undefined ? HOLDS_FOLDERS.has(status) || status === "completed" : known !== status;
    const others = new Map(this.others).set(id, status);
    return new PlanDetail(this.plan, this.overlaps, { stale: this.stale || matters, others });
  }

  /** `plan.removed` of another plan: it no longer overlaps. */
  otherRemoved(planId: string): PlanDetail {
    const others = new Map(this.others);
    others.delete(planId);
    return new PlanDetail(this.plan, this.overlaps.filter((overlap) => overlap.planId !== planId), { stale: this.stale, others });
  }

  /** `plan.removed` of this plan. */
  remove(): PlanDetail {
    return new PlanDetail(this.plan, this.overlaps, { removed: true, others: this.others });
  }

  /** As it is while `plan.get` loads it again: no longer stale. */
  reloading(): PlanDetail {
    return this.stale ? new PlanDetail(this.plan, this.overlaps, { removed: this.removed, others: this.others }) : this;
  }
}

/** A plan as a held list of the engine's state: `plan.get`, kept by `plan.upsert` and `plan.removed`. */
export const planDetails: HeldListKind<PlanRef, PlanGetParams, PlanGetResult, PlanDetail> = {
  id: "organization.plan",
  method: RpcMethods.PlanGet,
  keyOf: (ref) => ref.planId,
  params: (ref) => ({ planId: ref.planId }),
  fromResult: (result) => PlanDetail.of(result),
  reduce(detail, frame, ref) {
    const message = frame.message;
    switch (message.type) {
      case "plan.upsert":
        if (message.plan.id === ref.planId) return detail.upsert(message);
        return message.projectId === detail.plan.projectId ? detail.other(message) : null;
      case "plan.removed":
        if (message.planId === ref.planId) return detail.remove();
        return message.projectId === detail.plan.projectId ? detail.otherRemoved(message.planId) : null;
      default:
        return null;
    }
  },
  stale: (detail) => detail.stale && !detail.removed,
  reloading: (detail) => detail.reloading(),
};
