// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice.debug

import ai.koecode.android.voice.debug.VoiceDebugCommand.RecognizerSpec
import ai.koecode.voice.audio.VadPreset
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.tone.Tone
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceDebugCommandTest {
    private fun parse(name: String?, vararg extras: Pair<String, String>) = VoiceDebugCommand.parse(name) { extras.toMap()[it] }

    private fun error(name: String?, vararg extras: Pair<String, String>): String =
        parse(name, *extras).exceptionOrNull()?.message ?: throw AssertionError("$name parsed")

    @Test
    fun theDebugBuildHasTheReceiver() {
        // The other side of verifyReleaseWithoutVoiceDebug (app/build.gradle.kts), which finds none of it in release.
        Class.forName("ai.koecode.android.voice.debug.VoiceDebugReceiver")
    }

    @Test
    fun listenTakesTheWavAndDefaultsToTheEffectiveRecognizerInSpanishAsFastAsPossible() {
        assertEquals(
            VoiceDebugCommand.Listen("voice/p02.wav", RecognizerSpec.Effective, Locale.forLanguageTag("es-ES"), VadPreset.Default, 0.0),
            parse("listen", "wav" to "voice/p02.wav").getOrThrow(),
        )
    }

    @Test
    fun listenTakesItsOptions() {
        assertEquals(
            VoiceDebugCommand.Listen("/sdcard/a.wav", RecognizerSpec.Only(RecognizerChoice.Parakeet), Locale.forLanguageTag("en-US"), VadPreset.Permission, 1.0),
            parse("LISTEN", "wav" to "/sdcard/a.wav", "recognizer" to "parakeet", "locale" to "en_US", "preset" to "permission", "speed" to "realtime").getOrThrow(),
        )
        assertEquals(RecognizerSpec.VadOnly, (parse("listen", "wav" to "a.wav", "recognizer" to "none").getOrThrow() as VoiceDebugCommand.Listen).recognizer)
        assertEquals(RecognizerSpec.Only(RecognizerChoice.System), (parse("listen", "wav" to "a.wav", "recognizer" to "system").getOrThrow() as VoiceDebugCommand.Listen).recognizer)
    }

    @Test
    fun badOrMissingExtrasSayWhatToUse() {
        assertTrue(error("listen").contains("'wav'"))
        assertTrue(error("listen", "wav" to "a.wav", "recognizer" to "whisper").contains("system|parakeet"))
        assertTrue(error("listen", "wav" to "a.wav", "preset" to "turbo").contains("permission"))
        assertTrue(error("listen", "wav" to "a.wav", "speed" to "-1").contains("'speed'"))
        assertTrue(error("speak").contains("'text'"))
        assertTrue(error("tone", "name" to "beep").contains("session_done"))
        assertTrue(error("recognizer", "install" to "maybe").contains("true|false"))
        assertTrue(error("dance").contains("unknown cmd"))
        assertTrue(error(null).contains("'cmd'"))
    }

    @Test
    fun speakTakesTheTextVoiceAndSpeed() {
        assertEquals(
            VoiceDebugCommand.Speak("Hola. Adiós.", Locale.forLanguageTag("es-ES"), null, SpeechSettings.DEFAULT_SPEED),
            parse("speak", "text" to "Hola. Adiós.").getOrThrow(),
        )
        assertEquals(
            VoiceDebugCommand.Speak("Hi", Locale.forLanguageTag("en-GB"), "en-gb-x-abc", 1.5f),
            parse("speak", "text" to "Hi", "locale" to "en-GB", "voice" to "en-gb-x-abc", "speed" to "1.5").getOrThrow(),
        )
    }

    @Test
    fun everyToneHasItsSnakeCaseName() {
        for (tone in Tone.entries) {
            assertEquals(VoiceDebugCommand.PlayTone(tone), parse("tone", "name" to VoiceDebugCommand.toneName(tone)).getOrThrow())
        }
        assertEquals("session_done", VoiceDebugCommand.toneName(Tone.SessionDone))
    }

    @Test
    fun theOtherCommands() {
        assertEquals(VoiceDebugCommand.Routes, parse("routes").getOrThrow())
        assertEquals(VoiceDebugCommand.Stop, parse("stop").getOrThrow())
        assertEquals(VoiceDebugCommand.Voices(null), parse("voices").getOrThrow())
        assertEquals(VoiceDebugCommand.Voices(Locale.forLanguageTag("es-ES")), parse("voices", "locale" to "es-ES").getOrThrow())
        assertEquals(
            VoiceDebugCommand.Recognizer(RecognizerChoice.DEFAULT, Locale.forLanguageTag("es-ES"), install = false),
            parse("recognizer").getOrThrow(),
        )
        assertEquals(
            VoiceDebugCommand.Recognizer(RecognizerChoice.Parakeet, Locale.forLanguageTag("es-ES"), install = true),
            parse("recognizer", "choice" to "parakeet", "install" to "true").getOrThrow(),
        )
    }
}
