/*
 * A session of an agent the app does not know, and the tool calls the engine approved on its own: the session is named by the catalogue (else its raw id) with its id's icon and never taken as
 * Claude Code; its chat, prompts and permission cards work as any other; a call approved on its own carries a mark
 * and no card, live, in history and on reconnect. Over the app's window with two fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, page, resultFields, requestIdOf } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type AgentProvider, type CatalogAgent, type ChatItem, type ChatTool, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_WEB, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { hasAgentTerminal, isClaudeCode, sessionAgent, sessionsFeature, toolApprovalKey } from "../src/index";
import { AGENT_ICONS, GENERIC_AGENT_ID, agentLogo } from "../src/agentLogos";
import { permission } from "./fixtures";

afterEach(cleanup);

const es = createTexts("es").t;

const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);

/** The icon of an agent without one of its own. */
const GENERIC = AGENT_ICONS.get(GENERIC_AGENT_ID)!;

/** web main, as the engine sends it, with `changes`. */
function web(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes };
}

/** web main as a session of the ACP agent `agent`, which has no terminal of its own. */
const acp = (rev: number, agent = "fake-acp", changes: Partial<Session> = {}): Session =>
  web(rev, { provider: "acp", agent, providerCapabilities: ["resume"], ...changes });

const catalogAgent = (id: string, name: string): CatalogAgent => ({
  id,
  name,
  provider: id === "claude_code" || id === "codex" || id === "opencode" ? id : "acp",
  origin: "included",
  installed: true,
  login: "ok",
});

async function mountWith(agents: CatalogAgent[] = []): Promise<Mounted> {
  const m = await mount({ features: [sessionsFeature], engines: await twoEngines() });
  m.engines.own.host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents }));
  return m;
}

async function open(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

async function upsert(m: Mounted, session: Session): Promise<void> {
  act(() => m.engines.own.link.current.emit(KoeWire.upsert(session)));
  await m.settle();
}

async function chatItem(m: Mounted, item: ChatItem): Promise<void> {
  act(() => m.engines.own.link.current.emit(KoeWire.chat(item)));
  await m.settle();
}

const chatOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(ref)}"]`);
/** The session's agent in the Agent tab's status bar (none for Claude Code's, the default). */
const agentChip = (m: Mounted): HTMLElement | null => m.container.querySelector('[data-field="session-agent"]');
/** The name the chip gives its agent. */
const agentName = (m: Mounted): string | undefined => agentChip(m)?.getAttribute("aria-label") ?? undefined;

/** A finished tool call of web main, approved on its own as `approval` says. */
function tool(id: string, ts: number, changes: Partial<ChatTool> = {}): ChatItem {
  return {
    ...KoeWire.item(id, 1, ts, "tool", { sessionId: S_WEB }),
    tool: { toolUseId: id, name: "Bash", state: "succeeded", detail: { primaryInfo: `ls ${id}` }, ...changes },
  };
}

/** Three calls the engine approved on its own and one whose card the user answered «always». */
const AUTO_CHAT: ChatItem[] = [
  KoeWire.userItem("u1", 1_000, "Lista los ficheros", { sessionId: S_WEB }),
  tool("t1", 1_001, { approval: "auto" }),
  tool("t2", 1_002, { approval: "auto" }),
  { ...KoeWire.permissionItem("t3", 1_003, 1, "allowed_always"), sessionId: S_WEB },
  tool("t3", 1_004),
  tool("t4", 1_005, { approval: "always" }),
  KoeWire.assistantItem("a1", 1_006, "Hecho. Son tres ficheros.\nNada más.", { sessionId: S_WEB }),
];

function expectOneAnswerAndThreeMarks(chat: HTMLElement): void {
  // The work thread folds the answered permission into its call's step: the option chosen, in grey beside the call.
  expect(all(chat, '[data-kind="permission"]')).toEqual([]);
  expect(textsOf(chat, '[data-step="t3"] .koe-thread-answer')).toEqual([es("always")]);
  const marks = all(chat, '[data-field="tool-approval"]');
  expect(marks.map((mark) => mark.closest<HTMLElement>("[data-entry]")?.dataset.entry)).toEqual(["t1", "t2", "t4"]);
  expect(marks.map((mark) => mark.getAttribute("aria-label"))).toEqual([es("tool_approved_automatically"), es("tool_approved_automatically"), es("tool_approved_always")]);
  expect(marks.every((mark) => mark.getAttribute("role") === "img" && mark.querySelector("svg") !== null)).toBe(true);
  // The answered call keeps its answer and has no mark.
  expect(one(chat, '[data-entry="t3"]').querySelector('[data-field="tool-approval"]')).toBeNull();
}

describe("AgentSessionsTest", () => {
  it("an agent the app does not know is named by the catalogue, else by its raw id, with its id's icon (the generic one without), and is never Claude Code", () => {
    const catalog = { agents: [catalogAgent("claude_code", "Claude Code"), catalogAgent("fake-acp", "Fake ACP")] };
    expect(sessionAgent(acp(1), catalog)).toEqual({ id: "fake-acp", name: "Fake ACP", icon: GENERIC });
    // Gone from the catalogue: its raw id.
    expect(sessionAgent(acp(1, "gemini"), catalog)).toEqual({ id: "gemini", name: "gemini", icon: agentLogo("gemini") });
    // A provider value this app does not know, before the catalogue arrives.
    const unknown = web(1, { provider: "grok-native" as AgentProvider });
    expect(sessionAgent(unknown, undefined)).toEqual({ id: "grok-native", name: "grok-native", icon: GENERIC });
    expect(isClaudeCode(unknown)).toBe(false);
    expect(hasAgentTerminal(unknown)).toBe(false);
    // The native ones keep the app's name and icon.
    expect(sessionAgent(web(1, { provider: "codex" }), undefined)).toEqual({ id: "codex", nameKey: "provider_codex", icon: agentLogo("codex") });
    expect(isClaudeCode(web(1, { provider: "claude_code" }))).toBe(true);
    expect(isClaudeCode(web(1, { kind: "shell" }))).toBe(false);
  });

  it("the agent terminal is decided by agent_terminal, and only Claude Code has one before the session is described", () => {
    expect(hasAgentTerminal(web(1, { provider: "claude_code", providerCapabilities: ["pty_terminal", "agent_terminal"] }))).toBe(true);
    expect(hasAgentTerminal(web(1, { provider: "opencode", providerCapabilities: ["agent_terminal"] }))).toBe(true);
    // An agent with a pty but no agent terminal works in chat only.
    expect(hasAgentTerminal(web(1, { provider: "opencode", providerCapabilities: ["pty_terminal"] }))).toBe(false);
    // Not described yet: only Claude Code has one, as on the Mac and Android.
    expect(hasAgentTerminal(web(1, { provider: "claude_code" }))).toBe(true);
    expect(hasAgentTerminal(web(1, { provider: "codex" }))).toBe(false);
    expect(hasAgentTerminal(acp(1, "fake-acp", { providerCapabilities: ["ask_user_question"] }))).toBe(false);
    expect(hasAgentTerminal(web(1, { kind: "shell", providerCapabilities: ["agent_terminal"] }))).toBe(false);
    expect(hasAgentTerminal(acp(1))).toBe(false);
    expect(hasAgentTerminal(web(1, { kind: "shell" }))).toBe(false);
  });

  it("the status bar names an ACP session's agent by the catalogue with the generic icon, and none for Claude Code's", async () => {
    const m = await mountWith([catalogAgent("claude_code", "Claude Code"), catalogAgent("fake-acp", "Fake ACP")]);
    await open(m, WEB);
    expect(agentChip(m)).toBeNull();

    await upsert(m, acp(2));
    expect(agentName(m)).toBe(es("session_agent", "Fake ACP"));
    expect(agentChip(m)?.querySelector(".koe-icon-light")?.getAttribute("src")).toBe(GENERIC.image);
    // The session stays in the app's state, in its project, as any other.
    expect(m.app.client.state.value.engines.find((engine) => engine.engineId === OWN_ENGINE_ID)?.state.sessions.get(S_WEB)?.projectId).toBe(P_WEB);

    // An agent the engine no longer announces: its raw id.
    await upsert(m, acp(3, "gone-agent"));
    expect(agentName(m)).toBe(es("session_agent", "gone-agent"));
    expect(agentChip(m)?.querySelector(".koe-icon-light")?.getAttribute("src")).toBe(GENERIC.image);
  });

  it("a native agent the catalogue does not list is named by the app, and an unknown one by its raw id", async () => {
    const m = await mountWith();
    await open(m, WEB);
    await upsert(m, web(2, { provider: "codex" }));
    expect(agentName(m)).toBe(es("session_agent", es("provider_codex")));
    await upsert(m, web(3, { provider: "mystery" as AgentProvider }));
    expect(agentName(m)).toBe(es("session_agent", "mystery"));
    expect(agentChip(m)?.querySelector(".koe-icon-light")?.getAttribute("src")).toBe(GENERIC.image);
  });

  it("an ACP session's chat takes prompts and shows the answer, and its permission card answers as Claude Code's", async () => {
    const m = await mountWith([catalogAgent("fake-acp", "Fake ACP")]);
    await upsert(m, acp(2));
    await open(m, WEB);
    const chat = chatOf(m, WEB);
    const input = one(m.container, "textarea") as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: "hola" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend).sessionId)).toEqual([S_WEB]);

    await chatItem(m, KoeWire.assistantItem("a1", Date.now() + 1_000, "Hola desde Fake ACP", { sessionId: S_WEB }));
    expect(textsOf(chat, '[data-kind="assistant"] .koe-markdown')).toEqual(["Hola desde Fake ACP"]);

    await upsert(m, acp(3, "fake-acp", { activity: "waiting_permission", pendingPermission: permission({ tool: "Bash", toolUseId: "toolu_acp", message: "ls" }) }));
    // The card is in the thread (the thread replaced the floating card); the engine gave no options: Permitir first.
    const card = one(chatOf(m, WEB), '.koe-chat-list .koe-thread-permission[data-prompt="permission"]');
    fireEvent.click(one(card, '[data-kind="allow_once"]'));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.PermissionAnswer).map((call) => call.paramsOf(RpcMethods.PermissionAnswer))).toEqual([
      { sessionId: S_WEB, requestId: requestIdOf("toolu_acp"), decision: "allow", optionId: "allow_once" },
    ]);
  });

  it("N calls approved on their own and 1 answered permission: its answer on its call and N marks, in history and live", async () => {
    const m = await mountWith([catalogAgent("fake-acp", "Fake ACP")]);
    await upsert(m, acp(2, "fake-acp", { status: "stopped" }));
    m.engines.own.host.history = (sessionId) => (sessionId === S_WEB ? page(AUTO_CHAT) : page([]));
    await open(m, WEB);
    expectOneAnswerAndThreeMarks(chatOf(m, WEB));

    // Live: one more call approved on its own adds a mark and no answer.
    await chatItem(m, tool("t5", Date.now() + 1_000, { approval: "auto" }));
    expect(all(chatOf(m, WEB), '[data-step="t3"] .koe-thread-answer')).toHaveLength(1);
    expect(all(chatOf(m, WEB), '[data-field="tool-approval"]')).toHaveLength(4);

    // On reconnect the chat is recovered the same.
    act(() => m.engines.own.link.drop());
    act(() => void m.engines.own.link.connect());
    await m.settle();
    expect(all(chatOf(m, WEB), '[data-step="t3"] .koe-thread-answer')).toHaveLength(1);
    expect(all(chatOf(m, WEB), '[data-field="tool-approval"]')).toHaveLength(4);
  });

  it("a call with no approval has no mark; a value the app does not know is still a mark", () => {
    expect(toolApprovalKey(undefined)).toBeNull();
    expect(toolApprovalKey("auto")).toBe("tool_approved_automatically");
    expect(toolApprovalKey("always")).toBe("tool_approved_always");
    expect(toolApprovalKey("by_policy" as ChatTool["approval"])).toBe("tool_approved_automatically");
  });
});
