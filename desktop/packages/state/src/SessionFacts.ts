import type { Project, Session, SessionBlockReason } from "@koecode/koewire";
import type { ChatEntry } from "./chat/ChatEntry";
import type { SessionChat } from "./chat/SessionChat";
import type { EngineState } from "./EngineState";
import { isQuestion, isRoutedToKoe } from "./PendingPermissions";

/**
 * What a session is doing, as the list and the chat show it: its engine's `state` and `waiting_for`, with
 * `awaiting_reply_since`; without a `state` this app knows, its `status`, `activity` and `pending_permission`.
 */
export type SessionPhase =
  /** The agent's process is not running. */
  | "stopped"
  /** The agent's process is starting. */
  | "starting"
  /** Running and waiting for a prompt. */
  | "idle"
  /** In a turn: «procesando». */
  | "working"
  /** Compacting its context. */
  | "compacting"
  /**
   * The turn is over and work the agent started in the background (a command, a monitor, a subagent) goes on; the
   * agent wakes up by itself when it ends (`waiting_for_background`).
   */
  | "waiting_for_background"
  /** Blocked on a permission prompt. */
  | "needs_permission"
  /** Blocked on an `AskUserQuestion`. */
  | "has_question"
  /** Blocked until the user sees to something (`waiting_for` `blocked`), see {@link sessionBlock}. */
  | "blocked"
  /** The turn ended and its answer is not read yet (`awaiting_reply_since`). */
  | "awaiting_reply"
  /** A status or activity this app does not know yet. */
  | "unknown";

/**
 * Why a session waits for the user, only from its engine's `state` and
 * `waiting_for`: a question, a permission, a block (with its reason, {@link sessionBlock}), an answer not read yet,
 * or a wait this app does not know (`waiting`, a newer engine's).
 */
export type Attention = "question" | "permission" | "blocked" | "reply" | "waiting";

/** What a session waits for the user for, as its engine says it (`waiting_for`, the Mac's `SessionWaitShown`). */
export type SessionWaitShown =
  /** The agent asks the user a question. */
  | "question"
  /** A tool waits for the user's permission (also a held message of another session, which the agent's CLI asks). */
  | "permission"
  /** The session cannot go on until the user sees to something (`blocked`, with its reason when the engine knows it). */
  | "blocked"
  /** A wait this app does not know (a newer engine's): a generic wait for the user. */
  | "other";

/** The reasons of a block this app knows (`SessionBlockReason`, the Mac's `SessionBlockShown`). */
export const BLOCK_REASONS = [
  "startup_dialog",
  "agent_dialog",
  "usage_limit",
  "credentials",
  "network",
  "service",
  "agent_exited",
  "message_not_delivered",
  "auto_mode_denied",
  "plan_needs_attention",
] as const satisfies readonly SessionBlockReason[];

/** A reason of a block this app knows. */
export type BlockReasonShown = (typeof BLOCK_REASONS)[number];

/** Why a session is blocked, and when its agent can be used again, as its engine says it. */
export interface SessionBlock {
  /** The reason; null when the engine gave none or one this app does not know: then it says only «Bloqueada». */
  readonly reason: BlockReasonShown | null;
  /** When the agent said it can be used again (`retry_at`), if it did. */
  readonly retryAt: number | undefined;
}

/**
 * A session's state as the engine's one classifier gives it (`state`, `waiting_for`), the one reading every place of
 * the app takes a session's state from. Null without a `state`, or for one this app does not know: then each place
 * reads `activity` and `pending_permission`.
 */
export type EngineSessionState =
  | { readonly kind: "stopped" | "starting" | "idle" | "working" | "compacting" | "waiting_for_background" }
  | { readonly kind: "waiting"; readonly wait: SessionWaitShown };

/** What `session` waits for, from its engine's `waiting_for` (see {@link SessionWaitShown}). */
function waitShown(session: Session): SessionWaitShown {
  const kind: string | undefined = session.waitingFor?.kind;
  switch (kind) {
    case "question":
      return "question";
    case "permission":
      return "permission";
    case "blocked":
      return "blocked";
    default:
      return "other";
  }
}

/**
 * Why `session` is blocked (see {@link SessionBlock}), when its engine says it waits on a block; null otherwise.
 * Only from `waiting_for`: never from `activity`, `holding_peer_message` or the folder's trust.
 */
export function sessionBlock(session: Session): SessionBlock | null {
  if (engineWait(session) !== "blocked") return null;
  const wait = session.waitingFor;
  const reason: string | undefined = wait?.kind === "blocked" ? wait.reason : undefined;
  return {
    reason: (BLOCK_REASONS as readonly string[]).includes(reason ?? "") ? (reason as BlockReasonShown) : null,
    retryAt: wait?.kind === "blocked" ? wait.retryAt : undefined,
  };
}

/** The engine's state of `session` (see {@link EngineSessionState}); null when the app reads its activity instead. */
export function engineState(session: Session): EngineSessionState | null {
  const state: string | undefined = session.state;
  switch (state) {
    case "stopped":
    case "starting":
    case "idle":
    case "working":
    case "compacting":
    case "waiting_for_background":
      return { kind: state };
    case "waiting_for_user":
      return { kind: "waiting", wait: waitShown(session) };
    default:
      return null;
  }
}

/** What `session` waits for the user for, when its engine says it waits; null otherwise. */
export function engineWait(session: Session): SessionWaitShown | null {
  const state = engineState(session);
  return state?.kind === "waiting" ? state.wait : null;
}

/**
 * Since when `session` waits for the user, as its engine dates it (`waiting_since`, the same on every device);
 * undefined when it does not wait.
 */
export function waitingSince(session: Session): number | undefined {
  return engineWait(session) !== null ? session.waitingSince : undefined;
}

/** What `session` is doing by its activity, as when it runs. */
function runningPhase(session: Session): SessionPhase {
  switch (session.activity) {
    case "idle":
      return session.awaitingReplySince !== undefined ? "awaiting_reply" : "idle";
    case "working":
      return "working";
    case "compacting":
      return "compacting";
    // Waiting on a prompt whose detail has not arrived yet: still a permission.
    case "waiting_permission":
      return session.pendingPermission !== undefined && isQuestion(session.pendingPermission) ? "has_question" : "needs_permission";
    // What a session waits for in its terminal is its engine's `waiting_for`, not its activity.
    default:
      return "unknown";
  }
}

/** What `session` is doing by its engine's state, or null to read its `status` and `activity`. */
function enginePhase(session: Session): SessionPhase | null {
  const state = engineState(session);
  if (state === null) return null;
  switch (state.kind) {
    case "stopped":
    case "idle":
      return session.awaitingReplySince !== undefined ? "awaiting_reply" : state.kind;
    case "starting":
    case "working":
    case "compacting":
    case "waiting_for_background":
      return state.kind;
    case "waiting":
      switch (state.wait) {
        case "question":
          return "has_question";
        case "permission":
          return "needs_permission";
        case "blocked":
          return "blocked";
        // A wait this app does not know is no phase of its own: the agent's activity says the rest.
        case "other":
          return session.status === "running" ? runningPhase(session) : null;
      }
  }
}

/** What `session` is doing (see {@link SessionPhase}): its engine's state, or else its `status` and `activity`. */
export function phase(session: Session): SessionPhase {
  const fromEngine = enginePhase(session);
  if (fromEngine !== null) return fromEngine;
  switch (session.status) {
    case "stopped":
      return session.awaitingReplySince !== undefined ? "awaiting_reply" : "stopped";
    case "starting":
      return "starting";
    case "running":
      return runningPhase(session);
    default:
      return "unknown";
  }
}

/**
 * Why `session` needs the user (see {@link Attention}), only from its engine's `state` and `waiting_for`, or an
 * unread answer while the agent does not work (a turn started by something else keeps `awaiting_reply_since`, but a
 * working session waits for no one). Without a `state` this app knows, only its pending prompt and unread answer.
 * Null otherwise.
 */
export function attention(session: Session): Attention | null {
  // A question its engine routed to Koe is Koe's until it hands it on: the user is not called for it.
  if (session.pendingPermission !== undefined && isRoutedToKoe(session.pendingPermission)) return null;
  const state = engineState(session);
  if (state !== null) {
    switch (state.kind) {
      case "waiting":
        return WAIT_ATTENTION[state.wait];
      // A running agent whose turn is over, or a stopped one: its answer may not be read yet.
      case "idle":
      case "stopped":
        return session.awaitingReplySince !== undefined ? "reply" : null;
      default:
        return null;
    }
  }
  if (session.pendingPermission !== undefined) return isQuestion(session.pendingPermission) ? "question" : "permission";
  if (session.awaitingReplySince !== undefined && !isProcessing(session)) return "reply";
  return null;
}

/** Why «Lo que te espera» lists a session that waits for `wait`. */
const WAIT_ATTENTION: Readonly<Record<SessionWaitShown, Attention>> = {
  question: "question",
  permission: "permission",
  blocked: "blocked",
  other: "waiting",
};

/** The agent is busy (a turn or a compaction): the «procesando» indicator. */
export function isProcessing(session: Session): boolean {
  const state = engineState(session);
  if (state !== null) return state.kind === "working" || state.kind === "compacting";
  return session.status === "running" && (session.activity === "working" || session.activity === "compacting");
}

const TURN_PHASES: ReadonlySet<SessionPhase> = new Set(["working", "compacting", "needs_permission", "has_question"]);

/**
 * In a turn: working, compacting, or blocked on a permission or a question of the turn. Wider than
 * {@link isProcessing}: the turn goes on while it waits for the user. Voice follows it.
 */
export function isInTurn(session: Session): boolean {
  return TURN_PHASES.has(phase(session));
}

/** The agent's process runs, or starts: a row of «Activas», its dot coloured. */
export function isRunning(session: Session): boolean {
  return session.status === "running" || session.status === "starting";
}

/** The session is Koe, the engine's orchestrator. */
export function isKoe(session: Session): boolean {
  return session.role === "orchestrator";
}

/**
 * Koe looks after the session: the engine gave it Koe's footprint (`koe_footprint` `koe`). Never Koe itself, and not
 * one the user took from Koe (`taken_by_user`) or one without a footprint. Only the engine sets it.
 */
export function hasKoeFootprint(session: Session): boolean {
  return session.koeFootprint === "koe" && !isKoe(session);
}

/** The last thing said in `chat` (a prompt, an answer of the agent or a peer message), if loaded. */
export function lastMessage(chat: SessionChat): ChatEntry | undefined {
  for (let i = chat.entries.length - 1; i >= 0; i--) {
    const entry = chat.entries[i] as ChatEntry;
    if (entry.kind === "user" || entry.kind === "assistant" || entry.kind === "peer") return entry;
  }
  return undefined;
}

/** The text of a message entry ({@link lastMessage}); undefined for entries that are not messages. */
export function messageText(entry: ChatEntry | undefined): string | undefined {
  switch (entry?.kind) {
    case "user":
    case "assistant":
      return entry.text;
    case "peer":
      return entry.peer.text;
    default:
      return undefined;
  }
}

/** A stable sort that puts first the items for which `first` holds. */
function firstThose<T>(items: readonly T[], first: (item: T) => boolean): T[] {
  return [...items.filter(first), ...items.filter((item) => !first(item))];
}

/**
 * The person's own order over an engine's lists, which the engine's order gives way to: the projects' order of a
 * drag that the engine has not confirmed yet (`project.reorder` in flight), and the sessions' order inside each
 * project, which this app keeps (the engine has no call for it).
 */
export interface ManualOrder {
  /** Every project's id in the order just dragged; ignored unless it names exactly the engine's projects. */
  readonly projects?: readonly string[] | undefined;
  /** The saved order of project `projectId`'s sessions (its main one aside), if any. */
  sessions?(projectId: string): readonly string[] | undefined;
}

/**
 * `items` in the person's order `saved`: new sessions keep their engine order ahead of the saved ones.
 * Project orders always name the complete list. Ids of `saved` that are not in `items` (deleted) are skipped.
 */
export function inManualOrder<T>(items: readonly T[], saved: readonly string[] | undefined, idOf: (item: T) => string): T[] {
  if (saved === undefined || saved.length === 0) return [...items];
  const place = new Map(saved.map((id, index) => [id, index]));
  const known = items.filter((item) => place.has(idOf(item))).sort((a, b) => place.get(idOf(a))! - place.get(idOf(b))!);
  return [...items.filter((item) => !place.has(idOf(item))), ...known];
}

/**
 * `ids` after dragging `item` onto `target` (a drop on a row of the same list): it takes `target`'s place, so it
 * lands after it when it came from above and before it when it came from below, and every place can be reached.
 * The same list when either is not in it or they are the same.
 */
export function movedOnto(ids: readonly string[], item: string, target: string): string[] {
  const from = ids.indexOf(item);
  const to = ids.indexOf(target);
  if (from < 0 || to < 0 || from === to) return [...ids];
  const rest = ids.filter((id) => id !== item);
  rest.splice(to, 0, item);
  return rest;
}

/** Whether `order` names exactly the ids of `projects`, each once. */
function namesExactly(order: readonly string[], projects: readonly Project[]): boolean {
  if (order.length !== projects.length || new Set(order).size !== order.length) return false;
  return projects.every((project) => order.includes(project.id));
}

/**
 * An engine's projects in its order: by `sort_order` when every project has one (a
 * `project.upsert` does not move a project in the state's map), otherwise as listed.
 */
export function projectsInOrder(state: EngineState, user?: ManualOrder): Project[] {
  const listed = [...state.projects.values()];
  const engine = listed.every((project) => project.sortOrder !== undefined)
    ? [...listed].sort((a, b) => a.sortOrder! - b.sortOrder!)
    : listed;
  const pending = user?.projects;
  return pending !== undefined && namesExactly(pending, engine) ? inManualOrder(engine, pending, (project) => project.id) : engine;
}

/** The sidebar's two general lists: every project with its sessions, or only what runs («Activas»). */
export type GeneralList = "projects" | "active";

/** A project with its sessions, its main one first. */
export interface ProjectSessions {
  readonly project: Project;
  readonly sessions: readonly Session[];
}

/**
 * What one engine's group shows in one of the sidebar's general lists ({@link SessionOrder.listed}): the one source for
 * the rows the group draws and for whether it lists nothing (the Mac's `SessionList` conditions for its empty text).
 */
export interface ListedGroup {
  /**
   * The projects, each with all its sessions: in the projects list every one, also without sessions; in «Activas»
   * those with a running session.
   */
  readonly projects: readonly ProjectSessions[];
  /** The sessions outside any project: all of them, or in «Activas» the running ones. */
  readonly loose: readonly Session[];
  /** No project or loose session. Koe is in none: its band is apart. */
  readonly isEmpty: boolean;
}

/**
 * An engine's sessions in the list's order (the iPhone's and Android's): each project's in the engine's
 * project order, its main session first; then the ones outside any project (or of a project not known
 * yet); Koe apart. With `user`, the person's order: a dragged projects' order not confirmed yet, and each
 * project's saved sessions' order after its main session.
 */
export class SessionOrder {
  readonly projects: readonly ProjectSessions[];
  readonly loose: readonly Session[];
  readonly koe: Session | undefined;

  private constructor(projects: SessionOrder["projects"], loose: readonly Session[], koe: Session | undefined) {
    this.projects = projects;
    this.loose = loose;
    this.koe = koe;
  }

  /** Every session, as the list shows them: the projects', the loose ones, then Koe. */
  get all(): Session[] {
    return [...this.projects.flatMap((group) => group.sessions), ...this.loose, ...(this.koe === undefined ? [] : [this.koe])];
  }

  /** The sessions of project `projectId`, its main one first. */
  project(projectId: string): readonly Session[] {
    return this.projects.find((group) => group.project.id === projectId)?.sessions ?? [];
  }

  /**
   * What the group of this order shows in list `list` (see {@link ListedGroup}).
   */
  listed(list: GeneralList): ListedGroup {
    const active = list === "active";
    const projects = active ? this.projects.filter((group) => group.sessions.some(isRunning)) : this.projects;
    const loose = active ? this.loose.filter(isRunning) : this.loose;
    return { projects, loose, isEmpty: projects.length === 0 && loose.length === 0 };
  }

  static of(state: EngineState, user?: ManualOrder): SessionOrder {
    const sessions = [...state.sessions.values()].sort((a, b) => a.sortOrder - b.sortOrder);
    const others = sessions.filter((session) => !isKoe(session));
    const known = (session: Session): string | undefined =>
      session.projectId !== undefined && state.projects.has(session.projectId) ? session.projectId : undefined;
    return new SessionOrder(
      projectsInOrder(state, user).map((project) => ({
        project,
        sessions: firstThose(
          inManualOrder(
            others.filter((session) => known(session) === project.id),
            user?.sessions?.(project.id),
            (session) => session.id,
          ),
          (session) => session.id === project.mainSessionId,
        ),
      })),
      // Those of a project not known yet first, as the iPhone orders them.
      firstThose(
        others.filter((session) => known(session) === undefined),
        (session) => session.projectId !== undefined,
      ),
      sessions.find(isKoe),
    );
  }
}
