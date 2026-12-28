/*
 * The models of the work thread's rows: what each row of a block says and whether it opens, worded with the catalog's
 * texts (`t`), so the views only draw them. The Apple apps' counterpart is apple/Shared/Models/ChatThreadRows.swift,
 * with the same texts and formats. Pure: no React, no state, the clock passed in.
 */
import type { SymbolName } from "@koe/shell";
import type { ChatEntry, Delivery, PermissionEntry, PlanEntry, ToolEntry } from "@koe/state";
import type { Translate } from "@koe/texts";
import type { ChatPlanEntryStatus, Diff, PermissionOption, Text, ToolLocation } from "@koecode/koewire";
import { ToolText } from "../chatModel";
import { chatDiffModel } from "./chatDiff";
import { type ThreadBlock, type ThreadStep, type ThreadTurnMeta, startsTurn, visibleOutput } from "./chatThread";
import { displayName, iconForTool } from "./toolIcons";

// --- The icon and verb of a step -------------------------------------------------------------------------

/** How a step looks by its call's kind: its symbol and its verb. The one table of the thread's icons and verbs. */
export interface ThreadStepLook {
  readonly name: string;
  readonly icon: SymbolName;
  /** Null for a kind the thread has no verb for (`think`, `switch_mode`, `other`, none): the step shows the call's own text. */
  readonly verb: string | null;
}

/**
 * The look of a call of `kind` (undefined when the engine gave none). `toolName`: the call's name, for today's icon
 * when the kind says nothing. `isNewFile`: an edit that creates its file. `running`: the call is in course.
 */
export function threadStepLook(t: Translate, kind: string | undefined, toolName: string, isNewFile = false, running = false): ThreadStepLook {
  const name = displayName(toolName);
  switch (kind) {
    case "read":
      return { name, icon: "doc.text", verb: t("thread_step_read") };
    case "search":
      return { name, icon: "magnifyingglass", verb: t("thread_step_searched") };
    case "edit":
      if (running) return { name, icon: isNewFile ? "doc.badge.plus" : "pencil", verb: t("thread_step_editing") };
      return isNewFile ? { name, icon: "doc.badge.plus", verb: t("thread_step_created") } : { name, icon: "pencil", verb: t("thread_step_edited") };
    case "execute":
      return { name, icon: "terminal", verb: t(running ? "thread_step_running" : "thread_step_ran") };
    case "delete":
      return { name, icon: "xmark.bin", verb: t("thread_step_deleted") };
    case "move":
      return { name, icon: "arrow.right.doc.on.clipboard", verb: t("thread_step_moved") };
    case "fetch":
      return { name, icon: "globe", verb: t("thread_step_fetched") };
    default:
      // think, switch_mode, other, a kind this app does not know, or none: today's icon by name.
      return { name, icon: iconForTool(toolName), verb: null };
  }
}

/** The state at the end of a step's line: the spinner, ✓ or a red ✕. */
export type ThreadStepState = "running" | "succeeded" | "failed";

/** A call's state: in course until it ends; failed or rejected, ✕; any other end (also one this app does not know), ✓. */
export function stepStateOf(call: ToolEntry): ThreadStepState {
  switch (call.tool.state) {
    case "running":
      return "running";
    case "failed":
    case "denied":
      return "failed";
    default:
      return "succeeded";
  }
}

/** The state's accessible name, for the leading icon. */
export function stepStateLabel(t: Translate, state: ThreadStepState): string {
  return t(state === "running" ? "tool_running" : state === "failed" ? "tool_failed" : "tool_succeeded");
}

// --- Pieces common to the rows -----------------------------------------------------------------------------

/** The thread's durations and paths, written the same way in every row. */
export const ThreadFormat = {
  /**
   * A duration as the thread writes it: «<1 s», «6 s», «1 min 4 s», «1 h 2 min». `rounded` gives whole minutes from
   * one minute on («4 min»), for a finished turn's line. The unit symbols are the same in every language, as on Apple.
   */
  duration(milliseconds: number, rounded = false): string {
    if (milliseconds < 1000) return "<1 s";
    let seconds = Math.floor((milliseconds + 500) / 1000);
    if (rounded && seconds >= 60) seconds = Math.floor((seconds + 30) / 60) * 60;
    const hours = Math.floor(seconds / 3600);
    const minutes = Math.floor((seconds % 3600) / 60);
    const rest = seconds % 60;
    if (hours > 0) return minutes > 0 ? `${hours} h ${minutes} min` : `${hours} h`;
    if (minutes > 0) return rest > 0 ? `${minutes} min ${rest} s` : `${minutes} min`;
    return `${rest} s`;
  },

  /** A path's last component, the file's name. */
  fileName(path: string): string {
    const parts = path.split(/[/\\]/).filter((part) => part !== "");
    return parts[parts.length - 1] ?? path;
  },

  /** KoeWire gives a path inside the session's folder relative to it and one outside it absolute: only a relative one opens in the session's Files. */
  projectPath(path: string): string | null {
    const value = path.replaceAll("\\", "/");
    if (value.startsWith("/") || value.endsWith("/") || value.endsWith("/.") || /[:\0]/.test(value)) return null;
    const parts = value.split("/").filter((part) => part && part !== ".");
    if (parts[0]?.startsWith("~") || parts.includes("..")) return null;
    const result = parts.join("/");
    return result.trim() ? result : null;
  },

  /** The disclosure's accessible name of a row that opens. */
  disclosureLabel(t: Translate, open: boolean): string {
    return t(open ? "hide_details" : "show_details");
  },

  /** A time range: «9:33–9:37» with an en dash, or one time when both are the same. */
  range(from: string, to: string): string {
    return from === to ? from : `${from}–${to}`;
  },
};

/** A file's added and removed lines as a row shows them: «+N» in green, «−M» in red. */
export interface ThreadCounts {
  /** «+N»; null when the change only removed lines. */
  readonly added: string | null;
  /** «−M»; null when it removed none. */
  readonly removed: string | null;
}

/** The counts of a change: «+N» unless it only removed lines (so «+0» for an empty change), «−M» only when it removed some. */
export function threadCounts(additions: number, deletions: number): ThreadCounts {
  return { added: additions > 0 || deletions === 0 ? `+${additions}` : null, removed: deletions > 0 ? `−${deletions}` : null };
}

/** The input fields that hold what a call of each kind works on, whole. */
const SUBJECT_FIELDS: Readonly<Record<string, readonly string[]>> = { execute: ["command", "cmd"], search: ["pattern", "query"], fetch: ["query", "url"] };

/**
 * What a call works on, as the agent named it: the command, pattern, query or address from its input, whole (never
 * cut), else its name (an ACP agent's title says it), else today's summary.
 */
export function subjectOf(call: ToolEntry): string {
  const tool = call.tool;
  for (const field of SUBJECT_FIELDS[tool.kind ?? ""] ?? []) {
    const value = tool.input?.get(field);
    if (value?.kind === "str" && value.value !== "") return value.value;
    if (value?.kind === "arr" && value.value.length > 0 && value.value.every((word) => word.kind === "str")) {
      return value.value.map((word) => (word.kind === "str" ? word.value : "")).join(" ");
    }
  }
  if (tool.kind !== undefined && tool.name !== "") return tool.name;
  return ToolText.summary(tool.detail?.primaryInfo, tool.input) ?? tool.name;
}

/** The file a call works on: its diff's, else its first location's. */
export interface ThreadFile {
  readonly path: string;
  readonly line: number | null;
}

function fileTarget(path: string | null, locations?: readonly ToolLocation[]): ThreadFile | null {
  path = path && ThreadFormat.projectPath(path);
  if (!path) return null;
  const location = locations?.find((item) =>
    Number.isInteger(item.line) && (item.line ?? 0) > 0 && ThreadFormat.projectPath(item.path) === path);
  return { path, line: location?.line ?? null };
}

function pathOf(call: ToolEntry): string | null {
  const diffPath = call.tool.diff?.filePath;
  if (diffPath !== undefined && diffPath !== "") return diffPath;
  return call.tool.locations?.[0]?.path ?? null;
}


/** The app's name of an option the agent did not name, by its kind: allow once «Permitir», always «Siempre», a reject «Rechazar». */
export function optionTitle(t: Translate, option: PermissionOption, answered = false): string {
  if (!answered && option.name !== undefined && option.name.trim() !== "") return option.name;
  switch (option.kind) {
    case "allow_once":
      return t("allow");
    case "allow_always":
      return t("always");
    case "reject_once":
    case "reject_always":
      return t("deny");
    default:
      return option.name || option.kind;
  }
}

/**
 * Use the localized kind for answers, keeping agent labels for custom options.
 * When no choice is recorded, use the outcome if known.
 */
export function permissionAnswerText(t: Translate, permission: PermissionEntry | null): string | null {
  if (permission === null) return null;
  const { optionId, options, outcome } = permission.permission;
  const chosen = optionId === undefined ? undefined : options?.find((option) => option.optionId === optionId);
  if (chosen !== undefined) return optionTitle(t, chosen, true);
  switch (outcome) {
    case "allowed":
      return t("allow");
    case "allowed_always":
      return t("always");
    case "denied":
      return t("deny");
    default:
      return null;
  }
}

// --- A step's row --------------------------------------------------------------------------------------------

/** The model of one step of the thread, by what it is. */
export type ThreadStepRow =
  | ({ readonly row: "group" } & ThreadGroupRow)
  | ({ readonly row: "edit" } & ThreadEditRow)
  | ({ readonly row: "command" } & ThreadCommandRow)
  | ({ readonly row: "tool" } & ThreadToolRow)
  /** A call without `kind` (an old history): the plain tool row. */
  | { readonly row: "call"; readonly id: string; readonly entry: ToolEntry; readonly answer: string | null };

/** The row of `step`. `engineText`: the engine's texts in the app's language, for what an answered permission asked. */
export function threadStepRow(t: Translate, step: ThreadStep, engineText?: (text: Text) => string): ThreadStepRow {
  switch (step.step) {
    case "group":
      return { row: "group", ...threadGroupRow(t, step) };
    case "permission":
      return { row: "tool", ...answeredPermissionRow(t, step.entry, engineText) };
    case "tool":
      switch (step.call.tool.kind) {
        case undefined:
          return { row: "call", id: step.id, entry: step.call, answer: permissionAnswerText(t, step.permission) };
        case "edit":
          return { row: "edit", ...threadEditRow(t, step) };
        case "execute":
          return { row: "command", ...threadCommandRow(t, step) };
        default:
          return { row: "tool", ...threadToolRow(t, step) };
      }
  }
}

/** One entry of a group's opened list. */
export interface ThreadGroupEntry {
  readonly id: string;
  readonly isSearch: boolean;
  readonly file?: ThreadFile | null;
  /** The path read, or what was searched. */
  readonly text: string;
  /** «línea 12» for a read, the result for a search, when known. */
  readonly detail: string | null;
}

/** Reads and searches in a row: «Leyó 3 archivos y buscó «X»», which opens to the list of the paths (and lines) and of the searches. */
export interface ThreadGroupRow {
  readonly acpTitle: string;
  readonly parts: readonly { name: string; object: string }[];
  readonly id: string;
  readonly icon: SymbolName;
  /** «Leyó 3 archivos», or «Buscó «X»» without reads. */
  readonly title: string;
  /** «y buscó «X»» after the reads; null without searches or without reads. */
  readonly detail: string | null;
  readonly state: ThreadStepState;
  readonly entries: readonly ThreadGroupEntry[];
  /** A group always has its list to show. */
  readonly opens: boolean;
  /** Every group starts closed. */
  readonly opensByDefault: false;
}

export function threadGroupRow(t: Translate, group: Extract<ThreadStep, { step: "group" }>): ThreadGroupRow {
  const searches = group.calls.filter((call) => call.tool.kind === "search");
  const only = searches.length === 1 ? searches[0] : undefined;
  const query = only === undefined ? null : subjectOf(only);
  let title: string;
  let detail: string | null = null;
  if (group.reads > 0) {
    title = t("thread_group_read", group.reads);
    if (query !== null) detail = t("thread_group_and_searched_query", query);
    else if (searches.length > 0) detail = t("thread_group_and_searched_times", searches.length);
  } else {
    title = query === null ? t("thread_group_searched_times", searches.length) : t("thread_group_searched_query", query);
  }
  const byName = new Map<string, ToolEntry[]>();
  for (const call of group.calls) {
    const calls = byName.get(call.tool.name);
    if (calls) calls.push(call);
    else byName.set(call.tool.name, [call]);
  }
  const parts = Array.from(byName, ([name, calls]) => ({
    name: displayName(name),
    object: calls[0]?.tool.kind === "read" ? t("thread_group_files", calls.length)
      : calls.length === 1 && calls[0] ? subjectOf(calls[0]) : t("thread_group_searches", calls.length),
  }));
  const entries = group.calls.map((call): ThreadGroupEntry => {
    if (call.tool.kind === "search") {
      const result = call.tool.detail?.resultInfo;
      return { id: call.id, isSearch: true, text: subjectOf(call), detail: result === undefined || result.trim() === "" ? null : result };
    }
    const location: ToolLocation | undefined = call.tool.locations?.[0];
    return { id: call.id, isSearch: false, file: fileTarget(location?.path ?? null, call.tool.locations), text: location?.path ?? subjectOf(call), detail: location?.line === undefined ? null : t("thread_line", location.line) };
  });
  return {
    id: group.id,
    acpTitle: group.calls.map((call) => {
      const path = pathOf(call);
      return path === null ? subjectOf(call) : ThreadFormat.fileName(path);
    }).join(" · "),
    parts,
    icon: group.reads > 0 ? "doc.text" : "magnifyingglass",
    title,
    detail,
    state: group.calls.some((call) => call.tool.state === "running") ? "running" : "succeeded",
    entries,
    opens: entries.length > 0,
    opensByDefault: false,
  };
}

/**
 * An edit: «Editó nombre +N −M», «Creó» for a new file, «Editando» while in course (which does not open). It opens to
 * a diff headed by its path and any output.
 */
export interface ThreadEditRow extends ThreadResult {
  readonly id: string;
  readonly look: ThreadStepLook;
  /** The file's name. */
  readonly name: string;
  /** Its path as the engine gave it, for the diff's header. */
  readonly path: string | null;
  readonly file: ThreadFile | null;
  readonly state: ThreadStepState;
  /** Null without a diff: the row shows no counts. */
  readonly additions: number | null;
  readonly deletions: number | null;
  /** «+N −M» at the line's end: null without a diff, and while the edit is in course. */
  readonly counts: ThreadCounts | null;
  readonly diff: Diff | null;
  /** The notice over a cut diff (`Diff.truncated`). */
  readonly truncatedNotice: string | null;
  /** The answered permission's choice, in grey at the end. */
  readonly answer: string | null;
}

export function threadEditRow(t: Translate, step: Extract<ThreadStep, { step: "tool" }>): ThreadEditRow {
  const call = step.call;
  const running = call.tool.state === "running";
  const diff = call.tool.diff ?? null;
  const counts = diff === null ? null : chatDiffModel(diff);
  const path = pathOf(call);
  const result = threadResult(t, step);
  return {
    id: call.id,
    look: threadStepLook(t, "edit", call.tool.name, diff?.isNewFile === true, running),
    name: path === null ? subjectOf(call) : ThreadFormat.fileName(path),
    path,
    file: fileTarget(path, call.tool.locations),
    state: stepStateOf(call),
    additions: counts?.additions ?? null,
    deletions: counts?.deletions ?? null,
    counts: counts === null || running ? null : threadCounts(counts.additions, counts.deletions),
    diff,
    truncatedNotice: diff?.truncated === true ? t("thread_diff_truncated") : null,
    ...result,
    opens: result.opens || (!running && diff !== null),
    answer: permissionAnswerText(t, step.permission),
  };
}

/** The visible failure reason and optional output shared by all tool kinds. */
interface ThreadResult {
  readonly failure: string | null;
  readonly output: string | null;
  readonly lastLines: string | null;
  readonly opens: boolean;
  readonly opensByDefault: boolean;
}

function threadResult(t: Translate, step: Extract<ThreadStep, { step: "tool" }>): ThreadResult {
  const state = stepStateOf(step.call);
  const result = state === "running" ? undefined : step.call.tool.output;
  const output = result ? visibleOutput(step.call) : null;
  let failure = null;
  if (state === "failed") {
    if (result?.signal?.trim()) failure = t("thread_exit_signal", result.signal);
    else if (result?.exitCode) failure = t("thread_exit_code", result.exitCode);
    else failure = t("tool_failed");
  }
  return {
    failure,
    output,
    lastLines: output && result?.truncated ? t("thread_output_last_lines", output.split("\n").length) : null,
    opens: output !== null,
    opensByDefault: output !== null && step.open,
  };
}

export interface ThreadCommandRow extends ThreadResult {
  readonly id: string;
  readonly look: ThreadStepLook;
  /** The command, whole. */
  readonly command: string;
  readonly state: ThreadStepState;
  /** The output's header: «$ orden». */
  readonly prompt: string;
  readonly answer: string | null;
}

export function threadCommandRow(t: Translate, step: Extract<ThreadStep, { step: "tool" }>): ThreadCommandRow {
  const call = step.call;
  const running = call.tool.state === "running";
  const command = subjectOf(call);
  return {
    id: call.id,
    look: threadStepLook(t, "execute", call.tool.name, false, running),
    command,
    state: stepStateOf(call),
    prompt: `$ ${command}`,
    ...threadResult(t, step),
    answer: permissionAnswerText(t, step.permission),
  };
}

/**
 * Any other step: a read or search on its own (one that failed), a delete, a move, a fetch, a call of kind think,
 * switch_mode or other (today's icon by name, no verb), or an answered permission without its call.
 */
export interface ThreadToolRow extends ThreadResult {
  readonly id: string;
  readonly look: ThreadStepLook;
  /** The file, the address or what was searched; the call's own name without a verb. */
  readonly object: string;
  readonly file: ThreadFile | null;
  readonly state: ThreadStepState;
  readonly answer: string | null;
}

export function threadToolRow(t: Translate, step: Extract<ThreadStep, { step: "tool" }>): ThreadToolRow {
  const call = step.call;
  const kind = call.tool.kind;
  let object: string;
  let file = null;
  switch (kind) {
    case "read":
    case "delete":
    case "move": {
      const path = pathOf(call);
      file = fileTarget(path, call.tool.locations);
      object = path === null ? subjectOf(call) : ThreadFormat.fileName(path);
      break;
    }
    case "search":
    case "fetch":
      object = subjectOf(call);
      break;
    default:
      object = ToolText.summary(call.tool.detail?.primaryInfo, call.tool.input) ?? displayName(call.tool.name);
  }
  return {
    id: call.id,
    look: threadStepLook(t, kind, call.tool.name, false, call.tool.state === "running"),
    object,
    file,
    state: stepStateOf(call),
    answer: permissionAnswerText(t, step.permission),
    ...threadResult(t, step),
  };
}

/**
 * An answered permission whose call the chat does not have: the tool's icon by its name, what the agent asked (in the
 * app's language, `engineText`), and the answer.
 */
export function answeredPermissionRow(t: Translate, entry: PermissionEntry, engineText?: (text: Text) => string): ThreadToolRow {
  const permission = entry.permission;
  const message = engineText === undefined ? "" : engineText(permission.message).trim();
  return {
    id: entry.id,
    look: threadStepLook(t, undefined, permission.tool),
    file: null,
    object: message === "" ? permission.tool : message,
    state: permission.outcome === "denied" ? "failed" : "succeeded",
    answer: permissionAnswerText(t, entry),
    failure: permission.outcome === "denied" ? t("tool_failed") : null,
    output: null,
    lastLines: null,
    opens: false,
    opensByDefault: false,
  };
}

// --- The other blocks --------------------------------------------------------------------------------------

/** Where an entry of the plan stands, as the bar draws it. */
export type ThreadPlanState = "done" | "inProgress" | "pending";

export interface ThreadPlanEntry {
  readonly content: string;
  readonly state: ThreadPlanState;
  /** For accessibility: «Hecho», «En curso», «Pendiente», or the agent's own status when this app does not know it. */
  readonly stateLabel: string;
  /** «Prioridad alta», in orange; null otherwise. */
  readonly priority: string | null;
}

/**
 * The plan bar above the composer: the progress, «N de M» and the step in course; it unfolds to every step. It shows
 * the last turn's plan while the turn works, changed in place by each revision, and goes when the turn ends.
 */
export interface ThreadPlanBar {
  /** The plan item's id. */
  readonly id: string;
  readonly title: string;
  readonly entries: readonly ThreadPlanEntry[];
  readonly done: number;
  readonly total: number;
  /** From 0 to 1. */
  readonly fraction: number;
  /** «2 de 5». */
  readonly progress: string;
  /** The entry in course, if any. */
  readonly current: string | null;
}

function planState(t: Translate, status: ChatPlanEntryStatus): [ThreadPlanState, string] {
  switch (status) {
    case "completed":
      return ["done", t("tool_succeeded")];
    case "in_progress":
      return ["inProgress", t("tool_running")];
    case "pending":
      return ["pending", t("pending")];
    default:
      // A status this app does not know counts as pending and keeps its own name.
      return ["pending", String(status)];
  }
}

/** The bar of `plan`. */
export function threadPlanBarOf(t: Translate, plan: PlanEntry): ThreadPlanBar {
  const entries = plan.plan.entries.map((entry): ThreadPlanEntry => {
    const [state, stateLabel] = planState(t, entry.status);
    return { content: entry.content, state, stateLabel, priority: entry.priority === "high" ? t("thread_plan_high_priority") : null };
  });
  const done = entries.filter((entry) => entry.state === "done").length;
  return {
    id: plan.id,
    title: t("thread_plan_title"),
    entries,
    done,
    total: entries.length,
    fraction: entries.length === 0 ? 0 : done / entries.length,
    progress: t("thread_plan_progress", done, entries.length),
    current: entries.find((entry) => entry.state === "inProgress")?.content ?? null,
  };
}

/**
 * The plan bar of a chat's entries: the newest plan of the last turn, while it works (`working`, as for
 * `threadBlocks`); null when the last turn has no plan or has ended.
 */
export function threadPlanBar(t: Translate, entries: readonly ChatEntry[], working: boolean): ThreadPlanBar | null {
  if (!working) return null;
  for (let index = entries.length - 1; index >= 0; index--) {
    const entry = entries[index] as ChatEntry;
    if (entry.kind === "plan") return threadPlanBarOf(t, entry);
    if (startsTurn(entry)) return null;
  }
  return null;
}

/** The turn's line at its end: «9:33–9:37 · 4 min · 9 pasos» once finished; «Trabajando · 1 min 4 s» with the spinner while it works. */
export interface ThreadTurnLine {
  readonly isWorking: boolean;
  readonly text: string;
}

/** `now`: the clock (unix-ms), for the turn in course, ticked each second. `time`: how a time of day is written. */
export function threadTurnLine(t: Translate, meta: ThreadTurnMeta, now: number, time: (ms: number) => string): ThreadTurnLine {
  if (meta.working) {
    const elapsed = Math.max(0, now - meta.start);
    return { isWorking: true, text: t(meta.thinking ? "thread_thinking" : "thread_working", ThreadFormat.duration(Math.max(elapsed, 1000))) };
  }
  const elapsed = Math.max(0, meta.end - meta.start);
  return { isWorking: false, text: t("thread_turn_meta", ThreadFormat.range(time(meta.start), time(meta.end)), ThreadFormat.duration(elapsed, true), meta.steps) };
}

/**
 * The turn's line as the chat shows it: the turn in course only while the session processes (`processing`, the user's
 * turn working or compacting), so not while it waits for the user on a question; a finished turn always.
 */
export function threadTurnLineShown(t: Translate, meta: ThreadTurnMeta, processing: boolean, now: number, time: (ms: number) => string): ThreadTurnLine | null {
  if (meta.working && !processing) return null;
  return threadTurnLine(t, meta, now, time);
}

/**
 * The line at the end of a chat while its session processes, besides the thread's: none for the user's turn, whose
 * turn line («Trabajando · 1 min 4 s», the `meta` block) says it; today's «Trabajando en segundo plano» for a turn the
 * engine opened (`background`), which keeps no count; and today's «Procesando…» when the thread has no line to count
 * from (a chat without that turn's entries).
 */
export function threadProcessingLine(blocks: readonly ThreadBlock[], processing: boolean, background: boolean): "user" | "background" | null {
  if (!processing) return null;
  if (background) return "background";
  return blocks.some((block) => block.block === "meta" && block.meta.working) ? null : "user";
}

/** What a user's prompt says under its bubble: only when there is something to say («En cola», «No enviado» with «Reintentar», «Cancelado»). */
export interface ThreadDeliveryMark {
  readonly mark: "queued" | "notSent" | "cancelled";
  readonly text: string;
  /** «Reintentar», on a prompt that was not sent. */
  readonly retryTitle: string | null;
  readonly isFailure: boolean;
}

/** The mark of a prompt in `delivery`; `online`: its engine is connected. Null while it goes out, and once the engine or the agent has it. */
export function threadDeliveryMark(t: Translate, delivery: Delivery, online: boolean): ThreadDeliveryMark | null {
  switch (delivery) {
    case "sending":
      return online ? null : { mark: "queued", text: t("message_queued"), retryTitle: null, isFailure: false };
    case "failed":
      return { mark: "notSent", text: t("message_not_sent"), retryTitle: t("retry"), isFailure: true };
    case "discarded":
      return { mark: "cancelled", text: t("message_cancelled"), retryTitle: null, isFailure: false };
    default:
      return null;
  }
}

/**
 * The texts of the permission card in the thread: its title by the call's kind («¿Ejecutar esta orden?» with the
 * command, «¿Editar este archivo?» or «¿Crear este archivo?» with the diff, else «Permiso requerido» with the tool and
 * what the agent asks, in the app's language through `engineText`).
 */
export interface ThreadPermissionPrompt {
  readonly id: string;
  readonly title: string;
  /** The command, for an `execute` call. */
  readonly command: string | null;
  /** «$ orden», as the card shows the command. */
  readonly prompt: string | null;
  /** The diff, for an edit with one. */
  readonly diff: Diff | null;
  /** The tool's name and what the agent asks, for any other. */
  readonly tool: string | null;
  readonly message: string | null;
}

export function threadPermissionPrompt(
  t: Translate,
  block: Extract<ThreadBlock, { block: "permission" }>,
  engineText: (text: Text) => string,
): ThreadPermissionPrompt {
  const call = block.call;
  const diff = call?.tool.diff;
  if (call !== null && call.tool.kind === "execute") {
    const command = subjectOf(call);
    return { id: block.id, title: t("thread_permission_run_command"), command, prompt: `$ ${command}`, diff: null, tool: null, message: null };
  }
  if (call !== null && call.tool.kind === "edit" && diff !== undefined) {
    return { id: block.id, title: t(diff.isNewFile ? "thread_permission_create_file" : "thread_permission_edit_file"), command: null, prompt: null, diff, tool: null, message: null };
  }
  const tool = block.entry.permission.tool;
  const message = engineText(block.entry.permission.message).trim();
  return { id: block.id, title: t("permission_required"), command: null, prompt: null, diff: null, tool, message: message === "" || message === tool ? null : message };
}

/** One button of the permission card. */
export interface ThreadPermissionButton {
  readonly option: PermissionOption;
  readonly title: string;
  /** The first is filled with the accent; a reject is red; the rest are plain. */
  readonly style: "primary" | "reject" | "plain";
}

/**
 * The buttons of the permission card: one per option the request offers, with the agent's name, in its order; without
 * options, allow, always (when offered) and deny, in that order («Permitir», «Siempre»,
 * «Rechazar»), named by the app. The first is filled; a reject is red. The app's «Siempre» says in its tooltip what it does.
 */
export function threadPermissionButtons(t: Translate, options: readonly PermissionOption[] | undefined, allowAlways: boolean): ThreadPermissionButton[] {
  const offered: readonly PermissionOption[] =
    options !== undefined && options.length > 0
      ? options
      : [
          { optionId: "allow_once", kind: "allow_once" },
          ...(allowAlways ? [{ optionId: "allow_always", kind: "allow_always" } as const] : []),
          { optionId: "reject_once", kind: "reject_once" },
        ];
  return offered.map((option, index) => ({
    option,
    title: optionTitle(t, option),
    style: option.kind === "reject_once" || option.kind === "reject_always" ? "reject" : index === 0 ? "primary" : "plain",
  }));
}

export function canFoldNotice(text: string): boolean {
  if (text.split("\n", 5).length > 4) return true;
  if (text.length <= 280) return false;
  let count = 0;
  for (const _ of new Intl.Segmenter().segment(text)) {
    if (++count > 280) return true;
  }
  return false;
}
