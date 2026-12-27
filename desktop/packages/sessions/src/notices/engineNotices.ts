/*
 * The engine's notices that are not the chat's (`engine.notice {level, message, session_id?}`):
 * each one, from every engine, as a passing notice of the window with its level, the engine that sends it and a
 * way to its session. Nothing else is done with them here (Settings › Agente reads `koe_wake_paused` itself). The
 * engine's `agents.subscription_warning` is shown the same way, as a warning.
 */
import type { AppContext } from "@koe/shell";
import { noticesOf } from "./Notices";

/** Shows every engine's `engine.notice` in the window's notices. The function returned stops it. */
export function showEngineNotices(app: AppContext): () => void {
  const notices = noticesOf(app.client);
  return app.onEvent("*", (engineId, event) => {
    if (event.kind !== "event") return;
    const message = event.frame.message;
    // A window of an agent's subscription close to its limit: the engine's localized warning, once.
    if (message.type === "agents.subscription_warning") {
      notices.showEngine({ engineId, level: "warning", message: message.warning.message });
      return;
    }
    if (message.type !== "engine.notice") return;
    notices.showEngine({
      engineId,
      level: message.level,
      message: message.message,
      ...(message.sessionId === undefined ? {} : { sessionId: message.sessionId }),
    });
  });
}
