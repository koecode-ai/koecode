// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.koewire.ChatHistoryParams
import ai.koecode.koewire.ChatItemParams
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.PermissionAnswerParams
import ai.koecode.koewire.PermissionAnswerParamsDecision
import ai.koecode.koewire.PermissionOption
import ai.koecode.koewire.PermissionOptionKind
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.ProjectCreateParams
import ai.koecode.koewire.ProjectListParams
import ai.koecode.koewire.ProjectMainSession
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.QuestionAnswerParams
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionCancelParams
import ai.koecode.koewire.SessionClearParams
import ai.koecode.koewire.SessionCloseParams
import ai.koecode.koewire.SessionCreateParams
import ai.koecode.koewire.SessionDeleteParams
import ai.koecode.koewire.SessionDismissParams
import ai.koecode.koewire.SessionListParams
import ai.koecode.koewire.SessionOpenViewParams
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.SessionSetKoeFootprintParams
import ai.koecode.koewire.SessionSetPermissionModeParams
import ai.koecode.koewire.SessionStartParams
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.SessionView
import ai.koecode.koewire.SessionVoiceExchangeParams
import ai.koecode.koewire.TerminalReleaseParams
import ai.koecode.koewire.VoiceOptions
import ai.koecode.state.agents.SubscriptionUsageRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.HistoryDirection
import ai.koecode.state.terminals.TerminalKey
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** How a user action ended. */
sealed interface ActionResult<out T> {
    /** The host did it. */
    data class Done<T>(val value: T) : ActionResult<T>

    /** The host does not announce the capability the action needs: nothing was sent. */
    data object Unavailable : ActionResult<Nothing>

    /** The engine is not connected (or no longer paired): nothing was sent. */
    data object NotConnected : ActionResult<Nothing>

    /** The host refused it, did not answer in time, or the connection dropped on the way. */
    data class Failed(val error: CallException) : ActionResult<Nothing>
}

/** [transform] applied to what the host did; any other ending stays as it is. */
inline fun <T, R> ActionResult<T>.map(transform: (T) -> R): ActionResult<R> = when (this) {
    is ActionResult.Done -> ActionResult.Done(transform(value))
    is ActionResult.Unavailable -> this
    is ActionResult.NotConnected -> this
    is ActionResult.Failed -> this
}

/** The answer to a permission prompt. */
enum class PermissionDecision(val wire: PermissionAnswerParamsDecision) {
    Allow(PermissionAnswerParamsDecision.Allow),
    AllowAlways(PermissionAnswerParamsDecision.AllowAlways),
    Deny(PermissionAnswerParamsDecision.Deny),
    ;

    companion object {
        /**
         * The decision of an option's [kind] (KoeWire «Answering by option»): `allow` for `allow_once`,
         * `allow_always` for `allow_always`, `deny` for a `reject_*` one. A kind this app does not know gets `deny`,
         * the narrowest, for an engine that follows the decision.
         */
        fun of(kind: PermissionOptionKind): PermissionDecision = when (kind) {
            PermissionOptionKind.AllowOnce -> Allow
            PermissionOptionKind.AllowAlways -> AllowAlways
            else -> Deny
        }
    }
}

/**
 * Routes every user action, as a KoeWire call, to the session of its [SessionRef]'s engine.
 * No action names a session without its engine. An action the host does not
 * offer ([EngineState.offers]) is not sent ([ActionResult.Unavailable]).
 *
 * Prompts go through the host's outbox ([send]): shown at once as a local entry
 * ([ChatEntry.Delivery.Sending]), queued while the host is not connected, then received or failed.
 */
class ClientDispatcher(
    private val client: ClientStore,
    /** Where prompts wait for their answer (it outlives the screen that sent them). */
    private val scope: CoroutineScope,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    /** Milliseconds since 1970, for the local prompt's time. */
    private val wallClock: () -> Long = System::currentTimeMillis,
    private val onInteraction: (SessionRef) -> Unit = {},
    /** A prompt's `message_id`: a lower-case UUID. */
    private val newMessageId: () -> String = { UUID.randomUUID().toString() },
) {
    // --- Prompts -------------------------------------------------------------------------------------

    /**
     * Sends [text] to [ref]'s session: a local entry appears at once with [ChatEntry.Delivery.Sending]
     * and moves to received when the host takes it, or to failed when it refuses it or the outbox
     * gives up. Queued while the engine is not connected. Returns the prompt's `message_id`, or null
     * when nothing was sent (blank text or an engine not paired).
     *
     * [voice]: the prompt was dictated and its answer should be spoken in that language (voice mode); the
     * local entry says so ([ChatEntry.User.voice]) and a [retry] sends it with the same options.
     */
    fun imageInput(ref: SessionRef): Boolean? {
        val state = client.store(ref.engineId)?.state?.value ?: return null
        return state.sessions[ref.sessionId]?.imageInput
    }

    fun frameLimit(ref: SessionRef) = frameLimit(ref.engineId)

    fun frameLimit(engineId: String) = client.store(engineId)?.maxFrameBytes ?: 1048576L

    suspend fun image(ref: SessionRef, id: String) =
        client.store(ref.engineId)?.call(RpcMethods.ChatImage, ai.koecode.koewire.ChatImageParams(sessionId = ref.sessionId, imageId = id))

    fun send(ref: SessionRef, text: String, voice: VoiceOptions? = null, images: List<ai.koecode.koewire.PromptImage>? = null): String? {
        if (text.isBlank() && images.isNullOrEmpty()) return null
        val store = client.store(ref.engineId) ?: return null
        val messageId = newMessageId()
        val prompt = ChatEntry.User(
            id = messageId,
            sessionId = ref.sessionId,
            rev = 0,
            ts = wallClock(),
            text = text,
            voice = voice != null,
            delivery = ChatEntry.Delivery.Sending,
            deviceName = null,
            pendingImages = images.orEmpty(),
        )
        store.update { it.withLocalPrompt(prompt) }
        if (voice != null) voiceOfPrompt[messageId] = voice
        deliver(store, SessionSendParams(sessionId = ref.sessionId, messageId = messageId, text = text, voice = voice, images = images))
        return messageId
    }

    /** Sends a prompt that failed again, with the same `message_id`. False when [messageId] is not a failed prompt of [ref]. */
    fun retry(ref: SessionRef, messageId: String): Boolean {
        val store = client.store(ref.engineId) ?: return false
        val prompt = store.state.value.chat(ref.sessionId)[messageId] as? ChatEntry.User ?: return false
        if (prompt.delivery != ChatEntry.Delivery.Failed) return false
        store.update { it.withDelivery(ref.sessionId, messageId, ChatEntry.Delivery.Sending) }
        deliver(store, SessionSendParams(sessionId = ref.sessionId, messageId = messageId, text = prompt.text, voice = voiceOfPrompt[messageId], images = prompt.pendingImages.ifEmpty { null }))
        return true
    }

    /**
     * The voice options of the prompts still on their way (sending or failed), by `message_id`: what a
     * [retry] sends again. Forgotten once the host takes the prompt.
     */
    private val voiceOfPrompt = ConcurrentHashMap<String, VoiceOptions>()

    private fun deliver(store: EngineStore, params: SessionSendParams) {
        onInteraction(SessionRef(store.engineId, params.sessionId))
        scope.launch(start = kotlinx.coroutines.CoroutineStart.UNDISPATCHED) {
            var failureCode: String? = null
            val delivery = try {
                store.sendPrompt(params)
                ChatEntry.Delivery.Received
            } catch (e: CancellationException) {
                throw e
            } catch (e: ai.koecode.connection.ImageRejected) {
                failureCode = e.code
                ChatEntry.Delivery.Failed
            } catch (e: CallException) {
                failureCode = (e as? CallException.Remote)?.error?.detail?.code
                logger.log("prompt_failed", "engine_id" to store.engineId, "session_id" to params.sessionId, "message_id" to params.messageId, "error" to e::class.simpleName, "message" to e.message)
                ChatEntry.Delivery.Failed
            }
            if (delivery == ChatEntry.Delivery.Received) voiceOfPrompt.remove(params.messageId)
            store.update { it.withDelivery(params.sessionId, params.messageId, delivery, failureCode) }
        }
    }

    // --- The session's turn --------------------------------------------------------------------------

    /** Stops the turn in progress (`session.cancel`). */
    suspend fun cancel(ref: SessionRef): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.Cancel, RpcMethods.SessionCancel, SessionCancelParams(ref.sessionId))

    /** This device talks with Koe ([ref]) by voice, or no longer (`session.voice_exchange`): its engine holds Koe's notices meanwhile. */
    suspend fun voiceExchange(ref: SessionRef, active: Boolean): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.VoiceExchange, RpcMethods.SessionVoiceExchange, SessionVoiceExchangeParams(ref.sessionId, active))

    /**
     * Answers the request [requestId] (`PendingPermission.request_id`) with a decision alone (`permission.answer`), as the
     * voice, the notifications and the question's «Cancel» do.
     */
    suspend fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision): ActionResult<Unit> =
        answerPermission(ref, requestId, decision, optionId = null)

    /**
     * Answers the request [requestId] with one of its options (`PendingPermission.options`), as a button of the chat's
     * card does: the decision of its kind ([PermissionDecision.of]) and its `option_id`, so the agent gets that very
     * option.
     */
    suspend fun answerPermission(ref: SessionRef, requestId: String, option: PermissionOption): ActionResult<Unit> =
        answerPermission(ref, requestId, PermissionDecision.of(option.kind), option.optionId)

    private suspend fun answerPermission(
        ref: SessionRef,
        requestId: String,
        decision: PermissionDecision,
        optionId: String?,
    ): ActionResult<Unit> {
        onInteraction(ref)
        return perform(
            ref.engineId,
            EngineAction.AnswerPermission,
            RpcMethods.PermissionAnswer,
            PermissionAnswerParams(sessionId = ref.sessionId, requestId = requestId, decision = decision.wire, optionId = optionId),
        )
    }

    /**
     * Answers part [questionIndex] (`Question.current_index`) of the question [requestId] with option [optionIndex]
     * (`question.answer`).
     */
    suspend fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Long): ActionResult<Unit> {
        onInteraction(ref)
        return perform(
            ref.engineId,
            EngineAction.AnswerQuestion,
            RpcMethods.QuestionAnswer,
            QuestionAnswerParams(sessionId = ref.sessionId, requestId = requestId, questionIndex = questionIndex, optionIndex = optionIndex),
        )
    }

    // --- The session's life --------------------------------------------------------------------------

    /**
     * Creates a session in project [projectId] of engine [engineId] (`session.create`); it is in the
     * state at once (the host's `session.upsert` follows). Returns its address. [agent] is an id of the engine's
     * agent catalogue, sent as it is; null lets the engine run its default agent (Claude Code). [cwd]: its folder,
     * relative to the project's root or absolute inside it; null, the root. [id]: the session's, the form's own
     * ([CreationId]), so that asking again does not make a second one.
     */
    suspend fun create(
        engineId: String,
        projectId: String,
        name: String? = null,
        agent: String? = null,
        cwd: String? = null,
        id: String? = null,
    ): ActionResult<SessionRef> {
        val store = client.store(engineId) ?: return ActionResult.NotConnected
        val params = SessionCreateParams(id = id, projectId = projectId, name = name, cwd = cwd, agent = agent)
        return perform(store, EngineAction.Create, RpcMethods.SessionCreate, params).map { created ->
            store.update { it.reduce(Frame(SessionUpsert(created.session))) }
            SessionRef(engineId, created.session.id)
        }
    }

    /**
     * Creates project [name] with its root folder [rootDirectory] (absolute on the engine's machine) on engine
     * [engineId] (`project.create`), with its main session [mainSession] (null: the engine's defaults, at the root,
     * named after the project and not started). The engine makes both in one write, or neither; they are in the state
     * at once, the session and then the project with its `main_session_id`, as the host's `session.upsert` and
     * `project.upsert` follow. Returns the main session's address, to open it as one made by [create]. [id]: the
     * project's, the form's own ([CreationId]), so that asking again does not make a second one.
     */
    suspend fun createProject(
        engineId: String,
        name: String,
        rootDirectory: String,
        mainSession: ProjectMainSession? = null,
        id: String? = null,
    ): ActionResult<SessionRef> {
        val store = client.store(engineId) ?: return ActionResult.NotConnected
        val params = ProjectCreateParams(id = id, name = name, rootDirectory = rootDirectory, mainSession = mainSession)
        return perform(store, EngineAction.CreateProject, RpcMethods.ProjectCreate, params).map { created ->
            store.update { it.reduce(Frame(SessionUpsert(created.session))).reduce(Frame(ProjectUpsert(created.project))) }
            SessionRef(engineId, created.session.id)
        }
    }

    /** Stops the session's agent (`session.close`). */
    suspend fun close(ref: SessionRef): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.Close, RpcMethods.SessionClose, SessionCloseParams(ref.sessionId))

    /** Starts a stopped session's agent (`session.start`). */
    suspend fun start(ref: SessionRef, ifOpen: Boolean? = null): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.Start, RpcMethods.SessionStart, SessionStartParams(ref.sessionId, ifOpen = ifOpen))

    /**
     * The Chat/Terminal button of [ref]'s agent on this device ([EngineState.showsAgentTerminal]): what the user chose
     * shows at once, until the engine says the same or the connection changes. The terminal is taken by its view's
     * first subscription (`drive`); the chat lets it go (`terminal.release`, while
     * connected: otherwise [ActionResult.NotConnected], and only the view changes).
     */
    suspend fun chooseAgentTerminal(ref: SessionRef, terminal: Boolean): ActionResult<Unit> {
        val store = client.store(ref.engineId) ?: return ActionResult.NotConnected
        store.update { it.withAgentTerminalChoice(ref.sessionId, terminal) }
        if (terminal) return ActionResult.Done(Unit)
        return perform(store, EngineAction.ReleaseTerminal, RpcMethods.TerminalRelease, TerminalReleaseParams(ref.sessionId, TerminalKey.AGENT)).map { }
    }

    /**
     * This device shows [ref] to its user, and opens sessions in [view] (`session.open_view`): only the engine knows
     * whether it is the device's first time, and only then may the terminal become this device's. Until it answers the
     * session's view is not decided ([EngineState.isDecidingAgentView]): its terminal as soon as the session says it is
     * here, its chat with any other answer and with a failure, the connection's end among them.
     */
    suspend fun openView(ref: SessionRef, view: SessionView): ActionResult<Unit> {
        val store = client.store(ref.engineId) ?: return ActionResult.NotConnected
        if (store.link.session.value != null) {
            store.update { it.withOpeningView(ref.sessionId) }
        }
        val result = perform(store, EngineAction.OpenView, RpcMethods.SessionOpenView, SessionOpenViewParams(ref.sessionId, view))
        if ((result as? ActionResult.Done)?.value?.view != SessionView.Terminal) store.update { it.withoutOpeningView(ref.sessionId) }
        return result.map { }
    }

    /** [ref]'s Chat/Terminal choice not confirmed is dropped (its terminal could not start): the view follows the engine. */
    fun forgetAgentTerminalChoice(ref: SessionRef) {
        client.store(ref.engineId)?.update { it.withAgentTerminalChoice(ref.sessionId, null) }
    }

    /** Restarts the session with an empty context (`session.clear`). */
    suspend fun clear(ref: SessionRef): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.Clear, RpcMethods.SessionClear, SessionClearParams(ref.sessionId))

    /**
     * Changes the session's permission mode to [mode] (`session.set_permission_mode`); with [continueWork], the engine
     * then tells the agent the plan is approved and to implement it. The session's patch brings the new mode.
     */
    suspend fun setPermissionMode(ref: SessionRef, mode: PermissionMode, continueWork: Boolean = false): ActionResult<Unit> =
        perform(
            ref.engineId,
            EngineAction.SetPermissionMode,
            RpcMethods.SessionSetPermissionMode,
            SessionSetPermissionModeParams(sessionId = ref.sessionId, permissionMode = mode, `continue` = continueWork.takeIf { it }),
        )

    /**
     * «Llévala tú, Koe» ([koe] true) or «La llevo yo» (`session.set_koe_footprint`). The app changes nothing itself:
     * the session's patch of `koe_footprint` brings the 🦊 or takes it away.
     */
    suspend fun setKoeFootprint(ref: SessionRef, koe: Boolean): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.SetKoeFootprint, RpcMethods.SessionSetKoeFootprint, SessionSetKoeFootprintParams(ref.sessionId, koe))

    /** Deletes the session (`session.delete`); the screens ask first. */
    suspend fun delete(ref: SessionRef): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.Delete, RpcMethods.SessionDelete, SessionDeleteParams(ref.sessionId))

    /** Marks the answer as read: out of «Te necesitan» (`session.dismiss`). */
    suspend fun dismiss(ref: SessionRef): ActionResult<Unit> =
        perform(ref.engineId, EngineAction.Dismiss, RpcMethods.SessionDismiss, SessionDismissParams(ref.sessionId))

    // --- The chat ------------------------------------------------------------------------------------

    /** Loads the newest page of [ref]'s chat (`chat.history` without a cursor), when the session opens. */
    suspend fun openChat(ref: SessionRef): ActionResult<Unit> = history(ref, HistoryDirection.Newest, ChatHistoryParams(ref.sessionId))

    /**
     * Loads the page before the oldest one held (`chat.history {before}`). Done without a call when
     * there is nothing further back.
     */
    suspend fun loadOlder(ref: SessionRef): ActionResult<Unit> {
        val store = client.store(ref.engineId) ?: return ActionResult.NotConnected
        val chat = store.state.value.chat(ref.sessionId)
        val cursor = chat.backCursor
        if (!chat.loaded) return openChat(ref)
        if (!chat.hasMoreBefore || cursor == null) return ActionResult.Done(Unit)
        return history(ref, HistoryDirection.Before, ChatHistoryParams(sessionId = ref.sessionId, before = cursor))
    }

    private suspend fun history(ref: SessionRef, direction: HistoryDirection, params: ChatHistoryParams): ActionResult<Unit> {
        val store = client.store(ref.engineId) ?: return ActionResult.NotConnected
        return perform(store, EngineAction.History, RpcMethods.ChatHistory, params).map { page ->
            store.update { it.withHistory(ref.sessionId, direction, page) }
        }
    }

    /** Loads the item [itemId] of [ref]'s chat whole (`chat.item`), in place of the copy with its input clipped. */
    suspend fun loadWholeItem(ref: SessionRef, itemId: String): ActionResult<Unit> {
        val store = client.store(ref.engineId) ?: return ActionResult.NotConnected
        return perform(store, EngineAction.GetChatItem, RpcMethods.ChatItem, ChatItemParams(sessionId = ref.sessionId, itemId = itemId)).map { result ->
            store.update { it.withWholeItem(result.item) }
        }
    }

    /**
     * The sessions on screen, from every engine: each engine is asked for the chats of its own
     * (`chat.watch {session_ids}`), and remembers them for its next connection. An engine not connected
     * only remembers them; one whose sessions on screen did not change is not asked again. The sessions
     * of [keepWatched] are watched too, whatever is on screen.
     */
    suspend fun watch(visible: Set<SessionRef>) = watchLock.withLock {
        onScreen = visible
        watchChats(onScreen + kept)
    }

    /**
     * Sessions whose chats stay live with no screen showing them (the session voice mode follows, with the
     * screen off or the app in the background: without its chat no reply would arrive). Watched with the
     * ones on screen ([watch]); an empty set lets them go.
     */
    suspend fun keepWatched(refs: Set<SessionRef>) = watchLock.withLock {
        kept = refs
        watchChats(onScreen + kept)
    }

    /** Serializes [watch] and [keepWatched]: each one asks for the union as it is then. */
    private val watchLock = Mutex()
    private var onScreen: Set<SessionRef> = emptySet()
    private var kept: Set<SessionRef> = emptySet()

    private suspend fun watchChats(visible: Set<SessionRef>) {
        for (store in client.stores()) {
            val ids = visible.filter { it.engineId == store.engineId }.map { it.sessionId }.distinct().sorted()
            val params = ChatWatchParams(sessionIds = ids)
            if (store.link.continuity.chatWatch == params && !store.link.continuity.watchUnsent) continue
            store.watchChats(params)
        }
    }

    // --- Lists held in the state ------------------------------------------------

    /** Loads [list] (a scope's tasks, its knowledge…); from then on its events keep it in the state. */
    suspend fun loadList(engineId: String, list: HeldList<*, *>): ActionResult<Unit> {
        val store = client.store(engineId) ?: return ActionResult.NotConnected
        return perform(store, list.action) { store.load(list) }.map { }
    }

    /**
     * The subscription meter of [engineId] again, the agents asked for their figures (`agents.subscription_usage
     * {refresh}`): the user opened the meter. What the engine has now replaces the meter at once; the agents' new
     * figures follow as `agents.subscription_usage_changed`.
     */
    suspend fun refreshSubscriptionUsage(engineId: String): ActionResult<Unit> {
        val store = client.store(engineId) ?: return ActionResult.NotConnected
        val meter = SubscriptionUsageRef
        return perform(store, meter.action) { store.load(meter.method, meter.refreshing, meter::applyTo) }.map { }
    }

    /**
     * Loads [engineId]'s sessions and projects again (the list pulled to refresh), each between two events as the
     * store loads them itself. Waits for both: the list's indicator stays until they arrive or fail.
     */
    suspend fun refresh(engineId: String): ActionResult<Unit> {
        val store = client.store(engineId) ?: return ActionResult.NotConnected
        if (store.link.session.value == null) return ActionResult.NotConnected
        var method: RpcMethod<*, *> = RpcMethods.SessionList
        return try {
            store.load(RpcMethods.SessionList, SessionListParams(), EngineState::withSessionList)
            method = RpcMethods.ProjectList
            store.load(RpcMethods.ProjectList, ProjectListParams(), EngineState::withProjectList)
            ActionResult.Done(Unit)
        } catch (e: CallException) {
            logger.log("action_failed", "engine_id" to engineId, "method" to method.name, "error" to e::class.simpleName, "message" to e.message)
            ActionResult.Failed(e)
        }
    }

    // --- Any call of a screen ----------------------------------------------------

    /**
     * Calls [method] on [engineId] for a screen (tasks, git…) and returns its result: not sent when the
     * host does not offer its [EngineAction] or is not connected. What it changes in a held list arrives
     * with the engine's event, never from this result.
     */
    suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(engineId: String, method: RpcMethod<P, R>, params: P): ActionResult<R> {
        val store = client.store(engineId) ?: return ActionResult.NotConnected
        return perform(store, EngineAction.of(method.name), method, params)
    }

    /** [request] that nobody waits for (a screen that leaves: `git.unwatch`); a failure is only logged. */
    fun <P : KoeValueConvertible, R : KoeValueConvertible> post(engineId: String, method: RpcMethod<P, R>, params: P) {
        scope.launch { request(engineId, method, params) }
    }

    // --- Calls ---------------------------------------------------------------------------------------

    private suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> perform(
        engineId: String,
        action: EngineAction,
        method: RpcMethod<P, R>,
        params: P,
    ): ActionResult<Unit> {
        val store = client.store(engineId) ?: return ActionResult.NotConnected
        return perform(store, action, method, params).map { }
    }

    private suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> perform(
        store: EngineStore,
        action: EngineAction,
        method: RpcMethod<P, R>,
        params: P,
    ): ActionResult<R> = perform(store, action) { store.call(method, params) }

    /** Runs [call] for [action], when the host offers it and is connected, as an [ActionResult]. */
    private suspend fun <R> perform(store: EngineStore, action: EngineAction, call: suspend () -> R): ActionResult<R> {
        if (!store.state.value.offers(action)) return ActionResult.Unavailable
        if (store.link.session.value == null) return ActionResult.NotConnected
        return try {
            ActionResult.Done(call())
        } catch (e: CallException.Remote) {
            ActionResult.Failed(e)
        } catch (e: CallException) {
            logger.log("action_failed", "engine_id" to store.engineId, "method" to action.method, "error" to e::class.simpleName, "message" to e.message)
            ActionResult.Failed(e)
        }
    }
}
