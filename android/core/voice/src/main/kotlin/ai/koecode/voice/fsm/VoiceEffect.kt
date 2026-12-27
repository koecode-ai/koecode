// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.audio.PcmClip

/**
 * What a transition asks the voice services to do, in order. The controller hands them to its
 * [VoiceEffectHandler]; the adapter of the app runs them. Equal by payload.
 */
sealed interface VoiceEffect {
    /** Short name for the debug log. */
    val shortName: String

    // Services

    /** Load every voice service (VAD, ASR, TTS). */
    data object InitializeServices : VoiceEffect {
        override val shortName get() = "initServices"
    }

    /** Stop every service and free its resources. */
    data object StopAllServices : VoiceEffect {
        override val shortName get() = "stopAll"
    }

    /** Stop the services without unloading the models (a temporary pause). */
    data object PauseAllServices : VoiceEffect {
        override val shortName get() = "pauseAll"
    }

    // VAD

    /** Start capturing audio and the VAD. */
    data object StartVad : VoiceEffect {
        override val shortName get() = "startVAD"
    }

    /** Pause the VAD (audio is still captured). */
    data object PauseVad : VoiceEffect {
        override val shortName get() = "pauseVAD"
    }

    /** Resume the VAD. */
    data object ResumeVad : VoiceEffect {
        override val shortName get() = "resumeVAD"
    }

    /** Tune the VAD for short answers (permissions). */
    data object ConfigureVadForPermission : VoiceEffect {
        override val shortName get() = "vadPermission"
    }

    /** Restore the VAD's normal tuning. */
    data object ConfigureVadNormal : VoiceEffect {
        override val shortName get() = "vadNormal"
    }

    // ASR

    /** Transcribe the captured utterance. */
    data class TranscribeAudio(val audio: PcmClip) : VoiceEffect {
        override val shortName get() = "transcribe"
    }

    // TTS

    /** Read a reply aloud. */
    data class SpeakResponse(val text: String) : VoiceEffect {
        override val shortName get() = "speak"
    }

    /** Read a permission prompt aloud. */
    data class SpeakPermissionPrompt(val tool: String, val allowAlways: Boolean) : VoiceEffect {
        override val shortName get() = "speakPermission"
    }

    /** Stop TTS at once. */
    data object StopTts : VoiceEffect {
        override val shortName get() = "stopTTS"
    }

    /** Say that the agent is compacting. */
    data object SpeakCompactingMessage : VoiceEffect {
        override val shortName get() = "speakCompacting"
    }

    data object SpeakUnsentNotice : VoiceEffect {
        override val shortName get() = "speakUnsent"
    }

    // Feedback

    /** Play the "ready to listen" tone. */
    data object PlayReadyTone : VoiceEffect {
        override val shortName get() = "readyTone"
    }

    /** Play the "message sent" tone. */
    data object PlaySentTone : VoiceEffect {
        override val shortName get() = "sentTone"
    }

    /** Play the tool tone. */
    data object PlayToolTone : VoiceEffect {
        override val shortName get() = "toolTone"
    }

    /** Start watching the silence for the processing tone. */
    data object StartProcessingFeedback : VoiceEffect {
        override val shortName get() = "startProcFeedback"
    }

    /** Stop watching the silence. */
    data object StopProcessingFeedback : VoiceEffect {
        override val shortName get() = "stopProcFeedback"
    }

    /** Processing started (resets the silence counter). */
    data object MarkProcessingStarted : VoiceEffect {
        override val shortName get() = "markProcessing"
    }

    // Agent

    /** Send the transcription to the agent. */
    data class SendToAgent(val text: String) : VoiceEffect {
        override val shortName get() = "sendAgent"
    }

    /**
     * Leave the transcription in the session's text field: a request of the agent waits that it does not answer, and it
     * cannot go now. An agent whose prompts are typed in its terminal has the permission's dialog there, which
     * would take the text and its Enter for the answer.
     */
    data class KeepDictation(val text: String) : VoiceEffect {
        override val shortName get() = "keepDictation"
    }

    /** Send the answer to the permission [requestId]. */
    data class SendPermissionResponse(val granted: Boolean, val always: Boolean, val requestId: String?) : VoiceEffect {
        override val shortName get() = "permissionResp"
    }

    /**
     * Take a transcription as a possible answer to the pending permission: the adapter parses it and
     * sends the matching event back.
     */
    data class ProcessPermissionTranscription(val text: String) : VoiceEffect {
        override val shortName get() = "processPermTrans"
    }

    /** Cancel the agent's current operation. */
    data object CancelAgentOperation : VoiceEffect {
        override val shortName get() = "cancelAgent"
    }

    // UI

    /** Show an error to the user. */
    data class ShowError(val message: String) : VoiceEffect {
        override val shortName get() = "showError"
    }
}
