// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.fsm.VoiceEffect.CancelAgentOperation
import ai.koecode.voice.fsm.VoiceEffect.ConfigureVadForPermission
import ai.koecode.voice.fsm.VoiceEffect.ConfigureVadNormal
import ai.koecode.voice.fsm.VoiceEffect.InitializeServices
import ai.koecode.voice.fsm.VoiceEffect.KeepDictation
import ai.koecode.voice.fsm.VoiceEffect.MarkProcessingStarted
import ai.koecode.voice.fsm.VoiceEffect.PauseVad
import ai.koecode.voice.fsm.VoiceEffect.PlayReadyTone
import ai.koecode.voice.fsm.VoiceEffect.PlaySentTone
import ai.koecode.voice.fsm.VoiceEffect.PlayToolTone
import ai.koecode.voice.fsm.VoiceEffect.ProcessPermissionTranscription
import ai.koecode.voice.fsm.VoiceEffect.ResumeVad
import ai.koecode.voice.fsm.VoiceEffect.SendPermissionResponse
import ai.koecode.voice.fsm.VoiceEffect.SendToAgent
import ai.koecode.voice.fsm.VoiceEffect.ShowError
import ai.koecode.voice.fsm.VoiceEffect.SpeakCompactingMessage
import ai.koecode.voice.fsm.VoiceEffect.SpeakPermissionPrompt
import ai.koecode.voice.fsm.VoiceEffect.SpeakResponse
import ai.koecode.voice.fsm.VoiceEffect.StartProcessingFeedback
import ai.koecode.voice.fsm.VoiceEffect.StartVad
import ai.koecode.voice.fsm.VoiceEffect.StopAllServices
import ai.koecode.voice.fsm.VoiceEffect.StopProcessingFeedback
import ai.koecode.voice.fsm.VoiceEffect.StopTts
import ai.koecode.voice.fsm.VoiceEffect.TranscribeAudio
import ai.koecode.voice.fsm.VoiceEvent.AgentCompactingFinished
import ai.koecode.voice.fsm.VoiceEvent.AgentCompactingStarted
import ai.koecode.voice.fsm.VoiceEvent.AgentProcessingFinished
import ai.koecode.voice.fsm.VoiceEvent.AgentProcessingStarted
import ai.koecode.voice.fsm.VoiceEvent.AgentResponseReceived
import ai.koecode.voice.fsm.VoiceEvent.BackgroundTurnStarted
import ai.koecode.voice.fsm.VoiceEvent.HeldResponsesFlushDue
import ai.koecode.voice.fsm.VoiceEvent.InitializationFailed
import ai.koecode.voice.fsm.VoiceEvent.ReadyToneCompleted
import ai.koecode.voice.fsm.VoiceEvent.ServicesReady
import ai.koecode.voice.fsm.VoiceEvent.SessionEnded
import ai.koecode.voice.fsm.VoiceEvent.SessionResumed
import ai.koecode.voice.fsm.VoiceEvent.SessionSuspended
import ai.koecode.voice.fsm.VoiceEvent.SpeechDiscarded
import ai.koecode.voice.fsm.VoiceEvent.SpeechStarted
import ai.koecode.voice.fsm.VoiceEvent.ToolStarted
import ai.koecode.voice.fsm.VoiceEvent.TranscriptionCompleted
import ai.koecode.voice.fsm.VoiceEvent.TranscriptionFailed
import ai.koecode.voice.fsm.VoiceEvent.TtsFinishedSpeaking
import ai.koecode.voice.fsm.VoiceEvent.TtsStartedSpeaking
import ai.koecode.voice.fsm.VoiceEvent.UserActivatedVoice
import ai.koecode.voice.fsm.VoiceEvent.UserCancelled
import ai.koecode.voice.fsm.VoiceEvent.UserDeactivatedVoice
import ai.koecode.voice.fsm.VoiceEvent.UserPromptSubmitted
import ai.koecode.voice.fsm.VoiceEvent.UserRespondedPermission
import ai.koecode.voice.fsm.VoiceEvent.UserSkippedTts
import ai.koecode.voice.fsm.VoiceFsmRig.Companion.permission
import ai.koecode.voice.fsm.VoiceFsmRig.Companion.speechEnded
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The translation of the iPhone's `apple/macOSTests/VoiceFSMTests.swift`: the same 64 tests, in the same
 * order, with the same events and the same checks on state, context and effects. Each one names its Swift
 * test in a `// Swift:` comment. The Swift setup sequences repeated inline are [VoiceFsmRig]'s `goTo…`
 * helpers, which send exactly the same events.
 */
class VoiceFsmTest {
    private val rig = VoiceFsmRig()

    // Activation

    // Swift: testActivationFlow
    @Test
    fun `activation flow`() {
        // Starts inactive.
        assertEquals(VoiceState.Inactive, rig.state)

        // Turning voice on.
        assertTrue(rig.send(UserActivatedVoice))
        assertEquals(VoiceState.Initializing, rig.state)
        assertTrue(InitializeServices in rig.effects)
        assertEquals(VoiceState.Initializing, rig.state)

        // Services ready: stays initializing and plays the tone.
        assertTrue(rig.send(ServicesReady))
        assertEquals(VoiceState.Initializing, rig.state)
        assertTrue(PlayReadyTone in rig.effects)

        // The tone ends: listeningReady with the VAD on.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(StartVad in rig.effects)
        assertTrue(ResumeVad in rig.effects)
    }

    // Swift: testDeactivationFromAnyState
    @Test
    fun `deactivation from any state`() {
        rig.goToListeningReady()
        assertEquals(VoiceState.ListeningReady, rig.state)

        assertTrue(rig.send(UserDeactivatedVoice))
        assertEquals(VoiceState.Inactive, rig.state)
        assertTrue(StopAllServices in rig.effects)
    }

    // Speech capture

    // Swift: testSpeechCaptureFlow
    @Test
    fun `speech capture flow`() {
        rig.goToListeningReady()
        rig.clearEffects()

        assertTrue(rig.send(SpeechStarted))
        assertEquals(VoiceState.Capturing, rig.state)

        assertTrue(rig.send(speechEnded(1, 2)))
        assertEquals(VoiceState.Transcribing, rig.state)

        assertTrue(PauseVad in rig.effects)
        assertTrue(rig.effects.any { it is TranscribeAudio })
    }

    // Android: the speech was dropped before it became an utterance (our own audio started under it), so no
    // speechEnded comes. The machine must not stay capturing, with held replies unread, until the user speaks.
    @Test
    fun `a discarded speech listens again`() {
        rig.goToCapturing()
        rig.clearEffects()

        assertTrue(rig.send(SpeechDiscarded))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.effects.isEmpty(), "The VAD is still open; no tone while the user may be speaking")

        // Only capturing waits for it.
        assertFalse(rig.send(SpeechDiscarded))
    }

    @Test
    fun `a discarded answer to a permission listens for it again`() {
        assertTrue(rig.goToAwaitingPermission("Bash"))
        rig.send(SpeechStarted)
        assertEquals(VoiceState.Capturing, rig.state)
        rig.clearEffects()

        assertTrue(rig.send(SpeechDiscarded))
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertTrue(rig.effects.isEmpty())
    }

    @Test
    fun `a discarded dictation reads the permission it held back`() {
        rig.goToCapturing()
        rig.send(permission("Bash"))
        assertEquals(VoiceState.Capturing, rig.state)
        rig.clearEffects()

        assertTrue(rig.send(SpeechDiscarded))
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(rig.effects.any { it is SpeakPermissionPrompt })
    }

    @Test
    fun `a dictation under way when a permission arrives is kept, and the prompt read after it`() {
        rig.goToCapturing()
        rig.send(permission("Bash"))
        rig.send(speechEnded())
        rig.clearEffects()

        assertTrue(rig.send(TranscriptionCompleted("sí")))
        assertEquals(VoiceState.Speaking, rig.state)
        assertEquals(listOf(KeepDictation("sí"), PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
    }

    @Test
    fun `an utterance lost to the mute or to another app leaves the permission it held back read`() {
        for ((reach, lost) in listOf(
            VoiceFsmRig::goToCapturing to VoiceEvent.UserToggledMute,
            VoiceFsmRig::goToCapturing to VoiceEvent.AudioRecovered,
        )) {
            val rig = VoiceFsmRig()
            reach(rig)
            rig.send(permission("Bash"))
            rig.clearEffects()

            assertTrue(rig.send(lost))
            assertEquals(VoiceState.Speaking, rig.state)
            assertEquals(listOf(PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
        }
    }

    @Test
    fun `no permission is read while a call has the audio, wherever it arrives, but once the audio is back`() {
        val reaches = listOf<(VoiceFsmRig) -> Unit>(
            VoiceFsmRig::goToListeningReady,
            VoiceFsmRig::goToCapturing,
            VoiceFsmRig::goToTranscribing,
            { it.goToWaitingForAgent() },
            { it.goToSpeaking() },
        )
        for (reach in reaches) {
            for (permissionFirst in listOf(true, false)) {
                val rig = VoiceFsmRig()
                reach(rig)
                if (permissionFirst) rig.send(permission("Bash"))
                rig.interruptAudio()
                if (!permissionFirst) rig.send(permission("Bash"))
                if (rig.state == VoiceState.Transcribing) rig.send(TranscriptionCompleted("sí"))
                // The reply that was being read ends, or was cut.
                if (rig.state == VoiceState.Speaking) rig.send(VoiceEvent.TtsCut)
                assertEquals(VoiceState.AwaitingPermission, rig.state)
                assertEquals(PermissionPrompt.Unheard, rig.context.permissionPrompt)
                rig.clearEffects()

                rig.recoverAudio()
                assertEquals(VoiceState.Speaking, rig.state)
                assertEquals(listOf(PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
                rig.send(TtsFinishedSpeaking)
                assertEquals(PermissionPrompt.Heard, rig.context.permissionPrompt)
            }
        }
    }

    @Test
    fun `a prompt that did not sound to its end is not heard, and what is said next has it read again`() {
        for (cut in listOf(VoiceEvent.TtsCut, VoiceEvent.TtsFailed("x"))) {
            val rig = VoiceFsmRig()
            rig.goToListeningReady()
            rig.send(permission("Bash"))
            assertEquals(PermissionPrompt.Reading, rig.context.permissionPrompt)
            rig.clearEffects()
            rig.send(cut)
            assertEquals(listOf<VoiceEffect>(PlayReadyTone), rig.effects)
            rig.send(VoiceEvent.ReadyToneCompleted)
            rig.send(SpeechStarted)
            rig.send(speechEnded())
            rig.clearEffects()
            rig.send(TranscriptionCompleted("sí"))
            assertEquals(VoiceState.Speaking, rig.state)
            assertEquals(listOf(KeepDictation("sí"), PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
        }
    }

    @Test
    fun `a prompt the user skips is not read again, and the answer is listened for`() {
        rig.goToListeningReady()
        rig.send(permission("Bash"))
        rig.clearEffects()
        rig.send(UserSkippedTts)
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertFalse(rig.effects.any { it is SpeakPermissionPrompt })
        assertEquals(PermissionPrompt.Heard, rig.context.permissionPrompt)
    }

    @Test
    fun `skipping a reply does not count the permission waiting behind it as read`() {
        rig.goToSpeaking()
        rig.send(permission("Bash"))
        rig.clearEffects()
        rig.send(UserSkippedTts)
        assertEquals(VoiceState.Speaking, rig.state)
        assertEquals(listOf(StopTts, PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
    }

    @Test
    fun `muting a transcribed answer leaves the permission pending`() {
        val rig = VoiceFsmRig()
        rig.goToAwaitingPermission("Bash")
        rig.send(SpeechStarted)
        rig.send(speechEnded())
        rig.send(VoiceEvent.UserToggledMute)
        rig.clearEffects()
        assertTrue(rig.send(TranscriptionCompleted("sí")))
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertTrue(rig.context.isWaitingPermission)
        assertTrue(rig.effects.none { it is VoiceEffect.ProcessPermissionTranscription })
    }

    @Test
    fun `an answer lost to the mute or to another app is still waited for`() {
        for ((lost, effects) in listOf(
            VoiceEvent.UserToggledMute to listOf(PauseVad),
            VoiceEvent.AudioInterrupted to listOf(PauseVad),
            VoiceEvent.AudioRecovered to listOf(PauseVad, ResumeVad),
        )) {
            val rig = VoiceFsmRig()
            rig.goToAwaitingPermission("Bash")
            rig.send(SpeechStarted)
            rig.clearEffects()

            assertTrue(rig.send(lost))
            assertEquals(VoiceState.AwaitingPermission, rig.state)
            assertTrue(rig.context.isWaitingPermission)
            assertEquals(effects, rig.effects)
        }
    }

    @Test
    fun `cancelling a dictation leaves a permission not heard yet to be answered, and reads it`() {
        for (reach in listOf(VoiceFsmRig::goToCapturing, VoiceFsmRig::goToTranscribing)) {
            for (muted in listOf(false, true)) {
                val rig = VoiceFsmRig()
                reach(rig)
                rig.isSpeakerMuted = muted
                rig.send(permission("Bash"))
                rig.clearEffects()

                assertTrue(rig.send(UserCancelled))
                assertTrue(rig.context.isWaitingPermission)
                if (muted) {
                    assertEquals(VoiceState.AwaitingPermission, rig.state)
                    assertEquals(listOf(PauseVad, ConfigureVadForPermission, ResumeVad), rig.effects)
                } else {
                    assertEquals(VoiceState.Speaking, rig.state)
                    assertEquals(listOf(PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
                }
            }
        }
    }

    @Test
    fun `cancelling the answer to a permission heard denies it`() {
        rig.goToAwaitingPermission("Bash")
        rig.send(SpeechStarted)
        rig.clearEffects()

        assertTrue(rig.send(UserCancelled))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(SendPermissionResponse(granted = false, always = false, requestId = null) in rig.effects)
    }

    @Test
    fun `a dictation that could not be transcribed leaves the held prompt read`() {
        rig.goToTranscribing()
        rig.send(permission("Bash"))
        rig.clearEffects()

        assertTrue(rig.send(TranscriptionFailed("x")))
        assertEquals(VoiceState.Speaking, rig.state)
        assertEquals(listOf(PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
    }

    @Test
    fun `with the speaker muted a permission that arrived mid-dictation is listened for, not answered by it`() {
        rig.goToTranscribing()
        rig.isSpeakerMuted = true
        rig.send(permission("Bash"))
        rig.clearEffects()

        assertTrue(rig.send(TranscriptionCompleted("sí")))
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertEquals(listOf(KeepDictation("sí"), PauseVad, ConfigureVadForPermission, ResumeVad), rig.effects)
    }

    @Test
    fun `the answer to a prompt that another replaced is not kept as a dictation`() {
        rig.goToAwaitingPermission("Bash")
        rig.send(SpeechStarted)
        rig.send(VoiceEvent.PermissionCleared)
        rig.send(permission("Write"))
        rig.send(speechEnded())
        rig.clearEffects()

        assertTrue(rig.send(TranscriptionCompleted("sí")))
        assertEquals(VoiceState.Speaking, rig.state)
        assertEquals(listOf(PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Write", allowAlways = true)), rig.effects)
    }

    @Test
    fun `back in a session that waits for a permission its prompt is read, or taken as seen with the speaker muted`() {
        for (muted in listOf(false, true)) {
            val rig = VoiceFsmRig()
            rig.goToListeningReady()
            rig.isSpeakerMuted = muted
            rig.send(SessionSuspended)
            rig.send(permission("Bash"))
            assertEquals(VoiceState.AwaitingPermission, rig.state)
            rig.clearEffects()

            assertTrue(rig.send(SessionResumed))
            assertFalse(rig.context.isSuspended)
            if (muted) {
                assertEquals(listOf(PauseVad, ConfigureVadForPermission, ResumeVad), rig.effects)
            } else {
                assertEquals(listOf(PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("Bash", allowAlways = true)), rig.effects)
                rig.send(TtsFinishedSpeaking)
                rig.send(ReadyToneCompleted)
            }
            assertEquals(VoiceState.AwaitingPermission, rig.state)

            // The first answer counts.
            rig.send(SpeechStarted)
            rig.send(speechEnded())
            rig.clearEffects()
            rig.send(TranscriptionCompleted("sí"))
            assertEquals(listOf(ProcessPermissionTranscription("sí")), rig.effects)
        }
    }

    /** Voice asked a question, request `q`, and listens for the answer to the part it read. */
    private fun goToAwaitingAnswer() {
        rig.session = rig.session.copy(isWaitingPermission = true, pendingPermissionTool = "AskUserQuestion", pendingPermissionRequestId = "q")
        assertTrue(rig.goToAwaitingPermission("AskUserQuestion"))
        rig.clearEffects()
    }

    @Test
    fun `a question that moves to its next part has it read, the mic closed until then`() {
        goToAwaitingAnswer()
        assertTrue(rig.send(VoiceEvent.NextQuestionPart("q")))
        assertEquals(VoiceState.Speaking, rig.state)
        assertEquals(listOf(StopTts, PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("AskUserQuestion", allowAlways = true)), rig.effects)
        // An utterance that began for the part before.
        assertFalse(rig.send(SpeechStarted))
        assertFalse(rig.send(VoiceEvent.NextQuestionPart("another")))
    }

    @Test
    fun `what the user is saying when a question moves on answers nothing, and the next part is read`() {
        for (end in listOf(TranscriptionCompleted("uno"), TranscriptionFailed("x"), UserCancelled)) {
            goToAwaitingAnswer()
            rig.send(SpeechStarted)
            assertTrue(rig.send(VoiceEvent.NextQuestionPart("q")))
            assertEquals(VoiceState.Capturing, rig.state)
            rig.send(speechEnded())
            rig.clearEffects()

            assertTrue(rig.send(end))
            assertEquals(VoiceState.Speaking, rig.state)
            assertEquals(listOf(PauseVad, ConfigureVadForPermission, SpeakPermissionPrompt("AskUserQuestion", allowAlways = true)), rig.effects)
            rig.send(UserDeactivatedVoice)
            rig.session = VoiceSessionSnapshot.None
            rig.send(VoiceEvent.PermissionCleared)
        }
    }

    // Swift: testTranscriptionFlow
    @Test
    fun `transcription flow`() {
        rig.goToTranscribing()
        rig.clearEffects()

        assertTrue(rig.send(TranscriptionCompleted("hola mundo")))
        assertEquals(VoiceState.WaitingForAgent, rig.state)

        assertTrue(PlaySentTone in rig.effects)
        assertTrue(SendToAgent("hola mundo") in rig.effects)
    }

    // Agent response

    // Swift: testAgentResponseFlow
    @Test
    fun `agent response flow`() {
        rig.goToWaitingForAgent()
        rig.clearEffects()

        // The reply arrives: stays waitingForAgent until TTS starts.
        assertTrue(rig.send(AgentResponseReceived("Respuesta de Claude")))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(SpeakResponse("Respuesta de Claude") in rig.effects)

        // TTS starts: speaking.
        rig.clearEffects()
        assertTrue(rig.send(TtsStartedSpeaking))
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(StopProcessingFeedback in rig.effects)
    }

    // Swift: testTTSStartWhileCapturingKeepsCapture
    @Test
    fun `TTS start while capturing keeps the capture`() {
        // Auto-read (or another TTS outside the machine) starting while the user already speaks: the user
        // has the floor, the TTS is silenced and the capture goes on.
        rig.goToCapturing()
        assertEquals(VoiceState.Capturing, rig.state)
        rig.clearEffects()

        assertTrue(rig.send(TtsStartedSpeaking), "ttsStartedSpeaking in capturing must not be ignored")
        assertEquals(VoiceState.Capturing, rig.state)
        assertTrue(StopTts in rig.effects)
        assertFalse(PauseVad in rig.effects)
    }

    // Swift: testTTSStartWhileSpeakingReanchorsGating
    @Test
    fun `TTS start while speaking re-anchors the gating`() {
        // A new queued chunk sounding with the machine already speaking (the ready tone window): the
        // self-loop must re-anchor the pauseVAD.
        rig.goToSpeaking()
        assertEquals(VoiceState.Speaking, rig.state)
        rig.clearEffects()

        assertTrue(rig.send(TtsStartedSpeaking), "ttsStartedSpeaking in speaking must not be ignored")
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(PauseVad in rig.effects)
    }

    // Swift: testTTSCompletionFlow
    @Test
    fun `TTS completion flow`() {
        rig.goToSpeaking()
        rig.clearEffects()
        assertEquals(VoiceState.Speaking, rig.state)

        // TTS ends: stays speaking while the ready tone plays.
        assertTrue(rig.send(TtsFinishedSpeaking))
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(PlayReadyTone in rig.effects)

        // The tone ends: listeningReady with the VAD on.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(ResumeVad in rig.effects)
    }

    // Mute

    // Swift: testMuteUnmuteFlow
    @Test
    fun `mute and unmute flow`() {
        rig.goToListeningReady()
        rig.clearEffects()

        // Muting: stays listeningReady with the VAD paused.
        assertTrue(rig.toggleMicMute())
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.isMicMuted)
        assertTrue(PauseVad in rig.effects)
        rig.clearEffects()

        // Unmuting: still listeningReady, the VAD resumed.
        assertTrue(rig.toggleMicMute())
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertFalse(rig.isMicMuted)
        assertTrue(ResumeVad in rig.effects)

        // The VAD resumes when the tone ends.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertTrue(ResumeVad in rig.effects)
    }

    // Permissions

    // Swift: testPermissionRequestFlow
    @Test
    fun `permission request flow`() {
        rig.goToListeningReady()
        rig.clearEffects()

        // The request moves to speaking to read the prompt.
        assertTrue(rig.send(permission("Bash")))
        assertEquals(VoiceState.Speaking, rig.state)

        // Tuned for short answers, and the prompt read.
        assertTrue(PauseVad in rig.effects)
        assertTrue(ConfigureVadForPermission in rig.effects)
        assertTrue(rig.effects.any { it is SpeakPermissionPrompt && it.tool == "Bash" })

        assertTrue(rig.context.isWaitingPermission)
        assertEquals("Bash", rig.context.pendingPermissionTool)

        // The prompt ends → ready tone → awaitingPermission.
        rig.clearEffects()
        rig.send(TtsFinishedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.AwaitingPermission, rig.state)
    }

    // Swift: testPermissionVADWaitsForTTSToFinish
    @Test
    fun `permission VAD waits for TTS to finish`() {
        rig.goToListeningReady()
        rig.clearEffects()

        rig.send(permission("Bash"))
        assertEquals(VoiceState.Speaking, rig.state)

        // The VAD is paused (not resumed) while TTS speaks.
        assertTrue(PauseVad in rig.effects)
        assertFalse(ResumeVad in rig.effects)
        assertTrue(rig.effects.any { it is SpeakPermissionPrompt })

        // The prompt ends: the ready tone plays, the VAD still off.
        rig.clearEffects()
        rig.send(TtsFinishedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        assertFalse(ResumeVad in rig.effects)

        // The tone ends: now the VAD is on, in awaitingPermission.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertTrue(ResumeVad in rig.effects)
    }

    // Swift: testPermissionWithSpeakerMutedActivatesVADImmediately
    @Test
    fun `permission with the speaker muted activates the VAD at once`() {
        rig.goToListeningReady()
        rig.toggleSpeakerMute(true)
        rig.clearEffects()

        // With the speaker muted there is no TTS to wait for.
        rig.send(permission("Bash"))
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertFalse(rig.effects.any { it is SpeakPermissionPrompt })

        // From listeningReady the VAD was already on: only tuned for the permission.
        assertTrue(ConfigureVadForPermission in rig.effects)
        assertFalse(PauseVad in rig.effects)
    }

    // Swift: testPermissionGrantedFlow
    @Test
    fun `permission granted flow`() {
        rig.goToAwaitingPermission("Bash")
        rig.clearEffects()

        assertTrue(rig.send(UserRespondedPermission(granted = true, always = false, requestId = null)))
        assertEquals(VoiceState.WaitingForAgent, rig.state)

        assertTrue(StopTts in rig.effects)
        assertTrue(PlaySentTone in rig.effects)
        assertTrue(ConfigureVadNormal in rig.effects)
        assertTrue(SendPermissionResponse(granted = true, always = false, requestId = null) in rig.effects)
    }

    // Swift: testPermissionDeniedViaCancelFlow
    @Test
    fun `permission denied via cancel flow`() {
        rig.goToAwaitingPermission("Bash")
        rig.clearEffects()

        // Cancelling (Escape) denies: back to listeningReady.
        assertTrue(rig.send(UserCancelled))
        assertEquals(VoiceState.ListeningReady, rig.state)

        assertTrue(SendPermissionResponse(granted = false, always = false, requestId = null) in rig.effects)
        assertTrue(PlayReadyTone in rig.effects)
    }

    // Skip TTS

    // Swift: testSkipTTSFlow
    @Test
    fun `skip TTS flow`() {
        rig.goToSpeaking(response = "respuesta larga")
        rig.clearEffects()
        assertEquals(VoiceState.Speaking, rig.state)

        // Skipping: listeningReady.
        assertTrue(rig.send(UserSkippedTts))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(StopTts in rig.effects)
        assertTrue(PlayReadyTone in rig.effects)

        // The VAD resumes when the tone ends.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertTrue(ResumeVad in rig.effects)
    }

    // Errors

    // Swift: testInitializationFailure
    @Test
    fun `initialization failure`() {
        rig.send(UserActivatedVoice)
        rig.clearEffects()

        assertTrue(rig.send(InitializationFailed("No microphone")))
        assertEquals(VoiceState.Error, rig.state)
        assertTrue(ShowError("No microphone") in rig.effects)
    }

    // Swift: testRetryAfterError. Its event, retryRequested, had no producer and is gone: the retry is the
    // voice button, userActivatedVoice from the error.
    @Test
    fun `retry after error`() {
        rig.send(UserActivatedVoice)
        rig.send(InitializationFailed("Test error"))
        rig.clearEffects()
        assertEquals(VoiceState.Error, rig.state)

        assertTrue(rig.send(UserActivatedVoice))
        assertEquals(VoiceState.Initializing, rig.state)
        assertTrue(InitializeServices in rig.effects)
    }

    // Trace

    // Swift: testTransitionHistory. The controller keeps no history now: it reports each event to its trace.
    @Test
    fun `the trace hears every event`() {
        assertTrue(rig.traced.isEmpty())

        rig.send(UserActivatedVoice)
        rig.send(ServicesReady) // self-transition (initializing → initializing)
        rig.send(ReadyToneCompleted)
        rig.send(SpeechStarted)
        rig.send(ServicesReady) // ignored while capturing

        // Every transition is reported, self-transitions included, and the ignored events too.
        assertEquals(
            listOf(
                VoiceState.Inactive to VoiceState.Initializing,
                VoiceState.Initializing to VoiceState.Initializing,
                VoiceState.Initializing to VoiceState.ListeningReady,
                VoiceState.ListeningReady to VoiceState.Capturing,
                VoiceState.Capturing to null,
            ),
            rig.traced.map { (from, to, _) -> from to to },
        )
        assertEquals(ServicesReady, rig.traced.last().third)
    }

    // Ignored events

    // Swift: testIgnoredEventsInInactiveState
    @Test
    fun `ignored events in the inactive state`() {
        assertEquals(VoiceState.Inactive, rig.state)

        assertFalse(rig.send(SpeechStarted))
        assertEquals(VoiceState.Inactive, rig.state)

        assertFalse(rig.send(TranscriptionCompleted("test")))
        assertEquals(VoiceState.Inactive, rig.state)

        assertFalse(rig.send(TtsFinishedSpeaking))
        assertEquals(VoiceState.Inactive, rig.state)
    }

    // Permissions from other states

    // Swift: testAgentRequestedPermissionFromWaitingForAgentProducesUpdateVoiceModeListening
    @Test
    fun `permission requested from waitingForAgent reads the prompt and then listens`() {
        rig.goToWaitingForAgent()
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        rig.clearEffects()

        // From waitingForAgent: speaking, to read the prompt.
        rig.send(permission("Bash"))
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(
            rig.effects.any { it is SpeakPermissionPrompt && it.tool == "Bash" },
            "agentRequestedPermission from waitingForAgent must read the prompt",
        )

        // The prompt ends → ready tone.
        rig.clearEffects()
        rig.send(TtsFinishedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)

        // The tone ends → awaitingPermission.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertTrue(ResumeVad in rig.effects, "the end of the ready tone must turn the VAD on to hear the answer")
    }

    // Swift: testAgentRequestedPermissionFromSpeakingProducesUpdateVoiceModeListening
    @Test
    fun `permission requested while speaking waits for the reply and then reads the prompt`() {
        rig.goToSpeaking()
        assertEquals(VoiceState.Speaking, rig.state)
        rig.clearEffects()

        // The request while TTS speaks: stays speaking with the permission pending.
        rig.send(permission("Edit"))
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(rig.context.isWaitingPermission)
        assertEquals("Edit", rig.context.pendingPermissionTool)
        // The reply keeps sounding.
        assertFalse(StopTts in rig.effects)

        // The reply ends: the permission prompt is read (it had not been yet).
        rig.clearEffects()
        rig.send(TtsFinishedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(rig.effects.any { it is SpeakPermissionPrompt && it.tool == "Edit" })

        // The prompt ends: the ready tone.
        rig.clearEffects()
        rig.send(TtsFinishedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(PlayReadyTone in rig.effects)

        // The tone ends → awaitingPermission.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertTrue(ResumeVad in rig.effects, "the end of the ready tone must turn the VAD on to hear the answer")
    }

    // Processing feedback

    // Swift: testProcessingFeedbackStartsOnTranscriptionCompleted
    @Test
    fun `processing feedback starts when the transcription completes`() {
        rig.goToTranscribing()
        rig.clearEffects()

        rig.send(TranscriptionCompleted("test"))

        assertTrue(StartProcessingFeedback in rig.effects, "transcriptionCompleted must start the processing feedback")
    }

    // Swift: testProcessingFeedbackStopsOnTTSStarted
    @Test
    fun `processing feedback stops when TTS starts`() {
        rig.goToWaitingForAgent()
        rig.send(AgentResponseReceived("respuesta"))
        rig.clearEffects()

        rig.send(TtsStartedSpeaking)

        assertTrue(StopProcessingFeedback in rig.effects, "ttsStartedSpeaking must stop the processing feedback")
    }

    // Swift: testProcessingFeedbackStopsOnAgentFinished
    @Test
    fun `processing feedback stops when the agent finishes`() {
        rig.goToWaitingForAgent()
        rig.clearEffects()

        // The agent ends with no reply yet: stays waitingForAgent (a reply may still be on its way).
        rig.send(AgentProcessingFinished)

        assertTrue(StopProcessingFeedback in rig.effects, "agentProcessingFinished must stop the processing feedback")
        assertEquals(VoiceState.WaitingForAgent, rig.state)
    }

    // Cancel

    // Swift: testUserCancelledFromCapturing
    @Test
    fun `user cancelled from capturing`() {
        rig.goToCapturing()
        rig.clearEffects()
        assertEquals(VoiceState.Capturing, rig.state)

        assertTrue(rig.send(UserCancelled))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(PlayReadyTone in rig.effects)

        // The VAD resumes when the tone ends.
        rig.clearEffects()
        rig.send(ReadyToneCompleted)
        assertTrue(ResumeVad in rig.effects)
    }

    // Swift: testUserCancelledFromWaitingForAgent
    @Test
    fun `user cancelled from waitingForAgent`() {
        rig.goToWaitingForAgent()
        rig.clearEffects()
        assertEquals(VoiceState.WaitingForAgent, rig.state)

        assertTrue(rig.send(UserCancelled))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(StopProcessingFeedback in rig.effects)
        assertTrue(CancelAgentOperation in rig.effects)
        assertTrue(PlayReadyTone in rig.effects)
    }

    @Test
    fun `unsent notices wait for quiet and pause detection once`() {
        rig.goToCapturing()
        repeat(2) { rig.send(VoiceEvent.PromptNotSent) }
        assertEquals(VoiceState.Capturing, rig.state)
        assertFalse(rig.send(VoiceEvent.HeldResponsesFlushDue))
        rig.send(SpeechDiscarded)
        rig.clearEffects()
        repeat(2) { rig.send(VoiceEvent.HeldResponsesFlushDue) }
        assertEquals(listOf(PauseVad, VoiceEffect.SpeakUnsentNotice), rig.effects)
        rig.send(TtsStartedSpeaking)
        rig.send(TtsFinishedSpeaking)
        rig.send(VoiceEvent.ReadyToneCompleted)
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    @Test
    fun `no unsent notice during mute or call`() {
        rig.goToListeningReady()
        rig.isSpeakerMuted = true
        rig.send(VoiceEvent.PromptNotSent)
        assertFalse(rig.context.hasUnsentNotice)
        rig.isSpeakerMuted = false
        rig.interruptAudio()
        rig.send(VoiceEvent.PromptNotSent)
        assertFalse(rig.context.hasUnsentNotice)
    }

    @Test
    fun `a prompt not sent ends the wait for the agent`() {
        rig.goToWaitingForAgent()
        rig.send(AgentProcessingFinished)
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        rig.clearEffects()
        assertTrue(rig.send(VoiceEvent.PromptNotSent))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertFalse(rig.context.isAgentProcessing)
        assertTrue(PlayReadyTone in rig.effects)
    }

    @Test
    fun `a prompt not sent while a reply is about to sound leaves the TTS to end the turn`() {
        rig.goToWaitingForAgent()
        rig.send(AgentResponseReceived("Respuesta"))
        rig.send(VoiceEvent.PromptNotSent)
        assertEquals(VoiceState.WaitingForAgent, rig.state)
    }

    @Test
    fun `a turn cancelled with a reply about to be read leaves the next one waiting for no TTS`() {
        rig.goToWaitingForAgent()
        rig.send(AgentResponseReceived("Respuesta"))
        assertTrue(rig.context.isAwaitingTtsStart)
        assertTrue(rig.send(UserCancelled))
        assertEquals(VoiceState.ListeningReady, rig.state)
        // The next turn, with the speaker muted, ends when the agent does.
        rig.isSpeakerMuted = true
        rig.send(AgentProcessingStarted)
        assertFalse(rig.context.isAwaitingTtsStart)
        rig.send(AgentResponseReceived("Otra"))
        rig.send(AgentProcessingFinished)
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    @Test
    fun `a prompt typed after a turn cancelled with a reply about to be read waits for no TTS`() {
        rig.goToWaitingForAgent()
        rig.send(AgentResponseReceived("Respuesta"))
        assertTrue(rig.send(UserCancelled))
        rig.isSpeakerMuted = true
        rig.send(UserPromptSubmitted)
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertFalse(rig.context.isAwaitingTtsStart)
        rig.send(AgentResponseReceived("Otra"))
        rig.send(AgentProcessingFinished)
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    // Transcription errors

    // Swift: testTranscriptionFailed
    @Test
    fun `transcription failed`() {
        rig.goToTranscribing()
        rig.clearEffects()
        assertEquals(VoiceState.Transcribing, rig.state)

        assertTrue(rig.send(TranscriptionFailed("No se pudo transcribir")))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(PlayReadyTone in rig.effects)
        assertTrue(ShowError("No se pudo transcribir") in rig.effects)
    }

    // Compacting

    // Swift: testCompactingStartedFromListeningReady
    @Test
    fun `compacting started from listeningReady`() {
        rig.goToListeningReady()
        rig.clearEffects()

        assertTrue(rig.send(AgentCompactingStarted))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(PauseVad in rig.effects)
        assertTrue(SpeakCompactingMessage in rig.effects)
    }

    // Swift: testCompactingFinishedFromWaitingForAgent
    @Test
    fun `compacting finished from waitingForAgent`() {
        rig.goToListeningReady()
        rig.send(AgentCompactingStarted)
        rig.clearEffects()

        assertTrue(rig.send(AgentCompactingFinished))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(rig.effects.isEmpty())
    }

    // Session ended

    // Swift: testSessionEndedFromListeningReady
    @Test
    fun `session ended from listeningReady`() {
        rig.goToListeningReady()
        rig.clearEffects()

        // The session ends (a clear, say): voice mode stays on.
        assertTrue(rig.send(SessionEnded))
        assertEquals(VoiceState.ListeningReady, rig.state)
        // The services keep running.
        assertFalse(StopAllServices in rig.effects)
    }

    // Swift: testSessionEndedFromWaitingForAgent
    @Test
    fun `session ended from waitingForAgent`() {
        rig.goToWaitingForAgent()
        rig.clearEffects()

        // The session ends while waiting (plan mode's "continue with clear"): voice stays on for the next.
        assertTrue(rig.send(SessionEnded))
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(StopProcessingFeedback in rig.effects)
        assertTrue(ConfigureVadNormal in rig.effects)
        assertTrue(PlayReadyTone in rig.effects)
    }

    // Replies with the mic muted

    // Swift: testAgentResponseWhileMicMuted
    @Test
    fun `agent response while the mic is muted`() {
        rig.goToListeningReady()
        rig.toggleMicMute() // muted, stays listeningReady
        rig.clearEffects()
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.isMicMuted)

        // The agent starts working (a prompt from the Mac's terminal).
        rig.send(AgentProcessingStarted)
        assertEquals(VoiceState.WaitingForAgent, rig.state)

        // Its reply: still waitingForAgent with the mic muted, and TTS asked for.
        assertTrue(rig.send(AgentResponseReceived("Respuesta")))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(rig.isMicMuted)
        assertTrue(SpeakResponse("Respuesta") in rig.effects)

        // TTS starts: speaking, the mic still muted.
        rig.clearEffects()
        rig.send(TtsStartedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(rig.isMicMuted)
    }

    // Prompts the user sent

    // Swift: testUserPromptSubmittedFromListeningReady
    @Test
    fun `user prompt submitted from listeningReady`() {
        rig.goToListeningReady()
        rig.clearEffects()

        // The user sends a prompt by text (the terminal).
        assertTrue(rig.send(UserPromptSubmitted))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(PauseVad in rig.effects)
        assertTrue(StartProcessingFeedback in rig.effects)
    }

    // Swift: testUserPromptSubmittedFromInactiveIsIgnored
    @Test
    fun `user prompt submitted from inactive is ignored`() {
        assertEquals(VoiceState.Inactive, rig.state)
        rig.clearEffects()

        // A prompt by text with voice mode off must not turn it on.
        assertFalse(rig.send(UserPromptSubmitted), "userPromptSubmitted must be ignored in inactive")
        assertEquals(VoiceState.Inactive, rig.state, "the state must stay inactive")
        assertTrue(rig.effects.isEmpty(), "an ignored userPromptSubmitted must have no effects")
    }

    // Swift: testUserPromptSubmittedFromSpeaking
    @Test
    fun `user prompt submitted from speaking`() {
        rig.goToSpeaking()
        rig.clearEffects()
        assertEquals(VoiceState.Speaking, rig.state)

        // A prompt while TTS speaks: TTS stops.
        assertTrue(rig.send(UserPromptSubmitted))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(StopTts in rig.effects)
        assertTrue(StartProcessingFeedback in rig.effects)
    }

    // Speaker mute

    // Swift: testSpeakerMuteToggle
    @Test
    fun `speaker mute toggle`() {
        rig.goToListeningReady()
        rig.clearEffects()
        assertFalse(rig.isSpeakerMuted)

        assertTrue(rig.toggleSpeakerMute(true))
        assertTrue(rig.isSpeakerMuted)
        // The state does not change.
        assertEquals(VoiceState.ListeningReady, rig.state)

        rig.toggleSpeakerMute(false)
        assertFalse(rig.isSpeakerMuted)
    }

    // Tools

    // Swift: testToolStartedPlaysToolTone
    @Test
    fun `tool started plays the tool tone`() {
        rig.goToWaitingForAgent()
        rig.clearEffects()

        assertTrue(rig.send(ToolStarted("Bash")))
        assertTrue(PlayToolTone in rig.effects)
        // The state does not change.
        assertEquals(VoiceState.WaitingForAgent, rig.state)
    }

    // The agent working from listeningReady

    // Swift: testAgentProcessingStartedFromListeningReady
    @Test
    fun `agent processing started from listeningReady`() {
        rig.goToListeningReady()
        rig.clearEffects()

        // The agent starts working (something the user sent from the terminal before, say).
        assertTrue(rig.send(AgentProcessingStarted))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(rig.context.isAgentProcessing)
        assertTrue(PauseVad in rig.effects)
        assertTrue(MarkProcessingStarted in rig.effects)
        assertTrue(StartProcessingFeedback in rig.effects)
    }

    // Speaking the answer to a permission

    // Swift: testSpeechStartedFromAwaitingPermission
    @Test
    fun `speech started from awaitingPermission`() {
        rig.goToAwaitingPermission("Bash")
        rig.clearEffects()
        assertEquals(VoiceState.AwaitingPermission, rig.state)

        // The user starts speaking the answer.
        assertTrue(rig.send(SpeechStarted))
        assertEquals(VoiceState.Capturing, rig.state)
        // TTS is stopped in case it was speaking.
        assertTrue(StopTts in rig.effects)
    }

    // toolStarted clears lastAgentResponse

    // Swift: testToolStartedClearsLastAgentResponse
    @Test
    fun `tool started clears the last agent response`() {
        rig.goToWaitingForAgent()

        // An intermediate reply ("I'll read the file").
        rig.send(AgentResponseReceived("Voy a leer el archivo"))
        assertNotNull(rig.context.lastAgentResponse)

        // The tool starts: the reply is cleared to wait for the final one after the tool.
        rig.send(ToolStarted("Read"))
        assertNull(rig.context.lastAgentResponse, "toolStarted must clear lastAgentResponse to wait for the final reply")
    }

    // Swift: testToolStartedClearsLastAgentResponseDuringSpeaking
    @Test
    fun `tool started clears the last agent response while speaking`() {
        rig.goToSpeaking(response = "respuesta intermedia")
        assertEquals(VoiceState.Speaking, rig.state)
        assertNotNull(rig.context.lastAgentResponse)

        // The tool starts while TTS speaks.
        rig.send(ToolStarted("Bash"))
        assertEquals(VoiceState.Speaking, rig.state)
        assertNull(rig.context.lastAgentResponse, "toolStarted while speaking must clear lastAgentResponse")
    }

    // Race: when procEnd arrives

    // Swift: testProcEndWithResponseGoesToListeningReady
    @Test
    fun `procEnd with a response stays in listeningReady`() {
        rig.goToWaitingForAgent()

        // The reply arrives and TTS reads it.
        rig.send(AgentResponseReceived("resultado"))
        rig.send(TtsStartedSpeaking)
        rig.send(TtsFinishedSpeaking) // ready tone
        rig.send(ReadyToneCompleted) // listeningReady
        assertEquals(VoiceState.ListeningReady, rig.state)

        // A late procEnd is a self-loop that clears the processing flag.
        rig.clearEffects()
        rig.send(AgentProcessingFinished)
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    // Swift: testProcEndAfterToolStartedStaysWaiting
    @Test
    fun `procEnd after a tool started stays waiting`() {
        // The whole race: an intermediate reply, a tool clears it, procEnd comes with no final reply (so it
        // keeps waiting), and the final reply arrives and is read.
        rig.goToWaitingForAgent(transcription = "haz algo")

        // 1. The intermediate reply.
        rig.send(AgentResponseReceived("Voy a hacerlo"))
        assertNotNull(rig.context.lastAgentResponse)

        // 2. The tool clears it.
        rig.send(ToolStarted("Bash"))
        assertNull(rig.context.lastAgentResponse)

        // 3. procEnd with no final reply: keeps waiting.
        rig.clearEffects()
        rig.send(AgentProcessingFinished)
        assertEquals(VoiceState.WaitingForAgent, rig.state, "procEnd with no lastAgentResponse must stay in waitingForAgent")

        // 4. The final reply arrives: TTS reads it.
        rig.send(AgentResponseReceived("Listo, archivo creado"))
        assertTrue(SpeakResponse("Listo, archivo creado") in rig.effects)
    }

    // Held replies (the user has the floor)

    // Swift: testBackgroundTurnKeepsMicAndHoldsOnlyFinalReply
    @Test
    fun `a background turn keeps the mic and holds only its final reply`() {
        rig.goToListeningReady()
        rig.clearEffects()

        rig.runBackgroundTurn(final = "Ha terminado el subagente de tests")

        assertEquals(VoiceState.ListeningReady, rig.state)
        assertFalse(PauseVad in rig.effects, "A background turn must not take the mic")
        assertFalse(PlayToolTone in rig.effects)
        assertTrue(rig.spokenTexts.isEmpty(), "Nothing is read until the user is quiet")
        assertEquals(listOf("Ha terminado el subagente de tests"), rig.context.heldResponses)
        assertFalse(rig.context.isBackgroundTurn)
        assertFalse(rig.context.isAgentProcessing)
    }

    // Swift: testHeldRepliesAreReadInOrderWhenQuiet
    @Test
    fun `held replies are read in order when the user is quiet`() {
        rig.goToListeningReady()
        rig.runBackgroundTurn(final = "Primero")
        rig.runBackgroundTurn(final = "Segundo")
        rig.runBackgroundTurn(final = "Tercero")
        rig.clearEffects()

        assertTrue(rig.send(HeldResponsesFlushDue))

        assertEquals(listOf("Primero", "Segundo", "Tercero"), rig.spokenTexts)
        assertEquals(PauseVad, rig.effects.firstOrNull())
        assertTrue(rig.context.heldResponses.isEmpty())

        rig.send(TtsStartedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        rig.clearEffects()
        rig.send(TtsFinishedSpeaking)
        assertTrue(PlayReadyTone in rig.effects)
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.ListeningReady, rig.state)
    }

    // Swift: testFlushWithEmptyQueueIsIgnored
    @Test
    fun `flush with an empty queue is ignored`() {
        rig.goToListeningReady()
        assertFalse(rig.send(HeldResponsesFlushDue))
    }

    // Swift: testFlushWhileCapturingIsIgnored
    @Test
    fun `flush while capturing is ignored`() {
        rig.goToListeningReady()
        rig.runBackgroundTurn(final = "Aviso")
        rig.send(SpeechStarted)

        assertFalse(rig.send(HeldResponsesFlushDue))
        assertEquals(VoiceState.Capturing, rig.state)
        assertEquals(listOf("Aviso"), rig.context.heldResponses)
    }

    // Swift: testCaptureSurvivesRepliesPromptsAndTools
    @Test
    fun `the capture survives replies, prompts and tools`() {
        rig.goToCapturing()
        rig.clearEffects()

        rig.send(AgentProcessingStarted)
        rig.send(AgentResponseReceived("Respuesta mientras hablas"))
        rig.send(UserPromptSubmitted)
        assertFalse(rig.send(ToolStarted("Bash")))
        rig.send(AgentProcessingFinished)

        assertEquals(VoiceState.Capturing, rig.state)
        assertTrue(rig.effects.isEmpty(), "The capture must not be paused, spoken over or toned")
        assertEquals(listOf("Respuesta mientras hablas"), rig.context.heldResponses)
        assertFalse(rig.context.isAgentProcessing, "procEnd during capture must not leave a stale flag")

        rig.send(speechEnded())
        rig.send(TranscriptionCompleted("mi mensaje"))
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(rig.context.heldResponses.isEmpty(), "The sent message supersedes the held replies")
    }

    // Swift: testBackgroundTurnInterruptedByUserMessageDropsItsLatestReply
    @Test
    fun `a background turn interrupted by a user message drops its latest reply`() {
        rig.goToListeningReady()
        rig.send(BackgroundTurnStarted)
        rig.send(AgentProcessingStarted)
        rig.send(SpeechStarted)
        rig.send(AgentResponseReceived("Parcial"))
        rig.send(speechEnded())
        rig.send(TranscriptionCompleted("otra cosa"))

        assertFalse(rig.context.isBackgroundTurn)
        assertNull(rig.context.backgroundTurnResponse)
        assertTrue(rig.context.heldResponses.isEmpty())
    }

    // Swift: testSuspendedControllerHoldsNothingAndReturnReadsNoQueue
    @Test
    fun `a suspended controller holds nothing and the return reads no queue`() {
        // The user is in another session: background turns of this one must not fill the queue, or on
        // return the auto-read and the drain both read the same reply.
        rig.goToListeningReady()
        rig.send(SessionSuspended)

        rig.runBackgroundTurn(final = "Primero")
        rig.runBackgroundTurn(final = "Segundo")
        assertTrue(rig.context.heldResponses.isEmpty())
        assertFalse(rig.context.isBackgroundTurn)

        rig.send(SessionResumed)
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.context.heldResponses.isEmpty())
        assertFalse(rig.send(HeldResponsesFlushDue), "Nothing is left for the drain after returning")
    }

    // Swift: testSuspendedListeningReadyDoesNotHoldStrayReplies
    @Test
    fun `a suspended listeningReady does not hold stray replies`() {
        rig.goToListeningReady()
        rig.send(SessionSuspended)

        rig.send(AgentResponseReceived("Respuesta suelta"))

        assertTrue(rig.context.heldResponses.isEmpty())
        assertEquals("Respuesta suelta", rig.context.lastAgentResponse)
    }

    // Swift: testSentDictationDropsStaleHeldRepliesBeforeTheNewAnswer
    @Test
    fun `a sent dictation drops stale held replies before the new answer`() {
        rig.goToListeningReady()
        rig.runBackgroundTurn(final = "Aviso viejo")
        rig.send(SpeechStarted)
        rig.send(speechEnded())
        rig.send(TranscriptionCompleted("nueva pregunta"))
        assertTrue(rig.context.heldResponses.isEmpty())

        rig.clearEffects()
        rig.send(AgentResponseReceived("Respuesta nueva"))
        rig.send(TtsStartedSpeaking)
        rig.send(AgentProcessingFinished)
        rig.send(TtsFinishedSpeaking)
        rig.send(ReadyToneCompleted)

        assertEquals(VoiceState.ListeningReady, rig.state)
        assertFalse(rig.send(HeldResponsesFlushDue), "The old reply must not be read after the new answer")
        assertEquals(listOf("Respuesta nueva"), rig.spokenTexts)
    }

    // Swift: testSubmittedPromptDropsHeldReplies
    @Test
    fun `a submitted prompt drops held replies`() {
        rig.goToListeningReady()
        rig.runBackgroundTurn(final = "Aviso")
        rig.send(BackgroundTurnStarted)

        rig.send(UserPromptSubmitted)

        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(rig.context.heldResponses.isEmpty())
        assertFalse(rig.context.isBackgroundTurn)
    }

    // Swift: testBackgroundTurnThroughPermissionNeverQueuesItsReply
    @Test
    fun `a background turn through a permission never queues its reply`() {
        rig.goToListeningReady()
        rig.send(BackgroundTurnStarted)
        rig.send(AgentProcessingStarted)
        rig.send(AgentResponseReceived("A"))
        assertEquals("A", rig.context.backgroundTurnResponse)

        rig.send(permission("Bash"))
        assertEquals(VoiceState.Speaking, rig.state)
        assertFalse(rig.context.isBackgroundTurn, "Asking the user makes it a foreground turn")
        assertNull(rig.context.backgroundTurnResponse)

        rig.send(TtsFinishedSpeaking)
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        rig.send(UserRespondedPermission(granted = true, always = false, requestId = null))
        assertEquals(VoiceState.WaitingForAgent, rig.state)

        rig.clearEffects()
        rig.send(AgentResponseReceived("B"))
        rig.send(TtsStartedSpeaking)
        rig.send(AgentProcessingFinished)
        rig.send(TtsFinishedSpeaking)
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertEquals(listOf("B"), rig.spokenTexts)
        assertTrue(rig.context.heldResponses.isEmpty())
        assertFalse(rig.send(HeldResponsesFlushDue))

        // The next turn the user opens is not mistaken for a background one.
        rig.send(AgentProcessingStarted)
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        rig.send(UserPromptSubmitted)
        assertTrue(rig.context.heldResponses.isEmpty(), "A is never queued later")
    }

    // Swift: testBackgroundTurnIsDroppedWhenItsPermissionIsAnsweredFromTheTerminal
    @Test
    fun `a background turn is dropped when its permission is answered from the terminal`() {
        rig.goToListeningReady()
        rig.send(BackgroundTurnStarted)
        rig.send(AgentProcessingStarted)
        rig.send(AgentResponseReceived("A"))
        rig.isSpeakerMuted = true
        rig.send(permission("Bash"))
        assertEquals(VoiceState.AwaitingPermission, rig.state)

        // Denied from the terminal: the turn ends without its reply queued.
        rig.send(AgentProcessingFinished)
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.context.heldResponses.isEmpty())
        assertFalse(rig.context.isBackgroundTurn)
    }

    // Swift: testMutingSpeakerWhileReadingDuringBackgroundTurnKeepsTheFloor
    @Test
    fun `muting the speaker while reading during a background turn keeps the floor`() {
        rig.goToListeningReady()
        rig.runBackgroundTurn(final = "Aviso")
        rig.send(BackgroundTurnStarted)
        rig.send(AgentProcessingStarted)
        rig.send(HeldResponsesFlushDue)
        rig.send(TtsStartedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)

        rig.toggleSpeakerMute(true)

        assertEquals(VoiceState.ListeningReady, rig.state, "A background turn never takes the mic")
        assertTrue(rig.context.isBackgroundTurn)
    }

    // Swift: testFlushWithSpeakerMutedDropsQueueSilently
    @Test
    fun `flush with the speaker muted drops the queue silently`() {
        rig.goToListeningReady()
        rig.runBackgroundTurn(final = "Aviso")
        rig.isSpeakerMuted = true
        rig.clearEffects()

        assertTrue(rig.send(HeldResponsesFlushDue))
        assertTrue(rig.spokenTexts.isEmpty())
        assertTrue(rig.context.heldResponses.isEmpty())
    }

    // Swift: testLeavingSessionDropsHeldReplies
    @Test
    fun `leaving the session drops held replies`() {
        rig.goToListeningReady()
        rig.runBackgroundTurn(final = "Aviso")
        rig.send(BackgroundTurnStarted)

        rig.send(SessionSuspended)

        assertTrue(rig.context.heldResponses.isEmpty())
        assertFalse(rig.context.isBackgroundTurn)
    }

    // Swift: testHeldQueueHasASafetyCap
    @Test
    fun `the held queue has a safety cap`() {
        rig.goToListeningReady()
        for (index in 0 until VoiceContext.MAX_HELD_RESPONSES + 5) {
            rig.runBackgroundTurn(final = "Aviso $index")
        }
        assertEquals(VoiceContext.MAX_HELD_RESPONSES, rig.context.heldResponses.size)
        assertEquals("Aviso 5", rig.context.heldResponses.first())
    }

    // Swift: testUserTurnStillTakesTheMic
    @Test
    fun `a user turn still takes the mic`() {
        // A turn the user opened (no backgroundTurnStarted) behaves as before.
        rig.goToListeningReady()
        rig.send(AgentProcessingStarted)
        assertEquals(VoiceState.WaitingForAgent, rig.state)
    }

    // Mic mute toggled from several states

    // Swift: testMuteToggleFromSpeaking
    @Test
    fun `mute toggle from speaking`() {
        rig.goToSpeaking()
        rig.clearEffects()
        assertEquals(VoiceState.Speaking, rig.state)
        assertFalse(rig.isMicMuted)

        // Muting while speaking only changes the flag: TTS goes on.
        rig.toggleMicMute()
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(rig.isMicMuted)
        assertFalse(StopTts in rig.effects, "Muting must not stop TTS")

        // Unmuting while speaking only changes the flag.
        rig.toggleMicMute()
        assertEquals(VoiceState.Speaking, rig.state)
        assertFalse(rig.isMicMuted)
    }

    // Swift: testMuteToggleFromWaitingForAgent
    @Test
    fun `mute toggle from waitingForAgent`() {
        rig.goToWaitingForAgent()
        rig.clearEffects()
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertFalse(rig.isMicMuted)

        // Muting: only the flag, no effects.
        rig.toggleMicMute()
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(rig.isMicMuted)
        assertTrue(rig.effects.isEmpty(), "Muting in waitingForAgent must have no effects")

        // Unmuting: only the flag.
        rig.toggleMicMute()
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertFalse(rig.isMicMuted)
    }

    // Swift: testMuteToggleFromAwaitingPermission
    @Test
    fun `mute toggle from awaitingPermission`() {
        rig.goToAwaitingPermission("Bash")
        rig.clearEffects()
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertFalse(rig.isMicMuted)

        // Muting pauses the VAD (no speech is to be detected).
        rig.toggleMicMute()
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertTrue(rig.isMicMuted)
        assertTrue(PauseVad in rig.effects)

        // Unmuting resumes it (to hear the answer again).
        rig.clearEffects()
        rig.toggleMicMute()
        assertEquals(VoiceState.AwaitingPermission, rig.state)
        assertFalse(rig.isMicMuted)
        assertTrue(ResumeVad in rig.effects)
    }

    // Swift: testMutePersistsThroughStateTransitions
    @Test
    fun `mute persists through state transitions`() {
        // Muted in listeningReady, it lasts through waitingForAgent and speaking.
        rig.goToListeningReady()
        rig.toggleMicMute()
        assertTrue(rig.isMicMuted)

        // The agent starts working (input from the terminal).
        rig.send(AgentProcessingStarted)
        assertEquals(VoiceState.WaitingForAgent, rig.state)
        assertTrue(rig.isMicMuted, "The mic mute must last in waitingForAgent")

        // Reply and TTS.
        rig.send(AgentResponseReceived("respuesta"))
        rig.send(TtsStartedSpeaking)
        assertEquals(VoiceState.Speaking, rig.state)
        assertTrue(rig.isMicMuted, "The mic mute must last in speaking")

        // TTS ends → ready tone → listeningReady.
        rig.send(TtsFinishedSpeaking)
        rig.send(ReadyToneCompleted)
        assertEquals(VoiceState.ListeningReady, rig.state)
        assertTrue(rig.isMicMuted, "The mic mute must last back in listeningReady")
    }
}
