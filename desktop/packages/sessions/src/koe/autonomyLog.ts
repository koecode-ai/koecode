/*
 * The wording and the pages of «Lo que hizo Koe» (the Mac's `AutonomyLogView`): each item of
 * `autonomy_log.list` in the app's language, the projects to filter by, the days the items fall in, and the pages
 * joined without repeating an item.
 */
import type { Translate } from "@koe/texts";
import type { AutonomyLogItem } from "@koecode/koewire";
import { placeNames } from "../inbox/inboxModel";

/** The pages read so far, newest first, each item once (a later page's copy of an item replaces the earlier one). */
export function mergePages(shown: readonly AutonomyLogItem[], page: readonly AutonomyLogItem[]): AutonomyLogItem[] {
  const byId = new Map<string, AutonomyLogItem>();
  for (const item of [...shown, ...page]) byId.set(item.id, item);
  return [...byId.values()].sort((a, b) => b.at - a.at);
}

/** The `before` of the next page: the `at` of the oldest item shown. */
export function nextBefore(items: readonly AutonomyLogItem[]): number | undefined {
  return items.length === 0 ? undefined : Math.min(...items.map((item) => item.at));
}

/** The projects the items are about, by name, each once. */
export function logProjects(items: readonly AutonomyLogItem[], language: string): { readonly id: string; readonly name: string }[] {
  const seen = new Map<string, string>();
  for (const item of items) {
    if (item.projectId !== undefined && item.projectName !== undefined && !seen.has(item.projectId)) seen.set(item.projectId, item.projectName);
  }
  const collator = new Intl.Collator(language, { sensitivity: "base" });
  return [...seen].map(([id, name]) => ({ id, name })).sort((a, b) => collator.compare(a.name, b.name));
}

/** The items of one day, in the order shown. */
export interface LogDay {
  /** The day's start, local time. */
  readonly day: number;
  readonly items: readonly AutonomyLogItem[];
}

/** `items` (newest first) by local day. */
export function logDays(items: readonly AutonomyLogItem[]): LogDay[] {
  const days: { day: number; items: AutonomyLogItem[] }[] = [];
  for (const item of items) {
    const date = new Date(item.at);
    const day = new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
    const last = days.at(-1);
    if (last !== undefined && last.day === day) last.items.push(item);
    else days.push({ day, items: [item] });
  }
  return days;
}

/** The day's heading: «lunes, 16 de noviembre». */
export function dayTitle(day: number, language: string): string {
  return new Intl.DateTimeFormat(language, { weekday: "long", day: "numeric", month: "long" }).format(new Date(day));
}

/** The time of an item: «16:05». */
export function timeOf(at: number, language: string): string {
  return new Intl.DateTimeFormat(language, { hour: "2-digit", minute: "2-digit" }).format(new Date(at));
}

/** What an item says in one line. */
export function logTitle(item: AutonomyLogItem, t: Translate): string {
  const session = item.sessionName ?? t("peer_message_unknown_session");
  const text = item.text ?? "";
  switch (item.kind) {
    case "wake":
      return t("autonomy_log_wake", String(item.wakeEventCount ?? 0));
    case "decision":
      switch (item.decisionStatus) {
        case "answered":
          return t("autonomy_log_decision_answered", text);
        case "withdrawn":
          return t("autonomy_log_decision_withdrawn", text);
        case "resolved":
          return t("autonomy_log_decision_resolved", text);
        default:
          return t("autonomy_log_decision_posted", text);
      }
    case "delegation":
      switch (item.outcome) {
        case "imitation":
          return t("autonomy_log_imitation", session);
        case "refused":
          return t("autonomy_log_delegation_refused", session);
        default:
          return t("autonomy_log_delegation", session);
      }
    case "action": {
      // A plan Koe integrated on its own, in entries written before the engine stopped doing so.
      return t(item.outcome === "done" ? "autonomy_log_plan_integrated" : "autonomy_log_plan_integrate_refused", text);
    }
    case "pause":
      return t(item.paused === true ? "autonomy_log_paused" : "autonomy_log_resumed");
    case "project_context":
      return t("autonomy_log_project_context", session, item.projectName ?? t("autonomy_log_unknown_project"));
    default:
      // A kind this app does not know: its text, or the kind as it comes.
      return item.text ?? item.kind;
  }
}

/**
 * What an item carries besides its title: the message Koe sent to a session. Undefined for the rest (a decision's
 * text is its title).
 */
export function logText(item: AutonomyLogItem): string | undefined {
  return item.kind === "delegation" ? nonEmpty(item.text) : undefined;
}

function nonEmpty(text: string | undefined): string | undefined {
  return text === undefined || text.trim() === "" ? undefined : text;
}

/** Where and when: the project, the session (not for a delegation, whose title says it) and the time. */
export function logOrigin(item: AutonomyLogItem, language: string): string {
  // A delegation's title already names the session.
  const places = placeNames([item.projectName, item.kind === "delegation" ? undefined : item.sessionName], language);
  return [...places, timeOf(item.at, language)].join(" · ");
}

/** What became of a delegation or an action; undefined for the rest, and for `done`. */
export function logOutcome(item: AutonomyLogItem, t: Translate): string | undefined {
  if (item.kind !== "delegation" && item.kind !== "action") return undefined;
  switch (item.outcome) {
    case "queued":
      return t("autonomy_log_outcome_queued");
    case "sent":
      return t("autonomy_log_outcome_sent");
    case "verified":
      return t("autonomy_log_outcome_verified");
    case "expired":
      return t("autonomy_log_outcome_expired");
    case "refused":
      return t("autonomy_log_outcome_refused");
    case "imitation":
      return t("autonomy_log_outcome_imitation");
    default:
      return undefined;
  }
}

/** One line of a context's change: kept, removed or added; `skip` stands for `count` kept lines not shown. */
export type ContextLine =
  | { readonly kind: "same" | "removed" | "added"; readonly text: string }
  | { readonly kind: "skip"; readonly count: number };

/** What a `project_context` item changed; undefined for the rest. */
export interface ContextChange {
  /** The project had no context before: everything is new. */
  readonly wasEmpty: boolean;
  /** The context was cleared. */
  readonly cleared: boolean;
  /** Its lines, with the kept ones far from any change folded into `skip`. */
  readonly lines: readonly ContextLine[];
  /** Every line, none folded. */
  readonly allLines: readonly ContextLine[];
}

/** Kept lines shown around each change; the rest fold. */
const CONTEXT_AROUND = 2;

/** Past this many line pairs the diff is not worked out: the text before goes out whole and the one after comes in. */
const MAX_DIFF_CELLS = 250_000;

export function contextChange(item: AutonomyLogItem): ContextChange | undefined {
  if (item.kind !== "project_context") return undefined;
  const before = item.contextBefore ?? "";
  const after = item.contextAfter ?? "";
  const allLines = lineDiff(linesOf(before), linesOf(after));
  return { wasEmpty: before.trim() === "", cleared: after.trim() === "", lines: foldKept(allLines), allLines };
}

function linesOf(text: string): string[] {
  if (text.trim() === "") return [];
  return text.replace(/\r\n/g, "\n").replace(/\n+$/, "").split("\n");
}

/** The lines of `after` against `before`, by their longest common run (removed before added at each change). */
export function lineDiff(before: readonly string[], after: readonly string[]): ContextLine[] {
  const n = before.length;
  const m = after.length;
  if (n * m > MAX_DIFF_CELLS) {
    return [...before.map((text) => ({ kind: "removed" as const, text })), ...after.map((text) => ({ kind: "added" as const, text }))];
  }
  // common[i][j]: the longest common run of before[i..] and after[j..].
  const common = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      common[i]![j] = before[i] === after[j] ? common[i + 1]![j + 1]! + 1 : Math.max(common[i + 1]![j]!, common[i]![j + 1]!);
    }
  }
  const lines: ContextLine[] = [];
  let i = 0;
  let j = 0;
  while (i < n || j < m) {
    if (i < n && j < m && before[i] === after[j]) {
      lines.push({ kind: "same", text: before[i]! });
      i++;
      j++;
    } else if (i < n && (j >= m || common[i + 1]![j]! >= common[i]![j + 1]!)) {
      lines.push({ kind: "removed", text: before[i]! });
      i++;
    } else {
      lines.push({ kind: "added", text: after[j]! });
      j++;
    }
  }
  return lines;
}

/** `lines` with the kept lines more than {@link CONTEXT_AROUND} away from a change folded into one `skip`. */
function foldKept(lines: readonly ContextLine[]): ContextLine[] {
  const changed = lines.map((line) => line.kind === "removed" || line.kind === "added");
  const near = lines.map((_, index) => {
    for (let k = Math.max(0, index - CONTEXT_AROUND); k <= Math.min(lines.length - 1, index + CONTEXT_AROUND); k++) if (changed[k]) return true;
    return false;
  });
  const folded: ContextLine[] = [];
  let skipped = 0;
  lines.forEach((line, index) => {
    if (near[index]) {
      if (skipped > 0) folded.push({ kind: "skip", count: skipped });
      skipped = 0;
      folded.push(line);
    } else {
      skipped += 1;
    }
  });
  if (skipped > 0) folded.push({ kind: "skip", count: skipped });
  return folded;
}
