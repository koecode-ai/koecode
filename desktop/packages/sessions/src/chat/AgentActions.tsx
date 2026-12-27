/*
 * The session header's islands (the Mac's toolbar, apple/macOS/Views/SessionTitleBar.swift): the title, in two parts
 * that open the project's and the session's actions, and after it how the agent is seen and clear context.
 *
 * - The agent's own buttons of the island's capsule, while its panel has the focus: the view and clear context, a thin
 *   line between them, as Xcode's pairs of buttons. The view button shows where it goes, not where you are: the
 *   terminal's prompt from the chat, the chat's bubble from the terminal (disabled on a session whose agent has no
 *   terminal, saying why). Clear context is disabled while the session cannot take a message (the Mac's `canSpeak`).
 *
 * The Window menu's «Close session» goes the same way as the title's (`SessionCloser`), whatever the focused tab.
 */
import {
  type ContextMenuEntry,
  IconButton,
  type IslandTabAction,
  SessionTitleSession,
  type SlotContribution,
  Icon,
  shortcutLabel,
  slot,
  useApp,
  useCanCall,
  useEngine,
  useSession,
  useStateValue,
  windowShortcut,
} from "@koe/shell";
import { type SessionRef, SessionOrder, refKey } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { useText } from "@koe/texts";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { SessionAvatar } from "./SessionAvatar";
import { ConfirmDialog } from "../manage/ConfirmDialog";
import { SessionMenu, useSessionAction } from "../manage/SessionMenu";
import { ProjectMenu } from "../manage/ProjectMenu";
import { projectSessions } from "../manage/ProjectSessions";
import { newSessionForm } from "../manage/newSession";
import { ACTION_METHODS, applies, asksFirst, isEnabled } from "../manage/sessionActions";
import { useAgentTerminal } from "./AgentTab";

/** How the agent of a session is seen: its chat or its terminal. */
export type SessionViewChoice = "chat" | "terminal";

/**
 * Closing `sessionRef` as its menu does: whether it can be done now (its engine connected, nothing pending, the action
 * applies and the engine takes it), what does it (asking first while the agent works) and the confirmation to paint.
 */
export function useCloseSession(sessionRef: SessionRef): { canClose: boolean; close(): void; confirmation: ReactNode } {
  const t = useText();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const canCall = useCanCall();
  const { pending, run } = useSessionAction(sessionRef);
  const [asking, setAsking] = useState(false);
  const cancelAsking = useCallback(() => setAsking(false), []);
  const project = session?.projectId === undefined ? undefined : engine?.state.projects.get(session.projectId);
  const canClose =
    session !== undefined &&
    engine?.isConnected === true &&
    pending === null &&
    applies("close", session, project) &&
    isEnabled("close", session) &&
    canCall(sessionRef.engineId, ACTION_METHODS.close);
  const close = () => {
    if (!canClose) return;
    if (asksFirst("close", session)) setAsking(true);
    else void run("close");
  };
  const confirmation = asking ? (
    <ConfirmDialog
      title={t("close_session")}
      message={t("close_session_processing_confirm")}
      confirm={t("close_session")}
      destructive
      onCancel={cancelAsking}
      onConfirm={() => {
        setAsking(false);
        void run("close");
      }}
    />
  ) : null;
  return { canClose, close, confirmation };
}

/**
 * The header's title, one island of two parts pressed apart, as Xcode's scheme and destination: the project (its badge
 * and name), which opens the project's actions under it, and the session (its name, ▾), which opens the session's. The
 * part whose menu is open is marked (`aria-expanded`). Koe, and a session outside any project, have the session's part
 * alone. Only actions: the sidebar is where to go to another project or session.
 *
 * - The project's menu: «Nueva sesión» in it, then its row's own (rename, colour, icon, open folder, delete).
 * - The session's menu: its row's actions («Llévala tú, Koe» or «La llevo yo», «Duplicar sesión», «Cerrar sesión» with
 *   the Window menu's shortcut, «Limpiar contexto» after a separator…), each asking first where the row's does.
 */
export function SessionTitleMenu({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const t = useText();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const canCall = useCanCall();
  const [open, setOpen] = useState<"avatar" | "project" | "session" | null>(null);
  const projectPart = useRef<HTMLButtonElement | null>(null);
  const sessionPart = useRef<HTMLButtonElement | null>(null);
  const setPart = useCallback((part: "avatar" | "project" | "session") => (shown: boolean) =>
    setOpen(current => shown ? part : current === part ? null : current), []);
  if (session === undefined || engine === undefined) return null;

  const project = session.projectId === undefined ? undefined : engine?.state.projects.get(session.projectId);
  const sessions = engine === undefined || project === undefined ? [] : projectSessions(SessionOrder.of(engine.state), project);
  const canCreate = engine?.isConnected === true && canCall(sessionRef.engineId, RpcMethods.SessionCreate.name);
  // A title menu must have a reachable action even when every engine command is unavailable.
  const details: ContextMenuEntry[] = engine.isConnected ? [] : [{
    kind: "item",
    id: "engine-details",
    text: t("engine_details"),
    data: { "data-action": "engine-details" },
    run: () => app.navigation.openEnginePage(sessionRef.engineId),
  }];
  const newSession: ContextMenuEntry[] =
    project === undefined || !canCreate
      ? []
      : [
          {
            kind: "item",
            id: "new-session",
            text: t("new_session"),
            icon: "plus",
            data: { "data-action": "new-session" },
            run: () => newSessionForm(app.client).show({ engineId: sessionRef.engineId, projectId: project.id }),
          },
        ];
  const os = app.windowChrome.os;
  const close = shortcutLabel(windowShortcut("close_session", os).shortcut, os, t("key_shift"));

  return (
    <span className="koe-session-title-menu" data-island="title" data-ref={refKey(sessionRef)}>
      <SessionAvatar open={open === "avatar"} setOpen={setPart("avatar")} engine={engine} session={session} project={project} menu={sessionPart} />
      {project !== undefined && (
        <>
          <button
            ref={projectPart}
            type="button"
            className="koe-session-title-part"
            data-part="project"
            data-action="session-project"
            title={t("project_actions")}
            aria-haspopup="menu"
            aria-expanded={open === "project"}
            onClick={() => setOpen(open === "project" ? null : "project")}
          >
            <span className="koe-session-title-project">{project.name}</span>
          </button>
          <Icon name="chevron.right" size={10} className="koe-session-title-separator" />
          <ProjectMenu
            engineId={sessionRef.engineId}
            project={project}
            sessions={sessions}
            open={open === "project"}
            onOpenChange={setPart("project")}
            row={projectPart}
            anchor={projectPart}
            leading={engine.isConnected ? newSession : details}
            island
          />
        </>
      )}
      <button
        ref={sessionPart}
        type="button"
        className="koe-session-title-part"
        data-part="session"
        data-action="session-title"
        title={t("session_actions")}
        aria-haspopup="menu"
        aria-expanded={open === "session"}
        onClick={() => setOpen(open === "session" ? null : "session")}
      >
        <SessionTitleSession session={session} />
        <Icon name="chevron.down" size={10} className="koe-session-title-chevron" />
      </button>
      <SessionMenu sessionRef={sessionRef} leading={details} open={open === "session"} onOpenChange={setPart("session")} trigger={false} anchor={sessionPart} shortcuts={{ close }} island />
    </span>
  );
}

/** Where the view button goes, the icon it shows: the other view than the one the agent shows (the Mac's
 * `SessionViewToggle`); the terminal only if the agent has one. */
export function viewDestination(shown: SessionViewChoice): SessionViewChoice {
  return shown === "chat" ? "terminal" : "chat";
}

/**
 * The agent's own buttons in the island's capsule, while the agent's panel has the focus (`panelIsland`): the view
 * button and clear context, a thin line between them, each drawn only when `actions` names it. A session that is not
 * an agent's (Koe's) has neither.
 */
export function SessionViewActions({ sessionRef, actions }: { sessionRef: SessionRef; actions: readonly IslandTabAction[] }) {
  const t = useText();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const canCall = useCanCall();
  const { choose, hasTerminal, showsTerminal, chatOnly } = useAgentTerminal(sessionRef);
  const { pending, run } = useSessionAction(sessionRef);
  const hasView = actions.includes("view");
  const hasClear = actions.includes("clear");
  if (session === undefined || session.kind !== "agent" || (!hasView && !hasClear)) return null;

  const project = session.projectId === undefined ? undefined : engine?.state.projects.get(session.projectId);
  const canClear =
    engine?.isConnected === true && pending === null && applies("clear", session, project) && isEnabled("clear", session) && canCall(sessionRef.engineId, ACTION_METHODS.clear);
  const shown: SessionViewChoice = showsTerminal ? "terminal" : "chat";
  const destination = viewDestination(shown);
  const blocked = destination === "terminal" && !hasTerminal;
  // An agent without a terminal of its own lives in its chat: the button says so where it is disabled.
  const viewLabel = destination === "chat" ? t("view_chat") : blocked && chatOnly ? t("chat_only_help") : t("view_terminal");

  return (
    <>
      {hasView && (
        <IconButton
          icon={destination === "chat" ? "bubble.left" : "koe.prompt"}
          label={viewLabel}
          data-action="toggle-view"
          data-view={destination}
          data-chat-only={blocked && chatOnly ? "" : undefined}
          disabled={blocked || engine?.isConnected !== true}
          onClick={() => choose(destination === "terminal")}
        />
      )}
      {hasView && hasClear && <span className="koe-session-pair-separator" aria-hidden="true" />}
      {hasClear && <IconButton icon="arrow.counterclockwise" label={t("clear_context")} data-action="clear-context" disabled={!canClear} onClick={() => void run("clear")} />}
    </>
  );
}

/**
 * Answers the Window menu's «Close session» for the session shown: the same as its title's menu, confirmation
 * included; nothing while it cannot be closed (its engine disconnected, as the item is disabled).
 */
export function SessionCloser({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const request = useStateValue(app.windowActions.closeRequests);
  const closing = useCloseSession(sessionRef);
  const { close } = closing;
  const mine = request !== null && request.ref.engineId === sessionRef.engineId && request.ref.sessionId === sessionRef.sessionId ? request.seq : null;
  useEffect(() => {
    if (mine === null) return;
    app.windowActions.closeHandled(mine);
    close();
    // Only a new request runs it; `close` changes with every render.
  }, [app, mine]);
  return closing.confirmation;
}

/** The contribution to the header's slot `session.title`. */
export const sessionTitleSlot: SlotContribution = slot("session.title", { id: "session-title", order: 0, render: ({ ref }) => <SessionTitleMenu key={refKey(ref)} sessionRef={ref} /> });

/** The contribution to the island's slot `session.islandActions`: the agent's view and clear context. */
export const viewActionsSlot: SlotContribution = slot("session.islandActions", {
  id: "view-actions",
  order: 0,
  render: ({ ref, actions }) => <SessionViewActions sessionRef={ref} actions={actions} />,
});

/** The contribution to `session.closer`: the Window menu's «Close session». */
export const sessionCloserSlot: SlotContribution = slot("session.closer", { id: "session-closer", order: 0, render: ({ ref }) => <SessionCloser sessionRef={ref} /> });
