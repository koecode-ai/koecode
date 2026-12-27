// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.recognition

import ai.koecode.voice.FakeRecognizer
import java.util.Locale
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking

class SharedSpeechToTextTest {
    private val inner = FakeRecognizer(RecognizerChoice.Parakeet) { RecognizerAvailability.Ready }
    private val shared = SharedSpeechToText(inner)

    @Test
    fun leavingTheVoiceTestDoesNotFreeTheRecognizerVoiceModeUses(): Unit = runBlocking {
        shared.prepare(ES) // voice mode
        shared.prepare(ES) // the voice test
        shared.release() // the test ends
        assertEquals(0, inner.releases)

        shared.release() // voice mode ends
        assertEquals(1, inner.releases)
    }

    @Test
    fun aLateReleaseOfVoiceModeDoesNotFreeWhatTheTestJustPrepared(): Unit = runBlocking {
        shared.prepare(ES) // voice mode
        shared.prepare(ES) // the voice test, before voice mode's release arrives
        shared.release() // voice mode's, late
        assertEquals(0, inner.releases)

        shared.release() // the test's
        assertEquals(1, inner.releases)
    }

    @Test
    fun aReleaseWhileAnotherPrepareLoadsDoesNotFreeIt(): Unit = runBlocking {
        shared.prepare(ES) // voice mode
        inner.prepareGate = CompletableDeferred()
        val loading = async(start = CoroutineStart.UNDISPATCHED) { shared.prepare(ES) } // the test, loading
        shared.release() // voice mode's
        assertEquals(0, inner.releases)

        inner.prepareGate?.complete(Unit)
        loading.await()
        assertEquals(0, inner.releases)
        shared.release()
        assertEquals(1, inner.releases)
    }

    @Test
    fun aPrepareThatFailsTakesNoLoanAndFreesWhatItLoadedWhenNobodyHoldsIt(): Unit = runBlocking {
        val failing = SharedSpeechToText(object : SpeechToText by inner {
            override suspend fun prepare(locale: Locale) = throw RecognizerUnavailableException(RecognizerAvailability.NeedsModel)
        })
        assertFailsWith<RecognizerUnavailableException> { failing.prepare(ES) }
        assertEquals(1, inner.releases)

        // Nothing is lent: a release has nothing to give back.
        failing.release()
        assertEquals(1, inner.releases)
    }

    @Test
    fun aCancelledPrepareLeavesTheOtherLoansAlone(): Unit = runBlocking {
        shared.prepare(ES)
        inner.prepareGate = CompletableDeferred()
        val loading = async(start = CoroutineStart.UNDISPATCHED) { shared.prepare(ES) }
        loading.cancel()
        assertFailsWith<kotlinx.coroutines.CancellationException> { loading.await() }
        assertEquals(0, inner.releases)

        shared.release()
        assertEquals(1, inner.releases)
    }

    @Test
    fun anExtraReleaseDoesNothing() {
        shared.release()
        assertEquals(0, inner.releases)
    }

    private companion object {
        val ES: Locale = Locale.forLanguageTag("es-ES")
    }
}
