/*
 * Answering permissions and questions: the permission card in the work thread
 * (Permitir, Siempre only when offered, and Rechazar when the request names no options), the question card part by part as the engine moves `current_index`, an `AskUserQuestion`
 * without its question that offers no Allow or Deny, what is answered in the terminal, a card answered on another
 * device that goes by itself and a refusal said in the app's language without a card left in a false state.
 * Over the app's window with two fake engines.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { FakeRpcError, Gate, KoeWire, KoeWireFixtures, resultFields, requestIdOf } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type PendingPermission, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_REMOTE, P_WEB, REMOTE, SHARED, S_WEB, all, mount, one, textsOf } from "../../shell/test/support";
import { type PromptTap, engineText, promptTaps, sessionsFeature, setDeviceSystem, textOf } from "../src/index";
import { permission, question } from "./fixtures";

afterEach(cleanup);

const es = createTexts("es").t;

const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const REMOTE_API = sessionRef(REMOTE, SHARED);

async function open(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

const chatOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(ref)}"]`);
/** The cards under the chat (a question, the terminal's prompt) and the permission's, which is in the thread. */
const cardSelector = (kind: string): string => (kind === "permission" ? `.koe-chat-list .koe-thread-permission[data-prompt="permission"]` : `.koe-prompt-card[data-prompt="${kind}"]`);
const cards = (m: Mounted, ref: SessionRef, kind: string): HTMLElement[] => all(chatOf(m, ref), cardSelector(kind));
const card = (m: Mounted, ref: SessionRef, kind: string): HTMLElement => one(chatOf(m, ref), cardSelector(kind));
/** The kinds of the permission card's buttons, in their order. */
const decisions = (m: Mounted, ref: SessionRef): string[] => all(card(m, ref, "permission"), "[data-option]").map((button) => button.dataset.kind ?? "");
const permissionAnswers = (m: Mounted, engine: "own" | "remote" = "own") =>
  m.engines[engine].host.callsOf(RpcMethods.PermissionAnswer).map((call) => call.paramsOf(RpcMethods.PermissionAnswer));
const questionAnswers = (m: Mounted) => m.engines.own.host.callsOf(RpcMethods.QuestionAnswer).map((call) => call.paramsOf(RpcMethods.QuestionAnswer));
const disabled = (element: HTMLElement): boolean => (element as HTMLButtonElement).disabled;

/** The engine's view of web main, at `rev`, with `changes`. */
function web(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes };
}

function waiting(rev: number, pending: PendingPermission): Session {
  return web(rev, { activity: "waiting_permission", pendingPermission: pending });
}

async function emit(m: Mounted, engine: "own" | "remote", ...frames: Parameters<Mounted["engines"]["own"]["link"]["current"]["emit"]>[0][]): Promise<void> {
  act(() => {
    for (const frame of frames) m.engines[engine].link.current.emit(frame);
  });
  await m.settle();
}

/** A style sheet without its comments. */
const css = (path: string): string => readFileSync(resolve(import.meta.dirname, path), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
/** The declarations of the rule whose selector list is exactly `selector`. */
function rule(sheet: string, selector: string): string {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const found = new RegExp(`(?:^|\\})\\s*${escaped}\\s*\\{([^}]*)\\}`).exec(sheet);
  if (found === null) throw new Error(`no rule ${selector}`);
  return found[1] ?? "";
}

const TWO_PARTS = [
  { question: "¿Qué base de datos?", header: "Base de datos", options: [{ label: "Postgres" }, { label: "SQLite", description: "Un fichero local" }] },
  { question: "¿Qué puerto?", options: [{ label: "5432" }, { label: "6543" }] },
];

describe("PromptsTest", () => {
  it("a pending permission offers Permitir, Siempre and Rechazar in the thread, each a permission.answer with its tool_use_id, decision and option", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    expect(cards(m, WEB, "permission")).toEqual([]);

    await emit(m, "own", KoeWire.upsert(waiting(2, permission({ tool: "Bash", toolUseId: "toolu_9", message: "rm -rf build/" }))));
    expect(textsOf(card(m, WEB, "permission"), ".koe-thread-permission-title")).toEqual([es("permission_required")]);
    expect(textsOf(card(m, WEB, "permission"), ".koe-thread-permission-tool")).toEqual(["Bash"]);
    expect(textsOf(card(m, WEB, "permission"), ".koe-prompt-message")).toEqual(["rm -rf build/"]);
    expect(decisions(m, WEB)).toEqual(["allow_once", "allow_always", "reject_once"]);
    expect(textsOf(card(m, WEB, "permission"), "[data-option]")).toEqual([es("allow"), es("always"), es("deny")]);

    for (const kind of ["allow_once", "allow_always", "reject_once"] as const) {
      fireEvent.click(one(card(m, WEB, "permission"), `[data-kind="${kind}"]`));
      await m.settle();
      // The engine took it: the card waits for the engine's state, without a second answer meanwhile.
      expect(all(card(m, WEB, "permission"), "[data-option]").every(disabled)).toBe(true);
      // A new prompt (another tool_use_id) can be answered again.
      await emit(m, "own", KoeWire.upsert(waiting(3 + ["allow_once", "allow_always", "reject_once"].indexOf(kind), permission({ toolUseId: `toolu_${kind}` }))));
      expect(all(card(m, WEB, "permission"), "[data-option]").some(disabled)).toBe(false);
    }
    expect(permissionAnswers(m)).toEqual([
      { sessionId: S_WEB, requestId: requestIdOf("toolu_9"), decision: "allow", optionId: "allow_once" },
      { sessionId: S_WEB, requestId: requestIdOf("toolu_allow_once"), decision: "allow_always", optionId: "allow_always" },
      { sessionId: S_WEB, requestId: requestIdOf("toolu_allow_always"), decision: "deny", optionId: "reject_once" },
    ]);
  });

  it("an answer tapped on a card is told with the prompt it shows, for voice to stop waiting for it", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const taps: PromptTap[] = [];
    promptTaps(m.app.dispatcher).subscribe((tap) => taps.push(tap));
    await emit(m, "own", KoeWire.upsert(waiting(2, permission({ toolUseId: "toolu_1" }))));
    fireEvent.click(one(card(m, WEB, "permission"), '[data-kind="reject_once"]'));
    await m.settle();
    await emit(m, "own", KoeWire.upsert(waiting(3, question({ items: TWO_PARTS, index: 1, toolUseId: "toolu_2" }))));
    m.engines.own.host.failing.set(RpcMethods.QuestionAnswer.name, "internal");
    fireEvent.click(one(card(m, WEB, "question"), '[data-option="0"]'));
    await m.settle();
    expect(await Promise.all(taps.map((tap) => tap.taken))).toEqual([true, false]);
    expect(taps.map(({ taken: _, ...tap }) => tap)).toEqual([
      { ref: WEB, requestId: requestIdOf("toolu_1"), answer: { kind: "permission", granted: false } },
      { ref: WEB, requestId: requestIdOf("toolu_2"), answer: { kind: "question", questionIndex: 1 } },
    ]);
  });

  it("Siempre appears only when the engine offers allow_always", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, "own", KoeWire.upsert(waiting(2, permission({ allowAlways: false }))));
    expect(decisions(m, WEB)).toEqual(["allow_once", "reject_once"]);
  });

  it("each permission goes to its own engine, though both engines have a session with that id", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, REMOTE_API);
    const remote = { ...KoeWireFixtures.session(SHARED, { name: "remote api", projectId: P_REMOTE, rev: 2 }), activity: "waiting_permission" as const, pendingPermission: permission({ toolUseId: "toolu_r" }) };
    await emit(m, "remote", KoeWire.upsert(remote));
    fireEvent.click(one(card(m, REMOTE_API, "permission"), '[data-kind="allow_once"]'));
    await m.settle();
    expect(permissionAnswers(m, "remote")).toEqual([{ sessionId: SHARED, requestId: requestIdOf("toolu_r"), decision: "allow", optionId: "allow_once" }]);
    expect(permissionAnswers(m, "own")).toEqual([]);
  });

  it("a question routed to Koe says Koe is looking at it and stays answerable; handed on, it shows Koe's note as its recommendation", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const routed = (rev: number, route: "koe" | "user", note?: string): Session =>
      waiting(rev, { ...question({ items: TWO_PARTS, index: 0 }), route, routedAt: 1_000, ...(note === undefined ? {} : { koeNote: note }) });

    await emit(m, "own", KoeWire.upsert(routed(2, "koe")));
    expect(textsOf(card(m, WEB, "question"), '[data-note="koe-looking"]')).toEqual([es("koe_looking_at_it")]);
    expect(all(card(m, WEB, "question"), "[data-option]").some(disabled)).toBe(false);
    expect(all(card(m, WEB, "question"), '[data-field="koe-note"]')).toEqual([]);
    // The user answers first: the engine takes it as any answer.
    fireEvent.click(one(card(m, WEB, "question"), '[data-option="0"]'));
    await m.settle();
    expect(questionAnswers(m)).toEqual([{ sessionId: S_WEB, requestId: requestIdOf("toolu_2"), questionIndex: 0, optionIndex: 0 }]);

    await emit(m, "own", KoeWire.upsert(routed(3, "user", "Postgres: the rest of the project uses it")));
    expect(all(card(m, WEB, "question"), '[data-note="koe-looking"]')).toEqual([]);
    expect(textsOf(card(m, WEB, "question"), ".koe-prompt-koe-note-label")).toEqual([es("koe_note_lead")]);
    expect(textsOf(card(m, WEB, "question"), ".koe-prompt-koe-note-text")).toEqual(["Postgres: the rest of the project uses it"]);
    // The note replaced: the card follows.
    await emit(m, "own", KoeWire.upsert(routed(4, "user", "SQLite, for the tests")));
    expect(textsOf(card(m, WEB, "question"), ".koe-prompt-koe-note-text")).toEqual(["SQLite, for the tests"]);
    expect(es("koe_looking_at_it")).toBe("Koe lo está mirando");
  });

  it("a two-part question is answered part by part with question.answer, following the engine's current_index, and goes when the engine takes it away", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, "own", KoeWire.upsert(waiting(2, question({ items: TWO_PARTS, index: 0 }))));
    expect(cards(m, WEB, "permission")).toEqual([]);
    const first = card(m, WEB, "question");
    expect(first.dataset.questionIndex).toBe("0");
    expect(textsOf(first, ".koe-prompt-title")).toEqual(["Base de datos"]);
    expect(textsOf(first, ".koe-prompt-progress")).toEqual([es("inbox_answer_question_progress", 1, 2)]);
    expect(textsOf(first, ".koe-prompt-question")).toEqual(["¿Qué base de datos?"]);
    expect(textsOf(first, ".koe-prompt-option-label")).toEqual(["Postgres", "SQLite"]);
    expect(textsOf(first, ".koe-prompt-option-description")).toEqual(["Un fichero local"]);

    fireEvent.click(one(first, '[data-option="1"]'));
    await m.settle();
    expect(questionAnswers(m)).toEqual([{ sessionId: S_WEB, requestId: requestIdOf("toolu_2"), questionIndex: 0, optionIndex: 1 }]);
    // Still on the first part until the engine moves on: it does not answer twice.
    expect(card(m, WEB, "question").dataset.questionIndex).toBe("0");
    expect(all(card(m, WEB, "question"), "[data-option]").every(disabled)).toBe(true);

    await emit(m, "own", KoeWire.upsert(waiting(3, question({ items: TWO_PARTS, index: 1 }))));
    const second = card(m, WEB, "question");
    expect(second.dataset.questionIndex).toBe("1");
    expect(textsOf(second, ".koe-prompt-title")).toEqual([es("question")]);
    expect(textsOf(second, ".koe-prompt-progress")).toEqual([es("inbox_answer_question_progress", 2, 2)]);
    expect(textsOf(second, ".koe-prompt-question")).toEqual(["¿Qué puerto?"]);
    expect(all(second, "[data-option]").some(disabled)).toBe(false);

    fireEvent.click(one(second, '[data-option="0"]'));
    await m.settle();
    expect(questionAnswers(m)).toEqual([
      { sessionId: S_WEB, requestId: requestIdOf("toolu_2"), questionIndex: 0, optionIndex: 1 },
      { sessionId: S_WEB, requestId: requestIdOf("toolu_2"), questionIndex: 1, optionIndex: 0 },
    ]);
    // After the last one, the card stays until the engine takes the question away.
    expect(cards(m, WEB, "question")).toHaveLength(1);
    await emit(m, "own", KoeWire.upsert(web(4, { activity: "working" })));
    expect(cards(m, WEB, "question")).toEqual([]);
    expect(all(chatOf(m, WEB), ".koe-prompt-card")).toEqual([]);
  });

  it("an AskUserQuestion whose question has not arrived offers neither Permitir nor Denegar, and fills in when it arrives", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const { question: _dropped, ...unknown } = question({ items: TWO_PARTS, toolUseId: "toolu_q" });
    await emit(m, "own", KoeWire.upsert(waiting(2, unknown)));
    expect(cards(m, WEB, "permission")).toEqual([]);
    expect(all(chatOf(m, WEB), ".koe-thread-permission")).toEqual([]);
    const pending = card(m, WEB, "question");
    expect(all(pending, "button")).toEqual([]);
    expect(textsOf(pending, '[data-note="question-pending"]')).toEqual([es("question_not_arrived")]);

    await emit(m, "own", KoeWire.upsert(waiting(3, question({ items: TWO_PARTS, toolUseId: "toolu_q" }))));
    expect(textsOf(card(m, WEB, "question"), ".koe-prompt-option-label")).toEqual(["Postgres", "SQLite"]);
    expect(permissionAnswers(m)).toEqual([]);
  });

  it("a stopped agent offers its own sign-in command and only starts on retry", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents: [
      { id: "grok", name: "Grok Build", provider: "acp", origin: "included", installed: true, login: "required", loginCommand: "grok login" },
    ] }));
    const copied: string[] = [];
    setDeviceSystem(m.app.client, { copy: async (text) => void copied.push(text), open: async () => {}, openFolder: async () => {} });
    await open(m, WEB);
    const failed: Partial<Session> = {
      provider: "acp", agent: "grok", status: "stopped", state: "waiting_for_user",
      waitingFor: { kind: "blocked", signal: "engine", reason: "credentials" },
    };
    await emit(m, "own", KoeWire.upsert(web(2, failed)));
    const prompt = card(m, WEB, "sign-in");
    expect(one(prompt, ".koe-prompt-message").textContent).toBe(es("session_sign_in_command_local"));
    expect(one(prompt, "code").textContent).toBe("grok login");
    fireEvent.click(all(prompt, "button")[0]!);
    expect(copied).toEqual(["grok login"]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionStart)).toHaveLength(0);
    fireEvent.click(all(prompt, "button")[1]!);
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.SessionStart)).toHaveLength(1);
    await emit(m, "own", KoeWire.upsert(web(4, { ...failed, agent: "user-example" })));
    const custom = card(m, WEB, "sign-in");
    expect(all(custom, "code")).toHaveLength(0);
    expect(all(custom, "button")).toHaveLength(1);
    expect(one(custom, ".koe-prompt-message").textContent).toBe(es("session_sign_in_local", "user-example"));
    await emit(m, "own", KoeWire.upsert(web(5)));
    expect(cards(m, WEB, "sign-in")).toHaveLength(0);
  });

  it("a block says «Bloqueada» and its reason; a dialog of the agent is answered in its terminal, without buttons", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const blocked = (reason?: string): Partial<Session> => ({
      state: "waiting_for_user",
      waitingFor: { kind: "blocked", signal: "protocol", ...(reason === undefined ? {} : { reason: reason as "startup_dialog" }) },
    });
    const cases: [Partial<Session>, string, string, string[]][] = [
      [blocked("startup_dialog"), "startup_dialog", "Bloqueada: diálogo de arranque", [es("chat_answer_in_terminal")]],
      [blocked("agent_dialog"), "agent_dialog", "Bloqueada: diálogo del agente", [es("chat_answer_in_terminal")]],
      [blocked("network"), "network", "Bloqueada: Sin conexión con el servicio del agente", []],
      [blocked("service"), "service", "Bloqueada: servicio caído", []],
      [blocked("credentials"), "credentials", "Bloqueada: hay que iniciar sesión", []],
      [blocked(), "blocked", "Bloqueada", []],
      [blocked("a_newer_reason"), "blocked", "Bloqueada", []],
    ];
    let rev = 2;
    for (const [changes, prompt, title, message] of cases) {
      await emit(m, "own", KoeWire.upsert(web(rev++, changes)));
      expect(m.app.client.state.value.engine(OWN_ENGINE_ID)?.snapshot.presentation.state).toBe("connected");
      const note = card(m, WEB, "terminal");
      expect(note.dataset.terminal).toBe(prompt);
      expect(textsOf(note, ".koe-prompt-title")).toEqual([title]);
      expect(textsOf(note, ".koe-prompt-message")).toEqual(message);
      expect(all(note, "button")).toEqual([]);
      expect(all(chatOf(m, WEB), "[data-decision], [data-option]")).toEqual([]);
    }
    await emit(m, "own", KoeWire.upsert(web(rev, {})));
    expect(cards(m, WEB, "terminal")).toEqual([]);
  });

  it("a permission answered on another device goes by itself", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, "own", KoeWire.upsert(waiting(2, permission())));
    expect(cards(m, WEB, "permission")).toHaveLength(1);
    // The iPhone answered it: the engine takes the prompt away.
    await emit(m, "own", KoeWire.upsert(web(3, { activity: "working" })));
    expect(cards(m, WEB, "permission")).toEqual([]);
    expect(permissionAnswers(m)).toEqual([]);
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([]);
  });

  it("an answer the engine refuses shows its reason in the app's language and gives the card back as the engine has it", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, "own", KoeWire.upsert(waiting(2, permission())));
    const detail = textOf("session_action_failed", { error: "no pending permission" }, "Could not complete the action: no pending permission");
    const gate = new Gate();
    m.engines.own.host.gates.set(RpcMethods.PermissionAnswer.name, gate);
    m.engines.own.host.handlers.set(RpcMethods.PermissionAnswer.name, () => {
      throw new FakeRpcError("invalid_params", "no pending permission", { detail });
    });

    fireEvent.click(one(card(m, WEB, "permission"), '[data-kind="allow_once"]'));
    await m.settle();
    // On its way: no second answer.
    expect(all(card(m, WEB, "permission"), "[data-option]").every(disabled)).toBe(true);
    act(() => gate.open());
    await m.settle();
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([engineText(detail, "es")]);
    expect(engineText(detail, "es")).not.toBe(detail.text);
    // The engine still has the prompt: the card is there and can be answered again.
    expect(all(card(m, WEB, "permission"), "[data-option]").some(disabled)).toBe(false);
  });

  it("a refusal without a reason, or an engine that cannot be reached, says it in the app's language", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, "own", KoeWire.upsert(waiting(2, question({ items: TWO_PARTS }))));
    m.engines.own.host.failing.set(RpcMethods.QuestionAnswer.name, "internal");
    fireEvent.click(one(card(m, WEB, "question"), '[data-option="0"]'));
    await m.settle();
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([es("session_action_failed")]);
    expect(all(card(m, WEB, "question"), "[data-option]").some(disabled)).toBe(false);
  });

  it("an answer to a prompt already answered elsewhere says nothing", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    m.engines.own.host.failing.set(RpcMethods.PermissionAnswer.name, "conflict");
    m.engines.own.host.failing.set(RpcMethods.QuestionAnswer.name, "conflict");
    await emit(m, "own", KoeWire.upsert(waiting(2, permission())));
    fireEvent.click(one(card(m, WEB, "permission"), '[data-kind="allow_once"]'));
    await m.settle();
    await emit(m, "own", KoeWire.upsert(waiting(3, question({ items: TWO_PARTS }))));
    fireEvent.click(one(card(m, WEB, "question"), '[data-option="0"]'));
    await m.settle();
    expect(permissionAnswers(m)).toHaveLength(1);
    expect(m.engines.own.host.callsOf(RpcMethods.QuestionAnswer)).toHaveLength(1);
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([]);
  });

  it("the answer buttons are disabled while the engine is not connected", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, REMOTE_API);
    const remote = { ...KoeWireFixtures.session(SHARED, { name: "remote api", projectId: P_REMOTE, rev: 2 }), activity: "waiting_permission" as const, pendingPermission: permission() };
    await emit(m, "remote", KoeWire.upsert(remote));
    expect(all(card(m, REMOTE_API, "permission"), "[data-option]").some(disabled)).toBe(false);
    act(() => m.engines.remote.link.drop());
    await m.settle();
    expect(all(card(m, REMOTE_API, "permission"), "[data-option]").every(disabled)).toBe(true);
  });
  it("draws the permission card in the thread as the Mac's: the prompt cards' orange, the app's buttons with the first filled and a rejection red, its symbol from the icon set", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, "own", KoeWire.upsert(waiting(2, permission())));
    // No floating card under the chat any longer.
    expect(all(chatOf(m, WEB), ".koe-chat-prompts")).toEqual([]);
    const permissionCard = card(m, WEB, "permission");
    const buttons = all(permissionCard, "[data-option]");
    expect(buttons.every((button) => button.classList.contains("koe-ui-button") && button.classList.contains("koe-thread-permission-option"))).toBe(true);
    expect(buttons.map((button) => button.dataset.variant)).toEqual(["primary", "default", "default"]);
    expect(buttons.map((button) => button.dataset.style)).toEqual(["primary", "plain", "reject"]);
    expect(one(permissionCard, ".koe-prompt-icon").getAttribute("data-icon")).toBe("exclamationmark.shield");
    // Only the shared icon set draws: no hand-made SVG and no own button class.
    expect(all(permissionCard, "svg").every((svg) => svg.classList.contains("koe-icon"))).toBe(true);
    expect(all(m.container, ".koe-prompt-button")).toEqual([]);

    const chat = css("../src/chat/chat.css");
    const tokens = css("../../shell/src/theme/tokens.css");
    const thread = rule(chat, ".koe-thread-permission");
    expect(thread).toMatch(/border:\s*1px solid color-mix\(in srgb, var\(--koe-system-orange\) 30%, transparent\)/);
    expect(thread).toMatch(/background:\s*color-mix\(in srgb, var\(--koe-system-orange\) 5%, var\(--koe-content-bg\)\)/);
    expect(thread).toMatch(/flex:\s*none/);
    expect(rule(chat, '.koe-thread-permission-option[data-style="reject"]')).toMatch(/color:\s*var\(--koe-system-red\)/);
    // The question keeps its floating card.
    expect(tokens).toMatch(/--koe-prompt-max-w:\s*400px;/);
    const cardRule = rule(chat, ".koe-prompt-card");
    expect(cardRule).toMatch(/max-width:\s*var\(--koe-prompt-max-w\)/);
    expect(cardRule).toMatch(/box-shadow:\s*var\(--koe-shadow-card\)/);
    expect(rule(chat, ".koe-chat-prompts")).toMatch(/align-items:\s*center/);
    expect(rule(chat, ".koe-prompt-choice")).toMatch(/border-radius:\s*var\(--koe-radius-pill\)/);
  });

  it("marks the option picked while its answer is on its way; options are the accent at 10 % with a 30 % border, hover and selection distinct", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, "own", KoeWire.upsert(waiting(2, question({ items: TWO_PARTS, index: 0 }))));
    expect(one(card(m, WEB, "question"), ".koe-prompt-icon").getAttribute("data-icon")).toBe("questionmark.bubble");
    expect(all(card(m, WEB, "question"), "[data-selected]")).toEqual([]);
    fireEvent.click(one(card(m, WEB, "question"), '[data-option="1"]'));
    await m.settle();
    expect(all(card(m, WEB, "question"), "[data-selected]").map((option) => option.dataset.option)).toEqual(["1"]);
    expect(one(card(m, WEB, "question"), '[data-option="1"]').getAttribute("aria-pressed")).toBe("true");
    // The next part has nothing picked.
    await emit(m, "own", KoeWire.upsert(waiting(3, question({ items: TWO_PARTS, index: 1 }))));
    expect(all(card(m, WEB, "question"), "[data-selected]")).toEqual([]);
    expect(questionAnswers(m)).toEqual([{ sessionId: S_WEB, requestId: requestIdOf("toolu_2"), questionIndex: 0, optionIndex: 1 }]);

    const chat = css("../src/chat/chat.css");
    const option = rule(chat, ".koe-prompt-option");
    expect(option).toMatch(/background-color:\s*color-mix\(in srgb, var\(--koe-accent\) 10%, transparent\)/);
    expect(option).toMatch(/border:\s*1px solid color-mix\(in srgb, var\(--koe-accent\) 30%, transparent\)/);
    const hover = rule(chat, ".koe-prompt-option:hover:not(:disabled)");
    const selected = rule(chat, ".koe-prompt-option[data-selected]");
    expect(hover).toMatch(/border-color/);
    expect(selected).toMatch(/background-color:\s*var\(--koe-selected\)/);
    expect(selected).not.toEqual(hover);
  });

  it("the compact card of «Te necesitan» has no frame, indent or fixed width, so it fits a 200 px sidebar", () => {
    const chat = css("../src/chat/chat.css");
    const inbox = css("../src/inbox/inbox.css");
    const compact = (selector: string) => rule(chat, `.koe-chat-prompts[data-density="compact"]${selector}`);
    expect(compact("")).toMatch(/padding:\s*0;/);
    expect(compact("")).toMatch(/overflow:\s*visible/);
    const compactCard = compact(" .koe-prompt-card");
    for (const declaration of [/max-width:\s*none/, /padding:\s*0;/, /border:\s*0;/, /box-shadow:\s*none/]) expect(compactCard).toMatch(declaration);
    // The buttons share the row and shrink (their labels truncate) instead of pushing it wider.
    expect(compact(" .koe-prompt-choice")).toMatch(/min-width:\s*0/);
    expect(rule(chat, ".koe-prompt-choice")).toMatch(/flex:\s*1 1 0/);
    expect(rule(chat, ".koe-prompt-option")).toMatch(/min-width:\s*0/);
    // No px of their own in the compact rules nor in the inline answer's frame: no 30 px name inset.
    const compactRules = chat.split("}").filter((block) => block.includes('[data-density="compact"]')).join("}");
    expect(compactRules).not.toMatch(/\d+px/);
    const inline = rule(inbox, ".koe-inbox-prompts");
    expect(inline).not.toMatch(/\d+px/);
    expect(inline).toMatch(/padding:\s*0 var\(--koe-space-5\)/);
  });
});
