// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.ProcessDefineResult
import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.ProcessRemoveResult
import ai.koecode.koewire.ProcessRemoved
import ai.koecode.koewire.ProcessRestartResult
import ai.koecode.koewire.ProcessStartResult
import ai.koecode.koewire.ProcessStopResult
import ai.koecode.koewire.ProcessUpsert
import ai.koecode.koewire.ProjectProcess
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError
import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.testing.scenario.catalogText
import ai.koecode.testing.terminal.FakeTerminal
import java.util.UUID

/**
 * The project processes of a [FakeEngine], kept in memory, with the
 * semantics the schema gives `process.list` / `define` / `start` / `stop` / `restart` / `remove`
 * (protocol/schema/koewire/rpc/process.*.json) and the engine's rules (daemon `internal/domain/processes`):
 *
 * - every change is told as `process.upsert` (the whole process, with a new `rev`) or `process.removed`;
 * - a name is unique in its project regardless of case, and a process id among all projects (`conflict`);
 * - a running process is not started again (`already_running`); stopping writes Ctrl+C into its terminal
 *   and it ends `stopped`; [finish] ends a run by itself (`exited` with 0, `failed` otherwise);
 * - a run that cannot be launched ([launchFails]) ends `failed` with -1 and answers `unavailable`;
 * - each refusal carries, as `detail`, the engine's reason for a person: a `process_error_*` text of the
 *   catalog ([catalogText]).
 *
 * Each run has a fake terminal ([FakeTerminal], served by the engine's [FakeEngine.terminals] with slot
 * `process` and `session_id` = the process id): it writes a few coloured lines when it starts, echoes
 * `terminal.in`, tells `terminal.driver` and, when the run ends, `terminal.closed {exited}` to its subscribers. A new run continues the last one's screen
 * after a dim separator, and whoever subscribes gets the screen so far (`buffer`), also once it ended
 * (then `terminal.closed`). A process that never ran has no terminal (`not_found`).
 */
class FakeProcesses(
    private val engine: FakeEngine,
    /** The projects the engine knows and their root folders (where a relative folder starts). */
    val projects: FakeProjects = FakeProjects(),
    /** Milliseconds since 1970, for `created_at` and the run dates. */
    private val wallClock: () -> Long = System::currentTimeMillis,
) {
    /** Whether a run cannot be launched (its folder does not exist, its shell failed). */
    @Volatile var launchFails: (ProjectProcess) -> Boolean = { false }

    // Changes, their events and the terminals' frames under one lock: the wire's order is the lock's.
    private val lock = Any()
    private val processes = LinkedHashMap<String, Run>()
    private var lastRev = 0L
    private var lastPid = 4_100L

    /** A process and the terminal of its last run (null while it never ran). */
    private class Run(var process: ProjectProcess, var terminal: FakeTerminal? = null)

    init {
        engine.handle(RpcMethods.ProcessList) { p ->
            synchronized(lock) {
                val all = processes.values.map { it.process }
                val projectId = p.projectId?.let(projects::known)
                val listed = if (projectId == null) all.groupBy { it.projectId }.values.flatten() else all.filter { it.projectId == projectId }
                ProcessListResult(processes = listed)
            }
        }
        engine.handle(RpcMethods.ProcessDefine) { p ->
            synchronized(lock) {
                val projectId = projects.known(p.projectId)
                val name = p.name.trim().ifEmpty { throw FakeRpcError(RpcErrorCode.InvalidParams, "empty name", catalogText("process_error_name_required")) }
                val command = p.command.trim().ifEmpty { throw FakeRpcError(RpcErrorCode.InvalidParams, "empty command", catalogText("process_error_command_required")) }
                val id = p.processId?.trim()?.lowercase()
                val existing = when {
                    id != null -> processes[id]?.also {
                        if (it.process.projectId != projectId) throw FakeRpcError(RpcErrorCode.Conflict, "process $id belongs to another project", catalogText("process_error_id_taken"))
                    }
                    else -> processes.values.firstOrNull { it.process.projectId == projectId && it.process.name.equals(name, ignoreCase = true) }
                }
                val taken = processes.values.any {
                    it !== existing && it.process.projectId == projectId && it.process.name.equals(name, ignoreCase = true)
                }
                if (taken) throw FakeRpcError(RpcErrorCode.Conflict, "another process of the project is called $name", catalogText("process_error_name_taken", "name" to name))
                val folder = p.folder?.trim()?.ifEmpty { null }
                val url = p.url?.trim()?.ifEmpty { null }
                val process = existing?.process?.copy(name = name, command = command, folder = folder, url = url)
                    ?: ProjectProcess(
                        id = id ?: UUID.randomUUID().toString(), projectId = projectId, rev = 0, name = name, command = command,
                        folder = folder, url = url, createdAt = wallClock(), state = ProjectProcessState.Idle,
                    )
                val run = existing ?: Run(process).also { processes[process.id] = it }
                ProcessDefineResult(process = publish(run, process), created = existing == null)
            }
        }
        engine.handle(RpcMethods.ProcessStart) { p ->
            synchronized(lock) {
                val run = find(p.projectId, p.processId)
                if (run.alive) return@synchronized ProcessStartResult(process = run.process, alreadyRunning = true)
                ProcessStartResult(process = start(run))
            }
        }
        engine.handle(RpcMethods.ProcessStop) { p ->
            synchronized(lock) { ProcessStopResult(process = stop(find(p.projectId, p.processId))) }
        }
        engine.handle(RpcMethods.ProcessRestart) { p ->
            synchronized(lock) {
                val run = find(p.projectId, p.processId)
                stop(run)
                ProcessRestartResult(process = start(run))
            }
        }
        engine.handle(RpcMethods.ProcessRemove) { p ->
            synchronized(lock) {
                val run = find(p.projectId, p.processId)
                stop(run)
                processes.remove(run.process.id)
                engine.emit(ProcessRemoved(projectId = run.process.projectId, processId = run.process.id))
                ProcessRemoveResult()
            }
        }

        engine.terminals.serve(SLOT, lock) { _, sessionId -> terminal(sessionId) }
    }

    /**
     * Gives the engine these processes (no event: the clients load them). One that is not `idle` gets a
     * terminal with its start lines, ended unless it runs.
     */
    fun seed(seeded: List<ProjectProcess>) = synchronized(lock) {
        for (process in seeded) {
            lastRev = maxOf(lastRev, process.rev)
            val run = Run(process)
            if (process.state != ProjectProcessState.Idle) {
                run.terminal = FakeTerminal(process.id, SLOT).also {
                    it.write(startLines(process))
                    if (!run.alive) it.end()
                }
            }
            processes[process.id] = run
        }
    }

    /** The process [processId] now, if there is one. */
    fun process(processId: String): ProjectProcess? = synchronized(lock) { processes[processId]?.process }

    /** Ends the run of [processId] by itself: `exited` with code 0, `failed` with any other. */
    fun finish(processId: String, exitCode: Int) = synchronized(lock) {
        val run = processes[processId]?.takeIf { it.alive } ?: return@synchronized
        end(run, if (exitCode == 0) ProjectProcessState.Exited else ProjectProcessState.Failed, exitCode.toLong())
    }

    // --- Runs ------------------------------------------------------------------------------------------

    private val Run.alive: Boolean get() = process.state == ProjectProcessState.Running || process.state == ProjectProcessState.Stopping

    private fun find(projectId: String, processId: String): Run {
        projects.known(projectId)
        return processes[processId]?.takeIf { it.process.projectId == projectId } ?: throw FakeRpcError(RpcErrorCode.NotFound, "no process $processId", catalogText("process_error_not_found"))
    }

    /** [process] with a new `rev`, kept in [run] and told as `process.upsert`. */
    private fun publish(run: Run, process: ProjectProcess): ProjectProcess {
        run.process = process.copy(rev = ++lastRev)
        engine.emit(ProcessUpsert(process = run.process))
        return run.process
    }

    private fun start(run: Run): ProjectProcess {
        val process = run.process
        val folder = process.folder
        val root = projects.rootOf(process.projectId)
        val relative = folder == null || !(folder.startsWith("/") || folder.startsWith("~"))
        if (relative && root == null) throw FakeRpcError(RpcErrorCode.InvalidParams, "the project has no root folder", catalogText("process_error_no_root"))
        val directory = if (relative) listOfNotNull(root, folder).joinToString("/") else folder
        val now = wallClock()
        if (launchFails(process)) {
            publish(run, process.copy(state = ProjectProcessState.Failed, exitCode = -1, pid = null, startedAt = now, endedAt = now, workingDirectory = directory))
            throw FakeRpcError(RpcErrorCode.Unavailable, "could not launch ${process.command}", catalogText("process_error_launch", "command" to process.command))
        }
        val previous = run.terminal
        val screen = previous?.let { it.screen() + separator() } ?: ByteArray(0)
        run.terminal = FakeTerminal(process.id, SLOT, screen, previous?.cols ?: FakeTerminal.DEFAULT_COLS, previous?.rows ?: FakeTerminal.DEFAULT_ROWS)
        val started = publish(
            run,
            process.copy(state = ProjectProcessState.Running, pid = ++lastPid, exitCode = null, startedAt = now, endedAt = null, workingDirectory = directory),
        )
        run.terminal?.write(startLines(started))
        return started
    }

    /** Stops [run] if it runs (Ctrl+C in its terminal, `stopping`, then `stopped`); its process as it is then. */
    private fun stop(run: Run): ProjectProcess {
        if (!run.alive) return run.process
        publish(run, run.process.copy(state = ProjectProcessState.Stopping))
        run.terminal?.write("^C\r\n".toByteArray())
        return end(run, ProjectProcessState.Stopped, null)
    }

    private fun end(run: Run, state: ProjectProcessState, exitCode: Long?): ProjectProcess {
        val ended = publish(run, run.process.copy(state = state, exitCode = exitCode, pid = null, endedAt = wallClock()))
        run.terminal?.end()
        return ended
    }

    /** The terminal of the process [sessionId] (under [lock]): `not_found` unless it is a process's that ran. */
    private fun terminal(sessionId: String): FakeTerminal =
        processes[sessionId]?.terminal ?: throw FakeRpcError(RpcErrorCode.NotFound, "process $sessionId has not run")

    private fun separator(): ByteArray = "\r\n\u001b[2m── Restarted · ${wallClock()} ──\u001b[0m\r\n\r\n".toByteArray()

    companion object {
        /** The slot of a process's terminal (`session_id` = the process id). */
        const val SLOT = "process"

        /** What a run writes when it starts: its command, dim; a green tick, 256-colour orange, and its URL underlined. */
        fun startLines(process: ProjectProcess): ByteArray = buildString {
            append("\u001b[2m$ ${process.command}\u001b[0m\r\n")
            append("\u001b[1;32m✓\u001b[0m ${process.name} \u001b[38;5;208mready\u001b[0m")
            process.url?.let { append(" on \u001b[4;36m$it\u001b[0m") }
            append("\r\n\u001b[33mwaiting for changes…\u001b[0m\r\n")
        }.toByteArray()

        /** A process to [seed], `idle` and created at 0 unless told otherwise; a running one has a pid. */
        fun process(
            id: String,
            projectId: String,
            name: String,
            command: String,
            state: ProjectProcessState = ProjectProcessState.Idle,
            folder: String? = null,
            url: String? = null,
            rev: Long = 1,
        ) = KoeWireFixtures.process(
            id, projectId, name, command, state, rev, folder, url, pid = if (state == ProjectProcessState.Running) 4_000 else null,
        )
    }
}
