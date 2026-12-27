import {
  ASK_USER_QUESTION_TOOL,
  type ChatEntry,
  type ClientState,
  type SessionChat,
  type SessionRef,
  type ToolEntry,
  currentQuestion,
  isInTurn,
  isQuestion,
  isRoutedToKoe,
  phase,
} from "@koe/state";
import type { PendingPermission, Session, Text } from "@koecode/koewire";
import { VoiceSessionSnapshot } from "../fsm/VoiceContext";
import { VoiceEvent } from "../fsm/VoiceEvent";

/** The session and its chat at one moment. */
export interface ObservedSession {
  readonly session: Session | undefined;
  readonly chat: SessionChat;
}

/**
 * What voice reads from one session's KoeWire state (the session half of Swift's `VoiceServicesAdapter`, whose
 * `processAppEvent` got the Mac's events one by one): the {@link VoiceSessionReader.snapshot} the voice table reads at
 * each event, and the {@link VoiceEvent}s that two consecutive states of the session mean ({@link next}).
 *
 * Pure: one instance per session voice follows, fed every {@link ClientState} in order from the voice loop. The first
 * state it sees is only remembered: what the session already was (a turn under way, a chat already loaded) is no
 * event.
 *
 * What it reads, with the selectors the chat and the notifications use (`phase`, `isQuestion`, `currentQuestion`,
 * `request_id`):
 *
 * - **The turn.** The agent is busy (`isInTurn`) from its turn's start to its end; a turn whose `turn_origin` is
 *   `background` (a task's notice, a message of another session: never the user's) starts with
 *   `BackgroundTurnStarted`, right before its `AgentProcessingStarted`, as the Mac sent them.
 * - **The chat**, item by item in its order: a prompt that reaches the agent (`delivered`) is a `UserPromptSubmitted`
 *   (Swift's `userMessageAck` «processing»), and one that never will (`failed`: refused, or given up by the outbox) a
 *   `PromptNotSent`; an assistant text is an `AgentResponseReceived` once, when it arrives (the
 *   engine sends each one whole: a later `rev` of it is not read again); a tool of the main agent is a `ToolStarted`
 *   and then its `ToolFinished` with its `tool_use_id`, which tells the table a pending permission was answered
 *   elsewhere; the `session_started` and `session_ended` lines are the session's lifecycle.
 * - **The prompt** the agent waits on: a new one is an `AgentRequestedPermission`. One that goes while the turn goes on
 *   was answered (here or elsewhere): `AgentProcessingStarted`, as Swift's `permissionResponded(granted)` for a machine
 *   awaiting it.
 * - **Compacting** start and end, and the process becoming ready or stopping.
 *
 * **History is not read.** A page of the chat (the newest one when the chat opens, or older ones) brings items that
 * are not live: the first page is only remembered, and an item older than everything held before is history. A reply
 * that arrives while voice speaks another one is queued by the table behind it, and nothing here cuts a reply that
 * sounds: neither a reply, nor a background turn, nor a turn's end is a `UserPromptSubmitted` (an open fault of the
 * iPhone, not copied).
 *
 * Android's `voice/session/VoiceSessionReader.kt`, with a {@link SessionRef} (engine and session) for the session.
 */
export class VoiceSessionReader {
  readonly ref: SessionRef;
  /** A text of the engine (the permission's message) in the voice's language (`VoicePhrases.engineText`). */
  private readonly engineText: (text: Text) => string;
  private previous: ObservedSession | undefined;

  constructor(ref: SessionRef, engineText: (text: Text) => string) {
    this.ref = ref;
    this.engineText = engineText;
  }

  /** The events `state` means for the session since the previous call; none the first time. */
  next(state: ClientState): VoiceEvent[] {
    const now: ObservedSession = { session: state.session(this.ref), chat: state.chat(this.ref) };
    const before = this.previous;
    this.previous = now;
    return before === undefined ? [] : VoiceSessionReader.events(before, now, this.engineText);
  }

  /**
   * What the voice table reads of `ref` in `state` (Swift's `SessionSnapshot` of the active session), with the app's
   * global mutes. No session, or none known yet: {@link VoiceSessionSnapshot.None} with the mutes.
   */
  static snapshot(state: ClientState, ref: SessionRef | null, micMuted: boolean, speakerMuted: boolean): VoiceSessionSnapshot {
    const session = ref === null ? undefined : state.session(ref);
    if (session === undefined) return VoiceSessionSnapshot.of({ isMicMuted: micMuted, isSpeakerMuted: speakerMuted });
    const pending = voicePermission(session);
    return VoiceSessionSnapshot.of({
      isProcessing: isInTurn(session),
      isWaitingPermission: pending !== undefined,
      hasPendingRequest: session.pendingPermission !== undefined,
      pendingPermissionTool: pending === undefined ? null : voiceTool(pending),
      pendingPermissionRequestId: pending?.requestId ?? null,
      pendingPermissionToolUseId: pending?.toolUseId ?? null,
      // Swift's default when nothing is pending.
      pendingPermissionAllowAlways: pending === undefined ? true : voiceAllowsAlways(pending),
      isMicMuted: micMuted,
      isSpeakerMuted: speakerMuted,
    });
  }

  /** `session` asks for the prompt it waits on; null when it waits on none of the user's. */
  static request(session: Session | undefined, engineText: (text: Text) => string = () => ""): VoiceEvent | null {
    const pending = voicePermission(session);
    if (pending === undefined) return null;
    const message = currentQuestion(pending)?.question ?? engineText(pending.message);
    return VoiceEvent.AgentRequestedPermission(voiceTool(pending), message.trim() === "" ? null : message, voiceAllowsAlways(pending));
  }

  /** The events from `before` to `after`, in the order the Mac sent them for the same changes. */
  static events(before: ObservedSession, after: ObservedSession, engineText: (text: Text) => string): VoiceEvent[] {
    const old = before.session;
    const now = after.session;
    if (now === undefined) return old !== undefined ? [VoiceEvent.SessionEnded] : [];

    const events: VoiceEvent[] = [];
    const chat = chatEvents(before.chat, after.chat);
    const chatSays = (kind: VoiceEvent["kind"]): boolean => chat.some((event) => event.kind === kind);

    // The process became ready (its `session_started` line, if it comes in this change, says it once).
    if (old !== undefined && old.status !== "running" && now.status === "running" && !chatSays("SessionReady")) {
      events.push(VoiceEvent.SessionReady);
    }

    // A turn starts; one the user did not open says so first.
    const wasBusy = old !== undefined && isInTurn(old);
    const busy = isInTurn(now);
    const turnStarted = !wasBusy && busy;
    const becameBackground = wasBusy && busy && isBackground(now) && !(old !== undefined && isBackground(old));
    if (turnStarted || becameBackground) {
      if (isBackground(now)) events.push(VoiceEvent.BackgroundTurnStarted);
      events.push(VoiceEvent.AgentProcessingStarted);
    }

    const oldPhase = old === undefined ? undefined : phase(old);
    const newPhase = phase(now);
    if (newPhase === "compacting" && oldPhase !== "compacting") events.push(VoiceEvent.AgentCompactingStarted);

    events.push(...chat);

    // The prompt the agent waits on: a new one is asked; one gone while the turn goes on was answered.
    const oldPrompt = voicePermission(old);
    const newPrompt = voicePermission(now);
    const asked = VoiceSessionReader.request(now, engineText);
    if (asked !== null && newPrompt?.requestId !== oldPrompt?.requestId) {
      events.push(asked);
    } else if (oldPrompt !== undefined && newPrompt === undefined && newPhase === "working") {
      events.push(VoiceEvent.AgentProcessingStarted);
    }

    if (oldPhase === "compacting" && newPhase !== "compacting") events.push(VoiceEvent.AgentCompactingFinished);

    // The turn ended, after its last reply.
    if (wasBusy && !busy) events.push(VoiceEvent.AgentProcessingFinished);

    // The process stopped (its `session_ended` line, if it comes in this change, says it once).
    if (old?.status === "running" && now.status !== "running" && !chatSays("SessionEnded")) {
      events.push(VoiceEvent.SessionEnded);
    }
    return events;
  }
}

/**
 * The events of the chat's items that changed from `before` to `after`, in the chat's order. Items of a history page
 * are not events (see {@link isLive}).
 */
function chatEvents(before: SessionChat, after: SessionChat): VoiceEvent[] {
  // The newest page arrived (the chat opened): everything in it is history.
  if (!before.loaded && after.loaded) return [];

  const held = new Map<string, ChatEntry>(before.entries.map((entry) => [entry.id, entry]));
  const newest = before.entries.reduce<number | null>((max, entry) => (max === null || entry.ts > max ? entry.ts : max), null);
  const pagedBack = before.backCursor !== after.backCursor || before.hasMoreBefore !== after.hasMoreBefore;
  const events: VoiceEvent[] = [];
  let promptSubmitted = false;
  for (const entry of after.entries) {
    const was = held.get(entry.id);
    if (was === undefined && !isLive(entry, newest, pagedBack)) continue;
    if (was === entry) continue;
    switch (entry.kind) {
      case "user": {
        // Reaching the agent is when the Mac said «processing»; one prompt is enough per change.
        const delivered = entry.delivery === "delivered";
        const wasDelivered = was?.kind === "user" && was.delivery === "delivered";
        if (delivered && !wasDelivered && !promptSubmitted) {
          events.push(VoiceEvent.UserPromptSubmitted);
          promptSubmitted = true;
        }
        // A prompt the engine refused or the outbox gave up: no turn comes for it.
        if (entry.delivery === "failed" && (was === undefined ? entry.voice : was.kind === "user" && was.delivery !== "failed")) {
          events.push(VoiceEvent.PromptNotSent);
        }
        break;
      }
      case "assistant":
        if (was === undefined && entry.text.trim() !== "") events.push(VoiceEvent.AgentResponseReceived(entry.text, entry.id));
        break;
      case "tool":
        toolEvents(entry, was?.kind === "tool" ? was : undefined, events);
        break;
      case "status":
        if (was === undefined) {
          if (entry.status.code === "session_started") events.push(VoiceEvent.SessionReady);
          else if (entry.status.code === "session_ended") events.push(VoiceEvent.SessionEnded);
        }
        break;
      default:
        break;
    }
  }
  return events;
}

/** A tool of the main agent: its start, and its end with its `tool_use_id` (both when it arrives finished). */
function toolEvents(entry: ToolEntry, was: ToolEntry | undefined, events: VoiceEvent[]): void {
  const tool = entry.tool;
  if (tool.agentId !== undefined) return;
  const running = tool.state === "running";
  if (was === undefined) events.push(VoiceEvent.ToolStarted(tool.name));
  const wasRunning = was === undefined || was.tool.state === "running";
  if (!running && wasRunning) events.push(VoiceEvent.ToolFinished(tool.name, tool.toolUseId));
}

/**
 * Whether `entry`, new in this change, arrived live and not with a page of history: it is newer than everything held
 * before (`newest`), or as new, unless a page back came in this change (a page's items go before what is held at
 * their time).
 */
function isLive(entry: ChatEntry, newest: number | null, pagedBack: boolean): boolean {
  if (newest === null) return true;
  if (entry.ts > newest) return true;
  if (entry.ts === newest) return !pagedBack;
  return false;
}

/** A turn the engine opened by itself (`turn_origin: background`), whatever the session is doing in it. */
function isBackground(session: Session): boolean {
  return session.turnOrigin === "background";
}

/** The tool the voice table hears for a prompt: a question is always `AskUserQuestion`. */
function voiceTool(pending: PendingPermission): string {
  return isQuestion(pending) ? ASK_USER_QUESTION_TOOL : pending.tool;
}

/** «Always» is offered by voice only for a permission that allows it, never for a question. */
function voiceAllowsAlways(pending: PendingPermission): boolean {
  return pending.allowAlways && !isQuestion(pending);
}

function voicePermission(session: Session | undefined): PendingPermission | undefined {
  const pending = session?.pendingPermission;
  return pending && !isRoutedToKoe(pending) ? pending : undefined;
}
