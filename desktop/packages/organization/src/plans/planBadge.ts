/*
 * The Plan tab's badge on the session's rail: how many stops of the project's open plans wait for the person, in
 * orange. The summaries of `plan.list` do not count them, so the project's launched plans made of steps are held whole
 * while its session is on screen, the tab open or not. The badge shows with the tab open too, as the Mac's: the plan
 * shown may not be the one that waits.
 */
import type { TabBadge, TabContribution } from "@koe/shell";
import type { ClientState, SessionRef } from "@koe/state";
import { HeldListLoader } from "../common/HeldListLoader";
import { planDetails } from "./PlanDetail";
import { holdsFolders } from "./PlanFacts";
import { planLists } from "./PlanList";
import { stopsForPerson } from "./PlanOverview";

/** The plans of `ref`'s project that may have a step stopped, as the list has them. */
function launchedStepPlans(state: ClientState, ref: SessionRef): string[] {
  const projectId = state.session(ref)?.projectId;
  if (projectId === undefined || projectId === "") return [];
  const plans = state.held(ref.engineId, planLists, { projectId })?.plans ?? [];
  return plans.filter((plan) => holdsFolders(plan.status) && plan.stepCount !== undefined).map((plan) => plan.id);
}

/** The badge of `ref`'s Plan tab in `state`. A count of 0 shows none. */
export function sessionPlanBadge(state: ClientState, ref: SessionRef): TabBadge {
  const plans = launchedStepPlans(state, ref).flatMap((planId) => state.held(ref.engineId, planDetails, { planId })?.plan ?? []);
  return { count: stopsForPerson(plans), tint: "orange", whileOpen: true };
}

/** Holds the project's plans and, whole, those launched, so the badge shows with the tab closed. */
export const followPlanBadge: NonNullable<TabContribution["follow"]> = ({ ref, app }) => {
  const { client, dispatcher } = app;
  const lists = new HeldListLoader(client, dispatcher, ref.engineId, planLists);
  lists.follow((state) => {
    const projectId = state.session(ref)?.projectId;
    return projectId === undefined || projectId === "" ? null : { projectId };
  });
  // One loader per plan: one that cannot be loaded keeps none of the others from their count. A plan that ends keeps
  // its loader, which asks for nothing more: letting it go would take the plan from the tab that shows it.
  const details = new Map<string, HeldListLoader<{ readonly planId: string }>>();
  const followEach = (state: ClientState) => {
    for (const planId of launchedStepPlans(state, ref)) {
      if (details.has(planId)) continue;
      const loader = new HeldListLoader(client, dispatcher, ref.engineId, planDetails);
      details.set(planId, loader);
      loader.follow((now) => (launchedStepPlans(now, ref).includes(planId) ? { planId } : null));
    }
  };
  const stop = client.state.subscribe(followEach);
  followEach(client.state.value);
  return () => {
    stop();
    lists.dispose();
    for (const loader of details.values()) loader.dispose();
  };
};
