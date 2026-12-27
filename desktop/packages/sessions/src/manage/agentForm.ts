/*
 * The agent and the model of the forms that start sessions («Nueva sesión», «Nuevo proyecto») and of a project's
 * «Agente del proyecto»: the rule of the Apple apps (apple/Shared/Engine/SessionAgentForm.swift),
 * once for all of them. What the person chose is kept ({@link AgentSelection}); what the form shows is worked out from
 * it and from what the engine says now ({@link sessionAgentForm}), the agent it would start included; and only a choice
 * of the person is sent. With nothing touched nothing is sent, and the engine picks what the form was showing.
 */
import { modelName } from "@koe/shell";
import type { AgentSettings } from "@koecode/koewire";
import type { AgentOption } from "./newSession";
import type { StartingAgent } from "./startingAgents";

/**
 * What the person chose, and nothing else. An engine, a catalogue, some settings or a project that arrives late
 * changes what is shown, never this.
 */
export interface AgentSelection {
  /** The agent chosen ({@link AgentOption.id}). */
  readonly agent?: string;
  /** The model chosen, with the agent it is of. */
  readonly model?: { readonly agent: string; readonly value: string };
  /** The agent of the session being duplicated: the form starts on it, as if chosen, while it can run. */
  readonly original?: string;
}

/** Nothing chosen. */
export const NO_AGENT_CHOICE: AgentSelection = {};

/** `selection` with agent `id` chosen: another agent goes back to its default model. */
export function withAgent({ model, ...selection }: AgentSelection, id: string): AgentSelection {
  return { ...selection, agent: id, ...(model?.agent === id ? { model } : {}) };
}

/** `selection` with model `value` of `agent`, the one shown; null is «Predeterminado». */
export function withModel({ model: _, ...selection }: AgentSelection, value: string | null, agent: string): AgentSelection {
  return value === null ? selection : { ...selection, model: { agent, value } };
}

/** `selection` in another project: its agent and model show, unless the agent was chosen by hand. */
export function inAnotherProject(selection: AgentSelection): AgentSelection {
  if (selection.agent !== undefined) return selection;
  const { model: _, ...rest } = selection;
  return rest;
}

/** A project's own agent and model; none in «Nuevo proyecto», nor for a project without them. */
export interface ProjectAgent {
  /** None for a project the engine has not made yet. */
  readonly id?: string;
  readonly agent?: string | undefined;
  readonly model?: string | undefined;
}

/** One choice of the model's menu. */
export interface ModelChoice {
  /** null: «Predeterminado», which sends no model. */
  readonly value: string | null;
  /** The engine's name of the model, never translated; for «Predeterminado», that of the one a session would run, when known. */
  readonly name?: string;
}

/** What is sent of the form: the agent the person chose, and its model. Empty: both are left to the engine. */
export interface SentAgent {
  readonly agent?: AgentOption;
  /** Always with `agent`. */
  readonly model?: string;
}

/** The agent's and the model's rows of a form. */
export interface SessionAgentForm {
  /** The agent the row shows: the chosen one, else the one the engine says it would start on; none when none can run. */
  readonly agent: AgentOption | undefined;
  /** The agents on offer. */
  readonly offered: readonly AgentOption[];
  /** The model chosen; null while it is «Predeterminado», or when the agent no longer offers it. */
  readonly model: string | null;
  /** The models on offer, «Predeterminado» first; empty for an agent without models, whose row does not show. */
  readonly models: readonly ModelChoice[];
  readonly sent: SentAgent;
}

/**
 * The agents the forms list: the installed ones (Settings › Agents lists the rest, with how to install them), and
 * with the engine's agent settings, only those the user did not hide from «Nueva sesión» (`AgentConfig.new_session`).
 * Before the settings arrive, every installed one.
 */
export function shownAgents(options: readonly AgentOption[], settings: AgentSettings | undefined): AgentOption[] {
  const installed = options.filter((option) => option.status !== "not_installed");
  if (settings === undefined) return installed;
  const hidden = new Set(settings.agents.filter((config) => !config.newSession).map((config) => config.id));
  return installed.filter((option) => !hidden.has(option.id));
}

/** What «Agente del proyecto» lists for a project. */
export interface ProjectAgentMenu {
  /** The agent the engine starts on for a project without its own: what having none stands for. */
  readonly byDefault: AgentOption | undefined;
  /** The installed agents the engine can run, and the project's own also when it no longer is. */
  readonly agents: readonly AgentOption[];
  /** The models of the project's agent, «Predeterminado» first; empty without an agent of its own. */
  readonly models: readonly ModelChoice[];
}

/** {@link ProjectAgentMenu} of a project whose own agent is `projectAgent`; `byDefault` is the engine's for one without it. */
export function projectAgentMenu(
  options: readonly AgentOption[],
  settings: AgentSettings | undefined,
  byDefault: StartingAgent,
  projectAgent: string | undefined,
): ProjectAgentMenu {
  const form = projectAgent === undefined ? undefined : sessionAgentForm(options, settings, undefined, { agent: projectAgent });
  return {
    byDefault: options.find((option) => option.id === byDefault),
    agents: options.filter((option) => (option.status !== "not_installed" && option.status !== "unavailable") || option.id === projectAgent),
    models: form?.agent?.id === projectAgent ? (form?.models ?? []) : [],
  };
}

/**
 * The rows of a form on an engine whose agents are `options`, in a project with `project`'s agent and model, where a
 * session starts on `starting` when nothing names an agent.
 */
export function sessionAgentForm(
  options: readonly AgentOption[],
  settings: AgentSettings | undefined,
  starting: StartingAgent,
  selection: AgentSelection,
  project: ProjectAgent = {},
): SessionAgentForm {
  const find = (id: string | undefined) => (id === undefined ? undefined : options.find((option) => option.id === id));
  // By itself, with a model of it, or the duplicated session's. One no longer installed is no longer chosen.
  const byHand = [selection.agent, selection.model?.agent].map(find).find((option) => option !== undefined && option.status !== "not_installed");
  const original = find(selection.original);
  const chosen = byHand ?? (original?.status === "available" ? original : undefined);
  const agent = chosen ?? find(starting ?? undefined);

  const shown = new Set(shownAgents(options, settings).map((option) => option.id));
  const offered = options.filter((option) => option.status !== "not_installed" && (shown.has(option.id) || option.id === agent?.id));

  const own = agent?.models ?? [];
  const picked = selection.model;
  const model = picked !== undefined && picked.agent === agent?.id && own.some((option) => option.value === picked.value) ? picked.value : null;
  // What «Predeterminado» runs: the project's model on the project's agent, else the one the agent's settings give.
  const byDefault = (agent !== undefined && agent.id === project.agent ? project.model : undefined) ?? agent?.defaultModel;
  const defaultName = byDefault === undefined ? undefined : modelName(own, byDefault);
  const models: ModelChoice[] =
    own.length === 0
      ? []
      : [{ value: null, ...(defaultName === undefined ? {} : { name: defaultName }) }, ...own.map((option) => ({ value: option.value, name: option.displayName }))];

  return {
    agent,
    offered,
    model,
    models,
    sent: chosen === undefined ? {} : { agent: chosen, ...(model === null ? {} : { model }) },
  };
}
