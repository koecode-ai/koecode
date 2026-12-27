// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import java.util.Locale

/**
 * A recognizer that cannot exist here, saying why: the system recognizer below API 33, where
 * `EXTRA_AUDIO_SOURCE` and `checkRecognitionSupport` are missing. [availability] always answers with
 * [reason], so [selectRecognizer] falls back to the other recognizer or reports that there is none; it never
 * fails nor blocks.
 */
class UnavailableSpeechToText(
    override val kind: RecognizerChoice,
    val reason: RecognizerAvailability.Unsupported,
) : SpeechToText {
    override suspend fun availability(locale: Locale): RecognizerAvailability = reason

    override suspend fun prepare(locale: Locale): Unit = throw RecognizerUnavailableException(reason)

    override fun open(request: RecognitionRequest, callback: RecognitionCallback): RecognitionSession =
        throw RecognizerUnavailableException(reason)
}
