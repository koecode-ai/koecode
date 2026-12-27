// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.connection

import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.R
import ai.koecode.connection.engine.ConfirmedPath
import ai.koecode.connection.engine.EnginePath
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.state.ClientState
import ai.koecode.state.EngineState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.engine.EngineRemoved
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.transport.TunnelPath
import java.io.IOException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class EnginesViewModelTest {
    @get:Rule val main = MainDispatcherRule()

    private class FakeDirectory : EngineDirectory {
        override val engines = MutableStateFlow(listOf(engine("mac"), engine("linux")))
        override val hidden = MutableStateFlow(emptyList<PairedEngine>())
        override val client = MutableStateFlow(ClientState(emptyList()))
        override val removed = MutableSharedFlow<EngineRemoved>()
        val calls = mutableListOf<String>()
        var failWrites = false

        override fun connect(engineId: String) {
            calls += "connect $engineId"
        }
        override fun disconnect(engineId: String) {
            calls += "disconnect $engineId"
        }
        override suspend fun setRemoteHost(engineId: String, host: String?) {
            if (failWrites) throw IOException("disk full")
            calls += "remote $engineId $host"
        }
        override suspend fun unpair(engineId: String) {
            if (failWrites) throw IOException("disk full")
            calls += "unpair $engineId"
        }
    }

    @Test
    fun onlyHttpsRelayUrlsCanBeSubmitted() {
        assertTrue(validRelayUrl("https://relay.example:443/map"))
        assertFalse(validRelayUrl("http://relay.example"))
        assertFalse(validRelayUrl("https://"))
        assertFalse(validRelayUrl("https://user@relay.example"))
    }

    @Test
    fun routeLabelsRequireCurrentEvidence() {
        assertEquals(R.string.engine_card_direct, connectionRouteLabel(ConfirmedPath(EnginePath.Lan)))
        assertEquals(R.string.engine_card_direct, connectionRouteLabel(ConfirmedPath(EnginePath.Tunnel(TunnelPath.Direct))))
        assertEquals(R.string.engine_card_relay, connectionRouteLabel(ConfirmedPath(EnginePath.Tunnel(TunnelPath.Relay))))
        assertEquals(R.string.remote_access, connectionRouteLabel(ConfirmedPath(EnginePath.Tunnel(null))))
        assertEquals(R.string.connected, connectionRouteLabel(ConfirmedPath(EnginePath.Lan, lostAtMs = 100)))
        assertEquals(R.string.connected, connectionRouteLabel(null))
    }

    @Test
    fun eachHostComesWithItsConnectionState() = runTest {
        val directory = FakeDirectory()
        val model = EnginesViewModel(directory)
        assertEquals(listOf("mac" to null, "linux" to null), model.hosts.value.map { it.engine.id to it.state })

        val connected = ConnectionState.Connecting(ConnectionRoute.Host("mac.local"))
        directory.client.value = ClientState(listOf(EngineView("mac", "mac", EngineStatus.Connecting, connected,
            EngineState("mac"), notice = ConnectionNotice.Connecting)))
        assertEquals(listOf(ConnectionNotice.Connecting, null), model.hosts.value.map { it.notice })
        assertEquals(listOf("mac" to connected, "linux" to null), model.hosts.value.map { it.engine.id to it.state })

        directory.engines.value = listOf(engine("linux"))
        assertEquals(listOf("linux"), model.hosts.value.map { it.engine.id })
    }

    @Test
    fun whetherARemoteHostWasSavedIsReported() = runTest {
        val directory = FakeDirectory()
        val model = EnginesViewModel(directory)

        // Listening first, as the screen does: the answer is not kept for a late listener.
        val saved = async { model.remoteSaved.first() }
        runCurrent()
        model.setRemoteHost("mac", "mac.tailnet.ts.net")
        assertTrue(saved.await())
        assertEquals(listOf("remote mac mac.tailnet.ts.net"), directory.calls)

        directory.failWrites = true
        val notSaved = async { model.remoteSaved.first() }
        runCurrent()
        model.setRemoteHost("mac", "other")
        assertFalse(notSaved.await())
    }

    @Test
    fun unpairingAndConnectingGoToTheirHostOnly() = runTest {
        val directory = FakeDirectory()
        val model = EnginesViewModel(directory)
        model.connect("mac")
        model.disconnect("linux")
        model.unpair("mac")
        advanceUntilIdle()
        assertEquals(listOf("connect mac", "disconnect linux", "unpair mac"), directory.calls)

        // A failed write is not the screen's crash: the user is told.
        directory.failWrites = true
        val failed = async { model.unpairFailed.first() }
        runCurrent()
        model.unpair("linux")
        advanceUntilIdle()
        assertTrue(failed.isCompleted)
    }

    private companion object {
        fun engine(id: String) = pairedEngine(id = id, name = id, localHost = "$id.local", port = 4317, deviceId = null, addedAt = 0)
    }
}
