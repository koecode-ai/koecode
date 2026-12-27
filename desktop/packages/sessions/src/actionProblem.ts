/*
 * What a person reads when an action was not done, outside the project's screens ({@link problemText}), and the refusals
 * there is nothing to tell of.
 */
import { type ProblemTexts, actionProblemText as textOfProblem } from "@koe/shell";
import { type ActionProblem, type ActionResult, actionProblem } from "@koe/state";
import { type Texts, useText, useTexts } from "@koe/texts";
import { useCallback } from "react";

const TEXTS: ProblemTexts = { failed: "session_action_failed" };

/**
 * Whether the engine refused an answer to a permission or a question because it is no longer open (`conflict`): it was
 * answered from another device or its agent moved on, and there is nothing to tell. The card goes with the engine's state.
 */
export function isAlreadyAnswered(result: ActionResult<unknown>): boolean {
  return result.kind === "failed" && result.error.kind === "remote" && result.error.code === "conflict";
}

/** The line a person reads for `problem`, in the app's language. */
export function problemText(texts: Pick<Texts, "t" | "language">, problem: ActionProblem): string {
  return textOfProblem(texts, problem, TEXTS);
}

/** The line a person reads for `result`, in the app's language; null when it was done. */
export function useActionProblemText(): (result: ActionResult<unknown>) => string | null {
  const t = useText();
  const { language } = useTexts();
  return useCallback((result: ActionResult<unknown>) => actionProblemText({ t, language }, result), [t, language]);
}

/** {@link useActionProblemText} outside a component, with `texts` in the app's language. */
export function actionProblemText(texts: Pick<Texts, "t" | "language">, result: ActionResult<unknown>): string | null {
  const problem = actionProblem(result);
  return problem === null ? null : problemText(texts, problem);
}
