// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.audio.PcmClip
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals

/** The Kotlin-only parts of the translated types: what Swift gets from its value semantics. */
class VoiceTypesTest {
    @Test
    fun audioClipsCompareByContent() {
        assertEquals(PcmClip(shortArrayOf(1, 2)), PcmClip(shortArrayOf(1, 2)))
        assertEquals(PcmClip(shortArrayOf(1)).hashCode(), PcmClip(shortArrayOf(1)).hashCode())
        assertNotEquals(PcmClip(shortArrayOf(1)), PcmClip(shortArrayOf(2)))
        assertEquals<VoiceEvent>(VoiceEvent.SpeechEnded(PcmClip(shortArrayOf(1))), VoiceEvent.SpeechEnded(PcmClip(shortArrayOf(1))))
        assertEquals<VoiceEffect>(VoiceEffect.TranscribeAudio(PcmClip(shortArrayOf(1))), VoiceEffect.TranscribeAudio(PcmClip(shortArrayOf(1))))
    }

    @Test
    fun toolFinishedIgnoresItsPayloadLikeSwift() {
        assertEquals<VoiceEvent>(VoiceEvent.ToolFinished("Bash", "a"), VoiceEvent.ToolFinished("Edit", null))
        assertNotEquals<VoiceEvent>(VoiceEvent.ToolStarted("Bash"), VoiceEvent.ToolStarted("Edit"))
    }

    @Test
    fun busyIsOnAndNotIdleListening() {
        val busy = VoiceState.entries.filter { it.isBusy }
        assertEquals(
            listOf(
                VoiceState.Initializing,
                VoiceState.Capturing,
                VoiceState.Transcribing,
                VoiceState.WaitingForAgent,
                VoiceState.Speaking,
                VoiceState.AwaitingPermission,
            ),
            busy,
        )
    }

    @Test
    fun heldRepliesKeepTheNewestThirty() {
        var context = VoiceContext.Initial
        repeat(VoiceContext.MAX_HELD_RESPONSES + 5) { context = context.withHeldResponse("r$it") }
        assertEquals(VoiceContext.MAX_HELD_RESPONSES, context.heldResponses.size)
        assertEquals("r5", context.heldResponses.first())
        assertEquals("r34", context.heldResponses.last())
    }

    @Test
    fun backgroundTurnEndQueuesItsFinalReplyAndDropDoesNot() {
        val started = VoiceContext.Initial.withBackgroundTurnStarted().withBackgroundTurnResponse("a").withBackgroundTurnResponse("b")
        val ended = started.withBackgroundTurnEnded()
        assertEquals(listOf("b"), ended.heldResponses)
        assertEquals(false, ended.isBackgroundTurn)
        val dropped = started.withBackgroundTurnDropped()
        assertEquals(emptyList(), dropped.heldResponses)
        assertEquals(false, dropped.isBackgroundTurn)
        // No background turn: an equal context.
        assertEquals(ended, ended.withBackgroundTurnDropped())
    }

    @Test
    fun shortNames() {
        assertEquals("user.permission(always)", VoiceEvent.UserRespondedPermission(granted = true, always = true, "r1").shortName)
        assertEquals("user.permission(no)", VoiceEvent.UserRespondedPermission(granted = false, always = true, "r1").shortName)
        assertEquals("agent.toolEnd(Bash)", VoiceEvent.ToolFinished("Bash").shortName)
        assertEquals("speakPermission", VoiceEffect.SpeakPermissionPrompt("Bash", allowAlways = true).shortName)
        assertEquals("listeningReady", VoiceState.ListeningReady.toString())
    }
}
