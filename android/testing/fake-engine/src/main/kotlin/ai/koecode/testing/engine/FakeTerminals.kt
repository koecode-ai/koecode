// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.TerminalDriveResult
import ai.koecode.koewire.TerminalIn
import ai.koecode.koewire.TerminalReleaseResult
import ai.koecode.koewire.TerminalResizeResult
import ai.koecode.koewire.TerminalUnsubscribeResult
import ai.koecode.koewire.params
import ai.koecode.testing.engine.FakeEngine.Connection
import ai.koecode.testing.engine.FakeEngine.RpcAnswer
import ai.koecode.testing.terminal.FakeTerminal
import java.util.concurrent.ConcurrentHashMap

/**
 * The `terminal.*` of a [FakeEngine] (its [FakeEngine.terminals]): `terminal.subscribe`, `unsubscribe`,
 * `resize`, `drive`, `release` and `terminal.in`, routed by `slot` to the backend that [serve]s it (the processes'
 * `process`, the sessions' `agent`), which finds the [FakeTerminal] a `session_id` names. A slot nobody
 * serves, or a terminal its backend does not find, is `not_found`; driving a terminal one is not
 * subscribed to is `conflict`.
 */
class FakeTerminals internal constructor(engine: FakeEngine) {
    /**
     * One slot's backend: under [lock] (the one its terminals' frames are sent under), the terminal
     * [find] names for a connection, or a [FakeRpcError].
     */
    private class Slot(val lock: Any, val find: (Connection, String) -> FakeTerminal)

    private val slots = ConcurrentHashMap<String, Slot>()

    /** Serves [slot]: [find] gets the connection and the `session_id`, under [lock], and returns its terminal or throws [FakeRpcError]. */
    fun serve(slot: String, lock: Any, find: (Connection, String) -> FakeTerminal) {
        slots[slot] = Slot(lock, find)
    }

    init {
        engine.onRpc(RpcMethods.TerminalSubscribe.name) { connection, rpc ->
            val p = rpc.params(RpcMethods.TerminalSubscribe)
            within(connection, p.sessionId, p.slot) { slot, terminal ->
                val (result, then) = terminal.subscribe(connection, p.cols?.toInt(), p.rows?.toInt(), p.drive == true, p.resume == true)
                RpcAnswer.Result(result) { synchronized(slot.lock) { then() } }
            }
        }
        engine.onRpc(RpcMethods.TerminalUnsubscribe.name) { connection, rpc ->
            val p = rpc.params(RpcMethods.TerminalUnsubscribe)
            within(connection, p.sessionId, p.slot) { _, terminal -> terminal.unsubscribe(connection) }
            RpcAnswer.Result(TerminalUnsubscribeResult())
        }
        engine.onRpc(RpcMethods.TerminalResize.name) { connection, rpc ->
            val p = rpc.params(RpcMethods.TerminalResize)
            within(connection, p.sessionId, p.slot) { _, terminal -> terminal.resize(connection, p.cols.toInt(), p.rows.toInt()) }
            RpcAnswer.Result(TerminalResizeResult())
        }
        engine.onRpc(RpcMethods.TerminalDrive.name) { connection, rpc ->
            val p = rpc.params(RpcMethods.TerminalDrive)
            within(connection, p.sessionId, p.slot) { _, terminal ->
                if (!terminal.drive(connection, p.cols.toInt(), p.rows.toInt())) throw FakeRpcError(RpcErrorCode.Conflict, "not subscribed to terminal ${p.slot}")
            }
            RpcAnswer.Result(TerminalDriveResult())
        }
        engine.onRpc(RpcMethods.TerminalRelease.name) { connection, rpc ->
            val p = rpc.params(RpcMethods.TerminalRelease)
            // A terminal that is not there (an agent that is not running) has nothing open to let go here.
            try {
                within(connection, p.sessionId, p.slot) { _, terminal -> terminal.release(connection) }
            } catch (_: FakeRpcError) {
            }
            RpcAnswer.Result(TerminalReleaseResult())
        }
        engine.onMessage { connection, message ->
            if (message !is TerminalIn) return@onMessage
            val slot = slots[message.slot] ?: return@onMessage
            synchronized(slot.lock) {
                val terminal = try {
                    slot.find(connection, message.sessionId)
                } catch (_: FakeRpcError) {
                    return@onMessage // A terminal that is gone: the keystrokes go nowhere, as on the engine.
                }
                terminal.type(connection, message.data)
            }
        }
    }

    /** [block] with the terminal [sessionId] / [slotName] names for [connection], under its slot's lock. */
    private inline fun <T> within(connection: Connection, sessionId: String, slotName: String, block: (Slot, FakeTerminal) -> T): T {
        val slot = slots[slotName] ?: throw FakeRpcError(RpcErrorCode.NotFound, "no terminal slot $slotName")
        return synchronized(slot.lock) { block(slot, slot.find(connection, sessionId)) }
    }
}
