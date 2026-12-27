/*
 * The common table of the chat's work thread (../assets/chat-thread/cases.json, read where it is, never copied)
 * against the desktop's rule (src/chat/chatThread.ts). Each case's items are KoeWire `ChatItem`s as `chat.history`
 * gives them: they are read with the client's codec and turned into entries by `ChatEntry.from`, the one conversion
 * of the live chat (`chat.upsert`) and of the history. The Apple apps' test reads the same table, so the apps cannot
 * drift apart on what the thread shows.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { ChatEntry } from "@koe/state";
import { ChatItem, jsonRead } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type ThreadBlock, type ThreadStep, threadBlocks } from "../src/chat/chatThread";

const TABLE = resolve(import.meta.dirname, "../../../..", "assets/chat-thread/cases.json");

/** How many cases the table has, the same as the other apps' tests: removing one fails here, and adding one is a change every app's test takes in the same commit. */
const CASES = 28;

const SESSION_ID = "0b6f3c6e-6a43-4d8e-9a43-3f1d2c7a9e01";

interface Case {
  readonly name: string;
  readonly working: boolean;
  readonly items: readonly Record<string, unknown>[];
  readonly blocks: readonly Record<string, unknown>[];
}

const table = JSON.parse(readFileSync(TABLE, "utf8")) as { version: number; cases: Case[] };

/** The case's items as this app's entries: `session_id` and `rev` filled in, as the README says a reader does. */
function entriesOf(items: readonly Record<string, unknown>[]): ChatEntry[] {
  return items.map((item) => {
    const decoded = ChatItem.fromValue(jsonRead(JSON.stringify({ session_id: SESSION_ID, rev: 1, ...item })));
    const entry = ChatEntry.from(decoded);
    if (entry === null) throw new Error(`item ${String(item.id)} has no payload`);
    return entry;
  });
}

/** A step as the table writes it. */
function stepJSON(step: ThreadStep): Record<string, unknown> {
  switch (step.step) {
    case "group":
      return { step: "group", items: step.calls.map((call) => call.id), reads: step.reads, searches: step.searches };
    case "tool":
      return { step: "tool", item: step.call.id, open: step.open, ...(step.permission === null ? {} : { permission: step.permission.id }) };
    case "permission":
      return { step: "permission", item: step.entry.id };
  }
}

/** A block as the table writes it. */
function blockJSON(block: ThreadBlock): Record<string, unknown> {
  switch (block.block) {
    case "user":
    case "text":
    case "row":
      return { block: block.block, item: block.entry.id };
    case "permission":
      return { block: "permission", item: block.entry.id, ...(block.call === null ? {} : { tool: block.call.id }) };
    case "steps":
      return { block: "steps", steps: block.steps.map(stepJSON) };
    case "meta":
      return { block: "meta", start: block.meta.start, end: block.meta.end, steps: block.meta.steps, working: block.meta.working, thinking: block.meta.thinking };
  }
}

describe("the chat's work thread against the common table", () => {
  it("has every case", () => {
    expect(table.version).toBe(1);
    expect(table.cases).toHaveLength(CASES);
  });

  it.each(table.cases.map((c) => [c.name, c] as const))("%s", (_name, c) => {
    const blocks = threadBlocks(entriesOf(c.items), c.working);
    expect(blocks.map(blockJSON)).toEqual(c.blocks);
    // Every block and every step is one thing the views key on.
    const ids = blocks.flatMap((block) => [block.id, ...(block.block === "steps" ? block.steps.map((step) => step.id) : [])]);
    expect(new Set(ids).size).toBe(ids.length);
  });
});

it("anchors a child on its launch while keeping its denial visible", () => {
  const entries = entriesOf([
    { id: "p", ts: 1, kind: "tool", tool: { tool_use_id: "p", name: "launch", state: "succeeded" } },
    { id: "a", ts: 2, kind: "subagent", subagent: { agent_id: "a", tool_use_id: "p", subagent_type: "unknown", tool_count: 2, running: false } },
    { id: "c", ts: 3, kind: "tool", tool: { tool_use_id: "c", name: "read", agent_id: "a", state: "running" } },
    { id: "d", ts: 4, kind: "tool", tool: { tool_use_id: "d", name: "read", agent_id: "a", state: "denied", denial_reason: "blocked" } },
  ]);
  const visible = threadBlocks(entries, false).filter((block) => block.block !== "meta");
  expect(visible.map((block) => block.id)).toEqual(["a", "d"]);
});
