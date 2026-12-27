/*
 * The menu of a session's row: the Mac's items in its order,
 * the question before deleting (and before closing a session that works), and a refusal said in the app's language.
 * «Duplicar» opens «Nueva sesión» with the session's project and folder. The list only changes with what the engine
 * says: nothing is taken out or marked before it confirms.
 */
import { type ContextMenuEntry, IconButton, Menu, type TextKey, contextMenuItems, useApp, useCanCall, useEngine, useSession } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import { type Ref, type RefObject, useCallback, useImperativeHandle, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { noticesOf } from "../notices/Notices";
import { ConfirmDialog } from "./ConfirmDialog";
import { sessionAgentId } from "../sessionAgent";
import { duplicatePreset, newSessionForm } from "./newSession";
import { ACTION_ICONS, ACTION_TEXTS, AFTER_SEPARATOR, type SessionAction, asksFirst, isEnabled, runAction, sessionActions } from "./sessionActions";
import "./manage.css";

/**
 * Running an action of `ref`'s session: `ask` holds the action waiting for its question, `pending` the one on its
 * way (its item is disabled meanwhile); a refusal goes to the window's notices.
 */
export function useSessionAction(ref: SessionRef) {
  const app = useApp();
  const problemText = useActionProblemText();
  const [pending, setPending] = useState<SessionAction | null>(null);
  const run = useCallback(
    async (action: Exclude<SessionAction, "duplicate">, projectId?: string) => {
      setPending(action);
      try {
        const result = await runAction(app.dispatcher, ref, action, projectId);
        const problem = problemText(result);
        if (problem !== null) noticesOf(app.client).show(problem, "error");
      } finally {
        setPending(null);
      }
    },
    [app, ref, problemText],
  );
  return { pending, run };
}

/** What the row asks its menu for: the entries of its context menu, computed when it opens. */
export interface SessionMenuHandle {
  entries(): ContextMenuEntry[];
}

/**
 * The «…» button of `sessionRef`'s row and its menu; also opened with the row's context menu (`open`). Nothing is
 * painted while no action applies. Without `trigger` there is no «…» button (the sidebar's rows, as the Mac's): the
 * menu opens only through `open`, under `anchor` (the session's part of the header's title) or else at the menu's own
 * frame. The header's title writes the actions' `shortcuts` and opens it as an island's menu (`island`: centred
 * under its part, as the system's popover or flyout).
 */
export function SessionMenu({
  sessionRef,
  open,
  onOpenChange,
  handle,
  trigger = true,
  size = "sm",
  anchor,
  shortcuts,
  island = false,
  leading = [],
}: {
  sessionRef: SessionRef;
  open: boolean;
  onOpenChange(open: boolean): void;
  handle?: Ref<SessionMenuHandle>;
  trigger?: boolean;
  /** The «…» button's size: small in a row, the header's own size beside its other buttons. */
  size?: "sm" | "md";
  /** Where the menu opens without its «…» button; its own frame unless said. */
  anchor?: RefObject<HTMLElement | null> | undefined;
  /** The actions' keyboard shortcuts, written for the system, shown at their items' end. */
  shortcuts?: Partial<Record<SessionAction, string>> | undefined;
  /** Opened from an island of the window's title bar: centred under it, with the system's popover look. */
  island?: boolean | undefined;
  leading?: readonly ContextMenuEntry[];
}) {
  const t = useText();
  const app = useApp();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const canCall = useCanCall();
  const { pending, run } = useSessionAction(sessionRef);
  const [asking, setAsking] = useState<SessionAction | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const frame = useRef<HTMLDivElement>(null);
  const close = useCallback(() => onOpenChange(false), [onOpenChange]);

  const cancelAsking = useCallback(() => setAsking(null), []);
  const project = session === undefined || engine === undefined || session.projectId === undefined ? undefined : engine.state.projects.get(session.projectId);
  if (!engine?.isConnected && asking !== null) setAsking(null);
  // The island keeps its local commands. Engine commands remain visible but disabled there.
  const actions =
    session !== undefined && engine !== undefined && (engine.isConnected || island)
      ? sessionActions(session, project, (method) => canCall(sessionRef.engineId, method))
      : [];
  const choose = (action: SessionAction) => {
    onOpenChange(false);
    if (session === undefined) return;
    if (action === "duplicate") newSessionForm(app.client).show(duplicatePreset(sessionRef.engineId, session, project, t("session_copy_name", session.name), sessionAgentId(session)));
    else if (asksFirst(action, session)) setAsking(action);
    else void run(action, project?.id);
  };
  const entries = () => {
    const commands = sessionActionEntries(t, actions, !engine?.isConnected || pending !== null, choose, (action) => session === undefined || isEnabled(action, session), shortcuts);
    return leading.length && commands.length ? [...leading, { kind: "separator" } as const, ...commands] : [...leading, ...commands];
  };
  useImperativeHandle(handle, () => ({ entries }));
  if (session === undefined || engine === undefined || (actions.length === 0 && leading.length === 0)) return null;

  return (
    <div className="koe-session-menu" data-ref={refKey(sessionRef)} ref={frame}>
      {trigger && (
        <IconButton
          ref={button}
          icon="ellipsis"
          size={size}
          className="koe-session-menu-button"
          data-action="session-menu"
          label={t("session_actions")}
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={() => onOpenChange(!open)}
        />
      )}
      <Menu
        open={open}
        onClose={close}
        anchor={trigger ? button : (anchor ?? frame)}
        label={t("session_actions")}
        className={island ? "koe-session-actions koe-island-menu" : "koe-session-actions"}
        align={island ? "center" : "start"}
        arrow={island && app.windowChrome.os !== "windows"}
        data-ref={refKey(sessionRef)}
      >
        {contextMenuItems(entries())}
      </Menu>
      {asking === "delete" && (
        <ConfirmDialog
          title={t("delete_session")}
          message={t("delete_session_confirm_named", session.name)}
          confirm={t("delete")}
          destructive
          onCancel={cancelAsking}
          onConfirm={() => {
            setAsking(null);
            void run("delete");
          }}
        />
      )}
      {asking === "close" && (
        <ConfirmDialog
          title={t("close_session")}
          message={t("close_session_processing_confirm")}
          confirm={t("close_session")}
          destructive
          onCancel={cancelAsking}
          onConfirm={() => {
            setAsking(null);
            void run("close");
          }}
        />
      )}
    </div>
  );
}


/**
 * The entries of a session's actions, «Limpiar contexto» and delete apart after a separator as on the Mac
 * (MacSessionContextMenu.swift): the same for the web menu (`contextMenuItems`) and the row's native context
 * menu. `enabled` says which shown actions can run now (`isEnabled`).
 */
export function sessionActionEntries(
  t: (key: TextKey) => string,
  actions: readonly SessionAction[],
  disabled: boolean,
  onChoose: (action: SessionAction) => void,
  enabled: (action: SessionAction) => boolean = () => true,
  shortcuts: Partial<Record<SessionAction, string>> = {},
): ContextMenuEntry[] {
  const entry = (action: SessionAction): ContextMenuEntry => ({
    kind: "item",
    id: action,
    text: t(ACTION_TEXTS[action]),
    icon: ACTION_ICONS[action],
    enabled: !disabled && enabled(action),
    destructive: action === "delete",
    data: { "data-action": action },
    shortcut: shortcuts[action],
    run: () => onChoose(action),
  });
  const before = actions.filter((action) => !AFTER_SEPARATOR.has(action)).map(entry);
  const after = actions.filter((action) => AFTER_SEPARATOR.has(action)).map(entry);
  return before.length > 0 && after.length > 0 ? [...before, { kind: "separator" }, ...after] : [...before, ...after];
}
