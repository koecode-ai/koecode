// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.TestFixtures
import ai.koecode.android.settings.VoicePreferences
import ai.koecode.koewire.SessionActivity
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import org.junit.Assert.assertEquals
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.yield
import org.junit.Test

/** The rules of the voice behaviours the user can switch off. */
class VoiceBehaviourTest {
    private fun world(vararg working: String) = ClientState(
        listOf(
            TestFixtures.engine(
                "e1",
                sessions = listOf("s1", "s2", "s3").map { id ->
                    TestFixtures.session(id).copy(activity = if (id in working) SessionActivity.Working else SessionActivity.Idle)
                },
            ),
        ),
    )

    @Test
    fun `the defaults are the iPhone's`() {
        assertEquals(VoiceBehaviour(handoff = true, readOnEnter = true, sessionDoneTone = true), VoiceBehaviour())
        assertEquals(VoiceBehaviour(), VoiceBehaviour.of(VoicePreferences()))
        assertEquals(
            VoiceBehaviour(handoff = false, readOnEnter = false, sessionDoneTone = false),
            VoiceBehaviour.of(VoicePreferences(autoActivate = true, handoff = false, readOnEnter = false, sessionDoneTone = false)),
        )
    }

    @Test
    fun `a turn ends when a busy session stops being busy, the active one aside`() {
        val active = SessionRef("e1", "s1")
        assertEquals(
            listOf(SessionRef("e1", "s2")),
            VoiceBehaviour.finishedTurns(before = world("s1", "s2", "s3"), after = world("s3"), active = active),
        )
        // Still busy, never busy, or an engine not there before: nothing ended.
        assertEquals(emptyList<SessionRef>(), VoiceBehaviour.finishedTurns(world("s2"), world("s2"), active))
        assertEquals(emptyList<SessionRef>(), VoiceBehaviour.finishedTurns(world(), world(), active))
        assertEquals(emptyList<SessionRef>(), VoiceBehaviour.finishedTurns(ClientState(), world(), active))
    }

    @Test
    fun onlyTheOpeningSessionCanStartVoiceWhenReady() = runTest {
        val ref = SessionRef("e1", "s1")
        val visible = MutableStateFlow<SessionRef?>(ref)
        val client = MutableStateFlow(ClientState())
        val prefs = MutableStateFlow(VoicePreferences(autoActivate = true))
        val starts = mutableListOf<SessionRef>()
        suspend fun LaunchVoice.open(target: SessionRef? = ref, allowed: Boolean = true) =
            start(target, prefs, visible, client, MutableStateFlow(VoiceUiState()), { allowed }) { starts.add(it) }
        val opening = LaunchVoice()
        val manual = LaunchVoice()
        val first = launch { opening.open() }
        val second = launch { manual.open() }
        yield()
        assertEquals(emptyList<SessionRef>(), starts)
        manual.cancel()
        client.value = world()
        first.join()
        second.join()
        opening.open()
        LaunchVoice().apply { open(null); open() }
        LaunchVoice().open(allowed = false)
        prefs.value = VoicePreferences()
        LaunchVoice().open()
        assertEquals(listOf(ref), starts)
    }
}
