/*
 * The actions of a session's row: give it to Koe («Llévala tú, Koe») or take it from Koe («La llevo yo»), take out
 * of «Lo que te espera», make it its project's main one, duplicate, start or close, clear the context and delete, in the Mac's order
 * (apple/macOS/Views/Rows/MacSessionContextMenu.swift). Only what makes sense in the session's state and what
 * `canCall` lets this connection call on its engine is offered.
 */
import type { IconName, TextKey } from "@koe/shell";
import { type ActionResult, type ClientDispatcher, type SessionRef, hasKoeFootprint, isInTurn, isKoe, isProcessing, isRunning } from "@koe/state";
import { type Project, RpcMethods, type Session } from "@koecode/koewire";

export type SessionAction = "koe-give" | "koe-take" | "dismiss" | "make-main" | "duplicate" | "start" | "close" | "clear" | "delete";

/**
 * The actions in the menu's order: «Llévala tú, Koe» or «La llevo yo» first, then the Mac's: «Hecho», «Convertir en principal», «Duplicar», start or close; then,
 * after a separator ({@link AFTER_SEPARATOR}), «Limpiar contexto» and «Eliminar».
 */
export const SESSION_ACTIONS: readonly SessionAction[] = ["koe-give", "koe-take", "dismiss", "make-main", "duplicate", "start", "close", "clear", "delete"];

/** The actions the menu sets apart after a separator (the Mac's `Divider()` before «Limpiar contexto»). */
export const AFTER_SEPARATOR: ReadonlySet<SessionAction> = new Set(["clear", "delete"]);

/** The method each action calls. */
export const ACTION_METHODS: Readonly<Record<SessionAction, string>> = {
  "koe-give": RpcMethods.SessionSetKoeFootprint.name,
  "koe-take": RpcMethods.SessionSetKoeFootprint.name,
  "make-main": RpcMethods.ProjectUpdate.name,
  duplicate: RpcMethods.SessionCreate.name,
  start: RpcMethods.SessionStart.name,
  close: RpcMethods.SessionClose.name,
  clear: RpcMethods.SessionClear.name,
  dismiss: RpcMethods.SessionDismiss.name,
  delete: RpcMethods.SessionDelete.name,
};

/** The text of each action in the menu. */
export const ACTION_TEXTS: Readonly<Record<SessionAction, TextKey>> = {
  "koe-give": "koe_footprint_give",
  "koe-take": "koe_footprint_take",
  "make-main": "make_main_session",
  duplicate: "duplicate_session",
  start: "session_start",
  close: "close_session",
  clear: "clear_context",
  dismiss: "session_dismiss",
  delete: "delete_session",
};

/** The symbol of each action in the menu (apple/macOS/Views/Rows/MacSessionContextMenu.swift). */
export const ACTION_ICONS: Readonly<Record<SessionAction, IconName>> = {
  "koe-give": "pawprint",
  "koe-take": "hand.raised",
  "make-main": "star",
  duplicate: "doc.on.doc",
  start: "play.fill",
  close: "xmark.circle",
  clear: "arrow.counterclockwise",
  dismiss: "checkmark.circle",
  delete: "trash",
};

/** Whether `session` is its project's main session (`main_session_id`, or the project's orchestrator). */
export function isMainSession(session: Session, project: Project | undefined): boolean {
  if (project === undefined) return false;
  return project.mainSessionId !== undefined ? project.mainSessionId === session.id : session.isOrchestrator;
}

/** A folder without its trailing separators, to compare two spellings of the same one. */
function bareFolder(path: string): string {
  return path.replace(/[\\/]+$/, "");
}

/**
 * Whether `session` may take over as its project's main one (the Mac's `canBecomeMain`): it is in `project`, it is
 * not its main one, and its folder is the project's root.
 */
export function canBecomeMain(session: Session, project: Project | undefined): boolean {
  if (project === undefined || session.projectId !== project.id || isMainSession(session, project)) return false;
  const root = project.rootDirectory;
  return root !== undefined && session.fullPath !== "" && bareFolder(session.fullPath) === bareFolder(root);
}

/** Whether `action` makes sense in `session`'s state, whatever its engine allows. */
export function applies(action: SessionAction, session: Session, project: Project | undefined): boolean {
  switch (action) {
    case "koe-give":
      // A running session other than Koe, that Koe does not look after (no footprint, or taken by the user).
      return isRunning(session) && !isKoe(session) && !hasKoeFootprint(session);
    case "koe-take":
      return isRunning(session) && hasKoeFootprint(session);
    case "make-main":
      return canBecomeMain(session, project);
    case "duplicate":
      // Koe lives outside projects and is unique.
      return !session.isOrchestrator;
    case "start":
      return session.status === "stopped";
    case "close":
      return isRunning(session);
    case "clear":
      // Shown for an agent, enabled only while it can take a prompt ({@link isEnabled}).
      return session.kind === "agent";
    case "dismiss":
      return session.awaitingReplySince !== undefined;
    case "delete":
      // Koe is never deleted: every engine has its own. A project's main session is not deleted from its row (the
      // Mac's): it goes with its project.
      return !isKoe(session) && !isMainSession(session, project);
  }
}

/** Whether an action shown is enabled: «Limpiar contexto» only while the agent can take a prompt (the Mac's `canSpeak`). */
export function isEnabled(action: SessionAction, session: Session): boolean {
  if (action === "clear") return session.status === "running" && !isProcessing(session);
  return true;
}

/**
 * The actions `session`'s row offers: those that apply and that `canCall` lets this connection call. The footprint's actions only ask the engine: the app never changes a footprint itself,
 * it shows the one the engine publishes.
 */
export function sessionActions(session: Session, project: Project | undefined, canCall: (method: string) => boolean): SessionAction[] {
  return SESSION_ACTIONS.filter((action) => applies(action, session, project) && canCall(ACTION_METHODS[action]));
}

/** Whether `action` asks first: delete always; close while the agent works (in a turn, or with subagents). */
export function asksFirst(action: SessionAction, session: Session): boolean {
  if (action === "delete") return true;
  if (action === "close") return isInTurn(session) || session.activeSubagentIds.length > 0;
  return false;
}

/** Runs `action` on `ref`'s session, on its engine. «Duplicar» opens a form, so it is not run here. */
export async function runAction(dispatcher: ClientDispatcher, ref: SessionRef, action: Exclude<SessionAction, "duplicate">, projectId?: string): Promise<ActionResult<void>> {
  switch (action) {
    case "koe-give":
    case "koe-take": {
      const result = await dispatcher.request(ref.engineId, RpcMethods.SessionSetKoeFootprint, { sessionId: ref.sessionId, koe: action === "koe-give" });
      return result.kind === "done" ? { kind: "done", value: undefined } : result;
    }
    case "make-main": {
      if (projectId === undefined) return { kind: "done", value: undefined };
      const result = await dispatcher.request(ref.engineId, RpcMethods.ProjectUpdate, { projectId, mainSessionId: ref.sessionId });
      return result.kind === "done" ? { kind: "done", value: undefined } : result;
    }
    case "start":
      return dispatcher.start(ref);
    case "close":
      return dispatcher.close(ref);
    case "clear":
      return dispatcher.clear(ref);
    case "dismiss":
      return dispatcher.dismiss(ref);
    case "delete":
      return dispatcher.delete(ref);
  }
}
