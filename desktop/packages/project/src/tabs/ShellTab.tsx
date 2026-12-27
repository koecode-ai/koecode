/*
 * The Shell tab: the session's shell, the shared `TerminalView` on slot `shell` (subscribing starts it in the
 * session's folder). When the shell exits by itself (`terminal.closed`) the tab is left with «Abrir una shell nueva».
 * «Cerrar terminal» is the island's, while the shell's panel has the focus (`panelIsland`): asked first with the Mac's
 * texts, it sends `terminal.close` and closes the shell's panel, the agent taking its place when it was the only one
 * (the gesture `closeView`). It is the Mac's tab `shell`, not a project's: on every session whose engine offers
 * terminals. Like every terminal, it is followed while it is on screen: another tab, another session or a closed panel
 * unsubscribes it, and coming back repaints it from the engine's buffer.
 */
import { Button, IconButton, Slot, type TabContribution, useApp, useEngine } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { useState } from "react";
import { ConfirmDialog } from "../common/ConfirmDialog";
import { TerminalSlot } from "../terminals/TerminalFeed";
import { TerminalView } from "../terminals/TerminalView";
import "../terminals/terminal.css";

export function ShellTab({ sessionRef }: { sessionRef: SessionRef }) {
  const t = useText();
  const connected = useEngine(sessionRef.engineId)?.isConnected === true;
  // Each shell opened in this tab: a new one is a new view, so it subscribes (and the engine starts it) again.
  const [run, setRun] = useState(0);
  const [closed, setClosed] = useState(false);

  return (
    <div className="koe-terminal-tab" data-terminal="shell" data-ref={refKey(sessionRef)} data-closed={closed}>
      {closed ? (
        <div className="koe-terminal-ended">
          <span data-note="shell-closed">{t("shell_closed")}</span>
          <Button
            data-action="open-shell"
            disabled={!connected}
            onClick={() => {
              setRun((n) => n + 1);
              setClosed(false);
            }}
          >
            {t("shell_open_new")}
          </Button>
        </div>
      ) : (
        <>
          <TerminalView
            key={run}
            engineId={sessionRef.engineId}
            terminalKey={{ sessionId: sessionRef.sessionId, slot: TerminalSlot.SHELL }}
            autoFocus
            onClosed={() => setClosed(true)}
          />
          <Slot id="session.terminalAccessory" ctx={{ ref: sessionRef, terminalId: TerminalSlot.SHELL }} />
        </>
      )}
    </div>
  );
}

/**
 * «Cerrar terminal» in the island's capsule: asks first (`close_terminal_confirm`), then sends `terminal.close` for the
 * session's shell and closes its panel (`closeView`), at once, without waiting for the engine's answer.
 */
export function CloseTerminalAction({ sessionRef, closeView }: { sessionRef: SessionRef; closeView(): void }) {
  const app = useApp();
  const t = useText();
  const connected = useEngine(sessionRef.engineId)?.isConnected === true;
  const [confirming, setConfirming] = useState(false);
  if (!connected && confirming) setConfirming(false);
  const close = () => {
    if (!connected) return;
    setConfirming(false);
    const sent = app.dispatcher.request(sessionRef, RpcMethods.TerminalClose, { sessionId: sessionRef.sessionId, slot: TerminalSlot.SHELL });
    closeView();
    void sent.then((result) => {
      if (result.kind !== "done") app.log("shell_close_failed", { ref: refKey(sessionRef), result: result.kind });
    });
  };
  return (
    <>
      <IconButton icon="xmark" label={t("close_terminal")} data-action="close-terminal" disabled={!connected} onClick={() => setConfirming(true)} />
      {confirming ? (
        <ConfirmDialog title={t("close_terminal")} message={t("close_terminal_confirm")} confirm={t("close")} destructive onConfirm={close} onCancel={() => setConfirming(false)} />
      ) : null}
    </>
  );
}

/** The Mac's tab `shell`: on every session whose engine offers terminals. */
export const shellTab: TabContribution = Object.freeze({
  id: "shell",
  icon: "apple.terminal",
  title: "session_tab_shell",
  projectTab: false,
  available: ({ ref, canCall }: { ref: SessionRef; canCall: (engineId: string, method: string) => boolean }) => canCall(ref.engineId, RpcMethods.TerminalSubscribe.name),
  render: ({ ref }: { ref: SessionRef }) => <ShellTab key={refKey(ref)} sessionRef={ref} />,
});
