/*
 * The usage of the Agent tab's status bar, as the Mac's (`SharedStatusBarView.usageIndicators` and
 * `SessionUsageDetailView`): one button with the compact use of the session's agent alone, never another agent's, when
 * the engine marks its limiting window (logo, percentage and time to its reset), else its whole line, and the context gauge; never the
 * permission mode nor «Entrada · Salida». Pressing it opens the Mac's panel: the account, each window with its reset,
 * when the engine checked, the tokens with the model and the auto-compact window, and «Ver el uso completo» for Claude
 * Code. The window the bar shows is the engine's (`binding_window`): the app never picks one nor estimates a figure.
 * Over the app's window with two fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SlotContribution, slot } from "@koe/shell";
import { sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, resultFields } from "@koe/testing";
import { TextsProvider, createTexts } from "@koe/texts";
import { type AgentProvider, RpcMethods, type Session, type SessionUsage, type SubscriptionUsage, type UsageWindow } from "@koecode/koewire";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Mounted, P_WEB, S_WEB, all, feature, mount, one, twoEngines } from "../../shell/test/support";
import { engineText, textOf } from "../src/engineText";
import {
  SUBSCRIPTION_USAGE,
  SessionAgentChipView,
  SessionUsageButton,
  type SessionUsageView,
  type SubscriptionMeter,
  checkedTime,
  compactText,
  noticesOf,
  percentText,
  resetTime,
  sessionAgent,
  sessionTokenUsage,
  sessionsFeature,
  subscriptionLine,
  subscriptionLineOf,
  subscriptionUsageHeld,
  timeLeft,
  tokenCount,
} from "../src/index";

const started: (() => void)[] = [];
afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
  vi.useRealTimers();
});

const texts = createTexts("es");
const es = texts.t;
const en = createTexts("en").t;
const M = RpcMethods;
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
/** The tests' now: a Thursday at 13:00 UTC. */
const NOW = Date.UTC(2026, 11, 10, 13, 0);
/** The weekly window resets in 3 d 20 h. */
const WEEKLY_RESETS = NOW + 3 * DAY + 20 * HOUR;

const WEEKLY = textOf("usage_window_weekly", undefined, "weekly");
const WEEKLY_FABLE = textOf("usage_window_weekly_model", { model: "Fable" }, "weekly · Fable");
const FIVE_HOURS = textOf("usage_window_five_hour", undefined, "5 h");
const label = (text: UsageWindow["label"]) => engineText(text, "es");
const NEAR = textOf("subscription_usage_warning_near", { agent: "Claude Code", window: WEEKLY, resets_at: WEEKLY_RESETS }, "Claude Code is close to its weekly limit");

function window(id: string, text: UsageWindow["label"], usedPercent: number | undefined, resetsAt: number | undefined = WEEKLY_RESETS): UsageWindow {
  return { id, label: text, ...(usedPercent === undefined ? {} : { usedPercent }), ...(resetsAt === undefined ? {} : { resetsAt }), reportedAt: NOW - 4 * HOUR };
}

/** Claude Code's use as the engine sends it: weekly at 64 % binding, weekly · Fable at 0 %, an account, checked 3 minutes ago. */
function claudeUsage(changes: { readonly [K in keyof SubscriptionUsage]?: SubscriptionUsage[K] | undefined } = {}): SubscriptionUsage {
  const usage: Record<string, unknown> = {
    agentId: "claude_code",
    windows: [window("seven_day", WEEKLY, 64), window("seven_day_fable", WEEKLY_FABLE, 0)],
    bindingWindow: "seven_day",
    account: { id: "account-1", label: "ana@example.com" },
    checkedAt: NOW - 3 * MINUTE,
    ...changes,
  };
  // A field given as undefined is one the engine does not send.
  for (const key of Object.keys(usage)) if (usage[key] === undefined) delete usage[key];
  return usage as unknown as SubscriptionUsage;
}

const meterOf = (agents: readonly SubscriptionUsage[]): SubscriptionMeter => ({ agents: new Map(agents.map((usage) => [usage.agentId, usage])), warnings: new Map() });

/** A meter where the engine warned of Claude Code's weekly window. */
function warnedMeter(usage: SubscriptionUsage = claudeUsage()): SubscriptionMeter {
  return { agents: new Map([["claude_code", usage]]), warnings: new Map([["claude_code", { agentId: "claude_code", window: window("seven_day", WEEKLY, 64), message: NEAR }]]) };
}

/** What Claude Code reports of a session: 2.8K in, 533.1K out, the caches, the context and 44 % of the auto-compact window. */
const CLAUDE_TOKENS: SessionUsage = {
  inputTokens: 2_800,
  outputTokens: 533_100,
  cacheReadTokens: 282_600_000,
  cacheWriteTokens: 2_600_000,
  contextTokens: 130_100,
  compactionWindowUsedPercent: 44,
  model: "claude-opus-5-5",
};

/** web main as a session of `provider`, idle. */
function web(rev: number, provider: AgentProvider, changes: Partial<Session> = {}): Session {
  return {
    ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }),
    provider,
    status: "running",
    activity: "idle",
    ...changes,
  };
}

const inTexts = (node: ReactNode) => <TextsProvider texts={texts}>{node}</TextsProvider>;

describe("the bar's formats, as the Mac writes them", () => {
  it("a token count compact, the same in every language: «950», «2.8K», «533.1K», «282.6M»", () => {
    expect(tokenCount(950)).toBe("950");
    expect(tokenCount(2_800)).toBe("2.8K");
    expect(tokenCount(533_100)).toBe("533.1K");
    expect(tokenCount(282_600_000)).toBe("282.6M");
  });

  it("the time to a reset in at most two units, as DateComponentsFormatter abbreviated (each case checked on the Mac)", () => {
    const left = (seconds: number, t = es) => timeLeft(NOW + seconds * 1000, NOW, t);
    expect(left(3 * 86_400 + 20 * 3_600)).toBe("3 d 20 h");
    expect(left(3 * 86_400 + 20 * 3_600, en)).toBe("3d 20h");
    expect(left(3 * 3_600 + 20 * 60)).toBe("3 h 20 min");
    expect(left(3 * 3_600 + 20 * 60, en)).toBe("3h 20m");
    expect(left(300)).toBe("5 min");
    // Under a minute is a minute; the seconds are dropped.
    expect(left(30)).toBe("1 min");
    expect(left(2 * 3_600 + 59 * 60 + 40)).toBe("2 h 59 min");
    expect(left(3_659)).toBe("1 h");
    // A unit at zero is left out, and the next one shows.
    expect(left(86_400 + 300)).toBe("1 d 5 min");
    expect(left(86_400 + 59 * 60 + 59)).toBe("1 d 59 min");
    expect(left(2 * 86_400)).toBe("2 d");
    // With days, hours and minutes, the hours round to the nearest; at 24 h, a day more.
    expect(left(3 * 86_400 + 20 * 3_600 + 50 * 60)).toBe("3 d 21 h");
    expect(left(3 * 86_400 + 20 * 3_600 + 29 * 60 + 59)).toBe("3 d 20 h");
    expect(left(3 * 86_400 + 20 * 3_600 + 30 * 60)).toBe("3 d 21 h");
    expect(left(2 * 86_400 + 23 * 3_600 + 40 * 60)).toBe("3 d");
    expect(left(0)).toBeNull();
    expect(left(-60)).toBeNull();
  });

  it("the bar's use: «64 % 3 d 20 h» of the window the engine marks; the percentage alone once its reset passed; nothing without a mark", () => {
    const line = subscriptionLineOf(meterOf([claudeUsage()]), "claude_code")!;
    expect(compactText(line, NOW, es)).toBe("64 % 3 d 20 h");
    expect(compactText(line, NOW, en)).toBe("64% 3d 20h");
    expect(compactText(line, WEEKLY_RESETS + MINUTE, es)).toBe("64 %");
    const unmarked = subscriptionLineOf(meterOf([claudeUsage({ bindingWindow: undefined })]), "claude_code")!;
    expect(compactText(unmarked, NOW, es)).toBeNull();
    // The engine marks the window, never the app: the higher weekly · Fable is not chosen over it.
    const fable = subscriptionLineOf(meterOf([claudeUsage({ windows: [window("seven_day", WEEKLY, 20), window("seven_day_fable", WEEKLY_FABLE, 70)] })]), "claude_code")!;
    expect(compactText(fable, NOW, es)).toBe("20 % 3 d 20 h");
  });

  it("when a window resets: the time alone today, else the day and the time; how old the figures are, never ahead", () => {
    const today = NOW + 4 * HOUR;
    expect(resetTime(today, NOW, "es")).toBe(new Intl.DateTimeFormat("es", { hour: "numeric", minute: "2-digit" }).format(new Date(today)));
    expect(resetTime(WEEKLY_RESETS, NOW, "es")).toBe(
      new Intl.DateTimeFormat("es", { weekday: "short", day: "numeric", month: "short", hour: "numeric", minute: "2-digit" }).format(new Date(WEEKLY_RESETS)),
    );
    expect(checkedTime(NOW - 3 * MINUTE, NOW, "es")).toBe("hace 3 minutos");
    expect(checkedTime(NOW + 3 * MINUTE, NOW, "es")).toBe(checkedTime(NOW, NOW, "es"));
  });
});

describe("the subscription meter and its lines", () => {
  const frame = (message: object) => ({ message }) as unknown as Parameters<NonNullable<typeof subscriptionUsageHeld.reduce>>[1];

  it("is read whole and kept by each agent's change and the engine's last warning, which goes once its window resets", () => {
    const read = subscriptionUsageHeld.fromResult({ agents: [{ agentId: "codex", windows: [window("primary", FIVE_HOURS, 40)] }] }, SUBSCRIPTION_USAGE);
    expect([...read.agents.keys()]).toEqual(["codex"]);
    const changed = subscriptionUsageHeld.reduce!(read, frame({ type: "agents.subscription_usage_changed", usage: claudeUsage() }), SUBSCRIPTION_USAGE)!;
    expect([...changed.agents.keys()]).toEqual(["codex", "claude_code"]);
    const reset = subscriptionUsageHeld.reduce!(changed, frame({ type: "agents.subscription_usage_changed", usage: { agentId: "codex", windows: [] } }), SUBSCRIPTION_USAGE)!;
    expect([...reset.agents.keys()]).toEqual(["claude_code"]);
    const w = window("seven_day", WEEKLY, 64);
    const warned = subscriptionUsageHeld.reduce!(reset, frame({ type: "agents.subscription_warning", warning: { agentId: "claude_code", window: w, message: NEAR } }), SUBSCRIPTION_USAGE)!;
    expect(subscriptionLineOf(warned, "claude_code")!.warning?.message).toEqual(NEAR);
    expect(subscriptionLineOf(warned, "claude_code")!.isWarning).toBe(true);
    // The window starts again (a later reset): the warning no longer holds.
    const next = subscriptionUsageHeld.reduce!(warned, frame({ type: "agents.subscription_usage_changed", usage: claudeUsage({ windows: [window("seven_day", WEEKLY, 2, WEEKLY_RESETS + 7 * DAY)] }) }), SUBSCRIPTION_USAGE)!;
    expect(next.warnings.has("claude_code")).toBe(false);
    expect(subscriptionLineOf(next, "claude_code")!.warning).toBeNull();
    expect(subscriptionUsageHeld.reduce!(warned, frame({ type: "agents.changed", agents: [] }), SUBSCRIPTION_USAGE)).toBeNull();
  });

  it("a line holds the engine's mark, the account and when it checked; amber at 90 %, red once the limiting window is used up", () => {
    const line = subscriptionLineOf(meterOf([claudeUsage()]), "claude_code")!;
    expect(line.binding?.id).toBe("seven_day");
    expect(line.account).toBe("ana@example.com");
    expect(line.checkedAt).toBe(NOW - 3 * MINUTE);
    expect(line.level).toBe("normal");
    expect(line.windows.map((view) => view.nearLimit)).toEqual([false, false]);
    const near = subscriptionLineOf(meterOf([claudeUsage({ windows: [window("seven_day", WEEKLY, 64), window("seven_day_fable", WEEKLY_FABLE, 91)] })]), "claude_code")!;
    expect(near.windows.map((view) => view.nearLimit)).toEqual([false, true]);
    expect(near.level).toBe("warning");
    const spent = subscriptionLineOf(meterOf([claudeUsage({ windows: [window("seven_day", WEEKLY, 100)] })]), "claude_code")!;
    expect(spent.level).toBe("exhausted");
    // Nothing true to show: windows without a percentage and no warning. Never a 0 %.
    expect(subscriptionLineOf(meterOf([claudeUsage({ windows: [window("five_hour", FIVE_HOURS, undefined)] })]), "claude_code")).toBeNull();
    expect(subscriptionLineOf(meterOf([]), "claude_code")).toBeNull();
  });

  it("the session's agent's line; none for a shell, before the meter is read, or for an agent without windows", () => {
    const meter = meterOf([claudeUsage(), { agentId: "codex", windows: [window("primary", FIVE_HOURS, 45)] }]);
    expect(subscriptionLine(web(1, "codex"), meter)?.agentId).toBe("codex");
    expect(subscriptionLine(web(1, "claude_code"), meter)?.agentId).toBe("claude_code");
    expect(subscriptionLine(web(1, "acp", { agent: "gemini" }), meterOf([{ agentId: "gemini", windows: [window("primary", FIVE_HOURS, 5)] }]))?.agentId).toBe("gemini");
    expect(subscriptionLine(web(1, "opencode"), meter)).toBeNull();
    expect(subscriptionLine(web(1, "codex"), undefined)).toBeNull();
    expect(subscriptionLine(web(1, "codex", { kind: "shell" }), meter)).toBeNull();
  });

  it("a session shows its own agent's line alone: a Qwen Code session none, even with Claude's and Codex's marked", () => {
    const meter = meterOf([{ agentId: "codex", windows: [window("primary", FIVE_HOURS, 45)], bindingWindow: "primary" }, claudeUsage()]);
    expect(subscriptionLine(web(1, "acp", { agent: "qwen_code" }), meter)).toBeNull();
    const { container } = render(inTexts(<SessionUsageButton usage={undefined} line={subscriptionLine(web(1, "acp", { agent: "qwen_code" }), meter)} />));
    expect(container.innerHTML).toBe("");
    const codex = render(inTexts(<SessionUsageButton usage={undefined} line={subscriptionLine(web(1, "codex"), meter)} />));
    expect(all(codex.container, '[data-field="subscription-compact"]').map((chip) => chip.dataset.agent)).toEqual(["codex"]);
  });
});

describe("the usage button", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(NOW);
  });

  const line = () => subscriptionLineOf(meterOf([claudeUsage()]), "claude_code");
  const button = (container: HTMLElement) => one(container, '[data-field="usage"]') as HTMLButtonElement;
  const panel = () => document.querySelector<HTMLElement>(".koe-usage-panel");
  const renderButton = (view: Partial<SessionUsageView>) => render(inTexts(<SessionUsageButton usage={CLAUDE_TOKENS} line={line()} {...view} />));

  it("the agent's logo with «64 % 3 d 20 h» and the context gauge with «44 %»: never the tokens nor the mode", () => {
    const { container } = renderButton({});
    const usage = button(container);
    const compact = one(usage, '[data-field="subscription-compact"]');
    expect(compact.textContent).toBe("64 % 3 d 20 h");
    expect(compact.dataset.agent).toBe("claude_code");
    expect(compact.dataset.level).toBe("normal");
    expect(compact.querySelector(".koe-icon, img, svg")).not.toBeNull();
    expect(one(usage, '[data-field="context-gauge"]').textContent).toBe(percentText(44, "es"));
    expect(one(usage, ".koe-status-bar-gauge-fill").style.getPropertyValue("--koe-status-gauge-fill")).toBe("0.44");
    expect(usage.textContent).toBe(`64 % 3 d 20 h${percentText(44, "es")}`);
    expect(usage.textContent).not.toContain(es("usage_input"));
  });

  it("red once the limiting window is used up, amber near it", () => {
    const { container, rerender } = renderButton({});
    const spent = subscriptionLineOf(meterOf([claudeUsage({ windows: [window("seven_day", WEEKLY, 100)] })]), "claude_code")!;
    rerender(inTexts(<SessionUsageButton usage={CLAUDE_TOKENS} line={spent} />));
    expect(one(container, '[data-field="subscription-compact"]').dataset.level).toBe("exhausted");
    const near = subscriptionLineOf(meterOf([claudeUsage({ windows: [window("seven_day", WEEKLY, 92)] })]), "claude_code")!;
    rerender(inTexts(<SessionUsageButton usage={CLAUDE_TOKENS} line={near} />));
    expect(one(container, '[data-field="subscription-compact"]').dataset.level).toBe("warning");
  });

  it("without a window marked by the engine, the agent's whole line; with tokens alone, only the chart symbol; with nothing, nothing", () => {
    const unmarked = subscriptionLineOf(meterOf([claudeUsage({ bindingWindow: undefined })]), "claude_code")!;
    const { container, rerender } = render(inTexts(<SessionUsageButton usage={undefined} line={unmarked} />));
    expect(one(container, '[data-field="subscription-line"]').textContent).toBe(`${es("subscription_window_percent", label(WEEKLY), 64)} · ${es("subscription_window_percent", label(WEEKLY_FABLE), 0)}`);
    expect(all(container, '[data-field="subscription-compact"]')).toEqual([]);
    rerender(inTexts(<SessionUsageButton usage={{ inputTokens: 12_400, outputTokens: 3_100, contextTokens: 9_000 }} line={null} />));
    expect(all(container, '[data-field="token-usage"]')).toHaveLength(1);
    expect(button(container).textContent).toBe("");
    expect(button(container).getAttribute("aria-label")).toBe(es("usage_title"));
    expect(button(container).title).toBe(es("usage_title"));
    rerender(inTexts(<SessionUsageButton usage={undefined} line={null} />));
    expect(container.innerHTML).toBe("");
  });

  it("is a button that opens the panel as a dialog: named by what it shows, the focus inside, Escape closes it and gives the focus back", () => {
    const opened: string[] = [];
    const { container } = renderButton({ onOpen: () => opened.push("open"), onShowUsage: () => {} });
    const usage = button(container);
    expect(usage.tagName).toBe("BUTTON");
    expect(usage.type).toBe("button");
    expect(usage.getAttribute("aria-haspopup")).toBe("dialog");
    expect(usage.getAttribute("aria-expanded")).toBe("false");
    expect(usage.getAttribute("aria-label")).toBe(`${es("subscription_compact_accessibility", "64 % 3 d 20 h")}, ${es("usage_compaction_window_help", percentText(44, "es"))}`);
    expect(usage.title).toBe(es("usage_compaction_window_help", percentText(44, "es")));
    expect(panel()).toBeNull();

    usage.focus();
    fireEvent.click(usage);
    expect(opened).toEqual(["open"]);
    expect(usage.getAttribute("aria-expanded")).toBe("true");
    const dialog = panel()!;
    expect(dialog.getAttribute("role")).toBe("dialog");
    expect(dialog.getAttribute("aria-label")).toBe(es("subscription_usage_title"));
    expect(dialog.contains(document.activeElement)).toBe(true);
    expect((document.activeElement as HTMLElement).dataset.action).toBe("show-usage");

    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(panel()).toBeNull();
    expect(document.activeElement).toBe(usage);
    expect(usage.getAttribute("aria-expanded")).toBe("false");

    // Pressed again it opens again (and asks again); pressed while open, it closes.
    fireEvent.click(usage);
    expect(panel()).not.toBeNull();
    fireEvent.click(usage);
    expect(panel()).toBeNull();
    expect(opened).toEqual(["open", "open"]);
  });

  it("the engine's warning is the button's tooltip, and the use is amber", () => {
    const warned = subscriptionLineOf(warnedMeter(), "claude_code")!;
    const { container } = render(inTexts(<SessionUsageButton usage={CLAUDE_TOKENS} line={warned} />));
    expect(button(container).title).toBe(engineText(NEAR, "es"));
    expect(one(container, '[data-field="subscription-compact"]').dataset.level).toBe("warning");
  });
});

describe("the usage panel", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(NOW);
  });

  function openPanel(view: Partial<SessionUsageView>): HTMLElement {
    const line = subscriptionLineOf(meterOf([claudeUsage()]), "claude_code");
    const { container } = render(inTexts(<SessionUsageButton usage={CLAUDE_TOKENS} line={line} {...view} />));
    fireEvent.click(one(container, '[data-field="usage"]'));
    return document.querySelector<HTMLElement>(".koe-usage-panel")!;
  }
  const textsIn = (root: HTMLElement, selector: string) => all(root, selector).map((element) => element.textContent);

  it("shows Copilot's monthly allowance and the reset provided by the CLI", () => {
    const monthly = textOf("usage_window_monthly", undefined, "monthly");
    const reset = Date.UTC(2027, 0, 1);
    const meter = meterOf([{ agentId: "copilot", bindingWindow: "monthly", windows: [window("monthly", monthly, 37, reset)] }]);
    const line = subscriptionLine(web(1, "acp", { agent: "copilot" }), meter);
    const panel = openPanel({ line });
    expect(engineText(monthly, "en")).toBe("monthly");
    expect(panel.textContent).toContain("mensual37 %");
    expect(panel.textContent).toContain(resetTime(reset, NOW, "es"));
  });

  it("the subscription: its title, the account, each window with its percentage and its reset, and when the engine checked", () => {
    const panel = openPanel({});
    const subscription = one(panel, '[data-section="subscription"]');
    expect(one(subscription, ".koe-usage-detail-title").textContent).toBe(es("subscription_usage_title"));
    expect(one(subscription, '[data-field="account"]').textContent).toBe("ana@example.com");
    expect(textsIn(subscription, ".koe-usage-detail-window .koe-usage-detail-row")).toEqual([`${label(WEEKLY)}64 %`, `${label(WEEKLY_FABLE)}0 %`]);
    const reset = es("subscription_resets", resetTime(WEEKLY_RESETS, NOW, "es"));
    expect(textsIn(subscription, ".koe-usage-detail-window > .koe-usage-detail-note")).toEqual([reset, reset]);
    expect(one(subscription, '[data-field="checked"]').textContent).toBe(es("subscription_checked", "hace 3 minutos"));
    expect(all(subscription, '[data-field="warning"]')).toEqual([]);
  });

  it("only reported percentages get a decorative bar, with each window's own level", () => {
    const windows = [window("short", FIVE_HOURS, 92), window("week", WEEKLY, 103), window("model", WEEKLY_FABLE, undefined)];
    const panel = openPanel({ line: subscriptionLineOf(meterOf([claudeUsage({ windows })]), "claude_code") });
    const rows = all(panel, ".koe-usage-detail-window");
    expect(rows.map((row) => row.dataset.level)).toEqual(["warning", "exhausted", "normal"]);
    expect(rows.map((row) => row.querySelector(".koe-status-bar-gauge")?.getAttribute("aria-hidden"))).toEqual(["true", "true", undefined]);
    expect(all(panel, ".koe-usage-detail-window .koe-status-bar-gauge-fill").map((fill) => fill.style.getPropertyValue("--koe-status-gauge-fill"))).toEqual(["0.92", "1"]);
  });

  it("the tokens: the title and the model, every reported row in the Mac's order, the auto-compact window with its bar and note", () => {
    const panel = openPanel({});
    const tokens = one(panel, '[data-section="tokens"]');
    expect(one(tokens, ".koe-usage-detail-title").textContent).toBe(es("usage_title"));
    expect(one(tokens, '[data-field="model"]').textContent).toBe("claude-opus-5-5");
    expect(one(tokens, '[data-field="model"]').getAttribute("aria-label")).toBe(`${es("usage_model")} claude-opus-5-5`);
    expect(all(tokens, "[data-row]").map((row) => [row.dataset.row, one(row, ".koe-usage-detail-label").textContent, one(row, ".koe-usage-detail-value").textContent])).toEqual([
      ["input", es("usage_input"), "2.8K"],
      ["output", es("usage_output"), "533.1K"],
      ["cacheRead", es("usage_cache_read"), "282.6M"],
      ["cacheWrite", es("usage_cache_write"), "2.6M"],
      ["context", es("usage_context"), "130.1K"],
      ["compactionWindow", es("usage_compaction_window"), es("usage_compaction_window_used", percentText(44, "es"))],
    ]);
    const compaction = one(tokens, '[data-row="compactionWindow"]');
    expect(one(compaction, ".koe-status-bar-gauge-fill").style.getPropertyValue("--koe-status-gauge-fill")).toBe("0.44");
    expect(one(compaction, ".koe-usage-detail-note").textContent).toBe(es("usage_compaction_window_note"));
  });

  it("«Ver el uso completo» runs /usage and closes the panel; it is there only for Claude Code", () => {
    const shown: string[] = [];
    const panel = openPanel({ onShowUsage: () => shown.push("usage") });
    const full = one(panel, '[data-action="show-usage"]');
    expect(full.textContent).toBe(es("usage_view_full"));
    fireEvent.click(full);
    expect(shown).toEqual(["usage"]);
    expect(document.querySelector(".koe-usage-panel")).toBeNull();
    cleanup();
    expect(all(openPanel({}), '[data-action="show-usage"]')).toEqual([]);
  });

  it("only what was reported: a Codex session's tokens without gauge nor note; the engine's warning; no subscription without a line", () => {
    const codex: SessionUsage = { inputTokens: 184_250, outputTokens: 12_480, contextTokens: 50_600, model: "gpt-5.5" };
    const panel = openPanel({ usage: codex, line: null });
    expect(all(panel, '[data-section="subscription"]')).toEqual([]);
    expect(all(panel, "[data-row]").map((row) => row.dataset.row)).toEqual(["input", "output", "context"]);
    expect(all(panel, ".koe-status-bar-gauge")).toEqual([]);
    expect(panel.textContent).not.toContain(es("usage_compaction_window_note"));
    cleanup();

    const warned = subscriptionLineOf(warnedMeter(claudeUsage({ account: undefined, checkedAt: undefined })), "claude_code")!;
    const withWarning = openPanel({ line: warned });
    expect(one(withWarning, '[data-field="warning"]').textContent).toBe(engineText(NEAR, "es"));
    expect(all(withWarning, '[data-field="account"]')).toEqual([]);
    expect(all(withWarning, '[data-field="checked"]')).toEqual([]);
  });
});

/** Stand-ins of git's (10) and voice's (30) contributions, voice only while it is on. */
let voiceOn = false;
const standIn = (id: string, order: number, shown: () => boolean): SlotContribution =>
  slot("session.agentStatus", { id, order, render: () => (shown() ? <span data-test={id} /> : null) });
const neighbours = feature("usage-neighbours", { slots: [standIn("git", 10, () => true), standIn("voice", 30, () => voiceOn)] });

async function mountWith(session: Session, agents: readonly SubscriptionUsage[] = []): Promise<Mounted> {
  const engines = await twoEngines();
  engines.own.host.handlers.set(M.AgentsSubscriptionUsage.name, () => resultFields(M.AgentsSubscriptionUsage, { agents }));
  const m = await mount({ features: [sessionsFeature, neighbours], engines });
  started.push(m.app.start());
  await m.settle();
  act(() => m.engines.own.link.current.emit(KoeWire.upsert(session)));
  await m.settle();
  act(() => m.app.navigation.select(WEB));
  await m.settle();
  return m;
}

const bar = (m: Mounted): HTMLElement => one(m.container, '.koe-agent-tab > .koe-slot[data-slot="session.agentStatus"]');
const usageButton = (m: Mounted): HTMLElement => one(bar(m), '[data-field="usage"]');
const parts = (m: Mounted): string[] => [...bar(m).children].map((child) => (child as HTMLElement).dataset.test ?? (child as HTMLElement).dataset.field ?? (child as HTMLElement).className);

async function emit(m: Mounted, message: Parameters<typeof KoeWire.event>[0]): Promise<void> {
  act(() => void m.engines.own.link.current.emit(KoeWire.event(message)));
  await m.settle();
}

describe("the status bar in the window", () => {
  beforeEach(() => {
    voiceOn = false;
    // The windows' resets are told from now: the tests' now, not the day they run on.
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(NOW);
  });

  it("the state, then one usage button before git and voice («Modo voz» only while it is on); no permission mode and no «Entrada · Salida»", async () => {
    const m = await mountWith(web(2, "claude_code", { usage: CLAUDE_TOKENS, permissionMode: "autoMode" }), [claudeUsage()]);
    expect(parts(m)).toEqual(["koe-status-bar-session", "usage", "git"]);
    expect(all(bar(m), '[data-field="session-mode"]')).toEqual([]);
    expect(bar(m).textContent).not.toContain(es("usage_input"));
    expect(bar(m).textContent).not.toContain(es("permission_mode_auto"));
    expect(one(usageButton(m), '[data-field="subscription-compact"]').dataset.agent).toBe("claude_code");
    expect(one(usageButton(m), '[data-field="context-gauge"]').textContent).toBe(percentText(44, "es"));
    voiceOn = true;
    act(() => m.engines.own.link.current.emit(KoeWire.upsert(web(3, "claude_code", { usage: CLAUDE_TOKENS }))));
    await m.settle();
    expect(parts(m)).toEqual(["koe-status-bar-session", "usage", "git", "voice"]);
  });

  it("follows the engine (another percentage, the windows reset); opening the panel asks the engine to check again", async () => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(NOW);
    const m = await mountWith(web(2, "claude_code", { usage: CLAUDE_TOKENS }), [claudeUsage()]);
    expect(m.engines.own.host.callsOf(M.AgentsSubscriptionUsage).length).toBe(1);
    await emit(m, { type: "agents.subscription_usage_changed", usage: claudeUsage({ windows: [window("seven_day", WEEKLY, 71)] }) });
    expect(one(bar(m), '[data-field="subscription-compact"]').textContent).toMatch(/^71 % /);

    fireEvent.click(usageButton(m));
    await m.settle();
    const calls = m.engines.own.host.callsOf(M.AgentsSubscriptionUsage);
    expect(calls.map((call) => call.paramsOf(M.AgentsSubscriptionUsage).refresh ?? false)).toEqual([false, true]);
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });

    await emit(m, { type: "agents.subscription_usage_changed", usage: { agentId: "claude_code", windows: [] } });
    expect(all(bar(m), '[data-field="subscription-compact"]')).toEqual([]);
    expect(all(bar(m), '[data-field="context-gauge"]')).toHaveLength(1);
  });

  it("the engine's warning: a localized notice, and the use in amber", async () => {
    const w = window("seven_day", WEEKLY, 70);
    const m = await mountWith(web(2, "claude_code"), [claudeUsage({ windows: [w] })]);
    expect(one(bar(m), '[data-field="subscription-compact"]').dataset.level).toBe("normal");
    await emit(m, { type: "agents.subscription_warning", warning: { agentId: "claude_code", window: w, message: NEAR } });
    expect(one(bar(m), '[data-field="subscription-compact"]').dataset.level).toBe("warning");
    expect(noticesOf(m.app.client).state.value.map((notice) => [notice.level, notice.content.kind])).toEqual([["warning", "engine"]]);
  });

  it("a Claude Code session sends /usage from the panel", async () => {
    const m = await mountWith(web(2, "claude_code", { usage: CLAUDE_TOKENS }));
    fireEvent.click(usageButton(m));
    fireEvent.click(one(document.body, '.koe-usage-panel [data-action="show-usage"]'));
    await m.settle();
    expect(m.engines.own.host.callsOf(M.SessionSend).map((call) => call.paramsOf(M.SessionSend).text)).toEqual(["/usage"]);
    expect(document.querySelector(".koe-usage-panel")).toBeNull();
  });

  it("a Codex session's panel has no «Ver el uso completo»", async () => {
    const m = await mountWith(web(2, "codex", { usage: { inputTokens: 12_400, outputTokens: 3_100 } }));
    fireEvent.click(usageButton(m));
    expect(document.querySelector(".koe-usage-panel")).not.toBeNull();
    expect(all(document.body, '.koe-usage-panel [data-action="show-usage"]')).toEqual([]);
  });

  it("the feature holds the meter; a session reports nothing before its first message", () => {
    expect(sessionsFeature.heldLists).toContain(subscriptionUsageHeld);
    expect(sessionTokenUsage(web(1, "codex", { usage: { inputTokens: 0, outputTokens: 0 } }))).toBeUndefined();
    expect(sessionTokenUsage(web(1, "codex", { usage: { cost: { amountMicros: 1_000, unit: "USD" } } }))).toBeUndefined();
  });
});

describe("the agent in the status bar", () => {
  it("shows only its logo, with its name in the tooltip and the accessible label", () => {
    const opencode = sessionAgent({ ...KoeWireFixtures.session(S_WEB, { projectId: P_WEB }), provider: "opencode" } as Session, undefined);
    if (opencode === null) throw new Error("no agent");
    const view = render(inTexts(<SessionAgentChipView agent={opencode} />));
    const chip = one(view.container, '[data-field="session-agent"]');
    expect(chip.textContent).toBe("");
    expect(chip.querySelector(".koe-icon")).not.toBeNull();
    expect(chip.getAttribute("role")).toBe("img");
    expect(chip.title).toBe(texts.t("session_agent", "OpenCode"));
    expect(chip.getAttribute("aria-label")).toBe(texts.t("session_agent", "OpenCode"));
  });
});
