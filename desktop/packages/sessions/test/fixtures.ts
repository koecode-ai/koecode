/*
 * Plain builders of the state for this package's tests: engines, projects, sessions and their prompts (Android's
 * `TestFixtures.kt`). Sessions come from `KoeWireFixtures` of @koe/testing, shared with the other packages' tests.
 */
import { KoeWireFixtures, requestIdOf } from "@koe/testing";
import { type ConnectionRole, EngineState, type EngineStatus, EngineView, type SessionChat } from "@koe/state";
import type { HostState } from "@koe/koewire-client";
import type {
  PendingPermission,
  Project,
  QuestionItem,
  Session,
  SessionActivity,
  SessionStatus,
  TurnOrigin,
} from "@koecode/koewire";
import { ASK_USER_QUESTION_TOOL } from "@koe/state";

export const P1 = "p1";
export const P2 = "p2";

export function project(id: string, name: string): Project {
  return KoeWireFixtures.project(id, { name, color: "blue" });
}

export function session(
  id: string,
  o: {
    name?: string;
    /** `null`: outside any project. */
    projectId?: string | null;
    status?: SessionStatus;
    activity?: SessionActivity;
    pending?: PendingPermission;
    awaitingSince?: number;
    sortOrder?: number;
    turnOrigin?: TurnOrigin;
    holdingPeerMessage?: boolean;
    activeSubagentIds?: readonly string[];
  } = {},
): Session {
  const base = KoeWireFixtures.session(id, {
    name: o.name ?? id,
    projectId: o.projectId === null ? undefined : (o.projectId ?? P1),
    status: o.status ?? "running",
    activity: o.activity ?? "idle",
    pending: o.pending,
    awaitingSince: o.awaitingSince,
    sortOrder: o.sortOrder ?? 0,
  });
  return {
    ...base,
    ...(o.turnOrigin === undefined ? {} : { turnOrigin: o.turnOrigin }),
    holdingPeerMessage: o.holdingPeerMessage ?? false,
    activeSubagentIds: o.activeSubagentIds ?? [],
  };
}

/** A permission prompt. */
export function permission(o: { tool?: string; toolUseId?: string; message?: string; allowAlways?: boolean } = {}): PendingPermission {
  return KoeWireFixtures.permission(o.tool ?? "Bash", o.toolUseId ?? "toolu_1", o.message ?? "rm -rf build/", o.allowAlways ?? true);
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

const CONNECTED: HostState = { kind: "connected", host: "host", transport: "tcp", info: {} as never };
const CONNECTING: HostState = { kind: "connecting" };

/**
 * An engine as the screens see it. Its connection's role is `device` (a remote engine's, which may call every
 * method these tests use), as of a `welcome`; `role: null` for an engine that never gave one.
 */
export function engine(
  id: string,
  o: {
    name?: string;
    status?: EngineStatus;
    projects?: readonly Project[];
    sessions?: readonly Session[];
    chats?: ReadonlyMap<string, SessionChat>;
    loaded?: boolean;
    role?: ConnectionRole | null;
  } = {},
): EngineView {
  const status = o.status ?? "connected";
  const loaded = o.loaded ?? true;
  const state = new EngineState(id, {
    projects: new Map((o.projects ?? [project(P1, "KoeCode")]).map((p) => [p.id, p])),
    sessions: new Map((o.sessions ?? []).map((s) => [s.id, s])),
    chats: o.chats ?? new Map(),
    sessionsSeq: loaded ? 1 : null,
    sessionsCurrent: loaded,
    role: o.role === null ? undefined : (o.role ?? "device"),
  });
  return new EngineView(id, o.name ?? id, "remote", status, status === "connected" ? CONNECTED : CONNECTING, state);
}
