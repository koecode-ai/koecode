/*
 * Translation of Android's `ChatModelTest.kt`, case by case and with its names.
 * Differences: the stopped sessions kept are named by `refKey`; a hunk's header is built from its
 * numbers (KoeWire's `DiffHunk` has no `header` in TypeScript); an engine's role is the desktop's `device` (`canCall`).
 */
import { ChatEntry, ClientState, type Delivery, SessionChat } from "@koe/state";
import { KoeWireFixtures } from "@koe/testing";
import { TEXT_TABLES } from "@koe/texts";
import { type Diff, KoeValue, type QuestionItem, type Session, type TurnOrigin } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ChatPageModel, ChatScope, ChatScreenModel, DeliveryMark, ToolText, chatPages } from "../src/chatModel";
import { P1, P2, engine, permission, project, question, session } from "./fixtures";

const state = (...engines: ReturnType<typeof engine>[]): ClientState => new ClientState(engines);
const ref = (engineId: string, sessionId: string) => ({ engineId, sessionId });

const twoQuestions = question({
  toolUseId: "toolu_q",
  items: [
    { question: "Which database?", header: "DB", options: [{ label: "Postgres" }, { label: "SQLite", description: "Local file" }] },
    { question: "Which port?", options: [{ label: "5432" }] },
  ] satisfies QuestionItem[],
  index: 1,
});

/** The page of `s`, alone in engine e1. */
function pageOf(s: Session): ChatPageModel {
  return ChatPageModel.of(state(engine("e1", { sessions: [s] })), ref("e1", s.id))!;
}

describe("ChatModelTest", () => {
  it("the pages are the open sessions of the opened one's engine in the Active list's order, plus the stopped ones kept", () => {
    const client = state(
      engine("e1", {
        projects: [project(P1, "KoeCode"), project(P2, "Web")],
        sessions: [
          session("loose", { projectId: null, sortOrder: 0 }),
          session("a", { projectId: P2, sortOrder: 1 }),
          session("z", { status: "stopped", sortOrder: 2 }),
          session("b", { status: "starting", sortOrder: 3 }),
        ],
      }),
      engine("e2", { sessions: [session("c")] }),
    );
    const refs = (...ids: string[]) => ids.map((id) => ref("e1", id));
    const a = ref("e1", "a");
    expect(chatPages(client, a, ChatScope.running, new Set()), "by project, then loose; not the other engine's").toEqual(refs("b", "a", "loose"));
    expect(chatPages(client, a, ChatScope.running, new Set(["e1/z"]))).toEqual(refs("z", "b", "a", "loose"));
    expect(chatPages(client, a, ChatScope.project(P2), new Set()), "the project open").toEqual(refs("a"));
    expect(chatPages(client, a, ChatScope.project(P1), new Set()), "a session of another project: every one").toEqual(refs("b", "a", "loose"));
  });

  it("a page has the session, its chat and what the user can do", () => {
    const chat = new SessionChat({
      entries: [{ kind: "assistant", id: "m1", sessionId: "s", rev: 1, ts: 10, text: "**hi**" }],
      loaded: true,
      hasMoreBefore: true,
    });
    const client = state(engine("e1", { name: "Mac", sessions: [session("s", { name: "koecode", activity: "working" })], chats: new Map([["s", chat]]) }));
    const page = ChatPageModel.of(client, ref("e1", "s"))!;
    expect(page.name).toBe("koecode");
    expect(page.engineName).toBe("Mac");
    expect(page.phase).toBe("working");
    expect(page.processing).toBe(true);
    expect(page.online).toBe(true);
    expect(page.loaded).toBe(true);
    expect(page.hasMoreBefore).toBe(true);
    expect(page.entries.map((entry) => entry.id)).toEqual(["m1"]);
    expect(page.canSend).toBe(true);
    expect(page.canCancel).toBe(true);
    expect(page.permission).toBeNull();
    expect(page.question).toBeNull();
  });

  it("a turn the engine opened is no «procesando» of the user's, and the stop button leaves it alone", () => {
    const page = (origin: TurnOrigin | undefined) => pageOf(session("s", { activity: "working", ...(origin === undefined ? {} : { turnOrigin: origin }) }));
    const background = page("background");
    expect(background.processing).toBe(true);
    expect(background.background).toBe(true);
    expect(background.canCancel).toBe(false);
    for (const origin of ["user", undefined] as const) {
      const user = page(origin);
      expect(user.processing).toBe(true);
      expect(user.background).toBe(false);
      expect(user.canCancel).toBe(true);
    }
  });

  it("the user's turn stays in course while it waits for a permission: the thread's last turn is open; the engine's own turn and an idle session leave it closed", () => {
    expect(pageOf(session("s", { activity: "working" })).inTurn).toBe(true);
    const waiting = pageOf(session("s", { activity: "waiting_permission", pending: permission({ tool: "Bash" }) }));
    expect(waiting.processing).toBe(false);
    expect(waiting.inTurn).toBe(true);
    expect(pageOf(session("s", { activity: "working", turnOrigin: "background" })).inTurn).toBe(false);
    expect(pageOf(session("s", { activity: "idle" })).inTurn).toBe(false);
  });

  it("an unknown session or engine has no page", () => {
    const client = state(engine("e1", { sessions: [session("s")] }));
    expect(ChatPageModel.of(client, ref("e1", "nope"))).toBeNull();
    expect(ChatPageModel.of(client, ref("e9", "s"))).toBeNull();
  });

  it("a pending permission gives the permission card, answerable while connected", () => {
    const s = session("s", { activity: "waiting_permission", pending: permission({ tool: "Bash" }) });
    const online = ChatPageModel.of(state(engine("e1", { sessions: [s] })), ref("e1", "s"))!;
    expect(online.permission).toEqual({
      requestId: "request-toolu_1",
      toolUseId: "toolu_1",
      tool: "Bash",
      message: KoeWireFixtures.permissionMessage("rm -rf build/"),
      allowAlways: true,
      canAnswer: true,
    });
    expect(online.question).toBeNull();
    expect(online.canCancel).toBe(false);

    const offline = ChatPageModel.of(state(engine("e1", { status: "reconnecting", sessions: [s] })), ref("e1", "s"))!;
    expect(offline.permission?.canAnswer).toBe(false);
    expect(offline.online).toBe(false);
    // Prompts queue while the engine is away.
    expect(offline.canSend).toBe(true);
  });

  it("a pending question gives the question card at its current question", () => {
    const s = session("s", { activity: "waiting_permission", pending: twoQuestions });
    const page = ChatPageModel.of(state(engine("e1", { sessions: [s] })), ref("e1", "s"))!;
    expect(page.permission).toBeNull();
    expect(page.question).not.toBeNull();
    const card = page.question!;
    expect(card.questionIndex).toBe(1);
    expect(card.count).toBe(2);
    expect(card.text).toBe("Which port?");
    expect(card.header).toBeNull();
    expect(card.options.map((option) => option.label)).toEqual(["5432"]);
    expect(card.canAnswer).toBe(true);
  });

  it("an AskUserQuestion whose question has not arrived gives a question card to answer on the host, not Allow or Deny", () => {
    const { question: _dropped, ...unknown } = twoQuestions;
    const s = session("s", { activity: "waiting_permission", pending: unknown });
    const page = ChatPageModel.of(state(engine("e1", { sessions: [s] })), ref("e1", "s"))!;
    expect(page.permission).toBeNull();
    const card = page.question!;
    expect(card.text).toBeNull();
    expect(card.options).toEqual([]);
    expect(card.canAnswer).toBe(false);
    expect(page.phase).toBe("has_question");
  });

  it("each question of a prompt is a prompt of its own: an answer to the first is never one to the second", () => {
    const first = ChatPageModel.of(state(engine("e1", { sessions: [session("s", { activity: "waiting_permission", pending: question({ items: twoQuestions.question!.questions, index: 0 }) })] })), ref("e1", "s"))!;
    const second = ChatPageModel.of(state(engine("e1", { sessions: [session("s", { activity: "waiting_permission", pending: twoQuestions })] })), ref("e1", "s"))!;
    expect(first.question?.questionIndex).toBe(0);
    expect(first.question?.promptId).not.toBe(second.question?.promptId);
  });

  it("a block of the session, only from `waiting_for`, with its reason and when it can be used again", () => {
    const of = (s: Session) => ChatPageModel.of(state(engine("e1", { sessions: [s] })), ref("e1", "s"))!;
    const blocked = (reason?: "startup_dialog" | "usage_limit" | "credentials", retryAt?: number): Session => ({
      ...session("s"),
      state: "waiting_for_user",
      waitingFor: { kind: "blocked", signal: "protocol", ...(reason === undefined ? {} : { reason }), ...(retryAt === undefined ? {} : { retryAt }) },
    });
    const stopped = { ...blocked("credentials"), status: "stopped" as const, provider: "acp" as const, agent: "grok" };
    expect(of(stopped).signIn?.id).toBe("grok");
    expect(of({ ...stopped, status: "running" }).signIn).toBeNull();
    expect(of(blocked("startup_dialog")).terminalPrompt).toEqual({ reason: "startup_dialog", retryAt: undefined });
    expect(of(blocked("usage_limit", 7_000)).terminalPrompt).toEqual({ reason: "usage_limit", retryAt: 7_000 });
    expect(of(blocked()).terminalPrompt).toEqual({ reason: null, retryAt: undefined });
    expect(of(blocked("startup_dialog")).permission).toBeNull();
    // Never from the activity, the folder's trust or a held message.
    expect(of(session("s", { status: "starting", activity: "waiting_folder_trust" })).terminalPrompt).toBeNull();
    expect(of(session("s", { activity: "waiting_dialog" })).terminalPrompt).toBeNull();
    expect(of(session("s", { holdingPeerMessage: true })).terminalPrompt).toBeNull();
    expect(of(session("s")).terminalPrompt).toBeNull();
  });

  it("the screen waits while the session on screen is not known", () => {
    const screen = new ChatScreenModel([], ref("e1", "s"));
    expect(screen.waiting).toBe(true);
    expect(screen.currentIndex).toBe(-1);
  });

  // --- Tool summaries ------------------------------------------------------------------------------

  it("a tool's summary is the host's, else its most telling input", () => {
    expect(ToolText.summary("Edit App.kt\nmore", null)).toBe("Edit App.kt");
    const input = new Map([
      ["timeout", KoeValue.int(5)],
      ["command", KoeValue.str("ls -la\nwc -l")],
    ]);
    expect(ToolText.summary(null, input)).toBe("ls -la");
    expect(ToolText.summary(" ", new Map([["timeout", KoeValue.int(5)]]))).toBeNull();
  });

  it("a tool's input is summarized field by field, values cut", () => {
    const long = "x".repeat(ToolText.MAX_VALUE_CHARS + 50);
    const text = ToolText.input(
      new Map([
        ["file_path", KoeValue.str("/a.kt")],
        ["content", KoeValue.str(long)],
        ["flags", KoeValue.of([1, true])],
      ]),
    )!;
    const lines = text.split("\n");
    expect(lines[0]).toBe("file_path: /a.kt");
    expect(lines[1]!.length).toBe(ToolText.MAX_VALUE_CHARS + "content: ".length);
    expect(lines[1]!.endsWith("…")).toBe(true);
    expect(lines[2]).toBe("flags: [1, true]");
    expect(ToolText.input(new Map())).toBeNull();
  });

  it("a diff is unified text, at most so many lines", () => {
    const diff: Diff = { filePath: "a.kt", isNewFile: false, hunks: [{ oldStart: 1, oldLines: 1, newStart: 1, newLines: 1, lines: ["-old", "+new"] }] };
    expect(ToolText.diff(diff)).toEqual(["@@ -1,1 +1,1 @@\n-old\n+new", 0]);

    const big: Diff = { ...diff, hunks: [{ oldStart: 1, oldLines: 0, newStart: 1, newLines: 100, lines: Array.from({ length: 100 }, (_, i) => `+${i}`) }] };
    const [text, more] = ToolText.diff(big);
    expect(text.split("\n").length).toBe(ToolText.MAX_DIFF_LINES);
    expect(more).toBe(101 - ToolText.MAX_DIFF_LINES);
  });

  it("each delivery of a prompt has its mark, the clock while it waits for the engine", () => {
    const deliveries: Delivery[] = ["sending", "received", "delivered", "failed", "discarded"];
    expect(Object.fromEntries(deliveries.map((delivery) => [delivery, DeliveryMark.of(delivery, true)]))).toEqual({
      sending: "sending",
      received: "received",
      delivered: "delivered",
      failed: "failed",
      discarded: "discarded",
    });
    expect(DeliveryMark.of("sending", false)).toBe("queued");
    expect(DeliveryMark.of("delivered", false)).toBe("delivered");
  });
});

// Not in Android's test: what the desktop adds around the same model.
describe("ChatModel (desktop)", () => {
  it("an engine that never connected takes prompts into the outbox, and offers nothing else", () => {
    const s = session("s", { activity: "working", pending: permission() });
    const page = ChatPageModel.of(state(engine("e1", { status: "connecting", role: null, sessions: [s] })), ref("e1", "s"))!;
    expect(page.canSend).toBe(true);
    expect(page.canCancel).toBe(false);
    expect(page.permission?.canAnswer).toBe(false);
  });

  it("a compaction in a turn of the engine's own stays in the background, without a stop button", () => {
    const page = pageOf(session("s", { activity: "compacting", turnOrigin: "background" }));
    expect(page.processing).toBe(true);
    expect(page.background).toBe(true);
    expect(page.canCancel).toBe(false);
  });

  it("each delivery mark has its text key in both languages", () => {
    for (const mark of ["sending", "queued", "received", "delivered", "failed", "discarded"] as const) {
      const key = DeliveryMark.description(mark);
      expect(TEXT_TABLES.en[key], key).toBeTypeOf("string");
      expect(TEXT_TABLES.es[key], key).toBeTypeOf("string");
    }
    expect(TEXT_TABLES.es[DeliveryMark.description("discarded")]).toBe("Cancelado");
  });

  it("a prompt's entry keeps the engine's discarded delivery", () => {
    const entry = ChatEntry.from({ id: "m", sessionId: "s", rev: 2, ts: 1, kind: "user", user: { text: "hola", voice: false, delivery: "discarded" } });
    expect(entry).toMatchObject({ kind: "user", delivery: "discarded" });
  });
});
