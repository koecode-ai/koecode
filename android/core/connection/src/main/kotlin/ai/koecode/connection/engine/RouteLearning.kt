// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.call
import ai.koecode.connection.log
import ai.koecode.connection.koewire.KoeWireSession
import ai.koecode.connection.tunnel.LoopbackTunnelDialer
import ai.koecode.connection.tunnel.TunnelWay
import ai.koecode.koewire.DirectAddress
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.LocalNetworkChanged
import ai.koecode.koewire.LocalNetworkStatusParams
import ai.koecode.koewire.RelayKind
import ai.koecode.koewire.RemoteChanged
import ai.koecode.koewire.RemoteState
import ai.koecode.koewire.RemoteStatusParams
import ai.koecode.koewire.RemoteTailcatParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcErrorCode
import java.io.IOException
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/** One authenticated winner. Only the reader (including buffered replay) submits changes. */
internal class RouteLearning(
    private val session: KoeWireSession,
    private val engine: PairedEngine,
    private val registry: EngineRegistry,
    private val way: TunnelWay,
    private val tunnels: LoopbackTunnelDialer,
    private val scope: CoroutineScope,
    private val logger: ConnectionLogger,
    private val snapshots: ConnectionSettings,
    private val active: () -> Boolean,
) {
    // Calls can start concurrently. Only the reader advances the accepted positions.
    private class Revision {
        private val counter = AtomicLong()
        private var lastSetter = 0L
        @Volatile var applied = 0L
            private set

        fun next() = counter.incrementAndGet()

        fun changed() {
            applied = next()
        }

        fun accept(sent: Long, setter: Boolean): Boolean {
            if (setter) {
                if (sent <= lastSetter) return false
                lastSetter = sent
                changed()
            } else {
                if (sent <= applied) return false
                applied = sent
            }
            return true
        }
    }

    private val directRevision = Revision()
    private val tunnelRevision = Revision()
    private val attached = CompletableDeferred<Unit>()
    private var lastEvent: Job? = null

    init {
        session.observeCall = ::observe
    }

    private fun current(stored: PairedEngine) = active() && stored.spkiPin == engine.spkiPin &&
        stored.deviceId == engine.deviceId

    fun attach() {
        if (active()) snapshots.attach(session)
    }

    fun start() {
        attached.complete(Unit)
        request { session.call(RpcMethods.LocalNetworkStatus, LocalNetworkStatusParams()) }
        request { session.call(RpcMethods.RemoteStatus, RemoteStatusParams()) }
    }

    private fun request(readSettings: Boolean = true, block: suspend () -> Unit) {
        scope.launch {
            attached.await()
            if (!active()) return@launch
            try {
                block()
            } catch (e: CallException) {
                if (readSettings) snapshots.update(session) {
                    val result = when ((e as? CallException.Remote)?.code) {
                        RpcErrorCode.Unauthorized -> SettingsResult.Denied
                        else -> SettingsResult.ReadFailed
                    }
                    it.copy(result = result)
                }
                logger.log("route_request_failed", "error" to e::class.simpleName)
            } catch (e: IOException) {
                logger.log("engine_store_failed", "error" to e::class.simpleName)
            }
        }
    }

    private fun register() {
        val revision = tunnelRevision.applied
        request(readSettings = false) {
            val key = registry.nodeKey(engine.id, ::current) ?: return@request
            if (active() && revision == tunnelRevision.applied) {
                session.call(RpcMethods.RemoteTailcat, RemoteTailcatParams(key.publicKey.toString()))
            }
        }
    }

    // Events can arrive during adoption. Serialize their writes without blocking the adoption
    // monitor or waiting for the RPC that a running event starts.
    fun event(frame: Frame) {
        // Replayed events still reach subscribers, but cannot replace current routes or consume migration.
        if ((frame.seq ?: return) <= session.host.lastSeq) return
        when (val message = frame.message) {
            is LocalNetworkChanged -> {
                directRevision.changed()
                snapshots.update(session) { it.copy(direct = message.status) }
                enqueue { direct(message.status.addresses) }
            }
            is RemoteChanged -> {
                tunnelRevision.changed()
                snapshots.update(session) {
                    it.copy(tunnel = TunnelSettings(message.enabled, message.state, message.relay ?: it.tunnel?.relay,
                        message.relayFixed ?: it.tunnel?.fixed ?: false, message.reason))
                }
                when {
                    !message.enabled || message.relay?.kind == RelayKind.None -> enqueue { tunnel(null) }
                    message.state == RemoteState.Running -> register()
                }
            }
            else -> Unit
        }
    }

    private fun enqueue(write: suspend () -> Unit) {
        val previous = lastEvent
        lastEvent = scope.launch {
            previous?.join()
            save(write)
        }
    }

    suspend fun drain() {
        lastEvent?.join()
    }

    // Capture the revision when sending a read. A newer event or setter takes precedence.
    // Matched setter answers must commit before the reader processes the following close.
    private fun observe(method: String): (suspend (KoeValue.Obj) -> Unit)? {
        val revision = when (method) {
            RpcMethods.LocalNetworkStatus.name, RpcMethods.LocalNetworkSet.name -> directRevision
            RpcMethods.RemoteStatus.name, RpcMethods.RemoteTailcat.name,
            RpcMethods.RemoteSet.name, RpcMethods.RemoteRotate.name -> tunnelRevision
            else -> return null
        }
        val atSend = revision.next()
        return answer@{ value ->
            val setter = method == RpcMethods.LocalNetworkSet.name || method == RpcMethods.RemoteSet.name || method == RpcMethods.RemoteRotate.name
            if (!revision.accept(atSend, setter)) return@answer
            drain()
            save {
                when (method) {
                    RpcMethods.LocalNetworkStatus.name, RpcMethods.LocalNetworkSet.name -> {
                        val status = if (setter) RpcMethods.LocalNetworkSet.result(value).status else RpcMethods.LocalNetworkStatus.result(value).status
                        snapshots.update(session) { it.copy(direct = status, pending = it.pending && !setter) }
                        direct(status.addresses)
                    }
                    RpcMethods.RemoteTailcat.name -> {
                        RpcMethods.RemoteTailcat.result(value).address?.let { tunnel(it) }
                    }
                    else -> {
                        val rotate = method == RpcMethods.RemoteRotate.name
                        val status = when {
                            rotate -> RpcMethods.RemoteRotate.result(value).status
                            setter -> RpcMethods.RemoteSet.result(value).status
                            else -> RpcMethods.RemoteStatus.result(value).status
                        }
                        snapshots.update(session) {
                            it.copy(tunnel = TunnelSettings(status.enabled, status.state, status.relay, status.relayFixed == true, status.reason),
                                pending = it.pending && !setter, result = if (rotate) SettingsResult.Rotated else it.result)
                        }
                        when {
                            !status.enabled || status.relay?.kind == RelayKind.None -> tunnel(null)
                            else -> {
                                if (setter && status.address != null) tunnel(status.address)
                                if (status.state == RemoteState.Running) register()
                            }
                        }
                    }
                }
            }
        }
    }

    private suspend fun save(write: suspend () -> Unit) {
        if (!active()) return
        try {
            write()
        } catch (e: IOException) {
            logger.log("engine_store_failed", "error" to e::class.simpleName)
        }
    }

    private suspend fun direct(addresses: List<DirectAddress>?) {
        registry.replaceAddresses(engine.id, engine.spkiPin, addresses, ::current)
    }

    private suspend fun tunnel(address: String?) {
        if (address != null) {
            try {
                PairingLink.checkTailcat(address)
            } catch (_: IllegalArgumentException) {
                return
            }
        }
        val stored = registry.setTailcat(engine.id, address, ::current) ?: return
        if (way.tailcat != null && stored.tailcat != way.tailcat.tailcat) {
            attached.await()
            tunnels.detach(session)
        }
    }
}
