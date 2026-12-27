/*
 * The plans' chips in the project's bar: the Mac's `ProjectBarView` plan items. They say
 * how the project's open plans go from any tab and lead to them.
 */
import { Icon, type Tint, tintValue, useAppContext, useClientState, useNavigation } from "@koe/shell";
import { useText } from "@koe/texts";
import type { PlanStatus, PlanSummary } from "@koecode/koewire";
import { useEffect } from "react";
import { HeldListLoader } from "../common/HeldListLoader";
import { planDetails } from "./PlanDetail";
import { openByUrgency } from "./PlanFacts";
import { planLists } from "./PlanList";
import { needsKoe } from "./PlanOverview";
import { openPlanTab, projectSessionRef } from "./planNavigation";
import { statusKey } from "./planPieces";
import "../common/organization.css";
import "./plans.css";

/** More open plans collapse into «+N» (the Mac's `maxPlanChips`). */
export const MAX_PLAN_CHIPS = 2;

/** The chips' symbols, at the bar's 11 px text. */
const CHIP_ICON_SIZE = 11;

/** The chips' colour: orange when a plan needs the user, green when one runs, the secondary one otherwise. */
export type ChipTint = "attention" | "running" | "secondary";

/** The system colour of each chip tint (ProjectBarView.swift); the secondary one is the sheet's default. */
const CHIP_COLORS: Readonly<Record<ChipTint, Tint | undefined>> = { attention: "orange", running: "green", secondary: undefined };

/** The style that hands a chip its colour as `--koe-chip-tint`. */
function chipStyle(tint: ChipTint) {
  const color = CHIP_COLORS[tint];
  return color === undefined ? undefined : { ["--koe-chip-tint" as string]: tintValue(color) };
}

/** How many steps are done, when the engine reports steps. */
export function chipCount(plan: PlanSummary): string | undefined {
  const [done, total] = [plan.doneStepCount ?? 0, plan.stepCount ?? 0];
  return total > 0 ? `${done}/${total}` : undefined;
}

/** Attention wins over running: a plan waiting for the user must stand out from one that is merely working. */
export function chipTint(statuses: readonly PlanStatus[]): ChipTint {
  if (statuses.includes("needs_attention")) return "attention";
  if (statuses.includes("running")) return "running";
  return "secondary";
}

/** The chips of a project's plans: its open ones, the one most in need of the user first, two at most. */
export function planChips(plans: readonly PlanSummary[]): { readonly shown: readonly PlanSummary[]; readonly hidden: readonly PlanSummary[] } {
  const open = openByUrgency(plans);
  return { shown: open.slice(0, MAX_PLAN_CHIPS), hidden: open.slice(MAX_PLAN_CHIPS) };
}

/**
 * The chips of a project's plans for the slot `session.projectBar`. The project's `plan.list` is loaded while
 * they are on screen. A chip opens the Plan tab on its plan in the session
 * on screen; «+N» opens it as it was. Without open plans it paints nothing.
 */
export function PlanChips({ engineId, projectId }: { engineId: string; projectId: string }) {
  const app = useAppContext();
  const t = useText();
  const state = useClientState();
  const { selected } = useNavigation();
  useEffect(() => {
    const loader = new HeldListLoader(app.client, app.dispatcher, engineId, planLists);
    loader.follow(() => ({ projectId }));
    return () => loader.dispose();
  }, [app, engineId, projectId]);

  const list = state.held(engineId, planLists, { projectId });
  const { shown, hidden } = planChips(list?.plans ?? []);
  if (shown.length === 0) return null;

  const open = (planId: string | null) => {
    const ref = projectSessionRef(app.client.state.value, engineId, projectId, selected);
    if (ref !== undefined) openPlanTab(app, ref, projectId, planId);
  };
  const statusText = (plan: PlanSummary) => t(statusKey(plan.status));
  // Whose plan it is says only the whole plan, which the tab's badge holds. One that needs Koe does not stand out.
  const needs = (plan: PlanSummary) => {
    const whole = state.held(engineId, planDetails, { planId: plan.id })?.plan;
    return plan.status === "needs_attention" && !(whole !== undefined && needsKoe(whole));
  };
  const tintOf = (plans: readonly PlanSummary[]) => chipTint(plans.filter((plan) => plan.status !== "needs_attention" || needs(plan)).map((plan) => plan.status));
  return (
    <div className="koe-plan-chips">
      {shown.map((plan) => (
        <button
          key={plan.id}
          type="button"
          className="koe-plan-chip"
          data-tint={tintOf([plan])}
          style={chipStyle(tintOf([plan]))}
          title={plan.title === "" ? t("plan_show_plan") : plan.title}
          onClick={() => open(plan.id)}
        >
          <ChipIcon attention={needs(plan)} />
          {plan.title !== "" && (
            <>
              <span className="koe-plan-chip-title">{plan.title}</span>
              <span className="koe-plan-chip-dot" aria-hidden="true">
                ·
              </span>
            </>
          )}
          <span className="koe-plan-chip-status">{statusText(plan)}</span>
          {chipCount(plan) !== undefined && <span className="koe-plan-chip-count">{chipCount(plan)}</span>}
        </button>
      ))}
      {hidden.length > 0 && (
        <button
          type="button"
          className="koe-plan-chip koe-plan-chip-more"
          data-tint={tintOf(hidden)}
          style={chipStyle(tintOf(hidden))}
          title={t("plan_chips_more_help", hidden.map((plan) => t("plan_chip", plan.title, statusText(plan))).join(", "))}
          onClick={() => open(null)}
        >
          {t("plan_chips_more", hidden.length)}
        </button>
      )}
    </div>
  );
}

/** The Mac's `exclamationmark.circle.fill` for a plan that needs the user, its plan symbol otherwise (ProjectBarView.swift). */
function ChipIcon({ attention }: { attention: boolean }) {
  return <Icon name={attention ? "exclamationmark.circle.fill" : "point.3.connected.trianglepath.dotted"} size={CHIP_ICON_SIZE} className="koe-plan-chip-icon" />;
}
