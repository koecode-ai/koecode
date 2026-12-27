// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.common.NoticeAction
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionReason.*
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.ConnectionNotice.*
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ConnectingTest {
    /** One engine is named and says its own cause; several fail only together, and say a cause only when one advice serves them all. */
    @Test
    fun `what the connection screen says of its engines`() {
        val down = Failed(Unreachable)
        val pair = Failed(PairAgain)
        val app = Failed(UpdateApp)
        val cases: List<Triple<List<ConnectionNotice?>, ConnectingState, NoticeAction?>> = listOf(
            Triple(listOf(null), ConnectingState.Trying("e0"), null),
            Triple(listOf(ConnectionNotice.Connecting), ConnectingState.Trying("e0"), null),
            Triple(listOf(ConnectionNotice.Connecting, Reconnecting), ConnectingState.Trying(null), null),
            Triple(listOf(down, ConnectionNotice.Connecting), ConnectingState.Trying(null), null),
            Triple(listOf(down), ConnectingState.Failed("e0", Unreachable), NoticeAction.Retry),
            Triple(listOf(pair), ConnectingState.Failed("e0", PairAgain), NoticeAction.PairAgain),
            Triple(listOf(Failed(UpdateEngine)), ConnectingState.Failed("e0", UpdateEngine), NoticeAction.Retry),
            Triple(listOf(app), ConnectingState.Failed("e0", UpdateApp), NoticeAction.UpdateApp),
            Triple(listOf(Disconnected), ConnectingState.TurnedOff("e0"), NoticeAction.Connect),
            Triple(listOf(down, down), ConnectingState.Failed(null, Unreachable), NoticeAction.Retry),
            Triple(listOf(app, app), ConnectingState.Failed(null, UpdateApp), NoticeAction.UpdateApp),
            Triple(listOf(pair, pair), ConnectingState.Failed(null, null), NoticeAction.Retry),
            Triple(listOf(down, pair), ConnectingState.Failed(null, null), NoticeAction.Retry),
            Triple(listOf(down, Disconnected), ConnectingState.Failed(null, null), NoticeAction.Retry),
        )
        for ((notices, state, action) in cases) {
            val engines = notices.mapIndexed { index, notice -> ConnectingEngine("e$index", "e$index", notice) }
            assertEquals("$notices", state, Connecting(engines).state)
            assertEquals("$notices", action, state.action)
            assertEquals(ConnectingState.NoNetwork, Connecting(engines, online = false).state)
        }
    }

    @Test
    fun `the connection screen leaves with the first engine that says what it holds`() {
        fun waits(vararg engines: ai.koecode.state.EngineView) = SessionListModel.of(ClientState(engines.toList())).waitsForEngines
        val down = TestFixtures.engine("a", projects = emptyList(), loaded = false, status = EngineStatus.Unreachable,
            host = ConnectionState.Unreachable(ConnectionError.Unreachable(), 2000))
        assertTrue(waits(down))
        assertTrue("its lists are on the way", waits(down, TestFixtures.engine("b", projects = emptyList(), loaded = false)))
        assertFalse("it holds nothing", waits(down, TestFixtures.engine("b", projects = emptyList())))
        assertFalse("work held stays on screen", waits(TestFixtures.engine("a", status = EngineStatus.Unreachable, host = down.host,
            sessions = listOf(TestFixtures.session("a")))))
        assertFalse("nothing paired: the way to pair", waits())
    }
}
