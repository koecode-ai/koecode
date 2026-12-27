/*
 * Settings › Agentes' model: the page from the catalogue and the engine's settings, the mode and model
 * fields, the locks, «Añadir agente» and each write against a scripted engine. Nothing is kept
 * in the app: every value comes from the engine.
 */
import { CallError } from "@koe/koewire-client";
import { ActionResult } from "@koe/state";
import { type AgentConfig, type AgentSettings, type CatalogAgent, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { AGENT_ICONS, GENERIC_AGENT_ID } from "../src/agentLogos";
import {
  type AgentCatalog,
  type AgentOption,
  AgentSettingsModel,
  addAgentParams,
  agentEntry,
  agentOptions,
  agentSettingsHeld,
  agentsPage,
  chosenMode,
  chosenModel,
  modeChoices,
  modelChoices,
  newSessionLock,
  planAgentChoices,
  plansLock,
  sessionAgentForm,
  sessionAgentChoices,
  shownAgents,
  splitCommand,
} from "../src/index";

function agent(id: string, more: Partial<CatalogAgent> = {}): CatalogAgent {
  return { id, name: id, provider: "acp", origin: "included", installed: true, login: "ok", ...more };
}

const CATALOG: AgentCatalog = {
  agents: [
    agent("claude_code", { name: "Claude Code", provider: "claude_code", permissionModes: ["default", "acceptEdits", "autoMode", "bypassPermissions", "plan"] }),
    agent("codex", { name: "Codex", provider: "codex", permissionModes: ["plan", "autoMode", "bypassPermissions"], defaultPermissionMode: "autoMode", models: [{ value: "gpt-5", displayName: "GPT-5" }] }),
    agent("opencode", { name: "OpenCode", provider: "opencode", permissionModes: ["plan", "autoMode", "bypassPermissions"] }),
    agent("user-fake-acp", { name: "Fake ACP", origin: "user", command: "fake-acp", args: ["--acp"], permissionModes: ["autoMode", "brandNewMode" as never] }),
    agent("gemini", { name: "Gemini CLI", installed: false, preview: true }),
    agent("grok", { name: "Grok", login: "required" }),
  ],
};

function config(id: string, more: Partial<AgentConfig> = {}): AgentConfig {
  return { id, newSession: true, plans: true, ...more };
}

function settings(more: Partial<AgentSettings> = {}): AgentSettings {
  return {
    sessionAgent: "claude_code",
    planAgent: "claude_code",
    coAuthorship: true,
    agents: [
      config("claude_code", { effectivePermissionMode: "default" }),
      config("codex", { effectivePermissionMode: "autoMode" }),
      config("opencode", {}),
      config("user-fake-acp", { plans: false }),
      config("gemini"),
      config("grok"),
    ],
    ...more,
  };
}

/** An engine that answers each call with the next scripted result and records what it was sent. */
class ScriptedEngine {
  readonly sent: { method: string; params: unknown }[] = [];
  private readonly answers: (() => ActionResult<unknown> | Promise<ActionResult<unknown>>)[] = [];

  answer(result: () => ActionResult<unknown> | Promise<ActionResult<unknown>>): void {
    this.answers.push(result);
  }

  request<P, R>(_engineId: string, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>> {
    this.sent.push({ method: method.name, params });
    const next = this.answers.shift();
    return Promise.resolve(next === undefined ? ActionResult.done({} as R) : (next() as ActionResult<R>));
  }
}

const refused = (detail?: { code: string; text: string }): ActionResult<never> =>
  ActionResult.failed(CallError.remote("agents.update_settings", { code: "invalid_params", message: "no", ...(detail === undefined ? {} : { detail }) }));

describe("the page", () => {
  it("opens on the engine's default agent, the others below in the catalogue's order", () => {
    const page = agentsPage(CATALOG, settings());
    expect(page.current?.agent.id).toBe("claude_code");
    expect(page.current?.sessionDefault).toBe(true);
    expect(page.detected.map((e) => e.agent.id)).toEqual(["claude_code", "codex", "opencode", "user-fake-acp"]);
    expect(page.more.map((e) => e.agent.id)).toEqual(["gemini", "grok"]);
    const statuses = Object.fromEntries([...page.detected, ...page.more].map((e) => [e.agent.id, e.status]));
    expect(statuses).toEqual({ claude_code: "available", codex: "available", opencode: "available", "user-fake-acp": "available", grok: "signed_out", gemini: "not_installed" });
    expect(page.detected.find((e) => e.agent.id === "user-fake-acp")?.userAdded).toBe(true);
    expect(page.detected.find((e) => e.agent.id === "user-fake-acp")?.icon).toEqual(AGENT_ICONS.get(GENERIC_AGENT_ID));
  });

  it("follows the engine's default agent, a new one too, with no list of its own", () => {
    const page = agentsPage(CATALOG, settings({ sessionAgent: "user-fake-acp", sessionAgentSaved: true }));
    expect(page.current?.agent.name).toBe("Fake ACP");
    expect(page.detected.map((e) => e.agent.id)).toContain("claude_code");
  });

  it("has no default agent when the engine found none installed, and does not pick one", () => {
    const none: AgentCatalog = { agents: CATALOG.agents.map((a) => ({ ...a, installed: false })) };
    const page = agentsPage(none, settings());
    expect(page.current).toBeUndefined();
    expect(page.more).toHaveLength(6);
  });

  it("does not head the page with an installed default the engine cannot run, unless it was saved", () => {
    const old: AgentCatalog = { agents: CATALOG.agents.map((a) => (a.id === "claude_code" ? { ...a, unavailable: { code: "x", text: "too old" } } : a)) };
    expect(agentsPage(old, settings()).current).toBeUndefined();
    expect(agentsPage(old, settings({ sessionAgentSaved: true })).current?.status).toBe("unavailable");
  });

  it("keeps a saved default agent that is no longer installed", () => {
    const gone: AgentCatalog = { agents: CATALOG.agents.map((a) => (a.id === "codex" ? { ...a, installed: false } : a)) };
    expect(agentsPage(gone, settings({ sessionAgent: "codex", sessionAgentSaved: true })).current?.status).toBe("not_installed");
  });

  it("holds the settings from agents.settings and replaces them with agents.settings_changed", () => {
    const first = agentSettingsHeld.fromResult({ settings: settings() }, "engine");
    const next = settings({ coAuthorship: false });
    expect(agentSettingsHeld.reduce?.(first, { message: { type: "agents.settings_changed", settings: next } } as never, "engine")).toBe(next);
    expect(agentSettingsHeld.reduce?.(first, { message: { type: "agents.changed", agents: [] } } as never, "engine")).toBeNull();
    expect(agentSettingsHeld.method).toBe(RpcMethods.AgentsSettings);
  });
});

describe("modes and models", () => {
  it("lists the catalogue's modes and marks the one the engine saved", () => {
    const codex = agentEntry(CATALOG, settings(), "codex")!;
    expect(modeChoices(codex).map((c) => c.mode)).toEqual(["plan", "autoMode", "bypassPermissions"]);
    expect(chosenMode(codex)).toBe("autoMode");
    const saved = agentEntry(CATALOG, settings({ agents: [config("codex", { permissionMode: "plan", effectivePermissionMode: "plan" })] }), "codex")!;
    expect(chosenMode(saved)).toBe("plan");
  });

  it("keeps a mode it does not know, and a saved one no longer offered marked as such", () => {
    const fake = agentEntry(CATALOG, settings(), "user-fake-acp")!;
    expect(modeChoices(fake).map((c) => c.mode)).toEqual(["autoMode", "brandNewMode"]);
    const stale = agentEntry(CATALOG, settings({ agents: [config("opencode", { permissionMode: "acceptEdits" })] }), "opencode")!;
    expect(modeChoices(stale).at(-1)).toEqual({ mode: "acceptEdits", offered: false });
    expect(chosenMode(stale)).toBe("acceptEdits");
  });

  it("offers «El del agente» and the announced models, and no field without models", () => {
    const codex = agentEntry(CATALOG, settings(), "codex")!;
    expect(modelChoices(codex).map((c) => c.value)).toEqual([null, "gpt-5"]);
    expect(chosenModel(codex)).toBeNull();
    expect(modelChoices(agentEntry(CATALOG, settings(), "opencode")!)).toEqual([]);
    const stale = agentEntry(CATALOG, settings({ agents: [config("codex", { model: "gpt-4" })] }), "codex")!;
    expect(modelChoices(stale).at(-1)).toEqual({ value: "gpt-4", offered: false });
  });
});

describe("locks and common choices", () => {
  it("does not let the default agents leave «Nueva sesión» or plans", () => {
    const claude = agentEntry(CATALOG, settings(), "claude_code")!;
    expect(newSessionLock(claude)).toBe("session_default");
    expect(plansLock(claude)).toBe("plan_default");
    expect(newSessionLock(agentEntry(CATALOG, settings(), "codex")!)).toBeNull();
    expect(plansLock(agentEntry(CATALOG, settings(), "codex")!)).toBeNull();
  });

  it("locks plans off for an agent that cannot run unattended", () => {
    expect(plansLock(agentEntry(CATALOG, settings(), "user-fake-acp")!)).toBe("no_plans");
    const chosenOff = settings({ agents: [config("user-fake-acp", { plans: false, plansSaved: true })] });
    expect(plansLock(agentEntry(CATALOG, chosenOff, "user-fake-acp")!)).toBeNull();
  });

  it("offers installed agents shown in «Nueva sesión» as default of sessions, and agents allowed in plans for plans", () => {
    const s = settings({ agents: [...settings().agents.filter((c) => c.id !== "codex"), config("codex", { newSession: false })] });
    expect(sessionAgentChoices(CATALOG, s).map((e) => e.agent.id)).toEqual(["claude_code", "opencode", "user-fake-acp", "grok"]);
    expect(planAgentChoices(CATALOG, s).map((e) => e.agent.id)).toEqual(["claude_code", "codex", "opencode", "gemini", "grok"]);
  });
});

describe("«Añadir agente»", () => {
  it("splits the command honouring quotes, without expanding anything", () => {
    expect(splitCommand("qwen --acp")).toEqual({ command: "qwen", args: ["--acp"] });
    expect(splitCommand('my-agent --profile "work dev"')).toEqual({ command: "my-agent", args: ["--profile", "work dev"] });
    expect(splitCommand("a 'b c' $HOME ~/x *")).toEqual({ command: "a", args: ["b c", "$HOME", "~/x", "*"] });
    expect(splitCommand('a ""')).toEqual({ command: "a", args: [""] });
    expect(splitCommand("   ")).toBeNull();
  });

  it("sends nothing while the name or the command is empty", () => {
    expect(addAgentParams("", "qwen --acp")).toBeNull();
    expect(addAgentParams("Qwen Code", " ")).toBeNull();
    expect(addAgentParams(" Qwen Code ", "qwen --acp")).toEqual({ name: "Qwen Code", command: "qwen", args: ["--acp"] });
    expect(addAgentParams("Solo", "solo")).toEqual({ name: "Solo", command: "solo" });
  });
});

describe("the writes", () => {
  it("sends each agent value and each common value as agents.update_settings", async () => {
    const engine = new ScriptedEngine();
    const model = new AgentSettingsModel(engine, "e1");
    const held = settings();
    await model.changeAgent("codex", { field: "permission_mode", value: "plan" }, held);
    await model.changeAgent("codex", { field: "model", value: "gpt-5" }, held);
    await model.changeAgent("codex", { field: "model", value: null }, held);
    await model.changeAgent("codex", { field: "new_session", value: false }, held);
    await model.changeAgent("brand-new", { field: "plans", value: false }, held);
    await model.changeCommon({ field: "start_on_use", value: false }, held);
    await model.changeCommon({ field: "session_agent", value: "codex" }, held);
    await model.changeCommon({ field: "plan_agent", value: "opencode" }, held);
    await model.changeCommon({ field: "co_authorship", value: false }, held);
    expect(engine.sent.every((s) => s.method === "agents.update_settings")).toBe(true);
    expect(engine.sent.map((s) => s.params)).toEqual([
      { agents: [{ id: "codex", permissionMode: "plan" }] },
      { agents: [{ id: "codex", model: "gpt-5" }] },
      { agents: [{ id: "codex", reset: ["model"] }] },
      { agents: [{ id: "codex", newSession: false }] },
      { agents: [{ id: "brand-new", plans: false }] },
      { startOnUse: false },
      { sessionAgent: "codex" },
      { planAgent: "opencode" },
      { coAuthorship: false },
    ]);
  });

  it("paints the answer until the engine's event moves the held settings on", async () => {
    const engine = new ScriptedEngine();
    const model = new AgentSettingsModel(engine, "e1");
    const held = settings();
    const answered = settings({ agents: [config("codex", { permissionMode: "plan", effectivePermissionMode: "plan" })] });
    engine.answer(() => ActionResult.done({ settings: answered, changed: true }));
    await model.changeAgent("codex", { field: "permission_mode", value: "plan" }, held);
    expect(model.settings(held)).toBe(answered);
    const fromEvent = settings({ coAuthorship: false });
    expect(model.settings(fromEvent)).toBe(fromEvent);
  });

  it("shows the value while in flight, and the engine's again with the reason when refused", async () => {
    const engine = new ScriptedEngine();
    const model = new AgentSettingsModel(engine, "e1");
    let release!: (r: ActionResult<unknown>) => void;
    engine.answer(() => new Promise((resolve) => (release = resolve)));
    const write = model.changeAgent("codex", { field: "permission_mode", value: "bypassPermissions" }, settings());
    expect(model.shown("codex/permission_mode", "autoMode")).toBe("bypassPermissions");
    release(refused({ code: "agent_settings_invalid", text: "Codex does not offer that mode" }));
    const problem = await write;
    expect(problem).toEqual({ kind: "failed", code: "invalid_params", detail: { code: "agent_settings_invalid", text: "Codex does not offer that mode" } });
    expect(model.shown("codex/permission_mode", "autoMode")).toBe("autoMode");
    expect(model.view.value.problem).toEqual(problem);
    model.dismissProblem();
    expect(model.view.value.problem).toBeNull();
  });

  it("lets the last of two writes of a control win", async () => {
    const engine = new ScriptedEngine();
    const model = new AgentSettingsModel(engine, "e1");
    const releases: ((r: ActionResult<unknown>) => void)[] = [];
    engine.answer(() => new Promise((resolve) => releases.push(resolve)));
    engine.answer(() => new Promise((resolve) => releases.push(resolve)));
    const first = model.changeCommon({ field: "co_authorship", value: false }, settings());
    const second = model.changeCommon({ field: "co_authorship", value: true }, settings());
    releases[1]!(ActionResult.done({ settings: settings(), changed: true }));
    await second;
    releases[0]!(refused());
    await first;
    expect(model.view.value.pending.size).toBe(0);
    expect(model.view.value.problem).toBeNull();
  });

  it("says not connected when the engine is away, and the control keeps the engine's value", async () => {
    const engine = new ScriptedEngine();
    const model = new AgentSettingsModel(engine, "e1");
    engine.answer(() => ActionResult.notConnected);
    expect(await model.changeCommon({ field: "co_authorship", value: false }, settings())).toEqual({ kind: "not_connected" });
    expect(model.shown("co_authorship", true)).toBe(true);
  });

  it("adds and removes an agent with the engine's calls, and brings back the engine's detail", async () => {
    const engine = new ScriptedEngine();
    const model = new AgentSettingsModel(engine, "e1");
    expect(await model.addAgent("Qwen Code", "qwen --acp")).toBeNull();
    engine.answer(() => refused({ code: "agent_add_launcher", text: "npx is a launcher" }));
    expect(await model.addAgent("Bad", "npx something")).toEqual({ kind: "failed", code: "invalid_params", detail: { code: "agent_add_launcher", text: "npx is a launcher" } });
    expect(await model.addAgent("", "x")).toBeNull();
    expect(await model.removeAgent("user-qwen-code")).toBeNull();
    expect(engine.sent).toEqual([
      { method: "agents.add", params: { name: "Qwen Code", command: "qwen", args: ["--acp"] } },
      { method: "agents.add", params: { name: "Bad", command: "npx", args: ["something"] } },
      { method: "agents.remove", params: { id: "user-qwen-code" } },
    ]);
  });
});

describe("«Nueva sesión» with the settings", () => {
  const options = (): AgentOption[] => agentOptions(CATALOG);

  it("offers the one enabled agent, and shows it", () => {
    const onlyClaude = settings({ agents: CATALOG.agents.map((a) => config(a.id, { newSession: a.id === "claude_code" })) });
    const form = sessionAgentForm(options(), onlyClaude, "claude_code", {});
    expect(form.offered.map((o) => o.id)).toEqual(["claude_code"]);
    expect(form.agent?.id).toBe("claude_code");
  });

  it("shows the default agent and hides the hidden ones", () => {
    const b = settings({ sessionAgent: "user-fake-acp", sessionAgentSaved: true, agents: [config("codex", { newSession: false })] });
    const shown = shownAgents(options(), b);
    expect(shown.map((o) => o.id)).not.toContain("codex");
    expect(sessionAgentForm(options(), b, "user-fake-acp", {}).agent?.id).toBe("user-fake-acp");
    // Only the installed ones: the rest are in Settings › Agents.
    expect(shown.map((o) => o.id)).toEqual(["claude_code", "opencode", "user-fake-acp", "grok"]);
  });

  it("lists every installed agent without settings", () => {
    expect(shownAgents(options(), undefined).map((o) => o.id)).toEqual(options().filter((o) => o.status !== "not_installed").map((o) => o.id));
    expect(shownAgents(options(), undefined).length).toBeLessThan(options().length);
    expect(sessionAgentForm(options(), undefined, "claude_code", {}).agent?.id).toBe("claude_code");
  });
});
