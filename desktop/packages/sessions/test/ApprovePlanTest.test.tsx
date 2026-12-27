/*
 * «Approve the plan and continue» in the chat: only in an idle session in mode plan whose agent changes its mode while open, never Claude Code nor Koe;
 * it sends `session.set_permission_mode` with the agent's default mode (or `default` when that is plan) and
 * `continue`, and an engine refusal is said in the user's language. Over the app's window with two fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { refKey, sessionRef } from "@koe/state";
import { FakeRpcError, KoeWire, KoeWireFixtures, resultFields } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type AgentSettings, type CatalogAgent, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_WEB, S_WEB, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { agentAnswered, approvePlanMode } from "../src/chat/approvePlanMode";
import type { ChatEntry } from "@koe/state";
import { sessionsFeature } from "../src/index";

afterEach(cleanup);

const es = createTexts("es").t;
const M = RpcMethods;
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);

/** web main as a Codex session idle in plan mode that can leave it while open. */
function codexInPlan(rev: number, changes: Partial<Session> = {}): Session {
  return {
    ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }),
    provider: "codex",
    status: "running",
    activity: "idle",
    permissionMode: "plan",
    providerCapabilities: ["resume", "permission_mode_switch"],
    ...changes,
  };
}

const catalogAgent = (id: string, more: Partial<CatalogAgent> = {}): CatalogAgent => ({
  id,
  name: id,
  provider: id === "claude_code" || id === "codex" || id === "opencode" ? id : "acp",
  origin: "included",
  installed: true,
  login: "ok",
  ...more,
});

describe("approvePlanMode: when the chat offers «Approve the plan and continue»", () => {
  const catalog = { agents: [catalogAgent("codex", { defaultPermissionMode: "autoMode" }), catalogAgent("gemini", { defaultPermissionMode: "plan" })] };

  it("an idle Codex session in plan asks for its agent's default mode", () => {
    expect(approvePlanMode(codexInPlan(1), catalog, undefined)).toBe("autoMode");
    expect(approvePlanMode(codexInPlan(1), undefined, undefined)).toBe("default");
  });

  it("the agent settings' default wins over the catalogue's, and plan becomes default", () => {
    const settings = { sessionAgent: "codex", planAgent: "codex", coAuthorship: true, agents: [{ id: "codex", newSession: true, plans: true, effectivePermissionMode: "bypassPermissions" }] } as AgentSettings;
    expect(approvePlanMode(codexInPlan(1), catalog, settings)).toBe("bypassPermissions");
    const gemini = codexInPlan(1, { provider: "acp", agent: "gemini" });
    expect(approvePlanMode(gemini, catalog, undefined)).toBe("default");
  });

  it("not offered in Claude Code, Koe, another mode, without the switch, or while busy", () => {
    expect(approvePlanMode(codexInPlan(1, { provider: "claude_code" }), catalog, undefined)).toBeNull();
    expect(approvePlanMode(codexInPlan(1, { role: "orchestrator" }), catalog, undefined)).toBeNull();
    expect(approvePlanMode(codexInPlan(1, { permissionMode: "autoMode" }), catalog, undefined)).toBeNull();
    expect(approvePlanMode(codexInPlan(1, { providerCapabilities: ["resume"] }), catalog, undefined)).toBeNull();
    expect(approvePlanMode(codexInPlan(1, { activity: "working" }), catalog, undefined)).toBeNull();
    expect(approvePlanMode(codexInPlan(1, { status: "stopped" }), catalog, undefined)).toBeNull();
    expect(approvePlanMode(codexInPlan(1, { kind: "shell" }), catalog, undefined)).toBeNull();
  });
});

async function mountWith(session: Session): Promise<Mounted> {
  const m = await mount({ features: [sessionsFeature], engines: await twoEngines() });
  m.engines.own.host.handlers.set(M.AgentsList.name, () => resultFields(M.AgentsList, { agents: [catalogAgent("codex", { defaultPermissionMode: "autoMode" })] }));
  m.engines.own.host.handlers.set(M.SessionSetPermissionMode.name, () => resultFields(M.SessionSetPermissionMode, { changed: true }));
  await upsert(m, session);
  act(() => m.app.navigation.select(WEB));
  await m.settle();
  await answer(m);
  return m;
}

/** The agent's answer to the session's prompt: its plan. */
async function answer(m: Mounted, at = Date.now() + 1_000): Promise<void> {
  act(() => m.engines.own.link.current.emit(KoeWire.chat(KoeWire.assistantItem(`a${at}`, at, "The plan", { sessionId: S_WEB }))));
  await m.settle();
}

async function upsert(m: Mounted, session: Session): Promise<void> {
  act(() => m.engines.own.link.current.emit(KoeWire.upsert(session)));
  await m.settle();
}

const card = (m: Mounted): HTMLElement | null => m.container.querySelector(`.koe-chat[data-ref="${refKey(WEB)}"] [data-prompt="plan"]`);
const sent = (m: Mounted) => m.engines.own.host.callsOf(M.SessionSetPermissionMode).map((call) => call.paramsOf(M.SessionSetPermissionMode));

describe("«Approve the plan and continue» in the chat", () => {
  it("only once the agent answered the newest prompt", () => {
    const at = (kind: "user" | "assistant", n: number) => ({ id: `${kind}${n}`, sessionId: S_WEB, rev: n, ts: n, kind, text: "x" }) as ChatEntry;
    expect(agentAnswered([])).toBe(false);
    expect(agentAnswered([at("user", 1)])).toBe(false);
    expect(agentAnswered([at("user", 1), at("assistant", 2)])).toBe(true);
    expect(agentAnswered([at("user", 1), at("assistant", 2), at("user", 3)])).toBe(false);
  });

  it("shows in an idle Codex session in plan, sends its agent's default mode with continue, and goes when the mode changes", async () => {
    const m = await mountWith(codexInPlan(10));
    const shown = card(m);
    expect(shown).not.toBeNull();
    expect(shown!.textContent).toContain(es("plan_mode_card_title"));
    const button = one(shown!, '[data-action="approve-plan"]');
    expect(button.textContent).toBe(es("chat_approve_plan"));
    fireEvent.click(button);
    await m.settle();
    expect(sent(m)).toEqual([{ sessionId: S_WEB, permissionMode: "autoMode", continue: true }]);
    await upsert(m, codexInPlan(11, { permissionMode: "autoMode", activity: "working" }));
    expect(card(m)).toBeNull();
  });

  it("an engine refusal is said in the user's language and the card stays", async () => {
    const m = await mountWith(codexInPlan(10));
    m.engines.own.host.handlers.set(M.SessionSetPermissionMode.name, () => {
      throw new FakeRpcError("conflict", "busy", { detail: { code: "session_mode_busy", text: "Wait until the session is idle to change its mode" } });
    });
    fireEvent.click(one(card(m)!, '[data-action="approve-plan"]'));
    await m.settle();
    expect(sent(m)).toEqual([{ sessionId: S_WEB, permissionMode: "autoMode", continue: true }]);
    expect(textsOf(m.container, ".koe-notice-text")).toEqual(["Espera a que la sesión esté parada para cambiar su modo"]);
    expect(card(m)).not.toBeNull();
    expect(one(card(m)!, '[data-action="approve-plan"]').hasAttribute("disabled")).toBe(false);
  });

  it("not in a session that is working, in Claude Code, or in Koe", async () => {
    const m = await mountWith(codexInPlan(10, { activity: "working" }));
    expect(card(m)).toBeNull();
    await upsert(m, codexInPlan(11, { provider: "claude_code", providerCapabilities: ["resume", "agent_terminal"] }));
    expect(card(m)).toBeNull();
    await upsert(m, codexInPlan(12, { role: "orchestrator" }));
    expect(card(m)).toBeNull();
  });
});
