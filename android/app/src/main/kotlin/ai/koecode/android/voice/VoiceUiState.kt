// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.common.ActionProblem
import ai.koecode.state.SessionRef
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.recognition.RecognizerSelection

/**
 * What voice mode shows (the chat bar, the notification, the settings): the state of the machine of the
 * session voice follows, and what the audio services say. Published by [VoiceCoordinator.ui].
 */
data class VoiceUiState(
    /** The session voice follows: the chat on screen, or the last one with the app in the background. */
    val session: SessionRef? = null,
    /** Its voice machine's state; [VoiceState.Inactive] when voice is off. */
    val state: VoiceState = VoiceState.Inactive,
    /**
     * Voice is on in some session, or asked for ([claiming]): the foreground service and the headset buttons
     * live while this holds. Unlike [isActive], also in [VoiceState.Error] (the notification shows it, and
     * «Terminar») and while voice is carried to the session shown.
     */
    val running: Boolean = false,
    /** Voice was asked for and waits (up to 1.5 s) for the other devices to let go of it ([VoiceHandoff]). */
    val claiming: Boolean = false,
    /** The mic is muted (global, as on the iPhone: it does not change with the session). */
    val micMuted: Boolean = false,
    /** The speaker is muted (global): nothing is read aloud. */
    val speakerMuted: Boolean = false,
    /** What the recognizer heard so far of the phrase being dictated; null when none is. */
    val partial: String? = null,
    /** The mic's level, 0–1, for the meter; 0 while nothing is captured. */
    val level: Float = 0f,
    /** The mic delivers only silence with the permission granted (muted at the source): the bar warns. */
    val hearingSilence: Boolean = false,
    /** The last thing that went wrong, until [VoiceCoordinator.dismissError] or voice starts again. */
    val error: VoiceError? = null,
    /**
     * The recognizer picked when voice started, or the one used instead when the chosen one cannot run
     * ([RecognizerSelection.resolution]); null before voice started once.
     */
    val recognizer: RecognizerSelection? = null,
) {
    /** Voice is on for [session] (neither off nor in error). */
    val isActive: Boolean get() = state.isActive

    /** Waiting for the other devices or loading the services (the bar's spinner on the wave button). */
    val isInitializing: Boolean get() = claiming || state == VoiceState.Initializing
}

/** What went wrong in voice mode. */
sealed interface VoiceError {
    /** A failure of the voice services, already in words (localized by [SpokenPhrases.describe] or the machine). */
    data class Message(val text: String) : VoiceError

    /** An action on the session (send, answer, cancel) did not go through. */
    data class Action(val problem: ActionProblem) : VoiceError
}
