// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.common.engineRefusal
import ai.koecode.android.common.problem
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.HeldListLoader
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.web.LinkDestination
import ai.koecode.android.web.linkDestination
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.ProcessRemoveParams
import ai.koecode.koewire.ProcessRestartParams
import ai.koecode.koewire.ProcessStartParams
import ai.koecode.koewire.ProcessStopParams
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.processes.ProcessScopeRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update

/**
 * The processes of project [projectId] on engine [engineId] (the iPhone's
 * `RemoteProjectProcessesView`): the list, held in the engine's state and kept by its events, the actions on
 * each process, and the editor.
 *
 * The list is loaded by a [HeldListLoader]: when the engine can answer and the state does not hold it,
 * again by itself when the engine comes back, or on [retry]. Every action goes to the engine and the list changes with its event (`process.upsert`,
 * `process.removed`), never with the call's result. An action the engine refuses shows its reason under
 * «No se pudo completar la acción» ([actionError]); one that did not reach it, the usual snackbar.
 */
class ProcessesViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    engineId: String,
    private val projectId: String,
) : EngineViewModel(calls, engineId) {

    private val scope = ProcessScopeRef(projectId)
    private val lists = HeldListLoader(client, engineId, viewModelScope, calls::loadList)

    val page: StateFlow<ProcessesPage> = combine(client, lists.failed) { state, failed -> pageOf(state, scope in failed) }
        .stateIn(viewModelScope, SharingStarted.Eagerly, pageOf(client.value, false))

    private val _editor = MutableStateFlow<ProcessEditor?>(null)

    /** The editor, while it is open. */
    val editor: StateFlow<ProcessEditor?> = _editor.asStateFlow()

    private val _actionError = MutableStateFlow<EngineRefusal?>(null)

    /** What the engine said when it refused the last action, until [dismissActionError]. */
    val actionError: StateFlow<EngineRefusal?> = _actionError.asStateFlow()

    init {
        lists.follow(flowOf(scope))
    }

    /** «Reintentar». */
    fun retry() = lists.retry(scope)

    fun start(process: ProjectProcess) = act(RpcMethods.ProcessStart, ProcessStartParams(projectId = projectId, processId = process.id))

    fun stop(process: ProjectProcess) = act(RpcMethods.ProcessStop, ProcessStopParams(projectId = projectId, processId = process.id))

    /** «Reiniciar»; [onFailure] when it did not go (its screen expected the run to end). */
    fun restart(process: ProjectProcess, onFailure: () -> Unit = {}) =
        act(RpcMethods.ProcessRestart, ProcessRestartParams(projectId = projectId, processId = process.id), onFailure)

    /** «Eliminar», once the screen asked: stops it if it runs. */
    fun remove(process: ProjectProcess) = act(RpcMethods.ProcessRemove, ProcessRemoveParams(projectId = projectId, processId = process.id))

    /** The row's quick button: stops a live process, starts the rest. */
    fun toggle(process: ProjectProcess) = if (process.phase.isAlive) stop(process) else start(process)

    fun dismissActionError() {
        _actionError.value = null
    }

    /** The URL «Abrir en el navegador» opens for [process], as the engine gives it; null without one. */
    fun browserUrl(process: ProjectProcess): String? =
        process.url?.takeIf { it.isNotBlank() }

    /**
     * Where «Abrir en el navegador» goes for [process] ([linkDestination]): a `localhost` URL is the engine computer's,
     * so the engine's own preview (a process is no session's); anything else the system browser. Null without a URL.
     */
    fun link(process: ProjectProcess): LinkDestination? = browserUrl(process)?.let { linkDestination(it, engineId, session = null) }

    // --- The editor ----------------------------------------------------------------------------------

    /** «+»: the editor of a new process. */
    fun add() {
        _editor.value = ProcessEditor(ProcessDraft.new())
    }

    /** «Editar». */
    fun edit(process: ProjectProcess) {
        _editor.value = ProcessEditor(ProcessDraft.of(process))
    }

    /** The fields changed: the error shown goes until the next save. Not while it saves: the fields are what goes. */
    fun change(draft: ProcessDraft) {
        _editor.update { editor -> editor?.takeIf { it.draft.id == draft.id && !it.saving }?.copy(draft = draft, error = null) ?: editor }
    }

    fun closeEditor() {
        _editor.value = null
    }

    /**
     * «Guardar»: checked here first as the iPhone does, then `process.define`; the editor closes only when
     * the engine took it, and otherwise shows why.
     */
    fun save() {
        val editor = _editor.value ?: return
        if (editor.saving) return
        val draft = editor.draft
        draft.validate(page.value.processes)?.let { error ->
            _editor.value = editor.copy(error = error)
            return
        }
        _editor.value = editor.copy(error = null, saving = true)
        send(RpcMethods.ProcessDefine, draft.params(projectId)) { result ->
            _editor.update { open ->
                when {
                    open?.draft?.id != draft.id -> open
                    else -> result.problem?.let { open.copy(saving = false, error = ProcessDraftError.Problem(it)) }
                }
            }
        }
    }

    // --- Inner ---------------------------------------------------------------------------------------

    /** Sends [method]: a refusal with the engine's reason shows in [actionError], anything else in the snackbar. */
    private fun <P : KoeValueConvertible, R : KoeValueConvertible> act(method: RpcMethod<P, R>, params: P, onFailure: () -> Unit = {}) {
        send(method, params) { result ->
            if (result !is ActionResult.Done) onFailure()
            val refusal = result.engineRefusal
            if (refusal != null) _actionError.value = refusal else report(result)
        }
    }

    private fun pageOf(state: ClientState, failed: Boolean): ProcessesPage {
        val content = Loadable.of(state.held(engineId, scope)?.processes, failed)
        return ProcessesPage(content = content, canAct = state.engine(engineId)?.canDo(EngineAction.ListProcesses) == true)
    }
}
