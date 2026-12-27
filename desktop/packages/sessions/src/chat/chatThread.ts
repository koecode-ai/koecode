/*
 * The one rule of the chat's work thread: a session's chat entries as the blocks the chat draws. Its table of cases is
 * the common one, ../assets/chat-thread (the table and its README), which the Apple apps
 * (apple/Shared/Models/ChatThread.swift) and Android follow too; test/ChatThreadCasesTest.test.ts reads it where it is.
 * Pure: no React, no state. Blocks carry entries and data, never texts: the row models (threadRows.ts) word them.
 * `threadEntries` adds the session's pending permission to the entries when the chat has no entry of it yet, so the rule places its card as it places one that came as an entry.
 *
 * An entry without the thread's fields (an old history) comes out plain: a call without `kind` is never grouped, and one without a diff or an output never starts open.
 */
import type { AssistantEntry, ChatEntry, PermissionEntry, ToolEntry, UserEntry } from "@koe/state";
import type { ChatPermission, PermissionOption, Text } from "@koecode/koewire";

/** A block of the work thread: what one view draws. */
export type ThreadBlock =
  /** A user prompt, in its bubble. */
  | { readonly block: "user"; readonly id: string; readonly entry: UserEntry }
  /** The agent's text, without a bubble. */
  | { readonly block: "text"; readonly id: string; readonly entry: AssistantEntry }
  /** A permission waiting for the user, as a card where its call is; `call` is null when the chat does not have it. */
  | { readonly block: "permission"; readonly id: string; readonly entry: PermissionEntry; readonly call: ToolEntry | null }
  /** What the agent did between two of the others: one line per step. */
  | { readonly block: "steps"; readonly id: string; readonly steps: readonly ThreadStep[] }
  /** The end of a turn: its time and steps, or that it is still working. */
  | { readonly block: "meta"; readonly id: string; readonly meta: ThreadTurnMeta }
  /**
   * Any other entry, drawn outside the thread's cards: another session's message, Koe's, a subagent's card, a status line,
   * an error, a call blocked by the agent's automatic mode, an item of a kind this app does not know.
   */
  | { readonly block: "row"; readonly id: string; readonly entry: ChatEntry };

/** One step of the thread. */
export type ThreadStep =
  /** Consecutive reads and searches: «Leyó 3 archivos y buscó «X»». */
  | { readonly step: "group"; readonly id: string; readonly calls: readonly ToolEntry[]; readonly reads: number; readonly searches: number }
  /** One call, with the permission it asked and was answered, if any. `open`: it starts open. */
  | { readonly step: "tool"; readonly id: string; readonly call: ToolEntry; readonly permission: PermissionEntry | null; readonly open: boolean }
  /** An answered permission whose call the chat does not have. */
  | { readonly step: "permission"; readonly id: string; readonly entry: PermissionEntry };

/** The end of a turn. */
export interface ThreadTurnMeta {
  /** The time of the turn's first entry (its prompt), unix-ms. */
  readonly start: number;
  /** The time of its last entry, unix-ms. */
  readonly end: number;
  /** Its calls (also those drawn as a row or as the pending card) and its permissions without a call. */
  readonly steps: number;
  /** The turn is in course: «Trabajando · 1 min 4 s», counted from `start`. */
  readonly working: boolean;
  readonly thinking: boolean;
}

/**
 * The blocks of a chat's entries, oldest first. `working`: the session's last turn is in course (the agent works, or
 * waits for the user in the middle of the turn).
 */
export function threadBlocks(entries: readonly ChatEntry[], working: boolean): ThreadBlock[] {
  // The structured launch result can arrive after the initial card. Anchor it to
  // its call when loaded, otherwise keep the standalone card on this page.
  const calls = new Map<string, number>();
  const rows: ChatEntry[] = [];
  for (const entry of entries) {
    if (entry.kind === "tool") {
      if (entry.tool.agentId !== undefined && entry.tool.state !== "denied") continue;
      if (entry.tool.toolUseId) calls.set(entry.tool.toolUseId, rows.length);
    } else if (entry.kind === "subagent") {
      const index = calls.get(entry.subagent.toolUseId);
      if (index !== undefined) {
        rows[index] = entry;
        continue;
      }
    }
    rows.push(entry);
  }
  // A permission goes with its call when the chat has it: pending, it takes the call's place; answered, it is part of
  // the call's step.
  const callIds = new Set(rows.filter((row): row is ToolEntry => row.kind === "tool" && isCall(row)).map((call) => call.tool.toolUseId));
  const permissionOfCall = new Map<string, PermissionEntry>();
  for (const row of rows) {
    const toolUseId = row.kind === "permission" ? row.permission.toolUseId : undefined;
    if (row.kind === "permission" && toolUseId !== undefined && callIds.has(toolUseId)) permissionOfCall.set(toolUseId, row);
  }
  const turns: ChatEntry[][] = [];
  for (const row of rows) {
    const current = turns[turns.length - 1];
    if (current === undefined || startsTurn(row)) turns.push([row]);
    else current.push(row);
  }
  return turns.flatMap((turn, index) => new Turn(turn, working && index === turns.length - 1, callIds, permissionOfCall).blocks());
}

/** The id of the entry {@link threadEntries} adds for a pending permission the chat has no entry of. */
export const SESSION_PERMISSION_ENTRY_ID = "session-pending-permission";

/** The session's pending permission, as {@link threadEntries} reads it (`PermissionCard` in chatModel.ts has it). */
export interface ThreadPendingRequest {
  readonly requestId: string;
  readonly toolUseId: string | undefined;
  readonly tool: string;
  readonly message: Text;
  readonly options: readonly PermissionOption[] | undefined;
}

/**
 * The chat's entries with the session's pending permission in them (Apple's `ChatThread.rows(_:pending:)`). The session's
 * state, not the chat, says whether a permission waits: the engine sends it as an entry too, and the
 * entries are left as they are; before its entry arrives, the request goes at the end of the chat as
 * the entry the engine will send, so the rule cuts the thread there, or puts it where its call is. `sessionId` and
 * `now` fill in the added entry; its time is the chat's last, or `now` in an empty chat.
 */
export function threadEntries(entries: readonly ChatEntry[], pending: ThreadPendingRequest | null, sessionId: string, now: number): readonly ChatEntry[] {
  // Saving can fail before the engine has image ids. Its following error
  // distinguishes this from a turn cancelled by the user.
  if (entries.some(row => row.kind === "user" && row.delivery === "discarded")) {
    entries = entries.map((row, i) => {
      const next = entries[i+1];
      if (row.kind !== "user" || row.delivery !== "discarded" || next?.kind !== "error") return row;
      const code = next.error.message.code;
      return code.startsWith("session_image_") ? {...row, failureCode:code} : row;
    });
  }
  if (pending === null) return entries;
  const hasEntry = entries.some((entry) => entry.kind === "permission" && isPending(entry) && entry.permission.requestId === pending.requestId);
  if (hasEntry) return entries;
  const permission: ChatPermission = {
    requestId: pending.requestId,
    tool: pending.tool,
    message: pending.message,
    ...(pending.toolUseId === undefined ? {} : { toolUseId: pending.toolUseId }),
    ...(pending.options === undefined ? {} : { options: pending.options }),
  };
  const entry: PermissionEntry = { id: SESSION_PERMISSION_ENTRY_ID, sessionId, rev: 0, ts: entries[entries.length - 1]?.ts ?? now, kind: "permission", permission };
  return [...entries, entry];
}

/**
 * The block the session's pending permission card goes in (Apple's `ChatThread.cardBlockId`): the last pending one while
 * the session waits on a permission (`waiting`). Another pending block is an entry whose answer is on its way, and draws
 * nothing until it comes back answered, as its call's step with the option chosen.
 */
export function permissionCardBlockId(blocks: readonly ThreadBlock[], waiting: boolean): string | null {
  if (!waiting) return null;
  for (let index = blocks.length - 1; index >= 0; index -= 1) {
    const block = blocks[index];
    if (block?.block === "permission") return block.id;
  }
  return null;
}

/** A user prompt, or a message from another session that the agent answers in a turn of its own (not a subagent's report). */
export function startsTurn(row: ChatEntry): boolean {
  if (row.kind === "user") return true;
  if (row.kind === "peer") return !row.peer.outgoing && row.peer.peerKind !== "subagent";
  return false;
}

/** A call of the main agent drawn as a step: not one blocked by the agent's automatic mode, which keeps its row and reason. */
function isCall(row: ToolEntry): boolean {
  const reason = row.tool.denialReason;
  return !(row.tool.state === "denied" && reason !== undefined && reason.trim() !== "");
}

/** A permission without its outcome waits for the user. */
function isPending(permission: PermissionEntry): boolean {
  return permission.permission.outcome === undefined;
}

export function visibleOutput(call: ToolEntry): string | null {
  const text = call.tool.output?.text;
  return text?.trim() ? text : null;
}

/** The call finished without doing its work. */
function hasFailed(call: ToolEntry): boolean {
  return call.tool.state === "failed" || call.tool.state === "denied";
}

/** One turn's blocks. */
class Turn {
  private readonly out: ThreadBlock[] = [];
  private steps: ThreadStep[] = [];
  private stepCount = 0;
  private hasAgent = false;
  private waits = false;
  private thinking = false;
  private readonly rows: readonly ChatEntry[];
  private readonly inCourse: boolean;
  private readonly callIds: ReadonlySet<string>;
  private readonly permissionOfCall: ReadonlyMap<string, PermissionEntry>;

  constructor(rows: readonly ChatEntry[], inCourse: boolean, callIds: ReadonlySet<string>, permissionOfCall: ReadonlyMap<string, PermissionEntry>) {
    this.rows = rows;
    this.inCourse = inCourse;
    this.callIds = callIds;
    this.permissionOfCall = permissionOfCall;
  }

  blocks(): ThreadBlock[] {
    for (const row of this.rows) this.add(row);
    this.flush();
    const first = this.rows[0];
    const last = this.rows[this.rows.length - 1];
    // While the turn waits on a permission, the card is what the user sees.
    if (first !== undefined && last !== undefined && ((this.inCourse && !this.waits) || (!this.inCourse && this.hasAgent))) {
      this.out.push({ block: "meta", id: `meta-${first.id}`, meta: { start: first.ts, end: last.ts, steps: this.stepCount, working: this.inCourse, thinking: this.inCourse && this.thinking } });
    }
    return this.out;
  }

  private flush(): void {
    const first = this.steps[0];
    if (first === undefined) return;
    this.out.push({ block: "steps", id: `steps-${first.id}`, steps: this.steps });
    this.steps = [];
  }

  private cut(block: ThreadBlock): void {
    this.flush();
    this.out.push(block);
  }

  private add(row: ChatEntry): void {
    switch (row.kind) {
      case "user":
        this.cut({ block: "user", id: row.id, entry: row });
        return;
      case "assistant":
        this.hasAgent = true;
        this.cut({ block: "text", id: row.id, entry: row });
        return;
      case "thought":
        this.hasAgent = true;
        this.thinking = row.thought.durationMs === undefined;
        return;
      case "plan":
        // The plan is the bar above the composer.
        return;
      case "files":
        return;
      case "permission":
        this.addPermission(row);
        return;
      case "tool":
        if (isCall(row)) {
          this.addCall(row);
        } else {
          this.hasAgent = true;
          this.stepCount += 1;
          this.cut({ block: "row", id: row.id, entry: row });
        }
        return;
      default:
        this.cut({ block: "row", id: row.id, entry: row });
    }
  }

  private addPermission(row: PermissionEntry): void {
    // With its call, it is drawn where the call is.
    const toolUseId = row.permission.toolUseId;
    if (toolUseId !== undefined && this.callIds.has(toolUseId)) return;
    this.hasAgent = true;
    this.stepCount += 1;
    if (isPending(row)) {
      this.waits = true;
      this.cut({ block: "permission", id: row.id, entry: row, call: null });
    } else {
      this.steps.push({ step: "permission", id: row.id, entry: row });
    }
  }

  private addCall(row: ToolEntry): void {
    this.hasAgent = true;
    this.stepCount += 1;
    const permission = this.permissionOfCall.get(row.tool.toolUseId) ?? null;
    if (permission !== null && isPending(permission)) {
      this.waits = true;
      this.cut({ block: "permission", id: permission.id, entry: permission, call: row });
      return;
    }
    if (permission === null && groups(row)) {
      const last = this.steps[this.steps.length - 1];
      const search = row.tool.kind === "search" ? 1 : 0;
      if (last?.step === "group") {
        this.steps[this.steps.length - 1] = { ...last, calls: [...last.calls, row], reads: last.reads + 1 - search, searches: last.searches + search };
      } else {
        this.steps.push({ step: "group", id: `group-${row.id}`, calls: [row], reads: 1 - search, searches: search });
      }
      return;
    }
    this.steps.push({ step: "tool", id: row.id, call: row, permission, open: Turn.opens(row) });
  }

  /**
   * Everything starts folded with its counts in sight: only a call that failed starts open, on its output. Nothing
   * to show, nothing to open.
   */
  private static opens(row: ToolEntry): boolean {
    return hasFailed(row) && visibleOutput(row) !== null;
  }
}

/** Reads and searches that did not fail join their neighbours; a call without `kind` never. */
function groups(row: ToolEntry): boolean {
  const kind = row.tool.kind;
  if (kind !== "read" && kind !== "search") return false;
  return !hasFailed(row);
}
