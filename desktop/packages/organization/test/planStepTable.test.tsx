/*
 * The Plan tab's table of steps painted in the window, against the fake engine: its three layouts by its own width, the
 * blocks that fold, what each row says and in what colour, and that reading it asks the engine for no step. What a step
 * is, its counts and its times are the common table's (planTableCases.test.ts).
 */
import { FakeEngine, KoeWireFixtures } from "@koe/testing";
import { type Plan, type PlanOwnerKind, type PlanStep, RpcMethods } from "@koecode/koewire";
import { cleanup, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { stepTableLayout } from "../src/plans/PlanStepTable";
import { type FakePlans, fakePlans, fakePower, longPlan, longStepId, plan, planStep, planUuid, stepUuid } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const PROJECT = "11111111-1111-4111-8111-111111111111";
const SESSION = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const ID = planUuid("aaaaaaaa", 1);
const NOW = Date.now();
const minutesAgo = (minutes: number) => NOW - minutes * 60_000 - 5_000;

/** The width the table measures: jsdom lays nothing out. */
let width = 1000;
const realRect = Element.prototype.getBoundingClientRect;
beforeEach(() => {
  width = 1000;
  Element.prototype.getBoundingClientRect = function (this: Element) {
    return this.classList.contains("koe-plan-steps") ? new DOMRect(0, 0, width, 400) : realRect.call(this);
  };
});

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
  Element.prototype.getBoundingClientRect = realRect;
});

async function mount(value: Plan): Promise<{ m: Mounted; plans: FakePlans }> {
  const plans = fakePlans({ plans: [value] });
  mounted = await mountApp(
    new FakeEngine({
      name: "este-equipo",
      projects: [KoeWireFixtures.project(PROJECT, { name: "recetas" })],
      sessions: [KoeWireFixtures.session(SESSION, { name: "main", projectId: PROJECT, sortOrder: 0 })],
      domains: [plans, fakePower(false)],
    }),
  );
  await mounted.open(SESSION, "plan");
  return { m: mounted, plans };
}

/** A launched plan of `steps`. */
function launched(steps: readonly PlanStep[], o: { owner?: PlanOwnerKind; status?: Plan["status"] } = {}): Plan {
  return plan({
    id: ID,
    projectId: PROJECT,
    number: 1,
    status: o.status ?? "running",
    startedAt: minutesAgo(90),
    run: { branch: "plan/1", worktrees: [], ...(o.owner === undefined ? {} : { owner: o.owner }) },
    steps,
  });
}

const rows = (m: Mounted) => all(m.container, ".koe-plan-step-row").map((row) => Number(row.getAttribute("data-step")));
const row = (m: Mounted, number: number) => one(m.container, `.koe-plan-step-row[data-step="${number}"]`);
const says = (m: Mounted, number: number) => one(row(m, number), ".koe-plan-step-says").textContent;
const tones = (m: Mounted, number: number) => all(row(m, number), ".koe-plan-step-says [data-tone]").map((piece) => [piece.getAttribute("data-tone"), one(piece, "span").textContent]);
const time = (m: Mounted, number: number) => one(row(m, number), ".koe-plan-step-time").textContent;
const iconOf = (m: Mounted, number: number) => one(row(m, number), ".koe-plan-step-icon").firstElementChild!;

async function press(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}

const FOLDED = [1, 10, 20, 28, 35, 39, 44];

describe("the layout of the table, by its own width", () => {
  it("has its limits at 864 and 560", () => {
    expect([0, 559, 560, 863, 864].map(stepTableLayout)).toEqual(["wide", "narrow", "medium", "medium", "wide"]);
  });

  // jsdom has no layout. Run with KOECODE_WEBKIT=1 where Playwright's WebKit is installed.
  it.runIf(process.env.KOECODE_WEBKIT)("shares the intrinsic model width across rows and heading", async () => {
    const { webkit } = await import("playwright");
    const { readFileSync } = await import("node:fs");
    const names = ["GPT-6.3 Astra", "Opus 5.5", "Predeterminado"];
    const { m } = await mount(launched(names.map((model, i) => planStep({
      number: i + 1, title: ["Preparar la tienda", "Procesar el pago", "Enviar el recibo"][i]!,
      status: "done", launch: { agent: i ? "claude_code" : "codex", model },
    }))));
    const browser = await webkit.launch();
    try {
      const page = await browser.newPage();
      const css = ["shell/src/theme/tokens.css", "shell/src/theme/base.css", "shell/src/styles.css", "organization/src/plans/plans.css", "organization/src/plans/planSteps.css"]
        .map((file) => readFileSync(import.meta.dirname + "/../../" + file, "utf8")).join("\n");
      await page.setContent(`<style>${css}body{width:1000px;font-family:var(--koe-font-ui);color:var(--koe-text);background:var(--koe-content-bg)}</style>${one(m.container, ".koe-plan-steps").outerHTML}`);
      const cells = page.locator('.koe-plan-steps-columns > :nth-child(6), [data-column="model"]');
      const widths = await cells.evaluateAll((elements) => elements.map((cell) => {
        const range = document.createRange();
        range.selectNodeContents(cell);
        return { width: cell.getBoundingClientRect().width, text: range.getBoundingClientRect().width };
      }));
      expect(await page.locator(".koe-plan-step-model").allTextContents()).toEqual(names);
      const widest = Math.max(...widths.map((cell) => cell.text));
      for (const cell of widths) expect(Math.abs(cell.width - widest)).toBeLessThan(1);

      await page.locator(".koe-plan-step-says").first().evaluate((el) => { el.textContent = "No pasa · 2 bloqueantes · 1 nota"; });
      await page.locator(".koe-plan-step-model").first().evaluate((el) => { el.textContent = "GPT-6.3 Astra ".repeat(20); });
      const fits = (el: Element) => el.scrollWidth <= el.clientWidth;
      expect(await page.locator(".koe-plan-step-says").first().evaluate(fits)).toBe(true);
      expect(await page.locator('[data-column="model"]').first().evaluate(fits)).toBe(false);
      expect(await page.locator(".koe-plan-steps-table").evaluate(fits)).toBe(true);
    } finally {
      await browser.close();
    }
  });

  it("wide: every column, with the agent's icon and its name under the pointer", async () => {
    const { m } = await mount(longPlan("running", { projectId: PROJECT }));
    expect(textsOf(m.container, '.koe-plan-steps-columns [role="columnheader"]')).toEqual(["#", "Paso", "Tipo", "Agente", "Modelo", "Estado", "Tiempo"]);
    await press(m, row(m, 1));
    expect(all(row(m, 3), '[role="cell"]').map((cell) => cell.textContent)).toEqual(["3", "Construcción", "Construcción", "×2", "claude-opus-5-5", "Hecho", "2 h 29 min"]);
    expect(one(row(m, 3), ".koe-plan-step-agent").title).toBe("Claude Code · 2 agentes");
    expect(one(row(m, 2), ".koe-plan-step-agent").title).toBe("Claude Code");
    expect(all(m.container, ".koe-plan-step-kind")).toEqual([]);
    // A title that is cut is read whole under the pointer.
    expect(one(row(m, 5), ".koe-plan-step-title").title).toBe("Servidor: la sincronización por partes, con lo que cambió en cada dispositivo");
  });

  it("says what a step is to run on before it starts, fainter than what it ran on, and again when the engine changes it", async () => {
    const told = [
      planStep({ number: 1, status: "done", startedAt: minutesAgo(9), finishedAt: minutesAgo(5), launch: { agent: "claude_code" }, metrics: { agents: 1, agent: "claude_code" }, usage: { wallClockMs: 60_000, turns: 3, inputTokens: 0, outputTokens: 0, models: ["claude-opus-5-5"] } }),
      planStep({ number: 2, status: "running", startedAt: minutesAgo(5), launch: { agent: "claude_code", model: "claude-fable-5-2" }, metrics: { agents: 1, agent: "claude_code" } }),
      planStep({ number: 3, launch: { agent: "claude_code" } }),
    ];
    const { m, plans } = await mount(launched(told));
    const model = (number: number) => one(row(m, number), ".koe-plan-step-model");
    const agent = (number: number) => one(row(m, number), ".koe-plan-step-agent");
    const planned = (element: HTMLElement) => element.hasAttribute("data-planned");
    expect([1, 2, 3].map((number) => model(number).textContent)).toEqual(["claude-opus-5-5", "claude-fable-5-2", "Predeterminado"]);
    expect([1, 2, 3].map((number) => [planned(agent(number)), planned(model(number))])).toEqual([[false, false], [false, true], [true, true]]);
    expect([agent(3).title, model(3).title]).toEqual(["Previsto: Claude Code", "Previsto: Predeterminado"]);
    plans.upsert(launched([...told.slice(0, 2), { ...told[2]!, launch: { agent: "codex", model: "gpt-5.2" } }]));
    await m.settle();
    expect([agent(3).title, model(3).textContent]).toEqual(["Previsto: Codex", "gpt-5.2"]);
  });

  it("medium: four columns, with the type, the agent and the model under the title", async () => {
    width = 700;
    const { m } = await mount(longPlan("running", { projectId: PROJECT }));
    expect(textsOf(m.container, '.koe-plan-steps-columns [role="columnheader"]')).toEqual(["#", "Paso", "Estado", "Tiempo"]);
    await press(m, row(m, 1));
    expect(one(row(m, 9), ".koe-plan-step-kind").textContent).toBe("Revisión·claude-opus-5-5");
    expect(all(row(m, 9), ".koe-plan-step-kind img")).toHaveLength(2);
    expect(all(row(m, 1), ".koe-plan-step-kind")).toEqual([]);
    expect(says(m, 9)).toBe("Pasa · 2 notas");
  });

  it("narrow: no columns, the state before the title, and a third line only for what the icon does not say", async () => {
    width = 420;
    const { m } = await mount(longPlan("running", { projectId: PROJECT }));
    expect(all(m.container, ".koe-plan-steps-columns")).toEqual([]);
    await press(m, one(m.container, '[data-action="unfold-all"]'));
    expect(one(row(m, 2), ".koe-plan-step-title").textContent).toBe("#2 Análisis y contrato");
    expect(one(row(m, 2), '.koe-plan-step-icon[role="img"]').getAttribute("aria-label")).toBe("Hecho");
    expect(all(row(m, 2), ".koe-plan-step-says")).toEqual([]);
    expect(says(m, 36)).toBe("Por aprobar");
    expect(says(m, 30)).toBe("2 de 3 piezas");
    expect(says(m, 13)).toBe("No pasa · 2 bloqueantes · 1 nota");
    expect(time(m, 36)).toBe("hace 2 h 32 min");
  });
});

describe("the blocks", () => {
  it("start folded, with how many of their steps are done; a click folds and unfolds each", async () => {
    const { m } = await mount(longPlan("running", { projectId: PROJECT }));
    expect(one(m.container, "[data-steps-size]").textContent).toBe("33 en 5 bloques");
    expect(rows(m)).toEqual(FOLDED);
    expect([says(m, 1), says(m, 35), says(m, 39)]).toEqual(["7 de 7", "0 de 3 · te espera", "0 de 4"]);
    expect(one(row(m, 28), '[role="progressbar"]').getAttribute("aria-valuenow")).toBe("3");
    await press(m, row(m, 1));
    expect(rows(m)).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 20, 28, 35, 39, 44]);
    // From its chevron too, and no other row has one: what runs at once and a split construction do not fold.
    await press(m, one(row(m, 1), '[data-action="toggle-block"]'));
    expect(rows(m)).toEqual(FOLDED);
    expect([...new Set(all(m.container, '[data-action="toggle-block"]').map((chevron) => chevron.closest("[data-class]")?.getAttribute("data-class")))]).toEqual(["block"]);
    await press(m, row(m, 20));
    expect(rows(m)).toEqual(FOLDED);
    expect(one(row(m, 20), ".koe-plan-step-title").textContent).toBe("En paralelo · La tableta y la web a la vez · cada bloque en su worktree");
  });

  it("«Desplegar todo» and «Plegar todo», and what is unfolded stays after an upsert", async () => {
    const value = longPlan("running", { projectId: PROJECT });
    const { m, plans } = await mount(value);
    const fold = () => one(m.container, ".koe-plan-steps-fold");
    expect(fold().textContent).toBe("Desplegar todo");
    await press(m, fold());
    expect(rows(m)).toHaveLength(42);
    expect(fold().textContent).toBe("Plegar todo");
    await press(m, fold());
    expect(rows(m)).toEqual(FOLDED);

    await press(m, row(m, 39));
    const steps = value.steps!.map((step) => (step.number === 42 ? { ...step, title: "Capturas, otra vez" } : step));
    plans.upsert({ ...value, steps }, { changed: [longStepId(42)] });
    await m.settle();
    expect(rows(m)).toEqual([...FOLDED.slice(0, 6), 40, 41, 42, 43, 44]);
    expect(one(row(m, 42), ".koe-plan-step-title").textContent).toBe("Capturas, otra vez");
  });

  it("a step opens and its row stands out; a change of the plan does not unfold what the person folded after", async () => {
    const value = longPlan("running", { projectId: PROJECT });
    const { m, plans } = await mount(value);
    await press(m, row(m, 35).querySelector<HTMLElement>(".koe-plan-step-open")!);
    await press(m, row(m, 36));
    expect(all(m.container, ".koe-plan-step-row[data-selected]").map((item) => item.getAttribute("data-step"))).toEqual(["36"]);
    await press(m, row(m, 35));
    plans.upsert({ ...value, title: "Otro título" }, { changed: [] });
    await m.settle();
    expect(rows(m)).toEqual(FOLDED);
  });

  it("a block stopped itself opens instead of folding, and its chevron still folds it; any block opens from its menu", async () => {
    const stop = { reason: "approval", approval: "changed_contract", text: { code: "x", text: "" }, at: minutesAgo(5), answers: ["as_is"] } as const;
    const { m } = await mount(
      launched([
        planStep({ number: 1, status: "stopped", hasContract: true, stop }),
        planStep({ number: 2, parentId: stepUuid(1) }),
        planStep({ number: 3 }),
        planStep({ number: 4, parentId: stepUuid(3) }),
      ]),
    );
    await press(m, row(m, 1));
    expect(rows(m)).toEqual([1, 3]);
    expect(row(m, 1).getAttribute("data-selected")).toBe("true");
    await press(m, one(row(m, 1), '[data-action="toggle-block"]'));
    expect(rows(m)).toEqual([1, 2, 3]);
    fireEvent.contextMenu(row(m, 3));
    await m.settle();
    const item = [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((element) => element.textContent?.includes("Ver el paso"));
    await press(m, item!);
    expect(row(m, 3).getAttribute("data-selected")).toBe("true");
  });
});

describe("what a row says", () => {
  const working = [
    planStep({ number: 1, status: "running", startedAt: minutesAgo(32) }),
    planStep({ number: 2, status: "running", startedAt: minutesAgo(40) }),
    planStep({ number: 3, parentId: stepUuid(2), addedBy: stepUuid(2), status: "done", startedAt: minutesAgo(40), finishedAt: minutesAgo(20) }),
    planStep({ number: 4, parentId: stepUuid(2), addedBy: stepUuid(2), status: "running", startedAt: minutesAgo(20) }),
    planStep({ number: 5, status: "ready" }),
    planStep({ number: 6, status: "pending" }),
    planStep({ number: 7, status: "skipped" }),
  ];

  it("shows why a ready step waits", async () => {
    const { m } = await mount(launched([planStep({ number: 1, status: "ready", readyReason: "load" })]));
    expect(says(m, 1)).toBe("El equipo va muy cargado. Empezará solo");
  });

  it("an indicator turns only in the rows of the steps an agent works on", async () => {
    const { m } = await mount(launched(working));
    expect(all(m.container, ".koe-plan .koe-ui-spinner").map((spinner) => spinner.closest("[data-step]")?.getAttribute("data-step"))).toEqual(["1", "4"]);
    expect(working.map((step) => says(m, step.number))).toEqual(["Trabajando", "1 de 2 piezas", "Hecho", "Trabajando", "Lista; espera un agente libre", "Pendiente", "Omitido"]);
    expect([3, 5, 6, 7].map((number) => iconOf(m, number).getAttribute("data-icon"))).toEqual(["checkmark.circle.fill", "circle.dotted", "circle", "forward.end.circle"]);
    expect([time(m, 1), time(m, 2), time(m, 3), time(m, 5)]).toEqual(["lleva 32 min", "lleva 40 min", "20 min", ""]);
  });

  it("paused: what had started says so in grey, and nothing turns", async () => {
    const { m } = await mount(launched(working, { status: "paused" }));
    expect(all(m.container, ".koe-plan .koe-ui-spinner")).toEqual([]);
    expect([says(m, 1), says(m, 2), says(m, 4)]).toEqual(["En pausa", "1 de 2 piezas · en pausa", "En pausa"]);
    expect(tones(m, 1)).toEqual([]);
    expect(iconOf(m, 1).getAttribute("data-icon")).toBe("pause.circle.fill");
    expect(time(m, 1)).toBe("");
  });

  it("a review says whether it passed and its findings, from the plan's list alone", async () => {
    const review = (number: number, o: Partial<PlanStep>) => planStep({ number, kind: "review", status: "done", startedAt: minutesAgo(30), finishedAt: minutesAgo(10), ...o });
    const findings = (blocking: number, notes: number) => ({ agents: 1, findings: { blocking, notes, preexisting: 0 } });
    const { m } = await mount(
      launched([
        review(1, { metrics: findings(0, 2) }),
        review(2, { metrics: findings(2, 0) }),
        review(3, { metrics: { ...findings(1, 1), outdated: true } }),
        // Judged again: what it found the time before says nothing now.
        { ...review(4, { metrics: findings(1, 0), status: "running" }), finishedAt: undefined } as unknown as PlanStep,
      ]),
    );
    expect([1, 2, 3, 4].map((number) => says(m, number))).toEqual(["Pasa · 2 notas", "No pasa · 2 bloqueantes", "Caducada", "Trabajando"]);
    expect([1, 2, 3, 4].map((number) => tones(m, number))).toEqual([[["good", "Pasa"]], [["bad", "No pasa"]], [], []]);
    expect(m.engine.calls.filter((call) => call.rpc.method === RpcMethods.PlanStep.name)).toEqual([]);
  });

  it.each([
    ["user", "Te espera", "person"],
    ["session", "Te espera", "person"],
    [undefined, "Te espera", "person"],
    ["koe", "Espera a Koe", "koe"],
  ] as const)("a stop of a plan whose owner is %s says «%s»", async (owner, text, waits) => {
    const stop = { reason: "question", text: { code: "x", text: "¿?" }, at: minutesAgo(57), answers: ["text"] } as const;
    const { m } = await mount(
      launched([planStep({ number: 1, status: "stopped" }), planStep({ number: 2, parentId: stepUuid(1), status: "stopped", startedAt: minutesAgo(60), stop })], {
        status: "needs_attention",
        ...(owner === undefined ? {} : { owner }),
      }),
    );
    const person = waits === "person";
    // The block says it only when it is the person's to answer.
    expect([says(m, 1), row(m, 1).getAttribute("data-waits")]).toEqual([person ? "0 de 1 · te espera" : "0 de 1", person ? "person" : null]);
    await press(m, row(m, 1));
    expect([says(m, 2), time(m, 2), row(m, 2).getAttribute("data-waits")]).toEqual([text, "hace 57 min", waits]);
    expect(tones(m, 2)).toEqual(person ? [["waiting", text]] : []);
    expect(one(row(m, 2), ".koe-plan-step-time").getAttribute("data-waiting")).toBe(person ? "true" : null);
    expect(all(row(m, 2), ".koe-fox")).toHaveLength(person ? 0 : 1);
  });

  it("a step with changes no review covers says so", async () => {
    const { m } = await mount({ ...launched([planStep({ number: 1, status: "done" }), planStep({ number: 2, status: "done" })]), unreviewed: true, unreviewedSteps: [stepUuid(2)] });
    expect(all(m.container, ".koe-plan-step-row .koe-ui-pill").map((pill) => [pill.closest("[data-step]")?.getAttribute("data-step"), pill.textContent])).toEqual([["2", "Sin revisar"]]);
  });
});
