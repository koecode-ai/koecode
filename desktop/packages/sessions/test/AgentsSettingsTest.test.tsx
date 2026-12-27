/*
 * Settings › Agents on the desktop: independently expandable rows, each change goes to the engine and the page paints what it
 * answers, and the states offline or read only. Over the app's window with two
 * fake engines.
 */
import { FakeRpcError, KoeWire, resultFields } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type AgentConfig, type AgentSettings, type CatalogAgent, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, all, mount, one, twoEngines } from "../../shell/test/support";
import { AGENT_DEFAULTS_SECTION_ID, CO_AUTHORSHIP_SECTION_ID, agentDefaultsSection, coAuthorshipSection, sessionsFeature } from "../src/index";
import { optionsOf, pickOption, selectValue } from "./selects";

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

const es = createTexts("es").t;
const M = RpcMethods;

function agent(id: string, name: string, more: Partial<CatalogAgent> = {}): CatalogAgent {
  return { id, name, provider: "acp", origin: "included", installed: true, login: "ok", ...more };
}

const CATALOG: CatalogAgent[] = [
  agent("claude_code", "Claude Code", { version: "2.1.340", provider: "claude_code", permissionModes: ["default", "acceptEdits", "autoMode", "bypassPermissions", "plan"], autoKind: "classifier" }),
  agent("codex", "Codex", {
    provider: "codex",
    permissionModes: ["plan", "autoMode", "bypassPermissions"],
    defaultPermissionMode: "autoMode",
    models: [{ value: "gpt-5", displayName: "GPT-5" }],
    limitations: { code: "unknown_code", text: "No images in prompts." },
  }),
  agent("opencode", "OpenCode", { provider: "opencode", permissionModes: ["plan", "autoMode", "bypassPermissions"], autoKind: "rules" }),
  agent("user-fake-acp", "Fake ACP", { origin: "user", command: "fake-acp", permissionModes: ["autoMode", "brandNewMode" as never] }),
  agent("gemini", "Gemini CLI", { installed: false, preview: true }),
  agent("grok", "Grok", { login: "required" }),
];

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
      config("user-fake-acp"),
      config("gemini"),
      config("grok"),
    ],
    ...more,
  };
}

/** `c` without its saved effort when `reset` (the engine's `reset: ["effort"]`). */
function withoutEffort(c: AgentConfig, reset: boolean): AgentConfig {
  if (!reset) return c;
  const { effort: _effort, effectiveEffort: _effective, ...rest } = c;
  return rest;
}

/** Two engines whose own one has `catalog` and `saved`, the window open on Settings › Agentes. */
async function rig(o: { catalog?: CatalogAgent[]; saved?: AgentSettings; remote?: boolean } = {}): Promise<
  Mounted & { saved: { value: AgentSettings }; catalog: { value: CatalogAgent[] } }
> {
  const engines = await twoEngines();
  const saved = { value: o.saved ?? settings() };
  const catalog = { value: o.catalog ?? CATALOG };
  const host = engines.own.host;
  host.handlers.set(M.AgentsList.name, () => resultFields(M.AgentsList, { agents: catalog.value }));
  host.handlers.set(M.AgentsSettings.name, () => resultFields(M.AgentsSettings, { settings: saved.value }));
  host.handlers.set(M.AgentsUpdateSettings.name, () => {
    const calls = host.callsOf(M.AgentsUpdateSettings);
    const params = calls[calls.length - 1]!.paramsOf(M.AgentsUpdateSettings);
    const update = params.agents?.[0];
    saved.value = {
      ...saved.value,
      ...(params.sessionAgent === undefined ? {} : { sessionAgent: params.sessionAgent, sessionAgentSaved: true }),
      ...(params.planAgent === undefined ? {} : { planAgent: params.planAgent, planAgentSaved: true }),
      ...(params.coAuthorship === undefined ? {} : { coAuthorship: params.coAuthorship, coAuthorshipSaved: true }),
    };
    if (update !== undefined) {
      saved.value = {
        ...saved.value,
        agents: saved.value.agents.map((c) => withoutEffort(c, c.id === update.id && update.reset?.includes("effort") === true)).map((c) =>
          c.id !== update.id
            ? c
            : {
                ...c,
                ...(update.permissionMode === undefined ? {} : { permissionMode: update.permissionMode }),
                ...(update.model === undefined ? {} : { model: update.model }),
                ...(update.effort === undefined ? {} : { effort: update.effort, effectiveEffort: update.effort }),
                ...(update.newSession === undefined ? {} : { newSession: update.newSession, newSessionSaved: true }),
                ...(update.plans === undefined ? {} : { plans: update.plans, plansSaved: true }),
              },
        ),
      };
    }
    return resultFields(M.AgentsUpdateSettings, { settings: saved.value, changed: true });
  });
  // `agents.add` and `agents.remove` change the catalogue and the engine announces it (`agents.changed`).
  const announce = () => engines.own.link.current.emit(KoeWire.event({ type: "agents.changed", agents: catalog.value }));
  host.handlers.set(M.AgentsAdd.name, () => {
    const calls = host.callsOf(M.AgentsAdd);
    const params = calls[calls.length - 1]!.paramsOf(M.AgentsAdd);
    const added = agent(`user-${params.name.toLowerCase().replace(/\s+/g, "-")}`, params.name, { origin: "user", command: params.command, ...(params.args === undefined ? {} : { args: params.args }) });
    catalog.value = [...catalog.value, added];
    saved.value = { ...saved.value, agents: [...saved.value.agents, config(added.id)] };
    queueMicrotask(announce);
    return resultFields(M.AgentsAdd, { agent: added });
  });
  host.handlers.set(M.AgentsRemove.name, () => {
    const calls = host.callsOf(M.AgentsRemove);
    const { id } = calls[calls.length - 1]!.paramsOf(M.AgentsRemove);
    catalog.value = catalog.value.filter((a) => a.id !== id);
    queueMicrotask(announce);
    return resultFields(M.AgentsRemove, {});
  });
  const m = await mount({ features: [sessionsFeature], engines });
  started.push(m.app.start());
  await m.settle();
  act(() => void m.app.navigate({ kind: "settings", category: "agent" }));
  await m.settle();
  return Object.assign(m, { saved, catalog });
}

const section = (m: Mounted): HTMLElement => one(m.container, '[data-section="sessions.agents"]');
const page = (m: Mounted): HTMLElement => one(section(m), ".koe-agents");
const rows = (m: Mounted, list: string): string[] => all(section(m), `[data-list="${list}"] .koe-agents-row`).map((row) => row.dataset["agent"] ?? "");
const setting = (m: Mounted, id: string): HTMLElement => one(section(m), `.koe-agents-page [data-setting="${id}"]`);
const control = (m: Mounted, id: string, role: "combobox" | "switch"): HTMLElement => one(setting(m, id), `[role="${role}"]`);

/** Opens agent `id` in the accordion (a row already open stays open). */
async function open(m: Mounted, id: string): Promise<void> {
  const row = one(section(m), `.koe-agents-row[data-agent="${id}"]`);
  if (row.getAttribute("aria-expanded") !== "true") fireEvent.click(row);
  await m.settle();
}

/** Closes the agent open in the accordion. */
async function close(m: Mounted): Promise<void> {
  fireEvent.click(one(section(m), '.koe-agents-row[aria-expanded="true"]'));
  await m.settle();
}

describe("Settings › Agentes", () => {
  it("has a single category for agents including Koe", async () => {
    const m = await rig();
    expect(m.app.composition.settingsCategories).not.toContain("koe");
    expect(m.app.composition.settingsSections.filter((s) => s.category === "agent").map((s) => s.id)).toContain("sessions.agents");
    expect(es("agents_settings_title")).toBe("Agentes");
  });

  it("starts collapsed, groups unavailable agents and leaves two rows open independently", async () => {
    const m = await rig();
    expect(section(m).querySelector(".koe-agents-page")).toBeNull();
    expect(rows(m, "agents")).toEqual(["claude_code", "codex", "opencode", "user-fake-acp"]);
    expect(rows(m, "more")).toEqual(["gemini", "grok"]);
    const actions = one(section(m), '[data-list="agents"] .koe-agents-recheck');
    expect(actions.querySelector('[data-action="recheck"]')).not.toBeNull();
    expect(actions.querySelector('[data-action="add-agent"]')).not.toBeNull();
    expect(one(section(m), '.koe-agents-row[data-agent="gemini"] [data-mark="status"]').textContent).toBe(es("agent_state_not_installed"));
    expect(one(section(m), '.koe-agents-row[data-agent="grok"] [data-mark="status"]').textContent).toBe(es("agent_state_signed_out"));
    await open(m, "codex");
    await open(m, "claude_code");
    expect(all(section(m), ".koe-agents-page")).toHaveLength(2);
    fireEvent.click(one(section(m), '.koe-agents-row[data-agent="codex"]'));
    await m.settle();
    expect(one(section(m), ".koe-agents-page").dataset["agent"]).toBe("claude_code");
    // The default agent's own toggle is locked with its reason.
    expect(control(m, "new_session", "switch").hasAttribute("disabled") || control(m, "new_session", "switch").getAttribute("aria-disabled") === "true").toBe(true);
    expect(setting(m, "new_session").textContent).toContain(es("agent_is_default_reason"));
  });

  it("shows the installed version under the name, open or not and also of an agent that cannot run, and nothing without one", async () => {
    const m = await rig();
    const version = (id: string) => one(section(m), `.koe-agents-row[data-agent="${id}"]`).querySelector(".koe-agents-row-version")?.textContent;
    expect(version("claude_code")).toBe("2.1.340");
    expect(version("codex")).toBeUndefined();
    await open(m, "claude_code");
    expect(version("claude_code")).toBe("2.1.340");
    act(() => {
      const agents = m.catalog.value.map((entry) => (entry.id === "gemini" ? { ...entry, version: "0.29.0" } : entry));
      m.engines.own.link.current.emit(KoeWire.event({ type: "agents.changed", agents }));
    });
    await m.settle();
    expect(version("gemini")).toBe("0.29.0");
    expect(one(section(m), '.koe-agents-row[data-agent="gemini"] [data-mark="status"]').textContent).toBe(es("agent_state_not_installed"));
  });

  it("says why an installed agent cannot run in the place of its version, without «Instalar»", async () => {
    const unavailable = { code: "unknown_code", text: "Codex 0.160.0 is too old" };
    const m = await rig({ catalog: CATALOG.map((entry) => (entry.id === "codex" ? { ...entry, version: "0.160.0", unavailable, installUrl: "https://example.com" } : entry)) });
    expect(rows(m, "more")).toEqual(["codex", "gemini", "grok"]);
    const row = one(section(m), '.koe-agents-row[data-agent="codex"]');
    expect(one(row, ".koe-agents-row-reason").textContent).toBe("Codex 0.160.0 is too old");
    expect(row.querySelector(".koe-agents-row-version")).toBeNull();
    expect(one(row, '[data-mark="status"]').textContent).toBe(es("agent_state_unavailable"));
    expect(row.querySelector("button")).toBeNull();
  });

  it("opens an agent the app does not know, with the same sections, saves its mode and goes back", async () => {
    const m = await rig();
    await open(m, "user-fake-acp");
    expect(one(page(m), ".koe-agents-page").dataset["agent"]).toBe("user-fake-acp");
    expect(optionsOf(control(m, "permission_mode", "combobox")).map(([value]) => value)).toEqual(["autoMode", "brandNewMode"]);
    expect(optionsOf(control(m, "permission_mode", "combobox"))[1]?.[1]).toBe("brandNewMode");
    pickOption(control(m, "permission_mode", "combobox"), "brandNewMode");
    await m.settle();
    const sent = m.engines.own.host.callsOf(M.AgentsUpdateSettings).map((call) => call.paramsOf(M.AgentsUpdateSettings));
    expect(sent).toEqual([{ agents: [{ id: "user-fake-acp", permissionMode: "brandNewMode" }] }]);
    expect(selectValue(control(m, "permission_mode", "combobox"))).toBe("brandNewMode");
    await close(m);
    expect(page(m).querySelector(".koe-agents-page")).toBeNull();
  });

  it("shows Codex's modes, model, limitations, and sends each change; the page paints the engine's answer", async () => {
    const m = await rig();
    await open(m, "codex");
    expect(optionsOf(control(m, "permission_mode", "combobox"))).toEqual([
      ["plan", es("agent_mode_plan")],
      ["autoMode", es("agent_mode_auto")],
      ["bypassPermissions", es("agent_mode_bypass")],
    ]);
    expect(selectValue(control(m, "permission_mode", "combobox"))).toBe("autoMode");
    expect(setting(m, "permission_mode").textContent).toContain(es("agent_mode_auto_detail"));
    expect(optionsOf(control(m, "model", "combobox")).map(([, label]) => label)).toEqual([es("agent_model_agents_default"), "GPT-5"]);
    expect(one(section(m), '[data-part="limitations"]').textContent).toContain("No images in prompts.");
    pickOption(control(m, "permission_mode", "combobox"), "plan");
    await m.settle();
    pickOption(control(m, "model", "combobox"), "gpt-5");
    await m.settle();
    fireEvent.click(control(m, "new_session", "switch"));
    await m.settle();
    fireEvent.click(control(m, "plans", "switch"));
    await m.settle();
    const sent = m.engines.own.host.callsOf(M.AgentsUpdateSettings).map((call) => call.paramsOf(M.AgentsUpdateSettings).agents?.[0]);
    expect(sent).toEqual([
      { id: "codex", permissionMode: "plan" },
      { id: "codex", model: "gpt-5" },
      { id: "codex", newSession: false },
      { id: "codex", plans: false },
    ]);
    expect(selectValue(control(m, "permission_mode", "combobox"))).toBe("plan");
    expect(selectValue(control(m, "model", "combobox"))).toBe("gpt-5");
    expect(control(m, "new_session", "switch").getAttribute("aria-checked")).toBe("false");
    expect(control(m, "plans", "switch").getAttribute("aria-checked")).toBe("false");
    expect(one(section(m), '.koe-agents-row[data-agent="grok"]').hasAttribute("aria-expanded")).toBe(false);
  });

  it("offers effort between model and permissions and saves and resets it", async () => {
    const efforts = [
      { value: "low", displayName: "Low" },
      { value: "high", displayName: "High" },
    ];
    const catalog = CATALOG.map((a) => (a.id === "codex" ? { ...a, efforts } : a));
    const m = await rig({ catalog });
    await open(m, "codex");
    expect(all(section(m), '[data-part="settings"] [data-setting]').map((row) => row.dataset["setting"])).toEqual(["model", "effort", "permission_mode", "new_session", "plans"]);
    expect(optionsOf(control(m, "effort", "combobox"))).toEqual([
      ["", es("agent_model_agents_default")],
      // Named in the app's language, not the engine's.
      ["low", "Baja"],
      ["high", "Alta"],
    ]);
    expect(selectValue(control(m, "effort", "combobox"))).toBe("");
    pickOption(control(m, "effort", "combobox"), "high");
    await m.settle();
    expect(selectValue(control(m, "effort", "combobox"))).toBe("high");
    pickOption(control(m, "effort", "combobox"), "");
    await m.settle();
    const sent = m.engines.own.host.callsOf(M.AgentsUpdateSettings).map((call) => call.paramsOf(M.AgentsUpdateSettings).agents?.[0]);
    expect(sent).toEqual([
      { id: "codex", effort: "high" },
      { id: "codex", reset: ["effort"] },
    ]);
    expect(selectValue(control(m, "effort", "combobox"))).toBe("");
    // A saved level the agent no longer offers reads back marked, and cannot be chosen again.
    m.saved.value = { ...m.saved.value, agents: m.saved.value.agents.map((c) => (c.id === "codex" ? { ...c, effort: "xhigh" } : c)) };
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "agents.settings_changed", settings: m.saved.value })));
    await m.settle();
    expect(selectValue(control(m, "effort", "combobox"))).toBe("xhigh");
    expect(optionsOf(control(m, "effort", "combobox")).at(-1)).toEqual(["xhigh", es("agents_not_offered", "Muy alta")]);
    // An agent without levels has no effort picker.
    await close(m);
    await open(m, "opencode");
    expect(section(m).querySelector('.koe-agents-page [data-setting="effort"]')).toBeNull();
  });

  it("a refused write goes back to the engine's value and says why", async () => {
    const m = await rig();
    m.engines.own.host.failing.set(M.AgentsUpdateSettings.name, "internal");
    await open(m, "codex");
    pickOption(control(m, "permission_mode", "combobox"), "plan");
    await m.settle();
    expect(selectValue(control(m, "permission_mode", "combobox"))).toBe("autoMode");
    expect(one(section(m), ".koe-agents-problem").textContent).toContain(es("session_action_failed"));
  });

  it("with no default agent installed the page lists the agents and says none is available, without picking one", async () => {
    const catalog = CATALOG.map((a) => ({ ...a, installed: false }));
    const m = await rig({ catalog });
    expect(one(section(m), '[data-note="no-default"]').textContent).toBe(es("agents_none_available"));
    expect(section(m).querySelector(".koe-agents-page")).toBeNull();
  });

  it("search reads the catalogue again and reports no new agents", async () => {
    const m = await rig();
    expect(m.engines.own.host.callsOf(M.AgentsList)).toHaveLength(1);
    fireEvent.click(one(section(m), '[data-action="recheck"]'));
    await m.settle();
    expect(m.engines.own.host.callsOf(M.AgentsList)).toHaveLength(2);
    expect(section(m).querySelector('[data-note="unchanged"]')).not.toBeNull();
  });

  it("offline: shows recovery instructions and no editable catalogue", async () => {
    const m = await rig();
    act(() => m.engines.own.link.drop());
    await m.settle();
    expect(one(section(m), '[data-note="offline"]').textContent).toBe(es("engine_remedy_unreachable"));
    expect(section(m).querySelector(".koe-agents-row")).toBeNull();
  });
});

// ------------------------------------------------------------------------------------------ defaults and added agents

const commonSection = (m: Mounted, id: string): HTMLElement => one(m.container, `[data-section="${id}"]`);
const commonControl = (m: Mounted, id: string, role: "combobox" | "switch"): HTMLElement => one(m.container, `[data-setting="${id}"] [role="${role}"]`);
const sentSettings = (m: Mounted) => m.engines.own.host.callsOf(M.AgentsUpdateSettings).map((call) => call.paramsOf(M.AgentsUpdateSettings));
const dialogBox = (selector: string): HTMLElement => one(document.body, selector);
const primaryOf = (box: HTMLElement): HTMLButtonElement => one(box, ".koe-ui-dialog-primary") as HTMLButtonElement;

async function typeIn(m: Mounted, field: HTMLElement, value: string): Promise<void> {
  fireEvent.change(field, { target: { value } });
  await m.settle();
}

describe("Settings › Agentes: common settings, adding and removing agents", () => {
  it("the catalogue precedes defaults and co-authorship", async () => {
    const m = await rig();
    const ids = m.app.composition.settingsSections.filter((s) => s.category === "agent").map((s) => s.id);
    expect(ids).toEqual(["sessions.agents", AGENT_DEFAULTS_SECTION_ID, CO_AUTHORSHIP_SECTION_ID]);
    expect(agentDefaultsSection.order).toBeGreaterThan(10);
    expect(coAuthorshipSection.order).toBeGreaterThan(10);
    expect(commonSection(m, AGENT_DEFAULTS_SECTION_ID).textContent).toContain(es("agents_defaults_section"));
    expect(commonSection(m, CO_AUTHORSHIP_SECTION_ID).textContent).toContain(es("agents_co_authorship"));
  });

  it("the default agent of sessions offers the installed agents shown in New session, and saves the one chosen", async () => {
    const saved = settings();
    const m = await rig({ saved: { ...saved, agents: saved.agents.map((c) => (c.id === "grok" ? { ...c, newSession: false, newSessionSaved: true } : c)) } });
    const select = commonControl(m, "session_agent", "combobox");
    // Gemini is not installed, Grok is hidden from New session.
    expect(optionsOf(select)).toEqual([
      ["claude_code", "Claude Code"],
      ["codex", "Codex"],
      ["opencode", "OpenCode"],
      ["user-fake-acp", "Fake ACP"],
    ]);
    pickOption(select, "codex");
    await m.settle();
    expect(sentSettings(m)).toEqual([{ sessionAgent: "codex" }]);
    expect(m.saved.value.sessionAgent).toBe("codex");
    expect(selectValue(commonControl(m, "session_agent", "combobox"))).toBe("codex");
  });

  it("the default agent of plans offers the agents allowed in plans, and saves the one chosen", async () => {
    const saved = settings();
    const m = await rig({ saved: { ...saved, agents: saved.agents.map((c) => (c.id === "gemini" || c.id === "grok" || c.id === "user-fake-acp" ? { ...c, plans: false } : c)) } });
    const select = commonControl(m, "plan_agent", "combobox");
    expect(optionsOf(select).map(([value]) => value)).toEqual(["claude_code", "codex", "opencode"]);
    pickOption(select, "opencode");
    await m.settle();
    expect(sentSettings(m)).toEqual([{ planAgent: "opencode" }]);
    expect(selectValue(commonControl(m, "plan_agent", "combobox"))).toBe("opencode");
  });

  it("with only one agent to choose, both defaults show it with nothing to choose", async () => {
    const catalog = CATALOG.map((a) => (a.id === "claude_code" ? a : { ...a, installed: false }));
    const saved = settings();
    const m = await rig({ catalog, saved: { ...saved, agents: saved.agents.map((c) => (c.id === "claude_code" ? c : { ...c, plans: false })) } });
    for (const id of ["session_agent", "plan_agent"]) {
      const row = one(m.container, `[data-setting="${id}"]`);
      expect(row.dataset["single"]).toBe("true");
      expect(row.querySelector('[role="combobox"]')).toBeNull();
      expect(row.textContent).toContain("Claude Code");
    }
  });

  it("«Atribuir la coautoría al agente» is saved in the engine and read back", async () => {
    const m = await rig();
    const row = one(m.container, '[data-setting="co_authorship"]');
    expect(row.textContent).toContain(es("agents_co_authorship_toggle"));
    expect(commonSection(m, CO_AUTHORSHIP_SECTION_ID).textContent).toContain(es("agents_co_authorship_footer"));
    expect(commonControl(m, "co_authorship", "switch").getAttribute("aria-checked")).toBe("true");
    fireEvent.click(commonControl(m, "co_authorship", "switch"));
    await m.settle();
    expect(sentSettings(m)).toEqual([{ coAuthorship: false }]);
    expect(m.saved.value.coAuthorship).toBe(false);
    expect(commonControl(m, "co_authorship", "switch").getAttribute("aria-checked")).toBe("false");
  });

  it("«Añadir agente» sends the name and the split command, and the agent shows in the list marked as the user's", async () => {
    const m = await rig();
    fireEvent.click(one(section(m), '[data-action="add-agent"]'));
    await m.settle();
    const box = dialogBox(".koe-agents-add");
    const name = one(box, '[data-field="name"] input');
    const command = one(box, '[data-field="command"] input');
    expect(primaryOf(box).disabled).toBe(true);
    await typeIn(m, name, "Qwen Code");
    expect(primaryOf(box).disabled).toBe(true);
    await typeIn(m, command, 'qwen --acp --profile "work dev" $HOME');
    expect(primaryOf(box).disabled).toBe(false);
    fireEvent.click(primaryOf(box));
    fireEvent.click(primaryOf(box));
    await m.settle();
    const sent = m.engines.own.host.callsOf(M.AgentsAdd).map((call) => call.paramsOf(M.AgentsAdd));
    expect(sent).toEqual([{ name: "Qwen Code", command: "qwen", args: ["--acp", "--profile", "work dev", "$HOME"] }]);
    expect(document.body.querySelector(".koe-agents-add")).toBeNull();
    expect(rows(m, "agents")).toContain("user-qwen-code");
    await open(m, "user-qwen-code");
    expect(one(section(m), '[data-setting="command"]').textContent).toContain("qwen");
  });

  it("an add the engine refuses keeps the form open with what was typed and the engine's reason next to the field", async () => {
    const m = await rig();
    m.engines.own.host.handlers.set(M.AgentsAdd.name, () => {
      throw new FakeRpcError("invalid_params", "launcher", { detail: { code: "unknown_code", text: "Launchers such as npx are not accepted." } });
    });
    fireEvent.click(one(section(m), '[data-action="add-agent"]'));
    await m.settle();
    const box = dialogBox(".koe-agents-add");
    await typeIn(m, one(box, '[data-field="name"] input'), "Qwen");
    await typeIn(m, one(box, '[data-field="command"] input'), "npx qwen --acp");
    fireEvent.click(primaryOf(box));
    await m.settle();
    const still = dialogBox(".koe-agents-add");
    expect(one(still, '[data-part="add-error"]').textContent).toBe("Launchers such as npx are not accepted.");
    expect((one(still, '[data-field="command"] input') as HTMLInputElement).value).toBe("npx qwen --acp");
    expect((one(still, '[data-field="name"] input') as HTMLInputElement).value).toBe("Qwen");
    expect(rows(m, "agents")).toEqual(["claude_code", "codex", "opencode", "user-fake-acp"]);
  });

  it("a user agent's page shows its command and «Quitar agente», which confirms, sends agents.remove and goes back", async () => {
    const m = await rig();
    await open(m, "codex");
    expect(section(m).querySelector('[data-action="remove-agent"]')).toBeNull();
    await close(m);
    await open(m, "user-fake-acp");
    expect(one(section(m), '[data-setting="command"]').textContent).toContain("fake-acp");
    fireEvent.click(one(section(m), '[data-action="remove-agent"]'));
    await m.settle();
    const confirm = dialogBox(".koe-agents-remove-confirm");
    expect(confirm.textContent).toContain(es("agent_remove_confirm", "Fake ACP"));
    expect(confirm.textContent).toContain(es("agents_remove_detail"));
    fireEvent.click(primaryOf(confirm));
    await m.settle();
    expect(m.engines.own.host.callsOf(M.AgentsRemove).map((call) => call.paramsOf(M.AgentsRemove))).toEqual([{ id: "user-fake-acp" }]);
    expect(page(m).querySelector('[data-agent="user-fake-acp"]')).toBeNull();
    expect(rows(m, "agents")).toEqual(["claude_code", "codex", "opencode"]);
  });

  it("offline, «Añadir agente» and «Quitar agente» are not offered", async () => {
    const m = await rig();
    await open(m, "user-fake-acp");
    act(() => m.engines.own.link.drop());
    await m.settle();
    expect(section(m).querySelector('[data-action="remove-agent"]')).toBeNull();
    expect(section(m).querySelector('[data-action="add-agent"]')).toBeNull();
  });
});
