// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state.terminals

import ai.koecode.connection.CallException
import ai.koecode.koewire.ClientInfo
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.TerminalClosedReason
import kotlinx.coroutines.flow.Flow

/** A terminal of an engine: a session's (`agent`, `shell`) or a project process's (slot `process`, its id). */
data class TerminalKey(val sessionId: String, val slot: String) {
    companion object {
        /** The slot of a project process's terminal (`session_id` is the process's id). */
        const val PROCESS = "process"

        /** The slot of a session's agent's terminal (`session_id` is the session's id). */
        const val AGENT = "agent"
    }
}

/** What a screen following a terminal receives, in the order the engine sent it. */
sealed interface TerminalFrame {
    /** Bytes the PTY wrote: the buffer replayed on subscribing, then each `terminal.out`. */
    class Output(val bytes: ByteArray) : TerminalFrame {
        override fun equals(other: Any?): Boolean = other is Output && bytes.contentEquals(other.bytes)

        override fun hashCode(): Int = bytes.contentHashCode()

        override fun toString(): String = "Output(${bytes.size} bytes)"
    }

    /**
     * `terminal.driver`: who sets the size, and the size; [isMe] when this connection drives; [openOn], the device
     * where the terminal is open.
     */
    data class Driver(val clientId: String?, val cols: Int, val rows: Int, val isMe: Boolean, val openOn: TerminalOpenOn) : TerminalFrame

    /** `terminal.closed`: the PTY is gone; nothing else follows. */
    data class Closed(val reason: TerminalClosedReason) : TerminalFrame

    /**
     * The terminal was subscribed again (a new connection, or too much output waiting for the screen): what
     * follows is the engine's buffer from scratch, so the screen resets what it painted.
     */
    data object Resubscribed : TerminalFrame

    /** `terminal.subscribe` was refused (or got no answer): the screen tells it and leaves. */
    data class Failed(val error: CallException) : TerminalFrame
}

/** A device a terminal is open on, as `open_on` names it. */
data class TerminalDevice(val name: String, val kind: ClientKind, val isTablet: Boolean = false)

/** Where a terminal is open: on one device, or on none. */
sealed interface TerminalOpenOn {
    /** On this device: the screen shows it. */
    data object Here : TerminalOpenOn

    /** On another device, connected or away; [device] null when the engine names it without a name. */
    data class Elsewhere(val device: TerminalDevice?) : TerminalOpenOn

    /** On no device: nobody took it, or its user chose the chat. The screen shows it; typing in it opens it here. */
    data object Nowhere : TerminalOpenOn
}

/**
 * Where the terminal is open: `open_on_device` ([openOnDevice]) compared with this device's `welcome.terminal_device`
 * ([terminalDevice]); [openOn] names the device.
 */
internal fun terminalOpenOn(terminalDevice: String?, openOnDevice: String?, openOn: ClientInfo?): TerminalOpenOn =
    when {
        openOnDevice == null -> TerminalOpenOn.Nowhere
        openOnDevice == terminalDevice -> TerminalOpenOn.Here
        // A device the engine names without a name is «another device».
        else -> TerminalOpenOn.Elsewhere(openOn?.takeIf { it.deviceName.isNotEmpty() }?.let { TerminalDevice(it.deviceName, it.kind, it.isTablet == true) })
    }

/**
 * A terminal a screen follows: its output in order, nothing dropped. Opened with
 * `EngineStore.openTerminal`, closed by the screen when it leaves.
 */
interface TerminalFeed {
    val key: TerminalKey

    /** The frames, in order. One collector only; what arrives before it collects is kept. */
    val frames: Flow<TerminalFrame>

    /** Keystrokes (`terminal.in`, which opens the terminal here); dropped while not connected. */
    fun type(bytes: ByteArray)

    /** The view's size changed: `terminal.resize` when this connection drives, otherwise only remembered. */
    fun resize(cols: Int, rows: Int)

    /** Opens the terminal here and drives it with this size (`terminal.drive`). */
    fun drive(cols: Int, rows: Int)

    /** Stops following it (`terminal.unsubscribe`): [frames] ends. */
    fun close()
}
