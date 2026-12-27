/*
 * Android's `state/StateFixturesTest.kt`: every fixture of `protocol/schema/koewire/fixtures` that touches the
 * state reduces without error. The task fixtures go through a test's own kind of held list (the registry
 * of held lists); the real task list and its areas are `@koe/organization`'s.
 */
import { KoeWire } from "@koe/testing";
import { fixtureFrame, fixtureNames, fixtureResult } from "@koe/testing/fixtures";
import { RpcMethods, type Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ChatEntry, EngineState, attention, lastMessage, messageText, phase, sessionQueues } from "../src/index";
import { TEST_TASKS, type TaskScopeRef } from "./support";

/** The engine as `session.list` and `project.list` leave it, before the events. */
function loaded(): EngineState {
  return new EngineState("engine-1")
    .withSessionList(fixtureResult(RpcMethods.SessionList), 0)
    .withProjectList(fixtureResult(RpcMethods.ProjectList), 0);
}

function stateFixtures(): string[] {
  return fixtureNames().filter((name) => {
    const type = name.split("@")[0] as string;
    return type.startsWith("session.") || type.startsWith("project.") || type === "chat.upsert";
  });
}

describe("StateFixturesTest", () => {
  it("theListsLoad", () => {
    const state = loaded();
    expect(state.sessions.size).toBe(2);
    expect(state.sessionsLoaded).toBe(true);
    expect(state.projects.size).toBeGreaterThan(0);
    const session = state.sessions.get(KoeWire.S1) as Session;
    expect(session.rev).toBe(42);
    expect(phase(session)).toBe("needs_permission");
    expect(attention(session)).toBe("permission");
  });

  it("everyStateEventFixtureReduces", () => {
    const names = stateFixtures();
    expect(names.length, `found ${names.length} state fixtures: ${names}`).toBeGreaterThanOrEqual(20);
    for (const name of names) {
      const frame = fixtureFrame(name);
      const before = loaded();
      const after = before.reduce(frame);
      const message = frame.message;
      switch (message.type) {
        case "session.upsert": {
          const held = before.sessions.get(message.session.id);
          const expected = held === undefined || message.session.rev > held.rev ? message.session : held;
          expect(after.sessions.get(message.session.id), name).toEqual(expected);
          break;
        }
        case "session.removed":
          expect(after.sessions.has(message.sessionId), name).toBe(false);
          break;
        case "session.patch": {
          const held = before.sessions.get(message.sessionId);
          if (held !== undefined && message.rev === held.rev + 1) {
            expect(after.sessions.get(message.sessionId)?.rev, name).toBe(message.rev);
          } else {
            // Not the next revision of the copy held: the list is reloaded instead.
            expect(after.needsSessionList || (held !== undefined && message.rev <= held.rev), name).toBe(true);
          }
          break;
        }
        case "project.upsert":
          expect(after.projects.get(message.project.id)?.rev, name).toBe(message.project.rev);
          break;
        case "project.removed":
          expect(after.projects.has(message.projectId), name).toBe(false);
          break;
        case "chat.upsert": {
          const entry = after.chat(message.item.sessionId).get(message.item.id);
          expect(entry, name).toBeDefined();
          expect(entry?.rev, name).toBe(message.item.rev);
          break;
        }
        case "session.turn_ended":
          // A signal for the alerts and the voice, not state: the sessions stay as they were.
          expect(after.sessions, name).toEqual(before.sessions);
          expect(after.needsSessionList, name).toBe(before.needsSessionList);
          break;
        case "session.queue_changed": {
          // The queue of a chat on screen (a held list): replaced by the event, whole.
          const queued = before.withHeldList(sessionQueues, message.sessionId, fixtureResult(RpcMethods.SessionQueue), 0).reduce(frame);
          expect(queued.heldList(sessionQueues, message.sessionId)?.entries, name).toEqual(message.entries);
          // A queue nobody holds is not kept.
          expect(after.heldList(sessionQueues, message.sessionId), name).toBeUndefined();
          break;
        }
        default:
          throw new Error(`${name}: not a state event`);
      }
    }
  });

  it("thePatchFixturesApplyInTheirOrder", () => {
    // session.upsert (rev 42) → patch 43 → patch@unset 44 → patch@question 45.
    const state = loaded().reduceAll(["session.upsert", "session.patch", "session.patch@unset", "session.patch@question"].map(fixtureFrame));
    const session = state.sessions.get(KoeWire.S1) as Session;
    expect(state.needsSessionList).toBe(false);
    expect(session.rev).toBe(45);
    expect(phase(session)).toBe("has_question");
    expect(session.currentTool).toBeUndefined();
    expect(session.awaitingReplySince).toBeUndefined();
    expect(session.pendingPermission?.question?.questions.map((item) => item.question)).toEqual(["¿Qué base de datos?"]);
  });

  it("theHistoryFixtureLoadsAsTheNewestPage", () => {
    const page = fixtureResult(RpcMethods.ChatHistory);
    const chat = loaded().withHistory(KoeWire.S1, "newest", page).chat(KoeWire.S1);
    expect(chat.loaded).toBe(true);
    expect(chat.hasMoreBefore).toBe(true);
    expect(chat.backCursor).toBe("c:0037");
    expect(chat.entries.map((entry) => entry.id)).toEqual(["st-0001", "toolu_01SUB", "toolu_01EDIT", "a-0001", "pm-1"]);
    expect(chat.get("toolu_01SUB")?.kind).toBe("subagent");
    expect(messageText(lastMessage(chat))).toBe("¿Puedes revisar el esquema?");
  });

  it("theTaskFixturesApplyToTheFixtureList", () => {
    // task.list (seq 210: two tasks) → upsert 211 (a third) → upsert@session 212 (another scope, not
    // held) → removed 213 (the first two) → reordered 214: the third task alone.
    const scope: TaskScopeRef = { scope: "project", scopeId: KoeWire.P1 };
    const held = new EngineState("engine-1").withHeldList(TEST_TASKS, scope, fixtureResult(RpcMethods.TaskList), 210);
    const names = fixtureNames().filter((name) => name.startsWith("task."));
    const frames = names.map(fixtureFrame).sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
    expect(frames.length, `found ${names}`).toBeGreaterThanOrEqual(4);
    const state = held.reduceAll(frames);
    const upsert = fixtureFrame("task.upsert").message;
    if (upsert.type !== "task.upsert") throw new Error("task.upsert is not one");
    expect(state.heldList(TEST_TASKS, scope)?.tasks).toEqual([upsert.task]);
    // Only the loaded scope is held.
    expect(state.heldLists.map((entry) => entry.key)).toEqual([scope]);
  });

  it("everyChatFixtureBecomesAnEntry", () => {
    for (const name of stateFixtures().filter((fixture) => fixture.startsWith("chat.upsert"))) {
      const message = fixtureFrame(name).message;
      if (message.type !== "chat.upsert") throw new Error(`${name} is not a chat.upsert`);
      expect(ChatEntry.from(message.item), name).not.toBeNull();
    }
  });
});
