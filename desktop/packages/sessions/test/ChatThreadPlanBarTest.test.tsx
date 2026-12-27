/*
 * The agent's plan bar: fixed at the chat's foot, so between the chat and the
 * project bar, above the session's chat bar, while the turn works, also while a permission waits; never over the
 * agent's terminal. Its line (ListChecks, «Plan», the app's progress track, «N de M», the step in course, a chevron),
 * its steps unfolded (done green check, in course the spinner, pending an empty circle, «Prioridad alta»), a revision
 * changing it in place and the end of the turn taking it away. Over the app's window and its fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { slot } from "@koe/shell";
import { refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, page } from "@koe/testing";
import { createTexts } from "@koe/texts";
import type { ChatItem, ChatPlanEntry, Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_WEB, S_WEB, all, feature, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { sessionsFeature } from "../src/index";

afterEach(cleanup);

const es = createTexts("es").t;
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const START = Date.UTC(2026, 11, 15, 9, 33);

const user = (id: string, ts: number): ChatItem => KoeWire.userItem(id, ts, "Añade la paginación", { sessionId: S_WEB });
function plan(id: string, rev: number, ts: number, entries: ChatPlanEntry[]): ChatItem {
  return { ...KoeWire.item(id, rev, ts, "plan", { sessionId: S_WEB }), plan: { entries } };
}
const PLAN: ChatPlanEntry[] = [
  { content: "Leer la consulta", status: "completed" },
  { content: "Paginar la consulta de pedidos", status: "in_progress", priority: "high" },
  { content: "Probar", status: "pending" },
];
function web(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes };
}

async function emit(m: Mounted, ...frames: Parameters<Mounted["engines"]["own"]["link"]["current"]["emit"]>[0][]): Promise<void> {
  act(() => {
    for (const frame of frames) m.engines.own.link.current.emit(frame);
  });
  await m.settle();
}

/** A stand-in for the project package's agent terminal, so the Agent tab can show it. */
const terminalFeature = feature("agent-terminal-test", {
  slots: [slot("session.agentTerminal", { id: "terminal", order: 0, render: () => <div data-test="agent-terminal" /> })],
});

/** The window with web main's chat open on `items`, its session working. */
async function chatWith(items: ChatItem[], features = [sessionsFeature]): Promise<Mounted> {
  const m = await mount({ features, engines: await twoEngines() });
  m.engines.own.host.history = (sessionId) => (sessionId === S_WEB ? page(items) : page([]));
  act(() => m.app.navigation.select(WEB));
  await m.settle();
  await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
  return m;
}

const chatOf = (m: Mounted): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(WEB)}"]`);
const barsOf = (m: Mounted): HTMLElement[] => all(m.container, ".koe-thread-plan-bar");

describe("ChatThreadPlanBarTest", () => {
  it("while the turn works, the plan is a bar at the chat's foot, after its list, over the waiting line: ListChecks, «Plan», the progress, «1 de 3», the step in course and a chevron", async () => {
    const m = await chatWith([user("u1", START), plan("plan-1", 1, START + 1_000, PLAN)]);
    const chat = chatOf(m);
    const bar = one(chat, ".koe-thread-plan-bar");
    expect(bar.dataset.plan).toBe("plan-1");
    // A child of the chat after its list: under the chat, and so above the project bar and the session's chat bar.
    expect(bar.parentElement).toBe(chat);
    expect([...chat.children].indexOf(bar)).toBeGreaterThan([...chat.children].indexOf(one(chat, ".koe-chat-list")));
    // Not a row of the thread.
    expect(one(chat, ".koe-chat-list").querySelector(".koe-thread-plan-bar")).toBeNull();

    const line = one(bar, ".koe-thread-plan-line");
    expect(line.getAttribute("aria-expanded")).toBe("false");
    expect(one(line, ".koe-thread-plan-icon").getAttribute("data-icon")).toBe("checklist");
    expect(textsOf(line, ".koe-thread-plan-title")).toEqual([es("thread_plan_title")]);
    const progress = one(line, '[role="progressbar"]');
    expect([progress.getAttribute("aria-valuenow"), progress.getAttribute("aria-valuemax")]).toEqual(["1", "3"]);
    expect(textsOf(line, '[data-field="progress"]')).toEqual([es("thread_plan_progress", 1, 3)]);
    expect(textsOf(line, '[data-field="current"]')).toEqual(["Paginar la consulta de pedidos"]);
    expect(one(line, ".koe-thread-plan-chevron").getAttribute("data-icon")).toBe("chevron.up");
    expect(all(bar, ".koe-thread-plan-entry")).toEqual([]);

    // Unfolded: every step above the line, by its state, and «Prioridad alta».
    fireEvent.click(line);
    expect(line.getAttribute("aria-expanded")).toBe("true");
    const entries = all(bar, ".koe-thread-plan-entry");
    expect(entries.map((entry) => [entry.dataset.state, entry.querySelector(".koe-thread-plan-text")?.textContent])).toEqual([
      ["done", "Leer la consulta"],
      ["inProgress", "Paginar la consulta de pedidos"],
      ["pending", "Probar"],
    ]);
    const marks = entries.map((entry) => one(entry, ".koe-thread-plan-mark"));
    expect(marks.map((mark) => mark.getAttribute("aria-label"))).toEqual([es("tool_succeeded"), es("tool_running"), es("pending")]);
    expect(marks[0]?.querySelector("svg")?.getAttribute("data-icon")).toBe("circle.badge.checkmark");
    expect(marks[1]?.querySelector(".koe-ui-spinner")).not.toBeNull();
    expect(marks[2]?.querySelector("svg")?.getAttribute("data-icon")).toBe("circle");
    expect(entries.map((entry) => entry.querySelector(".koe-thread-plan-priority")?.textContent ?? null)).toEqual([null, es("thread_plan_high_priority"), null]);
    expect(one(bar, ".koe-thread-plan-list").compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    fireEvent.click(line);
    expect(all(bar, ".koe-thread-plan-entry")).toEqual([]);
  });

  it("a new revision changes the bar in place; it stays while a permission waits, and goes when the turn ends", async () => {
    const m = await chatWith([user("u1", START), plan("plan-1", 1, START + 1_000, PLAN)]);
    fireEvent.click(one(chatOf(m), ".koe-thread-plan-line"));
    const bar = one(chatOf(m), ".koe-thread-plan-bar");

    const next: ChatPlanEntry[] = [PLAN[0]!, { ...PLAN[1]!, status: "completed" }, { ...PLAN[2]!, status: "in_progress" }];
    await emit(m, KoeWire.chat(plan("plan-1", 2, START + 1_000, next)));
    expect(barsOf(m)).toEqual([bar]);
    expect(textsOf(bar, '[data-field="progress"]')).toEqual([es("thread_plan_progress", 2, 3)]);
    expect(textsOf(bar, '[data-field="current"]')).toEqual(["Probar"]);
    // Still open, the same steps in their new states.
    expect(all(bar, ".koe-thread-plan-entry").map((entry) => entry.dataset.state)).toEqual(["done", "done", "inProgress"]);

    // The agent waits on a permission: the session does not process, but the turn goes on and the bar stays.
    await emit(m, KoeWire.upsert(web(3, { activity: "waiting_permission", pendingPermission: KoeWireFixtures.permission("Bash", "x1", "npm test", true) })));
    expect(one(chatOf(m), ".koe-thread-permission")).toBeDefined();
    expect(barsOf(m)).toHaveLength(1);
    expect(textsOf(one(chatOf(m), ".koe-thread-plan-bar"), '[data-field="progress"]')).toEqual([es("thread_plan_progress", 2, 3)]);

    // The turn ends: the bar goes.
    await emit(m, KoeWire.upsert(web(4, { activity: "idle" })));
    expect(barsOf(m)).toEqual([]);
  });

  it("a turn without a plan, or a plan of an earlier turn, has no bar", async () => {
    const m = await chatWith([user("u1", START), plan("plan-1", 1, START + 1_000, PLAN), user("u2", START + 60_000)]);
    expect(barsOf(m)).toEqual([]);
  });

  it("never over the agent's terminal: the bar is the chat's, and comes back with it", async () => {
    const m = await chatWith([user("u1", START), plan("plan-1", 1, START + 1_000, PLAN)], [sessionsFeature, terminalFeature]);
    act(() => m.app.dispatcher.chooseAgentTerminal(WEB, false));
    await m.settle();
    expect(one(m.container, ".koe-agent-tab").dataset.shows).toBe("chat");
    expect(barsOf(m)).toHaveLength(1);

    act(() => m.app.dispatcher.chooseAgentTerminal(WEB, true));
    await m.settle();
    expect(one(m.container, ".koe-agent-tab").dataset.shows).toBe("terminal");
    expect(all(m.container, '[data-test="agent-terminal"]')).toHaveLength(1);
    expect(barsOf(m)).toEqual([]);

    act(() => m.app.dispatcher.chooseAgentTerminal(WEB, false));
    await m.settle();
    expect(barsOf(m)).toHaveLength(1);
  });
});
