// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.recognition.availability
import ai.koecode.voice.recognition.ofKind
import java.util.Locale
import kotlinx.coroutines.flow.StateFlow

/**
 * What the screens need to get a recognizer ready (Settings › Conversation and the voice test): whether each
 * recognizer can transcribe a language, the system's language pack (its download is a system dialog), and
 * Parakeet's model (download with progress, cancel and delete).
 */
interface RecognizerSetup {
    /** What each recognizer lacks for [locale], if anything. Never throws. */
    suspend fun availability(locale: Locale): Map<RecognizerChoice, RecognizerAvailability>

    /** Asks the system to download [locale]'s language pack (its dialog); whether the request was made. */
    suspend fun requestLanguagePack(locale: Locale): Boolean

    /** Where Parakeet's model is, updated as it downloads. */
    val parakeetModel: StateFlow<ModelState>

    /** The space Parakeet's model takes once installed (~670 MB). */
    val parakeetSizeBytes: Long

    /**
     * Starts (or resumes) the model's download in the background; over mobile data only with [allowMetered] (the
     * user chose so), otherwise it fails with [ModelError.MeteredNetwork].
     */
    fun downloadParakeet(allowMetered: Boolean)

    /** Stops the download; what was downloaded stays, so the next one resumes. */
    fun cancelParakeet()

    /** Removes the model and any partial download. */
    suspend fun deleteParakeet()

    companion object {
        /** Over the app's recognizers and Parakeet's [models] ([VoiceAudioGraph.recognizers], [VoiceAudioGraph.parakeetModels]). */
        fun of(recognizers: () -> List<SpeechToText>, models: () -> ParakeetModelStore): RecognizerSetup = object : RecognizerSetup {
            override suspend fun availability(locale: Locale): Map<RecognizerChoice, RecognizerAvailability> =
                recognizers().availability(locale)

            override suspend fun requestLanguagePack(locale: Locale): Boolean =
                recognizers().ofKind(RecognizerChoice.System).requestInstall(locale)

            override val parakeetModel: StateFlow<ModelState> get() = models().state

            override val parakeetSizeBytes: Long get() = models().archive.installedBytes

            override fun downloadParakeet(allowMetered: Boolean) {
                models().start(allowMetered)
            }

            override fun cancelParakeet() = models().cancel()

            override suspend fun deleteParakeet() = models().delete()
        }
    }
}
