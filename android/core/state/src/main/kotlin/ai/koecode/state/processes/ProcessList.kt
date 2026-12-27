// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.processes

import ai.koecode.koewire.ProcessListParams
import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineState
import ai.koecode.state.HeldList

/** Whose processes: a project's (`process.list {project_id}`). */
data class ProcessScopeRef(val projectId: String) : HeldList<ProcessListParams, ProcessListResult> {
    override val method get() = RpcMethods.ProcessList
    override val params get() = ProcessListParams(projectId = projectId)

    override fun applyTo(state: EngineState, result: ProcessListResult, asOfSeq: Long) = state.withProcessList(this, result)
}

/**
 * A project's processes as this device holds them: the engine's order (by
 * creation). Immutable; events change it through the reducers. `process.list` has no `seq`: it is loaded
 * under the store's lock, so every event read after it is newer, and each `process.upsert` carries the
 * whole process with its `rev`.
 */
data class ProcessList(val processes: List<ProjectProcess>) {
    /** `process.upsert`: replaced in place when its `rev` is higher than the copy held, or appended at the end. */
    fun upsert(process: ProjectProcess): ProcessList {
        val index = processes.indexOfFirst { it.id == process.id }
        if (index < 0) return copy(processes = processes + process)
        if (process.rev <= processes[index].rev) return this
        return copy(processes = processes.toMutableList().also { it[index] = process })
    }

    /** `process.removed`. */
    fun remove(processId: String): ProcessList = copy(processes = processes.filterNot { it.id == processId })

    /** The process [processId], if the list has it. */
    operator fun get(processId: String): ProjectProcess? = processes.firstOrNull { it.id == processId }

    companion object {
        /** The result of `process.list` for [scope]: only that project's (an engine answers by project anyway). */
        fun of(scope: ProcessScopeRef, result: ProcessListResult): ProcessList =
            ProcessList(result.processes.filter { it.projectId == scope.projectId })
    }
}
