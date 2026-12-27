// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.CallException
import ai.koecode.connection.SessionEvent
import ai.koecode.connection.log
import ai.koecode.koewire.Frame
import ai.koecode.koewire.VoiceHandoffHandoff
import ai.koecode.state.EngineStore
import ai.koecode.voice.time.TimerScheduler
import java.util.concurrent.Executor
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.mapNotNull
import kotlinx.coroutines.flow.merge
import kotlinx.coroutines.launch
import ai.koecode.koewire.VoiceHandoff as HandoffFrame

/**
 * The engines the voice handoff talks to: every connected one (an engine relays `voice.handoff`). [of] in
 * the app; a fake in the tests.
 */
interface HandoffLink {
    /** Sends [frame] to every connected engine, in the background; false when none is connected. */
    fun send(frame: HandoffFrame): Boolean

    /** Every `voice.handoff` an engine sends. */
    val received: Flow<HandoffFrame>

    companion object {
        /** No engine: nothing is sent, nothing arrives (voice proceeds at once). */
        val NONE: HandoffLink = object : HandoffLink {
            override fun send(frame: HandoffFrame) = false
            override val received: Flow<HandoffFrame> = emptyFlow()
        }

        /**
         * The one place the handoff touches the connections: [ai.koecode.connection.ProtocolSession.send] to the
         * open session of each of [stores], on [scope], and the `voice.handoff` stream frames of
         * [EngineStore.events].
         */
        @OptIn(ExperimentalCoroutinesApi::class)
        fun of(stores: StateFlow<List<EngineStore>>, scope: CoroutineScope, logger: VoiceLogger): HandoffLink = object : HandoffLink {
            override fun send(frame: HandoffFrame): Boolean {
                val sessions = stores.value.mapNotNull { store -> store.link.session.value?.let { store.engineId to it } }
                for ((engineId, session) in sessions) {
                    scope.launch {
                        try {
                            session.send(Frame(frame))
                        } catch (e: CallException) {
                            logger.log("voice_handoff_not_sent", "engine_id" to engineId, "error" to e.message)
                        }
                    }
                }
                return sessions.isNotEmpty()
            }

            override val received: Flow<HandoffFrame> = stores
                .flatMapLatest { list -> list.map { it.events }.merge() }
                .mapNotNull { event -> (event as? SessionEvent.Stream)?.frame?.message as? HandoffFrame }
        }
    }
}

/**
 * Only one device holds voice (the iPhone's handoff, `VoiceServicesAdapter.activateVoiceWithHandoff` and
 * `HostVoiceHandoff`; `voice.handoff` in KoeWire):
 *
 * - **Turning voice on** ([claim]) asks the other devices for it: `request` to every connected engine, and
 *   voice starts when one answers `response` or after [WAIT_MS], whatever comes first. With no engine
 *   connected it starts at once. A second [claim] while waiting is ignored.
 * - **Another device's `request`** stops voice here ([stopVoice], or the claim waiting is dropped) and is
 *   answered `response`, also when voice was off: the other device then goes on without waiting.
 * - **Another device's `active: true`** (the safety net, sent when it turned voice on) stops voice here.
 * - **Voice turned on here** ([announceActive]) sends that safety net to the others.
 *
 * With the handoff switched off ([enabled], Settings › Conversation) none of this happens: voice turns on at once
 * without asking, announces nothing, and what other devices send is ignored.
 *
 * Runs on the voice thread: [start] posts what arrives to [voice], and [timers] fire there.
 */
class VoiceHandoff(
    private val link: HandoffLink,
    private val timers: TimerScheduler,
    private val voice: Executor,
    private val logger: VoiceLogger = VoiceLogger.NONE,
    /** Turns voice off here: another device takes it. */
    private val stopVoice: () -> Unit,
    /** A claim started or stopped waiting ([isWaiting]). */
    private val onWaitingChanged: () -> Unit = {},
    /** The user's «Voice handoff between devices», read at each use. */
    private val enabled: () -> Boolean = { true },
) {
    /** What runs once the other devices let go; null when no claim waits. */
    private var waiting: (() -> Unit)? = null

    /** A claim waits for the other devices. */
    val isWaiting: Boolean get() = waiting != null

    /** Hears the engines' handoff frames, on [scope], from now on. */
    fun start(scope: CoroutineScope) {
        scope.launch { link.received.collect { frame -> voice.execute { onReceived(frame) } } }
    }

    /** Asks the other devices for voice and runs [proceed] when they let go, or after [WAIT_MS]. */
    fun claim(proceed: () -> Unit) {
        if (waiting != null) return
        if (!enabled()) {
            logger.log("voice_handoff_off")
            proceed()
            return
        }
        if (!link.send(HandoffFrame(handoff = VoiceHandoffHandoff.Request))) {
            logger.log("voice_handoff_skipped")
            proceed()
            return
        }
        logger.log("voice_handoff_requested")
        waiting = proceed
        onWaitingChanged()
        timers.schedule(TIMER_KEY, WAIT_MS) {
            logger.log("voice_handoff_timeout")
            goOn()
        }
    }

    /** The user turned voice off while a claim waited: it is dropped. False when none waited. */
    fun cancel(): Boolean {
        release() ?: return false
        onWaitingChanged()
        return true
    }

    /** Voice went on here: the other devices turn theirs off (the safety net of the handoff). */
    fun announceActive() {
        if (!enabled()) return
        link.send(HandoffFrame(active = true))
    }

    /** A `voice.handoff` from another device. */
    fun onReceived(frame: HandoffFrame) {
        logger.log("voice_handoff_received", "handoff" to frame.handoff?.rawValue, "active" to frame.active, "enabled" to enabled())
        if (!enabled()) return
        when (frame.handoff) {
            VoiceHandoffHandoff.Request -> {
                stopHere()
                link.send(HandoffFrame(handoff = VoiceHandoffHandoff.Response))
            }
            VoiceHandoffHandoff.Response -> goOn()
            // Only `true` is acted upon; with a `handoff` the safety net is not read, as on the iPhone.
            null -> if (frame.active == true) stopHere()
            is VoiceHandoffHandoff.Unknown -> Unit
        }
    }

    /** Another device takes voice: a claim waiting is dropped (the iPhone's `stopVoiceMode`), or voice stops. */
    private fun stopHere() {
        if (!cancel()) stopVoice()
    }

    /**
     * The claim waiting goes on. Its end is told once voice is on: told before, voice would look off in between, and
     * its foreground service would be let go and asked for again.
     */
    private fun goOn() {
        val proceed = release() ?: return
        proceed()
        onWaitingChanged()
    }

    /** Ends the claim waiting and returns what it was to run. */
    private fun release(): (() -> Unit)? {
        val proceed = waiting ?: return null
        waiting = null
        timers.cancel(TIMER_KEY)
        return proceed
    }

    companion object {
        /** How long a claim waits for a `response`, as on the iPhone. */
        const val WAIT_MS = 1_500L

        const val TIMER_KEY = "voiceMode.handoff"
    }
}
