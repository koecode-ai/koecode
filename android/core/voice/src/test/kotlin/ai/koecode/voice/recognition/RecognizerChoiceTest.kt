// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import ai.koecode.voice.FakeRecognizer
import ai.koecode.voice.recognition.RecognizerAvailability.NeedsLanguagePack
import ai.koecode.voice.recognition.RecognizerAvailability.NeedsModel
import ai.koecode.voice.recognition.RecognizerAvailability.Ready
import ai.koecode.voice.recognition.RecognizerAvailability.Unsupported
import ai.koecode.voice.recognition.RecognizerChoice.Parakeet
import ai.koecode.voice.recognition.RecognizerChoice.System
import kotlinx.coroutines.runBlocking
import java.util.Locale
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertSame

class RecognizerChoiceTest {
    private val api32 = Unsupported("API 32")

    @Test
    fun systemIsTheDefault() {
        assertEquals(System, RecognizerChoice.DEFAULT)
    }

    @Test
    fun theChoiceWinsWhenReady() {
        assertEquals(RecognizerResolution.Use(System, isFallback = false), effectiveRecognizer(System, mapOf(System to Ready, Parakeet to Ready)))
        assertEquals(RecognizerResolution.Use(Parakeet, isFallback = false), effectiveRecognizer(Parakeet, mapOf(System to Ready, Parakeet to Ready)))
    }

    @Test
    fun parakeetCoversASystemThatCannotRun() {
        for (system in listOf(api32, NeedsLanguagePack)) {
            assertEquals(
                RecognizerResolution.Use(Parakeet, isFallback = true),
                effectiveRecognizer(System, mapOf(System to system, Parakeet to Ready)),
            )
        }
    }

    @Test
    fun theSystemCoversParakeetWithoutItsModel() {
        assertEquals(
            RecognizerResolution.Use(System, isFallback = true),
            effectiveRecognizer(Parakeet, mapOf(System to Ready, Parakeet to NeedsModel)),
        )
    }

    @Test
    fun noSystemAndNoModelMeansNoRecognizer() {
        // API < 33 (or no language pack) and no Parakeet model.
        for (system in listOf(api32, NeedsLanguagePack)) {
            for (choice in RecognizerChoice.entries) {
                val availability = mapOf(System to system, Parakeet to NeedsModel)
                assertEquals(RecognizerResolution.NoRecognizer(availability), effectiveRecognizer(choice, availability))
            }
        }
    }

    @Test
    fun aMissingRecognizerIsUnsupported() {
        val resolution = effectiveRecognizer(System, mapOf(Parakeet to NeedsModel))
        assertIs<RecognizerResolution.NoRecognizer>(resolution)
        assertIs<Unsupported>(resolution.availability[System])
        assertEquals(NeedsModel, resolution.availability[Parakeet])
    }

    @Test
    fun selectRecognizerSaysThereIsNoneWithoutFailing(): Unit = runBlocking {
        val system = FakeRecognizer(System) { api32 }
        val parakeet = FakeRecognizer(Parakeet) { NeedsModel }
        val selection = selectRecognizer(System, ES, listOf(system, parakeet))
        assertNull(selection.recognizer)
        assertEquals(RecognizerResolution.NoRecognizer(mapOf(System to api32, Parakeet to NeedsModel)), selection.resolution)
        assertEquals(listOf(ES), system.asked)
        assertEquals(listOf(ES), parakeet.asked)
    }

    @Test
    fun aRecognizerWhoseQuestionThrowsIsUnsupported(): Unit = runBlocking {
        val system = FakeRecognizer(System) { error("service died") }
        val parakeet = FakeRecognizer(Parakeet) { Ready }
        val selection = selectRecognizer(System, ES, listOf(system, parakeet))
        assertSame(parakeet, selection.recognizer)
        assertEquals(RecognizerResolution.Use(Parakeet, isFallback = true), selection.resolution)

        val none = selectRecognizer(System, ES, listOf(system))
        assertNull(none.recognizer)
        val availability = (none.resolution as RecognizerResolution.NoRecognizer).availability
        assertIs<Unsupported>(availability[System])
        assertIs<Unsupported>(availability[Parakeet])
    }

    @Test
    fun aSystemBelowApi33AndNoModelMeansNoRecognizer(): Unit = runBlocking {
        // The same with the real stand-in the app uses below API 33.
        val system = UnavailableSpeechToText(System, api32)
        val parakeet = FakeRecognizer(Parakeet) { NeedsModel }
        for (choice in RecognizerChoice.entries) {
            val selection = selectRecognizer(choice, ES, listOf(system, parakeet))
            assertNull(selection.recognizer)
            assertEquals(RecognizerResolution.NoRecognizer(mapOf(System to api32, Parakeet to NeedsModel)), selection.resolution)
        }
        val failure = runCatching { system.prepare(ES) }.exceptionOrNull()
        assertIs<RecognizerUnavailableException>(failure)
        assertEquals(api32, failure.availability)
    }

    @Test
    fun anEmptyResultIsATranscriptionFailure() {
        assertEquals(RecognitionResult.Failed(RecognitionResult.EMPTY), RecognitionResult.of(""))
        assertEquals(RecognitionResult.Failed(RecognitionResult.EMPTY), RecognitionResult.of("  \n"))
        assertEquals(RecognitionResult.Failed(RecognitionResult.EMPTY), RecognitionResult.of(null))
        assertEquals(RecognitionResult.Transcribed("sí"), RecognitionResult.of(" sí "))
    }

    @Test
    fun transcribeWritesEverythingAndFinishes() {
        val stt = FakeRecognizer(System) { Ready }
        val request = RecognitionRequest(ES, contextualPhrases = listOf("sí", "no"))
        val samples = shortArrayOf(1, 2, 3)
        stt.transcribe(request, samples, object : RecognitionCallback {
            override fun onResult(result: RecognitionResult) = Unit
        })
        val session = stt.sessions.single()
        assertEquals(request, session.request)
        assertEquals(listOf<Short>(1, 2, 3), session.written().toList())
        assertEquals(true, session.finished)
    }

    private companion object {
        val ES: Locale = Locale.forLanguageTag("es-ES")
    }
}
