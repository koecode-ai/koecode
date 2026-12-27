// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.audio

/**
 * How the [UtteranceSegmenter] cuts speech into utterances: the iPhone's `VoiceDetectionConfig`
 * (`apple/Shared/VoiceDetectionConfig.swift`), same fields and defaults, plus [maxUtteranceSec] and the pause of a
 * long dictation ([longSpeechSec], [thinkingPauseSec]).
 */
data class VadConfig(
    /** Silence after the VAD's speech end before the utterance is confirmed (the grace period). */
    val postSpeechSilenceSec: Double = 1.5,
    /** Speech start → confirmation (grace included, as iOS) below which an utterance is discarded as noise. */
    val minSpeechSec: Double = 0.3,
    /** Pre-roll: audio kept from before the detected speech start. */
    val preSpeechPaddingSec: Double = 0.4,
    /** Trailing audio kept after the speech end. */
    val postSpeechPaddingSec: Double = 0.3,
    /**
     * Safety cap, Android only: an utterance this long is confirmed even if the VAD still hears speech (iOS has
     * none). Minutes, so a long dictation is never cut: it only stops a VAD that hears noise as speech forever.
     */
    val maxUtteranceSec: Double = MAX_UTTERANCE_SEC,
    /** Speech after which the utterance is a dictation, whose pauses to think last longer ([thinkingPauseSec]). */
    val longSpeechSec: Double = 10.0,
    /**
     * The silence that ends a dictation ([longSpeechSec] of speech): this or [postSpeechSilenceSec], the longer
     * ([dictationSilenceSec]). A short phrase still goes after the user's silence; a long one waits while they think.
     */
    val thinkingPauseSec: Double = 3.0,
) {
    /** The silence that ends a dictation (past [longSpeechSec] of speech); a shorter utterance ends after [postSpeechSilenceSec]. */
    val dictationSilenceSec: Double get() = maxOf(postSpeechSilenceSec, thinkingPauseSec)

    /**
     * This config with the user's silence setting as its grace period, clamped to the range of the
     * iPhone's slider ([USER_SILENCE_MIN_SEC]–[USER_SILENCE_MAX_SEC]). The iPhone applies it on top of the
     * default preset (`VoiceServicesContainer.applyVoiceSettings`).
     */
    fun withUserSilence(seconds: Double): VadConfig =
        copy(postSpeechSilenceSec = seconds.coerceIn(USER_SILENCE_MIN_SEC, USER_SILENCE_MAX_SEC))

    companion object {
        /** The iPhone's «Duración del silencio» slider: 0.5–3.0 s, 1.5 s by default. */
        const val USER_SILENCE_MIN_SEC = 0.5
        const val USER_SILENCE_MAX_SEC = 3.0
        const val USER_SILENCE_DEFAULT_SEC = 1.5

        /** [maxUtteranceSec]'s default: three minutes. */
        const val MAX_UTTERANCE_SEC = 180.0

        /**
         * The config of normal listening: the default preset with the user's silence. While a permission
         * waits for an answer the iPhone uses [VadPreset.Permission] instead (`startWaitingPermission`).
         */
        fun normal(userSilenceSec: Double = USER_SILENCE_DEFAULT_SEC): VadConfig =
            VadPreset.Default.config.withUserSilence(userSilenceSec)
    }
}

/** The iPhone's presets of `VoiceDetectionConfig`, with the same values. */
enum class VadPreset(val config: VadConfig) {
    /** `.default`. */
    Default(VadConfig()),

    /** `.fast`: short commands, less latency. */
    Fast(VadConfig(postSpeechSilenceSec = 0.8, minSpeechSec = 0.2, preSpeechPaddingSec = 0.3, postSpeechPaddingSec = 0.2)),

    /** `.dictation`: long dictation with natural pauses. */
    Dictation(VadConfig(postSpeechSilenceSec = 1.8, minSpeechSec = 0.5, preSpeechPaddingSec = 0.6, postSpeechPaddingSec = 0.5)),

    /** `.relaxed`: users who speak slowly. */
    Relaxed(VadConfig(postSpeechSilenceSec = 2.5, minSpeechSec = 0.4, preSpeechPaddingSec = 0.4, postSpeechPaddingSec = 0.5)),

    /** `.permission`: very short answers («sí», «permitir», «siempre»). */
    Permission(VadConfig(postSpeechSilenceSec = 0.5, minSpeechSec = 0.1, preSpeechPaddingSec = 0.1, postSpeechPaddingSec = 0.1)),
}
