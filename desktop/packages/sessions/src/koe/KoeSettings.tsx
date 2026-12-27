/*
 * The Koe picker in the selected engine's agent defaults.
 * - «Agente de Koe»: the agent Koe runs on, among those the engine lists as able to run it (`koe.agent`), changed
 *   with `koe.update_agent` after the user confirms the new conversation with a handoff. The engine tells the change
 *   as `session.upsert` of Koe.
 *
 * Koe has no modes and no wake settings: the engine decides what reaches Koe by each session's footprint.
 *
 * What this connection may not call (`canCall`) is shown read only with a line that says why; an `unauthorized`
 * that comes anyway is said, and nothing changes. A refusal shows the engine's own words.
 */
import type { EngineId } from "@koe/koewire-client";
import { FormRow, Select, useApp, useCanCall, useClientState } from "@koe/shell";
import type { ActionResult } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { useCallback, useEffect, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { ConfirmDialog } from "../manage/ConfirmDialog";
import { agentIcon } from "../manage/newSession";
import { KOE_AGENT, type KoeAgentChoice, useKoeState } from "./koeState";
import { isUnauthorized, koeAgentStateText } from "./koeSettingsModel";
import "./koe.css";

/** The line said for a change not done: `unauthorized` in its own words, the rest as every action. */
function useSettingsProblem(): (result: ActionResult<unknown>) => string | null {
  const t = useText();
  const problemText = useActionProblemText();
  return useCallback((result) => (isUnauthorized(result) ? t("koe_settings_unauthorized") : problemText(result)), [t, problemText]);
}

/** Sends one change at a time and keeps what went wrong with the last one. */
function useSender(): {
  readonly busy: boolean;
  readonly error: string | null;
  send<T>(call: () => Promise<ActionResult<T>>): Promise<ActionResult<T>>;
} {
  const problem = useSettingsProblem();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const send = useCallback(
    async <T,>(call: () => Promise<ActionResult<T>>): Promise<ActionResult<T>> => {
      setBusy(true);
      setError(null);
      try {
        const result = await call();
        if (mounted.current) setError(problem(result));
        return result;
      } finally {
        if (mounted.current) setBusy(false);
      }
    },
    [problem],
  );
  return { busy, error, send };
}

/** Why the section shows nothing to change: not connected, or loading. */
function Placeholder({ text }: { text: string }) {
  return <p className="koe-koe-settings-note" data-note="placeholder">{text}</p>;
}

/** Why a section of `engineId` shows nothing to change, or null when it can show the engine's value. */
function usePlaceholder(engineId: EngineId, loaded: boolean): string | null {
  const t = useText();
  const engine = useClientState().engine(engineId);
  if (engine === undefined) return null;
  if (!loaded) return t(engine.isConnected ? "loading" : "engine_action_not_connected");
  return null;
}

// ----------------------------------------------------------------------------------- «Agente de Koe»

/** «Agente de Koe» of engine `engineId`, read again from the engine each time it opens and on each connection. */
export function KoeAgentSettings({ engineId }: { engineId: EngineId }) {
  const app = useApp();
  const koe = useKoeState(engineId);
  const engine = useClientState().engine(engineId);
  const canRead = useCanCall()(engineId, RpcMethods.KoeAgent.name);
  const connected = engine?.isConnected === true;
  // The agents' states change with what is installed and signed in: read them again when the section opens.
  useEffect(() => {
    if (connected && canRead) void app.dispatcher.loadList(engineId, KOE_AGENT, null);
  }, [app, engineId, connected, canRead, engine?.host]);
  const placeholder = usePlaceholder(engineId, koe?.agent !== undefined);
  if (koe === undefined) return null;
  if (placeholder !== null || koe.agent === undefined) return placeholder === null ? null : <Placeholder text={placeholder} />;
  return <AgentControls engineId={engineId} choice={koe.agent} />;
}

/* The read-only reason is said once: by «Pausar a Koe», the first block, when it is read only; here only when that one can change. */
function AgentControls({ engineId, choice }: { engineId: EngineId; choice: KoeAgentChoice }) {
  const app = useApp();
  const t = useText();
  const canCall = useCanCall();
  const engine = useClientState().engine(engineId);
  const { busy, error, send } = useSender();
  const [asking, setAsking] = useState<string | null>(null);
  const canUpdate = canCall(engineId, RpcMethods.KoeUpdateAgent.name);
  const locked = !canUpdate || busy || engine?.isConnected !== true;
  const nameOf = (agent: string) => choice.agents.find((option) => option.agent === agent)?.name ?? agent;
  const stateText = (state: Parameters<typeof koeAgentStateText>[0]) => {
    const key = koeAgentStateText(state);
    return key === null ? null : t(key);
  };
  const current = choice.agent;
  // The saved agent stays shown even when the engine no longer lists it.
  const options = [
    ...choice.agents.map((option) => {
      const reason = stateText(option.state);
      return {
        value: option.agent,
        label: reason === null ? option.name : `${option.name} · ${reason}`,
        icon: agentIcon(option.agent),
        disabled: option.state !== "available",
      };
    }),
    ...(current === undefined || choice.agents.some((option) => option.agent === current) ? [] : [{ value: current, label: current, icon: agentIcon(current), disabled: true }]),
  ];
  const currentReason = current === undefined ? null : stateText(choice.state);
  const change = (agent: string) =>
    void send(() => app.dispatcher.request(engineId, RpcMethods.KoeUpdateAgent, { agent })).then((result) => {
      // The engine tells the change as Koe's `session.upsert`; read it again so the field never keeps a refused choice.
      if (result.kind === "done") void app.dispatcher.loadList(engineId, KOE_AGENT, null);
    });
  return (
    <div className="koe-koe-settings" data-engine={engineId} data-settings="agent" data-agent={current ?? ""} data-read-only={canUpdate ? "false" : "true"}>
      {!canUpdate && (
        <p className="koe-koe-settings-note" data-note="read-only">
          {t("koe_settings_read_only_reason")}
        </p>
      )}
        <FormRow data-setting="agent" label={t("koe_agent_field")} detail={t("agents_koe_hint")}>
          <Select
            size="sm"
            aria-label={t("koe_agent_field")}
            value={current ?? ""}
            placeholder={t("koe_agent_none")}
            icon={current === undefined ? undefined : agentIcon(current)}
            disabled={locked}
            options={options}
            onChange={(agent) => {
              if (agent !== current) setAsking(agent);
            }}
          />
        </FormRow>
        {current !== undefined && currentReason !== null && (
          <p className="koe-koe-settings-note" data-note="agent-unavailable">
            {`${currentReason} · ${t("koe_agent_unavailable_note", nameOf(current))}`}
          </p>
        )}
      {error !== null && (
        <p className="koe-koe-settings-error" role="alert">
          {error}
        </p>
      )}
      {asking !== null && (
        <ConfirmDialog
          title={t("koe_agent_confirm_title", nameOf(asking))}
          message={t("koe_agent_confirm_message", nameOf(asking))}
          confirm={t("koe_agent_confirm_change")}
          onConfirm={() => {
            const agent = asking;
            setAsking(null);
            change(agent);
          }}
          onCancel={() => setAsking(null)}
        />
      )}
    </div>
  );
}
