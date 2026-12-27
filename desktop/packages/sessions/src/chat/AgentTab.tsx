/*
 * The Agent tab: a session's agent terminal, or its chat. Which one is the engine's (`engine/docs/protocol.md`,
 * «Terminals: open on one device»), by the rule of every client, in two sentences:
 *
 * 1. A session's terminal is the last device's that asked for it, or nobody's: a device asks for it when its user
 *    presses Terminal, and when its user opens the session there and the view it shows it in (the one its user last
 *    chose there, otherwise the device's own: the terminal on a computer) is the terminal; it stops being its when its
 *    user presses Chat or another device asks for it.
 * 2. Each device shows the terminal of the sessions whose terminal is its own, and the chat of the others.
 *
 * The rule itself is `EngineState.showsAgentTerminal`; the app keeps no switch nor memory of its own of it. When the
 * user changes the session on screen, `session.open_view` says this device's own view (terminal by default), and the engine decides whether the session is shown in its terminal here, which makes it this device's;
 * until it answers the tab draws neither view (`EngineState.isDecidingAgentView`). The header's Chat and Terminal are
 * the user's gestures (`ClientDispatcher.chooseAgentTerminal`), shown at once until the engine says the same: Terminal
 * opens the terminal taking it (its subscription with `drive`), Chat lets it go (`terminal.release`). A session switch,
 * a reconnection or the app started again change nothing, and the same state of the engine always shows the same.
 *
 * The terminal is the project package's, contributed to the slot `session.agentTerminal`; without a contribution, on a session whose
 * agent has no terminal of its own (it does not announce `agent_terminal`, `hasAgentTerminal`), the header's Terminal is disabled (AgentActions.tsx) and the tab is the chat;
 * for an agent without a terminal of its own it says why. One whose agent turns out to have none (`unavailable`) is chat only from then on. Showing the chat
 * never starts the session; the terminal decides what it needs to open.
 */
import { type AppContext, Slot, Spinner, useApp, useCanCall, useEngine, useSession } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { useCallback, useLayoutEffect } from "react";
import { openingView } from "../openingView";
import { noticesOf } from "../notices/Notices";
import { needsSignIn } from "../chatModel";
import { hasAgentTerminal } from "../sessionAgent";
import { HeldSessions, perDispatcher, shownAgentTerminals, useHeld } from "./barState";
import { ChatView } from "./ChatView";

/** The sessions whose agent turned out to have no terminal (`unavailable`): chat only while the app runs. */
export const agentsWithoutTerminal = perDispatcher(() => new HeldSessions());

/**
 * Whether `sessionRef` has an agent terminal to show (a contribution to `session.agentTerminal`, an agent that has a
 * terminal of its own, a connection that may use it, and not one whose terminal turned out to be unavailable),
 * whether it shows it now (`EngineState.showsAgentTerminal`), and whether its agent works in chat only (no terminal of
 * its own). While the engine has not said which view the session just opened shows (`deciding`), the tab draws neither.
 */
export function useAgentTerminal(sessionRef: SessionRef): {
  hasTerminal: boolean;
  showsTerminal: boolean;
  deciding: boolean;
  chatOnly: boolean;
  /** The user's Terminal (`true`) or Chat (`false`) on this device. */
  choose(terminal: boolean): void;
} {
  const app = useApp();
  const canCall = useCanCall();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const unavailable = useHeld(agentsWithoutTerminal(app.dispatcher), sessionRef);
  const ownTerminal = hasAgentTerminal(session);
  const hasTerminal =
    !(session && needsSignIn(session)) && app.composition.slot("session.agentTerminal").length > 0 && ownTerminal && canCall(sessionRef.engineId, RpcMethods.TerminalSubscribe.name) && !unavailable;
  // An agent session whose agent has no terminal of its own, announced (`agent_terminal`) or found out (`unavailable`): it lives in its chat, and the header says so
  // («Solo chat»).
  const chatOnly = session?.kind === "agent" && (!ownTerminal || unavailable);
  const showsTerminal = hasTerminal && engine !== undefined && engine.state.showsAgentTerminal(sessionRef.sessionId, openingView(app.context) === "terminal");
  const deciding = hasTerminal && engine !== undefined && engine.state.isDecidingAgentView(sessionRef.sessionId);
  const key = refKey(sessionRef);
  const choose = useCallback(
    (terminal: boolean) => app.dispatcher.chooseAgentTerminal(sessionRef, terminal),
    // `key` stands for `sessionRef`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [app, key],
  );
  return { hasTerminal, showsTerminal, deciding, chatOnly, choose };
}

/**
 * The user changes the session on screen: `session.open_view` with this device's own view,
 * once, when it happens (`AppContext.onSessionSelected`). The engine decides with the view the user last chose for that
 * session here, or this one: with the terminal, it is this device's. Never
 * for the session the window opened on, a view of the same session coming back or a reconnection; without a
 * connection nothing is sent, nor later. Returns what stops it.
 */
export function openViewOnSelection(app: AppContext): () => void {
  return app.onSessionSelected((ref) => {
    const session = app.client.state.value.session(ref);
    if (session !== undefined && session.kind !== "agent") return;
    app.dispatcher.openView(ref, openingView(app));
  });
}

/**
 * The Agent tab of one session: its status bar (slot `session.agentStatus`, the Mac's `AgentStatusHeader`) over its
 * chat, or over its agent's terminal when the session's terminal is this device's.
 */
export function AgentTab({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const { showsTerminal, deciding } = useAgentTerminal(sessionRef);
  const key = refKey(sessionRef);

  // While its terminal shows, the session's bar has no field: held before the paint, so the field never flashes over it.
  useLayoutEffect(
    () => (showsTerminal ? shownAgentTerminals(app.dispatcher).hold(sessionRef) : undefined),
    // `key` stands for `sessionRef`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [app, key, showsTerminal],
  );

  const ended = useCallback(
    (notice: string, why: "unavailable" | "ended" = "ended") => {
      const without = agentsWithoutTerminal(app.dispatcher);
      if (why === "unavailable" && !without.has(sessionRef)) without.hold(sessionRef);
      app.dispatcher.agentTerminalFailed(sessionRef);
      noticesOf(app.client).show(notice);
    },
    // `key` stands for `sessionRef`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [app, key],
  );

  return (
    <div className="koe-agent-tab" data-shows={deciding ? "deciding" : showsTerminal ? "terminal" : "chat"}>
      <Slot id="session.agentStatus" ctx={{ ref: sessionRef }} />
      {deciding ? (
        <div className="koe-agent-deciding">
          <Spinner />
        </div>
      ) : showsTerminal ? (
        <Slot id="session.agentTerminal" ctx={{ ref: sessionRef, ended }} />
      ) : (
        <ChatView sessionRef={sessionRef} />
      )}
    </div>
  );
}
