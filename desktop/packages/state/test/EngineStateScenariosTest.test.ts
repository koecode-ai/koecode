/* Android's `state/EngineStateScenariosTest.kt`: chained scenarios through the reducers. */
import { KoeWire, KoeWireFixtures, page } from "@koe/testing";
import { type ChatHistoryResult, type ChatItemKind, type Frame, type PendingPermission, type Question, type Session, Unknown, frameOf } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import {
  EngineState,
  type PermissionEntry,
  SessionOrder,
  type StatusEntry,
  type ToolEntry,
  type UserEntry,
  attention,
  isProcessing,
  lastMessage,
  messageText,
  phase,
} from "../src/index";

function loaded(...sessions: Session[]): EngineState {
  return new EngineState("engine-1")
    .withSessionList({ sessions: sessions.length === 0 ? [KoeWire.session()] : sessions }, 10)
    .withProjectList({ projects: [KoeWire.project()] }, 10);
}

function s1(state: EngineState): Session {
  const session = state.sessions.get(KoeWire.S1);
  if (session === undefined) throw new Error("no S1");
  return session;
}

const ids = (items: readonly { readonly id: string }[]): string[] => items.map((item) => item.id);

describe("EngineStateScenariosTest", () => {
  it("aFullTurnWithToolsAndAnAnswer", () => {
    const state = loaded().reduceAll([
      KoeWire.chat(KoeWire.userItem("m-1", 100, "Ejecuta los tests")),
      KoeWire.patch(2, { activity: "working", turnOrigin: "user" }),
      KoeWire.chat(KoeWire.userItem("m-1", 100, "Ejecuta los tests", { delivery: "delivered", rev: 2 })),
      KoeWire.patch(3, { currentTool: "Bash" }),
      KoeWire.chat(KoeWire.toolItem("toolu_1", 200, "running", 1)),
    ]);
    expect(isProcessing(s1(state))).toBe(true);
    expect(phase(s1(state))).toBe("working");
    expect((state.chat(KoeWire.S1).get("toolu_1") as ToolEntry).tool.state).toBe("running");

    const done = state.reduceAll([
      KoeWire.chat(KoeWire.toolItem("toolu_1", 200, "succeeded", 2, { primaryInfo: "go test", resultInfo: "ok" })),
      KoeWire.chat(KoeWire.assistantItem("a-1", 300, "Todos los tests **pasan**.")),
      KoeWire.patch(4, { activity: "idle", awaitingReplySince: 300 }, { unset: ["current_tool", "turn_origin"] }),
    ]);
    const chat = done.chat(KoeWire.S1);
    expect(ids(chat.entries)).toEqual(["m-1", "toolu_1", "a-1"]);
    expect((chat.get("m-1") as UserEntry).delivery).toBe("delivered");
    const tool = (chat.get("toolu_1") as ToolEntry).tool;
    expect(tool.state).toBe("succeeded");
    expect(tool.detail?.resultInfo).toBe("ok");
    expect(messageText(lastMessage(chat))).toBe("Todos los tests **pasan**.");
    expect(isProcessing(s1(done))).toBe(false);
    expect(s1(done).currentTool).toBeUndefined();
    expect(s1(done).turnOrigin).toBeUndefined();
    expect(phase(s1(done))).toBe("awaiting_reply");
    expect(attention(s1(done))).toBe("reply");

    // Read («dismiss»): awaiting_reply_since goes away.
    const read = done.reduce(KoeWire.patch(5, {}, { unset: ["awaiting_reply_since"] }));
    expect(phase(s1(read))).toBe("idle");
  });

  it("aPermissionAskedAndAnswered", () => {
    const asked = loaded(KoeWire.session({ activity: "working" })).reduceAll([
      KoeWire.patch(2, { activity: "waiting_permission", pendingPermission: KoeWire.permission() }),
      KoeWire.chat(KoeWire.permissionItem("toolu_01ABC", 100, 1)),
    ]);
    expect(phase(s1(asked))).toBe("needs_permission");
    expect(attention(s1(asked))).toBe("permission");
    expect(s1(asked).pendingPermission?.requestId).toBe("request-toolu_01ABC");

    const answered = asked.reduceAll([
      KoeWire.patch(3, { activity: "working" }, { unset: ["pending_permission"] }),
      KoeWire.chat(KoeWire.permissionItem("toolu_01ABC", 100, 2, "allowed_always")),
    ]);
    expect(attention(s1(answered))).toBeNull();
    expect(phase(s1(answered))).toBe("working");
    const entry = answered.chat(KoeWire.S1).get("perm-toolu_01ABC") as PermissionEntry;
    expect(entry.permission.outcome).toBe("allowed_always");
    expect(answered.chat(KoeWire.S1).entries.length).toBe(1);
  });

  it("aQuestionAnswered", () => {
    const question: Question = {
      questions: [
        { question: "¿Qué base de datos?", options: [{ label: "Postgres" }, { label: "SQLite" }] },
        { question: "¿Con migraciones?", options: [{ label: "Sí" }, { label: "No" }] },
      ],
      currentIndex: 0,
      answers: [],
    };
    const pending: PendingPermission = {
      ...KoeWire.permission("toolu_ASK"),
      tool: "AskUserQuestion",
      message: KoeWireFixtures.permissionMessage(""),
      allowAlways: false,
      question,
    };
    const asked = loaded(KoeWire.session({ activity: "working" })).reduce(KoeWire.patch(2, { activity: "waiting_permission", pendingPermission: pending }));
    expect(phase(s1(asked))).toBe("has_question");
    expect(attention(s1(asked))).toBe("question");

    // The first answer moves to the second question; the last one ends the prompt.
    const next = asked.reduce(KoeWire.patch(3, { pendingPermission: { ...pending, question: { ...question, currentIndex: 1, answers: [0] } } }));
    expect(s1(next).pendingPermission?.question?.currentIndex).toBe(1);
    expect(phase(s1(next))).toBe("has_question");

    const answered = next.reduce(KoeWire.patch(4, { activity: "working" }, { unset: ["pending_permission"] }));
    expect(attention(s1(answered))).toBeNull();
    expect(phase(s1(answered))).toBe("working");
  });

  it("aCancellation", () => {
    const cancelled = loaded(KoeWire.session({ activity: "working" })).reduceAll([
      KoeWire.chat(KoeWire.toolItem("toolu_1", 100, "running", 1)),
      KoeWire.chat(KoeWire.toolItem("toolu_1", 100, "failed", 2)),
      KoeWire.chat(KoeWire.statusItem("st-1", 200, "cancelled")),
      KoeWire.patch(2, { activity: "idle" }),
    ]);
    expect(phase(s1(cancelled))).toBe("idle");
    const last = cancelled.chat(KoeWire.S1).entries.at(-1);
    expect(last?.kind).toBe("status");
    expect((last as StatusEntry).status.code).toBe("cancelled");
  });

  it("oneSessionEndsAnotherClosesAndAThirdIsDeleted", () => {
    const s2 = KoeWire.session({ id: KoeWire.S2, name: "web", sortOrder: 1 });
    const s3 = KoeWire.session({ id: "3a1d2c4b-0000-4000-8000-000000000003", name: "old", sortOrder: 2 });
    const state = loaded(KoeWire.session(), s2, s3).reduceAll([
      KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Adiós")),
      KoeWire.chat(KoeWire.item("a-9", 1, 100, "assistant", { sessionId: s3.id, assistant: { text: "x" } })),
      // The agent of S1 exits by itself.
      KoeWire.chat(KoeWire.statusItem("st-1", 200, "session_ended")),
      KoeWire.patch(2, { status: "stopped", activity: "idle" }),
      // S2 is closed by the user (`session.close`): it stays, stopped.
      KoeWire.patch(2, { status: "stopped" }, { sessionId: KoeWire.S2 }),
      // S3 is deleted (`session.delete`).
      KoeWire.removed(s3.id),
    ]);
    expect(phase(s1(state))).toBe("stopped");
    expect((state.chat(KoeWire.S1).entries.at(-1) as StatusEntry).status.code).toBe("session_ended");
    expect(phase(state.sessions.get(KoeWire.S2) as Session)).toBe("stopped");
    expect(state.sessions.has(s3.id)).toBe(false);
    expect(state.chats.has(s3.id)).toBe(false);
    expect(ids(SessionOrder.of(state).all)).toEqual([KoeWire.S1, KoeWire.S2]);
  });

  it("aPatchThatSkipsARevisionAsksForTheList", () => {
    const state = loaded();
    const skipped = state.reduce(KoeWire.patch(3, { activity: "working" }));
    expect(skipped.needsSessionList).toBe(true);
    expect(s1(skipped)).toEqual(s1(state));

    // The reload clears it.
    const reloaded = skipped.withSessionList({ sessions: [KoeWire.session({ rev: 3, activity: "working" })] }, 20);
    expect(reloaded.needsSessionList).toBe(false);
    expect(phase(s1(reloaded))).toBe("working");

    // A stale patch (rev already held) is ignored without a reload.
    const stale = state.reduce(KoeWire.patch(1, { activity: "working" }));
    expect(stale).toBe(state);

    // A patch of a session the state does not know asks for the list too.
    expect(state.reduce(KoeWire.patch(2, {}, { sessionId: KoeWire.S2 })).needsSessionList).toBe(true);
  });

  it("eventsAlreadyInTheListAreIgnored", () => {
    const state = loaded();
    const old = frameOf({ type: "session.removed", sessionId: KoeWire.S1 }, 10);
    expect(state.reduce(old)).toBe(state);
    const newer = frameOf({ type: "session.removed", sessionId: KoeWire.S1 }, 11);
    expect(state.reduce(newer).sessions.size).toBe(0);
  });

  it("aPageOfHistoryBackAndAGapFilledForward", () => {
    const pageOf = (items: readonly (readonly [string, number])[], hasMore: boolean, cursor: string): ChatHistoryResult => ({
      items: items.map(([id, ts]) => KoeWire.assistantItem(id, ts, id)),
      hasMore,
      cursor,
    });
    // A live item arrives before the history.
    const live = loaded().reduce(KoeWire.chat(KoeWire.assistantItem("a-5", 500, "a-5")));
    const newest = live.withHistory(KoeWire.S1, "newest", pageOf([["a-3", 300], ["a-4", 400]], true, "c:3"));
    let chat = newest.chat(KoeWire.S1);
    expect(chat.loaded).toBe(true);
    expect(ids(chat.entries)).toEqual(["a-3", "a-4", "a-5"]);
    expect(chat.backCursor).toBe("c:3");

    const older = newest.withHistory(KoeWire.S1, "before", pageOf([["a-1", 100], ["a-2", 200]], false, "c:1"));
    chat = older.chat(KoeWire.S1);
    expect(ids(chat.entries)).toEqual(["a-1", "a-2", "a-3", "a-4", "a-5"]);
    expect(chat.hasMoreBefore).toBe(false);
    expect(chat.backCursor).toBe("c:1");

    // After a reconnection with a gap: what changed since, by the forward cursor.
    expect(chat.forwardCursor).toBe("c:3");
    const filled = older
      .withHistory(KoeWire.S1, "after", {
        items: [KoeWire.assistantItem("a-5", 500, "a-5 editado", { rev: 2 }), KoeWire.assistantItem("a-6", 600, "a-6")],
        hasMore: false,
        cursor: "c:6",
      })
      .chat(KoeWire.S1);
    expect(ids(filled.entries)).toEqual(["a-1", "a-2", "a-3", "a-4", "a-5", "a-6"]);
    expect(messageText(filled.get("a-5"))).toBe("a-5 editado");
    expect(filled.forwardCursor).toBe("c:6");
    expect(filled.hasMoreBefore).toBe(false);
  });

  it("aPageBackWrittenInTheSameMillisecondAsTheNewestStaysBeforeIt", () => {
    // A turn's 70 messages in two milliseconds, as the engine writes them; pages of 50.
    const items = Array.from({ length: 70 }, (_, i) => KoeWire.assistantItem(`a-${i + 1}`, i + 1 <= 47 ? 1_000 : 1_001, `Línea ${i + 1}`));
    const newest = loaded().withHistory(KoeWire.S1, "newest", page(items.slice(20, 70), { hasMore: true }));
    const older = newest.withHistory(KoeWire.S1, "before", page(items.slice(0, 20)));
    expect(ids(older.chat(KoeWire.S1).entries)).toEqual(ids(items));
    // Live items of the same millisecond still go after what is held.
    const live = older.reduce(KoeWire.chat(KoeWire.assistantItem("a-71", 1_001, "Línea 71")));
    expect(live.chat(KoeWire.S1).entries.at(-1)?.id).toBe("a-71");
  });

  it("aSessionUpsertReplacesTheSessionOnlyWithAHigherRev", () => {
    const held = loaded(KoeWire.session({ rev: 5, name: "koecode" }));
    // An older or the same revision, arriving late or twice, changes nothing.
    expect(held.reduce(KoeWire.upsert(KoeWire.session({ rev: 4, name: "antes" })))).toBe(held);
    expect(held.reduce(KoeWire.upsert(KoeWire.session({ rev: 5, name: "igual" })))).toBe(held);
    // A newer one replaces it.
    const newer = held.reduce(KoeWire.upsert(KoeWire.session({ rev: 6, name: "después" })));
    expect(newer.sessions.get(KoeWire.S1)?.name).toBe("después");
    expect(newer.sessions.get(KoeWire.S1)?.rev).toBe(6);
  });

  it("aChatUpsertReplacesItsItemOnlyWithAHigherRev", () => {
    const first = loaded().reduce(KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Hola")));
    const second = first.reduce(KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Hola, mundo", { rev: 2 })));
    expect(messageText(second.chat(KoeWire.S1).get("a-1"))).toBe("Hola, mundo");
    expect(second.chat(KoeWire.S1).entries.length).toBe(1);
    // An older revision arriving late changes nothing.
    expect(second.reduce(KoeWire.chat(KoeWire.assistantItem("a-1", 100, "Hola"))).chat(KoeWire.S1)).toBe(second.chat(KoeWire.S1));
  });

  it("aLocalPromptTravelsUntilTheHostHasIt", () => {
    const prompt: UserEntry = { kind: "user", id: "m-1", sessionId: KoeWire.S1, rev: 0, ts: 100, text: "Hola", voice: false, delivery: "sending", deviceName: undefined };
    const delivery = (state: EngineState): string => (state.chat(KoeWire.S1).get("m-1") as UserEntry).delivery;
    const sending = loaded().withLocalPrompt(prompt);
    expect(delivery(sending)).toBe("sending");
    const failed = sending.withDelivery(KoeWire.S1, "m-1", "failed");
    expect(delivery(failed)).toBe("failed");

    // The host's item (id = message_id) replaces it, and the outbox can no longer move it back.
    const hosted = sending.reduce(KoeWire.chat(KoeWire.userItem("m-1", 101, "Hola")));
    expect(delivery(hosted)).toBe("received");
    const delivered = hosted.reduce(KoeWire.chat(KoeWire.userItem("m-1", 101, "Hola", { delivery: "delivered", rev: 2 })));
    const late = delivered.withDelivery(KoeWire.S1, "m-1", "received");
    expect(delivery(late)).toBe("delivered");
    expect(late.chat(KoeWire.S1).entries.length).toBe(1);
  });

  // A prompt cancelled before the agent saw it stays in the chat with its delivery.
  it("aDiscardedPromptStaysInTheChat", () => {
    const state = loaded();
    const sent = state.reduce(KoeWire.chat(KoeWire.userItem("m-1", 100, "Hola", { delivery: "received", rev: 1 })));
    const discarded = sent.reduce(KoeWire.chat(KoeWire.userItem("m-1", 100, "Hola", { delivery: "discarded", rev: 2 })));
    const entry = discarded.chat(KoeWire.S1).get("m-1");
    expect(entry).toMatchObject({ kind: "user", text: "Hola", delivery: "discarded" });
    expect(discarded.chat(KoeWire.S1).entries.length).toBe(1);
  });

  // Unlike Android, an item of an unknown kind is kept as a generic entry (painted
  // generically, never dropped); the rest is still ignored.
  it("unknownKindsAndFramesAreIgnored", () => {
    const state = loaded();
    const unknownKind = KoeWire.item("x-1", 1, 100, "hologram" as ChatItemKind);
    expect(state.reduce(KoeWire.chat(unknownKind)).chat(KoeWire.S1).get("x-1")).toMatchObject({ kind: "unknown", itemKind: "hologram" });
    // A known kind without its payload.
    expect(state.reduce(KoeWire.chat(KoeWire.item("x-2", 1, 100, "tool")))).toBe(state);
    // An unknown frame type.
    const unknownFrame: Frame = { message: { type: Unknown, rawType: "session.teleported", fields: new Map() }, seq: 99 };
    expect(state.reduce(unknownFrame)).toBe(state);
    // Unknown names in unset.
    const patched = state.reduce(KoeWire.patch(2, {}, { unset: ["aura"] }));
    expect(s1(patched).rev).toBe(2);
  });
});
