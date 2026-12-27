// The work thread's capture screens (app/screens/chatThread.ts): their KoeWire items go through the live chat's and
// the history's one conversion (ChatEntry.from) and the thread's rule, and give what the captures must show, in
// Spanish: the ACP session's thought, plan with «Prioridad alta», grouped reads and search, three diffs (one new),
// «npm install» with the agent's named options, «npm test» without an exit label, and the turn's line; Claude
// Code's TodoWrite plan, Edit diffs and Bash with unnamed options and no exit code.
import { ChatEntry, type PlanEntry } from "@koe/state";
import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";
import { type ThreadBlock, type ThreadStep, threadBlocks } from "../../packages/sessions/src/chat/chatThread";
import {
  threadPermissionButtons,
  threadPermissionPrompt,
  threadPlanBar,
  threadStepRow,
  threadTurnLine,
} from "../../packages/sessions/src/chat/threadRows";
import { SAMPLE_NOW } from "../screens/clock";
import { RECIPES_MAIN, type ThreadAgent, type ThreadMoment, THREAD_AGENTS, THREAD_MOMENTS, threadChat, threadPending, turnStart } from "../screens/chatThread";

const t = createTexts("es").t;
/** The harness runs in UTC: a time of day as the chat writes it there. */
const time = (ms: number) => new Date(ms).toISOString().slice(11, 16).replace(/^0/, "");

function entriesOf(agent: ThreadAgent, moment: ThreadMoment): ChatEntry[] {
  return threadChat(agent, moment, "es").map((item) => {
    const entry = ChatEntry.from(item);
    if (entry === null) throw new Error(`item ${item.id} has no payload`);
    return entry;
  });
}

function blocksOf(agent: ThreadAgent, moment: ThreadMoment): ThreadBlock[] {
  return threadBlocks(entriesOf(agent, moment), moment !== "done");
}

const steps = (blocks: readonly ThreadBlock[]): ThreadStep[] => blocks.flatMap((block) => (block.block === "steps" ? block.steps : []));
const rows = (blocks: readonly ThreadBlock[]) => steps(blocks).map((step) => threadStepRow(t, step));

function one<K extends ThreadBlock["block"]>(blocks: readonly ThreadBlock[], kind: K): Extract<ThreadBlock, { block: K }> {
  const found = blocks.filter((block): block is Extract<ThreadBlock, { block: K }> => block.block === kind);
  expect(found).toHaveLength(1);
  return found[0] as Extract<ThreadBlock, { block: K }>;
}

describe("the work thread's capture screens", () => {
  it.each([["failure", 1, [1, 5, 2]], ["long", 2, [1, 5, 1, 4, 3, 4]]] as const)("keeps the ACP lead-in and renders the %s ending", (agent, code, sizes) => {
    for (const moment of ["working", "permission"] as const) {
      expect(entriesOf(agent, moment)).toEqual(entriesOf("acp", moment));
    }
    const blocks = blocksOf(agent, "done");
    expect(blocks.flatMap((block) => block.block === "steps" ? [block.steps.length] : [])).toEqual(sizes);
    expect(rows(blocks).flatMap((row) => row.row === "command" && row.failure ? [row.failure] : [])).toEqual([`Salió con ${code}`]);
    expect(blocks.at(-1)?.block).toBe("meta");
  });

  it("every item of every moment is an entry of the chat, of the session, and none is the generic unknown row", () => {
    for (const agent of THREAD_AGENTS) {
      for (const moment of THREAD_MOMENTS) {
        const entries = entriesOf(agent, moment);
        expect(entries.every((entry) => entry.sessionId === RECIPES_MAIN && entry.kind !== "unknown")).toBe(true);
        expect(entries.some((entry) => entry.kind === "plan")).toBe(true);
        expect(blocksOf(agent, moment).filter((block) => block.block === "row")).toEqual([]);
      }
    }
  });

  it("every diff's hunk counts its lines: the old ones are its context and removals, the new ones its context and additions", () => {
    for (const agent of THREAD_AGENTS) {
      for (const moment of THREAD_MOMENTS) {
        for (const entry of entriesOf(agent, moment)) {
          if (entry.kind !== "tool") continue;
          for (const hunk of entry.tool.diff?.hunks ?? []) {
            const count = (marks: string) => hunk.lines.filter((line) => marks.includes(line[0] ?? " ")).length;
            expect([hunk.oldLines, hunk.newLines], `${agent} ${moment} ${entry.id} @${hunk.oldStart}`).toEqual([count(" -"), count(" +")]);
          }
        }
      }
    }
  });

  it("the ACP session: its plan with «Prioridad alta», the group, three diffs, the commands, and the line", () => {
    const blocks = blocksOf("acp", "done");

    const working = entriesOf("acp", "working");
    const bar = threadPlanBar(t, working, true);
    expect(bar?.progress).toBe("1 de 5");
    expect(bar?.current).toBe("Paginar el endpoint con cursor");
    expect(bar?.entries.filter((entry) => entry.priority !== null).map((entry) => entry.priority)).toEqual(["Prioridad alta"]);

    const [group, ...rest] = rows(blocks);
    expect(group).toMatchObject({ row: "group", title: "Leyó 3 archivos", detail: "y buscó «buscarRecetas»" });
    const edits = rest.filter((row) => row.row === "edit");
    expect(edits.map((row) => [row.look.verb, row.name, row.counts])).toEqual([
      ["Editó", "busqueda.ts", { added: "+9", removed: "−3" }],
      ["Editó", "ListaBusqueda.tsx", { added: "+9", removed: "−2" }],
      ["Creó", "busqueda.test.ts", { added: "+18", removed: null }],
    ]);
    const commands = rest.filter((row) => row.row === "command");
    expect(commands.map((row) => [row.prompt, row.failure, row.answer])).toEqual([
      ["$ npm install --save-dev msw", null, "Permitir una vez"],
      ["$ npm test -- busqueda", null, null],
    ]);

    expect(threadTurnLine(t, one(blocks, "meta").meta, SAMPLE_NOW, time).text).toBe("9:33–9:37 · 4 min · 9 pasos");
  });

  it("the ACP session waits on «npm install» with the agent's named options; at work, its edit is in course", () => {
    const pending = threadPending("acp", "es");
    expect(threadPermissionButtons(t, pending.options, pending.allowAlways).map((button) => button.title)).toEqual(["Permitir una vez", "Permitir siempre «npm install»", "Rechazar"]);
    const card = one(blocksOf("acp", "permission"), "permission");
    expect(card.call?.tool.toolUseId).toBe(pending.toolUseId);
    expect(threadPermissionPrompt(t, card, (text) => text.text ?? "").prompt).toBe("$ npm install --save-dev msw");

    const working = rows(blocksOf("acp", "working"));
    expect(working.at(-1)).toMatchObject({ row: "edit", state: "running", opens: false });
    expect(one(blocksOf("acp", "working"), "meta").meta).toMatchObject({ working: true, start: turnStart("working") });
  });

  it("the Claude Code session: TodoWrite as the plan, Edit's diffs, Bash with unnamed options and no exit code", () => {
    const blocks = blocksOf("claude", "done");
    const plan = entriesOf("claude", "permission").find((entry): entry is PlanEntry => entry.kind === "plan");
    expect(plan?.plan.entries).toHaveLength(4);
    expect(threadPlanBar(t, entriesOf("claude", "permission"), true)?.progress).toBe("3 de 4");

    const all = rows(blocks);
    expect(all.filter((row) => row.row === "edit").map((row) => [row.look.verb, row.name])).toEqual([
      ["Editó", "fotos.ts"],
      ["Editó", "TarjetaReceta.tsx"],
    ]);
    const commands = all.filter((row) => row.row === "command");
    expect(commands.map((row) => [row.prompt, row.failure, row.answer])).toEqual([
      ["$ npm install sharp", null, "Permitir"],
      ["$ npm test -- fotos", null, null],
    ]);

    const pending = threadPending("claude", "es");
    expect(threadPermissionButtons(t, pending.options, pending.allowAlways).map((button) => button.title)).toEqual(["Permitir", "Siempre", "Rechazar"]);
    expect(threadTurnLine(t, one(blocks, "meta").meta, SAMPLE_NOW, time).text).toBe("9:33–9:37 · 4 min · 7 pasos");
  });
});
