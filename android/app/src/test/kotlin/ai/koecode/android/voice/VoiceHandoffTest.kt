// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.koewire.VoiceHandoff as HandoffFrame
import ai.koecode.android.voice.FakeHandoffLink.Companion.ACTIVE
import ai.koecode.android.voice.FakeHandoffLink.Companion.REQUEST
import ai.koecode.android.voice.FakeHandoffLink.Companion.RESPONSE
import ai.koecode.koewire.VoiceHandoffHandoff
import ai.koecode.voice.ManualExecutor
import ai.koecode.voice.time.FakeClock
import ai.koecode.voice.time.FakeTimerScheduler
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableSharedFlow
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The engines as the handoff sees them: what it sent, and what the test makes another device send. */
class FakeHandoffLink(var connected: Boolean = true) : HandoffLink {
    val sent = mutableListOf<HandoffFrame>()

    override fun send(frame: HandoffFrame): Boolean {
        if (!connected) return false
        sent += frame
        return true
    }

    override val received = MutableSharedFlow<HandoffFrame>(extraBufferCapacity = 16)

    /** Another device sends [frame]. */
    fun receive(frame: HandoffFrame) = check(received.tryEmit(frame))

    companion object {
        val REQUEST = HandoffFrame(handoff = VoiceHandoffHandoff.Request)
        val RESPONSE = HandoffFrame(handoff = VoiceHandoffHandoff.Response)
        val ACTIVE = HandoffFrame(active = true)
    }
}

/**
 * Only one device holds voice: another device's `request` stops voice here and is answered
 * `response`, its `active: true` turns voice off, and turning voice on here waits up to 1.5 s for the
 * others to let go, less when one answers first. The test thread is the voice thread; time is fake.
 */
class VoiceHandoffTest {
    private val timers = FakeTimerScheduler(FakeClock(1_000))
    private val voice = ManualExecutor()
    private val link = FakeHandoffLink()
    private var stops = 0
    private var waitingChanges = 0
    private val handoff = VoiceHandoff(link, timers, voice, stopVoice = { stops++ }, onWaitingChanged = { waitingChanges++ })
    private var proceeded = 0
    private val scope = CoroutineScope(Dispatchers.Unconfined)

    @After
    fun tearDown() = scope.cancel()

    private fun claim() = handoff.claim { proceeded++ }

    // --- The handoff switched off -------------------------------------------------------------------------

    @Test
    fun `switched off, voice turns on at once, announces nothing and ignores the other devices`() {
        var enabled = false
        val off = VoiceHandoff(link, timers, voice, stopVoice = { stops++ }, enabled = { enabled })
        off.claim { proceeded++ }
        assertEquals(1, proceeded)
        assertFalse(off.isWaiting)
        off.announceActive()
        off.onReceived(REQUEST)
        off.onReceived(ACTIVE)
        assertEquals(0, stops)
        assertEquals(emptyList<HandoffFrame>(), link.sent)

        // Read at each use: switched on again, another device's request stops voice here.
        enabled = true
        off.onReceived(REQUEST)
        assertEquals(1, stops)
    }

    // --- Another device wants voice -------------------------------------------------------------------

    @Test
    fun `a request stops voice here and is answered response`() {
        handoff.onReceived(REQUEST)
        assertEquals(1, stops)
        assertEquals(listOf(RESPONSE), link.sent)
    }

    @Test
    fun `active true turns voice off, and nothing else does`() {
        handoff.onReceived(ACTIVE)
        assertEquals(1, stops)

        handoff.onReceived(HandoffFrame(active = false))
        handoff.onReceived(HandoffFrame())
        handoff.onReceived(HandoffFrame(handoff = VoiceHandoffHandoff.of("decline"), active = true))
        handoff.onReceived(RESPONSE) // nobody waits for it
        assertEquals(1, stops)
        assertEquals(emptyList<HandoffFrame>(), link.sent)
    }

    @Test
    fun `what the engines send reaches the voice thread`() {
        handoff.start(scope)
        link.receive(REQUEST)
        assertEquals(0, stops) // posted, not run on the engines' thread
        voice.drain()
        assertEquals(1, stops)
        assertEquals(listOf(RESPONSE), link.sent)
    }

    // --- Turning voice on here ------------------------------------------------------------------------

    @Test
    fun `turning voice on waits 1,5 s for the other devices`() {
        claim()
        assertEquals(listOf(REQUEST), link.sent)
        assertTrue(handoff.isWaiting)
        assertEquals(1, waitingChanges)

        timers.advanceBy(VoiceHandoff.WAIT_MS - 1)
        assertEquals(0, proceeded)
        timers.advanceBy(1)
        assertEquals(1, proceeded)
        assertFalse(handoff.isWaiting)
        assertEquals(2, waitingChanges)
        assertEquals(emptySet<String>(), timers.pendingKeys)
    }

    @Test
    fun `a response that comes first starts voice at once, and only once`() {
        claim()
        timers.advanceBy(300)
        handoff.onReceived(RESPONSE)
        assertEquals(1, proceeded)
        assertFalse(handoff.isWaiting)

        timers.advanceBy(VoiceHandoff.WAIT_MS)
        handoff.onReceived(RESPONSE)
        assertEquals(1, proceeded)
    }

    @Test
    fun `with no engine connected voice starts at once`() {
        link.connected = false
        claim()
        assertEquals(1, proceeded)
        assertFalse(handoff.isWaiting)
        assertEquals(emptySet<String>(), timers.pendingKeys)
    }

    @Test
    fun `asking again while waiting asks nothing more`() {
        claim()
        claim()
        timers.advanceBy(VoiceHandoff.WAIT_MS)
        assertEquals(listOf(REQUEST), link.sent)
        assertEquals(1, proceeded)
    }

    @Test
    fun `turned off while waiting, voice never starts`() {
        claim()
        assertTrue(handoff.cancel())
        timers.advanceBy(VoiceHandoff.WAIT_MS)
        handoff.onReceived(RESPONSE)
        assertEquals(0, proceeded)
        assertFalse(handoff.cancel())
    }

    @Test
    fun `another device that asks while this one waits wins, and is answered`() {
        claim()
        handoff.onReceived(REQUEST)
        // The claim is dropped (as the iPhone's stopVoiceMode while it waits); voice was not on to stop.
        assertEquals(0, stops)
        assertFalse(handoff.isWaiting)
        assertEquals(listOf(REQUEST, RESPONSE), link.sent)
        timers.advanceBy(VoiceHandoff.WAIT_MS)
        assertEquals(0, proceeded)
    }

    @Test
    fun `voice on here tells the others to turn theirs off`() {
        handoff.announceActive()
        assertEquals(listOf(ACTIVE), link.sent)
    }
}
