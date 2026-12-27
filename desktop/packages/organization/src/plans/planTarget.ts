/*
 * The destination «plan» of the shell's registry of notification targets (engine, project, plan): a click on an
 * engine's alert about a plan, or «Ver plan» of an escalation, opens the Plan tab on that plan, in a session of its
 * project on that engine.
 */
import { type AppContext, type NotificationTarget, PLAN_TARGET_ID, type PlanTargetData } from "@koe/shell";
import { planDetails } from "./PlanDetail";
import { planLists } from "./PlanList";
import { openPlanTab, projectSessionRef } from "./planNavigation";

export { PLAN_TARGET_ID, type PlanTargetData };

function isTargetData(data: unknown): data is PlanTargetData {
  if (typeof data !== "object" || data === null) return false;
  const fields = data as Record<string, unknown>;
  return typeof fields["engineId"] === "string" && typeof fields["projectId"] === "string" && typeof fields["planId"] === "string";
}

/** Whether the state says the plan is gone: its `plan.get` saw `plan.removed`, or its project's list lacks it. */
function planIsGone(app: AppContext, data: PlanTargetData): boolean {
  const state = app.client.state.value;
  if (state.held(data.engineId, planDetails, { planId: data.planId })?.removed === true) return true;
  const list = state.held(data.engineId, planLists, { projectId: data.projectId });
  return list !== undefined && !list.stale && !list.plans.some((plan) => plan.id === data.planId);
}

/**
 * The destination «plan»: the Plan tab on that plan, in the project's main session on that engine, or another
 * session of the project there. False (the window only comes to the front) when the engine, the
 * project, its sessions or the plan are gone.
 */
export const planTarget: NotificationTarget = {
  id: PLAN_TARGET_ID,
  open(data, app) {
    if (!isTargetData(data) || planIsGone(app, data)) return false;
    const ref = projectSessionRef(app.client.state.value, data.engineId, data.projectId);
    return ref !== undefined && openPlanTab(app, ref, data.projectId, data.planId);
  },
  exists(data, app) {
    return isTargetData(data) && !planIsGone(app, data) && projectSessionRef(app.client.state.value, data.engineId, data.projectId) !== undefined;
  },
};
