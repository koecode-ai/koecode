// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

/**
 * The states of the voice conversation. Muting the mic is not a state: it is global and reaches the table
 * in [VoiceSessionSnapshot.isMicMuted].
 *
 * The names users see («Inactivo», «Escuchando»…) are not here: the app maps each state to a string
 * resource.
 */
enum class VoiceState(
    /** The name in the debug log ([toString]). */
    val rawValue: String,
) {
    /** Voice off. VAD off, TTS off. */
    Inactive("inactive"),

    /** Loading the services and playing the ready tone. VAD loading or paused, TTS idle. */
    Initializing("initializing"),

    /** Waiting for the user to speak. VAD active, TTS idle. */
    ListeningReady("listeningReady"),

    /** The user is speaking: capturing audio. VAD detecting, TTS idle. */
    Capturing("capturing"),

    /** Turning the captured audio into text. VAD paused, TTS idle. */
    Transcribing("transcribing"),

    /** The agent is working on the message. VAD paused, TTS idle. */
    WaitingForAgent("waitingForAgent"),

    /** Reading a reply aloud. VAD paused, TTS speaking. */
    Speaking("speaking"),

    /** Waiting for a spoken answer to a permission (yes, no, always). Quick VAD, TTS may speak. */
    AwaitingPermission("awaitingPermission"),

    /** A recoverable error. VAD off, TTS may speak (the error message). */
    Error("error"),
    ;

    /** Whether voice is on (neither inactive nor in error). */
    val isActive: Boolean
        get() = this != Inactive && this != Error

    /** Whether the user's voice is taken as input. */
    val canReceiveUserInput: Boolean
        get() = this == ListeningReady || this == Capturing || this == AwaitingPermission

    /**
     * Voice is on and not idle listening: starting, capturing, transcribing, waiting for the agent, speaking or
     * asking a permission (the Mac's voice exchange with Koe, `session.voice_exchange`, lasts while it is).
     */
    val isBusy: Boolean
        get() = isActive && this != ListeningReady

    /**
     * The states where the user has the floor: replies are held, not spoken, and background turns leave
     * the mic alone.
     */
    val userHasFloor: Boolean
        get() = this == ListeningReady || this == Capturing || this == Transcribing

    override fun toString(): String = rawValue
}
