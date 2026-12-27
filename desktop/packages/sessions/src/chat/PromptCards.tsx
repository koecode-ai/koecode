/*
 * What the agent waits on that is not its permission, under the chat, as the iPhone's `SharedAskUserQuestionView` and
 * Android's `ChatCards.kt`:
 *
 * - The question card: the question at the engine's `current_index`, «Pregunta 1 de 2», and its options →
 *   `question.answer` with `question_index` and `option_index`. An `AskUserQuestion` whose question has not
 *   arrived says so and offers nothing: a question is never allowed or denied (Android's `isQuestion`).
 * - A prompt of the agent's terminal the engine cannot answer (the folder's trust, another dialog, a held peer
 *   message): said, with no buttons.
 *
 * The permission the agent waits on is no floating card: it is a card in the work thread, where its call is
 * (`PermissionCardView` in ThreadViews.tsx). «Lo que te espera» answers it with its own compact row (inbox/Waiting.tsx).
 *
 * The chat shows the question as the Mac's floating card (`SharedAskUserQuestionView`): centred, at most 400 px, with
 * the card shadow. «Lo que te espera» shows the compact variant (`density="compact"`),
 * which fits the narrow sidebar.
 *
 * The cards are the engine's state: they go when it takes the prompt away, also when another device answered
 * it. While an answer is on its way its buttons are disabled; one the engine refuses shows its localized reason
 * and gives the card back as the engine has it (never a card that reads as answered when it is not). The thread's
 * permission card does the same through `useAnswering`.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { deviceSystemOf } from "../device/deviceSystem";
import { agentCatalogs, AGENT_CATALOG } from "../manage/newSession";
import { Button, useHeldList, Icon, type IconName, useApp } from "@koe/shell";
import type { ActionResult } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { isAlreadyAnswered, useActionProblemText } from "../actionProblem";
import type { ChatPageModel, QuestionCard, TerminalPrompt } from "../chatModel";
import { noticesOf } from "../notices/Notices";
import { blockText } from "../sessionStatus";
import { type PromptTap, promptTaps } from "./promptTaps";

/**
 * The prompt whose answer is on its way, or was taken by the engine, by `promptId`: `tap` says what was answered, for
 * whoever else waits for it (`promptTaps`), and `call` sends it. Its buttons stay disabled
 * until the engine moves to another prompt (or takes it away). A refused answer forgets it, and says why unless the
 * prompt was already answered elsewhere.
 */
export function useAnswering(): {
  readonly answered: (promptId: string) => boolean;
  readonly answer: (promptId: string, tap: Omit<PromptTap, "taken">, call: () => Promise<ActionResult<void>>) => void;
} {
  const app = useApp();
  const problemText = useActionProblemText();
  const [answering, setAnswering] = useState<string | null>(null);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const answer = useCallback(
    (promptId: string, tap: Omit<PromptTap, "taken">, call: () => Promise<ActionResult<void>>) => {
      setAnswering(promptId);
      const sent = call();
      promptTaps(app.dispatcher).emit({ ...tap, taken: sent.then((result) => result.kind === "done", () => false) });
      void sent.then((result) => {
        const problem = problemText(result);
        if (problem === null) return;
        // Said even when the chat left the screen meanwhile: the notices are the window's.
        if (!isAlreadyAnswered(result)) noticesOf(app.client).show(problem, "error");
        if (mounted.current) setAnswering((current) => (current === promptId ? null : current));
      });
    },
    [app, problemText],
  );
  return { answered: (promptId) => answering === promptId, answer };
}

/** How a card is laid out: the chat's floating card, or the narrow one of «Lo que te espera». */
export type PromptDensity = "regular" | "compact";

/**
 * The cards of `page`: its question, and (unless `terminal` is false, as in «Lo que te espera», whose row already says it)
 * what waits in the agent's terminal. Never its permission: the chat has it in the thread, the inbox in its own row.
 */
export function ChatPrompts({ page, terminal = true, density = "regular" }: { page: ChatPageModel; terminal?: boolean; density?: PromptDensity }) {
  const app = useApp();
  const { answered, answer } = useAnswering();
  const ref = page.ref;
  const terminalPrompt = terminal ? page.terminalPrompt : null;
  if (page.question === null && terminalPrompt === null) return null;
  return (
    <div className="koe-chat-prompts" data-density={density}>
      {terminalPrompt !== null && (page.signIn
        ? <SignInPrompt page={page} agent={page.signIn} />
        : <TerminalPromptNote prompt={terminalPrompt} />)}
      {page.question !== null && (
        <QuestionPromptCard
          card={page.question}
          busy={answered(page.question.promptId)}
          onChoose={(card, optionIndex) =>
            answer(card.promptId, { ref, requestId: card.requestId, answer: { kind: "question", questionIndex: card.questionIndex } }, () =>
              app.dispatcher.answerQuestion(ref, card.requestId, card.questionIndex, optionIndex),
            )
          }
        />
      )}
    </div>
  );
}

/** A card's head: its symbol and title, and what else the caller puts after them. */
function PromptHeader({ icon, title, children }: { icon: IconName; title: string; children?: ReactNode }) {
  return (
    <header className="koe-prompt-header">
      <Icon name={icon} className="koe-prompt-icon" />
      <span className="koe-prompt-title">{title}</span>
      {children}
    </header>
  );
}

/**
 * The question being answered of an `AskUserQuestion`, one after another as the engine moves `current_index`. The
 * option picked stays marked while its answer is on its way.
 */
export function QuestionPromptCard({
  card,
  busy,
  onChoose,
}: {
  card: QuestionCard;
  busy: boolean;
  onChoose: (card: QuestionCard, optionIndex: number) => void;
}) {
  const t = useText();
  const [chosen, setChosen] = useState<{ promptId: string; questionIndex: number; option: number } | null>(null);
  const title = card.header ?? t("question");
  const isChosen = (index: number) =>
    busy && chosen !== null && chosen.promptId === card.promptId && chosen.questionIndex === card.questionIndex && chosen.option === index;
  return (
    <section className="koe-prompt-card" data-prompt="question" data-prompt-id={card.promptId} data-question-index={card.questionIndex} aria-busy={busy} aria-label={title}>
      <PromptHeader icon="questionmark.bubble" title={title}>
        {card.count > 1 && <span className="koe-prompt-progress">{t("inbox_answer_question_progress", card.questionIndex + 1, card.count)}</span>}
      </PromptHeader>
      {card.koe?.looking === true && (
        // Koe has it first; the user may still answer before it does.
        <div className="koe-prompt-koe-looking" data-note="koe-looking" role="status">
          {t("koe_looking_at_it")}
        </div>
      )}
      {card.text === null ? (
        // The engine named the tool only: nothing to choose yet, and never Allow or Deny.
        <div className="koe-prompt-message" data-note="question-pending">
          {t("question_not_arrived")}
        </div>
      ) : (
        <>
          <div className="koe-prompt-question">{card.text}</div>
          <div className="koe-prompt-options">
            {card.options.map((option, index) => (
              <button
                key={index}
                type="button"
                className="koe-prompt-option"
                data-option={index}
                data-selected={isChosen(index) ? "true" : undefined}
                aria-pressed={isChosen(index)}
                disabled={busy || !card.canAnswer}
                onClick={() => {
                  setChosen({ promptId: card.promptId, questionIndex: card.questionIndex, option: index });
                  onChoose(card, index);
                }}
              >
                <span className="koe-prompt-option-label">{option.label}</span>
                {option.description !== undefined && option.description !== "" && <span className="koe-prompt-option-description">{option.description}</span>}
              </button>
            ))}
          </div>
        </>
      )}
      {card.koe?.note != null && (
        // Koe's recommendation, apart under its label: plain text, as Koe wrote it.
        <div className="koe-prompt-koe-note" data-field="koe-note">
          <div className="koe-prompt-koe-note-label">{t("koe_note_lead")}</div>
          <span className="koe-prompt-koe-note-text">{card.koe.note}</span>
        </div>
      )}
    </section>
  );
}

function SignInPrompt({ page, agent }: { page: ChatPageModel; agent: NonNullable<ChatPageModel["signIn"]> }) {
  const app = useApp();
  const t = useText();
  const problemText = useActionProblemText();
  const [busy, setBusy] = useState(false);
  const catalog = useHeldList(page.ref.engineId, agentCatalogs, AGENT_CATALOG);
  const entry = catalog?.agents.find((item) => item.id === agent.id);
  const command = entry?.loginCommand;
  const name = entry?.name ?? agent.id;
  const local = page.ref.engineId === OWN_ENGINE_ID;
  const computer = page.engineName || page.ref.engineId;
  const instructions = command
    ? local ? t("session_sign_in_command_local") : t("session_sign_in_command", computer)
    : local ? t("session_sign_in_local", name) : t("session_sign_in_host", name, computer);
  const retry = async () => {
    setBusy(true);
    try {
      const problem = problemText(await app.dispatcher.start(page.ref));
      if (problem !== null) noticesOf(app.client).show(problem, "error");
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="koe-prompt-card" data-prompt="sign-in" role="status">
      <PromptHeader icon="terminal" title={t("session_sign_in", name)} />
      <div className="koe-prompt-message">{instructions}</div>
      {command && <code>{command}</code>}
      <div className="koe-prompt-buttons">
        {command && <Button className="koe-prompt-choice" onClick={() => void deviceSystemOf(app.client).copy(command).catch((error: unknown) =>
          app.log("chat_copy_failed", { error: String(error) }))}>{t("edit_copy")}</Button>}
        <Button className="koe-prompt-choice" variant="primary" disabled={busy || !agent.canRetry} onClick={() => void retry()}>{t("retry")}</Button>
      </div>
    </section>
  );
}

/** The reasons of a block answered in the agent's terminal: their note says so. */
const TERMINAL_REASONS: ReadonlySet<TerminalPrompt["reason"]> = new Set(["startup_dialog", "agent_dialog"]);

/**
 * A block of the session: «Bloqueada» with its reason and when the agent can be used again, and for a dialog of the
 * agent that it is answered in its terminal. No buttons: the engine has none.
 */
export function TerminalPromptNote({ prompt }: { prompt: TerminalPrompt }) {
  const { t, language } = useTexts();
  return (
    <section className="koe-prompt-card" data-prompt="terminal" data-terminal={prompt.reason ?? "blocked"} role="status">
      <PromptHeader icon="terminal" title={blockText(prompt, t, language)} />
      {TERMINAL_REASONS.has(prompt.reason) && <div className="koe-prompt-message">{t("chat_answer_in_terminal")}</div>}
    </section>
  );
}
