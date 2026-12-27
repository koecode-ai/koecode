import type {
  ChatError,
  ChatFiles,
  ChatItem,
  ChatPeer,
  ChatPermission,
  ChatPlan,
  ChatStatus,
  ChatSubagent,
  ChatThought,
  ChatTool,
} from "@koecode/koewire";

/** Where a prompt of the user is. */
export type Delivery =
  /** Written on this device, not yet accepted by the engine (queued while there is no connection). */
  | "sending"
  /** The engine has it (`received`). */
  | "received"
  /** The agent has it (`delivered`). */
  | "delivered"
  /** It could not be delivered (the engine refused it, or it expired in the outbox). */
  | "failed"
  /**
   * Cancelled before the agent saw it (`discarded`): it stays in the chat, greyed
   * and marked «Cancelado».
   */
  | "discarded";

interface Base {
  /** Stable and unique within its session (a prompt's id is the `message_id` the client gave). */
  readonly id: string;
  readonly sessionId: string;
  /** Grows with every change of the item; the highest one wins. */
  readonly rev: number;
  /** When it happened, unix-ms. */
  readonly ts: number;
}

/** A prompt of the user. Its delivery state lives here. */
export interface UserEntry extends Base {
  readonly images?: readonly import("@koecode/koewire").ChatImage[];
  readonly failureCode?: string | undefined;
  readonly pendingImages?: readonly import("@koecode/koewire").PromptImage[];
  readonly kind: "user";
  readonly text: string;
  readonly voice: boolean;
  readonly delivery: Delivery;
  readonly deviceName: string | undefined;
}

/** Text of the agent (markdown). */
export interface AssistantEntry extends Base {
  readonly kind: "assistant";
  readonly text: string;
}

/** A tool call: sent while running, then again once finished with its detail and diff. */
export interface ToolEntry extends Base {
  readonly kind: "tool";
  readonly tool: ChatTool;
}

/** A subagent (Task) and its progress. */
export interface SubagentEntry extends Base {
  readonly kind: "subagent";
  readonly subagent: ChatSubagent;
}

/** A message between sessions. */
export interface PeerEntry extends Base {
  readonly kind: "peer";
  readonly peer: ChatPeer;
}

/** A permission prompt as it stays in the chat, with its outcome once answered. */
export interface PermissionEntry extends Base {
  readonly kind: "permission";
  readonly permission: ChatPermission;
}

/** Files changed by a turn. */
export interface FilesEntry extends Base {
  readonly kind: "files";
  readonly files: ChatFiles;
}

/** A status line (`cancelled`, `compacted`, `session_started`…), localized by the app from its code. */
export interface StatusEntry extends Base {
  readonly kind: "status";
  readonly status: ChatStatus;
}

/** An error of the agent. */
export interface ErrorEntry extends Base {
  readonly kind: "error";
  readonly error: ChatError;
}

/**
 * A stretch of the main agent's thinking: reflected in the turn clock, never read aloud. Its
 * `durationMs` is absent while the stretch is open.
 */
export interface ThoughtEntry extends Base {
  readonly kind: "thought";
  readonly thought: ChatThought;
}

/**
 * The main agent's plan for its turn, its entries whole: drawn in the bar above the composer, never
 * in the thread. Each revision replaces the item's entries.
 */
export interface PlanEntry extends Base {
  readonly kind: "plan";
  readonly plan: ChatPlan;
}

/**
 * An item of a kind this app does not know yet (KoeWire enums are open): kept in its place and painted generically,
 * never dropped. `itemKind` is the kind as it came.
 */
export interface UnknownEntry extends Base {
  readonly kind: "unknown";
  readonly itemKind: string;
}

/**
 * One item of a session's chat, the app's own model of KoeWire's `ChatItem` (a tagged payload: a `kind` and
 * one optional property named after it; Android's sealed `ChatEntry`). The same model serves the live
 * chat (`chat.upsert`) and the history (`chat.history`).
 */
export type ChatEntry =
  | UserEntry
  | AssistantEntry
  | ToolEntry
  | SubagentEntry
  | PeerEntry
  | PermissionEntry
  | FilesEntry
  | StatusEntry
  | ErrorEntry
  | ThoughtEntry
  | PlanEntry
  | UnknownEntry;

export const ChatEntry = {
  /**
   * The app's entry for a KoeWire `item`: an {@link UnknownEntry} when its kind is one this app does not know (KoeWire
   * enums are open), null when the payload its kind names is missing. The only place that reads a
   * `ChatItem`'s tag.
   */
  from(item: ChatItem): ChatEntry | null {
    const base: Base = { id: item.id, sessionId: item.sessionId, rev: item.rev, ts: item.ts };
    switch (item.kind) {
      case "user":
        return item.user === undefined
          ? null
          : {
              ...base,
              kind: "user",
              text: item.user.text,
              voice: item.user.voice,
              // `received`, or a value this app does not know yet: the engine has it at least.
              delivery: item.user.delivery === "delivered" ? "delivered" : item.user.delivery === "discarded" ? "discarded" : "received",
              ...(item.user.images?.length ? { images: item.user.images } : {}),
              deviceName: item.user.deviceName,
            };
      case "assistant":
        return item.assistant === undefined ? null : { ...base, kind: "assistant", text: item.assistant.text };
      case "tool":
        return item.tool === undefined ? null : { ...base, kind: "tool", tool: item.tool };
      case "subagent":
        return item.subagent === undefined ? null : { ...base, kind: "subagent", subagent: item.subagent };
      case "peer":
        return item.peer === undefined ? null : { ...base, kind: "peer", peer: item.peer };
      case "permission":
        return item.permission === undefined ? null : { ...base, kind: "permission", permission: item.permission };
      case "files":
        return item.files === undefined ? null : { ...base, kind: "files", files: item.files };
      case "status":
        return item.status === undefined ? null : { ...base, kind: "status", status: item.status };
      case "error":
        return item.error === undefined ? null : { ...base, kind: "error", error: item.error };
      case "thought":
        return item.thought === undefined ? null : { ...base, kind: "thought", thought: item.thought };
      case "plan":
        return item.plan === undefined ? null : { ...base, kind: "plan", plan: item.plan };
      default:
        return { ...base, kind: "unknown", itemKind: String(item.kind) };
    }
  },

  /** A prompt still only held locally: written here and not yet (or never) taken by the engine. */
  isLocal(entry: ChatEntry): entry is UserEntry {
    return entry.kind === "user" && (entry.delivery === "sending" || entry.delivery === "failed");
  },
};
