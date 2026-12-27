// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.RpcMethod
import ai.koecode.state.ActionResult
import ai.koecode.state.SessionRef
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.launch

/** Makes the chats on screen come live (`chat.watch`), on every engine: the list and the chat both ask it. */
interface ChatWatcher {
    suspend fun watch(visible: Set<SessionRef>)
}

/**
 * A screen's view model whose actions can fail: what went wrong comes out of [problems] (the screen
 * shows it in a snackbar).
 */
abstract class ActionViewModel : ViewModel() {

    private val _problems = MutableSharedFlow<ActionProblem>(extraBufferCapacity = 4, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val problems: SharedFlow<ActionProblem> = _problems.asSharedFlow()

    protected fun report(problem: ActionProblem) {
        _problems.tryEmit(problem)
    }

    /** Reports what went wrong with [result]; nothing when it was done. */
    protected fun report(result: ActionResult<*>) {
        result.problem?.let(::report)
    }

    /** Launches [call] and hands its result to [then]: by default, what went wrong is [report]ed. */
    protected fun <R> act(call: suspend () -> ActionResult<R>, then: suspend (ActionResult<R>) -> Unit = { report(it) }): Job =
        viewModelScope.launch { then(call()) }
}

/**
 * A project screen's view model (tasks, git, files, knowledge, processes): it asks one engine, [engineId],
 * through [calls].
 */
abstract class EngineViewModel(protected val calls: EngineCalls, protected val engineId: String) : ActionViewModel() {

    /** [method] on the engine; not sent when the host does not offer it or is not connected. */
    protected suspend fun <P : KoeValueConvertible, R : KoeValueConvertible> request(method: RpcMethod<P, R>, params: P): ActionResult<R> =
        calls.request(engineId, method, params)

    /** Sends [method] and hands its result to [then]: by default, what went wrong is [report]ed, with the engine's reason. */
    protected fun <P : KoeValueConvertible, R : KoeValueConvertible> send(
        method: RpcMethod<P, R>,
        params: P,
        then: suspend (ActionResult<R>) -> Unit = { report(it) },
    ): Job = act({ request(method, params) }, then)
}

/** What the session list and the chat share: the chats on screen are watched through [watcher]. */
abstract class SessionViewModel(private val watcher: ChatWatcher) : ActionViewModel() {

    /** The sessions on screen: their chats come live. */
    fun watch(visible: Set<SessionRef>) {
        viewModelScope.launch { watcher.watch(visible) }
    }
}
