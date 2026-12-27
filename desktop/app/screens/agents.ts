/*
 * Settings › Agentes and «Nueva sesión» over the engine's agent settings:
 * the sample engine with an agent catalogue and its settings, and the screens of the page, an agent with modes and
 * models, «Añadir agente» refused by the engine, and «Nueva sesión» with a single agent. The
 * catalogue is made up (the names are the agents' own, nothing comes from a real machine).
 */
import { type FakeDomain, FakeRpcError, fakeMethod } from "@koe/testing";
import { type AgentConfig, type AgentSettings, type CatalogAgent, KoeValue, RpcMethods, type Text } from "@koecode/koewire";
import type { ScreenContext } from "./harness";
import { SAMPLE_NOW } from "./clock";
import { ORBIT_MAIN, REMOTE_ENGINE_ID, remoteWorld, type SampleWorld } from "./sample";
import type { ScreenEntry } from "./screens";

/** A sample text as the engine words it. */
const text = (code: string, words: string): Text => ({ code, text: words });

/** The sample engine's catalogue, in its order. */
export function sampleCatalog(): CatalogAgent[] {
  return [
    {
      id: "claude_code",
      name: "Claude Code",
      provider: "claude_code",
      origin: "included",
      installed: true,
      version: "2.1.340",
      login: "ok",
      permissionModes: ["default", "acceptEdits", "plan", "autoMode", "bypassPermissions"],
      defaultPermissionMode: "default",
      autoKind: "classifier",
      models: [
        { value: "opus", displayName: "Opus" },
        { value: "sonnet", displayName: "Sonnet" },
        { value: "haiku", displayName: "Haiku" },
      ],
    },
    {
      id: "codex",
      name: "Codex",
      provider: "codex",
      origin: "included",
      installed: true,
      version: "0.176.0",
      login: "ok",
      permissionModes: ["default", "autoMode", "bypassPermissions"],
      defaultPermissionMode: "autoMode",
      autoKind: "sandbox",
      models: [
        { value: "gpt-5.5", displayName: "GPT-5.5" },
        { value: "gpt-5.5-mini", displayName: "GPT-5.5 mini" },
      ],
      defaultModel: "gpt-5.5",
    },
    {
      id: "opencode",
      name: "OpenCode",
      provider: "opencode",
      origin: "included",
      installed: true,
      version: "2.5.1",
      login: "unchecked",
      permissionModes: ["autoMode", "plan"],
      defaultPermissionMode: "autoMode",
      autoKind: "rules",
    },
    {
      id: "gemini",
      name: "Gemini CLI",
      provider: "acp",
      origin: "included",
      installed: true,
      login: "required",
      preview: true,
    },
    { id: "grok", name: "Grok", provider: "acp", origin: "included", installed: false, login: "unchecked", preview: true, installUrl: "https://example.org/install" },
    { id: "user-qwen-code", name: "Qwen Code", provider: "acp", origin: "user", installed: true, login: "unchecked", command: "qwen", args: ["--acp"] },
  ];
}

const config = (id: string, more: Partial<AgentConfig> = {}): AgentConfig => ({ id, newSession: true, plans: true, ...more });

/** The sample engine's agent settings: Claude Code the default, Codex with a saved model. */
export function sampleAgentSettings(): AgentSettings {
  return {
    restoreSessions: true,
    startOnUse: true,
    sessionAgent: "claude_code",
    planAgent: "claude_code",
    coAuthorship: true,
    agents: [
      config("claude_code", { effectivePermissionMode: "default" }),
      config("codex", { permissionMode: "autoMode", effectivePermissionMode: "autoMode", model: "gpt-5.5", effectiveModel: "gpt-5.5" }),
      config("opencode", {
        effectivePermissionMode: "autoMode",
      }),
      config("gemini", { plans: false }),
      config("grok", { plans: false }),
      config("user-qwen-code", { plans: false }),
    ],
  };
}

/**
 * The engine's catalogue, settings and startup preference. Launcher registration is refused.
 */
export function agentsDomain(catalog: CatalogAgent[], settings: AgentSettings): FakeDomain {
  return {
    id: "screens.agents",
    methods: {
      [RpcMethods.AgentsList.name]: fakeMethod(RpcMethods.AgentsList, () => ({ agents: catalog })),
      [RpcMethods.AgentsSettings.name]: fakeMethod(RpcMethods.AgentsSettings, () => ({ settings })),
      [RpcMethods.AgentsUpdateSettings.name]: fakeMethod(RpcMethods.AgentsUpdateSettings, (params, ctx) => {
        const { restoreSessions = settings.restoreSessions ?? true, startOnUse = settings.startOnUse ?? true } = params;
        if (restoreSessions === settings.restoreSessions && startOnUse === settings.startOnUse) return { settings, changed: false };
        settings = { ...settings, restoreSessions, startOnUse };
        ctx.emit({ type: "agents.settings_changed", settings });
        return { settings, changed: true };
      }),
      [RpcMethods.AgentsAdd.name]: fakeMethod(RpcMethods.AgentsAdd, async ({ command, name }) => {
        if (command === "atlas") {
          await new Promise((resolve) => setTimeout(resolve, 1800));
          throw new FakeRpcError("invalid_params", "ACP", {
            detail: { code: "agent_not_acp", args: new Map([["agent", KoeValue.str(name)]]), text: "Not an ACP agent." },
          });
        }
        throw new FakeRpcError("invalid_params", "launcher", {
          detail: {
            code: "agent_launcher_rejected",
            args: new Map([["command", KoeValue.str(command)]]),
            text: `${command} downloads and runs packages: add the agent's own installed command`,
          },
        });
      }),
    },
  };
}

/** The sample world with the agent catalogue and settings (`edit` changes them first). */
export function agentsWorld(edit: (catalog: CatalogAgent[], settings: AgentSettings) => AgentSettings = (_c, s) => s) {
  return (world: SampleWorld): void => {
    const catalog = sampleCatalog();
    const settings = edit(catalog, sampleAgentSettings());
    world.extraDomains.push(agentsDomain(catalog, settings));
  };
}

/**
 * The sample engine with Codex's levels of effort.
 */
export function parityWorld(world: SampleWorld): void {
  agentsWorld((catalog, settings) => {
    const codex = catalog.findIndex((agent) => agent.id === "codex");
    catalog[codex] = {
      ...catalog[codex]!,
      efforts: [
        { value: "low", displayName: "Low" },
        { value: "medium", displayName: "Medium" },
        { value: "high", displayName: "High" },
      ],
    };
    return {
      ...settings,
      agents: settings.agents.map((c) => (c.id === "codex" ? { ...c, effort: "high" } : c)),
    };
  })(world);
}

const HOUR = 60 * 60_000;

/**
 * The sample engine with its agents' usage, as the Mac's captures of the bar: «orbit main» has
 * spent tokens (in, out, the caches and its context, its model named) and takes 44 % of Claude Code's auto-compact
 * window; Claude Code's subscription is at 64 % of its week, the window the engine marks as limiting
 * (`binding_window`), resetting in 3 d 20 h, and at 0 % of its week of Fable, for an account the engine checked
 * 3 minutes ago.
 */
export function usageWorld(world: SampleWorld): void {
  world.sessions = world.sessions.map((s) =>
    s.id === ORBIT_MAIN
      ? {
          ...s,
          providerCapabilities: [...(s.providerCapabilities ?? []), "agent_terminal"],
          usage: {
            inputTokens: 2_800,
            outputTokens: 533_100,
            cacheReadTokens: 282_600_000,
            cacheWriteTokens: 2_600_000,
            contextTokens: 130_100,
            compactionWindowUsedPercent: 44,
            cost: { amountMicros: 2_413_000, unit: "USD" },
            model: "claude-opus-5-5",
          },
        }
      : s,
  );
  const resetsAt = SAMPLE_NOW + 3 * 24 * HOUR + 20 * HOUR;
  const window = (id: string, label: Text, usedPercent: number) => ({ id, label, durationMins: 10_080, usedPercent, resetsAt, reportedAt: SAMPLE_NOW });
  const fable: Text = { code: "usage_window_weekly_model", text: "weekly · Fable", args: new Map([["model", KoeValue.str("Fable")]]) };
  world.extraDomains.push({
    id: "screens.subscriptionUsage",
    methods: {
      [RpcMethods.AgentsSubscriptionUsage.name]: fakeMethod(RpcMethods.AgentsSubscriptionUsage, () => ({
        agents: [
          {
            agentId: "claude_code",
            windows: [window("seven_day", text("usage_window_weekly", "weekly"), 64), window("seven_day_fable", fable, 0)],
            bindingWindow: "seven_day",
            account: { id: "sample-account", label: "ana@example.com" },
            checkedAt: SAMPLE_NOW - 3 * 60_000,
          },
        ],
      })),
    },
  });
}

/**
 * The sample engine, «orbit main» a Codex session that has spent tokens: Codex tells its context's
 * tokens and its window but not the share of an auto-compact window, so it has no gauge.
 */
export function codexUsageWorld(world: SampleWorld): void {
  world.sessions = world.sessions.map((s) =>
    s.id === ORBIT_MAIN
      ? {
          ...s,
          provider: "codex",
          providerCapabilities: [...(s.providerCapabilities ?? []), "agent_terminal"],
          usage: { inputTokens: 184_250, outputTokens: 12_480, cacheReadTokens: 1_204_000, contextTokens: 50_600, model: "gpt-5.5" },
        }
      : s,
  );
}

/** Settings › Agentes, its home page at rest. */
async function agentsHome(ctx: ScreenContext): Promise<void> {
  ctx.app.navigate({ kind: "settings", category: "agent" });
  await ctx.waitFor('.koe-agents-row[data-agent="claude_code"]');
  await ctx.waitFor('[data-list="agents"] .koe-agents-row');
  await ctx.settle();
}

/** The page of agent `id`, from its row. */
async function agentPage(ctx: ScreenContext, id: string): Promise<void> {
  await agentsHome(ctx);
  await ctx.click(`.koe-agents-row[data-agent="${id}"]`);
  await ctx.waitFor(`.koe-agents-page[data-agent="${id}"]`);
  (document.activeElement as HTMLElement | null)?.blur();
  await ctx.settle();
}

/** Types `value` into the React-controlled `input`, as the user does. */
function type(input: HTMLInputElement, value: string): void {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(input, value);
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

function severalEngines(world: SampleWorld) {
  parityWorld(world);
  world.remote = remoteWorld();
}

export const AGENTS_SCREENS: readonly ScreenEntry[] = [
  { name: "settings-agents", sample: agentsWorld(), open: agentsHome },
  { name: "settings-agents-multiple", sample: severalEngines, open: agentsHome },
  {
    name: "settings-agents-offline",
    sample: severalEngines,
    open: async (ctx) => {
      await agentsHome(ctx);
      ctx.app.navigation.setSettingsEngine(REMOTE_ENGINE_ID);
      ctx.remote!.stop();
      await ctx.waitFor('[data-section="sessions.agents"] [data-note="offline"]');
    },
  },
  // An expanded agent with permission modes and a saved model.
  { name: "settings-agents-codex", sample: agentsWorld(), open: (ctx) => agentPage(ctx, "codex") },
  // Codex with the engine's effort levels.
  {
    name: "settings-agents-effort",
    sample: parityWorld,
    open: async (ctx) => {
      await agentPage(ctx, "codex");
      await ctx.waitFor('[data-part="settings"] [data-setting="effort"]');
    },
  },
  {
    name: "settings-agents-opencode",
    sample: agentsWorld(),
    open: async (ctx) => {
      await agentPage(ctx, "opencode");
      await ctx.waitFor('[data-agent="opencode"] [data-setting="permission_mode"]');
    },
  },
  // «Añadir agente» with a launcher the engine refuses: its reason next to the field.
  {
    name: "settings-agents-add-error",
    sample: agentsWorld(),
    open: async (ctx) => {
      await agentsHome(ctx);
      await ctx.click('[data-action="add-agent"]');
      const name = (await ctx.waitFor('.koe-agents-add [data-field="name"] input')) as HTMLInputElement;
      type(name, "Some Agent");
      type((await ctx.waitFor('.koe-agents-add [data-field="command"] input')) as HTMLInputElement, "npx some-agent --acp");
      await ctx.settle();
      await ctx.click(".koe-agents-add .koe-ui-dialog-primary");
      await ctx.waitFor('.koe-agents-add [data-part="add-error"]');
      (document.activeElement as HTMLElement | null)?.blur();
      await ctx.settle();
    },
  },
  // «Nueva sesión» with Claude Code the only agent shown: no agent picker, its model and the folder.
  {
    name: "new-session-one-agent",
    sample: agentsWorld((_catalog, settings) => ({ ...settings, agents: settings.agents.map((c) => ({ ...c, newSession: c.id === "claude_code" })) })),
    open: async (ctx) => {
      await ctx.click('.koe-sidebar-header [data-action="new-menu"]');
      await ctx.click('[role="menu"] [data-action="new-session"]');
      await ctx.waitFor('.koe-new-session .koe-new-session-form [data-field="folder-path"]');
    },
  },
  // «Nueva sesión»'s agent list open: only the installed agents, and «Más agentes…» below for the rest.
  {
    name: "new-session-agents",
    sample: agentsWorld(),
    open: async (ctx) => {
      await ctx.click('.koe-sidebar-header [data-action="new-menu"]');
      await ctx.click('[role="menu"] [data-action="new-session"]');
      await ctx.click('.koe-new-session [data-field="provider"]');
      await ctx.waitFor('[role="listbox"] [data-value="codex"]');
    },
  },
];
