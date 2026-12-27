/*
 * The one stop of an agent's turn, the same in every row of the chat bar (the field's, the agent's last line and
 * voice's): whether it shows (a turn of the user's running, on an engine that takes `session.cancel`), what stops it
 * and what is said when it fails. With voice on in the session, voice mode stops it (it also stops reading and
 * listening): voice registers its way here (`stopHandlers`) and every stop button goes through it. It is `stop.fill`
 * at the bar's left: a neutral circle, or in voice mode a glyph alone among voice's.
 */
import { Icon, useApp, useClientState } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import { useState } from "react";
import { ChatPageModel } from "../chatModel";
import { noticesOf } from "../notices/Notices";
import { perDispatcher } from "./barState";

/** How a session's turn is stopped instead of `session.cancel`, while some feature holds it (voice mode). */
export class StopHandlers {
  private readonly handlers = new Map<string, () => void>();

  /** `stop` stops `ref`'s turn until the returned function is called. */
  set(ref: SessionRef, stop: () => void): () => void {
    const key = refKey(ref);
    this.handlers.set(key, stop);
    return () => {
      if (this.handlers.get(key) === stop) this.handlers.delete(key);
    };
  }

  get(ref: SessionRef): (() => void) | undefined {
    return this.handlers.get(refKey(ref));
  }
}

/** The stop handlers of the app whose dispatcher is `dispatcher`. */
export const stopHandlers = perDispatcher(() => new StopHandlers());

/** `ref`'s stop: whether it shows now, whether a stop is on its way, and the stop itself. */
export interface StopTurn {
  readonly canStop: boolean;
  readonly stopping: boolean;
  stop(): void;
}

export function useStopTurn(ref: SessionRef): StopTurn {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const [stopping, setStopping] = useState(false);
  const canStop = ChatPageModel.of(state, ref)?.canCancel === true;
  const stop = (): void => {
    const held = stopHandlers(app.dispatcher).get(ref);
    if (held !== undefined) {
      held();
      return;
    }
    setStopping(true);
    void app.dispatcher.cancel(ref).then((result) => {
      setStopping(false);
      if (result.kind === "failed") noticesOf(app.client).show(t("chat_stop_failed"), "error");
    });
  };
  return { canStop, stopping, stop };
}

/**
 * The px size of the stop's symbol: in its 28 px circle, and among voice's 32 px controls. The square fills its box,
 * where SF Symbols' leaves a margin: 9 and 13 are drawn as the Mac draws its 11 and 16.
 */
const STOP_SYMBOL_SIZE = 9;
const VOICE_STOP_SYMBOL_SIZE = 13;

/** The stop button of the chat bar's rows; nothing when it cannot stop. `voice`: among voice's controls in voice mode. */
export function StopTurnButton({ turn, voice = false }: { turn: Pick<StopTurn, "canStop" | "stopping" | "stop">; voice?: boolean }) {
  const t = useText();
  if (!turn.canStop) return null;
  return (
    <button
      type="button"
      className="koe-chat-bar-button"
      data-action="stop"
      title={t("stop")}
      aria-label={t("stop")}
      disabled={turn.stopping}
      onClick={() => turn.stop()}
    >
      <Icon name="stop.fill" size={voice ? VOICE_STOP_SYMBOL_SIZE : STOP_SYMBOL_SIZE} />
    </button>
  );
}
