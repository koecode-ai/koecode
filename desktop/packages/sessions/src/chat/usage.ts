/*
 * What the Agent tab's status bar says of what a session spends: the session's token
 * usage (`Session.usage`), its context gauge (`SessionUsage.compaction_window_used_percent`)
 * and the use of its agent's subscription (`agents.subscription_usage`), held per engine
 * for the whole run and kept by `agents.subscription_usage_changed` and `agents.subscription_warning`. Nothing is
 * estimated: a figure the engine does not give is not shown, and nothing is divided by a context window. Every rule
 * of what the bar says is here; the components only render it. Nothing here paints.
 */
import type { HeldListKind } from "@koe/state";
import {
  type AgentsSubscriptionUsageParams,
  type AgentsSubscriptionUsageResult,
  RpcMethods,
  type Session,
  type SessionUsage,
  type SubscriptionUsage,
  type SubscriptionWarning,
  type UsageWindow,
} from "@koecode/koewire";
import type { Translate } from "@koe/texts";
import { relativeAge } from "../inbox/inboxModel";
import { modelName } from "@koe/shell";
import type { AgentCatalog } from "../manage/newSession";
import { sessionAgentId } from "../sessionAgent";

// ------------------------------------------------------------------------------------------ token usage

/** Whether `usage` tells something: a token count above zero or a model (before the first message, nothing). Its cost is not shown (5e205df1). */
export function reportsUsage(usage: SessionUsage): boolean {
  const counts = [usage.inputTokens, usage.outputTokens, usage.cacheReadTokens, usage.cacheWriteTokens, usage.contextTokens];
  return counts.some((count) => count !== undefined && count > 0) || (usage.model !== undefined && usage.model !== "");
}

/** The token usage of `session` as the engine sends it; undefined while it reports nothing. */
export function sessionTokenUsage(session: Session | undefined, catalog?: AgentCatalog): SessionUsage | undefined {
  const usage = session?.usage;
  if (!session || !usage || !reportsUsage(usage)) return undefined;
  if (!usage.model) return usage;
  const id = sessionAgentId(session);
  return { ...usage, model: modelName(catalog?.agents.find((agent) => agent.id === id)?.models, usage.model) };
}

/**
 * A percent as the app writes it, in `language` («13%», «13 %»): the figure as the agent told it, never rounded to
 * a zone nor clamped.
 */
export function percentText(percent: number, language: string): string {
  return new Intl.NumberFormat(language, { style: "percent", maximumFractionDigits: 1 }).format(percent / 100);
}

/**
 * The context gauge of a session (rule common to every client): how much of its agent's auto-compact window the
 * context takes, as the agent told it (`compactionWindowUsedPercent`, only Claude Code 2.1.336 or later). Never
 * worked out from `contextTokens` nor a window, and no zones, thresholds or colours: the bar is always neutral.
 */
export interface ContextGauge {
  /** The percent as the agent told it, shown as such (it may pass 100). */
  readonly percent: number;
  /** The bar's fill: the percent over 100, clamped to 0…1. */
  readonly fraction: number;
}

/** The context gauge of `usage`; null when the agent does not tell the percent (Codex, ACP, OpenCode, an older Claude Code). */
export function contextGauge(usage: SessionUsage | undefined): ContextGauge | null {
  const percent = usage?.compactionWindowUsedPercent;
  if (percent === undefined || !Number.isFinite(percent)) return null;
  return { percent, fraction: Math.min(1, Math.max(0, percent / 100)) };
}

/** The gauge's text in the bar: the percent, localized. */
export function contextGaugeText(gauge: ContextGauge, language: string): string {
  return percentText(gauge.percent, language);
}

/** The gauge's tooltip and accessible label: «13% of the auto-compact window». */
export function contextGaugeHelp(gauge: ContextGauge, t: Translate, language: string): string {
  return t("usage_compaction_window_help", percentText(gauge.percent, language));
}

/** The kinds of the token rows, in the order the panel lists them. */
export type TokenRowKind = "input" | "output" | "cacheRead" | "cacheWrite" | "context" | "compactionWindow";

/** One row of the panel's token usage: its label and its value, both in words. */
export interface TokenRow {
  readonly kind: TokenRowKind;
  readonly label: string;
  readonly value: string;
}

/**
 * A token count as the Mac writes it (`TokenUsageFormat.tokens`): «950», «12.3K», «1.2M», the same in every language,
 * so the figures read alike in both apps.
 */
export function tokenCount(count: number): string {
  if (count >= 1_000_000) return `${(count / 1_000_000).toFixed(1)}M`;
  if (count >= 1_000) return `${(count / 1_000).toFixed(1)}K`;
  return String(count);
}

/**
 * The panel's token rows (the Mac's `TokenUsageFormat.rows`), in a fixed order and without what the agent did not
 * report: input, output, cache read and write, the context as a count (never «of» a window), and the auto-compact
 * window's share only when the agent tells it. No cost (5e205df1): it cannot be kept right for every agent, and with
 * a subscription it is not what the user pays.
 */
export function tokenRows(usage: SessionUsage, t: Translate, language: string): TokenRow[] {
  const rows: TokenRow[] = [];
  const add = (kind: TokenRowKind, label: "usage_input" | "usage_output" | "usage_cache_read" | "usage_cache_write" | "usage_context", value: number | undefined) => {
    if (value !== undefined) rows.push({ kind, label: t(label), value: tokenCount(value) });
  };
  add("input", "usage_input", usage.inputTokens);
  add("output", "usage_output", usage.outputTokens);
  add("cacheRead", "usage_cache_read", usage.cacheReadTokens);
  add("cacheWrite", "usage_cache_write", usage.cacheWriteTokens);
  add("context", "usage_context", usage.contextTokens);
  const gauge = contextGauge(usage);
  if (gauge !== null) rows.push({ kind: "compactionWindow", label: t("usage_compaction_window"), value: t("usage_compaction_window_used", percentText(gauge.percent, language)) });
  return rows;
}

/** The model, when the agent names it. */
export function usageModel(usage: SessionUsage): string | null {
  const model = usage.model?.trim() ?? "";
  return model === "" ? null : model;
}

/** The note under the auto-compact window's row: the agent compacts before 100 %, and also while idle. */
export function compactionNote(usage: SessionUsage, t: Translate): string | null {
  return contextGauge(usage) === null ? null : t("usage_compaction_window_note");
}

// ------------------------------------------------------------------------------------------ subscription

/** The engine's one subscription meter: its key. */
export const SUBSCRIPTION_USAGE = "engine";

/** The percentage from which a window is a warning: the engine's own threshold (`agents.subscription_warning`). */
export const SUBSCRIPTION_WARNING_PERCENT = 90;

/** What the app holds of an engine's subscription meter (the Mac's `EngineSubscriptionUsageState`). */
export interface SubscriptionMeter {
  /** Each agent's use as the engine last sent it, by catalogue id; an agent whose windows all reset is not here. */
  readonly agents: ReadonlyMap<string, SubscriptionUsage>;
  /** The engine's last warning of each agent, while the window it is about has not reset. */
  readonly warnings: ReadonlyMap<string, SubscriptionWarning>;
}

/**
 * A warning is about a window still published with the same period: once the window is gone or resets later, the
 * warning no longer holds (the Mac's `SubscriptionUsageLine.warningApplies`).
 */
export function warningApplies(warning: SubscriptionWarning, usage: SubscriptionUsage): boolean {
  const window = usage.windows.find((candidate) => candidate.id === warning.window.id);
  if (window === undefined) return false;
  const warned = warning.window.resetsAt;
  const now = window.resetsAt;
  return warned === undefined || now === undefined || now <= warned;
}

/** Takes an agent's whole new use; a warning whose window reset goes with it. */
function withAgent(meter: SubscriptionMeter, usage: SubscriptionUsage): SubscriptionMeter {
  const agents = new Map(meter.agents);
  if (usage.windows.length === 0) agents.delete(usage.agentId);
  else agents.set(usage.agentId, usage);
  const warning = meter.warnings.get(usage.agentId);
  if (warning === undefined || warningApplies(warning, usage)) return { agents, warnings: meter.warnings };
  const warnings = new Map(meter.warnings);
  warnings.delete(usage.agentId);
  return { agents, warnings };
}

/**
 * An engine's subscription meter as a held list of its state: `agents.subscription_usage`, one agent replaced by each
 * `agents.subscription_usage_changed`, and each agent's last warning by `agents.subscription_warning`.
 */
export const subscriptionUsageHeld: HeldListKind<typeof SUBSCRIPTION_USAGE, AgentsSubscriptionUsageParams, AgentsSubscriptionUsageResult, SubscriptionMeter> = {
  id: "sessions.subscriptionUsage",
  method: RpcMethods.AgentsSubscriptionUsage,
  keyOf: () => SUBSCRIPTION_USAGE,
  params: () => ({}),
  fromResult: (result) => result.agents.reduce<SubscriptionMeter>(withAgent, { agents: new Map(), warnings: new Map() }),
  reduce(meter, frame) {
    const message = frame.message;
    if (message.type === "agents.subscription_usage_changed") return withAgent(meter, message.usage);
    if (message.type === "agents.subscription_warning") {
      const warnings = new Map(meter.warnings);
      warnings.set(message.warning.agentId, message.warning);
      return { agents: meter.agents, warnings };
    }
    return null;
  },
};

/** One window as the bar and the panel show it. */
export interface SubscriptionWindowView {
  readonly window: UsageWindow;
  /** At or past the engine's threshold: its percentage shows in orange. */
  readonly nearLimit: boolean;
}

/** How the bar colours an agent's use: amber near the limit, red once the window that limits it is used up. */
export type SubscriptionLevel = "normal" | "warning" | "exhausted";

/**
 * One agent's subscription line (the Mac's `SubscriptionUsageLine`): its windows in the agent's order, the engine's
 * warning while it holds, the window the engine marks as the one that limits the agent, the account and when the
 * engine last asked the agent. Everything is the engine's: the app never picks the window nor estimates a figure.
 */
export interface SubscriptionLine {
  readonly agentId: string;
  readonly windows: readonly SubscriptionWindowView[];
  /** The engine's warning of this agent, while the window it is about has not reset. */
  readonly warning: SubscriptionWarning | null;
  /** The window the engine marked as limiting the agent (`binding_window`), when it has a percentage. */
  readonly binding: UsageWindow | null;
  /** The account the windows are of, as the user recognises it; null while the engine does not know it. */
  readonly account: string | null;
  /** When the engine last asked the agent for these figures (unix ms); null when they are only what the sessions reported. */
  readonly checkedAt: number | null;
  /** Highlighted: a window at the threshold or past it, or the engine's warning. */
  readonly isWarning: boolean;
  readonly level: SubscriptionLevel;
}

/**
 * The line of agent `agentId` in `meter`; null when there is nothing true to show (no windows, or none with a
 * percentage and no warning): never a 0 % nor an estimate.
 */
export function subscriptionLineOf(meter: SubscriptionMeter, agentId: string): SubscriptionLine | null {
  const usage = meter.agents.get(agentId);
  const told = meter.warnings.get(agentId);
  const warning = told !== undefined && usage !== undefined && warningApplies(told, usage) ? told : null;
  const windows = (usage?.windows ?? []).map((window) => ({ window, nearLimit: (window.usedPercent ?? 0) >= SUBSCRIPTION_WARNING_PERCENT }));
  if (!windows.some((view) => view.window.usedPercent !== undefined) && warning === null) return null;
  const binding = usage?.bindingWindow === undefined ? null : (usage.windows.find((window) => window.id === usage.bindingWindow && window.usedPercent !== undefined) ?? null);
  const isWarning = warning !== null || windows.some((view) => view.nearLimit);
  const level: SubscriptionLevel = binding !== null && (binding.usedPercent ?? 0) >= 100 ? "exhausted" : isWarning ? "warning" : "normal";
  return {
    agentId,
    windows,
    warning,
    binding,
    account: usage?.account?.label ?? null,
    checkedAt: usage?.checkedAt ?? null,
    isWarning,
    level,
  };
}

/**
 * The subscription line of `session`'s agent, the only one its bar and its panel show (never another agent's: a Qwen Code
 * session shows none, not Claude's): null for a shell, before the meter is read, or with nothing true to show.
 */
export function subscriptionLine(session: Session | undefined, meter: SubscriptionMeter | undefined): SubscriptionLine | null {
  if (session === undefined || meter === undefined) return null;
  const agentId = sessionAgentId(session);
  return agentId === null ? null : subscriptionLineOf(meter, agentId);
}

/**
 * «3 d 20 h», «3 h 20 min», «1 d 5 min», «5 min»: the time until `at` as the Mac's `timeLeft` writes it
 * (DateComponentsFormatter, days, hours and minutes, abbreviated, at most two units): at least a minute, the seconds
 * dropped, a unit at zero left out; with all three, the minutes go and the hours are rounded to the nearest («3 d
 * 20 h 50 min» is «3 d 21 h», a day more at 24 h). Null once it has passed.
 */
export function timeLeft(at: number, now: number, t: Translate): string | null {
  const seconds = Math.floor((at - now) / 1000);
  if (seconds <= 0) return null;
  const total = Math.max(60, seconds);
  let days = Math.floor(total / 86_400);
  let hours = Math.floor((total % 86_400) / 3_600);
  let minutes = Math.floor((total % 3_600) / 60);
  if (days > 0 && hours > 0 && minutes > 0) {
    if (total % 3_600 >= 1_800) hours += 1;
    minutes = 0;
    if (hours === 24) {
      days += 1;
      hours = 0;
    }
  }
  const parts: ["subscription_left_days" | "subscription_left_hours" | "subscription_left_minutes", number][] = [
    ["subscription_left_days", days],
    ["subscription_left_hours", hours],
    ["subscription_left_minutes", minutes],
  ];
  return parts
    .filter(([, value]) => value > 0)
    .map(([key, value]) => t(key, value))
    .join(" ");
}

/**
 * «64 % 3 d 20 h»: the limiting window's use and the time until it resets (the Mac's `compact(now:)`); the percentage
 * alone once the reset has passed; null without a window marked by the engine.
 */
export function compactText(line: SubscriptionLine, now: number, t: Translate): string | null {
  const window = line.binding;
  if (window?.usedPercent === undefined) return null;
  const percent = t("subscription_percent", window.usedPercent);
  const left = window.resetsAt === undefined ? null : timeLeft(window.resetsAt, now, t);
  return left === null ? percent : t("subscription_percent_resets_in", percent, left);
}

/** «5 h 42 % · weekly 80 %»: the windows with a percentage, in the agent's order (the Mac's `summary`). */
export function subscriptionSummary(line: SubscriptionLine, label: (window: UsageWindow) => string, t: Translate): string {
  return line.windows
    .flatMap(({ window }) => (window.usedPercent === undefined ? [] : [t("subscription_window_percent", label(window), window.usedPercent)]))
    .join(" · ");
}

/** When a window resets: the time alone when it is today, else the day and the time («lun, 14 dic, 17:00»). */
export function resetTime(at: number, now: number, language: string): string {
  const day = (ms: number) => new Date(ms).toDateString();
  const options: Intl.DateTimeFormatOptions =
    day(at) === day(now) ? { hour: "numeric", minute: "2-digit" } : { weekday: "short", day: "numeric", month: "short", hour: "numeric", minute: "2-digit" };
  return new Intl.DateTimeFormat(language, options).format(new Date(at));
}

/** «hace 3 minutos»: how old the figures are, never in the future (the Mac's `checkedTime`). */
export function checkedTime(at: number, now: number, language: string): string {
  return relativeAge(Math.min(at, now), now, language);
}
