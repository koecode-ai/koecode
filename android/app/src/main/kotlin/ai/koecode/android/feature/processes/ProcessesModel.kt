// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.processes

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.feature.common.Loadable
import ai.koecode.koewire.ProcessDefineParams
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.ProjectProcessState
import java.util.UUID

/** Where a process is, as the iPhone tells it (`ProjectProcessState`): its dot, its text, its actions. */
enum class ProcessPhase {
    Idle,
    Running,
    Stopping,
    Stopped,

    /** Ended by itself with code 0: «Terminado». */
    Finished,

    /** Ended by itself with another code, or could not be launched: «Falló (código N)», in red. */
    Failed,
    ;

    /** Alive: «Parar» and «Reiniciar» (not while stopping); otherwise «Arrancar». */
    val isAlive: Boolean get() = this == Running || this == Stopping

    companion object {
        /** A state this version does not know reads as stopped: it can be started again. */
        fun of(state: ProjectProcessState): ProcessPhase = when (state) {
            ProjectProcessState.Idle -> Idle
            ProjectProcessState.Running -> Running
            ProjectProcessState.Stopping -> Stopping
            ProjectProcessState.Stopped -> Stopped
            ProjectProcessState.Exited -> Finished
            ProjectProcessState.Failed -> Failed
            is ProjectProcessState.Unknown -> Stopped
        }
    }
}

/** [ProjectProcess.state] as a [ProcessPhase]. */
val ProjectProcess.phase: ProcessPhase get() = ProcessPhase.of(state)

/** The processes screen: the list, and whether actions can go now (connected, and the host has them). */
data class ProcessesPage(
    /** The processes in the engine's order; empty: `processes_empty`. */
    val content: Loadable<List<ProjectProcess>> = Loadable.Loading,
    val canAct: Boolean = false,
) {
    /** The processes loaded so far (none while loading). */
    val processes: List<ProjectProcess> get() = content.loaded.orEmpty()

    /** The process [processId], when the list has it. */
    fun process(processId: String): ProjectProcess? = processes.firstOrNull { it.id == processId }

    /** What the screen of process [processId] shows: the list's state, and loaded null once it is gone. */
    fun shown(processId: String): Loadable<ProjectProcess?> = when (content) {
        is Loadable.Loaded -> Loadable.Loaded(process(processId))
        Loadable.Loading -> Loadable.Loading
        Loadable.Failed -> Loadable.Failed
    }
}

/**
 * What the editor («Añadir proceso» / «Editar proceso») holds: the fields as typed, and the id of the
 * process ([isNew]: a UUID made here, the client's, as `process.define` takes).
 */
data class ProcessDraft(
    val id: String,
    val isNew: Boolean,
    val name: String = "",
    val command: String = "",
    val folder: String = "",
    val url: String = "",
) {
    /**
     * Why it cannot be saved among [processes] (the project's), checked before asking the engine as the
     * iPhone does (`ProjectProcessesPanel.validate`); null when it can.
     */
    fun validate(processes: List<ProjectProcess>): ProcessDraftError? {
        val trimmed = name.trim()
        return when {
            trimmed.isEmpty() -> ProcessDraftError.NameRequired
            command.isBlank() -> ProcessDraftError.CommandRequired
            processes.any { it.id != id && it.name.equals(trimmed, ignoreCase = true) } -> ProcessDraftError.NameTaken(trimmed)
            else -> null
        }
    }

    /** `process.define` for project [projectId]: trimmed; a blank folder or URL is none. */
    fun params(projectId: String) = ProcessDefineParams(
        projectId = projectId,
        processId = id,
        name = name.trim(),
        command = command.trim(),
        folder = folder.trim().ifEmpty { null },
        url = url.trim().ifEmpty { null },
    )

    companion object {
        /** A new process, with a fresh id. */
        fun new(): ProcessDraft = ProcessDraft(id = UUID.randomUUID().toString(), isNew = true)

        /** [process] to edit. */
        fun of(process: ProjectProcess) = ProcessDraft(
            id = process.id,
            isNew = false,
            name = process.name,
            command = process.command,
            folder = process.folder.orEmpty(),
            url = process.url.orEmpty(),
        )
    }
}

/** What the editor shows under its fields when a save did not go. */
sealed interface ProcessDraftError {
    data object NameRequired : ProcessDraftError

    data object CommandRequired : ProcessDraftError

    data class NameTaken(val name: String) : ProcessDraftError

    /** It did not reach the engine, or the engine refused it ([ActionProblem.Failed] with what it said). */
    data class Problem(val problem: ActionProblem) : ProcessDraftError
}

/** The editor open: what it holds, why the last save did not go, and whether a save is in flight. */
data class ProcessEditor(
    val draft: ProcessDraft,
    val error: ProcessDraftError? = null,
    val saving: Boolean = false,
)
