/*
 * The common rule of the Plan tab's table of steps, on the desktop's: every case of assets/plan-table/cases.json, read
 * in place. The number of cases is pinned, as in every app that reads the table.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { createTexts } from "@koe/texts";
import { type PlanOwnerKind, type PlanStatus, PlanStep, jsonRead } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { modelName } from "@koe/shell";
import { type Unfolded, allUnfolded, planElapsed, revealed, stepAgent, stepDuration, stepElapsed, stepTook, toggled, unfoldedAll, visibleRows } from "../src/plans/PlanStepRows";
import { type StepTree, sizeOf, stepPulse, stepTree, stopsWaitFor } from "../src/plans/PlanSteps";
import { plan } from "../src/testing";

interface Listed {
  readonly status: PlanStatus;
  readonly steps: readonly unknown[];
}
interface RowsCase {
  readonly name: string;
  readonly plan: string;
  readonly status?: PlanStatus;
  readonly owner?: PlanOwnerKind;
  readonly steps: number;
  readonly blocks: number;
  readonly waiting: number;
  readonly working: number;
  readonly rows: readonly object[];
}
interface FoldingCase {
  readonly name: string;
  readonly plan: string;
  readonly do: readonly { readonly op: string; readonly number?: number; readonly plan?: string }[];
  readonly visible: readonly number[];
  readonly all_unfolded: boolean;
}
interface TimeCase {
  readonly name: string;
  readonly status: PlanStatus;
  readonly owner?: PlanOwnerKind;
  readonly steps?: readonly unknown[];
  readonly number?: number;
  readonly started_at?: number;
  readonly finished_at?: number;
  readonly now: number;
  readonly says?: string;
  readonly duration?: string;
  readonly took?: string;
}
interface Table {
  readonly version: number;
  readonly plans: Readonly<Record<string, Listed>>;
  readonly rows: readonly RowsCase[];
  readonly folding: readonly FoldingCase[];
  readonly times: readonly TimeCase[];
  readonly waits: readonly { readonly name: string; readonly status: PlanStatus; readonly owner?: PlanOwnerKind; readonly waits?: string }[];
  readonly agents: readonly { readonly name: string; readonly steps: readonly unknown[]; readonly number: number; readonly agent?: string; readonly launched?: number; readonly model?: string; readonly planned_agent?: boolean; readonly planned_model?: boolean }[];
  readonly models: readonly { readonly model: string; readonly name: string }[];
}

const table = JSON.parse(readFileSync(resolve(import.meta.dirname, "../../../../assets/plan-table/cases.json"), "utf8")) as Table;
const LANGUAGES = ["es", "en"] as const;

/** A plan of what a case gives, its steps read as KoeWire's. */
function planOf(o: { status: PlanStatus; owner?: PlanOwnerKind | undefined; steps?: readonly unknown[]; startedAt?: number | undefined; finishedAt?: number | undefined }) {
  return plan({
    id: "00000000-0000-1000-8000-00000000a001",
    projectId: "00000000-0000-1000-8000-00000000b001",
    number: 1,
    status: o.status,
    steps: (o.steps ?? []).map((step) => PlanStep.fromValue(jsonRead(JSON.stringify(step)))),
    run: { branch: "plan/a", worktrees: [], ...(o.owner === undefined ? {} : { owner: o.owner }) },
    ...(o.startedAt === undefined ? {} : { startedAt: o.startedAt }),
    ...(o.finishedAt === undefined ? {} : { finishedAt: o.finishedAt }),
  });
}

function treeOf(name: string): StepTree {
  return stepTree(planOf(table.plans[name]!));
}

function nodeOf(tree: StepTree, number: number | undefined) {
  const node = tree.nodes.find((item) => item.step.number === number);
  if (node === undefined) throw new Error(`no step ${number}`);
  return node;
}

describe("the common table of the Plan tab's steps (assets/plan-table/cases.json)", () => {
  it("has every case it had", () => {
    expect(table.version).toBe(1);
    const { rows, folding, times, waits, agents, models } = table;
    expect([rows, folding, times, waits, agents, models].map((cases) => cases.length)).toEqual([13, 13, 30, 9, 15, 10]);
  });

  it.each(table.rows)("rows: $name", (row) => {
    const listed = table.plans[row.plan]!;
    const tree = stepTree(planOf({ ...listed, ...(row.status === undefined ? {} : { status: row.status }), owner: row.owner }));
    expect(
      tree.nodes.map((node) => ({
        number: node.step.number,
        class: node.rowClass,
        type: node.type,
        depth: node.depth,
        state: node.state,
        ...node.count,
        ...(node.waitsFor === undefined ? {} : { waits: node.waitsFor }),
      })),
    ).toEqual(row.rows);
    expect(tree.nodes).toHaveLength(listed.steps.length);
    expect(sizeOf(tree)).toEqual({ steps: row.steps, blocks: row.blocks });
    expect(stepPulse(tree)).toMatchObject({ waiting: row.waiting, working: row.working });
  });

  it.each(table.folding)("folding: $name", (row) => {
    let tree = treeOf(row.plan);
    let unfolded: Unfolded = new Set();
    for (const { op, number, plan: next } of row.do) {
      if (op === "reveal") unfolded = revealed(unfolded, tree, nodeOf(tree, number).step.id);
      else if (op === "toggle") unfolded = toggled(unfolded, nodeOf(tree, number));
      else if (op === "unfold_all") unfolded = unfoldedAll(tree);
      else if (op === "fold_all") unfolded = new Set();
      else if (op === "change") tree = treeOf(next!);
      else throw new Error(`unknown operation ${op}`);
    }
    expect(visibleRows(tree, unfolded).map((node) => node.step.number)).toEqual(row.visible);
    expect(allUnfolded(tree, unfolded)).toBe(row.all_unfolded);
  });

  it.each(table.times)("times: $name", (row) => {
    const value = planOf({ ...row, startedAt: row.started_at, finishedAt: row.finished_at });
    const node = row.steps === undefined ? undefined : nodeOf(stepTree(value), row.number);
    const elapsed = node === undefined ? planElapsed(value, row.now) : stepElapsed(node, row.now);
    const took = node === undefined ? undefined : stepTook(node);
    for (const language of LANGUAGES) {
      const { t } = createTexts(language);
      expect(elapsed?.says).toBe(row.says);
      expect(elapsed === undefined ? undefined : stepDuration(t, elapsed.ms)).toBe(row.duration);
      expect(took === undefined ? undefined : stepDuration(t, took)).toBe(row.took);
    }
  });

  it.each(table.waits)("waits: $name", (row) => {
    expect(stopsWaitFor(planOf(row))).toBe(row.waits);
  });

  it.each(table.agents)("agents: $name", (row) => {
    const options = table.models.filter(({ model, name }) => model !== name).map(({ model, name }) => ({ value: model, displayName: name }));
    const node = nodeOf(stepTree(planOf({ status: "running", steps: row.steps })), row.number);
    const catalog = {
      agents: [{ id: "claude_code", name: "Claude Code", provider: "claude_code", origin: "included", installed: true, login: "ok",
        models: [...options, { value: "opus", displayName: "Latest" }] }],
    } as const;
    const agent = stepAgent(node, catalog);
    if (node.step.launch?.model === "opus") {
      const { usage: _usage, ...beforeReport } = node.step;
      expect(stepAgent({ ...node, step: beforeReport }, catalog)?.model).toBe("Latest");
    }
    expect([agent?.id, agent?.launched, agent?.model]).toEqual([row.agent, row.launched, row.model]);
    expect([agent?.planned ?? false, agent?.modelPlanned ?? false]).toEqual([row.planned_agent ?? false, row.planned_model ?? false]);
  });

  it.each(table.models)("models: $model", ({ model }) => {
    expect(modelName(undefined, model)).toBe(model);
  });
});
