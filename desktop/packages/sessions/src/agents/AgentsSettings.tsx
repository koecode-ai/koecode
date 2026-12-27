/*
 * Settings › Agentes: independent rows for the available agents and a compact group for the others. Everything comes
 * from the engine picked in the common engine picker and every change goes to it (`agentSettings.ts`). Read only, with
 * its reason, where the connection may not write or the engine is offline.
 */
import { Button, Dialog, effortName, engineName, FormGroup, FormRow, Icon, ModelSelect, Notice, Select, type SettingsSection, SourceIcon, Spinner, Switch, TextField, type TextKey, useApp, useCanCall, useEngine, useStateValue } from "@koe/shell";
import { openUrl } from "@koe/platform";
import type { ActionProblem } from "@koe/state";
import { useText } from "@koe/texts";
import { type AgentSettings, type PermissionMode, RpcMethods } from "@koecode/koewire";
import { type ReactNode, useId, useState } from "react";
import { useEngineText } from "../engineText";
import { AGENT_CATALOG, agentCatalogs, agentStatusKey } from "../manage/newSession";
import {
  type AgentEntry,
  type AgentSettingsModel,
  type SwitchLock,
  addAgentParams,
  agentsPage,
  chosenEffort,
  chosenMode,
  chosenModel,
  effortChoices,
  modeChoices,
  modelChoices,
  newSessionLock,
  pendingKey,
  plansLock,
} from "./agentSettings";
import { useAgentSettings } from "./useAgentSettings";
import "./agents.css";

/** The id of the section «Agentes» in Settings › Agentes. */
export const AGENTS_SECTION_ID = "sessions.agents";

/** Labels only. The selected engine supplies the options, including modes unknown to this app. */
const MODE_TEXTS: Readonly<Partial<Record<string, { title: TextKey; description: TextKey }>>> = {
  default: { title: "agent_mode_default", description: "agent_mode_default_detail" },
  acceptEdits: { title: "permission_mode_accept_edits", description: "agent_mode_accept_edits_detail" },
  autoMode: { title: "agent_mode_auto", description: "agent_mode_auto_detail" },
  bypassPermissions: { title: "agent_mode_bypass", description: "agent_mode_bypass_detail" },
  plan: { title: "agent_mode_plan", description: "agent_mode_plan_detail" },
};

/** The text key of why a switch is locked. */
const LOCK_TEXTS: Readonly<Record<Exclude<SwitchLock, null>, TextKey>> = {
  session_default: "agent_is_default_reason",
  plan_default: "agent_is_default_reason",
  no_plans: "agent_lock_no_plans",
};

/** «Agentes»: per engine, under the common engine picker. */
export function AgentsSettingsSection({ engineId }: { engineId: string }) {
  const engine = useEngine(engineId);
  const t = useText();
  if (!engine?.isConnected) return <Notice tone="info" role="note" data-note="offline">{t("engine_remedy_unreachable")}</Notice>;
  return <AgentsSettings key={engineId} engineId={engineId} />;
}

/** The section of Settings › Agentes, before «Servidores MCP» (20): it draws its own titled groups. */
export const agentsSettingsSection: SettingsSection = {
  id: AGENTS_SECTION_ID,
  category: "agent",
  order: 10,
  title: "agents_settings_title",
  scope: "engine",
  titledGroups: true,
  render: ({ engineId }) => (engineId === undefined ? null : <AgentsSettingsSection engineId={engineId} />),
};

function AgentsSettings({ engineId }: { engineId: string }) {
  const t = useText();
  const app = useApp();
  const canCall = useCanCall();
  const { connected, model, view, catalog, held, settings, canWrite, problemText } = useAgentSettings(engineId, true);
  const page = agentsPage(catalog, settings);

  const engine = useEngine(engineId);
  const title = engine ? engineName(engine, t) : "";
  const [checking, setChecking] = useState(false);
  const [recheckProblem, setRecheckProblem] = useState<ActionProblem | null>(null);
  const [adding, setAdding] = useState(false);
  const [searched, setSearched] = useState<ReadonlySet<string> | null>(null);
  const [added, setAdded] = useState<string | null>(null);

  const canAdd = connected && canCall(engineId, RpcMethods.AgentsAdd.name);
  const canRemove = connected && canCall(engineId, RpcMethods.AgentsRemove.name);

  if (catalog === undefined || held === undefined) {
    return (
      <div className="koe-agents-loading" role="status">
        <Spinner />
        {t("agents_loading")}
      </div>
    );
  }

  const recheck = async () => {
    setChecking(true);
    setAdded(null);
    setSearched(null);
    setRecheckProblem(null);
    const problem = await model.recheck(() => app.dispatcher.loadList(engineId, agentCatalogs, AGENT_CATALOG));
    setRecheckProblem(problem);
    if (!problem) setSearched(new Set(page.detected.map((entry) => entry.agent.id)));
    setChecking(false);
  };

  const notices = (
    <>
      {connected && !canWrite && (
        <Notice tone="info" role="note" className="koe-agents-read-only" data-note="read-only">
          {t("agents_read_only")}
        </Notice>
      )}
      {view.problem !== null && (
        <Notice tone="error" className="koe-agents-problem" actions={<Button size="sm" onClick={() => model.dismissProblem()}>{t("close")}</Button>}>
          {problemText(view.problem)}
        </Notice>
      )}
    </>
  );

  const { detected: installed, more } = page;
  const item = (entry: AgentEntry) => (
    <AgentItem key={entry.agent.id} entry={entry}>
      <AgentPage entry={entry} model={model} held={held} canWrite={canWrite} canRemove={canRemove} problemText={problemText} />
    </AgentItem>
  );

  return (
    <div className="koe-agents" data-engine={engineId}>
      {notices}
      {page.current === undefined && (
        <Notice tone="warning" role="note" className="koe-agents-none" data-note="no-default">
          {t("agents_none_available")}
        </Notice>
      )}
      <FormGroup title={t("agents_in_engine", title)} icon="sparkles" className="koe-agents-list" data-list="agents">
        {installed.map(item)}
        {installed.length === 0 && <p className="koe-agents-empty">{t("agents_detected_none")}</p>}
        <div className="koe-agents-recheck">
          <Button size="sm" icon="arrow.clockwise" data-action="recheck" disabled={!connected || checking} onClick={() => void recheck()}>
            {t(checking ? "agents_searching_now" : "agents_check_again")}
          </Button>
          {checking && <Spinner />}
          {canAdd && <Button size="sm" icon="plus" data-action="add-agent" onClick={() => { setAdded(null); setSearched(null); setAdding(true); }}>
            {t("agents_add_agent")}
          </Button>}
          {!canAdd && <span className="koe-agents-note" data-note="add-unavailable">
            {t("agents_add_unavailable")}
          </span>}
          {recheckProblem !== null && <span className="koe-agents-error">{problemText(recheckProblem)}</span>}
          {searched && installed.every((entry) => searched.has(entry.agent.id)) && <span role="status" data-note="unchanged">{t("agents_none_new")}</span>}
          {added && <span role="status">{t("agents_check_success", added)}</span>}
        </div>
      </FormGroup>
      {more.length > 0 && (
        <FormGroup title={t("agents_other_agents")} icon="square.grid.2x2" className="koe-agents-list" data-list="more">
          {more.map(item)}
        </FormGroup>
      )}
      {adding && canAdd && <AddAgentDialog engine={title} model={model} problemText={problemText} onClose={(name) => { setAdded(name); setAdding(false); }} />}
    </div>
  );
}

/**
 * «Añadir agente»: a name and the command line in one field, split into the executable and its
 * arguments. Nothing is sent while either is empty, nor twice while the engine answers; the engine checks the rest,
 * and its reason shows next to the field with the form still open and what was typed.
 */
function AddAgentDialog({ engine, model, problemText, onClose }: { engine: string; model: AgentSettingsModel; problemText: (problem: ActionProblem) => string; onClose: (added: string | null) => void }) {
  const t = useText();
  const [name, setName] = useState("");
  const [command, setCommand] = useState("");
  const [sending, setSending] = useState(false);
  const [refusal, setRefusal] = useState<string | null>(null);
  const ready = addAgentParams(name, command) !== null;
  const add = async () => {
    if (!ready || sending) return;
    setSending(true);
    setRefusal(null);
    const problem = await model.addAgent(name, command);
    setSending(false);
    if (problem === null) onClose(name.trim());
    else setRefusal(problemText(problem));
  };
  return (
    <Dialog
      open
      title={refusal ? t("agents_check_failed") : t("agents_add_in_engine", engine)}
      className="koe-agents-add"
      primary={{ label: t(refusal ? "retry" : "agents_add_agent_confirm"), onAction: () => void add(), disabled: !ready || sending }}
      cancel={sending ? undefined : { onAction: () => onClose(null) }}
    >
      <div className="koe-agents-add-form" aria-busy={sending}>
        <p className="koe-agents-add-intro">{t("agents_add_intro")}</p>
        <FormGroup>
          <FormRow label={t("agents_add_agent_name")} data-field="name">
            <TextField disabled={sending} value={name} placeholder={t("agents_add_name_placeholder")} onChange={(value) => { setName(value); setRefusal(null); }} />
          </FormRow>
          <FormRow label={t("agents_add_agent_command")} detail={t("agents_add_command_hint")} data-field="command">
            <TextField
              value={command}
              disabled={sending}
              placeholder={t("agents_add_command_placeholder")}
              invalid={refusal !== null}
              spellCheck={false}
              autoCapitalize="off"
              autoCorrect="off"
              onChange={(text) => {
                setCommand(text);
                setRefusal(null);
              }}
            />
          </FormRow>
        </FormGroup>
        {refusal !== null && (
          <p className="koe-agents-error" role="alert" data-part="add-error">
            {refusal}
          </p>
        )}
        {sending && <span role="status"><Spinner /> {t("agents_checking_command")}</span>}
      </div>
    </Dialog>
  );
}

function AgentSummary({ entry }: { entry: AgentEntry }) {
  const t = useText();
  const model = chosenModel(entry);
  const effort = chosenEffort(entry);
  const mode = chosenMode(entry);
  const known = mode && MODE_TEXTS[mode];
  const summary = [
    entry.agent.models?.find((item) => item.value === model)?.displayName ?? model ?? t("agents_default_summary"),
    effort && entry.agent.efforts?.length ? t("agents_effort_summary", effortName(effort, entry.agent.efforts.find((item) => item.value === effort)?.displayName, t)) : null,
    entry.agent.permissionModes?.length ? (known ? t(known.title) : mode) : null,
    entry.config?.newSession === false && t("agents_hidden_summary"),
    entry.config?.plans === false && t("agents_plans_summary"),
  ].filter(Boolean).join("\u00a0· ");
  return <span className="koe-agents-summary">{summary}</span>;
}

/**
 * The agent's name over the version of its CLI, when the engine gives one. An installed agent the engine cannot run
 * says why instead: the reason names the version.
 */
function AgentName({ entry: { agent, status } }: { entry: AgentEntry }) {
  const engineText = useEngineText();
  const reason = status === "unavailable" ? agent.unavailable : undefined;
  return (
    <span className="koe-agents-row-main">
      <span className="koe-agents-row-name">{agent.name}</span>
      {reason !== undefined ? (
        <span className="koe-agents-row-reason">{engineText(reason)}</span>
      ) : (
        agent.version !== undefined && <span className="koe-agents-row-version">{agent.version}</span>
      )}
    </span>
  );
}

function AgentItem({ entry, children }: { entry: AgentEntry; children: ReactNode }) {
  const contentId = useId();
  const [open, setOpen] = useState(false);
  const t = useText();
  const status = agentStatusKey(entry.status);
  const url = entry.agent.installUrl;
  const [failed, setFailed] = useState(false);
  if (status && !entry.userAdded) {
    return (
      <div className="koe-agents-row" data-agent={entry.agent.id}>
        <SourceIcon source={entry.icon} size={AGENT_LOGO_SIZE} className="koe-agents-row-icon" />
        <AgentName entry={entry} />
        <span className="koe-agents-summary" data-mark="status">{t(status)}</span>
        {entry.status === "not_installed" && url?.startsWith("https://") && (
          <Button size="sm" onClick={() => void openUrl(url).catch(() => setFailed(true))}>{t("install")}</Button>
        )}
        {failed && <span role="alert">{t("session_action_failed")}</span>}
      </div>
    );
  }
  return (
    <div className="koe-agents-item" data-agent={entry.agent.id} data-open={open || undefined}>
      <button type="button" className="koe-agents-row" data-agent={entry.agent.id} aria-expanded={open} aria-controls={contentId} title={entry.agent.name} onClick={() => setOpen(!open)}>
        <SourceIcon source={entry.icon} size={AGENT_LOGO_SIZE} className="koe-agents-row-icon" />
        <AgentName entry={entry} />
        {status ? <span className="koe-agents-summary">{t(status)}</span> : !open && <AgentSummary entry={entry} />}
        <Icon name={open ? "chevron.down" : "chevron.right"} size={12} className="koe-agents-row-chevron" />
      </button>
      {open && (
        <div id={contentId} className="koe-agents-item-content">
          {children}
        </div>
      )}
    </div>
  );
}

/** An agent's logo in its row. */
const AGENT_LOGO_SIZE = 18;

/**
 * The expanded row offers only the fields supported by this agent.
 */
function AgentPage(props: {
  entry: AgentEntry;
  model: AgentSettingsModel;
  held: AgentSettings | undefined;
  canWrite: boolean;
  canRemove: boolean;
  problemText: (problem: ActionProblem) => string;
}) {
  const { entry, model, held, canWrite } = props;
  const t = useText();
  const engineText = useEngineText();
  useStateValue(model.view);
  const id = entry.agent.id;
  const modes = modeChoices(entry);
  const models = modelChoices(entry);
  const efforts = effortChoices(entry);
  const mode = model.shown<PermissionMode | undefined>(pendingKey("permission_mode", id), chosenMode(entry));
  const modelValue = model.shown<string | null>(pendingKey("model", id), chosenModel(entry));
  const effortValue = model.shown<string | null>(pendingKey("effort", id), chosenEffort(entry));
  const newSession = model.shown(pendingKey("new_session", id), entry.config?.newSession ?? true);
  const plans = model.shown(pendingKey("plans", id), entry.config?.plans ?? false);
  const sessionLock = newSessionLock(entry);
  const planLock = plansLock(entry);
  const modeText = (value: string) => MODE_TEXTS[value];
  const modeLabel = (value: string, offered: boolean) => {
    const known = modeText(value);
    const label = known === undefined ? value : t(known.title);
    return offered ? label : t("agents_not_offered", label);
  };
  const effortLabel = (value: string | null, display: string | undefined, offered: boolean) => {
    const label = value === null ? t("agent_model_agents_default") : effortName(value, display, t);
    return offered ? label : t("agents_not_offered", label);
  };
  const modeDescription = mode === undefined ? undefined : modeText(mode);
  // A model or effort value null is «El del agente»: the select needs a string.
  const AGENT_MODEL = "";
  const AGENT_EFFORT = "";

  return (
    <div className="koe-agents-page" data-agent={id}>
      {entry.agent.lastError !== undefined && (
        <Notice tone="error" role="note" className="koe-agents-last-error" data-part="last-error">
          {engineText(entry.agent.lastError)}
        </Notice>
      )}
      {entry.agent.limitations !== undefined && (
        <FormGroup title={t("agent_limitations")} data-part="limitations">
          <p className="koe-agents-limitations">{engineText(entry.agent.limitations)}</p>
        </FormGroup>
      )}
      {entry.status === "available" && <FormGroup data-part="settings">
        {models.length > 0 && (
          <FormRow label={t("agents_model_label")} data-setting="model">
            <ModelSelect
              size="sm"
              disabled={!canWrite}
              models={entry.agent.models ?? []}
              first={{ value: AGENT_MODEL, label: t("agent_model_agents_default") }}
              value={modelValue ?? AGENT_MODEL}
              onChange={(value) => void model.changeAgent(id, { field: "model", value: value === AGENT_MODEL ? null : value }, held)}
            />
          </FormRow>
        )}
        {efforts.length > 0 && (
          <FormRow label={t("agents_effort")} data-setting="effort">
            <Select
              size="sm"
              disabled={!canWrite}
              value={effortValue ?? AGENT_EFFORT}
              options={efforts.map((choice) => ({
                value: choice.value ?? AGENT_EFFORT,
                label: effortLabel(choice.value, choice.option?.displayName, choice.offered),
                disabled: !choice.offered,
              }))}
              onChange={(value) => void model.changeAgent(id, { field: "effort", value: value === AGENT_EFFORT ? null : value }, held)}
            />
          </FormRow>
        )}
        {modes.length > 0 && (
          <FormRow
            label={t("agents_permissions_label")}
            detail={modeDescription === undefined ? undefined : t(modeDescription.description)}
            data-setting="permission_mode"
          >
            <Select
              size="sm"
              disabled={!canWrite}
              value={mode ?? ""}
              options={modes.map((choice) => ({ value: choice.mode as string, label: modeLabel(choice.mode, choice.offered), disabled: !choice.offered }))}
              onChange={(value) => void model.changeAgent(id, { field: "permission_mode", value: value as PermissionMode }, held)}
            />
          </FormRow>
        )}
        <FormRow label={t("agent_show_in_new_session")} detail={sessionLock && t(LOCK_TEXTS[sessionLock])} data-setting="new_session">
          <Switch
            checked={newSession}
            disabled={!canWrite || sessionLock !== null}
            onChange={(value) => void model.changeAgent(id, { field: "new_session", value }, held)}
          />
        </FormRow>
        <FormRow label={t("agent_use_in_plans")} detail={planLock && t(LOCK_TEXTS[planLock])} data-setting="plans">
          <Switch checked={plans} disabled={!canWrite || planLock !== null} onChange={(value) => void model.changeAgent(id, { field: "plans", value }, held)} />
        </FormRow>
      </FormGroup>}
      {entry.userAdded && <UserAgentCommand entry={entry} model={model} canRemove={props.canRemove} problemText={props.problemText} />}
    </div>
  );
}

/** The command of an agent the user added and «Quitar agente», with its confirmation; included agents have neither. */
function UserAgentCommand(props: { entry: AgentEntry; model: AgentSettingsModel; canRemove: boolean; problemText: (problem: ActionProblem) => string }) {
  const { entry, model, canRemove } = props;
  const t = useText();
  const [confirming, setConfirming] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const line = [entry.agent.command ?? "", ...(entry.agent.args ?? [])].map((word) => (/\s/.test(word) ? `"${word}"` : word)).join(" ");
  const remove = async () => {
    setConfirming(false);
    setRemoving(true);
    const found = await model.removeAgent(entry.agent.id);
    setRemoving(false);
    setProblem(found === null ? null : props.problemText(found));
  };
  return (
    <FormGroup title={t("agent_user_command")} data-part="user-agent">
      <FormRow label={t("agents_add_agent_command")} value={<code className="koe-agents-command-text" title={line}>{line}</code>} data-setting="command" />
      <div className="koe-agents-remove">
        <Button size="sm" variant="destructive" icon="trash" data-action="remove-agent" disabled={!canRemove || removing} onClick={() => setConfirming(true)}>
          {t("agents_remove_action")}
        </Button>
        {removing && <Spinner />}
        {!canRemove && <span className="koe-agents-note">{t("agents_remove_unavailable")}</span>}
        {problem !== null && (
          <span className="koe-agents-error" role="alert" data-part="remove-error">
            {problem}
          </span>
        )}
      </div>
      <Dialog
        open={confirming}
        role="alertdialog"
        title={t("agent_remove_confirm", entry.agent.name)}
        className="koe-agents-remove-confirm"
        primary={{ label: t("agents_remove_button"), destructive: true, onAction: () => void remove() }}
        cancel={{ onAction: () => setConfirming(false) }}
      >
        <p className="koe-agents-dialog-detail">{t("agents_remove_detail")}</p>
      </Dialog>
    </FormGroup>
  );
}
