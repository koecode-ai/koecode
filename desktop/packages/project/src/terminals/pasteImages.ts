/*
 * The images of this computer's clipboard, pasted in the terminal of a session on another one (`terminal.paste_images`):
 * the engine saves them there and pastes their paths. What a paste is follows the chat field's rule (`TerminalSystem.images`).
 */
import { MAX_IMAGES, actionProblemText, noticesOf, prepareAll } from "@koe/sessions";
import type { App } from "@koe/shell";
import { type SessionRef, requestBytes } from "@koe/state";
import type { Texts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import type { TerminalSystem } from "./TerminalController";
import type { SendImages } from "./TerminalInput";
import { terminalsOf } from "./Terminals";

/** The clipboard's images, read now, to send to `ref`'s terminal `slot`; undefined when it holds none. */
export async function clipboardImages(app: App, texts: () => Pick<Texts, "t" | "language">, ref: SessionRef, slot: string, system: TerminalSystem): Promise<SendImages | undefined> {
  const failed = (text: string): false => {
    noticesOf(app.client).show(text, "error");
    return false;
  };
  let files: readonly File[];
  try {
    files = await system.images();
  } catch {
    return async () => failed(texts().t("chat_image_refused"));
  }
  if (files.length === 0) return undefined;
  return async () => {
    if (files.length > MAX_IMAGES) return failed(texts().t("chat_image_limit"));
    let images;
    try {
      images = await prepareAll(files, (images) => requestBytes(RpcMethods.TerminalPasteImages, { sessionId: ref.sessionId, slot, images }), app.dispatcher.imageSettings(ref).limit);
    } catch {
      return failed(texts().t("chat_image_refused"));
    }
    // It moved to another device since the paste: images would take it from there. Nothing is typed in it either.
    if (terminalsOf(app.client).registry(ref.engineId)?.isOpenElsewhere({ sessionId: ref.sessionId, slot }) === true) return false;
    let result;
    try {
      result = await app.dispatcher.request(ref, RpcMethods.TerminalPasteImages, { sessionId: ref.sessionId, slot, images });
    } catch (e) {
      app.log("terminal_paste_failed", { engine_id: ref.engineId, session_id: ref.sessionId, slot, error: String(e) });
      return failed(texts().t("session_action_failed"));
    }
    // An engine from before the call: the user is told what to do, not that it failed.
    if (result.kind === "failed" && result.error.code === "unknown_method") return failed(texts().t("engine_remedy_update_engine"));
    const problem = actionProblemText(texts(), result);
    return problem === null || failed(problem);
  };
}
