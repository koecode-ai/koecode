/*
 * The work thread's items as entries of their own: a thought and a plan are never the generic
 * `unknown` row, and a newer revision of the plan replaces it in its place, live and in the history alike.
 */
import type { ChatItem } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ChatEntry, SessionChat } from "../src/index";

const S = "0b6f3c6e-6a43-4d8e-9a43-3f1d2c7a9e01";

function item(id: string, rev: number, fields: Partial<ChatItem> & Pick<ChatItem, "kind">): ChatItem {
  return { id, sessionId: S, rev, ts: 1_000 + rev, ...fields };
}

describe("ChatEntryThreadTest", () => {
  it("a thought is a thought entry, with its text and its duration once closed", () => {
    expect(ChatEntry.from(item("t1", 1, { kind: "thought", thought: { text: "Primero miro la consulta." } }))).toMatchObject({
      kind: "thought",
      id: "t1",
      thought: { text: "Primero miro la consulta." },
    });
    expect(ChatEntry.from(item("t1", 2, { kind: "thought", thought: { text: "", durationMs: 6000 } }))).toMatchObject({
      kind: "thought",
      thought: { text: "", durationMs: 6000 },
    });
  });

  it("a plan is a plan entry with its entries whole, and a status or priority this app does not know is kept", () => {
    const entry = ChatEntry.from(
      item("plan-1", 1, {
        kind: "plan",
        plan: {
          entries: [
            { content: "Paginar", status: "in_progress", priority: "high" },
            { content: "Probar", status: "blocked" as never, priority: "urgent" as never },
          ],
        },
      }),
    );
    expect(entry?.kind).toBe("plan");
    expect(entry?.kind === "plan" && entry.plan.entries.map((e) => [e.status, e.priority])).toEqual([
      ["in_progress", "high"],
      ["blocked", "urgent"],
    ]);
  });

  it("a thought or a plan without its payload is no entry, and an unknown kind stays unknown", () => {
    expect(ChatEntry.from(item("t", 1, { kind: "thought" }))).toBeNull();
    expect(ChatEntry.from(item("p", 1, { kind: "plan" }))).toBeNull();
    expect(ChatEntry.from(item("x", 1, { kind: "sketch" as never }))).toMatchObject({ kind: "unknown", itemKind: "sketch" });
  });

  it("the plan's next revision replaces it in its place", () => {
    const first = ChatEntry.from(item("plan-1", 1, { kind: "plan", plan: { entries: [{ content: "A", status: "pending" }] } }))!;
    const next = ChatEntry.from({ ...item("plan-1", 2, { kind: "plan", plan: { entries: [{ content: "A", status: "completed" }] } }), ts: first.ts })!;
    const chat = SessionChat.EMPTY.upsert(first).upsert(next);
    expect(chat.entries).toHaveLength(1);
    expect(chat.entries[0]?.kind === "plan" && chat.entries[0].plan.entries[0]?.status).toBe("completed");
  });
});
