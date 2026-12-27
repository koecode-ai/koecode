/*
 * What the window's centre shows with no session open, as the Mac's `NoSessionPlaceholder`: the empty home says
 * there is nothing yet, so it waits until the engines said so. While an engine still connects for its first list, a
 * neutral state; with sessions, «choose a session».
 */
import { type ClientState, isKoe } from "@koe/state";

export type NoSessionPlaceholder = "loading" | "pick_session" | "home";

export function noSessionPlaceholder(state: ClientState): NoSessionPlaceholder {
  const loaded = state.engines.filter((engine) => engine.state.sessionsLoaded);
  if (loaded.some((engine) => [...engine.state.sessions.values()].some((session) => !isKoe(session)))) return "pick_session";
  // An engine that is still connecting may yet bring sessions: nothing is said until it answers.
  const connecting = state.engines.some((engine) => !engine.state.sessionsLoaded && (engine.status === "connecting" || engine.status === "reconnecting"));
  return loaded.length > 0 && !connecting ? "home" : "loading";
}
