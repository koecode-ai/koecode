// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice.debug

import ai.koecode.voice.audio.VadPreset
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.tone.Tone
import java.util.Locale

/**
 * The debug builds' voice commands over adb:
 * `adb shell am broadcast -n ai.koecode.android/.voice.debug.VoiceDebugReceiver
 * --es cmd <name> [--es <key> <value> …]`. Every answer is a JSON event in logcat (`adb logcat -s KoeVoice`).
 */
sealed interface VoiceDebugCommand {
    /**
     * Passes [wav] (absolute, or relative to the app's external files folder) through the whole pipeline: VAD
     * with [preset] → the [recognizer] (null: the effective one for [RecognizerChoice.DEFAULT], with its
     * fallback; [VadOnly]: none). [speed]: 0 = as fast as possible, 1 = real time.
     */
    data class Listen(
        val wav: String,
        val recognizer: RecognizerSpec,
        val locale: Locale,
        val preset: VadPreset,
        val speed: Double,
    ) : VoiceDebugCommand

    /** Speaks [text] with the TTS on our own output, sentence by sentence, after what is already queued. */
    data class Speak(val text: String, val locale: Locale, val voiceId: String?, val speed: Float) : VoiceDebugCommand

    /** Plays [tone] at the default volumes and logs its real end. */
    data class PlayTone(val tone: Tone) : VoiceDebugCommand

    /** Stops the TTS and a `listen` in progress. */
    data object Stop : VoiceDebugCommand

    /** Logs the audio devices, the communication device, the mode and the input chosen. */
    data object Routes : VoiceDebugCommand

    /** Logs the TTS voices, ordered as the settings show them, of [locale] (all when null). */
    data class Voices(val locale: Locale?) : VoiceDebugCommand

    /**
     * Logs each recognizer's availability for [locale], Parakeet's model and the effective recognizer for
     * [choice]; [install]: also asks the system for the language pack (a dialog on the device).
     */
    data class Recognizer(val choice: RecognizerChoice, val locale: Locale, val install: Boolean) : VoiceDebugCommand

    /** Which recognizer a `listen` uses. */
    sealed interface RecognizerSpec {
        /** The one voice mode would use: [RecognizerChoice.DEFAULT], or the other when it is not ready. */
        data object Effective : RecognizerSpec

        /** Exactly [choice], or an error when it is not ready. */
        data class Only(val choice: RecognizerChoice) : RecognizerSpec

        /** None: VAD and segmenter only. */
        data object VadOnly : RecognizerSpec
    }

    companion object {
        const val EXTRA_CMD = "cmd"
        val DEFAULT_LOCALE: Locale = Locale.forLanguageTag("es-ES")

        /** Every command name, for the error that lists them. */
        val NAMES = listOf("listen", "speak", "tone", "stop", "routes", "voices", "recognizer")

        /** [name] with its string extras ([extra] by key) as a command, or why it is not one. */
        fun parse(name: String?, extra: (String) -> String?): Result<VoiceDebugCommand> = runCatching {
            fun text(key: String): String? = extra(key)?.trim()?.takeIf { it.isNotEmpty() }
            fun locale(): Locale? = text("locale")?.let { tag ->
                Locale.forLanguageTag(tag.replace('_', '-')).takeIf { it.language.isNotEmpty() }
                    ?: bad("locale", tag, "a BCP 47 tag such as es-ES")
            }
            fun choice(raw: String): RecognizerChoice = parseChoice(raw) ?: bad("recognizer", raw, "system|parakeet")
            when (name?.trim()?.lowercase()) {
                "listen" -> Listen(
                    wav = text("wav") ?: missing("wav", "a WAV path, absolute or relative to the app's external files"),
                    recognizer = when (val raw = text("recognizer")?.lowercase()) {
                        null, "auto", "default" -> RecognizerSpec.Effective
                        "none", "vad" -> RecognizerSpec.VadOnly
                        else -> RecognizerSpec.Only(choice(raw))
                    },
                    locale = locale() ?: DEFAULT_LOCALE,
                    preset = text("preset")?.let { raw ->
                        VadPreset.entries.firstOrNull { it.name.equals(raw, ignoreCase = true) }
                            ?: bad("preset", raw, VadPreset.entries.joinToString("|") { it.name.lowercase() })
                    } ?: VadPreset.Default,
                    speed = text("speed")?.let { raw ->
                        when (raw.lowercase()) {
                            "fast" -> 0.0
                            "realtime", "real" -> 1.0
                            else -> raw.toDoubleOrNull()?.takeIf { it >= 0 && it.isFinite() }
                        } ?: bad("speed", raw, "fast|realtime|<factor ≥ 0>")
                    } ?: 0.0,
                )
                "speak" -> Speak(
                    text = text("text") ?: missing("text", "what to say"),
                    locale = locale() ?: DEFAULT_LOCALE,
                    voiceId = text("voice"),
                    speed = text("speed")?.let { raw -> raw.toFloatOrNull()?.takeIf { it.isFinite() } ?: bad("speed", raw, "0.5–2.0") }
                        ?: SpeechSettings.DEFAULT_SPEED,
                )
                "tone" -> PlayTone(
                    text("name")?.let { raw -> parseTone(raw) ?: bad("name", raw, TONE_NAMES) } ?: missing("name", TONE_NAMES),
                )
                "stop" -> Stop
                "routes" -> Routes
                "voices" -> Voices(locale())
                "recognizer" -> Recognizer(
                    choice = text("choice")?.let(::choice) ?: RecognizerChoice.DEFAULT,
                    locale = locale() ?: DEFAULT_LOCALE,
                    install = text("install")?.let { raw ->
                        when (raw.lowercase()) {
                            "true", "1", "yes" -> true
                            "false", "0", "no" -> false
                            else -> bad("install", raw, "true|false")
                        }
                    } ?: false,
                )
                null -> throw IllegalArgumentException("missing extra '$EXTRA_CMD': ${NAMES.joinToString("|")}")
                else -> throw IllegalArgumentException("unknown cmd '$name': ${NAMES.joinToString("|")}")
            }
        }

        private fun parseChoice(raw: String): RecognizerChoice? = when (raw.lowercase()) {
            "system", "sys" -> RecognizerChoice.System
            "parakeet", "local", "sherpa" -> RecognizerChoice.Parakeet
            else -> null
        }

        private val TONE_NAMES = Tone.entries.joinToString("|") { toneName(it) }

        /** `ready`, `session_done`…: the tone's name in snake case. */
        fun toneName(tone: Tone): String = tone.name.replace(Regex("(?<=[a-z])(?=[A-Z])"), "_").lowercase()

        private fun parseTone(raw: String): Tone? = Tone.entries.firstOrNull { toneName(it) == raw.lowercase().replace('-', '_') }

        private fun missing(key: String, expected: String): Nothing =
            throw IllegalArgumentException("missing extra '$key' ($expected)")

        private fun bad(key: String, value: String, expected: String): Nothing =
            throw IllegalArgumentException("bad '$key' ($value): use $expected")
    }
}
