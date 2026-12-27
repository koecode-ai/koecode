/*
 * Settings › Agentes: the engine's agent settings (`agents.settings`) beside its catalogue (`agents.list`), what the page shows of each agent, and what each
 * change sends. Nothing is kept in the app: the engine holds the settings and announces each change
 * (`agents.settings_changed`), and the page paints what it says. Nothing here paints.
 */
import { StateValue } from "@koe/koewire-client";
import type { IconSource } from "@koe/shell";
import { type ActionProblem, type ActionResult, type HeldListKind, actionProblem } from "@koe/state";
import {
  type AgentConfig,
  type AgentConfigUpdate,
  type AgentSettings,
  type AgentsSettingsParams,
  type AgentsSettingsResult,
  type AgentsUpdateSettingsParams,
  type CatalogAgent,
  type PermissionMode,
  type PlanModelOption,
  type RpcMethod,
  RpcMethods,
  type Text,
} from "@koecode/koewire";
import { type AgentCatalog, type AgentStatus, agentIcon, agentStatus } from "../manage/newSession";

// ------------------------------------------------------------------------------------------ the held state

/** The engine's one settings: its key. */
export const AGENT_SETTINGS = "engine";

/**
 * An engine's agent settings as a held list of its state: `agents.settings`, replaced whole by
 * `agents.settings_changed` (which every client gets, the one that changed them too).
 */
export const agentSettingsHeld: HeldListKind<typeof AGENT_SETTINGS, AgentsSettingsParams, AgentsSettingsResult, AgentSettings> = {
  id: "sessions.agentSettings",
  method: RpcMethods.AgentsSettings,
  keyOf: () => AGENT_SETTINGS,
  params: () => ({}),
  fromResult: (result) => result.settings,
  reduce(_settings, frame) {
    const message = frame.message;
    return message.type === "agents.settings_changed" ? message.settings : null;
  },
};

// ------------------------------------------------------------------------------------------ the page

/** One agent as the page shows it: its catalogue entry and its configuration. */
export interface AgentEntry {
  readonly agent: CatalogAgent;
  /** Its configuration; undefined while the engine has not given the settings, or for an agent it has none of. */
  readonly config: AgentConfig | undefined;
  readonly icon: IconSource;
  readonly status: AgentStatus;
  /** The default agent of new sessions. */
  readonly sessionDefault: boolean;
  /** The default agent of plans. */
  readonly planDefault: boolean;
  /** Added by the user (`origin: user`): it shows «Añadido por ti», its command and «Quitar agente». */
  readonly userAdded: boolean;
}

/** The catalogue in engine order, grouped by availability. */
export interface AgentsPage {
  /** The default agent of new sessions, when the engine has one to show; undefined: «ningún agente disponible». */
  readonly current: AgentEntry | undefined;
  /** Agents available for new sessions. */
  readonly detected: readonly AgentEntry[];
  /** Agents waiting for installation, sign-in or another requirement. */
  readonly more: readonly AgentEntry[];
}

function entryOf(agent: CatalogAgent, settings: AgentSettings | undefined): AgentEntry {
  return {
    agent,
    config: settings?.agents.find((config) => config.id === agent.id),
    icon: agentIcon(agent.id),
    status: agentStatus(agent),
    sessionDefault: settings?.sessionAgent === agent.id,
    planDefault: settings?.planAgent === agent.id,
    userAdded: agent.origin === "user",
  };
}

/** The entry of agent `id`, or undefined when the catalogue no longer has it. */
export function agentEntry(catalog: AgentCatalog | undefined, settings: AgentSettings | undefined, id: string): AgentEntry | undefined {
  const agent = catalog?.agents.find((a) => a.id === id);
  return agent === undefined ? undefined : entryOf(agent, settings);
}

/**
 * The page of `catalog` and `settings`. The default agent is the engine's (`session_agent`): the client never picks
 * one. It heads the page when the user chose it, or when it is installed and the engine can run it; otherwise the
 * engine had none to choose (nothing that runs) and the page says so.
 */
export function agentsPage(catalog: AgentCatalog | undefined, settings: AgentSettings | undefined): AgentsPage {
  const entries = (catalog?.agents ?? []).map((agent) => entryOf(agent, settings));
  const head = entries.find((entry) => entry.sessionDefault);
  const current = head !== undefined && (settings?.sessionAgentSaved === true || (head.agent.installed && head.agent.unavailable === undefined)) ? head : undefined;
  return { current, detected: entries.filter((entry) => entry.status === "available"), more: entries.filter((entry) => entry.status !== "available") };
}

// ------------------------------------------------------------------------------------------ modes and models

/** One mode of the mode field. `offered` false: saved, but the agent no longer offers it («No disponible»). */
export interface ModeChoice {
  readonly mode: PermissionMode;
  readonly offered: boolean;
}

/** The mode the field shows: the saved one (even when no longer offered), else the one in force. */
export function chosenMode(entry: AgentEntry): PermissionMode | undefined {
  return entry.config?.permissionMode ?? entry.config?.effectivePermissionMode ?? entry.agent.defaultPermissionMode;
}

/**
 * The modes of the mode field: the catalogue's, in its order, with none of the app's own; the
 * saved one at the end when the agent no longer offers it. Empty: the agent takes no mode, and the field is not shown.
 */
export function modeChoices(entry: AgentEntry): ModeChoice[] {
  const offered = entry.agent.permissionModes ?? [];
  if (offered.length === 0) return [];
  const choices: ModeChoice[] = offered.map((mode) => ({ mode, offered: true }));
  const saved = entry.config?.permissionMode;
  if (saved !== undefined && !offered.includes(saved)) choices.push({ mode: saved, offered: false });
  return choices;
}

/** One model of the model field: `value` null is «El del agente». `offered` false: saved, no longer offered. */
export interface ModelChoice {
  readonly value: string | null;
  readonly option?: PlanModelOption;
  readonly offered: boolean;
}

/** The model the field shows: the saved one, or null («El del agente»). */
export function chosenModel(entry: AgentEntry): string | null {
  return entry.config?.model ?? null;
}

/**
 * The models of the model field: «El del agente» and the models the engine announces, with the saved one at
 * the end when no longer offered. Empty when the agent announces none (and none is saved): no field.
 */
export function modelChoices(entry: AgentEntry): ModelChoice[] {
  const models = entry.agent.models ?? [];
  const saved = entry.config?.model;
  if (models.length === 0 && saved === undefined) return [];
  const choices: ModelChoice[] = [{ value: null, offered: true }, ...models.map((option) => ({ value: option.value, option, offered: true }))];
  if (saved !== undefined && !models.some((option) => option.value === saved)) choices.push({ value: saved, offered: false });
  return choices;
}

// ------------------------------------------------------------------------------------------ effort

/** The effort the field shows: the saved one, or null («El del agente»). */
export function chosenEffort(entry: AgentEntry): string | null {
  return entry.config?.effort ?? null;
}

/**
 * The levels of the default effort: «El del agente» and the levels the engine announces
 * (`CatalogAgent.efforts`), with the saved one at the end when no longer offered. Empty, so no field, when the agent
 * has no levels (even with one saved: the agent no longer has any to choose).
 */
export function effortChoices(entry: AgentEntry): ModelChoice[] {
  const efforts = entry.agent.efforts ?? [];
  const saved = entry.config?.effort;
  if (efforts.length === 0) return [];
  const choices: ModelChoice[] = [{ value: null, offered: true }, ...efforts.map((option) => ({ value: option.value, option, offered: true }))];
  if (saved !== undefined && !efforts.some((option) => option.value === saved)) choices.push({ value: saved, offered: false });
  return choices;
}

// ------------------------------------------------------------------------------------------ switches

/** Why a switch of the agent page cannot be changed, or null when it can. */
export type SwitchLock = "session_default" | "plan_default" | "no_plans" | null;

/** «Mostrar en Nueva sesión» of the default agent of sessions cannot be turned off: choose another first (#8). */
export function newSessionLock(entry: AgentEntry): SwitchLock {
  return entry.sessionDefault && entry.config?.newSession !== false ? "session_default" : null;
}

/**
 * «Usar en planes»: an agent that cannot run unattended has it always off, without the user choosing it (the engine
 * gives no other sign of it); the default agent of plans cannot leave them.
 */
export function plansLock(entry: AgentEntry): SwitchLock {
  if (entry.config !== undefined && !entry.config.plans && entry.config.plansSaved !== true) return "no_plans";
  return entry.planDefault && entry.config?.plans !== false ? "plan_default" : null;
}

// ------------------------------------------------------------------------------------------ common values

/** The agents «Agente por defecto de sesiones» offers: installed and shown in «Nueva sesión»; the current one always. */
export function sessionAgentChoices(catalog: AgentCatalog | undefined, settings: AgentSettings | undefined): AgentEntry[] {
  return (catalog?.agents ?? [])
    .map((agent) => entryOf(agent, settings))
    .filter((entry) => entry.sessionDefault || (entry.agent.installed && entry.config?.newSession !== false));
}

/** The agents «Agente por defecto de planes» offers: those plans may run (`plans`); the current one always. */
export function planAgentChoices(catalog: AgentCatalog | undefined, settings: AgentSettings | undefined): AgentEntry[] {
  return (catalog?.agents ?? []).map((agent) => entryOf(agent, settings)).filter((entry) => entry.planDefault || entry.config?.plans === true);
}

// ------------------------------------------------------------------------------------------ «Añadir agente»

/** A command line split into the executable and its arguments. */
export interface SplitCommand {
  readonly command: string;
  readonly args: readonly string[];
}

/**
 * `line` split by spaces, with single and double quotes keeping an argument whole and dropped; nothing is
 * expanded (variables, `~`, wildcards): the engine gets what was written. Null for an empty line.
 */
export function splitCommand(line: string): SplitCommand | null {
  const words: string[] = [];
  let word = "";
  let inWord = false;
  let quote: '"' | "'" | null = null;
  for (const char of line) {
    if (quote !== null) {
      if (char === quote) quote = null;
      else word += char;
    } else if (char === '"' || char === "'") {
      quote = char;
      inWord = true;
    } else if (/\s/.test(char)) {
      if (inWord) words.push(word);
      word = "";
      inWord = false;
    } else {
      word += char;
      inWord = true;
    }
  }
  if (inWord) words.push(word);
  const [command, ...args] = words;
  return command === undefined || command === "" ? null : { command, args };
}

/** The `agents.add` params of the form, or null while the name or the command is empty (nothing is sent). */
export function addAgentParams(name: string, line: string): { name: string; command: string; args?: string[] } | null {
  const trimmed = name.trim();
  const split = splitCommand(line);
  if (trimmed === "" || split === null) return null;
  return { name: trimmed, command: split.command, ...(split.args.length === 0 ? {} : { args: [...split.args] }) };
}

// ------------------------------------------------------------------------------------------ the writes

/** How the model calls the engine: the app's dispatcher (`canCall` first, then the engine). */
export interface AgentSettingsCalls {
  request<P, R>(engineId: string, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
}

/** What the page holds besides the engine's state: the writes in flight and why the last one failed. */
export interface AgentSettingsView {
  /** The value each control shows while its write is in flight, by {@link pendingKey}. */
  readonly pending: ReadonlyMap<string, unknown>;
  /** Why the last write was not done; the control is back at the engine's value. */
  readonly problem: ActionProblem | null;
  /** The settings the last write answered, shown until the engine's event replaces the held ones. */
  readonly answer: { readonly settings: AgentSettings; readonly over: AgentSettings | undefined } | null;
}

/** The control of a write: a common value, or one value of an agent. */
export function pendingKey(field: string, agentId?: string): string {
  return agentId === undefined ? field : `${agentId}/${field}`;
}

/** A change of one agent's value. */
export type AgentChange =
  | { readonly field: "permission_mode"; readonly value: PermissionMode }
  | { readonly field: "model"; readonly value: string | null }
  | { readonly field: "effort"; readonly value: string | null }
  | { readonly field: "new_session"; readonly value: boolean }
  | { readonly field: "plans"; readonly value: boolean };

/** A null model or effort goes back to the default via `reset`. */
export function agentUpdate(id: string, change: AgentChange): AgentsUpdateSettingsParams {
  let update: AgentConfigUpdate;
  switch (change.field) {
    case "permission_mode":
      update = { id, permissionMode: change.value };
      break;
    case "model":
      update = change.value === null ? { id, reset: ["model"] } : { id, model: change.value };
      break;
    case "effort":
      update = change.value === null ? { id, reset: ["effort"] } : { id, effort: change.value };
      break;
    case "new_session":
      update = { id, newSession: change.value };
      break;
    case "plans":
      update = { id, plans: change.value };
      break;
  }
  return { agents: [update] };
}

/** A change of a common value. */
export type CommonChange =
  | { readonly field: "session_agent"; readonly value: string }
  | { readonly field: "plan_agent"; readonly value: string }
  | { readonly field: "co_authorship"; readonly value: boolean }
  | { readonly field: "start_on_use"; readonly value: boolean }
  | { readonly field: "restore_sessions"; readonly value: boolean };

/** The `agents.update_settings` of a common change. */
export function commonUpdate(change: CommonChange): AgentsUpdateSettingsParams {
  switch (change.field) {
    case "session_agent":
      return { sessionAgent: change.value };
    case "plan_agent":
      return { planAgent: change.value };
    case "co_authorship":
      return { coAuthorship: change.value };
    case "start_on_use":
      return { startOnUse: change.value };
    case "restore_sessions":
      return { restoreSessions: change.value };
  }
}

/**
 * The writes of Settings › Agentes on one engine. Each control shows its value while the write is in flight; the
 * last write of a control wins; a failure leaves the control at the engine's value and says why. Lives
 * while the page is on screen.
 */
export class AgentSettingsModel {
  readonly view = new StateValue<AgentSettingsView>({ pending: new Map(), problem: null, answer: null });

  private readonly calls: AgentSettingsCalls;
  readonly engineId: string;
  private readonly writes = new Map<string, number>();
  private sequence = 0;

  constructor(calls: AgentSettingsCalls, engineId: string) {
    this.calls = calls;
    this.engineId = engineId;
  }

  private patch(change: Partial<AgentSettingsView>): void {
    this.view.set({ ...this.view.value, ...change });
  }

  /** The settings to paint: the last write's answer until the engine's held settings move on, else the held ones. */
  settings(held: AgentSettings | undefined): AgentSettings | undefined {
    const answer = this.view.value.answer;
    return answer !== null && answer.over === held ? answer.settings : held;
  }

  /** The value control `key` shows while its write is in flight, or `fallback` (the engine's). */
  shown<T>(key: string, fallback: T): T {
    const pending = this.view.value.pending;
    return pending.has(key) ? (pending.get(key) as T) : fallback;
  }

  dismissProblem(): void {
    this.patch({ problem: null });
  }

  /** Changes one value of agent `id`; `held` is the engine's settings now. */
  changeAgent(id: string, change: AgentChange, held: AgentSettings | undefined): Promise<ActionProblem | null> {
    return this.write(pendingKey(change.field, id), change.value, agentUpdate(id, change), held);
  }

  /** Changes a common value. */
  changeCommon(change: CommonChange, held: AgentSettings | undefined): Promise<ActionProblem | null> {
    return this.write(pendingKey(change.field), change.value, commonUpdate(change), held);
  }

  private async write(key: string, value: unknown, params: AgentsUpdateSettingsParams, held: AgentSettings | undefined): Promise<ActionProblem | null> {
    const id = ++this.sequence;
    this.writes.set(key, id);
    const pending = new Map(this.view.value.pending);
    pending.set(key, value);
    this.patch({ pending, problem: null });
    const result = await this.calls.request(this.engineId, RpcMethods.AgentsUpdateSettings, params);
    const problem = actionProblem(result);
    if (this.writes.get(key) !== id) return problem;
    this.writes.delete(key);
    const left = new Map(this.view.value.pending);
    left.delete(key);
    this.patch({
      pending: left,
      problem,
      ...(result.kind === "done" ? { answer: { settings: result.value.settings, over: held } } : {}),
    });
    return problem;
  }

  /** «Verificar de nuevo»: `agents.list` again; its answer replaces the held catalogue through the store. */
  recheck(load: () => Promise<ActionResult<void>>): Promise<ActionProblem | null> {
    return load().then(actionProblem);
  }

  /** «Añadir agente»: `agents.add`. A refusal comes back with the engine's `detail` for the form to show. */
  async addAgent(name: string, line: string): Promise<ActionProblem | null> {
    const params = addAgentParams(name, line);
    if (params === null) return null;
    return actionProblem(await this.calls.request(this.engineId, RpcMethods.AgentsAdd, params));
  }

  /** «Quitar agente»: `agents.remove`. */
  async removeAgent(id: string): Promise<ActionProblem | null> {
    return actionProblem(await this.calls.request(this.engineId, RpcMethods.AgentsRemove, { id }));
  }
}

/** The engine's reason text of a refused write, when it gave one. */
export function refusalDetail(problem: ActionProblem | null): Text | undefined {
  return problem?.kind === "failed" ? problem.detail : undefined;
}
