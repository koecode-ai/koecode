// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import java.util.Locale

/** The recognizers the user can choose from. */
enum class RecognizerChoice {
    /**
     * The system's on-device recognizer fed with our audio (`createOnDeviceSpeechRecognizer` +
     * `EXTRA_AUDIO_SOURCE`, API 33+). It needs no 670 MB download, like the iPhone's.
     */
    System,

    /** Parakeet TDT 0.6B v3 int8 on sherpa-onnx, downloaded on demand. */
    Parakeet,
    ;

    companion object {
        /**
         * The default. Trying both on real phones with real voices decides whether it
         * becomes [Parakeet]: this is the one line to change.
         */
        val DEFAULT: RecognizerChoice = System
    }
}

/** Whether a recognizer can transcribe a language here and now. */
sealed interface RecognizerAvailability {
    /** It can. */
    data object Ready : RecognizerAvailability

    /** The system recognizer exists but the language is not installed: [SpeechToText.requestInstall]. */
    data object NeedsLanguagePack : RecognizerAvailability

    /** Parakeet's model is not on the device: its store downloads it. */
    data object NeedsModel : RecognizerAvailability

    /** It cannot run here at all (API below 33, no on-device service, language not offered…). */
    data class Unsupported(val reason: String) : RecognizerAvailability
}

/** Which recognizer voice mode uses, and why. */
sealed interface RecognizerResolution {
    /** Use [recognizer]; [isFallback] when it is not the one the user chose. */
    data class Use(val recognizer: RecognizerChoice, val isFallback: Boolean) : RecognizerResolution

    /** No recognizer can run: what each one lacks, for the interface to say what to install. */
    data class NoRecognizer(val availability: Map<RecognizerChoice, RecognizerAvailability>) : RecognizerResolution
}

/**
 * The fallback rule, in one place: the user's [choice] when it is ready, otherwise the first other
 * recognizer that is ready (Parakeet covers Android 12, a device with no on-device service or no language
 * pack; the system covers Parakeet without its model), otherwise none. A recognizer missing from
 * [availability] is unsupported.
 */
fun effectiveRecognizer(
    choice: RecognizerChoice,
    availability: Map<RecognizerChoice, RecognizerAvailability>,
): RecognizerResolution {
    val order = listOf(choice) + RecognizerChoice.entries.filter { it != choice }
    val ready = order.firstOrNull { availability[it] == RecognizerAvailability.Ready }
        ?: return RecognizerResolution.NoRecognizer(
            RecognizerChoice.entries.associateWith { availability[it] ?: RecognizerAvailability.Unsupported("absent") },
        )
    return RecognizerResolution.Use(ready, isFallback = ready != choice)
}

/**
 * Asks each of [recognizers] for its availability in [locale] and picks one with [effectiveRecognizer].
 * Its recognizer is null when none can run (a question that throws counts as unsupported): voice mode then
 * says there is no recognizer instead of failing or waiting forever.
 */
suspend fun selectRecognizer(
    choice: RecognizerChoice,
    locale: Locale,
    recognizers: List<SpeechToText>,
): RecognizerSelection {
    val resolution = effectiveRecognizer(choice, recognizers.availability(locale))
    val selected = (resolution as? RecognizerResolution.Use)?.let { use -> recognizers.ofKind(use.recognizer) }
    return RecognizerSelection(selected, resolution)
}

/**
 * [selectRecognizer], then the one picked gets ready for [locale] ([SpeechToText.prepare]; nothing when none
 * can run). [onSelected] hears the selection before it loads, so a caller cancelled meanwhile knows what to
 * free. Throws what the preparation throws.
 */
suspend fun selectAndPrepare(
    choice: RecognizerChoice,
    locale: Locale,
    recognizers: List<SpeechToText>,
    onSelected: (RecognizerSelection) -> Unit = {},
): RecognizerSelection {
    val selection = selectRecognizer(choice, locale, recognizers)
    onSelected(selection)
    selection.recognizer?.prepare(locale)
    return selection
}

/** What each of these recognizers lacks for [locale], if anything ([availabilityOrUnsupported]: never throws). */
suspend fun List<SpeechToText>.availability(locale: Locale): Map<RecognizerChoice, RecognizerAvailability> =
    associate { stt -> stt.kind to stt.availabilityOrUnsupported(locale) }

/** The recognizer of [kind] among these (the app always has one of each). */
fun List<SpeechToText>.ofKind(kind: RecognizerChoice): SpeechToText = first { it.kind == kind }

/** What [selectRecognizer] found: the recognizer to use (null when none can run) and why. */
data class RecognizerSelection(val recognizer: SpeechToText?, val resolution: RecognizerResolution)
