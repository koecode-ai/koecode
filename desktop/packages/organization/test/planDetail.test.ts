/*
 * A whole plan as the app holds it (`PlanDetail`: `plan.get` kept by `plan.upsert`), what the Plan tab
 * derives from it (`PlanFacts`), and the engine's texts in the app's language (@koe/shell's `engineText`).
 */
import { engineText } from "@koe/shell";
import { type KoeValue, type Plan, type PlanSummary, type PlanUpsert, Text } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { PlanDetail } from "../src/plans/PlanDetail";
import { openByUrgency } from "../src/plans/PlanFacts";
import { plan, planStep } from "../src/testing";

const P1 = "11111111-1111-4111-8111-111111111111";
const T = (n: number) => `eeeeeeee-0000-4000-8000-00000000000${n}`;

function base(): Plan {
  return plan({
    id: "aaaaaaaa-0000-4000-8000-000000000001",
    projectId: P1,
    number: 1,
    steps: [planStep({ id: T(1), number: 1 }), planStep({ id: T(2), number: 2 }), planStep({ id: T(3), number: 3 })],
  });
}

function upsert(value: Plan, stepIds: readonly string[]): PlanUpsert {
  return { type: "plan.upsert", projectId: value.projectId, plan: value, stepIds };
}

describe("PlanDetail", () => {
  it("applies the steps of an upsert, keeps the others, and drops those missing from step_ids", () => {
    const detail = PlanDetail.of({ plan: base(), overlaps: [] });
    const renamed = planStep({ id: T(2), number: 2, title: "Renombrada" });
    const next = detail.upsert(upsert({ ...base(), title: "Nuevo", steps: [renamed] }, [T(2), T(1)]));
    expect(next.plan.title).toBe("Nuevo");
    expect(next.plan.steps!.map((step) => step.title)).toEqual(["Renombrada", "Paso 1"]);
    expect(next.stale).toBe(false);
  });

  it("is loaded again when its status changes or a step it never had is named", () => {
    const detail = PlanDetail.of({ plan: base(), overlaps: [] });
    expect(detail.upsert(upsert({ ...base(), status: "running", steps: [] }, [T(1), T(2), T(3)])).stale).toBe(true);
    expect(detail.upsert(upsert({ ...base(), steps: [] }, [T(1), T(9)])).stale).toBe(true);
    expect(detail.upsert(upsert({ ...base(), steps: [] }, [T(1)])).reloading().stale).toBe(false);
  });

  it("is loaded again when another plan of the project starts holding folders, not on each of its events", () => {
    const detail = PlanDetail.of({ plan: base(), overlaps: [] });
    const other = plan({ id: "aaaaaaaa-0000-4000-8000-000000000002", projectId: P1, number: 2, status: "drafting" });
    const drafting = detail.other(upsert(other, []));
    expect(drafting.stale).toBe(false);
    const launched = drafting.other(upsert({ ...other, status: "running" }, []));
    expect(launched.stale).toBe(true);
    expect(launched.reloading().other(upsert({ ...other, status: "running", title: "Otro" }, [])).stale).toBe(false);
  });
});

describe("PlanFacts", () => {
  it("orders the open plans by what needs the user, newest first within each", () => {
    const summary = (number: number, status: PlanSummary["status"]): PlanSummary => ({
      id: String(number),
      projectId: P1,
      number,
      title: String(number),
      status,
      createdAt: number,
    });
    const plans = [summary(1, "drafting"), summary(2, "running"), summary(3, "archived"), summary(4, "needs_attention"), summary(5, "drafting"), summary(6, "paused")];
    expect(openByUrgency(plans).map((item) => item.number)).toEqual([4, 2, 6, 5, 1]);
  });
});

describe("engineText", () => {
  const nested = (code: string, text: string) => Text.toValue({ code, text });

  it("fills a code's template with its arguments, nested texts translated too", () => {
    const text: Text = {
      code: "plan_stop_cut_off",
      text: "Interrupted twice.",
      args: new Map([
        ["reason", nested("plan_step_agent_not_closed", "its agent did not close the step")],
      ]) as ReadonlyMap<string, KoeValue>,
    };
    expect(engineText(text, "es")).toBe("Su agente se interrumpió dos veces sin terminar el paso. La última vez: su agente terminó sin cerrar el paso");
  });

  it("shows the engine's English text for a code it does not know", () => {
    expect(engineText({ code: "plan_future_error", text: "Something new happened." }, "es")).toBe("Something new happened.");
  });
});
