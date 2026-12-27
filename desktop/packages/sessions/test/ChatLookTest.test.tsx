/*
 * The chat as the Mac paints it: the tool → symbol map, the tools' marks and the diff cards.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { ToolEntry } from "@koe/state";
import { TextsProvider, createTexts } from "@koe/texts";
import type { ChatToolState, Diff } from "@koecode/koewire";
import { cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { COLLAPSED_LINE_THRESHOLD, ChatEntryView, DiffCard, PREVIEW_LINE_COUNT, TOOL_ICONS, chatDiffModel, iconForTool } from "../src/index";

afterEach(cleanup);

const texts = createTexts("es");
const es = texts.t;
const css = (path: string): string => readFileSync(resolve(import.meta.dirname, path), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

/** A diff of `count` lines, alternating removed and added, from line 10. */
function diffOf(count: number, filePath = "src/app/login.ts"): Diff {
  const lines = Array.from({ length: count }, (_, i) => (i % 2 === 0 ? `-old ${i}` : `+new ${i}`));
  return { filePath, isNewFile: false, hunks: [{ oldStart: 10, oldLines: Math.ceil(count / 2), newStart: 10, newLines: Math.floor(count / 2), lines }] };
}

function tool(state: ChatToolState, name = "Edit", diff?: Diff, withInput = false): ToolEntry {
  return {
    kind: "tool",
    id: `t-${state}`,
    sessionId: "s",
    rev: 1,
    ts: 1_000,
    tool: {
      toolUseId: `t-${state}`,
      name,
      state,
      detail: { primaryInfo: "src/app/login.ts" },
      ...(withInput ? { input: new Map() } : {}),
      ...(diff === undefined ? {} : { diff }),
    },
  } as unknown as ToolEntry;
}

function paint(node: React.ReactNode): HTMLElement {
  return render(<TextsProvider texts={texts}>{node}</TextsProvider>).container;
}

describe("iconForTool", () => {
  it("is the Mac's ToolHelper.iconForTool, copied as data", () => {
    expect(TOOL_ICONS).toEqual({
      read: "doc.text",
      write: "doc.badge.plus",
      edit: "pencil",
      bash: "terminal",
      glob: "magnifyingglass",
      grep: "text.magnifyingglass",
      task: "person.2",
      agent: "person.2",
      webfetch: "globe",
      websearch: "magnifyingglass.circle",
      lsp: "chevron.left.forwardslash.chevron.right",
      notebookedit: "book",
      todoread: "checklist",
      todowrite: "checklist",
    });
  });

  it("ignores case, gives MCP tools the plug and any other tool the wrench", () => {
    expect(iconForTool("Bash")).toBe("terminal");
    expect(iconForTool("WebFetch")).toBe("globe");
    expect(iconForTool("TodoWrite")).toBe("checklist");
    expect(iconForTool("mcp__koecode__list_tasks")).toBe("powerplug");
    expect(iconForTool("SomethingNew")).toBe("wrench");
    expect(iconForTool("constructor")).toBe("wrench");
  });
});

describe("the tool pill", () => {
  it("shows the tool's symbol in green once it succeeded, and its text", () => {
    const pill = paint(<ChatEntryView entry={tool("succeeded", "Bash")} online onRetry={() => {}} />).querySelector<HTMLElement>(".koe-chat-tool-pill")!;
    expect(pill.dataset.toolIcon).toBe("terminal");
    const state = pill.querySelector<HTMLElement>(".koe-chat-tool-state")!;
    expect(state.dataset.state).toBe("succeeded");
    expect(state.getAttribute("aria-label")).toBe(es("tool_succeeded"));
    expect(state.querySelector('[data-icon="terminal"]')).not.toBeNull();
    expect(pill.querySelector(".koe-chat-tool-name")?.textContent).toBe("Bash");
    expect(pill.querySelector(".koe-chat-tool-summary")?.textContent).toBe("src/app/login.ts");
    expect(pill.querySelector(".koe-ui-spinner")).toBeNull();
  });

  it("marks a failed tool for the red", () => {
    const state = paint(<ChatEntryView entry={tool("failed", "Read")} online onRetry={() => {}} />).querySelector<HTMLElement>(".koe-chat-tool-state")!;
    expect(state.dataset.state).toBe("failed");
    expect(state.querySelector('[data-icon="doc.text"]')).not.toBeNull();
    const rules = css("../src/chat/chat.css");
    expect(rules).toMatch(/\.koe-chat-tool-state\[data-state="succeeded"\]\s*\{\s*color:\s*var\(--koe-system-green\)/);
    expect(rules).toMatch(/\.koe-chat-tool-state\[data-state="failed"\][^{]*\{\s*color:\s*var\(--koe-system-red\)/);
  });

  it("shows the shared spinner while the tool runs, and no diff yet", () => {
    const entry = paint(<ChatEntryView entry={tool("running", "Edit", diffOf(2))} online onRetry={() => {}} />);
    expect(entry.querySelector(".koe-chat-tool-state .koe-ui-spinner")).not.toBeNull();
    expect(entry.querySelector(".koe-chat-tool-state [data-icon]")).toBeNull();
    expect(entry.querySelector(".koe-chat-diff")).toBeNull();
  });
});

describe("the step icon", () => {
  it("uses blue while running, green on success and red on failure", () => {
    const rules = css("../src/chat/chat.css");
    const color = (state: string) => {
      const selector = `.koe-thread-step[data-state="${state}"] .koe-thread-lead`;
      return rules.split(selector)[1]?.split("}")[0]?.match(/color:\s*([^;]+)/)?.[1];
    };
    expect(css("../../shell/src/theme/tokens.css")).toContain("--koe-accent: light-dark(#007aff, #0a84ff)");
    expect(color("running")).toBe("var(--koe-accent)");
    expect(color("succeeded")).toBe("light-dark(color-mix(in srgb, var(--koe-system-green) 75%, black), var(--koe-system-green))");
    expect(color("failed")).toBe("var(--koe-system-red)");
  });
});

describe("the diff card", () => {
  it("numbers the lines as the Mac does and counts them", () => {
    const model = chatDiffModel({
      filePath: "a/b/c.ts",
      isNewFile: false,
      hunks: [{ oldStart: 4, oldLines: 3, newStart: 4, newLines: 3, lines: [" same", "-gone", "+came", " tail"] }],
    });
    expect(model.fileName).toBe("c.ts");
    expect(model.lines).toEqual([
      { kind: "context", content: "same", number: 4 },
      { kind: "removed", content: "gone", number: 5 },
      { kind: "added", content: "came", number: 5 },
      { kind: "context", content: "tail", number: 6 },
    ]);
    expect([model.additions, model.deletions]).toEqual([1, 1]);
  });

  it("opens a diff of 10 lines or fewer, with no chevron", () => {
    expect(COLLAPSED_LINE_THRESHOLD).toBe(10);
    const card = paint(<DiffCard diff={diffOf(10)} />).querySelector<HTMLElement>(".koe-chat-diff")!;
    expect(card.querySelectorAll(".koe-diff-line")).toHaveLength(10);
    expect(card.querySelector('[data-action="toggle-diff"]')).toBeNull();
    expect(card.querySelector(".koe-chat-diff-more")).toBeNull();
    expect(card.querySelector(".koe-chat-diff-name")?.textContent).toBe("login.ts");
    expect(card.querySelector(".koe-chat-diff-name")?.getAttribute("title")).toBe("src/app/login.ts");
    expect([...card.querySelectorAll(".koe-chat-diff-counts [data-count]")].map((count) => count.textContent)).toEqual(["+5", "-5"]);
    expect([...card.querySelectorAll(".koe-diff-number")].slice(0, 2).map((cell) => cell.textContent)).toEqual(["10", "10"]);
  });

  it("folds a diff of more than 10 lines on its first 5, and the chevron unfolds and folds it", () => {
    expect(PREVIEW_LINE_COUNT).toBe(5);
    const card = paint(<DiffCard diff={diffOf(11)} />).querySelector<HTMLElement>(".koe-chat-diff")!;
    expect(card.querySelectorAll(".koe-diff-line")).toHaveLength(5);
    expect(card.querySelector(".koe-chat-diff-more")?.textContent).toBe(es("lines_more", 6));
    const chevron = card.querySelector<HTMLElement>('[data-action="toggle-diff"]')!;
    expect(chevron.getAttribute("aria-expanded")).toBe("false");
    expect(chevron.querySelector('[data-icon="chevron.down"]')).not.toBeNull();
    fireEvent.click(chevron);
    expect(card.querySelectorAll(".koe-diff-line")).toHaveLength(11);
    expect(card.querySelector(".koe-chat-diff-more")).toBeNull();
    expect(chevron.getAttribute("aria-expanded")).toBe("true");
    expect(chevron.querySelector('[data-icon="chevron.up"]')).not.toBeNull();
    fireEvent.click(chevron);
    expect(card.querySelectorAll(".koe-diff-line")).toHaveLength(5);
  });

  it("is shown under a finished edit without a click", () => {
    const entry = paint(<ChatEntryView entry={tool("succeeded", "Edit", diffOf(3), true)} online onRetry={() => {}} />);
    expect(entry.querySelectorAll(".koe-chat-diff .koe-diff-line")).toHaveLength(3);
    expect(entry.querySelector(".koe-chat-diff")?.getAttribute("data-new-file")).toBe("false");
  });
});
