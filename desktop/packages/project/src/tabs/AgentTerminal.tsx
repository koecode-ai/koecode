/*
 * The agent's terminal in the Agent tab: what this package puts in the slot `session.agentTerminal`, on screen while the
 * session's terminal is this device's (`EngineState.showsAgentTerminal`, `engine/docs/protocol.md` «Terminals: open on
 * one device»). It is the shared `TerminalView` on slot `agent`, so it subscribes when it appears and unsubscribes
 * when it goes (the chat, another tab, another session). Its subscription takes the terminal (`drive`) only while the
 * user's Terminal waits for the engine (`EngineState.agentTerminalChoice`); every other one says `resume`. Where it is
 * open is the session's to say, so the view never shows «Abierta en…». A stopped session is started first
 * (`session.start`, then `terminal.subscribe`); only showing the chat never starts it. An agent without a terminal
 * (`unavailable`: Codex) says so and is chat only for good, with no retry and no button; `terminal.closed` (the agent
 * stopped) says «El terminal del agente se cerró».
 */
import type { CallError } from "@koe/koewire-client";
import { Slot, slot, useApp, useEngine, useSession } from "@koe/shell";
import { type ActionResult, type SessionRef, phase, refKey } from "@koe/state";
import { type TextKey, useText } from "@koe/texts";
import { RpcErrorCode } from "@koecode/koewire";
import { useEffect, useRef, useState } from "react";
import { TerminalSlot } from "../terminals/TerminalFeed";
import { TerminalView } from "../terminals/TerminalView";
import "../terminals/terminal.css";

export interface AgentTerminalProps {
  readonly sessionRef: SessionRef;
  /** The terminal closed or could not be opened, with a notice in the app's language; `unavailable` when the agent has none. */
  readonly ended: (notice: string, why?: "unavailable" | "ended") => void;
}

/** The text key a refused `terminal.subscribe` of the agent's terminal is told with. */
export function agentTerminalFailure(error: CallError): TextKey {
  return error.code === RpcErrorCode.Unavailable ? "agent_terminal_unavailable" : "terminal_failed";
}

export function AgentTerminal({ sessionRef, ended }: AgentTerminalProps) {
  const app = useApp();
  const t = useText();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  // Stopped when it appeared: started before its terminal is asked for (once, whatever the session does meanwhile).
  const [ready, setReady] = useState(() => session === undefined || phase(session) !== "stopped");
  const starting = useRef<Promise<ActionResult<void>> | null>(null);
  // The user's Terminal still waiting for the engine when the view appears: its subscription takes the terminal.
  const [take] = useState(() => engine?.state.agentTerminalChoice(sessionRef.sessionId) === true);
  const [failed, setFailed] = useState(false);
  const told = useRef(ended);
  told.current = ended;

  useEffect(() => {
    if (ready) return undefined;
    starting.current ??= app.dispatcher.start(sessionRef);
    let live = true;
    void starting.current.then((result) => {
      if (!live) return;
      if (result.kind === "done") setReady(true);
      else {
        setFailed(true);
        told.current(t("terminal_failed"));
      }
    });
    return () => {
      live = false;
    };
    // `refKey` stands for `sessionRef`; `t` changes only with the language.
  }, [app, ready, refKey(sessionRef)]);

  return (
    <div className="koe-terminal-tab" data-terminal="agent" data-ref={refKey(sessionRef)}>
      {ready ? (
        <TerminalView
          engineId={sessionRef.engineId}
          terminalKey={{ sessionId: sessionRef.sessionId, slot: TerminalSlot.AGENT }}
          autoFocus
          take={take}
          ownedBySession
          onClosed={() => told.current(t("agent_terminal_closed"))}
          onFailed={(error) => told.current(t(agentTerminalFailure(error)), error.code === RpcErrorCode.Unavailable ? "unavailable" : "ended")}
        />
      ) : (
        <div className="koe-terminal" data-phase={failed ? "failed" : "starting"}>
          {failed ? (
            <p className="koe-terminal-overlay" data-failed="true">
              {t("terminal_failed")}
            </p>
          ) : (
            <p className="koe-terminal-overlay" data-loading="true">
              {t("loading_terminal")}
            </p>
          )}
        </div>
      )}
      <Slot id="session.terminalAccessory" ctx={{ ref: sessionRef, terminalId: TerminalSlot.AGENT }} />
    </div>
  );
}

/** The contribution to the Agent tab: the agent's terminal in place of the chat. */
export const agentTerminalSlot = slot("session.agentTerminal", {
  id: "agent-terminal",
  order: 0,
  render: ({ ref, ended }) => <AgentTerminal key={refKey(ref)} sessionRef={ref} ended={ended} />,
});
