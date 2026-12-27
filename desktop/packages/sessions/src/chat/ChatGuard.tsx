/*
 * A chat whose session goes while it is open (deleted, here or elsewhere; or its engine taken out of the
 * registry) closes with a notice: no chat stays on screen without its session.
 */
import { type ClientState, type SessionRef, refKey } from "@koe/state";
import { type SlotContribution, slot, useApp, useClientState, useNavigation } from "@koe/shell";
import { useText } from "@koe/texts";
import { useEffect, useRef } from "react";
import { NoticeStack, noticesOf } from "../notices/Notices";

/** Why the selected session is no longer there, or null while it is (or never was: a selection not loaded yet). */
export function goneReason(before: ClientState, after: ClientState, ref: SessionRef): "session" | "engine" | null {
  if (before.session(ref) === undefined || after.session(ref) !== undefined) return null;
  return after.engine(ref.engineId) === undefined ? "engine" : "session";
}

/**
 * Watches the selected session: when it was in the state and leaves it, the selection is cleared and a notice
 * says why, with the session's name. A selection that names a session not loaded yet (the app just started, its
 * engine still connecting) is left as it is. With Settings open, Settings stays: only what is under it changes.
 */
export function ChatGuard() {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const { selected } = useNavigation();
  const notices = noticesOf(app.client);
  const seen = useRef<{ key: string; state: ClientState; name: string | undefined } | null>(null);

  useEffect(() => {
    if (selected === null) {
      seen.current = null;
      return;
    }
    const key = refKey(selected);
    const before = seen.current;
    const name = state.session(selected)?.name ?? (before?.key === key ? before.name : undefined);
    seen.current = { key, state, name };
    if (before === null || before.key !== key) return;
    const reason = goneReason(before.state, state, selected);
    if (reason === null || name === undefined) return;
    notices.show(t(reason === "engine" ? "chat_engine_gone" : "chat_session_gone", name), "warning");
    app.navigation.dropSelected();
  }, [app, notices, selected, state, t]);

  return null;
}

/** The guard goes with the window, so it also watches from Settings and with the sidebar collapsed. */
export const chatGuardSlot: SlotContribution = slot("window.watchers", { id: "chat-guard", order: 0, render: () => <ChatGuard /> });

/** The window's notices, in the sidebar's top slot, first of what goes there. */
export const noticesSlot: SlotContribution = slot("sidebar.top", { id: "notices", order: 0, render: () => <WindowNotices /> });

function WindowNotices() {
  return <NoticeStack notices={noticesOf(useApp().client)} />;
}
