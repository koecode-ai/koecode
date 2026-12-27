// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.state.EngineLink
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

/** Which connections the registrar is told about: each session of an engine that announces push_relay. */
class PushConnectionsTest {
    @Test
    fun `each new session is a new connection, and an engine without push_relay is none`() = runTest(UnconfinedTestDispatcher()) {
        val e1 = PushTestLink("e1")
        val e2 = PushTestLink("e2")
        val links = MutableStateFlow<List<EngineLink>>(listOf(e1))
        val seen = mutableListOf<Set<EngineConnectionRef>>()
        backgroundScope.launch { pushRelayConnections(links).collect { seen += it } }
        assertEquals(listOf(emptySet<EngineConnectionRef>()), seen)

        val first = PushTestSession()
        e1.session.value = first
        assertEquals(setOf(EngineConnectionRef("e1", first)), seen.last())
        // Gone and back with nothing else changed: the new session is still a new connection.
        e1.session.value = null
        val second = PushTestSession()
        e1.session.value = second
        assertEquals(setOf(EngineConnectionRef("e1", second)), seen.last())

        links.value = listOf(e1, e2)
        e2.session.value = PushTestSession(capabilities = emptySet())
        assertEquals("e2 does not push through the relay", setOf(EngineConnectionRef("e1", second)), seen.last())
        links.value = listOf(e2)
        assertEquals("e1 left the registry", emptySet<EngineConnectionRef>(), seen.last())
    }
}
