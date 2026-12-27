import type { PendingPermission, QuestionItem } from "@koecode/koewire";

/** Claude Code's tool for asking the user (`AskUserQuestion`): its prompt is answered with an option, never allowed. */
export const ASK_USER_QUESTION_TOOL = "AskUserQuestion";

/**
 * `pending` is a question to answer, not a permission to allow or deny: it carries its question, or it is
 * an `AskUserQuestion` whose question has not arrived yet. Allow/Deny must never be offered for it.
 */
export function isQuestion(pending: PendingPermission): boolean {
  return pending.question !== undefined || pending.tool === ASK_USER_QUESTION_TOOL;
}

/**
 * `pending` is a question its engine routed to Koe first (`route: koe`): Koe has it and answers it or hands it on.
 * The user may still answer it, but is not notified of it and «Lo que te espera» does not list it. A permission,
 * a question without `route` or a route this app does not know: the user's.
 */
export function isRoutedToKoe(pending: PendingPermission): boolean {
  return isQuestion(pending) && pending.route === "koe";
}

/** Koe's recommendation on `pending` (`koe_note`), trimmed; null when it has none. */
export function koeNoteOf(pending: PendingPermission): string | null {
  const note = pending.koeNote?.trim() ?? "";
  return note === "" ? null : note;
}

/**
 * The question being answered of `pending`: the one at `current_index`, or the first one when the index
 * is out of range. Null while the question has not arrived, or when it has no questions.
 */
export function currentQuestion(pending: PendingPermission): QuestionItem | null {
  const question = pending.question;
  if (question === undefined) return null;
  return question.questions[question.currentIndex] ?? question.questions[0] ?? null;
}
