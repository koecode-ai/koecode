import {
  type Alert,
  type AlertReply,
  type AlertReason,
  type SessionBlockReason,
  type ChatAssistant,
  type ChatHistoryResult,
  type ChatItem,
  type ChatItemKind,
  type ChatPermission,
  type ChatPermissionOutcome,
  type ChatStatus,
  type ChatStatusCode,
  type ChatTool,
  type ChatToolState,
  type ChatUser,
  type ChatUserDelivery,
  type Frame,
  KoeValue,
  type Message,
  type PendingPermission,
  type Project,
  type QueueEntry,
  type QueueEntryKind,
  type QueueSender,
  type QueueWaiting,
  type Session,
  type SessionActivity,
  type SessionChanges,
  type SessionStatus,
  type Text,
  type ToolDetail,
  frameOf,
} from "@koecode/koewire";

/**
 * `fields` without the keys whose value is undefined: KoeWire objects omit absent fields, and the types say so
 * (`exactOptionalPropertyTypes`), so a builder passes its optional parameters through this.
 */
export function defined<T extends object>(fields: { [K in keyof T]: T[K] | undefined }): T {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(fields)) if (value !== undefined) out[key] = value;
  return out as T;
}

/**
 * Builders of KoeWire objects for the tests of every package and the fake engine: one way to build a session
 * or a project, so a change of the schema is fixed once (Android's `connection.testing.KoeWireFixtures`).
 */
export const KoeWireFixtures = {
  /** An agent session, in folder `~/<name>` unless `path` says, with what a test usually varies. */
  session(
    id: string,
    o: {
      rev?: number;
      name?: string;
      projectId?: string | undefined;
      status?: SessionStatus;
      activity?: SessionActivity;
      pending?: PendingPermission | undefined;
      awaitingSince?: number | undefined;
      sortOrder?: number;
      path?: string;
      fullPath?: string;
    } = {},
  ): Session {
    const name = o.name ?? id;
    return defined<Session>({
      id,
      rev: o.rev ?? 1,
      name,
      kind: "agent",
      projectId: o.projectId,
      path: o.path ?? `~/${name}`,
      fullPath: o.fullPath ?? `/Users/dev/${name}`,
      sortOrder: o.sortOrder ?? 0,
      isOrchestrator: false,
      status: o.status ?? "running",
      activity: o.activity ?? "idle",
      activeSubagentIds: [],
      pendingPermission: o.pending,
      awaitingReplySince: o.awaitingSince,
      holdingPeerMessage: false,
    } as { [K in keyof Session]: Session[K] | undefined });
  },

  /** A prompt the agent waits on, its message `words` as the engine sends a CLI's own. */
  permission(tool: string, toolUseId: string | undefined, words: string, allowAlways: boolean): PendingPermission {
    return defined<PendingPermission>({
      requestId: requestIdOf(toolUseId ?? tool),
      toolUseId,
      tool,
      message: KoeWireFixtures.permissionMessage(words),
      allowAlways,
      question: undefined,
    });
  },

  /** `PendingPermission.message` with `words`: the code `permission_message`, whose English is the words. */
  permissionMessage(words: string): Text {
    return { code: "permission_message", args: new Map([["message", KoeValue.str(words)]]), text: words };
  },

  /** A project with a folder icon. */
  project(id: string, o: { rev?: number; name?: string; color?: string } = {}): Project {
    return { id, rev: o.rev ?? 1, name: o.name ?? id, color: o.color ?? "#E8743B", icon: "folder" };
  },

  /**
   * An engine's alert: a permission of session `sessionId` unless said, its title the name as it
   * is (`push_title`) and its body a catalog code with its arguments and its English text.
   */
  alert(
    id: string,
    o: {
      reason?: AlertReason;
      blockReason?: SessionBlockReason;
      title?: string;
      body?: Text;
      since?: number;
      sessionId?: string;
      planId?: string;
      projectId?: string;
      decisionId?: string;
      /** How it is answered from the notification; absent, it only opens. */
      reply?: AlertReply;
    } = {},
  ): Alert {
    const title = o.title ?? "web main";
    return defined<Alert>({
      id,
      family: o.reason === "turn_ended" || o.reason === "plan_finished" || o.reason === "koe_message" ? "informs_you" : o.reason === "escalation" ? "escalation" : "needs_you",
      reason: o.reason ?? "permission",
      blockReason: o.blockReason,
      title: { code: "push_title", args: new Map([["title", KoeValue.str(title)]]), text: title },
      body: o.body ?? { code: "alert_permission", args: new Map([["request", KoeValue.str("Bash: rm -rf build/")]]), text: "Asks for permission: Bash: rm -rf build/" },
      since: o.since ?? 1_000,
      sessionId: o.sessionId,
      planId: o.planId,
      decisionId: o.decisionId,
      projectId: o.projectId,
      reply: o.reply,
    });
  },
};

/** The request the builders give the call `toolUseId`. */
export const requestIdOf = (toolUseId: string): string => `request-${toolUseId}`;

const S1 = "6f9619ff-8b86-d011-b42d-00c04fc964ff";
const S2 = "1b4e28ba-2fa1-11d2-883f-0016d3cca427";
const P1 = "c56a4180-65aa-42ec-a945-5fd21dec0538";

let nextSeq = 1000;

/** Small builders of KoeWire frames for the state tests (Android's `KoeWireBuilders.kt`). */
export const KoeWire = {
  S1,
  S2,
  P1,

  /** A frame of `message` with the next `seq`. */
  event(message: Message, seq: number = ++nextSeq): Frame {
    return frameOf(message, seq);
  },

  session(
    o: {
      id?: string;
      rev?: number;
      name?: string;
      /** `null`: a session outside any project. */
      projectId?: string | null;
      status?: SessionStatus;
      activity?: SessionActivity;
      sortOrder?: number;
    } = {},
  ): Session {
    return KoeWireFixtures.session(o.id ?? S1, {
      rev: o.rev ?? 1,
      name: o.name ?? "koecode",
      projectId: o.projectId === null ? undefined : (o.projectId ?? P1),
      status: o.status ?? "running",
      activity: o.activity ?? "idle",
      sortOrder: o.sortOrder ?? 0,
    });
  },

  project(o: { id?: string; rev?: number; name?: string } = {}): Project {
    return KoeWireFixtures.project(o.id ?? P1, { rev: o.rev ?? 1, name: o.name ?? "KoeCode" });
  },

  upsert(session: Session): Frame {
    return KoeWire.event({ type: "session.upsert", session });
  },

  patch(rev: number, changes: SessionChanges, o: { unset?: readonly string[]; sessionId?: string; seq?: number } = {}): Frame {
    const message = defined<Extract<Message, { type: "session.patch" }>>({
      type: "session.patch",
      sessionId: o.sessionId ?? S1,
      rev,
      changes,
      unset: o.unset,
    });
    return o.seq === undefined ? KoeWire.event(message) : KoeWire.event(message, o.seq);
  },

  removed(sessionId: string): Frame {
    return KoeWire.event({ type: "session.removed", sessionId });
  },

  /** «Lo que te espera» changed: the whole new list (`waiting.changed`). */
  waitingChanged(alerts: readonly Alert[]): Frame {
    return KoeWire.event({ type: "waiting.changed", alerts });
  },

  /** The engine publishes `alert`, new or changed (`alert.upsert`). */
  alertUpsert(alert: Alert): Frame {
    return KoeWire.event({ type: "alert.upsert", alert });
  },

  /** The engine withdraws alert `alertId` (`alert.removed`). */
  alertRemoved(alertId: string): Frame {
    return KoeWire.event({ type: "alert.removed", alertId });
  },

  /** One message waiting for a session: another session's, waiting behind the others, unless said. */
  queueEntry(
    id: string,
    o: { sender?: QueueSender; kind?: QueueEntryKind; queuedAt?: number; excerpt?: string; waiting?: QueueWaiting } = {},
  ): QueueEntry {
    return defined<QueueEntry>({
      id,
      sender: o.sender ?? { kind: "session", sessionId: S2, name: "lighthouse api" },
      kind: o.kind ?? "session",
      queuedAt: o.queuedAt ?? 1_764_362_040_000,
      excerpt: o.excerpt ?? `Message ${id}`,
      waiting: o.waiting ?? "behind",
    });
  },

  /** `session.queue_changed`: the whole queue of `sessionId` (S1 unless said). */
  queueChanged(entries: readonly QueueEntry[], o: { sessionId?: string; seq?: number } = {}): Frame {
    const message: Message = { type: "session.queue_changed", sessionId: o.sessionId ?? S1, entries };
    return o.seq === undefined ? KoeWire.event(message) : KoeWire.event(message, o.seq);
  },

  item(
    id: string,
    rev: number,
    ts: number,
    kind: ChatItemKind,
    o: {
      sessionId?: string;
      user?: ChatUser;
      assistant?: ChatAssistant;
      tool?: ChatTool;
      permission?: ChatPermission;
      status?: ChatStatus;
    } = {},
  ): ChatItem {
    return defined<ChatItem>({
      id,
      sessionId: o.sessionId ?? S1,
      rev,
      ts,
      kind,
      user: o.user,
      assistant: o.assistant,
      tool: o.tool,
      subagent: undefined,
      peer: undefined,
      permission: o.permission,
      files: undefined,
      status: o.status,
      error: undefined,
    });
  },

  chat(item: ChatItem): Frame {
    return KoeWire.event({ type: "chat.upsert", item });
  },

  userItem(id: string, ts: number, text: string, o: { delivery?: ChatUserDelivery; rev?: number; sessionId?: string } = {}): ChatItem {
    return KoeWire.item(id, o.rev ?? 1, ts, "user", {
      user: { text, voice: false, delivery: o.delivery ?? "received" },
      ...(o.sessionId === undefined ? {} : { sessionId: o.sessionId }),
    });
  },

  assistantItem(id: string, ts: number, text: string, o: { rev?: number; sessionId?: string } = {}): ChatItem {
    return KoeWire.item(id, o.rev ?? 1, ts, "assistant", {
      assistant: { text },
      ...(o.sessionId === undefined ? {} : { sessionId: o.sessionId }),
    });
  },

  toolItem(id: string, ts: number, state: ChatToolState, rev: number, detail?: ToolDetail): ChatItem {
    return KoeWire.item(id, rev, ts, "tool", {
      tool: defined<ChatTool>({
        toolUseId: id,
        name: "Bash",
        agentId: undefined,
        input: new Map([["command", KoeValue.str("go test ./...")]]),
        state,
        detail,
        diff: undefined,
      }),
    });
  },

  permissionItem(toolUseId: string, ts: number, rev: number, outcome?: ChatPermissionOutcome): ChatItem {
    return KoeWire.item(`perm-${toolUseId}`, rev, ts, "permission", {
      permission: defined<ChatPermission>({
        requestId: requestIdOf(toolUseId),
        tool: "Bash",
        message: {
          code: "permission_run",
          args: new Map([["command", KoeValue.str("rm -rf build/")]]),
          text: "Run: rm -rf build/",
        },
        toolUseId,
        outcome,
      }),
    });
  },

  statusItem(id: string, ts: number, code: ChatStatusCode): ChatItem {
    return KoeWire.item(id, 1, ts, "status", { status: { code } });
  },

  permission(toolUseId = "toolu_01ABC"): PendingPermission {
    return KoeWireFixtures.permission("Bash", toolUseId, "rm -rf build/", true);
  },
};

/** A chat page of `items` (its cursor: the last item's id, unless said). */
export function page(items: readonly ChatItem[], o: { hasMore?: boolean; cursor?: string | null } = {}): ChatHistoryResult {
  const cursor = o.cursor === null ? undefined : (o.cursor ?? items.at(-1)?.id);
  return defined<ChatHistoryResult>({ items, hasMore: o.hasMore ?? false, cursor });
}
