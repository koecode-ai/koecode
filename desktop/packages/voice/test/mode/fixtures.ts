/*
 * Plain builders of the sessions' state for the tests of voice mode (Android's `TestFixtures.kt`): an engine with its
 * sessions and chats, a session, a permission, a question, and chat entries. Sessions and permissions come from
 * `KoeWireFixtures` of @koe/testing. And the engines the voice handoff talks to, faked.
 */
import type { HostState } from "@koe/koewire-client";
import {
  ASK_USER_QUESTION_TOOL,
  type AssistantEntry,
  type ChatEntry,
  ClientState,
  type ConnectionRole,
  type Delivery,
  EngineState,
  EngineView,
  SessionChat,
  type StatusEntry,
  type ToolEntry,
  type UserEntry,
} from "@koe/state";
import type { FeatureStore, StoredValue } from "@koe/shell";
import { KoeWireFixtures, requestIdOf } from "@koe/testing";
import type { HandoffLink, HandoffMessage } from "../../src/index";
import type {
  ChatStatusCode,
  ChatToolState,
  PendingPermission,
  QuestionItem,
  Session,
  SessionActivity,
  SessionStatus,
  TurnOrigin,
} from "@koecode/koewire";

export function session(
  id: string,
  o: { status?: SessionStatus; activity?: SessionActivity; pending?: PendingPermission; origin?: TurnOrigin; koe?: boolean } = {},
): Session {
  const base = KoeWireFixtures.session(id, { status: o.status ?? "running", activity: o.activity ?? "idle", pending: o.pending });
  return {
    ...base,
    ...(o.origin === undefined ? {} : { turnOrigin: o.origin }),
    ...(o.koe === true ? { role: "orchestrator", isOrchestrator: true } : {}),
  };
}

/** A permission prompt. */
export function permission(o: { tool?: string; toolUseId?: string | null; message?: string; allowAlways?: boolean } = {}): PendingPermission {
  return KoeWireFixtures.permission(
    o.tool ?? "Bash",
    o.toolUseId === null ? undefined : (o.toolUseId ?? "toolu_1"),
    o.message ?? "rm -rf build/",
    o.allowAlways ?? true,
  );
}

/** An `AskUserQuestion` at question `index` of `items`, the ones before it answered with their first option. */
export function question(o: { toolUseId?: string; items?: readonly QuestionItem[]; index?: number } = {}): PendingPermission {
  const index = o.index ?? 0;
  return {
    requestId: requestIdOf(o.toolUseId ?? "toolu_2"),
    toolUseId: o.toolUseId ?? "toolu_2",
    tool: ASK_USER_QUESTION_TOOL,
    message: KoeWireFixtures.permissionMessage(""),
    allowAlways: false,
    question: { questions: o.items ?? [], currentIndex: index, answers: Array.from({ length: index }, () => 0) },
  };
}

/** A question's part with its options. */
export function item(text: string, ...labels: string[]): QuestionItem {
  return { question: text, options: labels.map((label) => ({ label })) };
}

const CONNECTED: HostState = { kind: "connected", host: "host", transport: "tcp", info: {} as never };

/**
 * A connected engine with its sessions and their chats, as the screens see it: the connection's `role` (`device`
 * unless said; null: no `welcome` yet), and whether its sessions are loaded.
 */
export function engine(
  id: string,
  sessions: readonly Session[],
  chats: ReadonlyMap<string, SessionChat> = new Map(),
  o: { role?: ConnectionRole | null; loaded?: boolean } = {},
): EngineView {
  const state = new EngineState(id, {
    projects: new Map(),
    sessions: new Map(sessions.map((s) => [s.id, s])),
    chats,
    sessionsSeq: 1,
    sessionsCurrent: o.loaded ?? true,
    ...(o.role === null ? {} : { role: o.role ?? "device" }),
  });
  return new EngineView(id, id, "remote", "connected", CONNECTED, state);
}

/** The state of the app with these engines. */
export function client(...engines: EngineView[]): ClientState {
  return new ClientState(engines);
}

export function user(id: string, sessionId: string, ts: number, delivery: Delivery, o: { voice?: boolean; rev?: number } = {}): UserEntry {
  return { kind: "user", id, sessionId, rev: o.rev ?? 1, ts, text: "haz algo", voice: o.voice ?? false, delivery, deviceName: undefined };
}

export function assistant(id: string, sessionId: string, ts: number, text: string, rev = 1): AssistantEntry {
  return { kind: "assistant", id, sessionId, rev, ts, text };
}

export function tool(id: string, sessionId: string, ts: number, name: string, state: ChatToolState, o: { agentId?: string; rev?: number } = {}): ToolEntry {
  return {
    kind: "tool",
    id,
    sessionId,
    rev: o.rev ?? 1,
    ts,
    tool: { toolUseId: id, name, state, ...(o.agentId === undefined ? {} : { agentId: o.agentId }) },
  };
}

export function status(id: string, sessionId: string, ts: number, code: ChatStatusCode): StatusEntry {
  return { kind: "status", id, sessionId, rev: 1, ts, status: { code } };
}

/**
 * A chat with `entries` in time order: loaded unless `loaded: false` (live items of a chat whose first page has not
 * come), with where its pages back stand.
 */
export function chat(
  entries: readonly ChatEntry[],
  o: { loaded?: boolean; hasMoreBefore?: boolean; backCursor?: string } = {},
): SessionChat {
  const merged = new SessionChat({ loaded: true }).upsertAll(entries);
  return new SessionChat({
    entries: merged.entries,
    loaded: o.loaded ?? true,
    hasMoreBefore: o.hasMoreBefore ?? false,
    ...(o.backCursor === undefined ? {} : { backCursor: o.backCursor }),
  });
}

/**
 * The engines the handoff talks to, faked (Android's `FakeHandoffLink`): what was sent, and to which engine
 * (undefined: every one), and what another device sends.
 */
export class FakeHandoffLink implements HandoffLink {
  connected: boolean;
  readonly sent: HandoffMessage[] = [];
  /** The engine each frame of {@link sent} went to; undefined for every engine. */
  readonly sentTo: (string | undefined)[] = [];
  private listener: ((frame: HandoffMessage, from?: string) => void) | null = null;

  constructor(connected = true) {
    this.connected = connected;
  }

  send(frame: HandoffMessage, to?: string): boolean {
    if (!this.connected) return false;
    this.sent.push(frame);
    this.sentTo.push(to);
    return true;
  }

  subscribe(onFrame: (frame: HandoffMessage, from?: string) => void): () => void {
    this.listener = onFrame;
    return () => {
      this.listener = null;
    };
  }

  /** Another device sends `frame`, through engine `from`. */
  receive(frame: HandoffMessage, from?: string): void {
    this.listener?.(frame, from);
  }
}

/** A feature's store in memory (the app keeps it in `store/<feature>.json`). */
export class MemoryStore implements FeatureStore {
  readonly values = new Map<string, StoredValue>();

  constructor(values: Readonly<Record<string, StoredValue>> = {}) {
    for (const [key, value] of Object.entries(values)) this.values.set(key, value);
  }

  get<T extends StoredValue>(key: string): T | undefined {
    return this.values.get(key) as T | undefined;
  }

  set(key: string, value: StoredValue): void {
    this.values.set(key, value);
  }

  delete(key: string): void {
    this.values.delete(key);
  }
}
