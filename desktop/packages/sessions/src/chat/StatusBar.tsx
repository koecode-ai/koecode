/*
 * The session's part of the Agent tab's status bar (the Mac's `AgentStatusHeader` → `SharedStatusBarView`,
 * apple/Shared/Views/SharedStatusBarView.swift): at the leading edge, what it is doing in words with its dot
 * (`sessionStatus`, the same as its row); at the trailing edge the tool in progress (`current_tool`) and the usage
 * button: the use of every agent's subscription whose limiting window the engine marks (its logo, the percentage and
 * the time to its reset), else the session's agent's whole line, and the context gauge, when the agent tells how full
 * its auto-compact window is. Pressing it opens the Mac's usage panel (`SessionUsageDetailView`): the account, each
 * window with its reset, when the engine checked, the session's tokens and «Ver el uso completo» (Claude Code's
 * /usage). What each says is usage.ts's; here it is only drawn. A session whose agent is not Claude Code also names
 * its agent. The permission mode and the tokens are not in the bar (the Mac shows neither). They are the first
 * contributions to the slot `session.agentStatus`; git (10) and voice (30, «Modo voz» while it is on) come after them.
 */
import { Button, Icon, type SlotContribution, Popover, SourceIcon, iconKey, slot, useApp, useClientState, useEngine, useHeldList, useSession } from "@koe/shell";
import { RpcMethods, type Session, type SessionUsage } from "@koecode/koewire";
import type { SessionRef } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { useRef, useState } from "react";
import { useEngineText } from "../engineText";
import { useNow } from "../inbox/Waiting";
import {
  type ContextGauge,
  SUBSCRIPTION_USAGE,
  type SubscriptionLine,
  checkedTime,
  compactText,
  compactionNote,
  contextGauge,
  contextGaugeHelp,
  contextGaugeText,
  resetTime,
  sessionTokenUsage,
  subscriptionLine,
  subscriptionSummary,
  subscriptionUsageHeld,
  tokenRows,
  usageModel,
} from "./usage";
import { AGENT_CATALOG, agentCatalogs, agentIcon } from "../manage/newSession";
import { SessionDot } from "../SessionDot";
import { type SessionAgent, isClaudeCode, sessionAgent } from "../sessionAgent";
import { sessionStatus, statusText } from "../sessionStatus";
import { iconForTool, isMcpTool } from "./toolIcons";
import "./chat.css";

/** The px size of the chips' symbols: the Mac's 10 pt (SharedStatusBarView.swift). */
const CHIP_ICON_SIZE = 10;

/** The session's state, at the leading edge of the bar. */
export function SessionStatusBar({ sessionRef }: { sessionRef: SessionRef }) {
  const { t, language } = useTexts();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const status = sessionStatus(session);
  return (
    <span className="koe-status-bar-session" data-status={status.kind} data-block={status.block?.reason ?? undefined}>
      <SessionDot engine={engine} color={status.color} />
      <span className="koe-status-bar-text">{statusText(status, t, language)}</span>
    </span>
  );
}

/** The agent's logo in the status bar: a little larger than the chips' symbols, as it stands alone. */
const AGENT_LOGO_SIZE = 12;

/**
 * A session's agent: only its logo (the generic icon for an agent the app has none of its own for); its name is in
 * the tooltip and the accessible label, so that a project named like its agent does not show the name twice.
 */
export function SessionAgentChipView({ agent }: { agent: SessionAgent }) {
  const t = useText();
  const name = agent.name ?? (agent.nameKey === undefined ? agent.id : t(agent.nameKey));
  const label = t("session_agent", name);
  return (
    <span className="koe-status-chip koe-status-bar-agent" role="img" data-field="session-agent" data-agent={agent.id} data-icon={iconKey(agent.icon)} title={label} aria-label={label}>
      <SourceIcon source={agent.icon} size={AGENT_LOGO_SIZE} />
    </span>
  );
}

/** The agent of `session`, named by its engine's catalogue while it holds the agent (loaded while shown). */
function NamedAgentChip({ sessionRef, session }: { sessionRef: SessionRef; session: Session }) {
  const catalog = useHeldList(sessionRef.engineId, agentCatalogs, AGENT_CATALOG);
  const agent = sessionAgent(session, catalog);
  return agent === null ? null : <SessionAgentChipView agent={agent} />;
}

/**
 * The agent of a session that is not Claude Code's: the catalogue's name, the app's for Codex and OpenCode,
 * or the raw id. Claude Code's sessions, the default, show none.
 */
export function SessionAgentChip({ sessionRef }: { sessionRef: SessionRef }) {
  const session = useSession(sessionRef);
  if (session === undefined || session.kind !== "agent" || isClaudeCode(session)) return null;
  return <NamedAgentChip sessionRef={sessionRef} session={session} />;
}

/** How the Mac names a tool (`ToolHelper.displayName`): an MCP tool is «server · tool», any other its own name. */
export function toolDisplayName(name: string): string {
  if (!isMcpTool(name)) return name;
  const parts = name.split("__");
  return parts.length < 3 ? name : `${parts[1]} · ${parts.slice(2).join("__")}`;
}

/** The tool in progress, while there is one, with its symbol (SharedStatusBarView.swift). */
export function SessionToolChip({ sessionRef }: { sessionRef: SessionRef }) {
  const t = useText();
  const tool = useSession(sessionRef)?.currentTool?.trim();
  if (tool === undefined || tool === "") return null;
  return (
    <span className="koe-status-chip koe-status-bar-tool" data-field="current-tool" title={t("subagent_current_tool", tool)}>
      <Icon name={iconForTool(tool)} size={CHIP_ICON_SIZE} />
      <span>{toolDisplayName(tool)}</span>
    </span>
  );
}

/** The width of the usage panel, the Mac's (SharedStatusBarView.swift, `.frame(width: 260)`). */
const USAGE_PANEL_WIDTH = 260;
/** The time left to a reset changes by itself: drawn again each minute, as the Mac's `TimelineView`. */
const MINUTE_MS = 60_000;
/** The px size of an agent's logo in its compact chip: the Mac's 11 pt (`SubscriptionCompactChip`). */
const COMPACT_LOGO_SIZE = 11;
/** The px size of the subscription line's symbol: the Mac's 9 pt (`SubscriptionLineChip`). */
const LINE_ICON_SIZE = 9;

/**
 * One agent's subscription in the bar (the Mac's `SubscriptionCompactChip`): its logo, the limiting window's
 * percentage and the time until it resets; amber near the limit, red used up.
 */
export function SubscriptionCompactChip({ line, now }: { line: SubscriptionLine; now: number }) {
  const t = useText();
  const text = compactText(line, now, t) ?? "";
  return (
    <span className="koe-status-chip koe-status-bar-subscription" data-field="subscription-compact" data-agent={line.agentId} data-level={line.level}>
      <SourceIcon source={agentIcon(line.agentId)} size={COMPACT_LOGO_SIZE} />
      <span>{text}</span>
    </span>
  );
}

/**
 * The session's agent's whole line, from an engine that marks no limiting window (the Mac's `SubscriptionLineChip`):
 * «5 h 42 % · weekly 80 %», orange with a warning sign near the limit.
 */
export function SubscriptionLineChip({ line }: { line: SubscriptionLine }) {
  const t = useText();
  const engineText = useEngineText();
  const summary = subscriptionSummary(line, (window) => engineText(window.label), t);
  return (
    <span className="koe-status-chip koe-status-bar-subscription" data-field="subscription-line" data-agent={line.agentId} data-level={line.isWarning ? "warning" : "normal"}>
      <Icon name={line.isWarning ? "exclamationmark.triangle.fill" : "gauge.with.dots.needle.33percent"} size={LINE_ICON_SIZE} />
      <span>{summary === "" ? t("subscription_usage_title") : summary}</span>
    </span>
  );
}

/** The share of a window in use (the Mac's `ContextGaugeBar`). */
function ContextGaugeBar({ fraction }: { fraction: number }) {
  return (
    <span className="koe-status-bar-gauge" aria-hidden="true">
      <span className="koe-status-bar-gauge-fill" style={{ ["--koe-status-gauge-fill" as string]: String(fraction) }} />
    </span>
  );
}

/**
 * The context gauge in the bar (the Mac's `ContextGaugeChip`): a thin neutral bar filled to the share of the agent's
 * auto-compact window in use, and that percent as the agent told it. Never worked out from the tokens.
 */
export function ContextGaugeChip({ gauge }: { gauge: ContextGauge }) {
  const { language } = useTexts();
  return (
    <span className="koe-status-chip koe-status-bar-context" data-field="context-gauge">
      <ContextGaugeBar fraction={gauge.fraction} />
      <span>{contextGaugeText(gauge, language)}</span>
    </span>
  );
}

/** What the usage button and its panel show of a session: everything is the engine's, already chosen. */
export interface SessionUsageView {
  /** The session's tokens; undefined while the agent reports none. */
  readonly usage: SessionUsage | undefined;
  /** The session's agent's subscription line; null without one. */
  readonly line: SubscriptionLine | null;
  /** Claude Code's /usage, from «Ver el uso completo»; undefined for any other agent. */
  readonly onShowUsage?: (() => void) | undefined;
  /** The panel opens: the engine may ask the agents again (`agents.subscription_usage` with `refresh`). */
  readonly onOpen?: (() => void) | undefined;
}

/**
 * The usage panel (the Mac's `SessionUsageDetailView`): the subscription (the account, the engine's warning, each
 * window with its percentage and when it resets, when the engine checked), then the session's tokens with the model,
 * the auto-compact window's gauge and its note, then «Ver el uso completo» for Claude Code. Only what was reported.
 */
export function SessionUsageDetail({ usage, line, onShowUsage, now }: { usage: SessionUsage | undefined; line: SubscriptionLine | null; onShowUsage?: (() => void) | undefined; now: number }) {
  const t = useText();
  const { language } = useTexts();
  const engineText = useEngineText();
  const rows = usage === undefined ? [] : tokenRows(usage, t, language);
  const model = usage === undefined ? null : usageModel(usage);
  const gauge = contextGauge(usage);
  const note = usage === undefined ? null : compactionNote(usage, t);
  const sections = [];
  if (line !== null) {
    sections.push(
      <section key="subscription" className="koe-usage-detail-section" data-section="subscription">
        <h3 className="koe-usage-detail-title">{t("subscription_usage_title")}</h3>
        {line.account === null ? null : (
          <span className="koe-usage-detail-account" data-field="account" title={line.account}>
            <Icon name="person.crop.circle" size={CHIP_ICON_SIZE} />
            <span>{line.account}</span>
          </span>
        )}
        {line.warning === null ? null : (
          <span className="koe-usage-detail-warning" data-field="warning" role="note">
            <Icon name="exclamationmark.triangle.fill" size={CHIP_ICON_SIZE} />
            <span>{engineText(line.warning.message)}</span>
          </span>
        )}
        {line.windows.map(({ window, nearLimit }) => (
          <div key={window.id} className="koe-usage-detail-window" data-window={window.id}
            data-level={(window.usedPercent ?? 0) >= 100 ? "exhausted" : nearLimit ? "warning" : "normal"}
          >
            <div className="koe-usage-detail-row">
              <span className="koe-usage-detail-label">{engineText(window.label)}</span>
              {window.usedPercent === undefined ? null : (
                <span className="koe-usage-detail-value">
                  {t("subscription_percent", window.usedPercent)}
                </span>
              )}
            </div>
            {window.usedPercent === undefined ? null : <ContextGaugeBar fraction={Math.min(1, Math.max(0, window.usedPercent / 100))} />}
            {window.resetsAt === undefined ? null : <span className="koe-usage-detail-note">{t("subscription_resets", resetTime(window.resetsAt, now, language))}</span>}
          </div>
        ))}
        {line.checkedAt === null ? null : (
          <span className="koe-usage-detail-note" data-field="checked">
            {t("subscription_checked", checkedTime(line.checkedAt, now, language))}
          </span>
        )}
      </section>,
    );
  }
  if (rows.length > 0 || model !== null) {
    sections.push(
      <section key="tokens" className="koe-usage-detail-section" data-section="tokens">
        <div className="koe-usage-detail-header">
          <h3 className="koe-usage-detail-title">{t("usage_title")}</h3>
          {model === null ? null : (
            <span className="koe-usage-detail-model" data-field="model" title={model} aria-label={`${t("usage_model")} ${model}`}>
              {model}
            </span>
          )}
        </div>
        {rows.map((row) => (
          <div key={row.kind} className="koe-usage-detail-token" data-row={row.kind}>
            <div className="koe-usage-detail-row">
              <span className="koe-usage-detail-label">{row.label}</span>
              <span className="koe-usage-detail-value">{row.value}</span>
            </div>
            {row.kind === "compactionWindow" && gauge !== null ? <ContextGaugeBar fraction={gauge.fraction} /> : null}
            {row.kind === "compactionWindow" && note !== null ? <span className="koe-usage-detail-note">{note}</span> : null}
          </div>
        ))}
      </section>,
    );
  }
  if (onShowUsage !== undefined) {
    sections.push(
      <section key="full" className="koe-usage-detail-section" data-section="full">
        <Button size="sm" icon="chart.bar" className="koe-usage-detail-full" data-action="show-usage" onClick={onShowUsage}>
          {t("usage_view_full")}
        </Button>
      </section>,
    );
  }
  return <div className="koe-usage-detail">{sections}</div>;
}

/**
 * The usage button of the status bar (the Mac's `usageIndicators`): the session's agent's line, never another agent's,
 * compact with the limiting window the engine marks, else whole; then the context gauge; with neither gauge nor line, the chart symbol
 * as the only way to the tokens' detail. One button, one panel; nothing when there is nothing to show. Its tooltip is
 * the engine's warning, else the gauge's help, else «Uso de tokens»; its accessible name says every chip.
 */
export function SessionUsageButton({ usage, line, onShowUsage, onOpen }: SessionUsageView) {
  const t = useText();
  const { language } = useTexts();
  const engineText = useEngineText();
  const now = useNow(MINUTE_MS);
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const gauge = contextGauge(usage);
  const hasTokens = usage !== undefined && tokenRows(usage, t, language).length > 0;
  if (line === null && gauge === null && !hasTokens) return null;

  const summary = line === null ? "" : subscriptionSummary(line, (window) => engineText(window.label), t);
  const names = [
    ...(line === null
      ? []
      : line.binding !== null
        ? [t("subscription_compact_accessibility", compactText(line, now, t) ?? "")]
        : [summary === "" ? t("subscription_usage_title") : t("subscription_compact_accessibility", summary)]),
    ...(gauge === null ? [] : [contextGaugeHelp(gauge, t, language)]),
  ];
  const help = line !== null && line.warning !== null ? engineText(line.warning.message) : gauge !== null ? contextGaugeHelp(gauge, t, language) : t("usage_title");
  const toggle = () => {
    if (!open) onOpen?.();
    setOpen(!open);
  };
  const showUsage =
    onShowUsage === undefined
      ? undefined
      : () => {
          setOpen(false);
          onShowUsage();
        };

  return (
    <>
      <button
        ref={button}
        type="button"
        className="koe-status-usage"
        data-field="usage"
        aria-haspopup="dialog"
        aria-expanded={open}
        title={help}
        aria-label={names.length === 0 ? t("usage_title") : names.join(", ")}
        onClick={toggle}
      >
        {line === null ? null : line.binding !== null ? <SubscriptionCompactChip line={line} now={now} /> : <SubscriptionLineChip line={line} />}
        {gauge !== null ? (
          <ContextGaugeChip gauge={gauge} />
        ) : line === null ? (
          <span className="koe-status-usage-symbol" data-field="token-usage">
            <Icon name="chart.bar" size={CHIP_ICON_SIZE} />
          </span>
        ) : null}
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={button} placement="below" width={USAGE_PANEL_WIDTH} label={t(line === null ? "usage_title" : "subscription_usage_title")} className="koe-usage-panel">
        <SessionUsageDetail usage={usage} line={line} onShowUsage={showUsage} now={now} />
      </Popover>
    </>
  );
}

/** The meter of `sessionRef`'s engine (held by the app); undefined until it is read. */
function useSubscriptionMeter(sessionRef: SessionRef) {
  return useClientState().held(sessionRef.engineId, subscriptionUsageHeld, SUBSCRIPTION_USAGE);
}

/** The usage button of `sessionRef` in the app: /usage goes to a Claude Code session's agent as any message. */
function SessionUsageOf({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const session = useSession(sessionRef);
  const meter = useSubscriptionMeter(sessionRef);
  const catalog = useHeldList(sessionRef.engineId, agentCatalogs, AGENT_CATALOG);
  const onShowUsage = isClaudeCode(session) ? () => app.dispatcher.send(sessionRef, "/usage") : undefined;
  const onOpen = meter === undefined ? undefined : () => app.dispatcher.post(sessionRef.engineId, RpcMethods.AgentsSubscriptionUsage, { refresh: true });
  return (
    <SessionUsageButton
      usage={sessionTokenUsage(session, catalog)}
      line={subscriptionLine(session, meter)}
      onShowUsage={onShowUsage}
      onOpen={onOpen}
    />
  );
}

/** The session's state, first in the Agent tab's status bar. */
export const statusBarSlot: SlotContribution = slot("session.agentStatus", { id: "session-status", order: 0, render: ({ ref }) => <SessionStatusBar sessionRef={ref} /> });
/** The session's agent, after its state. */
export const agentChipSlot: SlotContribution = slot("session.agentStatus", { id: "session-agent", order: 2, render: ({ ref }) => <SessionAgentChip sessionRef={ref} /> });
/** The tool in progress, first at the trailing edge (it changes most, so it does not move the stable chips). */
export const toolChipSlot: SlotContribution = slot("session.agentStatus", { id: "session-tool", order: 4, render: ({ ref }) => <SessionToolChip sessionRef={ref} /> });
/** The usage button, after the tool and before git (10) and voice (30), as on the Mac. */
export const usageSlot: SlotContribution = slot("session.agentStatus", { id: "session-usage", order: 6, render: ({ ref }) => <SessionUsageOf sessionRef={ref} /> });
