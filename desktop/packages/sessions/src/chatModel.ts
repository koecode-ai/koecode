/*
 * What the chat of a session shows, from the state of every engine: translation of Android's `ChatModel.kt`,
 * with its names. Pure: the components read it, the tests build it.
 *
 * Left out, with the reason: `places` and `hasTerminal`/`showsTerminal` (the project's screens and the agent's
 * terminal are the project package's) and the pager itself (the desktop shows one chat per panel; `chatPages` stays for moving
 * through the sessions of a scope).
 */
import { sessionAgentId } from "./sessionAgent";
import type { TextKey } from "@koe/shell";
import {
  type ChatEntry,
  type ClientState,
  type Delivery,
  type EngineView,
  HostAction,
  type MethodRef,
  type SessionBlock,
  type SessionPhase,
  type SessionRef,
  SessionOrder,
  currentQuestion,
  isInTurn,
  isKoe,
  isProcessing,
  isQuestion,
  isRoutedToKoe,
  isRunning,
  koeNoteOf,
  phase,
  refKey,
  sessionBlock,
  sessionQueues,
} from "@koe/state";
import { type Diff, type DiffHunk, type KoeValue, type PendingPermission, type PermissionOption, type QueueEntry, type QuestionOption, RpcMethods, type Session, type Text } from "@koecode/koewire";
import { isBackgroundTurn } from "./sessionStatus";

/** The pending permission of a session, as its card shows it. */
export interface PermissionCard {
  /** Which prompt this is (`PendingPermission.request_id`), what `permission.answer` names. */
  readonly requestId: string;
  /** The call that asks, when the agent names it. */
  readonly toolUseId: string | undefined;
  readonly tool: string;
  /** `PendingPermission.message`, shown in the app's language. */
  readonly message: Text;
  /** «Permitir siempre» is offered: the engine offers it. */
  readonly allowAlways: boolean;
  /**
   * `PendingPermission.options`: the answers the request offers, the agent's own with their names;
   * undefined when it names none, whose card offers Permitir, Siempre (when offered) and Rechazar.
   */
  readonly options: readonly PermissionOption[] | undefined;
  /** The engine takes the answer (`permission.answer`) and is connected. */
  readonly canAnswer: boolean;
}

/**
 * The question being answered of a session's `AskUserQuestion`, as its card shows it. `text` is null, with no
 * options, while the question has not arrived (the engine named the tool only): the card says to answer it in
 * the agent's terminal, and fills in once it arrives.
 */
export interface QuestionCard {
  /** Which prompt and which of its questions this is: an answer given for it is never taken as one for the next. */
  readonly promptId: string;
  /** `PendingPermission.request_id`: what `question.answer` names. */
  readonly requestId: string;
  /** `Question.current_index`: what `question.answer` names. */
  readonly questionIndex: number;
  /** How many questions there are. */
  readonly count: number;
  readonly header: string | null;
  readonly text: string | null;
  readonly options: readonly QuestionOption[];
  /** The engine takes the answer (`question.answer`) and is connected. */
  readonly canAnswer: boolean;
  /**
   * Koe's part in the question (`route`, `koe_note`): `looking` while its engine routed it to Koe first (the card
   * says Koe is looking at it and stays answerable), and Koe's recommendation once it gave one. Undefined when Koe
   * has no part in it.
   */
  readonly koe?: QuestionKoe | undefined;
}

/** Koe's part in a question its card shows ({@link QuestionCard.koe}). */
export interface QuestionKoe {
  /** The question is routed to Koe (`route: koe`): Koe has it first. */
  readonly looking: boolean;
  /** Koe's recommendation (`koe_note`), null when it gave none. */
  readonly note: string | null;
}

/** Koe's part in the question `pending` ({@link QuestionCard.koe}). */
export function questionKoe(pending: PendingPermission): QuestionKoe | undefined {
  const looking = isRoutedToKoe(pending);
  const note = koeNoteOf(pending);
  return looking || note !== null ? { looking, note } : undefined;
}

/**
 * A block of the session that the engine has no answer for (`waiting_for` `blocked`, see `@koe/state`'s
 * `sessionBlock`): the chat says «Bloqueada» and its reason, and for a dialog of the agent that it is answered in its
 * terminal.
 */
export type TerminalPrompt = SessionBlock;

/** One session's chat, as its panel shows it. */
export interface ChatPageModel {
  readonly ref: SessionRef;
  readonly name: string;
  readonly usesACPToolTitles: boolean;
  /** The engine's name in the registry; undefined for the own engine until it says one. */
  readonly engineName: string | undefined;
  readonly phase: SessionPhase;
  /** A turn or a compaction in progress: the line at the end of the chat. */
  readonly processing: boolean;
  /** ...of the engine's own (`turn_origin: background`): a discreet line, and no stop button ({@link canCancel}). */
  readonly background: boolean;
  /**
   * The user's turn is in course: the agent works, or waits for the user in the middle of it (a permission, a
   * question), so the work thread's last turn is open (`threadBlocks`' `working`). False in a turn of the engine's own,
   * which keeps today's line and leaves the user's last turn as it ended.
   */
  readonly inTurn: boolean;
  /** Its engine is connected: prompts go now (otherwise they wait in the outbox) and answers can be sent. */
  readonly online: boolean;
  /** Oldest first. */
  readonly entries: readonly ChatEntry[];
  /** The newest history page arrived. */
  readonly loaded: boolean;
  /** There are older pages to load (`chat.history {before}`). */
  readonly hasMoreBefore: boolean;
  readonly permission: PermissionCard | null;
  readonly question: QuestionCard | null;
  readonly signIn?: { id: string; canRetry: boolean } | null;
  /** Something waits for the user in the agent's terminal: said in the chat, with no buttons. */
  readonly terminalPrompt: TerminalPrompt | null;
  /** The engine takes prompts (`session.send`); they queue while it is not connected. */
  readonly canSend: boolean;
  /** The user's turn in progress can be stopped (`session.cancel`): the stop button. */
  readonly canCancel: boolean;
  /** The messages waiting for the session: see {@link ChatQueue}. */
  readonly queue: ChatQueue;
}

/**
 * The messages waiting for a session, for the line above its text field: whether the app may read them now
 * (connected to its engine), the queue the app holds (null until it is read: it is
 * read only while the chat is on screen), the session's own count (`queued_messages`) and whether it is Koe's
 * session, whose line leaves out the engine's notices to Koe.
 */
export interface ChatQueue {
  readonly canRead: boolean;
  /** Koe's session: its line shows and counts no `notice` entry. */
  readonly koe: boolean;
  readonly entries: readonly QueueEntry[] | null;
  readonly queuedMessages: number | undefined;
}

/** `method` can be sent to `engine` now: it is connected and the app may call it there (`canCall`). */
function canDo(engine: EngineView, method: MethodRef): boolean {
  return engine.isConnected && engine.state.canCall(method);
}

/**
 * `method` is offered on `engine`, connected or not: what `canCall` says once the engine gave a `welcome`; before
 * that it is (a prompt then waits in the outbox, as on Android).
 */
function offered(engine: EngineView, method: MethodRef): boolean {
  return engine.state.role === undefined || engine.state.canCall(method);
}

export const ChatPageModel = {
  /** The page of `ref` in `state`; null while its engine or the session is not known. */
  of(state: ClientState, ref: SessionRef): ChatPageModel | null {
    const engine = state.engine(ref.engineId);
    if (engine === undefined) return null;
    const session = engine.state.sessions.get(ref.sessionId);
    if (session === undefined) return null;
    const chat = engine.state.chat(ref.sessionId);
    const pending = session.pendingPermission;
    const asks = pending !== undefined && isQuestion(pending);
    const question = pending?.question;
    const processing = isProcessing(session);
    const background = processing && isBackgroundTurn(session);
    let questionCard: QuestionCard | null = null;
    if (asks) {
      if (question === undefined) {
        questionCard = { promptId: pending.requestId, requestId: pending.requestId, questionIndex: 0, count: 0, header: null, text: null, options: [], canAnswer: false, koe: questionKoe(pending) };
      } else {
        const item = currentQuestion(pending);
        questionCard =
          item === null
            ? null
            : {
                promptId: `${pending.requestId}\u0000${question.currentIndex}`,
                requestId: pending.requestId,
                questionIndex: question.currentIndex,
                count: question.questions.length,
                header: item.header ?? null,
                text: item.question,
                options: item.options,
                canAnswer: canDo(engine, HostAction.AnswerQuestion),
                koe: questionKoe(pending),
              };
      }
    }
    const agent = sessionAgentId(session);
    return {
      ref,
      name: session.name,
      signIn: agent && needsSignIn(session)
        ? { id: agent, canRetry: canDo(engine, RpcMethods.SessionStart) } : null,
      usesACPToolTitles: session.provider === "acp",
      engineName: engine.name,
      phase: phase(session),
      processing,
      background,
      inTurn: isInTurn(session) && session.turnOrigin !== "background",
      online: engine.isConnected,
      entries: chat.entries,
      loaded: chat.loaded,
      hasMoreBefore: chat.hasMoreBefore,
      permission:
        pending !== undefined && !asks
          ? {
              requestId: pending.requestId,
              toolUseId: pending.toolUseId,
              tool: pending.tool,
              message: pending.message,
              allowAlways: pending.allowAlways,
              options: pending.options,
              canAnswer: canDo(engine, HostAction.AnswerPermission),
            }
          : null,
      question: questionCard,
      terminalPrompt: terminalPrompt(session),
      canSend: offered(engine, HostAction.Send),
      canCancel: processing && !background && canDo(engine, HostAction.Cancel),
      queue: {
        canRead: canDo(engine, RpcMethods.SessionQueue),
        entries: engine.state.heldList(sessionQueues, ref.sessionId)?.entries ?? null,
        queuedMessages: session.queuedMessages,
        koe: isKoe(session),
      },
    };
  },
};

export function needsSignIn(session: Session): boolean {
  return session.status === "stopped" && sessionBlock(session)?.reason === "credentials";
}

/** What waits for the user in `session`'s agent terminal, if anything (see {@link TerminalPrompt}). */
export function terminalPrompt(session: Session): TerminalPrompt | null {
  return sessionBlock(session);
}

// --- Scopes ---------------------------------------------------------------------------------------

/**
 * The sessions one moves through from a chat: the list it was opened from, as on the iPhone. Always of the
 * opened session's engine.
 */
export type ChatScope =
  /** Every session of the engine, in «Activas» order (projects, their main session first; loose ones; Koe). */
  | { readonly kind: "running" }
  /** The sessions of project `projectId`, the main one first: it was open in the list. */
  | { readonly kind: "project"; readonly projectId: string };

export const ChatScope = {
  running: { kind: "running" } as ChatScope,

  project(projectId: string): ChatScope {
    return { kind: "project", projectId };
  },
};

/**
 * The chats one moves through from `current`: the sessions of `scope` whose agent is not stopped, plus the ones
 * of `keepStopped` (a stopped session the user entered: its history can be read), by `refKey`. A scope that does not hold
 * `current` (a session of another project) gives way to every session of the engine.
 */
export function chatPages(state: ClientState, current: SessionRef, scope: ChatScope, keepStopped: ReadonlySet<string>): SessionRef[] {
  const engine = state.engine(current.engineId)?.state;
  if (engine === undefined) return [];
  const order = SessionOrder.of(engine);
  const opened = engine.sessions.get(current.sessionId);
  let sessions;
  if (scope.kind === "project" && opened?.projectId === scope.projectId) sessions = order.project(scope.projectId);
  else sessions = order.all;
  return sessions.filter((session) => isRunning(session) || keepStopped.has(refKey(engine.ref(session.id)))).map((session) => engine.ref(session.id));
}

/** What a chat screen shows: the pages and the one on screen. */
export class ChatScreenModel {
  readonly pages: readonly ChatPageModel[];
  /** The session on screen. */
  readonly current: SessionRef;

  constructor(pages: readonly ChatPageModel[], current: SessionRef) {
    this.pages = pages;
    this.current = current;
  }

  /** The index of {@link current} in {@link pages}; -1 while it is not known yet (its engine is not connected). */
  get currentIndex(): number {
    return this.pages.findIndex((page) => refKey(page.ref) === refKey(this.current));
  }

  /** The session on screen is not known yet: its engine is not connected (a link opened it). */
  get waiting(): boolean {
    return this.currentIndex < 0;
  }
}

// --- Tool summaries -----------------------------------------------------------------------------------

/** How tools' inputs and diffs are summarized for their detail («entrada y salida resumidas, diffs como texto»). */
export const ToolText = {
  /** At most this many input fields. */
  MAX_INPUT_FIELDS: 8,
  /** At most this many characters per input value. */
  MAX_VALUE_CHARS: 240,
  /** At most this many diff lines; the rest is counted. */
  MAX_DIFF_LINES: 60,

  /** One line for the collapsed row: the engine's summary, else the most telling input field. */
  summary(primaryInfo: string | null | undefined, input: ReadonlyMap<string, KoeValue> | null | undefined): string | null {
    if (primaryInfo != null && primaryInfo.trim() !== "") return firstLine(primaryInfo);
    for (const key of SUMMARY_KEYS) {
      const value = input?.get(key);
      if (value === undefined) continue;
      const text = ToolText.valueText(value);
      if (text.trim() !== "") return firstLine(text);
    }
    return null;
  },

  /** The input as `key: value` lines, each value cut to {@link MAX_VALUE_CHARS}; null when there is none. */
  input(input: ReadonlyMap<string, KoeValue> | null | undefined): string | null {
    if (input == null || input.size === 0) return null;
    return [...input.entries()]
      .slice(0, ToolText.MAX_INPUT_FIELDS)
      .map(([key, value]) => `${key}: ${cut(ToolText.valueText(value), ToolText.MAX_VALUE_CHARS)}`)
      .join("\n");
  },

  /** A hunk's header, as unified diffs write it: `@@ -1,1 +1,1 @@`. */
  hunkHeader(hunk: DiffHunk): string {
    return `@@ -${hunk.oldStart},${hunk.oldLines} +${hunk.newStart},${hunk.newLines} @@`;
  },

  /**
   * The diff as unified-diff text (hunk headers and their lines), at most {@link MAX_DIFF_LINES} lines. Returns
   * the text and how many lines were left out.
   */
  diff(diff: Diff): [string, number] {
    const lines = diff.hunks.flatMap((hunk) => [ToolText.hunkHeader(hunk), ...hunk.lines]);
    return [lines.slice(0, ToolText.MAX_DIFF_LINES).join("\n"), Math.max(0, lines.length - ToolText.MAX_DIFF_LINES)];
  },

  /** A free value as short text: strings as they are, the rest as compact JSON-like text. */
  valueText(value: KoeValue): string {
    switch (value.kind) {
      case "str":
        return value.value;
      case "nil":
        return "null";
      case "bool":
        return String(value.value);
      case "int":
        return String(value.value);
      case "double":
        return String(value.value);
      case "bin":
        return `<${value.value.length} B>`;
      case "arr":
        return `[${value.value.map((item) => ToolText.valueText(item)).join(", ")}]`;
      case "obj":
        return `{${[...value.value.entries()].map(([k, v]) => `${k}: ${ToolText.valueText(v)}`).join(", ")}}`;
    }
  },
};

/** The input fields that say best what a call does, in order of preference. */
const SUMMARY_KEYS = ["command", "file_path", "path", "pattern", "url", "query", "description", "prompt"];

// Not markdown: an input keeps its backticks, `-` and `#`, so only its first line is shown, as it is.
function firstLine(text: string): string {
  return cut(text.split(/\r?\n/).find((line) => line.trim() !== "")?.trim() ?? "", ToolText.MAX_VALUE_CHARS);
}

function cut(text: string, max: number): string {
  return text.length <= max ? text : `${text.slice(0, max - 1)}…`;
}

// --- Delivery -------------------------------------------------------------------------------------------

/**
 * The mark under a prompt: a clock while it goes out, one check
 * once the engine has it, two once the agent took it. Like Android, a prompt waiting for the engine to come back
 * (`queued`, «En cola»), one that could not go (`failed`, with its retry) and one cancelled before the
 * agent saw it (`discarded`: a grey bubble and «Cancelado»).
 */
export type DeliveryMark = "sending" | "queued" | "received" | "delivered" | "failed" | "discarded";

/** The text that describes each mark. */
const DELIVERY_TEXT: Readonly<Record<DeliveryMark, TextKey>> = {
  sending: "delivery_sending",
  queued: "delivery_queued",
  received: "delivery_received",
  delivered: "delivery_delivered",
  failed: "message_not_sent",
  discarded: "message_cancelled",
};

export const DeliveryMark = {
  of(delivery: Delivery, online: boolean): DeliveryMark {
    switch (delivery) {
      case "sending":
        return online ? "sending" : "queued";
      case "received":
        return "received";
      case "delivered":
        return "delivered";
      case "failed":
        return "failed";
      case "discarded":
        return "discarded";
    }
  },

  /** The text key that describes the mark. */
  description(mark: DeliveryMark): TextKey {
    return DELIVERY_TEXT[mark];
  },
};
