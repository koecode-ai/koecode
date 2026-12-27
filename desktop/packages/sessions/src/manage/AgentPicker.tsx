/*
 * The agent and the model of «Nueva sesión» and «Nuevo proyecto»: one mechanism for both forms. `useEngineAgents` loads
 * the engine's catalogue (its agent settings and the agent it starts a session on too) while a form that needs them is
 * open (a project's «Agente del proyecto» too), and `useAgentPick` works out from them, the project and what the person
 * chose what the rows show, offer and send (`sessionAgentForm`). `AgentFields` draws them: the agent's picker with two or more agents, otherwise only why none can run; «Más agentes…» to Settings › Agents; and the model's picker right under it, for an agent with models.
 */
import { Button, Select, useApp, useCanCall } from "@koe/shell";
import type { EngineView } from "@koe/state";
import { type Translate, useText } from "@koe/texts";
import { type AgentSettings, RpcMethods } from "@koecode/koewire";
import { useEffect, useMemo } from "react";
import { AGENT_SETTINGS, agentSettingsHeld } from "../agents/agentSettings";
import { useEngineText } from "../engineText";
import { Field } from "./Field";
import { type AgentSelection, type ModelChoice, type ProjectAgent, type SessionAgentForm, sessionAgentForm, withAgent, withModel } from "./agentForm";
import { AGENT_CATALOG, type AgentOption, agentCatalogs, agentOptions, agentStatusKey } from "./newSession";
import { STARTING_AGENTS, type StartingAgent, startingAgentIn, startingAgents } from "./startingAgents";

/** The agent's and the model's rows of a form on its engine now. */
export interface AgentPick {
  readonly form: SessionAgentForm;
  /** Whether the form shows the agent's picker: with something to choose. */
  readonly picker: boolean;
  /** The engine gave its agents: «Más agentes…» opens Settings › Agents, with how to install the missing ones. */
  readonly moreAgents: boolean;
  /** The catalogue (or the settings) is loading: there is nothing to choose yet, nor to explain. */
  readonly loading: boolean;
}

/** An engine's agents as the forms need them. */
export interface EngineAgents {
  /** Every agent, whatever its state; none while they load. */
  readonly options: readonly AgentOption[];
  readonly settings: AgentSettings | undefined;
  /** The agent the engine starts a session on in `project`, or in one without an agent of its own. */
  startingIn(project?: ProjectAgent): StartingAgent;
  readonly loading: boolean;
}

/** The agents of `engine`, loaded while the component is on screen and kept by the engine's events. */
export function useEngineAgents(engine: EngineView | undefined): EngineAgents {
  const app = useApp();
  const canCall = useCanCall();
  // Without connection the form offers nothing of the engine: not even what its catalogue held before it dropped.
  const online = engine?.isConnected === true;
  const asks = online && canCall(engine.engineId, RpcMethods.AgentsList.name);
  // The engine's catalogue, agent settings and starting agents, loaded while the form is open and kept by
  // `agents.changed` and `agents.settings_changed`. A list Settings › Agentes already holds is left to it.
  useEffect(() => {
    if (engine === undefined || !asks) return;
    const engineId = engine.engineId;
    // As it is now, not as it was painted: the form this one takes the place of has just released its lists.
    const state = app.client.store(engineId)?.state.value ?? engine.state;
    const loaded: Array<() => void> = [];
    const hold = <List,>(kind: Parameters<typeof app.dispatcher.loadList>[1], held: List | undefined, release: () => void) => {
      if (held !== undefined) return;
      void app.dispatcher.loadList(engineId, kind, AGENT_CATALOG);
      loaded.push(release);
    };
    hold(agentCatalogs, state.heldList(agentCatalogs, AGENT_CATALOG), () => app.client.store(engineId)?.release(agentCatalogs, AGENT_CATALOG));
    hold(agentSettingsHeld, state.heldList(agentSettingsHeld, AGENT_SETTINGS), () => app.client.store(engineId)?.release(agentSettingsHeld, AGENT_SETTINGS));
    void app.dispatcher.loadList(engineId, startingAgents, STARTING_AGENTS);
    loaded.push(() => app.client.store(engineId)?.release(startingAgents, STARTING_AGENTS));
    return () => loaded.forEach((release) => release());
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, engine?.engineId, asks]);
  const state = online ? engine.state : undefined;
  const catalog = state?.heldList(agentCatalogs, AGENT_CATALOG);
  const settings = state?.heldList(agentSettingsHeld, AGENT_SETTINGS);
  const starting = state?.heldList(startingAgents, STARTING_AGENTS);
  const loading = online && (catalog === undefined || settings === undefined || starting === undefined);
  const options = useMemo(() => (loading || catalog === undefined ? [] : agentOptions(catalog)), [catalog, loading]);
  const startingIn = (project?: ProjectAgent) => startingAgentIn(starting, project);
  return { options, settings, startingIn, loading };
}

/** The rows of a form on `engine`, where the person chose `selection`, for a session of a project with `project`'s agent and model. */
export function useAgentPick(engine: EngineView | undefined, selection: AgentSelection, project?: ProjectAgent): AgentPick {
  const { options, settings, startingIn, loading } = useEngineAgents(engine);
  const form = sessionAgentForm(options, settings, startingIn(project), selection, project);
  return {
    form,
    // One agent, the one the session runs, is nothing to choose; one the engine says it would not start on by itself is.
    picker: form.offered.length > 1 || (form.offered.length === 1 && form.agent === undefined),
    moreAgents: options.length > 0,
    loading,
  };
}

/** «Predeterminado», with the model it stands for when it is known, or the model's own name. */
export function modelLabel(choice: ModelChoice, t: Translate): string {
  if (choice.value !== null) return choice.name ?? choice.value;
  return choice.name === undefined ? t("model_default") : t("model_default_named", choice.name);
}

/** An agent's name, with its state when it cannot start a session. */
export function agentLabel(agent: AgentOption, t: Translate): string {
  const mark = agentStatusKey(agent.status);
  return mark === null ? agent.name : t("agent_with_status", agent.name, t(mark));
}

/**
 * The agent's and the model's part of a form: the agent's picker (or only why none can run), «Más agentes…» under it
 * once the engine gave its agents, the model's picker, and `note` under both when there is either.
 */
export function AgentFields({
  pick,
  selection,
  busy,
  note,
  onSelect,
  onMoreAgents,
}: {
  pick: AgentPick;
  selection: AgentSelection;
  busy: boolean;
  /** What the two are for, when the form says it. */
  note?: string;
  /** The person chose an agent or a model. */
  onSelect(selection: AgentSelection): void;
  /** «Más agentes…»: Settings › Agents of the form's engine. */
  onMoreAgents(): void;
}) {
  const t = useText();
  const engineText = useEngineText();
  const { form, picker } = pick;
  const { agent } = form;
  const reason = ((): string | undefined => {
    if (pick.loading) return undefined;
    if (agent === undefined) return t("agent_none_available");
    if (agent.reason !== undefined) return engineText(agent.reason);
    return agent.status === "signed_out" ? t("agent_signed_out_note", agent.name) : undefined;
  })();
  const models = agent !== undefined && form.models.length > 0;
  return (
    <>
      {picker && (
        <Field label={t("agent")} note={reason}>
          <Select
            data-field="provider"
            className="koe-agent-select"
            value={agent?.id ?? ""}
            placeholder=""
            disabled={busy}
            icon={agent?.icon}
            options={form.offered.map((option) => ({ value: option.id, label: agentLabel(option, t), icon: option.icon }))}
            onChange={(id) => onSelect(withAgent(selection, id))}
          />
        </Field>
      )}
      {/* With one agent there is nothing to choose: only why it cannot run, if it cannot. */}
      {!picker && reason !== undefined && (
        <p className="koe-form-note" data-field="agent-note">
          {reason}
        </p>
      )}
      {pick.moreAgents && (
        <Button variant="link" className="koe-more-agents" data-action="more-agents" data-under-picker={picker ? "true" : undefined} disabled={busy} onClick={onMoreAgents}>
          {t("new_session_more_agents")}
        </Button>
      )}
      {models && (
        <Field label={t("usage_model")}>
          <Select
            data-field="model"
            className="koe-agent-select"
            value={form.model ?? ""}
            disabled={busy}
            options={form.models.map((choice) => ({ value: choice.value ?? "", label: modelLabel(choice, t) }))}
            onChange={(value) => onSelect(withModel(selection, value === "" ? null : value, agent.id))}
          />
        </Field>
      )}
      {note !== undefined && (picker || models) && (
        <p className="koe-form-note koe-agent-fields-note" data-field="agent-use">
          {note}
        </p>
      )}
    </>
  );
}
