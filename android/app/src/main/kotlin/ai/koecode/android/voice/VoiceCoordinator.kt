// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.voice.session.VoiceSessionReader
import ai.koecode.connection.log
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.Text
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.isKoe
import ai.koecode.state.chat.ChatEntry
import ai.koecode.voice.adapter.VoiceAudioAdapter
import ai.koecode.voice.adapter.VoiceAudioListener
import ai.koecode.voice.adapter.VoiceAudioServices
import ai.koecode.voice.adapter.VoiceAudioSettings
import ai.koecode.voice.adapter.VoiceAudioThreads
import ai.koecode.voice.fsm.VoiceController
import ai.koecode.voice.fsm.VoiceEffect
import ai.koecode.voice.fsm.VoiceEffectHandler
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.fsm.VoiceSessionSnapshot
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.recognition.RecognizerSelection
import ai.koecode.voice.route.AudioRouteController
import ai.koecode.voice.time.MonotonicClock
import ai.koecode.voice.time.TimerScheduler
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * Voice mode in the app (the session half of Swift's `VoiceServicesAdapter`, and what
 * `VoiceServicesContainer` wired): one [VoiceController] per session voice has followed, the session it
 * follows now, and the [VoiceAudioAdapter] that runs the audio of that one.
 *
 * - **One machine per session**, each fed the events of its session ([VoiceSessionReader]) whether it is
 *   the active one or not; only the active one's effects run ([VoiceAudioAdapter.activeController]), as on
 *   the iPhone. The phrase of a session left halfway still reaches its own session (the adapter forwards
 *   its `SendToAgent`).
 * - **The active session** is the chat on screen ([follow]: the chat screen tells it); with the app in the
 *   background or another screen shown, the last one stays. Moving to another session with voice on
 *   carries voice over, as Swift's `handleSessionChanged`: the old machine is suspended (its effects still
 *   run, so its speech and VAD stop), and the new one is resumed or, never started, activated.
 * - **A session that closes** (its agent stopped, or it is gone) loses its machine; if voice follows it, voice
 *   ends in every session it was carried to ([remove]).
 * - **One device holds voice** ([VoiceHandoff]): turning voice on asks the other devices for it first (up to
 *   1.5 s), and another device that turns its own on stops it here.
 * - **Its chat stays live** while voice is on ([VoiceAgent.keepWatched]): with the screen locked no chat is
 *   on screen, and without `chat.watch` no reply would arrive.
 * - **The foreground service** ([VoiceServiceStarter]) is started when voice goes on (the wave button, so with
 *   the app in front: Android starts no mic service from the background); it stops itself once
 *   [VoiceUiState.running] is false, so «Terminar» from the bar, the notification or another device ends it.
 * - **[ui]** publishes what the bar, the notification and the settings show; the actions ([activate],
 *   [deactivate], [toggleMicMute]…, [VoiceModeControls]) can be called from any thread. The chat sends the answer of
 *   a card tapped with voice on, and its machine only moves on ([permissionTapped], [questionTapped]).
 *
 * **Threads.** Everything runs on the voice thread ([VoiceAudioThreads.voice]): the machines, the adapter,
 * the timers and every state of [client] ([start] collects it there). Calls to the engines run on [scope].
 *
 * @param settings the voice settings, read at each use (a change applies from the next utterance).
 * @param koeSettings the same, with the voice Koe's session speaks with (Settings › Conversation).
 * @param behaviour the behaviours the user can switch off, read at each use ([VoiceBehaviour]).
 */
class VoiceCoordinator(
    private val client: StateFlow<ClientState>,
    private val agent: VoiceAgent,
    services: VoiceAudioServices,
    private val threads: VoiceAudioThreads,
    private val clock: MonotonicClock,
    private val timers: TimerScheduler,
    settings: () -> VoiceAudioSettings,
    phrases: SpokenPhrases,
    /** A text of the engine in the voice's language ([VoicePhrases.engineText]). */
    private val engineText: (Text) -> String,
    private val scope: CoroutineScope,
    private val logger: VoiceLogger = VoiceLogger.NONE,
    /** The engines the voice handoff talks to ([HandoffLink.of] in the app). */
    handoffLink: HandoffLink = HandoffLink.NONE,
    /** The foreground service that keeps the mic while voice is on ([VoiceService] in the app). */
    private val service: VoiceServiceStarter = VoiceServiceStarter.NONE,
    koeSettings: () -> VoiceAudioSettings = settings,
    private val behaviour: () -> VoiceBehaviour = { VoiceBehaviour() },
) : VoiceModeControls {
    private class Followed(val controller: VoiceController, val reader: VoiceSessionReader)

    private val _ui = MutableStateFlow(VoiceUiState())

    /** What voice mode shows. */
    val ui: StateFlow<VoiceUiState> = _ui.asStateFlow()

    // State of the voice thread.

    private val followed = LinkedHashMap<SessionRef, Followed>()

    // Volatile: the settings of the active session ([activeSettings]) may be read off the voice thread.
    @Volatile private var activeRef: SessionRef? = null

    @Volatile private var latest: ClientState = client.value
    private var micMuted = false
    private var speakerMuted = false

    /**
     * The last reply of each session voice already took, by the engine's item id: the one its machine took
     * while voice followed it ([deliver]), the one read on return ([autoReadDue]), or the last one there when
     * the user left it. The one mark both readings consult.
     */
    private val heard = HashMap<SessionRef, String>()

    /** The sessions whose chats stay live for voice: the active one while voice is on. */
    private val kept = MutableStateFlow<Set<SessionRef>>(emptySet())

    /** The route machine of the capture (one for the app: there is one mic). */
    val routeController: AudioRouteController = AudioRouteController(timers) { from, to, event ->
        logger.log("route_transition", "from" to from.toString(), "to" to to?.toString(), "event" to event.shortName)
    }

    private val agentEffects = AgentEffectsImpl(
        agent = agent,
        state = { latest },
        refOf = ::refOf,
        phrases = phrases,
        language = { settings().locale.toLanguageTag() },
        speak = { text -> adapter.speak(text) },
        report = ::report,
        scope = scope,
        voice = threads.voice,
        logger = logger,
    )

    /** Runs the audio of the active machine and the route machine. */
    val adapter: VoiceAudioAdapter = VoiceAudioAdapter(
        routeController = routeController,
        services = services,
        threads = threads,
        clock = clock,
        timers = timers,
        agent = agentEffects,
        settings = { if (activeIsKoe()) koeSettings() else settings() },
        session = { snapshot(activeRef) },
        describe = phrases::describe,
        listener = AudioEvents(),
    )

    private val handler = Handler()

    /** Only one device holds voice: asked before turning it on, stopped when another takes it. */
    private val handoff = VoiceHandoff(
        handoffLink,
        timers,
        threads.voice,
        logger,
        stopVoice = ::stopAll,
        onWaitingChanged = ::publish,
        enabled = { behaviour().handoff },
    )

    /**
     * Starts following [client] and the chat [onScreen] on [voiceScope] (a scope on the voice thread), and
     * keeping the voice session's chat live on [scope].
     */
    fun start(voiceScope: CoroutineScope, onScreen: Flow<SessionRef?>) {
        voiceScope.launch { client.collect(::onState) }
        voiceScope.launch { onScreen.collect { ref -> if (ref != null) follow(ref) } }
        scope.launch { kept.collect { agent.keepWatched(it) } }
        handoff.start(scope)
    }

    // --- Actions (any thread) ------------------------------------------------------------------------

    /**
     * Turns voice on for [ref] (the wave button), following that session, once the other devices let go of it
     * ([VoiceHandoff.claim]).
     */
    override fun activate(ref: SessionRef) = post {
        follow(ref)
        val controller = active ?: return@post
        _ui.update { it.copy(error = null) }
        if (controller.state.value.isActive) return@post
        handoff.claim {
            // Still the session voice was asked for, and still off.
            if (controller === active && !controller.state.value.isActive) controller.send(VoiceEvent.UserActivatedVoice)
        }
    }

    /** Turns voice off («Terminar»), in every session it was carried to; while it waits for the other devices, it stays off. */
    override fun deactivate() = post {
        if (!handoff.cancel()) stopAll()
    }

    /**
     * The agent of [ref] turned voice mode off (the engine's `voice.end`): the closing tone, then off as
     * [deactivate]. False, and nothing changes, when voice is not on in that session (off, or carried to another).
     */
    suspend fun endByAgent(ref: SessionRef): Boolean {
        val ended = CompletableDeferred<Boolean>()
        post {
            val on = speaksTo(ref)
            if (on) {
                logger.log("voice_ended_by_agent", "session_id" to ref.sessionId)
                // Still there when the tone ends: the user may have turned it off or left the session meanwhile.
                adapter.playListeningClosedTone { if (speaksTo(ref)) stopAll() }
            }
            ended.complete(on)
        }
        return ended.await()
    }

    /** Mutes or unmutes the mic (global, as on the iPhone): the machine reads the new value. */
    override fun toggleMicMute() = post {
        micMuted = !micMuted
        active?.toggleMute()
        publish()
    }

    /** Mutes or unmutes the speaker (global): nothing is read aloud while muted. */
    override fun toggleSpeakerMute() = post {
        speakerMuted = !speakerMuted
        active?.send(VoiceEvent.UserToggledSpeakerMute(speakerMuted))
        publish()
    }

    /** Skips the reply being read (only the user cuts a reply). */
    override fun skip() = post { active?.skipTTS() }

    /** Cancels what the agent is doing, or the permission being asked. */
    override fun cancel() = post { active?.cancel() }

    /**
     * The answer to [ref]'s prompt [requestId] was tapped on its card (it already went): with voice on there and its
     * machine still holding that prompt, it stops reading or listening for the answer and moves on, sending
     * nothing. If the engine did not take it ([taken]), the prompt is asked again.
     */
    override fun permissionTapped(ref: SessionRef, requestId: String, granted: Boolean, taken: Deferred<Boolean>) = post {
        agentEffects.permissionAnsweredByTouch(ref, requestId)
        holdingPrompt(ref)?.send(VoiceEvent.PermissionAnswerSent(granted, requestId))
        askIfNotTaken(ref, requestId, part = null, taken)
    }

    /**
     * An option of [ref]'s question card [requestId] was tapped, part [questionIndex] (the answer already went): with
     * voice holding that question, the next part is read or, the last one, the machine moves on, as when spoken. If
     * the engine did not take it ([taken]), that part is asked again.
     */
    override fun questionTapped(ref: SessionRef, requestId: String, questionIndex: Long, taken: Deferred<Boolean>) = post {
        active?.takeIf { ref == activeRef && it.context.value.isWaitingPermission }?.let {
            agentEffects.questionAnsweredByTouch(it, requestId, questionIndex)
            askIfNotTaken(ref, requestId, part = questionIndex, taken)
        }
    }

    /** Once the engine says whether it took an answer tapped: one it did not take is as one that never was given. */
    private fun askIfNotTaken(ref: SessionRef, requestId: String, part: Long?, taken: Deferred<Boolean>) {
        scope.launch {
            if (!taken.await()) post { agentEffects.answerNotTaken(ref, followed[ref]?.controller, requestId, part) }
        }
    }

    /** The error was seen. */
    override fun dismissError() = _ui.update { it.copy(error = null) }

    // --- Voice thread --------------------------------------------------------------------------------

    private val active: VoiceController? get() = activeRef?.let { followed[it]?.controller }

    /** [ref]'s machine when it is the active one and holds a permission or question it reads or listens for. */
    private fun holdingPrompt(ref: SessionRef): VoiceController? = active?.takeIf {
        ref == activeRef && it.context.value.isWaitingPermission &&
            (it.state.value == VoiceState.AwaitingPermission || it.state.value == VoiceState.Speaking)
    }

    /** Voice is on, in error too: only [VoiceState.Inactive] is off for the session it follows. */
    private val VoiceState.isOn: Boolean get() = this != VoiceState.Inactive

    private val VoiceController.isOn: Boolean get() = state.value.isOn

    /** Voice off in every session it was carried to (the user, or another device that takes it). */
    private fun stopAll() {
        for (each in followed.values) {
            if (each.controller.isOn) each.controller.send(VoiceEvent.UserDeactivatedVoice)
        }
    }

    /**
     * Voice follows [ref] from now on (Swift's `handleSessionChanged`): voice on in the session left is
     * carried over to [ref].
     */
    private fun follow(ref: SessionRef) {
        if (ref == activeRef) return
        // Voice asked for in the session left is not carried: it was not on yet (Swift drops it too).
        handoff.cancel()
        // Everything before leaving a session counts as heard: the user was there.
        activeRef?.let { left -> lastReply(left)?.let { heard[left] = it.id } }
        val old = active
        val wasVoiceActive = old?.isOn
            ?: followed.values.any { it.controller.isOn }
        // Suspended while still the active one, so its effects stop its speech and pause the VAD.
        if (old?.isOn == true) old.send(VoiceEvent.SessionSuspended)

        activeRef = ref
        val next = followed.getOrPut(ref) { newFollowed(ref) }.controller
        agentEffects.followQuestion(next)
        adapter.activeController = next
        logger.log("voice_session_followed", "session_id" to ref.sessionId, "carried" to wasVoiceActive)
        when {
            wasVoiceActive && !next.isOn -> next.send(VoiceEvent.UserActivatedVoice)
            wasVoiceActive -> next.send(VoiceEvent.SessionResumed)
            // Voice went off while this one was suspended: off here too.
            next.isOn -> next.send(VoiceEvent.UserDeactivatedVoice)
        }
        publish()
        autoRead(ref)
    }

    /**
     * Back in a session with voice on, its last reply not heard yet is read once, after [AUTO_READ_DELAY_MS]
     * (Swift's `maybeAutoReadLastAssistantMessage`, on by default there): a suspended machine holds no reply,
     * so this is the only reading of what came meanwhile. Not over the user dictating, nor with the speaker
     * muted; a newer reply that came during the wait is read instead, unless the machine took it ([heard]).
     * Not at all with «Read last message on return» switched off ([VoiceBehaviour.readOnEnter]).
     */
    private fun autoRead(ref: SessionRef) {
        timers.cancel(AUTO_READ_KEY)
        if (!behaviour().readOnEnter || !voiceOn(ref) || speakerMuted) return
        val last = lastReply(ref) ?: return
        if (isHeard(ref, last.id)) return
        timers.schedule(AUTO_READ_KEY, AUTO_READ_DELAY_MS) { autoReadDue(ref) }
    }

    private fun autoReadDue(ref: SessionRef) {
        if (ref != activeRef || !behaviour().readOnEnter || !voiceOn(ref) || speakerMuted) return
        when (active?.state?.value) {
            VoiceState.Capturing, VoiceState.Transcribing -> return
            // Voice was carried here and its services still load: once they are ready.
            VoiceState.Initializing -> {
                timers.schedule(AUTO_READ_KEY, AUTO_READ_DELAY_MS) { autoReadDue(ref) }
                return
            }
            else -> Unit
        }
        val reply = lastReply(ref) ?: return
        // Its machine took it meanwhile: it is read, or held to be read, already.
        if (isHeard(ref, reply.id)) return
        heard[ref] = reply.id
        logger.log("voice_auto_read", "session_id" to ref.sessionId, "item_id" to reply.id)
        adapter.speakReply(reply.text)
    }

    private fun isHeard(ref: SessionRef, itemId: String): Boolean = heard[ref] == itemId

    /**
     * One event of [ref]'s session to its machine. A reply its machine takes while voice follows the session is
     * read, held or kept for the end of the turn by the machine, so it is marked heard and the auto-read does not
     * read it too.
     */
    private fun deliver(ref: SessionRef, controller: VoiceController, event: VoiceEvent) {
        val itemId = (event as? VoiceEvent.AgentResponseReceived)?.itemId
        if (itemId != null && isHeard(ref, itemId)) return
        val follows = speaksTo(ref)
        if (controller.send(event) && itemId != null && follows) heard[ref] = itemId
    }

    private fun voiceOn(ref: SessionRef): Boolean = followed[ref]?.controller?.isOn == true

    /** Voice is on and follows [ref]: what the user says goes to that session. */
    private fun speaksTo(ref: SessionRef): Boolean = ref == activeRef && voiceOn(ref)

    private fun lastReply(ref: SessionRef): ChatEntry.Assistant? =
        latest.chat(ref).entries.lastOrNull { it is ChatEntry.Assistant && it.text.isNotBlank() } as ChatEntry.Assistant?

    private fun newFollowed(ref: SessionRef): Followed {
        val controller = VoiceController(session = { snapshot(ref) }, handler = handler) { from, to, event ->
            logger.log(
                "voice_transition",
                "session_id" to ref.sessionId,
                "from" to from.toString(),
                "to" to to?.toString(),
                "event" to event.shortName,
            )
        }
        controller.isEnabled = true
        val reader = VoiceSessionReader(ref, engineText)
        // What the session already is is no event.
        reader.next(latest)
        return Followed(controller, reader)
    }

    /** A new state of the sessions: each machine hears what changed in its own. */
    private fun onState(state: ClientState) {
        val before = latest
        latest = state
        sessionDoneTone(before, state)
        agentEffects.forgetGone(state)
        for ((ref, each) in followed.entries.toList()) {
            val context = each.controller.context.value
            if (context.isWaitingPermission) {
                val current = snapshot(ref)
                if (!current.isWaitingPermission || current.pendingPermissionRequestId != context.pendingPermissionRequestId) {
                    each.controller.send(VoiceEvent.PermissionCleared)
                }
            }
            agentEffects.followQuestion(each.controller)
            for (event in each.reader.next(state)) deliver(ref, each.controller, event)
            if (isClosed(state, ref)) remove(ref)
        }
    }

    /**
     * Another session ended its turn while voice is on here: a short tone (the iPhone's background session
     * chime), unless switched off ([VoiceBehaviour.sessionDoneTone]) or the speaker is muted. The adapter keeps
     * it off the user's dictation and off speech.
     */
    private fun sessionDoneTone(before: ClientState, after: ClientState) {
        if (!behaviour().sessionDoneTone || speakerMuted || active?.isOn != true) return
        val finished = VoiceBehaviour.finishedTurns(before, after, activeRef)
        if (finished.isEmpty()) return
        logger.log("voice_session_done_tone", "sessions" to finished.size, "played" to adapter.playSessionDoneTone())
    }

    /** The session voice follows is Koe's: it speaks with Koe's voice. */
    private fun activeIsKoe(): Boolean {
        val ref = activeRef ?: return false
        return latest.engine(ref.engineId)?.state?.sessions?.get(ref.sessionId)?.isKoe == true
    }

    /** The session's agent stopped, or the session is gone: its chat is closed (as `ChatViewModel.closed`). */
    private fun isClosed(state: ClientState, ref: SessionRef): Boolean {
        val engine = state.engine(ref.engineId) ?: return true
        // Not loaded yet on this connection: unknown, not closed.
        if (!engine.state.sessionsCurrent) return false
        val session = engine.state.sessions[ref.sessionId] ?: return true
        return session.status == SessionStatus.Stopped
    }

    /**
     * Swift's `removeController`: voice on it ends, and it is forgotten. Closing the session voice follows
     * ends voice in every session it was carried to, since its machine stops the services they would resume
     * on. Closing another one leaves voice on in the session followed.
     */
    private fun remove(ref: SessionRef) {
        val controller = followed[ref]?.controller ?: return
        if (controller.isOn) {
            val othersOn = followed.any { (other, each) -> other != ref && each.controller.isOn }
            if (ref == activeRef) stopAll()
            else if (!othersOn) controller.send(VoiceEvent.UserDeactivatedVoice)
        }
        followed -= ref
        if (ref == activeRef) {
            activeRef = null
            adapter.activeController = null
        }
        logger.log("voice_session_closed", "session_id" to ref.sessionId)
        publish()
    }

    private fun refOf(controller: VoiceController): SessionRef? = followed.entries.firstOrNull { it.value.controller === controller }?.key

    private fun snapshot(ref: SessionRef?): VoiceSessionSnapshot =
        VoiceSessionReader.snapshot(latest, ref, micMuted, speakerMuted).copy(isAudioInterrupted = routeController.context.value.isInterrupted)

    /**
     * [ui] from the active machine; the voice session's chat kept live while voice is on; the service started
     * when voice goes on.
     */
    private fun publish() {
        val state = active?.state?.value ?: VoiceState.Inactive
        val dictating = state == VoiceState.Capturing || state == VoiceState.Transcribing
        val running = handoff.isWaiting || followed.values.any { it.controller.isOn }
        val wasRunning = _ui.value.running
        _ui.update {
            it.copy(
                session = activeRef,
                state = state,
                running = running,
                claiming = handoff.isWaiting,
                micMuted = micMuted,
                speakerMuted = speakerMuted,
                partial = it.partial.takeIf { dictating },
                level = if (state.isActive) it.level else 0f,
                hearingSilence = it.hearingSilence && state.isActive,
            )
        }
        kept.value = activeRef?.takeIf { state.isOn }?.let(::setOf).orEmpty()
        if (running && !wasRunning) {
            logger.log("voice_service_start")
            service.start()
        }
    }

    private fun report(error: VoiceError) {
        logger.log("voice_error", "error" to error.toString())
        _ui.update { it.copy(error = error) }
    }

    private fun post(block: () -> Unit) = threads.voice.execute(block)

    /** Every machine's handler: the adapter runs the effects, and [ui] follows the active one. */
    private inner class Handler : VoiceEffectHandler {
        override fun onTransition(controller: VoiceController, oldState: VoiceState, newState: VoiceState, event: VoiceEvent) {
            adapter.onTransition(controller, oldState, newState, event)
            // Voice went on here (not carried from another session): the other devices turn theirs off.
            if (!oldState.isOn && newState.isOn &&
                followed.values.none { it.controller !== controller && it.controller.isOn }
            ) {
                handoff.announceActive()
            }
            // Any machine: voice off in a suspended session also decides whether the service still runs.
            if (oldState != newState) publish()
        }

        override fun execute(controller: VoiceController, effect: VoiceEffect) = adapter.execute(controller, effect)
    }

    /** What the audio services say, for [ui] (voice thread). */
    private inner class AudioEvents : VoiceAudioListener {
        override fun onRecognizerSelected(selection: RecognizerSelection) = _ui.update { it.copy(recognizer = selection) }

        override fun onPartialTranscription(text: String) = _ui.update { it.copy(partial = text) }

        override fun onInputLevel(level: Float) = _ui.update { it.copy(level = level) }

        override fun onHearingSilenceChanged(silent: Boolean) = _ui.update { it.copy(hearingSilence = silent) }
    }

    private companion object {
        /** Swift's margin before the auto-read, so the session settles first. */
        const val AUTO_READ_DELAY_MS = 500L

        const val AUTO_READ_KEY = "voiceMode.autoRead"
    }
}
