// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.common.key
import ai.koecode.android.feature.common.ChatWatcher
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.terminal.TerminalScreen
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.RpcMethod
import ai.koecode.state.ActionResult
import ai.koecode.state.HeldList
import ai.koecode.state.SessionRef
import ai.koecode.state.terminals.TerminalFeed
import ai.koecode.state.terminals.TerminalFrame
import ai.koecode.state.terminals.TerminalKey
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.test.TestDispatcher
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.junit.rules.TestWatcher
import org.junit.runner.Description

/** Runs each test with [dispatcher] as Dispatchers.Main: what viewModelScope launches on, in a JVM test. */
@OptIn(ExperimentalCoroutinesApi::class)
class MainDispatcherRule(val dispatcher: TestDispatcher = UnconfinedTestDispatcher()) : TestWatcher() {
    override fun starting(description: Description) = Dispatchers.setMain(dispatcher)

    override fun finished(description: Description) = Dispatchers.resetMain()
}

/** The view model [create] makes, kept in this store as a screen keeps it: clearing the store clears it. */
inline fun <reified T : ViewModel> ViewModelStore.held(key: String? = null, noinline create: () -> T): T {
    val provider = ViewModelProvider.create(this, viewModelFactory { initializer { create() } })
    return if (key == null) provider[T::class] else provider[key, T::class]
}

/**
 * The base of the view models' fake actions: what was sent, in order, as `"<call> <engineId>/<sessionId>"`
 * in [calls]; each answered with [result]; and the chats last watched, in [watched].
 */
open class RecordingActions : ChatWatcher {
    val calls = mutableListOf<String>()
    var result: ActionResult<Unit> = ActionResult.Done(Unit)
    var watched: Set<SessionRef>? = null

    /** Records [call] on [ref] (with what follows it, if any) and answers [result]. */
    protected fun record(call: String, ref: SessionRef, detail: String? = null): ActionResult<Unit> {
        calls += listOfNotNull(call, ref.key, detail).joinToString(" ")
        return result
    }

    override suspend fun watch(visible: Set<SessionRef>) {
        watched = visible
    }
}

/**
 * The project screens' fake engine (git, files, knowledge…): answers each method with [answers] (by name,
 * not connected when none) once [before] lets it, records every call in [calls], every post in [posted]
 * and every list loaded in [loaded] (answered [listResult]), plays [events], and opens [terminals].
 */
class FakeEngineCalls : EngineCalls {
    val calls = mutableListOf<Pair<String, KoeValueConvertible>>()

    /** The engine of each of [calls], in the same order. */
    val callEngines = mutableListOf<String>()
    val posted = mutableListOf<Pair<String, KoeValueConvertible>>()
    val answers = mutableMapOf<String, (KoeValueConvertible) -> ActionResult<KoeValueConvertible>>()
    val events = MutableSharedFlow<SessionEvent>(extraBufferCapacity = 16)
    val loaded = mutableListOf<HeldList<*, *>>()
    var listResult: ActionResult<Unit> = ActionResult.Done(Unit)

    /** Runs before each request is answered: a test holds an answer here (a search in flight). */
    var before: suspend (method: String, params: KoeValueConvertible) -> Unit = { _, _ -> }

    override suspend fun loadList(engineId: String, list: HeldList<*, *>): ActionResult<Unit> {
        loaded += list
        return listResult
    }

    /** [method] is answered [result]. */
    fun answer(method: RpcMethod<*, *>, result: KoeValueConvertible) {
        answers[method.name] = { ActionResult.Done(result) }
    }

    /** The methods called, in order. */
    fun names() = calls.map { it.first }

    @Suppress("UNCHECKED_CAST")
    override suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(engineId: String, method: RpcMethod<P, R>, params: P): ActionResult<R> {
        calls += method.name to params
        callEngines += engineId
        before(method.name, params)
        return (answers[method.name]?.invoke(params) ?: ActionResult.NotConnected) as ActionResult<R>
    }

    override fun <P : KoeValueConvertible, R : KoeValueConvertible> post(engineId: String, method: RpcMethod<P, R>, params: P) {
        posted += method.name to params
    }

    var frameLimit = 1048576L

    override fun frameLimit(engineId: String) = frameLimit

    override fun events(engineId: String) = events

    /** Every terminal opened, in order (null: the engine is not paired). */
    val terminals = mutableListOf<FakeTerminalFeed>()
    var terminalsAvailable = true

    override fun openTerminal(engineId: String, sessionId: String, slot: String, cols: Int, rows: Int, take: Boolean): TerminalFeed? {
        if (!terminalsAvailable) return null
        return FakeTerminalFeed(TerminalKey(sessionId, slot), cols to rows, take).also { terminals += it }
    }

    /** The terminals are open on another device. */
    var terminalsElsewhere = false

    override fun isTerminalElsewhere(engineId: String, sessionId: String, slot: String) = terminalsElsewhere

    /** What was typed in terminals no screen follows any more. */
    val typedUnfollowed = mutableListOf<String>()

    override fun typeInTerminal(engineId: String, sessionId: String, slot: String, bytes: ByteArray) {
        terminals.lastOrNull { it.key == TerminalKey(sessionId, slot) && !it.closed }?.type(bytes) ?: typedUnfollowed.add(bytes.decodeToString())
    }
}

/**
 * A terminal a test plays: the frames it [push]es, and what the screen did with it in [sent] (`"type ls"`,
 * `"resize 80x24"`, `"drive 80x24"`, `"close"`), in order; [took]: it was opened with the user's take.
 */
class FakeTerminalFeed(override val key: TerminalKey, val openedSize: Pair<Int, Int>, val took: Boolean = false) : TerminalFeed {
    private val channel = Channel<TerminalFrame>(Channel.UNLIMITED)
    val sent = mutableListOf<String>()
    val closed: Boolean get() = "close" in sent

    override val frames = channel.receiveAsFlow()

    fun push(frame: TerminalFrame) {
        channel.trySend(frame)
    }

    override fun type(bytes: ByteArray) {
        sent += "type ${bytes.decodeToString()}"
    }

    override fun resize(cols: Int, rows: Int) {
        sent += "resize ${cols}x$rows"
    }

    override fun drive(cols: Int, rows: Int) {
        sent += "drive ${cols}x$rows"
    }

    override fun close() {
        sent += "close"
        channel.close()
    }
}

/** A terminal's screen that records what it was asked, and answers [answer] (as an emulator) to every output. */
class RecordingScreen(val input: TerminalScreen.Input) : TerminalScreen {
    val log = mutableListOf<String>()
    var answer: ByteArray? = null

    override fun append(bytes: ByteArray) {
        log += "append ${bytes.decodeToString()}"
        answer?.let(input::typed)
    }

    override fun clear() {
        log += "clear"
    }

    override fun pin(cols: Int, rows: Int) {
        log += "pin ${cols}x$rows"
    }

    override fun followView() {
        log += "follow"
    }
}
