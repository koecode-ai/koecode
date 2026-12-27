import type { TextKey } from "@koe/shell";
import { type EngineSessionState, type Presentation, type SessionBlock, type SessionWaitShown, engineState, isQuestion, sessionBlock } from "@koe/state";
import type { Translate } from "@koe/texts";
import type { Session } from "@koecode/koewire";

/**
 * What a session is doing, in the words the list's row and the status bar say: every state of the engine's
 * `state` and `waiting_for` (through `@koe/state`'s one mapping, `engineState`), with `turn_origin`, the subagents
 * and `awaiting_reply_since`, gets its own one; without a `state` this app knows, `status`, `activity` and the pending
 * prompt. What it waits for comes only from `waiting_for`. Wider than `@koe/state`'s `SessionPhase`, which the rest of the
 * app reads: this one tells the engine's own turns (`background`) and the subagents apart.
 */
export type SessionStatusKind =
  /** No session selected, or it is not in the state. */
  | "none"
  /** The agent's process is not running. */
  | "stopped"
  /** The agent's process is starting. */
  | "starting"
  /** Running and waiting for a prompt. */
  | "ready"
  /** In a turn of the user's (`turn_origin: user`, or none): «Procesando». */
  | "working"
  /** In a turn the engine opened by itself (`turn_origin: background`), working or compacting. */
  | "working_background"
  /** Compacting its context in a turn of the user's. */
  | "compacting"
  /** Idle, with subagents still working. */
  | "subagents"
  /** The turn is over and the agent's work in the background goes on (`waiting_for_background`). */
  | "background_work"
  /** Blocked on a permission prompt. */
  | "permission"
  /** Blocked on a question (`AskUserQuestion`). */
  | "question"
  /** Blocked until the user sees to something (`waiting_for` `blocked`): «Bloqueada» and its reason. */
  | "blocked"
  /** The engine says it waits for the user for something this app does not know: a generic wait. */
  | "waiting"
  /** The turn ended and its answer is not read yet (`awaiting_reply_since`). */
  | "awaiting_reply"
  /** A status or activity this app does not know yet: shown generically. */
  | "unknown";

/** The colour of a state's dot (the Mac's `statusColor`). */
export type StatusColor = "gray" | "green" | "blue" | "purple" | "orange";

export interface SessionStatusView {
  readonly kind: SessionStatusKind;
  /** The text key of the state in words. */
  readonly text: TextKey;
  readonly color: StatusColor;
  /** Why it is blocked, with kind `blocked`: its words are {@link statusText}'s. */
  readonly block?: SessionBlock;
}

const VIEWS: Readonly<Record<SessionStatusKind, Omit<SessionStatusView, "kind">>> = {
  none: { text: "no_session", color: "gray" },
  stopped: { text: "process_state_stopped", color: "gray" },
  starting: { text: "starting_session", color: "blue" },
  ready: { text: "ready", color: "green" },
  working: { text: "processing", color: "blue" },
  working_background: { text: "working_in_background", color: "blue" },
  compacting: { text: "compacting_context", color: "purple" },
  subagents: { text: "subagents_working", color: "blue" },
  background_work: { text: "waiting_for_background_work", color: "blue" },
  permission: { text: "waiting_permission", color: "orange" },
  question: { text: "waiting_answer", color: "orange" },
  blocked: { text: "session_blocked", color: "orange" },
  waiting: { text: "waiting_for_user", color: "orange" },
  awaiting_reply: { text: "awaiting_reply", color: "green" },
  unknown: { text: "process_state_running", color: "gray" },
};

/** The kind of state a wait of the engine shows (see {@link SessionWaitShown}). */
const WAIT_KINDS: Readonly<Record<SessionWaitShown, SessionStatusKind>> = {
  question: "question",
  permission: "permission",
  blocked: "blocked",
  other: "waiting",
};

/** The kind of state of `session` by its engine's state (see {@link EngineSessionState}). */
function engineStatusKind(session: Session, state: EngineSessionState): SessionStatusKind {
  switch (state.kind) {
    case "waiting":
      return WAIT_KINDS[state.wait];
    case "stopped":
      return session.awaitingReplySince !== undefined ? "awaiting_reply" : "stopped";
    case "starting":
      return "starting";
    case "working":
    case "compacting":
      // A turn of the engine's own stays «en segundo plano» while it compacts.
      if (session.turnOrigin === "background") return "working_background";
      return state.kind;
    case "idle":
      if (session.awaitingReplySince !== undefined) return "awaiting_reply";
      return session.activeSubagentIds.length > 0 ? "subagents" : "ready";
    case "waiting_for_background":
      return "background_work";
  }
}

/** The kind of state of `session` (see {@link SessionStatusKind}); `none` without one. */
export function sessionStatusKind(session: Session | undefined): SessionStatusKind {
  if (session === undefined) return "none";
  const state = engineState(session);
  if (state !== null) return engineStatusKind(session, state);
  const status: string = session.status;
  const activity: string = session.activity;
  if (status === "stopped") return session.awaitingReplySince !== undefined ? "awaiting_reply" : "stopped";
  if (status !== "starting" && status !== "running") return "unknown";
  if (session.pendingPermission !== undefined) return isQuestion(session.pendingPermission) ? "question" : "permission";
  if (status === "starting") return "starting";
  switch (activity) {
    case "working":
    case "compacting":
      // A turn of the engine's own stays «en segundo plano» while it compacts.
      if (session.turnOrigin === "background") return "working_background";
      return activity === "working" ? "working" : "compacting";
    case "idle":
      if (session.awaitingReplySince !== undefined) return "awaiting_reply";
      return session.activeSubagentIds.length > 0 ? "subagents" : "ready";
    default:
      return "unknown";
  }
}

/** What `session` is doing, as its row and the status bar say it: the text key and the dot's colour. */
export function sessionStatus(session: Session | undefined): SessionStatusView {
  const kind = sessionStatusKind(session);
  // An unread reply and a background turn change the caption independently of the ring.
  if (session && (kind === "awaiting_reply" || kind === "working_background")) {
    const phase = engineState(session)?.kind ?? (session.status === "stopped" ? "stopped" : session.activity);
    if (phase === "idle" && session.activeSubagentIds.length > 0) return { kind, ...VIEWS[kind], color: VIEWS.subagents.color };
    if (phase === "stopped" || phase === "compacting") return { kind, ...VIEWS[kind], color: phase === "stopped" ? "gray" : "purple" };
  }
  const block = session === undefined ? null : sessionBlock(session);
  return block === null ? { kind, ...VIEWS[kind] } : { kind, ...VIEWS[kind], block };
}

/** The text key of each reason of a block, after «Bloqueada» (the Mac's `SessionBlockShown.text`). */
export const BLOCK_REASON_TEXTS = {
  startup_dialog: "block_reason_startup_dialog",
  agent_dialog: "block_reason_agent_dialog",
  usage_limit: "block_reason_usage_limit",
  credentials: "block_reason_credentials",
  network: "block_reason_network",
  service: "block_reason_service",
  agent_exited: "block_reason_agent_exited",
  message_not_delivered: "block_reason_message_not_delivered",
  auto_mode_denied: "block_reason_auto_mode_denied",
  plan_needs_attention: "block_reason_plan_needs_attention",
} as const satisfies Record<NonNullable<SessionBlock["reason"]>, TextKey>;

/**
 * A block in words, the same in the row, the status bar and «Lo que te espera» (the Mac's `blockedText`):
 * «Bloqueada», its reason when the engine knows one this app knows, and when the agent can be used again.
 */
export function blockText(block: SessionBlock, t: Translate, language: string): string {
  const blocked = block.reason === null ? t("session_blocked") : t("session_blocked_with_reason", t(BLOCK_REASON_TEXTS[block.reason]));
  if (block.retryAt === undefined) return blocked;
  const at = new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(new Date(block.retryAt));
  return t("session_blocked_retry", blocked, at);
}

/** A state in words: its text, or for a block, {@link blockText}. */
export function statusText(status: SessionStatusView, t: Translate, language: string): string {
  return status.block === undefined ? t(status.text) : blockText(status.block, t, language);
}

/** The session is in a turn the engine opened by itself: «Trabajando en segundo plano», and no stop button. */
export function isBackgroundTurn(session: Session): boolean {
  const state = engineState(session);
  if (state !== null) return (state.kind === "working" || state.kind === "compacting") && session.turnOrigin === "background";
  return session.status === "running" && (session.activity === "working" || session.activity === "compacting") && session.turnOrigin === "background";
}

/**
 * Whether `session` just ended a turn of the user since `before`. A process that stops in the middle of a turn did
 * not finish it (`activity` is `idle` unless running), and the end of the engine's own turn is no news for the user.
 * Voice's other-session tone follows it (the engine decides the notifications).
 */
export function turnEnded(before: Session, session: Session): boolean {
  return before.activity === "working" && !isBackgroundTurn(before) && session.activity === "idle" && session.status === "running";
}

/** The title and every session dot follow the same engine override. */
export function sessionTint<T extends StatusColor | undefined>(value: Presentation, color: T): T | "gray" | "red" {
  return value.state === "connected" ? color : value.state === "failed" ? "red" : "gray";
}
