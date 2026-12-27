/*
 * The selected engine's defaults and co-authorship follow its agent catalogue.
 */
import { Button, FormGroup, FormRow, Notice, Select, type SettingsSection, Switch, useEngine } from "@koe/shell";
import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { KoeAgentSettings } from "../koe/KoeSettings";
import { type AgentEntry, type CommonChange, pendingKey, planAgentChoices, sessionAgentChoices } from "./agentSettings";
import { type AgentSettingsData, useAgentSettings } from "./useAgentSettings";
import "./agents.css";

/** The id of the section «Por defecto». */
export const AGENT_DEFAULTS_SECTION_ID = "sessions.agent-defaults";
/** The id of the section «Coautoría». */
export const CO_AUTHORSHIP_SECTION_ID = "sessions.co-authorship";

/** The section while the engine is connected; nothing otherwise. */
function WhileConnected({ engineId, render }: { engineId: string; render: (engineId: string) => ReactNode }) {
  const engine = useEngine(engineId);
  return engine?.isConnected ? render(engineId) : null;
}

/** A refused write of a common value: back at the engine's value, with its reason. */
export function CommonProblem({ data }: { data: AgentSettingsData }) {
  const t = useText();
  if (data.view.problem === null) return null;
  return (
    <Notice tone="error" className="koe-agents-problem" actions={<Button size="sm" onClick={() => data.model.dismissProblem()}>{t("close")}</Button>}>
      {data.problemText(data.view.problem)}
    </Notice>
  );
}

/**
 * One default agent: a select of the agents it may be, or, when there is only one, that agent's name
 * with nothing to choose.
 */
function DefaultAgentRow(props: { setting: "session_agent" | "plan_agent"; label: string; choices: readonly AgentEntry[]; current: string; data: AgentSettingsData }) {
  const { setting, choices, data } = props;
  const t = useText();
  const hint = t(setting === "session_agent" ? "agents_session_hint" : "agents_plan_hint");
  const value = data.model.shown(pendingKey(setting), props.current);
  const chosen = choices.find((entry) => entry.agent.id === value);
  if (choices.length <= 1) {
    return <FormRow label={props.label} detail={hint} value={chosen?.agent.name ?? value} data-setting={setting} data-single="true" />;
  }
  return (
    <FormRow label={props.label} detail={hint} data-setting={setting}>
      <Select
        size="sm"
        icon={chosen?.icon}
        disabled={!data.canWrite}
        value={value}
        options={choices.map((entry) => ({ value: entry.agent.id, label: entry.agent.name, icon: entry.icon, disabled: entry.status !== "available" }))}
        onChange={(id) => void data.model.changeCommon({ field: setting, value: id } as CommonChange, data.held)}
      />
    </FormRow>
  );
}

function AgentDefaults({ engineId }: { engineId: string }) {
  const t = useText();
  const data = useAgentSettings(engineId);
  const { catalog, settings } = data;
  if (catalog === undefined || settings === undefined) return null;
  return (
    <div className="koe-agents-common" data-engine={engineId} data-part="defaults">
      <CommonProblem data={data} />
      <FormGroup title={t("agents_defaults_section")} icon="star">
        <DefaultAgentRow
          setting="session_agent"
          label={t("agents_default_session_agent")}
          choices={sessionAgentChoices(catalog, settings)}
          current={settings.sessionAgent}
          data={data}
        />
        <DefaultAgentRow setting="plan_agent" label={t("agents_default_plan_agent")} choices={planAgentChoices(catalog, settings)} current={settings.planAgent} data={data} />
        <KoeAgentSettings key={engineId} engineId={engineId} />
      </FormGroup>
    </div>
  );
}

function CoAuthorship({ engineId }: { engineId: string }) {
  const t = useText();
  const data = useAgentSettings(engineId);
  const { settings } = data;
  if (settings === undefined) return null;
  // The Mac's switch, «Atribuir la coautoría al agente»: on is the engine's `co_authorship`.
  const kept = data.model.shown(pendingKey("co_authorship"), settings.coAuthorship);
  return (
    <div className="koe-agents-common" data-engine={engineId} data-part="co-authorship">
      <CommonProblem data={data} />
      <FormGroup title={t("agents_co_authorship")} icon="person.2">
        <FormRow label={t("agents_co_authorship_toggle")} detail={t("agents_co_authorship_footer")} data-setting="co_authorship">
          <Switch checked={kept} disabled={!data.canWrite} onChange={(on) => void data.model.changeCommon({ field: "co_authorship", value: on }, data.held)} />
        </FormRow>
      </FormGroup>
    </div>
  );
}

/** The defaults follow the expandable catalogue. */
export const agentDefaultsSection: SettingsSection = {
  id: AGENT_DEFAULTS_SECTION_ID,
  category: "agent",
  order: 15,
  title: "agents_defaults_section",
  scope: "engine",
  // It draws its own titled group, so that without a connection there is no empty header.
  titledGroups: true,
  render: ({ engineId }) => (engineId === undefined ? null : <WhileConnected engineId={engineId} render={(id) => <AgentDefaults engineId={id} />} />),
};

/** «Coautoría»: after the agents (10). */
export const coAuthorshipSection: SettingsSection = {
  id: CO_AUTHORSHIP_SECTION_ID,
  category: "agent",
  order: 25,
  title: "agents_co_authorship",
  scope: "engine",
  // It draws its own titled group, so that without a connection there is no empty header.
  titledGroups: true,
  render: ({ engineId }) => (engineId === undefined ? null : <WhileConnected engineId={engineId} render={(id) => <CoAuthorship engineId={id} />} />),
};
