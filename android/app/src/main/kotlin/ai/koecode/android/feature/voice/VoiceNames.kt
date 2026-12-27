// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.R
import ai.koecode.voice.speech.TtsVoice
import android.speech.tts.Voice
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource

/*
 * How a voice reads in the settings: never the engine's id («es-es-x-eea-local»), but
 * its language and country, a letter among the voices of that language, and how it speaks: offline, or with the
 * network, which sends the text away.
 */

/** «Español (España) · Voz A»: [letters] are those of the voices listed with it ([TtsVoice.letters]). */
@Composable
fun voiceName(voice: TtsVoice, letters: Map<String, String>): String {
    val language = voice.locale.languageName()
    return letters[voice.code]?.let { stringResource(R.string.voice_name, language, it) } ?: language
}

/** «Sin conexión · Calidad alta», or «Necesita internet: …» for a network voice. */
@Composable
fun voiceDetail(voice: TtsVoice): String {
    val delivery = stringResource(if (voice.requiresNetwork) R.string.voice_needs_internet else R.string.voice_offline)
    return stringResource(R.string.dot_joined, delivery, stringResource(qualityName(voice.quality)))
}

/** The engine's quality (`Voice.QUALITY_*`) in words. */
private fun qualityName(quality: Int): Int = when {
    quality >= Voice.QUALITY_VERY_HIGH -> R.string.voice_quality_very_high
    quality >= Voice.QUALITY_HIGH -> R.string.voice_quality_high
    quality >= Voice.QUALITY_NORMAL -> R.string.voice_quality_normal
    else -> R.string.voice_quality_low
}
