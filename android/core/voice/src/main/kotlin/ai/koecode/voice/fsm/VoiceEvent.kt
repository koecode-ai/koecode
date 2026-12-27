// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.audio.PcmClip

/**
 * The inputs of the voice state machine, the only way to change its state. Equal by payload, except
 * [ToolFinished], whose tool and tool use id are ignored.
 */
sealed interface VoiceEvent {
    /** Short name for the debug log. */
    val shortName: String

    // User

    /** The user turned voice mode on. */
    data object UserActivatedVoice : VoiceEvent {
        override val shortName get() = "user.activate"
    }

    /** The user turned voice mode off. */
    data object UserDeactivatedVoice : VoiceEvent {
        override val shortName get() = "user.deactivate"
    }

    /** The user toggled the mic mute (the new value is already in the snapshot). */
    data object UserToggledMute : VoiceEvent {
        override val shortName get() = "user.toggleMute"
    }

    /** The user muted or unmuted the speaker. */
    data class UserToggledSpeakerMute(val muted: Boolean) : VoiceEvent {
        override val shortName get() = "user.speakerMute($muted)"
    }

    /** The user skipped the reply being read. */
    data object UserSkippedTts : VoiceEvent {
        override val shortName get() = "user.skipTTS"
    }

    /** The user answered by voice the permission [requestId], the one they heard: any other one ignores it. */
    data class UserRespondedPermission(val granted: Boolean, val always: Boolean, val requestId: String?) : VoiceEvent {
        override val shortName get() = "user.permission(${if (granted) (if (always) "always" else "yes") else "no"})"
    }

    /**
     * The permission or question [requestId] was answered and its answer already sent (a card's button, or the last
     * part of a question): the machine only stops waiting for it.
     */
    data class PermissionAnswerSent(val granted: Boolean, val requestId: String?) : VoiceEvent {
        override val shortName get() = "user.permissionSent(${if (granted) "yes" else "no"})"
    }

    /** The user cancelled the current operation. */
    data object UserCancelled : VoiceEvent {
        override val shortName get() = "user.cancel"
    }

    /** The user sent a prompt (by text or voice). */
    data object UserPromptSubmitted : VoiceEvent {
        override val shortName get() = "user.promptSent"
    }

    // Services

    /** The voice services (VAD, ASR) are loaded. */
    data object ServicesReady : VoiceEvent {
        override val shortName get() = "svc.ready"
    }

    /** The services failed to load. */
    data class InitializationFailed(val error: String) : VoiceEvent {
        override val shortName get() = "svc.initFailed"
    }

    /** The ready tone finished playing. */
    data object ReadyToneCompleted : VoiceEvent {
        override val shortName get() = "svc.readyTone"
    }

    /** The VAD heard speech start. */
    data object SpeechStarted : VoiceEvent {
        override val shortName get() = "svc.speechStart"
    }

    /** The VAD heard speech end (silence), with the utterance. */
    data class SpeechEnded(val audio: PcmClip) : VoiceEvent {
        override val shortName get() = "svc.speechEnd"
    }

    /**
     * The speech heard since [SpeechStarted] was dropped before it became an utterance (too short, or our
     * own audio started under it and the segmenter aborted it): no [SpeechEnded] will come.
     */
    data object SpeechDiscarded : VoiceEvent {
        override val shortName get() = "svc.speechDiscarded"
    }

    /** The recognizer finished. */
    data class TranscriptionCompleted(val text: String) : VoiceEvent {
        override val shortName get() = "svc.transcribed"
    }

    /** The recognizer failed. */
    data class TranscriptionFailed(val error: String) : VoiceEvent {
        override val shortName get() = "svc.transcribeFailed"
    }

    /** Audio was interrupted (another app took the mic, or the capture died silently). */
    data object AudioInterrupted : VoiceEvent {
        override val shortName get() = "svc.audioInterrupted"
    }

    /** Audio came back after an interruption. */
    data object AudioRecovered : VoiceEvent {
        override val shortName get() = "svc.audioRecovered"
    }

    /**
     * Recovering the audio failed for good (retries exhausted, or the mic held by another app). Without
     * it the machine waited for [AudioRecovered] forever with a dead mic.
     */
    data class AudioRecoveryFailed(val reason: String) : VoiceEvent {
        override val shortName get() = "svc.audioRecoveryFailed"
    }

    /** TTS started speaking. */
    data object TtsStartedSpeaking : VoiceEvent {
        override val shortName get() = "svc.ttsStart"
    }

    /** The speech sounded to its end. */
    data object TtsFinishedSpeaking : VoiceEvent {
        override val shortName get() = "svc.ttsEnd"
    }

    /** The speech started and ended before its end: the audio cut it, or a sentence could not be synthesized. */
    data object TtsCut : VoiceEvent {
        override val shortName get() = "svc.ttsCut"
    }

    /** The speech will not start. */
    data class TtsFailed(val error: String) : VoiceEvent {
        override val shortName get() = "svc.ttsFailed"
    }

    /** The user has been quiet long enough to read the held replies. */
    data object HeldResponsesFlushDue : VoiceEvent {
        override val shortName get() = "svc.flushHeld"
    }

    // Agent

    /** The agent started working. */
    data object AgentProcessingStarted : VoiceEvent {
        override val shortName get() = "agent.procStart"
    }

    /**
     * The turn about to start was not opened by the user (a background task notification or a message
     * from another session). Comes right before its [AgentProcessingStarted].
     */
    data object BackgroundTurnStarted : VoiceEvent {
        override val shortName get() = "agent.backgroundTurn"
    }

    /**
     * The question [requestId], of several parts, moved to its next one: the part read was answered by voice, on its
     * card or on another device. The next part is a prompt the user has not heard.
     */
    data class NextQuestionPart(val requestId: String) : VoiceEvent {
        override val shortName get() = "agent.nextQuestionPart"
    }

    data object PermissionCleared : VoiceEvent {
        override val shortName get() = "agent.permissionCleared"
    }

    /** The agent finished working (with no reply to read). */
    data object AgentProcessingFinished : VoiceEvent {
        override val shortName get() = "agent.procEnd"
    }

    /**
     * A prompt of the user's will never reach the agent: the engine refused it, or the outbox gave it up
     * (its delivery is `failed`). No turn comes for it, so the wait ends.
     */
    data object PromptNotSent : VoiceEvent {
        override val shortName get() = "agent.promptNotSent"
    }

    /** The agent asks for a permission. */
    data class AgentRequestedPermission(val tool: String, val message: String?, val allowAlways: Boolean) : VoiceEvent {
        override val shortName get() = "agent.permission"
    }

    /**
     * The agent sent a reply to read aloud. [itemId] is the engine's id of its chat item, by which the app knows
     * a reply voice already took (the app's `VoiceCoordinator`); the table does not read it.
     */
    data class AgentResponseReceived(val text: String, val itemId: String? = null) : VoiceEvent {
        override val shortName get() = "agent.response"
    }

    /** The agent started compacting. */
    data object AgentCompactingStarted : VoiceEvent {
        override val shortName get() = "agent.compactStart"
    }

    /** The agent finished compacting. */
    data object AgentCompactingFinished : VoiceEvent {
        override val shortName get() = "agent.compactEnd"
    }

    /** The agent started running a tool. */
    data class ToolStarted(val tool: String) : VoiceEvent {
        override val shortName get() = "agent.tool($tool)"
    }

    /**
     * The agent finished running a tool. Every [ToolFinished] equals every other, as in Swift, where the
     * tool name and tool use id are ignored by `==`.
     */
    class ToolFinished(val tool: String, val toolUseId: String? = null) : VoiceEvent {
        override val shortName get() = "agent.toolEnd($tool)"

        override fun equals(other: Any?): Boolean = other is ToolFinished
        override fun hashCode(): Int = ToolFinished::class.hashCode()
        override fun toString(): String = "ToolFinished(tool=$tool, toolUseId=$toolUseId)"
    }

    // System

    /** The session is connected and ready. */
    data object SessionReady : VoiceEvent {
        override val shortName get() = "sys.sessionReady"
    }

    /** The user moved to another session: a silent move to a stable state, with no sounds. */
    data object SessionSuspended : VoiceEvent {
        override val shortName get() = "sys.sessionSuspend"
    }

    /** The user came back to this session: paused services resume. */
    data object SessionResumed : VoiceEvent {
        override val shortName get() = "sys.sessionResume"
    }

    /** The session disconnected or closed. */
    data object SessionEnded : VoiceEvent {
        override val shortName get() = "sys.sessionEnd"
    }
}
