/*
 * The connected engine's catalogue and settings, kept current by agents.changed and agents.settings_changed.
 */
import { useApp, useCanCall, useEngine, useStateValue } from "@koe/shell";
import type { ActionProblem } from "@koe/state";
import { useTexts } from "@koe/texts";
import { type AgentSettings, RpcMethods } from "@koecode/koewire";
import { useEffect, useMemo } from "react";
import { problemText } from "../actionProblem";
import { AGENT_CATALOG, type AgentCatalog, agentCatalogs } from "../manage/newSession";
import { AGENT_SETTINGS, AgentSettingsModel, type AgentSettingsView, agentSettingsHeld } from "./agentSettings";

export interface AgentSettingsData {
  readonly connected: boolean;
  readonly model: AgentSettingsModel;
  readonly view: AgentSettingsView;
  /** The catalogue: live, or the last read while offline; undefined until read. */
  readonly catalog: AgentCatalog | undefined;
  /** The engine's settings as held (what writes compare against); undefined until read. */
  readonly held: AgentSettings | undefined;
  /** The settings to paint: the last write's answer until the engine's event, else the held ones. */
  readonly settings: AgentSettings | undefined;
  /** The connection may change the settings now (connected and `canCall`). */
  readonly canWrite: boolean;
  /** The text of a problem: the engine's reason when it gave one, else the app's. */
  readonly problemText: (problem: ActionProblem) => string;
}

/**
 * The catalogue and settings of `engineId`, and the model of its writes, for one section of Settings › Agentes.
 * Only the section that `loads` reads them from the engine («Agentes», which is always on screen with the others) and
 * lets the catalogue go when it leaves: the store holds one copy of each list and does not count its readers.
 */
export function useAgentSettings(engineId: string, loads = false): AgentSettingsData {
  const texts = useTexts();
  const app = useApp();
  const engine = useEngine(engineId);
  const canCall = useCanCall();
  const connected = engine?.isConnected === true;
  const model = useMemo(() => new AgentSettingsModel(app.dispatcher, engineId), [app, engineId]);
  const view = useStateValue(model.view);

  const canRead = connected && canCall(engineId, RpcMethods.AgentsList.name);

  // Loaded while the section is on screen, kept by `agents.changed` and `agents.settings_changed`. The app holds the
  // settings for the whole run (AgentSettingsKeeper: plan approval and session restoration): read only if it has not yet.
  useEffect(() => {
    if (!loads || !canRead) return;
    void app.dispatcher.loadList(engineId, agentCatalogs, AGENT_CATALOG);
    if (app.client.state.value.held(engineId, agentSettingsHeld, AGENT_SETTINGS) === undefined) {
      void app.dispatcher.loadList(engineId, agentSettingsHeld, AGENT_SETTINGS);
    }
    return () => app.client.store(engineId)?.release(agentCatalogs, AGENT_CATALOG);
  }, [app, engineId, canRead, loads]);
  const catalog = engine?.state.heldList(agentCatalogs, AGENT_CATALOG);
  const held = engine?.state.heldList(agentSettingsHeld, AGENT_SETTINGS);

  return {
    connected,
    model,
    view,
    catalog,
    held,
    settings: model.settings(held),
    canWrite: connected && canCall(engineId, RpcMethods.AgentsUpdateSettings.name),
    problemText: (problem) => problemText(texts, problem),
  };
}
