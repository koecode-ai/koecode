/* Android's `voice/session/VoiceSessionReaderTest.kt`: what voice reads from a session's KoeWire state, the snapshot and the events of each change. */
import { EngineTextRenderer } from "@koe/sessions";
import { ASK_USER_QUESTION_TOOL, type ClientState, type PlanEntry, SessionChat, type SessionRef, type ThoughtEntry } from "@koe/state";
import { KoeValue, type PendingPermission, type Session, type SessionActivity, type Text } from "@koecode/koewire";
import { beforeEach, describe, expect, it } from "vitest";
import { VoiceEffect, VoiceEvent, VoiceSessionReader, VoiceSessionSnapshot, VoiceState } from "../../src/index";
import { VoiceFsmRig } from "../../testFixtures/index";
import * as F from "./fixtures";

const REF: SessionRef = { engineId: "e1", sessionId: "s1" };
const RENDERER = new EngineTextRenderer();

describe("VoiceSessionReaderTest", () => {
  let reader: VoiceSessionReader;
  let ts: number;

  beforeEach(() => {
    reader = new VoiceSessionReader(REF, (text) => RENDERER.render(text, "es"));
    ts = 1_000;
  });

  // --- Builders ------------------------------------------------------------------------------------

  const session = (o: { activity?: SessionActivity; status?: Session["status"]; pending?: PendingPermission; origin?: Session["turnOrigin"] } = {}) =>
    F.session("s1", {
      activity: o.activity ?? "idle",
      status: o.status ?? "running",
      ...(o.pending === undefined ? {} : { pending: o.pending }),
      ...(o.origin === undefined ? {} : { origin: o.origin }),
    });

  const state = (s: Session | null, chat: SessionChat = new SessionChat({ loaded: true })): ClientState =>
    F.client(F.engine("e1", s === null ? [] : [s], new Map([["s1", chat]])));

  const assistant = (id: string, text: string, at: number = ++ts, rev = 1) => F.assistant(id, "s1", at, text, rev);
  const user = (id: string, delivery: "sending" | "received" | "delivered", voice = false) => F.user(id, "s1", ++ts, delivery, { voice });
  const tool = (id: string, name: string, s: "running" | "succeeded" | "failed", agentId?: string) =>
    F.tool(id, "s1", ++ts, name, s, agentId === undefined ? {} : { agentId });
  const status = (id: string, code: "session_started" | "session_ended") => F.status(id, "s1", ++ts, code);
  const next = (s: Session | null, chat: SessionChat = new SessionChat({ loaded: true })) => reader.next(state(s, chat));

  const questionPrompt = F.question({
    toolUseId: "toolu_q",
    items: [F.item("¿Qué base de datos?", "Postgres", "SQLite"), F.item("¿Con migraciones?", "Sí", "No")],
  });

  // --- Snapshot ------------------------------------------------------------------------------------

  it("the snapshot of an idle session is not processing, with the app's mutes", () => {
    const snapshot = VoiceSessionReader.snapshot(state(session()), REF, true, false);
    expect(snapshot).toEqual(VoiceSessionSnapshot.of({ isMicMuted: true }));
  });

  it("the snapshot of a working or compacting session is processing", () => {
    expect(VoiceSessionReader.snapshot(state(session({ activity: "working" })), REF, false, false).isProcessing).toBe(true);
    expect(VoiceSessionReader.snapshot(state(session({ activity: "compacting" })), REF, false, false).isProcessing).toBe(true);
    expect(VoiceSessionReader.snapshot(state(session({ status: "stopped" })), REF, false, false).isProcessing).toBe(false);
  });

  it("the snapshot carries the pending permission with its tool, id and always", () => {
    const pending = F.permission({ tool: "Bash", toolUseId: "toolu_1", allowAlways: false });
    const snapshot = VoiceSessionReader.snapshot(state(session({ activity: "waiting_permission", pending })), REF, false, true);
    expect(snapshot).toEqual(
      VoiceSessionSnapshot.of({
        isProcessing: true,
        isWaitingPermission: true,
        hasPendingRequest: true,
        pendingPermissionTool: "Bash",
        pendingPermissionRequestId: "request-toolu_1",
        pendingPermissionToolUseId: "toolu_1",
        pendingPermissionAllowAlways: false,
        isSpeakerMuted: true,
      }),
    );
  });

  it("the snapshot of a question names AskUserQuestion and never offers always", () => {
    const snapshot = VoiceSessionReader.snapshot(state(session({ activity: "waiting_permission", pending: questionPrompt })), REF, false, false);
    expect(snapshot.pendingPermissionTool).toBe(ASK_USER_QUESTION_TOOL);
    expect(snapshot.pendingPermissionToolUseId).toBe("toolu_q");
    expect(snapshot.pendingPermissionAllowAlways).toBe(false);
  });

  it("the snapshot of an unknown session is only the mutes", () => {
    const snapshot = VoiceSessionReader.snapshot(state(null), { engineId: "e1", sessionId: "other" }, false, true);
    expect(snapshot).toEqual(VoiceSessionSnapshot.of({ isSpeakerMuted: true }));
    expect(VoiceSessionReader.snapshot(state(session()), null, false, false)).toEqual(VoiceSessionSnapshot.None);
  });

  // The same session id on another engine is another session (a SessionRef names both).
  it("the same session id on another engine is not this session", () => {
    const other = F.client(F.engine("e2", [F.session("s1", { activity: "working" })]));
    expect(VoiceSessionReader.snapshot(other, REF, false, false)).toEqual(VoiceSessionSnapshot.None);
  });

  // --- The turn ------------------------------------------------------------------------------------

  it("the first state is only remembered, even mid-turn", () => {
    expect(next(session({ activity: "working" }), F.chat([assistant("a1", "Hola")]))).toEqual([]);
  });

  it("a turn the user opened starts and ends", () => {
    next(session());
    expect(next(session({ activity: "working", origin: "user" }))).toEqual([VoiceEvent.AgentProcessingStarted]);
    expect(next(session())).toEqual([VoiceEvent.AgentProcessingFinished]);
  });

  it("a background turn says so before it starts", () => {
    next(session());
    expect(next(session({ activity: "working", origin: "background" }))).toEqual([
      VoiceEvent.BackgroundTurnStarted,
      VoiceEvent.AgentProcessingStarted,
    ]);
  });

  it("a delivered prompt is submitted once, and the reply comes before the turn's end", () => {
    next(session());
    const sending = user("u1", "sending", true);
    expect(next(session(), F.chat([sending]))).toEqual([]);
    const received = { ...sending, rev: 2, delivery: "received" as const };
    expect(next(session(), F.chat([received]))).toEqual([]);
    const delivered = { ...received, rev: 3, delivery: "delivered" as const };
    expect(next(session({ activity: "working", origin: "user" }), F.chat([delivered]))).toEqual([
      VoiceEvent.AgentProcessingStarted,
      VoiceEvent.UserPromptSubmitted,
    ]);
    expect(next(session(), F.chat([delivered, assistant("a1", "Hecho.")]))).toEqual([
      VoiceEvent.AgentResponseReceived("Hecho.", "a1"),
      VoiceEvent.AgentProcessingFinished,
    ]);
  });

  it("a thought is never spoken, and the reply stays the agent's text", () => {
    next(session());
    const delivered = user("u1", "delivered", true);
    next(session({ activity: "working", origin: "user" }), F.chat([delivered]));
    const thought: ThoughtEntry = { kind: "thought", id: "t1", sessionId: "s1", rev: 1, ts: ++ts, thought: { text: "Primero miro la consulta del API.", durationMs: 6_000 } };
    expect(next(session({ activity: "working", origin: "user" }), F.chat([delivered, thought]))).toEqual([]);
    expect(next(session(), F.chat([delivered, thought, assistant("a1", "Hecho.")]))).toEqual([
      VoiceEvent.AgentResponseReceived("Hecho.", "a1"),
      VoiceEvent.AgentProcessingFinished,
    ]);
  });

  it("a prompt that ends not sent says so once", () => {
    next(session());
    const sending = user("u1", "sending", true);
    expect(next(session(), F.chat([sending]))).toEqual([]);
    const failed = { ...sending, delivery: "failed" as const };
    expect(next(session(), F.chat([failed]))).toEqual([VoiceEvent.PromptNotSent]);
    expect(next(session(), F.chat([failed, assistant("a1", "Otra cosa")]))).toEqual([VoiceEvent.AgentResponseReceived("Otra cosa", "a1")]);
  });

  it("a reply is read once, not again with a later rev", () => {
    next(session({ activity: "working" }));
    const reply = assistant("a1", "Primera parte.");
    expect(next(session({ activity: "working" }), F.chat([reply]))).toEqual([VoiceEvent.AgentResponseReceived("Primera parte.", "a1")]);
    expect(next(session({ activity: "working" }), F.chat([{ ...reply, rev: 2, text: "Primera parte, revisada." }]))).toEqual([]);
  });

  // The work thread: the voice never reads a thought aloud, nor the agent's plan; only the replies around them.
  it("a thought with its text and the agent's plan say nothing; the reply after them is read", () => {
    next(session({ activity: "working" }));
    const thought: ThoughtEntry = { kind: "thought", id: "th1", sessionId: "s1", rev: 1, ts: ++ts, thought: { text: "Primero miro la consulta y luego el índice." } };
    const plan: PlanEntry = { kind: "plan", id: "pl1", sessionId: "s1", rev: 1, ts: ++ts, plan: { entries: [{ content: "Paginar la consulta", status: "in_progress", priority: "high" }] } };
    expect(next(session({ activity: "working" }), F.chat([thought, plan]))).toEqual([]);
    // The stretch ends (its duration arrives), the plan moves on: still nothing.
    const finished: ThoughtEntry = { ...thought, rev: 2, thought: { ...thought.thought, durationMs: 6_000 } };
    const moved: PlanEntry = { ...plan, rev: 2, plan: { entries: [{ content: "Paginar la consulta", status: "completed", priority: "high" }] } };
    expect(next(session({ activity: "working" }), F.chat([finished, moved]))).toEqual([]);
    expect(next(session({ activity: "working" }), F.chat([finished, moved, assistant("a1", "Ya está.")]))).toEqual([VoiceEvent.AgentResponseReceived("Ya está.", "a1")]);
  });

  it("replies, tools and replies keep the chat's order", () => {
    next(session({ activity: "working" }));
    const events = next(
      session({ activity: "working" }),
      F.chat([assistant("a1", "Miro el fichero."), tool("t1", "Read", "running"), assistant("a2", "Ya está.")]),
    );
    expect(events).toEqual([
      VoiceEvent.AgentResponseReceived("Miro el fichero.", "a1"),
      VoiceEvent.ToolStarted("Read"),
      VoiceEvent.AgentResponseReceived("Ya está.", "a2"),
    ]);
  });

  it("a tool starts and finishes with its tool use id, and one that arrives finished does both", () => {
    next(session({ activity: "working" }));
    const running = tool("toolu_1", "Bash", "running");
    expect(next(session({ activity: "working" }), F.chat([running]))).toEqual([VoiceEvent.ToolStarted("Bash")]);

    const succeeded = { ...running, rev: 2, tool: { ...running.tool, state: "succeeded" as const } };
    const events = next(session({ activity: "working" }), F.chat([succeeded]));
    expect(events).toHaveLength(1);
    const finished = events[0] as Extract<VoiceEvent, { kind: "ToolFinished" }>;
    expect(finished.kind).toBe("ToolFinished");
    expect(finished.tool).toBe("Bash");
    expect(finished.toolUseId).toBe("toolu_1");

    const quick = tool("toolu_2", "Grep", "failed");
    const both = next(session({ activity: "working" }), F.chat([succeeded, quick]));
    expect(both[0]).toEqual(VoiceEvent.ToolStarted("Grep"));
    expect((both[1] as Extract<VoiceEvent, { kind: "ToolFinished" }>).toolUseId).toBe("toolu_2");
  });

  it("a tool the engine approved on its own is only its tool, never announced as a permission", () => {
    next(session({ activity: "working" }));
    const approved = tool("toolu_auto", "Bash", "succeeded");
    const auto = { ...approved, tool: { ...approved.tool, approval: "auto" as const } };
    const events = next(session({ activity: "working" }), F.chat([auto]));
    expect(events.map((event) => event.kind)).toEqual(["ToolStarted", "ToolFinished"]);
    expect(VoiceSessionReader.snapshot(state(session({ activity: "working" }), F.chat([auto])), REF, false, false).pendingPermissionTool).toBeNull();
  });

  it("a subagent's tools make no sound", () => {
    next(session({ activity: "working" }));
    expect(next(session({ activity: "working" }), F.chat([tool("t1", "Read", "running", "sub1")]))).toEqual([]);
  });

  // --- Permissions and questions -------------------------------------------------------------------

  it("a permission with always is asked with its tool and message", () => {
    next(session({ activity: "working" }));
    const pending = F.permission({ tool: "Bash", message: "rm -rf build/", allowAlways: true });
    expect(next(session({ activity: "waiting_permission", pending }))).toEqual([
      VoiceEvent.AgentRequestedPermission("Bash", "rm -rf build/", true),
    ]);
    // The same prompt again (a resync) asks nothing.
    expect(next(session({ activity: "waiting_permission", pending }))).toEqual([]);
  });

  it("a permission without always says so", () => {
    next(session({ activity: "working" }));
    const pending = F.permission({ tool: "Edit", message: "main.kt", allowAlways: false });
    expect(next(session({ activity: "waiting_permission", pending }))).toEqual([VoiceEvent.AgentRequestedPermission("Edit", "main.kt", false)]);
  });

  it("a permission's message is translated, in the voice's language", () => {
    next(session({ activity: "working" }));
    const message: Text = { code: "permission_run", args: new Map([["command", KoeValue.str("ls")]]), text: "Run: ls" };
    const pending = { ...F.permission({ tool: "Bash" }), message };
    expect(next(session({ activity: "waiting_permission", pending }))).toEqual([
      VoiceEvent.AgentRequestedPermission("Bash", "Ejecutar: ls", true),
    ]);
  });

  it("waiting on a permission whose detail has not arrived asks nothing yet", () => {
    next(session({ activity: "working" }));
    expect(next(session({ activity: "waiting_permission" }))).toEqual([]);
    expect(next(session({ activity: "waiting_permission", pending: F.permission() }))).toHaveLength(1);
  });

  it("a question is asked as AskUserQuestion with its current question", () => {
    next(session({ activity: "working" }));
    expect(next(session({ activity: "waiting_permission", pending: questionPrompt }))).toEqual([
      VoiceEvent.AgentRequestedPermission(ASK_USER_QUESTION_TOOL, "¿Qué base de datos?", false),
    ]);
    // Its next question is the same prompt: the answer's effects read it, not a new request.
    const second: PendingPermission = { ...questionPrompt, question: { ...questionPrompt.question!, currentIndex: 1, answers: [0] } };
    expect(next(session({ activity: "waiting_permission", pending: second }))).toEqual([]);
  });

  it("a permission answered elsewhere while the turn goes on is the agent working again", () => {
    next(session({ activity: "working" }));
    next(session({ activity: "waiting_permission", pending: F.permission() }));
    const granted = tool("toolu_1", "Bash", "succeeded");
    const events = next(session({ activity: "working" }), F.chat([granted]));
    expect(events[0]).toEqual(VoiceEvent.ToolStarted("Bash"));
    expect((events[1] as Extract<VoiceEvent, { kind: "ToolFinished" }>).toolUseId).toBe("toolu_1");
    expect(events[2]).toEqual(VoiceEvent.AgentProcessingStarted);
    expect(events).toHaveLength(3);
  });

  it("a permission denied that ends the turn is the turn's end", () => {
    next(session({ activity: "working" }));
    next(session({ activity: "waiting_permission", pending: F.permission() }));
    expect(next(session())).toEqual([VoiceEvent.AgentProcessingFinished]);
  });

  // --- Compacting and the session's life -----------------------------------------------------------

  it("compacting starts and ends inside the turn", () => {
    next(session());
    expect(next(session({ activity: "compacting" }))).toEqual([VoiceEvent.AgentProcessingStarted, VoiceEvent.AgentCompactingStarted]);
    expect(next(session({ activity: "working" }))).toEqual([VoiceEvent.AgentCompactingFinished]);
  });

  it("the process becoming ready and stopping are the session's life, once each", () => {
    next(session({ status: "starting" }));
    expect(next(session())).toEqual([VoiceEvent.SessionReady]);
    expect(next(session({ status: "stopped" }))).toEqual([VoiceEvent.SessionEnded]);

    const restarted = F.chat([status("st1", "session_started")]);
    expect(next(session(), restarted)).toEqual([VoiceEvent.SessionReady]);
  });

  it("the session ended and started lines of a cleared context are its life in order", () => {
    next(session());
    const cleared = F.chat([status("st1", "session_ended"), status("st2", "session_started")]);
    expect(next(session(), cleared)).toEqual([VoiceEvent.SessionEnded, VoiceEvent.SessionReady]);
  });

  it("a session that goes away has ended", () => {
    next(session());
    expect(next(null)).toEqual([VoiceEvent.SessionEnded]);
    expect(next(null)).toEqual([]);
  });

  // --- History -------------------------------------------------------------------------------------

  it("the chat's first page is history, not replies", () => {
    next(session(), new SessionChat());
    const page = F.chat([user("u1", "delivered"), assistant("a1", "Respuesta antigua."), tool("t1", "Read", "succeeded")]);
    expect(next(session(), page)).toEqual([]);
  });

  it("a page back is history", () => {
    next(session(), F.chat([assistant("a5", "Reciente.", 5_000)]));
    const older = F.chat([assistant("a1", "Vieja.", 100), assistant("a5", "Reciente.", 5_000)], { hasMoreBefore: true, backCursor: "c1" });
    expect(next(session(), older)).toEqual([]);
  });

  it("live items before the chat is opened are read", () => {
    next(session({ activity: "working" }), new SessionChat());
    expect(next(session({ activity: "working" }), F.chat([assistant("a1", "En vivo.")], { loaded: false }))).toEqual([
      VoiceEvent.AgentResponseReceived("En vivo.", "a1"),
    ]);
  });

  // --- Nothing the user did not open cuts a reply that sounds --------------------------------------

  it("while A is read, B, a background turn and a turn's end queue behind it and A is never cut", () => {
    const rig = new VoiceFsmRig();
    const feed = (events: readonly VoiceEvent[]) => events.forEach((event) => rig.send(event));

    // The user dictates; the agent works and its reply A starts sounding.
    next(session());
    rig.goToWaitingForAgent("¿Qué hay en el README?");
    const prompt = user("u1", "delivered", true);
    feed(next(session({ activity: "working", origin: "user" }), F.chat([prompt])));
    const a = assistant("a1", "El README explica cómo compilar.");
    feed(next(session({ activity: "working", origin: "user" }), F.chat([prompt, a])));
    rig.send(VoiceEvent.TtsStartedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    rig.clearEffects();

    // While A sounds: reply B, the turn's end, then a background turn ([KoeCode] notice) with reply C.
    const b = assistant("a2", "También tiene una sección de tests.");
    const afterB = next(session(), F.chat([prompt, a, b]));
    expect(afterB).toEqual([VoiceEvent.AgentResponseReceived(b.text, b.id), VoiceEvent.AgentProcessingFinished]);
    feed(afterB);
    const notice = next(session({ activity: "working", origin: "background" }), F.chat([prompt, a, b]));
    expect(notice).toEqual([VoiceEvent.BackgroundTurnStarted, VoiceEvent.AgentProcessingStarted]);
    feed(notice);
    const c = assistant("a3", "La tarea en segundo plano terminó.");
    feed(next(session(), F.chat([prompt, a, b, c])));

    // Nothing cut A: B and C are queued behind it, in order.
    expect([...afterB, ...notice].some((event) => event.kind === "UserPromptSubmitted")).toBe(false);
    expect(rig.effects).not.toContainEqual(VoiceEffect.StopTts);
    expect(rig.spokenTexts).toEqual([b.text, c.text]);
    expect(rig.state).toBe(VoiceState.Speaking);

    // The TTS queue reads B and C after A (TtsQueueTest: FIFO), and tells the machine only when it is idle (the
    // adapter): that one end gives the mic back, with nothing cut on the way.
    rig.send(VoiceEvent.TtsFinishedSpeaking);
    expect(rig.effects).toContainEqual(VoiceEffect.PlayReadyTone);
    expect(rig.effects).not.toContainEqual(VoiceEffect.StopTts);
  });

  it("only the user cuts a reply, by skipping it", () => {
    const rig = new VoiceFsmRig();
    rig.goToWaitingForAgent();
    rig.send(VoiceEvent.AgentResponseReceived("Una respuesta larga."));
    rig.send(VoiceEvent.TtsStartedSpeaking);
    rig.clearEffects();
    rig.send(VoiceEvent.UserSkippedTts);
    expect(rig.effects).toContainEqual(VoiceEffect.StopTts);
  });
});
