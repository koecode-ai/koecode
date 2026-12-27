// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.terminal

import ai.koecode.koewire.ClientInfo
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionKind
import ai.koecode.koewire.SessionStatus
import ai.koecode.testing.scenario.Applied

/**
 * The agents' terminals of the fake engine's sessions (`terminal.*` with `slot: agent`, `session_id` = the
 * session): one [FakeTerminal] per agent session that runs (a shell session has none), opened
 * with a prompt, echoing what is typed. When the session stops or goes away its subscribers get
 * `terminal.closed {exited}` and the terminal is gone (`not_found` until the session runs again, with a
 * new one).
 *
 * A new terminal is open on the device its session says (`agent_terminal_open_on`), and each change of that device
 * is told to [onOpenDevice], for the host to patch the session.
 *
 * The host follows its sessions ([follow], [apply]) and serves the slot under [lock]; nothing here
 * calls the host back but [onOpenDevice], under [lock], which must not wait for the host's own lock (the host may hold
 * it when it calls in).
 */
class FakeAgentTerminals {
    /** Guards every terminal here, and the frames they send. */
    val lock = Any()

    /**
     * A session's agent terminal went from device [from] to device [to] (null: none; to none, [from]'s user chose the
     * chat), as the engine patches it.
     */
    @Volatile var onOpenDevice: (sessionId: String, from: String?, to: String?) -> Unit = { _, _, _ -> }

    /** By session id in lower case: ids are compared without case. */
    private val terminals = HashMap<String, FakeTerminal>()

    /** The agent terminal of [sessionId], if its agent runs. Call under [lock]. */
    fun find(sessionId: String): FakeTerminal? = terminals[sessionId.lowercase()]

    /** Starts over with [sessions]: every terminal ends, the sessions whose agent runs get a new one. */
    fun follow(sessions: List<Session>) = synchronized(lock) {
        terminals.values.forEach(FakeTerminal::end)
        terminals.clear()
        sessions.forEach { changed(null, it) }
    }

    /** What the script did, told by the host after its own message: the sessions' terminals follow it. */
    fun apply(applied: Applied) = when (applied) {
        is Applied.SessionChanged -> changed(applied.before, applied.after)
        is Applied.SessionAdded -> changed(null, applied.session)
        is Applied.SessionRemoved -> changed(applied.session, null)
        is Applied.ItemChanged -> Unit
    }

    /** A session changed ([before] null: it was added; [after] null: it was removed). */
    private fun changed(before: Session?, after: Session?) = synchronized(lock) {
        val id = (after ?: before)?.id ?: return@synchronized
        if (after != null && after.hasAgent) {
            if (find(id) == null) {
                terminals[id.lowercase()] = FakeTerminal(id, SLOT, prompt(after), openOnDevice = after.agentTerminalOpenOn) { from, to -> onOpenDevice(id, from, to) }
            }
        } else {
            terminals.remove(id.lowercase())?.end()
        }
    }

    /** Writes [text] into the agent terminal of [sessionId] (the agent printing); false when it has none. */
    fun print(sessionId: String, text: String): Boolean = synchronized(lock) {
        val terminal = find(sessionId) ?: return@synchronized false
        terminal.write(text.toByteArray())
        true
    }

    /**
     * Another device of the host ([viewer]) subscribes to the agent terminal of [sessionId] and drives
     * it at [cols] × [rows], so it is open there: the others are told `terminal.driver`. False when the session has none.
     */
    fun driveFromOtherDevice(sessionId: String, viewer: TerminalViewer = OtherDevice(), cols: Int = 100, rows: Int = 30): Boolean =
        synchronized(lock) {
            val terminal = find(sessionId) ?: return@synchronized false
            terminal.subscribeNow(viewer, cols, rows, drive = true)
            true
        }

    /** The agent terminal of [sessionId], running, opens on device [deviceId] ([FakeTerminal.openAway]). */
    fun openAway(sessionId: String, deviceId: String, info: ClientInfo?) = synchronized(lock) { find(sessionId)?.openAway(deviceId, info) }

    /** The agent terminal of [sessionId] as it is now, null when the session has none. */
    fun snapshot(sessionId: String): FakeTerminal.Snapshot? = synchronized(lock) { find(sessionId)?.snapshot() }

    companion object {
        /** The slot of a session's agent terminal. */
        const val SLOT = "agent"

        /** Whether a session has an agent running, and so its terminal: an agent's (not a shell's), starting or running. */
        val Session.hasAgent: Boolean get() = kind == SessionKind.Agent && status != SessionStatus.Stopped

        /** What a new agent terminal shows: a dim header with the session's folder, and the prompt. */
        fun prompt(session: Session): ByteArray = buildString {
            append("\u001b[38;5;208m✻\u001b[0m \u001b[1m${session.name}\u001b[0m\r\n")
            append("\u001b[2m  cwd: ${session.fullPath}\u001b[0m\r\n")
            append("\r\n\u001b[1;36m>\u001b[0m ")
        }.toByteArray()
    }
}
