/*
 * «Approve the plan and continue» under a session's chat: a session of Codex, OpenCode or
 * an ACP agent that stopped in plan mode after its answer offers it as a card, the same as the prompt cards. Pressing
 * it asks the engine to change the session's mode to its agent's default and to go on (`session.set_permission_mode`
 * with `continue`); the card goes when the session's mode changes or it starts a turn. A refusal (`session_mode_busy`,
 * `session_mode_not_offered`…) is shown in the user's language and the card stays. When it shows: `approvePlanMode.ts`.
 */
import { Button, useApp, useCanCall, useEngine, useSession } from "@koe/shell";
import type { ChatEntry, SessionRef } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { AGENT_SETTINGS, agentSettingsHeld } from "../agents/agentSettings";
import { AGENT_CATALOG, agentCatalogs } from "../manage/newSession";
import { noticesOf } from "../notices/Notices";
import { agentAnswered, approvePlanMode } from "./approvePlanMode";

export function ApprovePlan({ sessionRef, entries }: { sessionRef: SessionRef; entries: readonly ChatEntry[] }) {
  const t = useText();
  const app = useApp();
  const canCall = useCanCall();
  const problemText = useActionProblemText();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const [sending, setSending] = useState(false);
  // The agent's default mode, from what the app already holds (the agent settings, and the
  // catalogue while the status bar names the agent): never read for this card alone.
  const mode = approvePlanMode(
    session,
    engine?.state.heldList(agentCatalogs, AGENT_CATALOG),
    engine?.state.heldList(agentSettingsHeld, AGENT_SETTINGS),
  );
  if (mode === null || !agentAnswered(entries)) return null;
  const canApprove = engine?.isConnected === true && canCall(sessionRef.engineId, RpcMethods.SessionSetPermissionMode.name);

  const approve = () => {
    setSending(true);
    void app.dispatcher
      .request(sessionRef, RpcMethods.SessionSetPermissionMode, { sessionId: sessionRef.sessionId, permissionMode: mode, continue: true })
      .then((result) => {
        setSending(false);
        const problem = problemText(result);
        if (problem !== null) noticesOf(app.client).show(problem, "error");
      });
  };

  return (
    <div className="koe-chat-prompts" data-density="regular">
      <section className="koe-prompt-card" data-prompt="plan" aria-busy={sending} aria-label={t("plan_mode_card_title")}>
        <header className="koe-prompt-header">
          <span className="koe-prompt-title">{t("plan_mode_card_title")}</span>
        </header>
        <div className="koe-prompt-message">{t("chat_plan_mode_detail")}</div>
        <div className="koe-prompt-buttons">
          <Button variant="primary" className="koe-prompt-choice" data-action="approve-plan" data-mode={mode} disabled={sending || !canApprove} onClick={approve}>
            {t("chat_approve_plan")}
          </Button>
        </div>
      </section>
    </div>
  );
}
