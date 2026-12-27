/*
 * «Or just ask Koe», under the empty home's cards: the foot engine's Koe (the one pinned at the sidebar's foot) can
 * do what the cards offer. Pressing it opens Koe's chat, made first when the engine has none, with the example
 * already in its field, ready to send or to change; a draft the user had there stays instead. Only while that engine
 * is connected.
 */
import type { EngineId } from "@koe/koewire-client";
import { KoeFox, type SlotContribution, footEngine, slot, useApp, useClientState } from "@koe/shell";
import { useText } from "@koe/texts";
import { type ReactNode, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { noticesOf } from "../notices/Notices";
import { openKoe } from "./KoeBand";
import { useKoeState } from "./koeState";
import "./koe.css";

export const askKoeSlot: SlotContribution = slot("window.homeFoot", { id: "ask-koe", order: 10, render: () => <AskKoe /> });

function AskKoe(): ReactNode {
  const engine = footEngine(useClientState());
  return engine === undefined ? null : <AskKoeOf engineId={engine.engineId} connected={engine.isConnected} />;
}

function AskKoeOf({ engineId, connected }: { engineId: EngineId; connected: boolean }): ReactNode {
  const app = useApp();
  const t = useText();
  const koeState = useKoeState(engineId);
  const problemText = useActionProblemText();
  const [busy, setBusy] = useState(false);
  if (koeState === undefined || !koeState.offersKoe || !connected) return null;
  const prompt = t("home_ask_koe_request");
  const ask = async () => {
    setBusy(true);
    const problem = problemText(await openKoe(app, engineId, koeState.koe, prompt));
    setBusy(false);
    if (problem !== null) noticesOf(app.client).show(problem, "error");
  };
  return (
    <button type="button" className="koe-home-ask-koe" data-action="ask-koe" disabled={busy} onClick={() => void ask()}>
      <KoeFox paws still />
      <span className="koe-home-ask-koe-text">
        <span>{t("home_ask_koe_lead")}</span> <span className="koe-home-ask-koe-prompt">{t("home_ask_koe_quote", prompt)}</span>
      </span>
    </button>
  );
}
