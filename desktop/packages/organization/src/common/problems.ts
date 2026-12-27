import { type ProblemTexts, actionProblemText } from "@koe/shell";
import type { ActionProblem } from "@koe/state";
import type { Texts } from "@koe/texts";

/** The engine's refusals that have a text of their own here; any other is «no se pudo hacer». */
const TEXTS: ProblemTexts = {
  failed: "organization_action_failed",
  refusals: {
    unauthorized: "organization_error_unauthorized",
    conflict: "organization_error_conflict",
    not_found: "organization_error_not_found",
    invalid_params: "organization_error_invalid_params",
    unavailable: "organization_error_unavailable",
  },
};

/** What to tell of `problem` in the project's screens ({@link actionProblemText}). */
export function problemText(texts: Pick<Texts, "t" | "language">, problem: ActionProblem): string {
  return actionProblemText(texts, problem, TEXTS);
}
