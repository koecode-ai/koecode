// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.web.PreviewEngineDevice
import ai.koecode.connection.engine.*
import ai.koecode.koewire.*
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test

class ConnectionSettingsDeviceTest {
    @get:Rule val compose = createComposeRule()

    @Test fun pairedDeviceEditsAndReadsBackFromAnIsolatedEngine() {
        val engine = PreviewEngineDevice.fromArguments()
        assumeTrue(engine != null)
        val graph = InstrumentationRegistry.getInstrumentation().targetContext.appGraph
        FakeHosts.unpairAll(graph)
        PreviewEngineDevice.trustTestRelay(true)
        try {
            assertTrue(engine!!.link.hosts.isEmpty())
            val paired = PreviewEngineDevice.pair(graph, engine.link) {
                it == ConnectionRoute.Tailcat
            }
            runBlocking {
                withTimeout(45000) {
                    val store = graph.client.engineStores.first { list -> list.any { it.engineId == paired.id } }.first { it.engineId == paired.id }
                    val state = store.connectionSettings
                    val initial = state.first { it.editable }
                    assertTrue(initial.tunnel!!.fixed)
                    assertEquals(false, initial.direct?.enabled)
                    suspend fun edit(change: ConnectionEdit, accepted: (ConnectionSnapshot) -> Boolean) {
                        val before = state.value
                        store.editConnections(before, change)
                        val result = state.first { it != before && !it.pending && (accepted(it) || it.result != null) }
                        assertTrue("Unexpected response: ${result.result}", accepted(result))
                    }
                    suspend fun awaitHostRead(step: String) {
                        val cache = InstrumentationRegistry.getInstrumentation().targetContext.cacheDir
                        val marker = File(cache, "settings-${engine.apiPort}-$step")
                        assertTrue(marker.createNewFile())
                        while (marker.exists()) delay(50)
                    }
                    suspend fun readDirect(step: String, enabled: Boolean, address: String) {
                        state.first { it.editable && it.direct?.enabled == enabled && it.direct?.additionalAddress.orEmpty() == address }
                        val read = store.call(RpcMethods.LocalNetworkStatus, LocalNetworkStatusParams()).status
                        assertEquals(enabled, read.enabled)
                        assertEquals(address, read.additionalAddress.orEmpty())
                        if (!enabled) assertTrue(read.addresses.orEmpty().isEmpty())
                        awaitHostRead(step)
                    }
                    // The host adds an address after the phone opens the port.
                    edit(ConnectionEdit.Direct(true)) { it.direct?.enabled == true }
                    readDirect("opened", true, "")
                    readDirect("added", true, "studio.example")
                    graph.registry.engines.first { list -> list.single().routes.rows.any { it.kind == DirectAddressKind.Additional } }
                    edit(ConnectionEdit.Address("127.0.0.1")) { it.result == SettingsResult.InvalidAddress }
                    readDirect("rejected", true, "studio.example")
                    graph.registry.setRemoteHost(paired.id, "manual.example:9876")
                    val rows = graph.registry.get(paired.id)!!.routes
                    assertEquals(DirectRoute("manual.example", 9876), rows.additional)
                    graph.registry.setRemoteHost(paired.id, null)
                    assertEquals(rows.rows, graph.registry.get(paired.id)!!.routes.rows)
                    // The host sees the replacement, closes direct, then reopens it after the clear.
                    edit(ConnectionEdit.Address("desk.example:9999")) { it.direct?.additionalAddress == "desk.example:9999" }
                    readDirect("replaced", true, "desk.example:9999")
                    readDirect("closed", false, "desk.example:9999")
                    edit(ConnectionEdit.Address("")) { it.direct?.additionalAddress.orEmpty().isEmpty() }
                    readDirect("cleared", false, "")
                    readDirect("reopened", true, "")
                    graph.registry.engines.first { list -> list.single().routes.rows.none { it.kind == DirectAddressKind.Additional } }
                    edit(ConnectionEdit.Direct(false)) { it.direct?.enabled == false }
                    readDirect("disabled", false, "")
                    assertTrue(state.value.localOnly(ConnectionEdit.Remote(false)))
                    assertEquals(initial.tunnel?.relay, store.call(RpcMethods.RemoteStatus, RemoteStatusParams()).status.relay)
                    edit(ConnectionEdit.Remote(false)) { it.tunnel?.enabled == false }
                    val offline = state.first { !it.online }
                    assertTrue(offline.localOnly())
                    assertNull(offline.result)
                    awaitHostRead("disconnected")
                }
            }
        } finally {
            FakeHosts.unpairAll(graph)
            PreviewEngineDevice.trustTestRelay(false)
        }
    }
}
