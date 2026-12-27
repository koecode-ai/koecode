/*
 * The welcome's steps of this feature, between the welcome's first and last pages: «Tus agentes» (the agents the own
 * engine can run, from its catalogue) and linking the phone. The engine itself shows only when it fails. Remote
 * access is in Settings › Devices, not in the welcome. None holds «Siguiente». The voice test goes between the two (see
 * `WELCOME_STEP_ORDER`).
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import {
  Button,
  Icon,
  Notice,
  type OnboardingStep,
  OnboardingPage,
  type OwnEngineStatus,
  Pill,
  SourceIcon,
  Spinner,
  useApp,
  useCanCall,
  useEngine,
} from "@koe/shell";
import { AGENT_CATALOG, AGENT_SETTINGS, agentCatalogs, agentIcon, agentStatus, agentSettingsHeld, useEngineText } from "@koe/sessions";
import type { HeldListKind } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { type ReactNode, useCallback, useEffect, useId, useState } from "react";
import { useHeldDevices } from "../devices/DevicesSection";
import { LinkDeviceSheetHost, openLinkDevice } from "../devices/LinkDeviceSheet";
import { useEngineServices } from "../services";
import { type AgentsView, WELCOME_STEP_ORDER, type WelcomeAgent, agentsView, isReady, welcomeAgent } from "./agents";
import { DevicesArt, StoreBadges } from "./mobileApps";
import "./welcome.css";

/** The supervisor's status of the own engine, heard while shown and read again on each `nonce`. */
function useOwnEngineStatus(nonce: number): OwnEngineStatus | null {
  const supervisor = useApp().supervisor;
  const [status, setStatus] = useState<OwnEngineStatus | null>(null);
  useEffect(() => {
    if (supervisor === undefined) return;
    return supervisor.onChange((next) => setStatus(next));
  }, [supervisor]);
  useEffect(() => {
    if (supervisor === undefined) return;
    let live = true;
    void supervisor.status().then(
      (now) => {
        if (live) setStatus(now);
      },
      () => {},
    );
    return () => {
      live = false;
    };
  }, [supervisor, nonce]);
  return status;
}

/** The own engine's list `kind`, held while shown once the engine is connected; asked again on each `nonce`. */
function useHeldOwnList<Key, Params, Result, List>(kind: HeldListKind<Key, Params, Result, List>, key: Key, nonce: number): List | undefined {
  const app = useApp();
  const own = useEngine(OWN_ENGINE_ID);
  const canCall = useCanCall();
  const ready = own?.isConnected === true && canCall(OWN_ENGINE_ID, kind.method.name);
  useEffect(() => {
    if (!ready) return;
    void app.dispatcher.loadList(OWN_ENGINE_ID, kind, key);
    return () => app.client.store(OWN_ENGINE_ID)?.release(kind, key);
  }, [app, ready, kind, key, nonce]);
  return ready ? own.state.heldList(kind, key) : undefined;
}

/** The px size of an agent's icon in the step's rows (the Mac's requirement row, OnboardingView.swift). */
export const WELCOME_AGENT_ICON_SIZE = 30;
/** The px size of a row's trailing mark: `.font(.system(size: 24))` (OnboardingView.swift). */
const AGENT_MARK_SIZE = 24;

/**
 * An agent's row: its icon, its name over its version and a detail, and at the trailing edge a green check or its
 * «Instalar». An installed one the engine cannot run has neither (its page does not update it), and says why under its name.
 */
function AgentRow({ agent, detail, onInstall }: { agent: WelcomeAgent; detail?: ReactNode; onInstall: ((url: string) => void) | undefined }): ReactNode {
  const t = useText();
  const engineText = useEngineText();
  const url = agent.installUrl;
  const ready = isReady(agent);
  let mark: ReactNode = null;
  if (ready) mark = <Icon name="checkmark.circle.fill" size={AGENT_MARK_SIZE} />;
  else if (!agent.installed && url !== undefined && onInstall !== undefined)
    mark = (
      <Button variant={detail ? "primary" : "default"} size="sm" data-action="install" onClick={() => onInstall(url)}>
        {t("install")}
      </Button>
    );
  return (
    <li className="koe-requirement koe-welcome-agent" data-agent={agent.id} data-state={ready ? "ok" : "missing"}>
      <SourceIcon source={agentIcon(agent.id)} size={WELCOME_AGENT_ICON_SIZE} className="koe-welcome-agent-icon" />
      <span className="koe-requirement-main">
        <span className="koe-requirement-label">{agent.name}</span>
        {agent.blocked !== undefined ? (
          <span className="koe-requirement-detail" data-text="detail">{engineText(agent.blocked)}</span>
        ) : (agent.version !== undefined || detail !== undefined) && (
          <span className="koe-requirement-detail" data-text="detail">
            {agent.version !== undefined && <span data-text="version">{agent.version}</span>}
            {detail !== undefined && <Pill tone="info">{detail}</Pill>}
          </span>
        )}
      </span>
      <span className="koe-requirement-mark">{mark}</span>
    </li>
  );
}

/** «Ver otros agentes»: the agents not shown above, folded until asked for. */
function OtherAgents({ agents, onInstall }: { agents: readonly WelcomeAgent[]; onInstall: ((url: string) => void) | undefined }): ReactNode {
  const t = useText();
  const [open, setOpen] = useState(false);
  const id = useId();
  if (agents.length === 0) return null;
  return (
    <div className="koe-welcome-others">
      <Button variant="link" size="sm" data-action="other-agents" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
        {open ? t("welcome_agents_hide_others") : t("welcome_agents_show_others", agents.length)}
      </Button>
      {open && (
        <ul id={id} className="koe-requirements-list" data-list="others">
          {agents.map((agent) => (
            <AgentRow key={agent.id} agent={agent} onInstall={onInstall} />
          ))}
        </ul>
      )}
    </div>
  );
}


/**
 * «Tus agentes»: the agents of the own engine's catalogue, nothing to choose. The installed ones with their icon and a
 * check, the engine's default marked; with none, «Instala un agente para empezar» with the agent to install first; the
 * rest behind «Ver otros agentes». The engine shows only when it failed, with what to do.
 */
export function AgentsStep({ setForwardProminent }: { setForwardProminent?: (prominent: boolean) => void }): ReactNode {
  const t = useText();
  const app = useApp();
  const services = useEngineServices();
  const own = useEngine(OWN_ENGINE_ID);
  const [nonce, setNonce] = useState(0);
  const status = useOwnEngineStatus(nonce);
  const catalog = useHeldOwnList(agentCatalogs, AGENT_CATALOG, nonce);
  const settings = useHeldOwnList(agentSettingsHeld, AGENT_SETTINGS, nonce);
  const failed = status?.state === "error" || own?.status === "incompatible";
  // «Volver a buscar» looks for the CLIs again (each agents.list does) and, with the engine failed, starts it.
  const recheck = useCallback(() => {
    const supervisor = app.supervisor;
    if (failed && supervisor !== undefined) void supervisor.ensure().then(() => setNonce((n) => n + 1), () => setNonce((n) => n + 1));
    else setNonce((n) => n + 1);
  }, [app, failed]);
  const open = services === null ? undefined : (url: string) => void services.openUrl(url).catch(() => {});

  useEffect(() => {
    if (failed) app.log("welcome_engine_failed", { reason: status?.state === "error" ? status.reason.kind : "incompatible" });
  }, [app, failed, status]);
  const view: AgentsView | null = !failed && catalog !== undefined ? agentsView(catalog.agents.map(welcomeAgent), settings?.sessionAgent) : null;
  // The recommended agent's «Instalar» is the page's one primary button: «Siguiente» steps back meanwhile.
  const ownPrimary = view?.kind === "none" && view.featured.some((agent) => agent.id === "claude_code" && !agent.installed && agent.installUrl !== undefined) && open !== undefined;
  useEffect(() => {
    setForwardProminent?.(!ownPrimary);
    return () => setForwardProminent?.(true);
  }, [setForwardProminent, ownPrimary]);

  const checkAgain = (
    <Button variant={failed ? "primary" : "default"} data-action="check-again" onClick={recheck}>
      {failed ? t("retry") : t("welcome_agents_rescan")}
    </Button>
  );
  let body: ReactNode;
  if (failed) {
    body = (
      <Notice tone="error" icon="exclamationmark.circle" className="koe-welcome-engine-error" data-engine-error="" title={t("welcome_engine_failed")} actions={checkAgain}>
        {t("welcome_engine_retry_hint")}
      </Notice>
    );
  } else if (view === null) {
    body = (
      <div className="koe-welcome-searching" data-state="searching">
        <Spinner />
        <span>{t("welcome_agents_searching")}</span>
      </div>
    );
  } else if (view.kind === "found") {
    body = (
      <>
        <ul className="koe-requirements-list" data-list="installed">
          {view.installed.map((agent) => (
            <AgentRow key={agent.id} agent={agent} detail={agent.id === view.defaultId ? t("welcome_agents_default") : undefined} onInstall={open} />
          ))}
        </ul>
        {view.defaultId !== undefined && <p className="koe-requirements-hint">{t("welcome_agents_default_hint", t("settings"))}</p>}
        <OtherAgents agents={view.others} onInstall={open} />
      </>
    );
  } else {
    body = (
      <>
        <ul className="koe-requirements-list" data-list="featured">
          {view.featured.map((agent) => (
            <AgentRow key={agent.id} agent={agent} detail={agent.id === "claude_code" ? t("welcome_agents_recommended") : undefined} onInstall={open} />
          ))}
        </ul>
        <OtherAgents agents={view.others} onInstall={open} />
      </>
    );
  }
  const subtitle = view?.kind === "found" ? t("welcome_agents_found") : view?.kind === "none" ? t("welcome_agents_none") : undefined;
  return (
    <OnboardingPage
      className="koe-welcome-step koe-welcome-agents"
      data-state={failed ? "engine_failed" : (view?.kind ?? "searching")}
      title={t("welcome_agents_title")}
      subtitle={subtitle}
    >
      {body}
      {view !== null && (
        <div className="koe-welcome-rescan">
          {view.kind === "found" ? t("welcome_agents_another") : t("welcome_agents_installed")}
          {checkAgain}
        </div>
      )}
    </OnboardingPage>
  );
}

/**
 * «Vincula tu móvil»: the phone, tablet and watch over the title; under the text, the stores' badges, each a link to
 * the app's listing in the app's language, opened in the system's browser; then «Vincular dispositivo», the same as
 * Settings'. It can be skipped.
 */
export function LinkPhoneStep(): ReactNode {
  const { t, language } = useTexts();
  const services = useEngineServices();
  const open = services === null ? undefined : (url: string) => void services.openUrl(url).catch(() => {});
  return (
    <OnboardingPage className="koe-welcome-step koe-link-phone-step" art={<DevicesArt />} title={t("welcome_link_phone_title")} subtitle={t("welcome_link_phone_message")}>
      <StoreBadges language={language} open={open} />
      <Button variant="primary" icon="link.badge.plus" data-action="link-phone" onClick={() => openLinkDevice()}>
        {t("pair_device")}
      </Button>
      <p className="koe-requirements-hint koe-link-phone-later">{t("welcome_link_phone_later", t("settings"), t("settings_engines"))}</p>
      <LinkDeviceSheetHost />
    </OnboardingPage>
  );
}

function Compatibility(): ReactNode {
  const t = useText();
  const catalog = useHeldOwnList(agentCatalogs, AGENT_CATALOG, 0);
  if (!catalog?.agents.length) return null;
  return (
    <footer className="koe-welcome-compatible">
      {t("welcome_compatible")}
      <div>
        {catalog.agents.map(({ id, name }) => (
          <span key={id} title={name}><SourceIcon source={agentIcon(id)} size={28} /></span>
        ))}
      </div>
    </footer>
  );
}

function SummaryRow({ item, label, detail, done }: {
  item: "agent" | "voice" | "phone";
  label: string;
  detail: string;
  done: boolean;
}): ReactNode {
  const icon = { agent: "terminal", voice: "mic", phone: "iphone" } as const;
  return (
    <li className="koe-requirement" data-summary={item} data-state={done ? "ok" : "missing"}>
      <Icon name={icon[item]} size={20} />
      <span className="koe-requirement-main">
        <span className="koe-requirement-label">{label}</span>
        <span className="koe-requirement-detail">{detail}</span>
      </span>
      {done && <span className="koe-requirement-mark"><Icon name="checkmark.circle.fill" size={18} /></span>}
    </li>
  );
}

function WelcomeSummary({ complete, render }: { complete: boolean; render: (available: boolean, content: ReactNode) => ReactNode }): ReactNode {
  const catalog = useHeldOwnList(agentCatalogs, AGENT_CATALOG, 0);
  const settings = useHeldOwnList(agentSettingsHeld, AGENT_SETTINGS, 0);
  const t = useText();
  const { view } = useHeldDevices();
  const available = catalog?.agents.some((agent) => agentStatus(agent) === "available") ?? false;
  const agent = catalog?.agents.find((entry) => entry.installed && entry.unavailable === undefined && entry.id === settings?.sessionAgent);
  const phone = view.devices.find(({ client }) => client?.kind === "ios" || client?.kind === "ipad" || client?.kind === "android");
  return render(available, (
    <ul className="koe-requirements-list koe-welcome-summary">
      <SummaryRow item="agent" done={!!agent} label={agent?.name ?? t("agent")} detail={agent ? t("welcome_summary_agent") : t("welcome_summary_no_agent")} />
      <SummaryRow item="voice" done={complete} label={t("voice")} detail={complete ? t("welcome_summary_ready") : t("welcome_summary_pending")} />
      <SummaryRow item="phone" done={!!phone} label={phone?.name ?? t("welcome_summary_mobile")} detail={phone ? t("welcome_summary_linked") : t("welcome_summary_unlinked")} />
    </ul>
  ));
}

/** This feature's steps of the welcome. */
export const WELCOME_STEPS: readonly OnboardingStep[] = Object.freeze([
  {
    id: "engines.agents",
    order: WELCOME_STEP_ORDER.agents,
    renderCompatibility: () => <Compatibility />,
    renderSummary: (complete, render) => <WelcomeSummary complete={complete} render={render} />,
    render: ({ setForwardProminent }) => <AgentsStep setForwardProminent={setForwardProminent} />,
  },
  { id: "engines.link-phone", order: WELCOME_STEP_ORDER.linkPhone, render: () => <LinkPhoneStep /> },
]);
