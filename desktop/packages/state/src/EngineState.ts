import { type MethodRef, offers, opensTunnels, patched } from "@koe/koewire-client";
import type {
  Capability,
  ChatHistoryResult,
  ChatItem,
  Frame,
  MachineKind,
  Project,
  ProjectListResult,
  Session,
  SessionListResult,
  SessionPatch,
} from "@koecode/koewire";
import { ChatEntry, type Delivery, type UserEntry } from "./chat/ChatEntry";
import { type HistoryDirection, SessionChat } from "./chat/SessionChat";
import { type HeldEntry, type HeldListKind, type HeldLists } from "./HeldList";
import { type ConnectionRole, roleMayCall } from "./ConnectionRole";
import type { SessionRef } from "./SessionRef";

interface Fields {
  /** By id, in the order the engine gave them. */
  readonly projects: ReadonlyMap<string, Project>;
  /** By id, in the order the engine gave them. */
  readonly sessions: ReadonlyMap<string, Session>;
  /** The chats this app holds, by session id; a session's chat is loaded when it opens. */
  readonly chats: ReadonlyMap<string, SessionChat>;
  /** What the engine announced (`welcome.capabilities`). */
  readonly capabilities: ReadonlySet<Capability>;
  /**
   * The role of this app's connection to the engine (`connectionRole`), as of its last `welcome`:
   * kept while the engine is not connected. Undefined until the engine's first `welcome`.
   */
  readonly role: ConnectionRole | undefined;
  /**
   * The kind of computer the engine runs on (`EngineInfo.machine`), as of its last `welcome`: kept while the engine is
   * not connected. Undefined until then, and from an engine that cannot tell.
   */
  readonly machine: MachineKind | undefined;
  /** The `seq` of the last `session.list`: session events at or below it are already in it. Null before any. */
  readonly sessionsSeq: number | null;
  /** The `seq` of the last `project.list`: project events at or below it are already in it. Null before any. */
  readonly projectsSeq: number | null;
  /**
   * The sessions must be loaded again with `session.list`: a `session.patch` skipped a `rev`, or named a
   * session this state does not know. Cleared by the next {@link EngineState.withSessionList}.
   */
  readonly needsSessionList: boolean;
  /**
   * The sessions were loaded on the current connection: false from the moment the engine is not connected
   * until the next {@link EngineState.withSessionList}. Until then `sessions` are the ones from before the
   * drop, and what acts on a session's prompt must not trust them.
   */
  readonly sessionsCurrent: boolean;
  /** The lists a screen loaded, by kind and key; their events keep them current. */
  readonly held: HeldLists;
  /**
   * This device as the engine names it where a terminal is open (`welcome.terminal_device`), as of its last `welcome`:
   * kept while the engine is not connected. Undefined until then.
   */
  readonly terminalDevice: string | undefined;
  /**
   * The user's Chat (`false`) or Terminal (`true`) on this device, by session id, while the engine does not say the
   * same yet ({@link showsAgentTerminal}).
   */
  readonly agentTerminalChoices: ReadonlyMap<string, boolean>;
  /**
   * The sessions the user just opened on this device, while its engine has not said whether it shows them in their
   * terminal (`session.open_view`, {@link isDecidingAgentView}).
   */
  readonly openingViews: ReadonlySet<string>;
}

const NO_CHOICES: ReadonlyMap<string, boolean> = new Map();
const NO_VIEWS: ReadonlySet<string> = new Set();

/**
 * What the app knows about one engine (Android's `EngineState`): its projects, its sessions as KoeWire
 * `Session`s, the chats loaded so far, the lists a screen loaded and the engine's capabilities.
 * Immutable: every change is a new value, made by the pure reducers below,
 * `(EngineState, KoeWire event) → EngineState`; a reducer that changes nothing returns the same value.
 */
export class EngineState implements Fields {
  readonly engineId: string;
  readonly projects: ReadonlyMap<string, Project>;
  readonly sessions: ReadonlyMap<string, Session>;
  readonly chats: ReadonlyMap<string, SessionChat>;
  readonly capabilities: ReadonlySet<Capability>;
  readonly role: ConnectionRole | undefined;
  readonly machine: MachineKind | undefined;
  readonly sessionsSeq: number | null;
  readonly projectsSeq: number | null;
  readonly needsSessionList: boolean;
  readonly sessionsCurrent: boolean;
  readonly held: HeldLists;
  readonly terminalDevice: string | undefined;
  readonly agentTerminalChoices: ReadonlyMap<string, boolean>;
  readonly openingViews: ReadonlySet<string>;

  constructor(engineId: string, fields: Partial<Fields> = {}) {
    this.engineId = engineId;
    this.projects = fields.projects ?? new Map();
    this.sessions = fields.sessions ?? new Map();
    this.chats = fields.chats ?? new Map();
    this.capabilities = fields.capabilities ?? new Set();
    this.role = fields.role;
    this.machine = fields.machine;
    this.sessionsSeq = fields.sessionsSeq ?? null;
    this.projectsSeq = fields.projectsSeq ?? null;
    this.needsSessionList = fields.needsSessionList ?? false;
    this.sessionsCurrent = fields.sessionsCurrent ?? false;
    this.held = fields.held ?? new Map();
    this.terminalDevice = fields.terminalDevice;
    this.agentTerminalChoices = fields.agentTerminalChoices ?? NO_CHOICES;
    this.openingViews = fields.openingViews ?? NO_VIEWS;
  }

  /** This state with `changes`. */
  copy(changes: Partial<Fields>): EngineState {
    const fields: Fields = {
      projects: this.projects,
      sessions: this.sessions,
      chats: this.chats,
      capabilities: this.capabilities,
      role: this.role,
      machine: this.machine,
      sessionsSeq: this.sessionsSeq,
      projectsSeq: this.projectsSeq,
      needsSessionList: this.needsSessionList,
      sessionsCurrent: this.sessionsCurrent,
      held: this.held,
      terminalDevice: this.terminalDevice,
      agentTerminalChoices: this.agentTerminalChoices,
      openingViews: this.openingViews,
      ...changes,
    };
    const next = new EngineState(this.engineId, fields);
    const agentTerminalChoices = next.settledChoices(changes);
    const openingViews = next.settledOpenings(changes);
    if (agentTerminalChoices === next.agentTerminalChoices && openingViews === next.openingViews) return next;
    return new EngineState(this.engineId, { ...fields, agentTerminalChoices, openingViews });
  }

  /** The first `session.list` arrived. */
  get sessionsLoaded(): boolean {
    return this.sessionsSeq !== null;
  }

  /** Every list a screen loaded, of any kind: loaded again with the sessions. */
  get heldLists(): HeldEntry[] {
    return [...this.held.values()].flatMap((lists) => [...lists.values()]);
  }

  /** The held lists an event left to be loaded again ({@link HeldListKind.stale}). */
  get staleLists(): HeldEntry[] {
    return this.heldLists.filter((entry) => entry.kind.stale?.(entry.list) === true);
  }

  /** The list of `kind` for `key`, once a screen loaded it. */
  heldList<Key, List>(kind: HeldListKind<Key, unknown, unknown, List>, key: Key): List | undefined {
    return this.held.get(kind.id)?.get(kind.keyOf(key))?.list as List | undefined;
  }

  /** The chat of `sessionId` held so far (empty and not loaded when none). */
  chat(sessionId: string): SessionChat {
    return this.chats.get(sessionId) ?? SessionChat.EMPTY;
  }

  /** `sessionId` on this engine, as the rest of the app names it. */
  ref(sessionId: string): SessionRef {
    return { engineId: this.engineId, sessionId };
  }

  // --- Events --------------------------------------------------------------------------------------

  /**
   * `frame` applied: `session.upsert` / `.patch` / `.removed`, `project.upsert` / `.removed` and
   * `chat.upsert` here, and whatever each held list's kind does with it ({@link HeldListKind.reduce}).
   * Any other frame, an unknown one, or one that failed to decode changes nothing.
   */
  reduce(frame: Frame): EngineState {
    if (frame.decodeError !== undefined) return this;
    return this.reduceCore(frame).reduceHeld(frame);
  }

  /** Every frame of `frames`, in order. */
  reduceAll(frames: Iterable<Frame>): EngineState {
    let state: EngineState = this;
    for (const frame of frames) state = state.reduce(frame);
    return state;
  }

  private reduceCore(frame: Frame): EngineState {
    const message = frame.message;
    switch (message.type) {
      case "session.upsert":
        return this.sessionEventIsOld(frame.seq) ? this : this.upsertSession(message.session);
      case "session.patch":
        return this.sessionEventIsOld(frame.seq) ? this : this.patchSession(message);
      case "session.removed":
        return this.sessionEventIsOld(frame.seq) ? this : this.removeSession(message.sessionId);
      case "project.upsert":
        return this.projectEventIsOld(frame.seq) ? this : this.upsertProject(message.project);
      case "project.removed":
        return this.projectEventIsOld(frame.seq) ? this : this.removeProject(message.projectId);
      case "chat.upsert": {
        const entry = ChatEntry.from(message.item);
        return entry === null ? this : this.upsertChat(entry);
      }
      default:
        return this;
    }
  }

  /** The event offered to every held list whose kind reduces events and that does not have it yet. */
  private reduceHeld(frame: Frame): EngineState {
    let held: Map<string, ReadonlyMap<string, HeldEntry>> | null = null;
    for (const [kindId, lists] of this.held) {
      let changed: Map<string, HeldEntry> | null = null;
      for (const [key, entry] of lists) {
        if (entry.kind.reduce === undefined) continue;
        if (frame.seq !== undefined && frame.seq <= entry.asOfSeq) continue;
        const next = entry.kind.reduce(entry.list, frame, entry.key);
        if (next === null || next === entry.list) continue;
        changed ??= new Map(lists);
        changed.set(key, { ...entry, list: next });
      }
      if (changed === null) continue;
      held ??= new Map(this.held);
      held.set(kindId, changed);
    }
    return held === null ? this : this.copy({ held });
  }

  private sessionEventIsOld(seq: number | undefined): boolean {
    return seq !== undefined && this.sessionsSeq !== null && seq <= this.sessionsSeq;
  }

  private projectEventIsOld(seq: number | undefined): boolean {
    return seq !== undefined && this.projectsSeq !== null && seq <= this.projectsSeq;
  }

  /** `session.upsert`: the whole session, kept when its `rev` is higher than the copy held. */
  private upsertSession(session: Session): EngineState {
    const current = this.sessions.get(session.id);
    if (current !== undefined && session.rev <= current.rev) return this;
    return this.copy({ sessions: new Map(this.sessions).set(session.id, session) });
  }

  /**
   * `session.patch`: applied only when its `rev` is the next one after the copy held. An older or equal
   * one was already applied; a later one means a patch was missed, and an unknown session means the list
   * is behind: both ask for `session.list` ({@link needsSessionList}) and leave the session as it is.
   */
  private patchSession(patch: SessionPatch): EngineState {
    const current = this.sessions.get(patch.sessionId);
    if (current === undefined) return this.copy({ needsSessionList: true });
    if (patch.rev <= current.rev) return this;
    if (patch.rev !== current.rev + 1) return this.copy({ needsSessionList: true });
    return this.copy({ sessions: new Map(this.sessions).set(current.id, patched(current, patch.rev, patch.changes, patch.unset)) });
  }

  private removeSession(sessionId: string): EngineState {
    const sessions = new Map(this.sessions);
    sessions.delete(sessionId);
    const chats = new Map(this.chats);
    chats.delete(sessionId);
    return this.copy({ sessions, chats });
  }

  private upsertProject(project: Project): EngineState {
    const current = this.projects.get(project.id);
    if (current !== undefined && project.rev <= current.rev) return this;
    return this.copy({ projects: new Map(this.projects).set(project.id, project) });
  }

  private removeProject(projectId: string): EngineState {
    const projects = new Map(this.projects);
    projects.delete(projectId);
    return this.copy({ projects });
  }

  private upsertChat(entry: ChatEntry): EngineState {
    const chat = this.chat(entry.sessionId);
    const next = chat.upsert(entry);
    return next === chat ? this : this.copy({ chats: new Map(this.chats).set(entry.sessionId, next) });
  }

  // --- Results of the loading calls ----------------------------------------------------------------

  /**
   * The result of `session.list`: the sessions as of `asOfSeq`, replacing the ones held. The chats of
   * sessions that are gone are dropped.
   */
  withSessionList(result: SessionListResult, asOfSeq: number): EngineState {
    const loaded = new Map(result.sessions.map((session) => [session.id, session]));
    return this.copy({
      sessions: loaded,
      chats: new Map([...this.chats].filter(([id]) => loaded.has(id))),
      sessionsSeq: asOfSeq,
      needsSessionList: false,
      sessionsCurrent: true,
    });
  }

  /** The result of `project.list`: the projects as of `asOfSeq`. */
  withProjectList(result: ProjectListResult, asOfSeq: number): EngineState {
    return this.copy({ projects: new Map(result.projects.map((project) => [project.id, project])), projectsSeq: asOfSeq });
  }

  /** The result of `kind`'s loading call for `key`: that list as the engine has it at `asOfSeq`, the first page's. */
  withHeldList<Key, Result>(kind: HeldListKind<Key, any, Result>, key: Key, result: Result, asOfSeq: number, pages: readonly Result[] = []): EngineState {
    let list = kind.fromResult(result, key);
    for (const page of pages) list = kind.pages?.add(list, page) ?? list;
    const held = new Map(this.held);
    held.set(kind.id, new Map(held.get(kind.id)).set(kind.keyOf(key), { kind, key, list, asOfSeq }));
    return this.copy({ held });
  }

  /** The list of `kind` for `key` is no longer held (its screen closed for good): it stops being reloaded. */
  withoutHeldList<Key>(kind: HeldListKind<Key>, key: Key): EngineState {
    const lists = this.held.get(kind.id);
    if (lists === undefined || !lists.has(kind.keyOf(key))) return this;
    const left = new Map(lists);
    left.delete(kind.keyOf(key));
    const held = new Map(this.held);
    if (left.size === 0) held.delete(kind.id);
    else held.set(kind.id, left);
    return this.copy({ held });
  }

  /** `entry` is being loaded again: no longer in {@link staleLists}, whatever the load's outcome (the next event marks it again). */
  withReloading(entry: HeldEntry): EngineState {
    const current = this.held.get(entry.kind.id)?.get(entry.kind.keyOf(entry.key));
    if (current === undefined || entry.kind.reloading === undefined) return this;
    const list = entry.kind.reloading(current.list);
    if (list === current.list) return this;
    const held = new Map(this.held);
    held.set(entry.kind.id, new Map(held.get(entry.kind.id)).set(entry.kind.keyOf(entry.key), { ...current, list }));
    return this.copy({ held });
  }

  /** A page of `chat.history` for `sessionId`, asked `direction`. */
  withHistory(sessionId: string, direction: HistoryDirection, page: ChatHistoryResult): EngineState {
    if (page.reset) return this.withChatReloaded(sessionId, page);
    return this.copy({ chats: new Map(this.chats).set(sessionId, this.chat(sessionId).withPage(direction, page)) });
  }

  /** An item of a chat held here, whole (`chat.item`). */
  withWholeItem(item: ChatItem): EngineState {
    const chat = this.chats.get(item.sessionId);
    const entry = ChatEntry.from(item);
    if (chat === undefined || entry === null) return this;
    return this.copy({ chats: new Map(this.chats).set(item.sessionId, chat.withWhole(entry)) });
  }

  /** `sessionId`'s chat loaded again from its newest `page`, replacing what was held but its local prompts ({@link SessionChat.reloaded}). */
  withChatReloaded(sessionId: string, page: ChatHistoryResult): EngineState {
    return this.copy({ chats: new Map(this.chats).set(sessionId, this.chat(sessionId).reloaded(page)) });
  }

  // --- Local changes (the dispatcher's) ------------------------------------------------------------

  /** A prompt written on this app, shown at once and kept while it travels (`sending`). */
  withLocalPrompt(prompt: UserEntry): EngineState {
    return this.upsertChat(prompt);
  }

  /** Where the local prompt `messageId` of `sessionId` stands now. */
  withDelivery(sessionId: string, messageId: string, delivery: Delivery, failureCode?: string): EngineState {
    const chat = this.chats.get(sessionId);
    if (chat === undefined) return this;
    const next = chat.settle(messageId, delivery, failureCode);
    return next === chat ? this : this.copy({ chats: new Map(this.chats).set(sessionId, next) });
  }

  /** The role of the connection that just opened ({@link role}). */
  withRole(role: ConnectionRole): EngineState {
    return this.role === role ? this : this.copy({ role });
  }

  /** The kind of computer the engine runs on, from the session that just opened. */
  withMachine(machine: MachineKind | undefined): EngineState {
    return this.machine === machine ? this : this.copy({ machine });
  }

  /** The engine's capabilities, from the session that just opened. */
  withCapabilities(capabilities: ReadonlySet<Capability>): EngineState {
    return this.copy({ capabilities });
  }

  // --- The agent's terminal: one device's or nobody's ------------------------------------------------

  /**
   * The connection that just opened says who this device is where terminals are open (`welcome.terminal_device`):
   * a Chat or Terminal the engine did not confirm went with the connection before.
   */
  withTerminalDevice(terminalDevice: string | undefined): EngineState {
    if (terminalDevice === this.terminalDevice && this.agentTerminalChoices.size === 0) return this;
    return this.copy({ terminalDevice, agentTerminalChoices: NO_CHOICES });
  }

  /** The connection went: the list is no longer current, and the engine will not say which view a session opens in. */
  disconnected(): EngineState {
    if (!this.sessionsCurrent && this.openingViews.size === 0) return this;
    return this.copy({ sessionsCurrent: false, openingViews: NO_VIEWS });
  }

  /** The user pressed Terminal (`true`) or Chat (`false`) for `sessionId`'s agent on this device: shown at once. */
  withAgentTerminalChoice(sessionId: string, terminal: boolean): EngineState {
    if (this.agentTerminalChoices.get(sessionId) === terminal) return this;
    return this.withoutOpeningView(sessionId).copy({ agentTerminalChoices: new Map(this.agentTerminalChoices).set(sessionId, terminal) });
  }

  /** The user opened `sessionId` on this device, and its engine is asked which view it shows. */
  withOpeningView(sessionId: string): EngineState {
    return this.openingViews.has(sessionId) ? this : this.copy({ openingViews: new Set(this.openingViews).add(sessionId) });
  }

  /** The engine answered that `sessionId` shows its chat here, or it will not answer: what it last said decides. */
  withoutOpeningView(sessionId: string): EngineState {
    if (!this.openingViews.has(sessionId)) return this;
    return this.copy({ openingViews: new Set([...this.openingViews].filter((id) => id !== sessionId)) });
  }

  /** `sessionId`'s choice is no longer waited for (the terminal it asked for could not be opened). */
  withoutAgentTerminalChoice(sessionId: string): EngineState {
    if (!this.agentTerminalChoices.has(sessionId)) return this;
    const choices = new Map(this.agentTerminalChoices);
    choices.delete(sessionId);
    return this.copy({ agentTerminalChoices: choices });
  }

  /**
   * Whether `sessionId`'s agent terminal is this device's, as the engine says it (`Session.agent_terminal_open_on`
   * equal to `welcome.terminal_device`).
   */
  agentTerminalIsHere(sessionId: string): boolean {
    return this.terminalDevice !== undefined && this.sessions.get(sessionId)?.agentTerminalOpenOn === this.terminalDevice;
  }

  /** The user's Chat (`false`) or Terminal (`true`) for `sessionId` that the engine does not say yet; undefined when none. */
  agentTerminalChoice(sessionId: string): boolean | undefined {
    return this.agentTerminalChoices.get(sessionId);
  }

  /**
   * The one rule of what a session's Agent tab shows, its agent's terminal or its chat (`engine/docs/protocol.md`,
   * «Terminals: open on one device»): the terminal of the sessions whose terminal is this device's, the chat of the
   * others; the user's Chat or Terminal pressed here shows at once, until the engine says the same or the connection
   * goes. Whether the agent has a terminal to show at all is the caller's. While the engine decides
   * ({@link isDecidingAgentView}) the view draws neither, and this is `opensInTerminal` (this device's default view),
   * so that what goes around it (the header's button, the bar) changes at most once.
   */
  showsAgentTerminal(sessionId: string, opensInTerminal: boolean): boolean {
    if (this.isDecidingAgentView(sessionId)) return opensInTerminal;
    return this.agentTerminalChoice(sessionId) ?? this.agentTerminalIsHere(sessionId);
  }

  /**
   * Whether the engine is still deciding if `sessionId`, which the user just opened, shows its terminal here: the Agent
   * tab draws neither view, as drawing the chat meanwhile flashes it before the terminal. It ends with the engine's
   * answer (the terminal's, once the session says it is here), with the connection, or with the user's own choice.
   */
  isDecidingAgentView(sessionId: string): boolean {
    return this.openingViews.has(sessionId);
  }

  /** The views still waited for after a change of `changes`: not those of a terminal that is here now, nor of a session gone. */
  private settledOpenings(changes: Partial<Fields>): ReadonlySet<string> {
    const openings = this.openingViews;
    if (openings.size === 0 || (changes.sessions === undefined && changes.openingViews === undefined)) return openings;
    const left = [...openings].filter((sessionId) => this.sessions.has(sessionId) && !this.agentTerminalIsHere(sessionId));
    return left.length === openings.size ? openings : new Set(left);
  }

  /** The choices left once the engine agrees with some, or their session is gone, after a change of `changes`. */
  private settledChoices(changes: Partial<Fields>): ReadonlyMap<string, boolean> {
    const choices = this.agentTerminalChoices;
    if (choices.size === 0) return choices;
    if (changes.sessions === undefined && changes.agentTerminalChoices === undefined && !("terminalDevice" in changes)) return choices;
    let left: Map<string, boolean> | null = null;
    for (const [sessionId, terminal] of choices) {
      if (this.sessions.has(sessionId) && this.agentTerminalIsHere(sessionId) !== terminal) continue;
      left ??= new Map(choices);
      left.delete(sessionId);
    }
    return left ?? choices;
  }

  /**
   * Whether this engine has `method` (as far as the app knows; never offered blindly against what the
   * engine said): it gave a `welcome`, and it announced the capability the method needs
   * (`x-capability`). Who may call it is {@link canCall}'s (the connection's role).
   */
  offers(method: MethodRef): boolean {
    return this.role !== undefined && offers(this, method);
  }

  /**
   * Whether this engine opens loopback tunnels (`localhost_tunnel` in its `welcome`; with the engine down, what its last
   * `welcome` said): a loopback page of a remote engine that does not is not loaded.
   */
  get opensTunnels(): boolean {
    return opensTunnels(this.capabilities);
  }

  /**
   * Whether the app may call `method` on this engine: false when the engine never gave a
   * `welcome`, when the method's `x-auth` leaves out the connection's {@link role}, or when the engine
   * does not have it ({@link offers}: a capability it did not announce). With the engine down it is what its last `welcome` said.
   */
  canCall(method: MethodRef): boolean {
    if (this.role === undefined) return false;
    return roleMayCall(this.role, method) && offers(this, method);
  }
}
