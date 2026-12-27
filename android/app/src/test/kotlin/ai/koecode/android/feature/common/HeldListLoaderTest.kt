// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.TestFixtures
import ai.koecode.connection.CallException
import ai.koecode.state.ActionResult
import ai.koecode.state.EngineStatus
import ai.koecode.state.processes.ProcessScopeRef
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class HeldListLoaderTest {
    @Test
    fun `only missing lists load on connection and failures retry when the engine returns`() = runTest {
        val list = ProcessScopeRef(TestFixtures.P1)
        val state = MutableStateFlow(TestFixtures.processesClient(status = EngineStatus.Disconnected))
        val calls = FakeEngineCalls()
        val loader = HeldListLoader(state, "e1", backgroundScope, calls::loadList)
        loader.follow(flowOf(list))
        runCurrent()
        assertTrue(calls.loaded.isEmpty())

        calls.listResult = ActionResult.Failed(CallException.Disconnected("process.list", null))
        state.value = TestFixtures.processesClient()
        runCurrent()
        assertEquals(listOf(list), calls.loaded)
        assertTrue(list in loader.failed.value)

        state.value = TestFixtures.processesClient(status = EngineStatus.Reconnecting)
        runCurrent()
        assertEquals(1, calls.loaded.size)
        calls.listResult = ActionResult.Done(Unit)
        state.value = TestFixtures.processesClient()
        runCurrent()
        assertEquals(listOf(list, list), calls.loaded)
        assertTrue(loader.failed.value.isEmpty())
        state.value = TestFixtures.processesClient(held = emptyList())
        runCurrent()
        assertEquals(2, calls.loaded.size)
    }
}
