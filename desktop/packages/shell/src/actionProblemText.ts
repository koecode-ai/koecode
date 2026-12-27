import type { ActionProblem } from "@koe/state";
import type { TextKey, Texts } from "@koe/texts";
import type { RpcErrorCode } from "@koecode/koewire";
import { engineText } from "./engineText";

/** What a part of the app says of the refusals the engine gives no reason for. */
export interface ProblemTexts {
  /** An action that was not done, with nothing else to say. */
  readonly failed: TextKey;
  /** The codes with a text of their own. */
  readonly refusals?: Readonly<Partial<Record<RpcErrorCode, TextKey>>>;
}

/**
 * The line a person reads for `problem`, in the app's language: the engine's own reason when it gave one (a reason
 * whose code this app does not know shows the engine's `text`), else a line of the catalog for how it ended.
 */
export function actionProblemText(texts: Pick<Texts, "t" | "language">, problem: ActionProblem, say: ProblemTexts): string {
  switch (problem.kind) {
    case "unavailable":
      return texts.t("organization_action_unavailable");
    case "not_connected":
      return texts.t("engine_action_not_connected");
    case "failed": {
      const reason = problem.detail === undefined ? "" : engineText(problem.detail, texts.language);
      if (reason.trim() !== "") return reason;
      return texts.t((problem.code === undefined ? undefined : say.refusals?.[problem.code]) ?? say.failed);
    }
  }
}
