// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.TestFixtures
import ai.koecode.koewire.SessionRole
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.voice.fsm.VoiceState
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class VoiceExchangeReporterTest {
    private val koe = SessionRef("e1", "koe")
    private val other = SessionRef("e1", "api")

    private fun client(loaded: Boolean = true) = ClientState(
        listOf(
            TestFixtures.engine(
                "e1",
                sessions = listOf(TestFixtures.session("koe").copy(role = SessionRole.Orchestrator), TestFixtures.session("api")),
                loaded = loaded,
            ),
        ),
    )

    /** Follows [exchange], keeping what it sends in [sent] as (session, active). */
    private fun TestScope.report(exchange: MutableStateFlow<SessionRef?>, sent: MutableList<Pair<SessionRef, Boolean>>) {
        backgroundScope.launch { exchange.reportVoiceExchange { ref, active -> sent += ref to active } }
        runCurrent()
    }

    @Test
    fun `the exchange is with Koe while the voice machine is busy, on a connection whose sessions are loaded`() {
        VoiceState.entries.filter { it.isBusy }.forEach { state ->
            assertEquals(state.toString(), koe, voiceExchangeSession(state, koe, client()))
            assertNull(state.toString(), voiceExchangeSession(state, other, client()))
            assertNull(state.toString(), voiceExchangeSession(state, koe, client(loaded = false)))
        }
        VoiceState.entries.filterNot { it.isBusy }.forEach { state ->
            assertNull(state.toString(), voiceExchangeSession(state, koe, client()))
        }
        assertNull(voiceExchangeSession(VoiceState.Speaking, null, client()))
        assertNull(voiceExchangeSession(VoiceState.Speaking, SessionRef("e2", "koe"), client()))
    }

    @Test
    fun `it starts and ends once, and a session change ends the old one first`() = runTest {
        val sent = mutableListOf<Pair<SessionRef, Boolean>>()
        val exchange = MutableStateFlow<SessionRef?>(null)
        report(exchange, sent)
        for (next in listOf(koe, koe, other, null, null)) {
            exchange.value = next
            runCurrent()
        }
        assertEquals(listOf(koe to true, koe to false, other to true, other to false), sent)
    }

    @Test
    fun `an exchange is renewed every minute until it ends`() = runTest {
        val sent = mutableListOf<Pair<SessionRef, Boolean>>()
        val exchange = MutableStateFlow<SessionRef?>(koe)
        report(exchange, sent)
        advanceTimeBy(VOICE_EXCHANGE_RENEWAL_MS * 2 + 1)
        exchange.value = null
        advanceTimeBy(VOICE_EXCHANGE_RENEWAL_MS * 2)
        assertEquals(listOf(koe to true, koe to true, koe to true, koe to false), sent)
    }

    @Test
    fun `a report still going ends before the next one starts, and no renewal follows the end`() = runTest {
        val sent = mutableListOf<Pair<SessionRef, Boolean>>()
        val answered = CompletableDeferred<Unit>()
        val exchange = MutableStateFlow<SessionRef?>(koe)
        backgroundScope.launch {
            exchange.reportVoiceExchange { ref, active ->
                if (active) answered.await()
                sent += ref to active
            }
        }
        runCurrent()
        exchange.value = null
        runCurrent()
        answered.complete(Unit)
        advanceTimeBy(VOICE_EXCHANGE_RENEWAL_MS * 3)
        assertEquals(listOf(koe to false), sent)
    }

    @Test
    fun `after a drop the exchange is sent again once the sessions are back`() = runTest {
        val sent = mutableListOf<Pair<SessionRef, Boolean>>()
        val exchange = MutableStateFlow<SessionRef?>(null)
        report(exchange, sent)
        for (state in listOf(client(), client(loaded = false), client())) {
            exchange.value = voiceExchangeSession(VoiceState.Speaking, koe, state)
            runCurrent()
        }
        assertEquals(listOf(koe to true, koe to false, koe to true), sent)
    }
}
