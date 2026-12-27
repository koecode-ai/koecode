import { CallError, type ConnectionLogger, type EngineId, NO_LOGGER } from "@koe/koewire-client";
import {
  type ChatHistoryParams,
  type ChatWatchParams,
  type PermissionAnswerParamsDecision,
  type PermissionOption,
  type PermissionOptionKind,
  type Project,
  type ProjectCreateParams,
  type RpcMethod,
  RpcMethods,
  type SessionCreateParams,
  type SessionSendParams,
  type SessionView,
  type VoiceOptions,
  frameOf,
} from "@koecode/koewire";
import type { Delivery, UserEntry } from "./chat/ChatEntry";
import type { HistoryDirection } from "./chat/SessionChat";
import type { ClientStore } from "./ClientState";
import type { EngineStore } from "./EngineStore";
import type { HeldListKind } from "./HeldList";
import { type SessionRef, refKey } from "./SessionRef";

/** The slot of a session's agent terminal (`terminal.*`'s `slot`). */
const AGENT_SLOT = "agent";

/** How a user action ended. */
export type ActionResult<T> =
  /** The engine did it. */
  | { readonly kind: "done"; readonly value: T }
  /** This connection may not call it, or the engine did not announce the capability it needs: nothing was sent. */
  | { readonly kind: "unavailable" }
  /** The engine is not connected (or no longer in the registry): nothing was sent. */
  | { readonly kind: "not_connected" }
  /** The engine refused it, did not answer in time, or the connection dropped on the way. */
  | { readonly kind: "failed"; readonly error: CallError };

const UNAVAILABLE = Object.freeze({ kind: "unavailable" }) satisfies ActionResult<never>;
const NOT_CONNECTED = Object.freeze({ kind: "not_connected" }) satisfies ActionResult<never>;

export const ActionResult = {
  done<T>(value: T): ActionResult<T> {
    return { kind: "done", value };
  },
  unavailable: UNAVAILABLE as ActionResult<never>,
  notConnected: NOT_CONNECTED as ActionResult<never>,
  failed(error: CallError): ActionResult<never> {
    return { kind: "failed", error };
  },
  /** `transform` applied to what the engine did; any other ending stays as it is. */
  map<T, R>(result: ActionResult<T>, transform: (value: T) => R): ActionResult<R> {
    return result.kind === "done" ? { kind: "done", value: transform(result.value) } : result;
  },
};

/** The answer to a permission prompt. */
export type PermissionDecision = Extract<PermissionAnswerParamsDecision, "allow" | "allow_always" | "deny">;

/**
 * The decision an option of a permission stands for, which `permission.answer` always carries: allow once is allow,
 * allow always is always, and a reject (or a kind this app does not know) is deny.
 */
export function decisionOfOption(kind: PermissionOptionKind): PermissionDecision {
  switch (kind) {
    case "allow_once":
      return "allow";
    case "allow_always":
      return "allow_always";
    default:
      return "deny";
  }
}

/** What a new session is besides its project (`session.create`): name, kind, agent, folder, permission mode… */
export type SessionCreateOptions = Omit<SessionCreateParams, "projectId">;

/** A project `project.create` made, with the main session the engine made with it. */
export interface CreatedProject {
  readonly project: Project;
  readonly mainSession: SessionRef;
}

/** Whether the app may call `method` on engine `engineId` (`canCall`: role and capability). */
export type CanCall = (engineId: EngineId, method: string) => boolean;

export interface ClientDispatcherOptions {
  readonly logger?: ConnectionLogger;
  /** Milliseconds since 1970, for the local prompt's time. */
  readonly wallClock?: () => number;
  /** A prompt's `message_id`: a lower-case UUID. */
  readonly newMessageId?: () => string;
  /**
   * What decides whether an action is sent at all. Unless given, `ClientStore.canCall` (the
   * connection's role and the capability).
   */
  readonly canCall?: CanCall;
}

function isRef(target: SessionRef | EngineId): target is SessionRef {
  return typeof target !== "string";
}

function sameWatch(watch: ChatWatchParams | null, ids: readonly string[]): boolean {
  if (watch === null || watch.all !== undefined) return false;
  const held = watch.sessionIds;
  return held !== undefined && held.length === ids.length && held.every((id, index) => id === ids[index]);
}

/**
 * Routes every user action, as a KoeWire call, to the session of its {@link SessionRef}'s engine
 * (Android's `ClientDispatcher`). No action names a session without its engine. An action the app may not
 * call on that engine is not sent (`unavailable`).
 *
 * Prompts go through the engine's outbox ({@link send}): shown at once as a local entry (`sending`),
 * queued while the engine is not connected, then received or failed.
 */
export class ClientDispatcher {
  private readonly client: ClientStore;
  private readonly logger: ConnectionLogger;
  private readonly wallClock: () => number;
  private readonly newMessageId: () => string;
  private readonly canCallOverride: CanCall | undefined;

  /**
   * The voice options of the prompts still on their way (sending or failed), by `message_id`: what a
   * {@link retry} sends again. Forgotten once the engine takes the prompt.
   */
  private readonly voiceOfPrompt = new Map<string, VoiceOptions>();

  /** Serializes {@link watch} and {@link keepWatched}: each one asks for the union as it is then. */
  private watchTail: Promise<void> = Promise.resolve();
  private onScreen: readonly SessionRef[] = [];
  private kept: readonly SessionRef[] = [];

  constructor(client: ClientStore, options: ClientDispatcherOptions = {}) {
    this.client = client;
    this.logger = options.logger ?? NO_LOGGER;
    this.wallClock = options.wallClock ?? Date.now;
    this.newMessageId = options.newMessageId ?? (() => crypto.randomUUID());
    this.canCallOverride = options.canCall;
  }

  /** Whether an action that calls `method` on `engineId` would be sent (the screens hide what would not). */
  canCall(engineId: EngineId, method: string | { readonly name: string }): boolean {
    const name = typeof method === "string" ? method : method.name;
    if (this.canCallOverride !== undefined) return this.canCallOverride(engineId, name);
    return this.client.canCall(engineId, name);
  }

  // --- Prompts -------------------------------------------------------------------------------------

  /**
   * Sends `text` to `ref`'s session: a local entry appears at once as `sending` and moves to `received`
   * when the engine takes it, or to `failed` when it refuses it or the outbox gives up. Queued while the
   * engine is not connected. Returns the prompt's `message_id`, or null when nothing was sent (blank
   * text, an engine not in the registry, or one without `session.send`).
   *
   * `voice`: the prompt was dictated and its answer should be spoken in that language; the local entry
   * says so and a {@link retry} sends it with the same options.
   */
  imageSettings(ref: SessionRef) {
    const store = this.client.store(ref.engineId);
    const state = store?.state.value;
    return {
      input: state?.sessions.get(ref.sessionId)?.imageInput,
      limit: store?.maxFrameBytes ?? 1048576,
    };
  }

  send(ref: SessionRef, text: string, voice?: VoiceOptions, images?: SessionSendParams["images"]): string | null {
    if (!images?.length && text.trim() === "") return null;
    const store = this.client.store(ref.engineId);
    if (store === undefined) return null;
    if (this.heldBack(store, RpcMethods.SessionSend.name)) return null;
    const messageId = this.newMessageId();
    const prompt: UserEntry = {
      kind: "user",
      id: messageId,
      sessionId: ref.sessionId,
      rev: 0,
      ts: this.wallClock(),
      text,
      voice: voice !== undefined,
      delivery: "sending",
      ...(images?.length ? { pendingImages: images } : {}),
      deviceName: undefined,
    };
    store.update((state) => state.withLocalPrompt(prompt));
    if (voice !== undefined) this.voiceOfPrompt.set(messageId, voice);
    void this.deliver(store, { sessionId: ref.sessionId, messageId, text, ...(images?.length ? { images } : {}), ...(voice === undefined ? {} : { voice }) });
    return messageId;
  }

  /** Sends a prompt that failed again, with the same `message_id`. False when `messageId` is not a failed prompt of `ref`. */
  retry(ref: SessionRef, messageId: string): boolean {
    const store = this.client.store(ref.engineId);
    if (store === undefined) return false;
    const prompt = store.state.value.chat(ref.sessionId).get(messageId);
    if (prompt === undefined || prompt.kind !== "user" || prompt.delivery !== "failed") return false;
    store.update((state) => state.withDelivery(ref.sessionId, messageId, "sending"));
    const voice = this.voiceOfPrompt.get(messageId);
    void this.deliver(store, { sessionId: ref.sessionId, messageId, text: prompt.text, ...(prompt.pendingImages ? { images: prompt.pendingImages } : {}), ...(voice === undefined ? {} : { voice }) });
    return true;
  }

  private async deliver(store: EngineStore, params: SessionSendParams): Promise<void> {
    let delivery: Delivery;
    let failureCode: string | undefined;
    try {
      await store.sendPrompt(params);
      delivery = "received";
    } catch (e) {
      this.logger("prompt_failed", {
        engine_id: store.engineId,
        session_id: params.sessionId,
        message_id: params.messageId,
        error: e instanceof CallError ? e.kind : "error",
        message: e instanceof Error ? e.message : String(e),
      });
      delivery = "failed";
      if (params.images?.length || (e instanceof CallError && e.error?.detail?.code === "session_input_in_use")) failureCode = e instanceof CallError ? e.error?.detail?.code : e instanceof Error ? e.message : undefined;
    }
    if (delivery === "received") this.voiceOfPrompt.delete(params.messageId);
    store.update((state) => state.withDelivery(params.sessionId, params.messageId, delivery, failureCode));
  }

  // --- The session's turn --------------------------------------------------------------------------

  /** Stops the turn in progress (`session.cancel`). */
  cancel(ref: SessionRef): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.SessionCancel, { sessionId: ref.sessionId });
  }

  /** Answers the request `requestId` (`PendingPermission.request_id`) with `permission.answer`. */
  answerPermission(ref: SessionRef, requestId: string, decision: PermissionDecision): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.PermissionAnswer, {
      sessionId: ref.sessionId,
      requestId,
      decision,
    });
  }

  /**
   * Answers the request `requestId` with one of its options (the work thread's card): the decision of the option's
   * kind, and its `option_id`.
   */
  answerPermissionOption(ref: SessionRef, requestId: string, option: PermissionOption): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.PermissionAnswer, {
      sessionId: ref.sessionId,
      requestId,
      decision: decisionOfOption(option.kind),
      optionId: option.optionId,
    });
  }

  /** Answers part `questionIndex` (`Question.current_index`) of the question `requestId` with option `optionIndex` (`question.answer`). */
  answerQuestion(ref: SessionRef, requestId: string, questionIndex: number, optionIndex: number): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.QuestionAnswer, { sessionId: ref.sessionId, requestId, questionIndex, optionIndex });
  }

  // --- The session's life --------------------------------------------------------------------------

  /**
   * Creates a session in project `projectId` of engine `engineId` (`session.create`); it is in the state
   * at once (the engine's `session.upsert` follows). Returns its address. `options`: its name, or what else
   * the new session is (kind, agent, folder, permission mode); what is left out is the engine's default.
   */
  async create(engineId: EngineId, projectId: string, options: string | SessionCreateOptions = {}): Promise<ActionResult<SessionRef>> {
    const store = this.client.store(engineId);
    if (store === undefined) return ActionResult.notConnected;
    const fields = typeof options === "string" ? { name: options } : options;
    const result = await this.request(engineId, RpcMethods.SessionCreate, { ...fields, projectId });
    return ActionResult.map(result, (created) => {
      store.update((state) => state.reduce(frameOf({ type: "session.upsert", session: created.session })));
      return { engineId, sessionId: created.session.id };
    });
  }

  /**
   * Creates a project of engine `engineId` on a folder of the engine's machine (`project.create`), with the main
   * session the engine makes with it (`params.mainSession`, or the engine's default: at that folder, named after the
   * project, not started): both are in the state at once, the session before the project that names it, as the
   * engine's `session.upsert` and `project.upsert` follow. Returns the project and its main session.
   */
  async createProject(engineId: EngineId, params: ProjectCreateParams): Promise<ActionResult<CreatedProject>> {
    const store = this.client.store(engineId);
    if (store === undefined) return ActionResult.notConnected;
    const result = await this.request(engineId, RpcMethods.ProjectCreate, params);
    return ActionResult.map(result, (created) => {
      const main = created.session;
      store.update((state) =>
        state.reduce(frameOf({ type: "session.upsert", session: main })).reduce(frameOf({ type: "project.upsert", project: created.project })),
      );
      return { project: created.project, mainSession: { engineId, sessionId: main.id } };
    });
  }

  /** Stops the session's agent (`session.close`). */
  close(ref: SessionRef): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.SessionClose, { sessionId: ref.sessionId });
  }

  /** A visible restored panel leaves a closed session and terminal ownership alone. */
  wakeVisible(ref: SessionRef): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.SessionStart, { sessionId: ref.sessionId, ifOpen: true });
  }

  /** Starts a stopped session. */
  start(ref: SessionRef): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.SessionStart, { sessionId: ref.sessionId });
  }

  /** Restarts the session with an empty context (`session.clear`). */
  clear(ref: SessionRef): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.SessionClear, { sessionId: ref.sessionId });
  }

  // --- The agent's terminal: one device's or nobody's ------------------------------------------------

  /**
   * The user's Terminal (`true`) or Chat (`false`) for `ref`'s agent on this device (`engine/docs/protocol.md`,
   * «Terminals: open on one device»): the Agent tab shows it at once, until the engine says the same or the connection
   * goes (`EngineState.showsAgentTerminal`). Chat lets the terminal go (`terminal.release`);
   * Terminal takes it with the subscription of the terminal it shows (`drive`, the view's own while the choice waits).
   */
  chooseAgentTerminal(ref: SessionRef, terminal: boolean): void {
    const store = this.client.store(ref.engineId);
    if (store === undefined) return;
    store.update((state) => state.withAgentTerminalChoice(ref.sessionId, terminal));
    if (terminal) return;
    void this.act(ref.engineId, RpcMethods.TerminalRelease, { sessionId: ref.sessionId, slot: AGENT_SLOT }).then((result) => {
      if (result.kind !== "done") this.logger("terminal_release_failed", { engine_id: ref.engineId, session_id: ref.sessionId, result: result.kind });
    });
  }

  /**
   * `ref`'s agent terminal could not be opened, or it closed: a Terminal still waiting for the engine is let go, and the
   * engine's word decides again.
   */
  agentTerminalFailed(ref: SessionRef): void {
    this.client.store(ref.engineId)?.update((state) => state.withoutAgentTerminalChoice(ref.sessionId));
  }

  /**
   * This device shows `ref` to its user, opening sessions in `view` (`session.open_view`): the first time, with the
   * terminal and the agent's terminal nobody's, the engine makes it this device's. Only while
   * connected. Until it answers the session shows neither view
   * (`EngineState.isDecidingAgentView`): its terminal as soon as the session says it is here, its chat with any other
   * answer and with a failure, the connection's end among them.
   */
  openView(ref: SessionRef, view: SessionView): void {
    const store = this.client.store(ref.engineId);
    if (store === undefined || store.link.session.value === null) return;
    store.update((state) => state.withOpeningView(ref.sessionId));
    void this.request(ref.engineId, RpcMethods.SessionOpenView, { sessionId: ref.sessionId, view }).then((result) => {
      if (result.kind !== "done" || result.value.view !== "terminal") store.update((state) => state.withoutOpeningView(ref.sessionId));
      if (result.kind !== "done") this.logger("session_open_view_failed", { engine_id: ref.engineId, session_id: ref.sessionId, result: result.kind });
    });
  }

  /** Deletes the session (`session.delete`); the screens ask first. */
  delete(ref: SessionRef): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.SessionDelete, { sessionId: ref.sessionId });
  }

  /** Marks the answer as read: out of «Lo que te espera» (`session.dismiss`). */
  dismiss(ref: SessionRef): Promise<ActionResult<void>> {
    return this.act(ref.engineId, RpcMethods.SessionDismiss, { sessionId: ref.sessionId });
  }

  // --- The chat ------------------------------------------------------------------------------------

  /** Loads the newest page of `ref`'s chat (`chat.history` without a cursor), when the session opens. */
  openChat(ref: SessionRef): Promise<ActionResult<void>> {
    return this.history(ref, "newest", { sessionId: ref.sessionId });
  }

  /**
   * Loads the page before the oldest one held (`chat.history {before}`). Done without a call when there
   * is nothing further back.
   */
  loadOlder(ref: SessionRef): Promise<ActionResult<void>> {
    const store = this.client.store(ref.engineId);
    if (store === undefined) return Promise.resolve(ActionResult.notConnected);
    const chat = store.state.value.chat(ref.sessionId);
    if (!chat.loaded) return this.openChat(ref);
    if (!chat.hasMoreBefore || chat.backCursor === undefined) return Promise.resolve(ActionResult.done(undefined));
    return this.history(ref, "before", { sessionId: ref.sessionId, before: chat.backCursor });
  }

  private async history(ref: SessionRef, direction: HistoryDirection, params: ChatHistoryParams): Promise<ActionResult<void>> {
    const store = this.client.store(ref.engineId);
    if (store === undefined) return ActionResult.notConnected;
    const result = await this.request(ref.engineId, RpcMethods.ChatHistory, params);
    return ActionResult.map(result, (page) => {
      store.update((state) => state.withHistory(ref.sessionId, direction, page));
    });
  }

  /** Loads the item `itemId` of `ref`'s chat whole (`chat.item`), in place of the copy with its input clipped. */
  async loadWholeItem(ref: SessionRef, itemId: string): Promise<ActionResult<void>> {
    const store = this.client.store(ref.engineId);
    if (store === undefined) return ActionResult.notConnected;
    const result = await this.request(ref.engineId, RpcMethods.ChatItem, { sessionId: ref.sessionId, itemId });
    return ActionResult.map(result, ({ item }) => {
      store.update((state) => state.withWholeItem(item));
    });
  }

  /**
   * The sessions on screen, from every engine: each engine is asked for the chats of its own
   * (`chat.watch {session_ids}`), and remembers them for its next connection. An engine not connected
   * only remembers them; one whose sessions on screen did not change is not asked again (unless its last
   * watch never reached it). A chat loaded earlier and watched again gets what it missed while it was not
   * (`EngineStore.watchChats`). The sessions of {@link keepWatched} are watched too, whatever is on screen.
   */
  watch(visible: Iterable<SessionRef>): Promise<void> {
    return this.watching(() => {
      this.onScreen = [...visible];
    });
  }

  /**
   * Sessions whose chats stay live with no screen showing them (the session voice mode follows: without
   * its chat no reply would arrive). Watched with the ones on screen ({@link watch}); none lets them go.
   */
  keepWatched(refs: Iterable<SessionRef>): Promise<void> {
    return this.watching(() => {
      this.kept = [...refs];
    });
  }

  private watching(change: () => void): Promise<void> {
    const done = this.watchTail.then(() => {
      change();
      return this.watchChats([...this.onScreen, ...this.kept]);
    });
    this.watchTail = done.then(
      () => {},
      () => {},
    );
    return done;
  }

  private async watchChats(visible: readonly SessionRef[]): Promise<void> {
    const wanted = new Set(visible.map(refKey));
    for (const store of this.client.stores()) {
      const ids = [...new Set(visible.filter((ref) => ref.engineId === store.engineId && wanted.has(refKey(ref))).map((ref) => ref.sessionId))].sort();
      if (sameWatch(store.link.continuity.chatWatch, ids) && !store.watchUnsent) continue;
      // Sent, or remembered for the next connection; a chat loaded earlier that is watched again gets what it
      // missed meanwhile (the store's catch-up).
      await store.watchChats({ sessionIds: ids });
    }
  }

  // --- Lists held in the state ------------------------------------------------------------

  /** Loads the list of `kind` for `key` (a scope's tasks, its knowledge…); from then on its events keep it in the state. */
  async loadList<Key, Params, Result>(engineId: EngineId, kind: HeldListKind<Key, Params, Result>, key: Key): Promise<ActionResult<void>> {
    const store = this.client.store(engineId);
    if (store === undefined) return ActionResult.notConnected;
    return ActionResult.map(await this.perform(store, kind.method.name, () => store.load(kind, key)), () => {});
  }

  // --- Any call of a screen ------------------------------------------------------------------------

  /**
   * Calls `method` for a screen (tasks, git…) on the engine `target` names (an engine id, or a session's
   * ref) and returns its result: not sent when the app may not call it there ({@link canCall}) or the
   * engine is not connected. What it changes in a held list arrives with the engine's event, never from
   * this result.
   */
  request<P, R>(target: SessionRef | EngineId, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>> {
    const store = this.client.store(isRef(target) ? target.engineId : target);
    if (store === undefined) return Promise.resolve(ActionResult.notConnected);
    return this.perform(store, method.name, () => store.call(method, params));
  }

  /** {@link request} that nobody waits for (a screen that leaves: `git.unwatch`); a failure is only logged. */
  post<P, R>(target: SessionRef | EngineId, method: RpcMethod<P, R>, params: P): void {
    void this.request(target, method, params).catch((e: unknown) => {
      this.logger("post_failed", { method: method.name, error: String(e) });
    });
  }

  // --- Calls ---------------------------------------------------------------------------------------

  private async act<P, R>(engineId: EngineId, method: RpcMethod<P, R>, params: P): Promise<ActionResult<void>> {
    return ActionResult.map(await this.request(engineId, method, params), () => {});
  }

  /**
   * Whether `method` is known not to be callable on `store`'s engine ({@link canCall} false). An engine
   * that never gave a `welcome` says nothing yet: its actions are `not_connected` (and its prompts wait
   * in the outbox), as on Android, and nothing is sent to it either way.
   */
  private heldBack(store: EngineStore, method: string): boolean {
    if (store.state.value.role === undefined) return false;
    return !this.canCall(store.engineId, method);
  }

  /** Runs `run` for `method`, when the app may call it and the engine is connected, as an {@link ActionResult}. */
  private async perform<R>(store: EngineStore, method: string, run: () => Promise<R>): Promise<ActionResult<R>> {
    if (this.heldBack(store, method)) return ActionResult.unavailable;
    if (store.link.session.value === null) return ActionResult.notConnected;
    try {
      return ActionResult.done(await run());
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      if (e.kind !== "remote") this.logger("action_failed", { engine_id: store.engineId, method, error: e.kind, message: e.message });
      return ActionResult.failed(e);
    }
  }
}
