/*
 * The Plan tab painted in the window,
 * against the fake engine with this package's plans domain (`fakePlans`, `fakePower`): what it
 * shows, and what it sends.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { textOf } from "@koe/shell";
import { FakeEngine, FakeRpcError, KoeWireFixtures, readParams } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type Plan, type PlanDisk, type PlanFolderOverlap, type RpcMethod, RpcMethods, Text } from "@koecode/koewire";
import { cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { FakePlans, FakePower, fakePlans, fakePower, plan, planStep } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
const P2 = "22222222-2222-4222-8222-222222222222";
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const S_LOOSE = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
const S_EMPTY = "dddddddd-dddd-4ddd-8ddd-dddddddddddd";

const id = (prefix: string, n: number) => `${prefix}-0000-4000-8000-${n.toString().padStart(12, "0")}`;
const PLAN = (n: number) => id("0000aaaa", n);

function draftingPlan(): Plan {
  return plan({
    id: PLAN(2),
    projectId: P1,
    number: 2,
    title: "Escritorio",
    goal: "Primera app de escritorio fuera del Mac, para Linux. Se conecta a varios motores a la vez.\n\nCon reglas largas.",
    status: "drafting",
    steps: ["Núcleo", "Ventana", "Portada"].map((title, index) => planStep({ number: index + 1, title })),
  });
}

function attentionPlan(): Plan {
  return plan({
    id: PLAN(3),
    projectId: P1,
    number: 3,
    title: "Motor",
    status: "needs_attention",
    startedAt: 1_000,
    run: { branch: "plan/3-motor", worktrees: [] },
    steps: [planStep({ number: 1, status: "running" })],
  });
}

function archivedPlan(): Plan {
  return plan({ id: PLAN(1), projectId: P1, number: 1, title: "Antiguo", status: "archived" });
}

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
});

async function mount(
  o: { plans?: readonly Plan[]; overlaps?: Record<string, readonly PlanFolderOverlap[]>; onBattery?: boolean } = {},
): Promise<{ m: Mounted; plans: FakePlans; power: FakePower }> {
  const plans = fakePlans({ plans: o.plans ?? [archivedPlan(), draftingPlan(), attentionPlan()], ...(o.overlaps === undefined ? {} : { overlaps: o.overlaps }) });
  const power = fakePower(o.onBattery ?? false);
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: [KoeWireFixtures.project(P1, { name: "koecode app" }), KoeWireFixtures.project(P2, { name: "vacío" })],
    sessions: [
      KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }),
      KoeWireFixtures.session(S_LOOSE, { name: "suelta", sortOrder: 1 }),
      KoeWireFixtures.session(S_EMPTY, { name: "otra", projectId: P2, sortOrder: 2 }),
    ],
    domains: [plans, power],
  });
  mounted = await mountApp(engine);
  return { m: mounted, plans, power };
}

const tab = (m: Mounted) => one(m.container, ".koe-plan");
const header = (m: Mounted) => one(m.container, ".koe-plan-header");
const cards = (m: Mounted) => all(m.container, ".koe-plan-card");
const controls = (m: Mounted) => all(header(m), "[data-control]").map((button) => button.getAttribute("data-control"));
const calls = <P,>(m: Mounted, method: RpcMethod<P, unknown>): P[] => m.engine.calls.filter((call) => call.rpc.method === method.name).map((call) => readParams(method, call.rpc.params));
const button = (container: ParentNode, label: string) => {
  const found = all(container, "button").find((item) => item.textContent === label);
  if (found === undefined) throw new Error(`no button «${label}»`);
  return found;
};

describe("the Plan tab", () => {
  it("is a tab of the project's sessions", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "agent");
    expect(all(m.container, '.koe-session-rail [data-tab="plan"]').map((item) => item.getAttribute("aria-label"))).toEqual(["Plan"]);
    await m.open(S_LOOSE, "agent");
    expect(all(m.container, '.koe-session-rail [data-tab="plan"]')).toEqual([]);
  });

  it("shows a card per open plan, the one needing the user first, the closed ones in a menu, and that one shown", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "plan");
    expect(textsOf(m.container, ".koe-plan-card-title")).toEqual(["Motor", "Escritorio"]);
    expect(cards(m).map((card) => card.getAttribute("aria-pressed"))).toEqual(["true", "false"]);
    expect(one(m.container, ".koe-plan-strip-title").textContent).toBe("2 planes abiertos");
    expect(one(header(m), ".koe-plan-title").textContent).toBe("Motor");
    expect(one(header(m), "[data-plan-status]").textContent).toBe("Necesita atención");

    const menu = button(m.container, "Cerrados (1)");
    fireEvent.click(menu);
    expect(textsOf(document.body, '[data-menu="closed-plans"] [role="menuitemcheckbox"]')).toEqual(["Antiguo · Archivado"]);
    fireEvent.click(one(document.body, '[data-menu="closed-plans"] [role="menuitemcheckbox"]'));
    await m.settle();
    // The closed plan being looked at gets a card too, and is the one shown.
    expect(textsOf(m.container, ".koe-plan-card-title")).toEqual(["Motor", "Escritorio", "Antiguo"]);
    expect(one(header(m), ".koe-plan-title").textContent).toBe("Antiguo");

    fireEvent.click(cards(m)[1]!);
    await m.settle();
    expect(one(header(m), ".koe-plan-title").textContent).toBe("Escritorio");
    // The badge also loads the launched plan to count stops waiting for the person.
    expect(calls(m, RpcMethods.PlanGet).map((params) => params.planId)).toEqual([PLAN(3), PLAN(3), PLAN(1), PLAN(2)]);
  });

  it("with a single plan, shows only its header", async () => {
    const { m } = await mount({ plans: [draftingPlan()] });
    await m.open(S_MAIN, "plan");
    expect(all(m.container, ".koe-plan-strip")).toEqual([]);
    expect(one(header(m), ".koe-plan-title").textContent).toBe("Escritorio");
  });

  it("on a project without plans, says how to get one, without buttons", async () => {
    const { m } = await mount();
    await m.open(S_EMPTY, "plan");
    // The project screens' header, with the guide's page on plans (its «?» needs the guide, not mounted here).
    expect(one(tab(m), ".koe-screen-header h2").textContent).toBe("Plan");
    expect(one(tab(m), ".koe-screen-header").dataset.guidePage).toBe("plans");
    expect(one(tab(m), ".koe-plan-placeholder").textContent).toBe(createTexts("es").t("project_plans_placeholder"));
    expect(all(tab(m), "button")).toEqual([]);
  });

  it("distinguishes upstream network and service holds on a live connection", async () => {
    const base = attentionPlan();
    const retryAt = 123456789;
    const text = textOf("plan_hold_other", { agent: "Claude", retry_at: retryAt,
      reason: { code: "alert_blocked_service", text: "Service unavailable" } }, "fallback");
    const { m } = await mount({ plans: [{ ...base, run: { ...base.run!, holds: [
      { agent: "codex", cause: "network", retryAt, text: textOf("other", { agent: "Codex" }, "fallback") },
      { agent: "claude", cause: "service", retryAt, text },
    ] } }] });
    await m.open(S_MAIN, "plan");
    const when = new Intl.DateTimeFormat("es", { timeStyle: "short" }).format(retryAt);
    expect(textsOf(header(m), '[data-notice="hold"]')).toEqual([
      `Sin conexión con el servicio de Codex. El plan volverá a intentarlo a las ${when}.`,
      expect.stringContaining("Claude no pudo trabajar (El servicio del agente"),
    ]);
    expect(m.app.client.state.value.engine(OWN_ENGINE_ID)?.snapshot.presentation.state).toBe("connected");
  });

  it("offers only the controls of each status, and archive and delete wait while it runs or is paused", async () => {
    const statuses = ["drafting", "running", "needs_attention", "paused", "completed", "merged", "aborted", "archived"] as const;
    const { m, plans } = await mount({ plans: [{ ...draftingPlan(), status: "running" }] });
    await m.open(S_MAIN, "plan");
    const seen: Record<string, unknown> = {};
    for (const status of statuses) {
      plans.upsert({ ...plans.plan(PLAN(2))!, status });
      await m.settle();
      const trigger = one(header(m), '[data-action="plan-actions"]') as HTMLButtonElement;
      fireEvent.click(trigger);
      // A menu with nothing to choose does not open: its button is dimmed instead.
      const items = trigger.disabled ? ["(no)"] : all(document.body, '[data-menu="plan-actions"] [role="menuitem"]').map((item) => `${item.textContent}${item.getAttribute("aria-disabled") === "true" ? " (no)" : ""}`);
      fireEvent.click(trigger);
      seen[status] = { controls: controls(m), menu: items };
    }
    expect(seen).toEqual({
      drafting: { controls: ["start"], menu: ["Archivar plan", "Eliminar plan"] },
      running: { controls: ["pause"], menu: ["Abortar", "Archivar plan (no)", "Eliminar plan (no)"] },
      needs_attention: { controls: ["pause"], menu: ["Abortar", "Archivar plan", "Eliminar plan"] },
      paused: { controls: ["resume"], menu: ["Abortar", "Archivar plan (no)", "Eliminar plan (no)"] },
      completed: { controls: ["integrate"], menu: ["Archivar plan", "Eliminar plan"] },
      merged: { controls: [], menu: ["Archivar plan", "Eliminar plan"] },
      aborted: { controls: [], menu: ["Archivar plan", "Eliminar plan"] },
      archived: { controls: [], menu: ["Eliminar plan"] },
    });
  });

  it("pauses and resumes, and aborts and deletes only after confirming", async () => {
    const { m, plans } = await mount({ plans: [attentionPlan(), { ...draftingPlan(), status: "aborted" }] });
    await m.open(S_MAIN, "plan");
    fireEvent.click(one(header(m), '[data-control="pause"]'));
    await m.settle();
    expect(one(header(m), "[data-plan-status]").textContent).toBe("En pausa");
    fireEvent.click(one(header(m), '[data-control="resume"]'));
    await m.settle();
    expect(plans.plan(PLAN(3))?.status).toBe("running");

    fireEvent.click(one(header(m), '[data-action="plan-actions"]'));
    fireEvent.click(one(document.body, '[data-action="abort"]'));
    const dialog = one(document.body, '[role="alertdialog"]');
    expect(dialog.textContent).toContain("¿Abortar el plan «Motor»?");
    fireEvent.click(button(dialog, "Cancelar"));
    await m.settle();
    expect(calls(m, RpcMethods.PlanAbort)).toEqual([]);
    fireEvent.click(one(header(m), '[data-action="plan-actions"]'));
    fireEvent.click(one(document.body, '[data-action="abort"]'));
    fireEvent.click(button(one(document.body, '[role="alertdialog"]'), "Abortar"));
    await m.settle();
    expect(calls(m, RpcMethods.PlanAbort)).toEqual([{ planId: PLAN(3) }]);
    expect(one(header(m), "[data-plan-status]").textContent).toBe("Cancelado");

    fireEvent.click(one(header(m), '[data-action="plan-actions"]'));
    fireEvent.click(one(document.body, '[data-menu="plan-actions"] [data-action="delete"]'));
    expect(one(document.body, '[role="alertdialog"]').textContent).toContain("¿Eliminar el plan «Motor»?");
    fireEvent.click(button(one(document.body, '[role="alertdialog"]'), "Eliminar"));
    await m.settle();
    expect(calls(m, RpcMethods.PlanDelete)).toEqual([{ planId: PLAN(3) }]);
    expect(plans.plan(PLAN(3))).toBeUndefined();
    // The deleted plan is gone: the tab shows the other one.
    expect(one(header(m), ".koe-plan-title").textContent).toBe("Escritorio");
    expect(all(m.container, ".koe-plan-strip")).toEqual([]);
  });

  it("shows a launch and an integration in progress until the engine answers", async () => {
    const ready = draftingPlan();
    const { m, plans } = await mount({ plans: [ready] });
    await m.open(S_MAIN, "plan");
    const release = plans.hold(RpcMethods.PlanStart.name);
    fireEvent.click(one(header(m), '[data-control="start"]'));
    await m.settle();
    // Only a spinner, as on the Mac: what it waits for is said to a screen reader.
    expect(one(header(m), ".koe-plan-busy").textContent).toBe("");
    expect(one(header(m), ".koe-plan-busy").getAttribute("aria-label")).toBe("Esperando al motor…");
    expect(one(header(m), '[data-control="start"]')).toHaveProperty("disabled", true);
    release();
    await m.settle();
    expect(all(header(m), ".koe-plan-busy")).toEqual([]);
    expect(one(header(m), "[data-plan-status]").textContent).toBe("En marcha");

    plans.upsert({ ...plans.plan(PLAN(2))!, status: "completed" });
    await m.settle();
    const integrated = plans.hold(RpcMethods.PlanIntegrate.name);
    fireEvent.click(one(header(m), '[data-control="integrate"]'));
    await m.settle();
    expect(all(header(m), ".koe-plan-busy")).toHaveLength(1);
    integrated();
    await m.settle();
    expect(one(header(m), "[data-plan-status]").textContent).toBe("Integrado");
    expect(controls(m)).toEqual([]);
  });

  it("tells, translated, why the engine refused an action, and the plan does not change", async () => {
    const { m, plans } = await mount({ plans: [attentionPlan()] });
    await m.open(S_MAIN, "plan");
    const reason: Text = { code: "plan_error_step_not_found", text: "Step missing." };
    plans.refuse(RpcMethods.PlanPause.name, new FakeRpcError("conflict", "missing step", { detail: reason }));
    fireEvent.click(one(header(m), '[data-control="pause"]'));
    await m.settle();
    expect(one(m.container, "[data-problem-text]").textContent).toBe("El plan ya no tiene ese paso.");
    expect(one(header(m), "[data-plan-status]").textContent).toBe("Necesita atención");

    // Without a reason of its own, the code's text.
    plans.refuse(RpcMethods.PlanPause.name, new FakeRpcError("unavailable", "busy"));
    fireEvent.click(one(header(m), '[data-control="pause"]'));
    await m.settle();
    expect(one(m.container, "[data-problem-text]").textContent).toBe("El motor no puede hacerlo ahora.");
    fireEvent.click(button(one(m.container, "[data-problem]"), "Cerrar"));
    await m.settle();
    expect(all(m.container, "[data-problem]")).toEqual([]);
  });

  it("says which plan holds the folders when another one is launched over them, and the launch waits", async () => {
    const ready = draftingPlan();
    const { m, plans } = await mount({ plans: [ready] });
    await m.open(S_MAIN, "plan");
    expect(one(header(m), '[data-control="start"]')).toHaveProperty("disabled", false);
    // Another client launches a plan over the same folders: its event says the overlaps may have changed.
    plans.setOverlaps(PLAN(2), [{ planId: PLAN(9), number: 9, title: "Otro", status: "running", folders: ["App"] }]);
    plans.upsert(plan({ id: PLAN(9), projectId: P1, number: 9, title: "Otro", status: "running" }));
    await m.settle();
    fireEvent.click(cards(m).find((card) => card.textContent?.includes("Escritorio"))!);
    await m.settle();
    const reason = "No se puede lanzar mientras el plan «Otro» (En marcha) trabaje en App";
    expect(one(header(m), "[data-notice]").textContent).toBe(reason);
    expect(one(header(m), '[data-control="start"]')).toHaveProperty("disabled", true);
    expect(one(header(m), '[data-control="start"]').title).toBe(reason);
  });

  it("warns of the battery while a launched plan runs, and of a completed plan in the same folders", async () => {
    const overlap: PlanFolderOverlap = { planId: PLAN(7), number: 7, title: "Anterior", status: "completed", folders: ["App", "web"] };
    const { m, power } = await mount({ plans: [{ ...attentionPlan(), status: "running" }], overlaps: { [PLAN(3)]: [overlap] }, onBattery: true });
    await m.open(S_MAIN, "plan");
    expect(textsOf(header(m), "[data-notice]")).toEqual([
      "El plan «Anterior» está completado sin integrar y también trabaja en App, web: integrar los dos puede dar conflictos",
      "El equipo de este motor va con batería: si se duerme, el plan se detiene hasta que despierte.",
    ]);
    power.set(false);
    await m.settle();
    expect(all(header(m), '[data-notice="battery"]')).toEqual([]);
    power.set(true);
    await m.settle();
    expect(all(header(m), '[data-notice="battery"]')).toHaveLength(1);
    expect(calls(m, RpcMethods.EnginePower)).toHaveLength(1);
  });

  describe("the disk", () => {
    const GB = 1_000_000_000;
    const withDisk = (status: Plan["status"], disk: PlanDisk): Plan => {
      const base = attentionPlan();
      return { ...base, status, run: { ...base.run!, disk } };
    };

    it("shows no notice when the plan fits", async () => {
      const { m } = await mount({ plans: [withDisk("running", { usedBytes: 23.5 * GB, freeBytes: 41 * GB, minFreeBytes: 20 * GB })] });
      await m.open(S_MAIN, "plan");
      expect(all(header(m), '[data-notice^="disk"]'), "no notice while it fits").toEqual([]);
    });

    it("«Esperando disco» with a step waiting, «Pausado por falta de disco» with the plan paused for it, in the Mac's words", async () => {
      const waiting = await mount({ plans: [withDisk("running", { usedBytes: 30 * GB, freeBytes: 25 * GB, minFreeBytes: 20 * GB, waiting: true, needBytes: 8 * GB })] });
      await waiting.m.open(S_MAIN, "plan");
      expect(textsOf(header(waiting.m), '[data-notice="disk_waiting"]')).toEqual([
        "Esperando disco: el siguiente paso necesita unos 8 GB y hay 25 GB libres (se reservan 20 GB). Empezará cuando termine otra compilación.",
      ]);
      expect(all(header(waiting.m), '[data-notice="disk_paused"]')).toEqual([]);
      cleanup();
      waiting.m.stop();

      const { m } = await mount({ plans: [withDisk("paused", { usedBytes: 30 * GB, freeBytes: 21 * GB, minFreeBytes: 20 * GB, needBytes: 8 * GB })] });
      await m.open(S_MAIN, "plan");
      expect(textsOf(header(m), '[data-notice="disk_paused"]')).toEqual([
        "Pausado por falta de disco: hay 21 GB libres y una compilación necesita unos 8 GB además de los 20 GB reservados. Libera espacio y reanúdalo.",
      ]);
      expect(all(header(m), '[data-notice="disk_waiting"]')).toEqual([]);
    });
  });

  it("does not ask for the battery while no launched plan is shown", async () => {
    const { m } = await mount({ plans: [draftingPlan()], onBattery: true });
    await m.open(S_MAIN, "plan");
    expect(all(header(m), '[data-notice="battery"]')).toEqual([]);
    expect(calls(m, RpcMethods.EnginePower)).toEqual([]);
  });

  it("follows the plan's events: another client's change shows without asking again", async () => {
    const { m, plans } = await mount({ plans: [draftingPlan()] });
    await m.open(S_MAIN, "plan");
    const before = calls(m, RpcMethods.PlanGet).length;
    const changed = plans.plan(PLAN(2))!;
    const renamed = { ...changed.steps![1]!, title: "Panel" };
    plans.upsert({ ...changed, title: "Escritorio Linux", steps: [changed.steps![0]!, renamed, changed.steps![2]!] }, { changed: [renamed.id] });
    await m.settle();
    expect(one(header(m), ".koe-plan-title").textContent).toBe("Escritorio Linux");
    expect(textsOf(m.container, ".koe-plan-step-open")).toEqual(["Núcleo", "Panel", "Portada"]);
    expect(calls(m, RpcMethods.PlanGet)).toHaveLength(before);
  });

  it("says when the plan has nothing in it yet, and does not launch it", async () => {
    const { m } = await mount({ plans: [plan({ id: PLAN(5), projectId: P1, number: 5, title: "Vacío" })] });
    await m.open(S_MAIN, "plan");
    expect(one(m.container, ".koe-plan-empty-table").textContent).toBe(createTexts("es").t("plan_no_steps"));
    const start = one(header(m), '[data-control="start"]');
    expect([start.hasAttribute("disabled"), start.title]).toEqual([true, "Un plan sin pasos no se puede lanzar."]);
  });
});
