// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.connection.engine.EngineConnections
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.engine.EngineRemoved
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.state.ClientState
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/**
 * The paired engines and their connections, as Settings and a host's detail use them: the registry,
 * [EngineConnections] and the [ClientState] (each host's connection state, as the rest of the app sees
 * it) in the app; a fake in the tests.
 */
interface EngineDirectory {
    /** The engines shown ([EngineRegistry.shown]). */
    val engines: StateFlow<List<PairedEngine>>

    /** The paired engines out of view without Pro ([EngineRegistry.hidden]): listed, never connected. */
    val hidden: StateFlow<List<PairedEngine>>

    /** Each host's connection state, by engine id; a host without a connection is absent. */
    val client: StateFlow<ClientState>

    /** The hosts unpaired, also those the connection unpaired on its own. */
    val removed: Flow<EngineRemoved>

    /** The user's «Connect»: the engine connects again, the others stay as they are. */
    fun connect(engineId: String)

    /** The user's «Disconnect»: the engine stays off until «Connect». */
    fun disconnect(engineId: String)

    /** Writes the registry's file (on the registry's I/O dispatcher). */
    suspend fun setRemoteHost(engineId: String, host: String?)

    /** Tells the host and writes the registry's file: off the main thread. */
    suspend fun unpair(engineId: String)

    companion object {
        fun of(
            registry: EngineRegistry,
            connections: EngineConnections,
            client: StateFlow<ClientState>,
        ): EngineDirectory = object : EngineDirectory {
            override val engines = registry.shown
            override val hidden = registry.hidden
            override val client = client
            override val removed = registry.removed
            override fun connect(engineId: String) = connections.connect(engineId)
            override fun disconnect(engineId: String) = connections.disconnect(engineId)
            override suspend fun setRemoteHost(engineId: String, host: String?) {
                checkNotNull(registry.setRemoteHost(engineId, host))
            }
            override suspend fun unpair(engineId: String) {
                connections.unpairTellingHost(engineId)
            }
        }
    }
}

/** A paired engine and the state of its connection (null: none yet). */
data class EngineRow(
    val engine: PairedEngine,
    val state: ConnectionState?,
    val notice: ConnectionNotice? = null,
)

/**
 * Settings › Connection and a host's detail: the paired engines with their live state, and what the
 * user does to them. The registry writes its file on its own I/O dispatcher, never from the screen; a
 * write that fails is told to the user.
 */
class EnginesViewModel(private val directory: EngineDirectory) : ViewModel() {
    val hosts: StateFlow<List<EngineRow>> =
        combine(directory.engines, directory.client) { engines, client ->
            engines.map { engine ->
                val view = client.engine(engine.id)
                EngineRow(engine, view?.host, view?.notice)
            }
        }.stateIn(viewModelScope, SharingStarted.Eagerly, directory.engines.value.map { EngineRow(it, null) })

    /** The paired engines out of view without Pro, «Needs Pro», after [hosts]. */
    val hidden: StateFlow<List<PairedEngine>> get() = directory.hidden

    /** A host the connection unpaired on its own, or the user did, as it happens. */
    val removed: Flow<EngineRemoved> get() = directory.removed

    private val _remoteSaved = MutableSharedFlow<Boolean>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    /** Whether each remote host typed was saved. */
    val remoteSaved: SharedFlow<Boolean> = _remoteSaved.asSharedFlow()

    fun connect(engineId: String) = directory.connect(engineId)

    fun disconnect(engineId: String) = directory.disconnect(engineId)

    private val _unpairFailed = MutableSharedFlow<Unit>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    /** An unpairing that could not be saved: the host stays paired. */
    val unpairFailed: SharedFlow<Unit> = _unpairFailed.asSharedFlow()

    fun setRemoteHost(engineId: String, host: String?) {
        viewModelScope.launch {
            val saved = succeeds { directory.setRemoteHost(engineId, host) }
            _remoteSaved.emit(saved)
        }
    }

    /** Unpairs this host only; the registry's change takes it off the list (and closes its detail). */
    fun unpair(engineId: String) {
        viewModelScope.launch {
            if (!succeeds { directory.unpair(engineId) }) _unpairFailed.emit(Unit)
        }
    }

    /** Runs [write]: whether it was done. A failure is the user's to see; cancellation goes on as itself. */
    private suspend fun succeeds(write: suspend () -> Unit): Boolean = try {
        write()
        true
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        false
    }
}
