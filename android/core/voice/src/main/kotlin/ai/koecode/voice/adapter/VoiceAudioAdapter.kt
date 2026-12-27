// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.adapter

import ai.koecode.voice.answer.SpokenAnswers
import ai.koecode.voice.spoken.SpokenText
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.audio.Utterance
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.audio.VadPreset
import ai.koecode.voice.fsm.VoiceController
import ai.koecode.voice.fsm.VoiceEffect
import ai.koecode.voice.fsm.VoiceEffectHandler
import ai.koecode.voice.fsm.VoiceEvent
import ai.koecode.voice.fsm.VoiceSessionSnapshot
import ai.koecode.voice.fsm.VoiceState
import ai.koecode.voice.recognition.RecognitionRequest
import ai.koecode.voice.recognition.RecognitionResult
import ai.koecode.voice.recognition.RecognizerResolution
import ai.koecode.voice.recognition.RecognizerSelection
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.recognition.selectAndPrepare
import ai.koecode.voice.route.AudioRouteController
import ai.koecode.voice.route.AudioRouteEffect
import ai.koecode.voice.route.AudioRouteEffectHandler
import ai.koecode.voice.route.AudioRouteEvent
import ai.koecode.voice.route.AudioRouteTimer
import ai.koecode.voice.route.AudioStartOrigin
import ai.koecode.voice.route.BluetoothSettleOutcome
import ai.koecode.text.MarkdownText
import ai.koecode.voice.speech.SpeechText
import ai.koecode.voice.speech.TtsQueue
import ai.koecode.voice.time.MonotonicClock
import ai.koecode.voice.time.TimerScheduler
import ai.koecode.voice.tone.Tone
import java.util.concurrent.Executor
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/** The audio services the adapter drives (built by the app's `VoiceAudioGraph`, fakes in the tests). */
class VoiceAudioServices(
    val routes: AudioRoutePlatform,
    /** Loads the VAD (Silero): on the work dispatcher, when voice starts; closed when voice stops. */
    val loadDetector: () -> SpeechDetector,
    /** The recognizers the user can choose from ([ai.koecode.voice.recognition.selectAndPrepare] picks one when voice starts). */
    val recognizers: List<SpeechToText>,
    /** The one TTS queue and the tones, gated by [gate]; voice mode speaks through a client of its queue. */
    val output: VoiceOutput,
    /** Makes the VAD deaf while our own audio sounds. The route service keeps its `onBluetooth` current. */
    val gate: PlaybackGate,
)

/** The threads of voice. */
class VoiceAudioThreads(
    /**
     * The voice thread (`koe-voice`): the controllers, the [TimerScheduler] and this adapter live on it,
     * and every callback is posted to it before it becomes an event. One thread, in order.
     */
    val voice: Executor,
    /** The capture thread: a single thread that runs the recorder loop, the VAD and the segmenter. */
    val capture: Executor,
    /** Loading and freeing models (VAD, recognizer). */
    val work: CoroutineDispatcher,
)

/**
 * The audio half of Swift's `VoiceServicesAdapter`, plus the route delegate of `SharedAudioCapture`: it
 * runs the audio effects of the [VoiceController]s (VAD, permission/normal tuning, transcription, speech,
 * tones, the processing pulses) and every effect of the [AudioRouteController] (capture, routes, timers),
 * and turns what the services report back into events of those machines. The agent and session effects
 * go to [agent].
 *
 * **Threads.** Everything here runs on [VoiceAudioThreads.voice], where the controllers live: the effects,
 * the timers, and every callback of the capture, the recognizers, the TTS and the outputs, which are
 * posted there first. A callback is never sent to a controller from inside one of its own transitions:
 * it is posted, as Swift's async callbacks were.
 *
 * Only the [activeController] (the session voice mode follows) drives the services; the effects of any
 * other controller are dropped, except its `SendToAgent` and `KeepDictation` (the phrase of a session left
 * halfway), which go to [agent].
 *
 * @param session the global mutes of the app (the same snapshot the controllers read).
 * @param describe the localized text of each failure, for the events that carry one.
 */
class VoiceAudioAdapter(
    private val routeController: AudioRouteController,
    private val services: VoiceAudioServices,
    private val threads: VoiceAudioThreads,
    private val clock: MonotonicClock,
    private val timers: TimerScheduler,
    private val agent: AgentEffects,
    private val settings: () -> VoiceAudioSettings,
    private val session: () -> VoiceSessionSnapshot,
    private val describe: (VoiceAudioFailure) -> String = { it.code },
    private val listener: VoiceAudioListener = object : VoiceAudioListener {},
) : VoiceEffectHandler, AudioRouteEffectHandler {
    private val routes = services.routes
    private val gate = services.gate
    private val scope = CoroutineScope(SupervisorJob() + threads.work)

    /** Voice mode's client of the one TTS queue: its stop drops only what voice mode queued. */
    val tts: TtsQueue.Client = services.output.tts.client(settings().speech, TtsEvents())

    init {
        routeController.handler = this
    }

    /** The voice machine of the session voice mode follows; only its effects drive the services. Voice thread. */
    var activeController: VoiceController? = null

    /** Makes this adapter the handler of [controller] (every session's machine is attached). */
    fun attach(controller: VoiceController) {
        controller.handler = this
    }

    /** A route event of the platform (`AudioDeviceCallback`, mode changes…), from any thread. */
    fun postRouteEvent(event: AudioRouteEvent) = post { routeController.send(event) }

    // State shared with the capture thread.

    /** The VoiceFSM wants the VAD to process audio (`ResumeVad` / `PauseVad`). */
    @Volatile
    var isVadListening: Boolean = false
        private set

    /** The permission tuning is on (`ConfigureVadForPermission`). */
    @Volatile
    var isPermissionMode: Boolean = false
        private set

    @Volatile
    private var detector: SpeechDetector? = null

    /** The recognizer picked and prepared when voice started. */
    @Volatile
    var recognizer: SpeechToText? = null
        private set

    private val discardPending = AtomicBoolean()
    private val utteranceIds = AtomicLong()

    private val capture = AudioCapture(
        routeController = routeController,
        routes = routes,
        captureThread = threads.capture,
        clock = clock,
        timers = timers,
        listener = listener,
        post = ::post,
        pipeline = { vad, isCurrent ->
            UtterancePipeline(
                detector = vad,
                gate = gate,
                clock = clock,
                listener = PipelineEvents(isCurrent),
                listening = { isVadListening },
                config = { vadConfig },
                recognition = ::recognitionTarget,
                ids = utteranceIds,
                takeDiscard = { discardPending.getAndSet(false) },
            )
        },
    )

    private val transcriptions = TranscriptionMatcher(timers, utteranceIds, describe, ::post, listener::onPartialTranscription)

    private val pulses = ProcessingPulses(
        clock = clock,
        timers = timers,
        canSound = { activeController?.isEnabled == true && !session().isSpeakerMuted },
        speaking = { tts.isBusy },
        pulse = { playTone(Tone.Processing) },
    )

    // State of the voice thread.

    private var initGeneration = 0
    private var initJob: Job? = null

    /** The TTS has sounded since it was last idle: its end is `TtsFinishedSpeaking`, not a failure. */
    private var ttsSpeaking = false

    /** Something of what was said since it was last idle did not sound whole: its end is `TtsCut`. */
    private var ttsCut = false

    /** The last message queued, and the last one of ours that a [stopTts] left behind: what they still tell is late. */
    private var lastTtsMessage = 0L
    private var stoppedTtsMessage = 0L

    /** The tuning the segmenter uses now: the permission preset, or the default one with the user's silence. */
    val vadConfig: VadConfig
        get() = if (isPermissionMode) VadPreset.Permission.config else VadConfig.normal(settings().userSilenceSec)

    // ============================================================
    // VoiceEffectHandler
    // ============================================================

    override fun onTransition(controller: VoiceController, oldState: VoiceState, newState: VoiceState, event: VoiceEvent) {
        if (controller !== activeController) return
        scheduleHeldResponsesFlush(controller)
    }

    override fun execute(controller: VoiceController, effect: VoiceEffect) {
        if (controller !== activeController) {
            when (effect) {
                is VoiceEffect.SendToAgent -> agent.sendToAgent(controller, effect.text)
                is VoiceEffect.KeepDictation -> agent.keepDictation(controller, effect.text)
                else -> Unit
            }
            return
        }
        when (effect) {
            VoiceEffect.InitializeServices -> initializeServices(controller)
            VoiceEffect.StopAllServices -> stopServices(unload = true)
            VoiceEffect.PauseAllServices -> stopServices(unload = false)

            VoiceEffect.StartVad -> startVad()
            VoiceEffect.PauseVad -> {
                // Even if listening resumes before the next frame, the old utterance is over.
                if (isVadListening || session().isMicMuted) discardPending.set(true)
                isVadListening = false
                if (session().isMicMuted) transcriptions.clear()
            }
            VoiceEffect.ResumeVad -> resumeVad()
            VoiceEffect.ConfigureVadForPermission -> isPermissionMode = true
            VoiceEffect.ConfigureVadNormal -> isPermissionMode = false

            is VoiceEffect.TranscribeAudio -> transcriptions.transcribe(controller, effect.audio, recognitionTarget())

            is VoiceEffect.SpeakResponse -> speakReply(effect.text)
            is VoiceEffect.SpeakPermissionPrompt -> speak(agent.permissionPrompt(controller, effect.tool, effect.allowAlways))
            VoiceEffect.SpeakUnsentNotice -> speak(SpokenText().messageNotSent(SpokenAnswers.languageCode(settings().locale.toLanguageTag())))
            VoiceEffect.SpeakCompactingMessage -> speak(agent.compactingMessage(controller))
            VoiceEffect.StopTts -> stopTts()

            VoiceEffect.PlayReadyTone -> playTone(Tone.Ready) { readyToneEnded(controller) }
            VoiceEffect.PlaySentTone -> playTone(Tone.Sent)
            VoiceEffect.PlayToolTone -> playTone(Tone.Tool)
            VoiceEffect.StartProcessingFeedback -> pulses.start()
            VoiceEffect.StopProcessingFeedback -> pulses.stop()
            VoiceEffect.MarkProcessingStarted -> pulses.noteSound()

            is VoiceEffect.SendToAgent -> agent.sendToAgent(controller, effect.text)
            is VoiceEffect.KeepDictation -> agent.keepDictation(controller, effect.text)
            is VoiceEffect.SendPermissionResponse -> agent.sendPermissionResponse(controller, effect.granted, effect.always, effect.requestId)
            is VoiceEffect.ProcessPermissionTranscription -> agent.processPermissionTranscription(controller, effect.text)
            VoiceEffect.CancelAgentOperation -> agent.cancelAgentOperation(controller)
            is VoiceEffect.ShowError -> agent.showError(controller, effect.message)
        }
    }

    // Services

    /** Loads the VAD, picks and prepares the recognizer, then `ServicesReady` or `InitializationFailed`. */
    private fun initializeServices(controller: VoiceController) {
        val generation = ++initGeneration
        initJob?.cancel()
        val wanted = settings()
        val existing = detector
        initJob = scope.launch {
            var loaded: SpeechDetector? = null
            var selection: RecognizerSelection? = null
            // The recognizer's loan (SharedSpeechToText), once its prepare returned: given back exactly once.
            var prepared: SpeechToText? = null
            val failure: VoiceAudioFailure? = try {
                loaded = existing ?: services.loadDetector()
                val picked = selectAndPrepare(wanted.recognizer, wanted.locale, services.recognizers) { selection = it }
                prepared = picked.recognizer
                (picked.resolution as? RecognizerResolution.NoRecognizer)?.let(VoiceAudioFailure::NoRecognizer)
            } catch (e: CancellationException) {
                // Voice stopped while loading: what loaded is freed. A prepare cancelled midway took no loan, and
                // the recognizer frees what it loaded itself when nobody else holds it (a Parakeet holds ~1 GB).
                val fresh = loaded.takeIf { it !== existing }
                val stt = prepared
                post { discardLoad(fresh, stt) }
                throw e
            } catch (e: Exception) {
                val detail = e.message ?: e.toString()
                if (loaded == null) VoiceAudioFailure.VadFailed(detail) else VoiceAudioFailure.RecognizerFailed(detail)
            }
            val fresh = loaded.takeIf { it !== existing }
            val stt = prepared
            post { servicesLoaded(controller, generation, loaded, fresh, selection, stt, failure) }
        }
    }

    private fun servicesLoaded(
        controller: VoiceController,
        generation: Int,
        loaded: SpeechDetector?,
        loadedHere: SpeechDetector?,
        selection: RecognizerSelection?,
        prepared: SpeechToText?,
        failure: VoiceAudioFailure?,
    ) {
        if (generation != initGeneration) {
            // Voice stopped (or started again) while loading: what this run loaded is not used.
            discardLoad(loadedHere, prepared)
            return
        }
        initJob = null
        detector = loaded
        selection?.let(listener::onRecognizerSelected)
        if (failure != null) {
            prepared?.let(::giveBack)
            controller.send(VoiceEvent.InitializationFailed(describe(failure)))
            return
        }
        // The previous loan goes back, also when it is the same recognizer: the new one holds it.
        recognizer?.let(::giveBack)
        recognizer = prepared
        controller.send(VoiceEvent.ServicesReady)
    }

    /**
     * Frees what a load that will not be used took: [loadedHere], the VAD it loaded itself (one it reused is
     * closed by `stopServices`), and [stt]'s loan.
     */
    private fun discardLoad(loadedHere: SpeechDetector?, stt: SpeechToText?) {
        if (loadedHere != null && loadedHere !== detector) loadedHere.close()
        stt?.let(::giveBack)
    }

    /**
     * Gives back the loan of [stt] (its `release`), off the voice thread: freeing Parakeet waits for a decode
     * in progress. Atomic, so a [shutdown] that cancels the scope right after still gives it back.
     */
    private fun giveBack(stt: SpeechToText) {
        scope.launch(start = CoroutineStart.ATOMIC) { stt.release() }
    }

    /**
     * Stops speech, capture and the transcription in progress; with [unload], frees the VAD and the
     * recognizer too (Swift's `stopAll(unloadModels:)`).
     */
    private fun stopServices(unload: Boolean) {
        initGeneration++
        initJob?.cancel()
        initJob = null
        stopTts()
        isVadListening = false
        routeController.send(AudioRouteEvent.StopRequested)
        transcriptions.clear()
        if (!unload) return
        detector?.let { loaded ->
            // After the capture run that may still use it.
            threads.capture.execute { loaded.close() }
        }
        detector = null
        recognizer?.let(::giveBack)
        recognizer = null
    }

    // VAD

    /**
     * Starts capturing with the VAD deaf: the machine opens it with `ResumeVad` once the ready tone ended
     * (Swift's `startListening`, which paused processing before starting). A capture alive already stays.
     */
    private fun startVad() {
        if (session().isMicMuted) return
        if (routeController.state.value.isActive) return
        isVadListening = false
        routeController.send(AudioRouteEvent.StartRequested(AudioStartOrigin.User))
    }

    /**
     * Opens the VAD, starting the capture first if `StartVad` found the mic muted: voice turned on muted
     * never started it, and unmuting only resumes (the iPhone has the same gap; the table stays as Swift's).
     */
    private fun resumeVad() {
        if (session().isMicMuted) return
        startVad()
        isVadListening = true
    }

    private fun recognitionTarget(): RecognitionTarget? {
        val stt = recognizer ?: return null
        val current = settings()
        val phrases = if (isPermissionMode) current.permissionPhrases else emptyList()
        return RecognitionTarget(stt, RecognitionRequest(current.locale, phrases))
    }

    // Speech

    /**
     * Queues [text], its tags stripped as Swift's TTS does ([SpeechText]); with the speaker muted nothing
     * sounds and the machine hears a failure (Swift's skip). Voice thread.
     *
     * Public for what the agent half says outside the machine's effects, as Swift's adapter called its
     * `speak` directly: the next part of a question, or a prompt not understood. The active machine hears
     * its start and its end as for any speech.
     */
    fun speak(text: String) {
        val current = session()
        // Only permission prompts are held for recovery. A capture restart must not discard ordinary replies.
        if (current.isAudioInterrupted && current.isWaitingPermission) {
            speechSkipped("audio interrupted")
            return
        }
        if (current.isSpeakerMuted) {
            post { speechSkipped("speaker muted") }
            return
        }
        tts.settings = settings().speech
        lastTtsMessage = tts.speak(SpeechText.stripTags(text)).id
    }

    /**
     * Queues the agent's own words, [text], without their markdown ([MarkdownText.plain]): a reply, the last one
     * read again. Our phrases go through [speak] as they are (a question's numbered options keep their numbers).
     */
    fun speakReply(text: String) = speak(MarkdownText.plain(text))

    /**
     * Our own stop: the machine already moved on, so the dropped messages produce no event (Swift's stop
     * published `isSpeaking = false`; with a pending permission it played a second ready tone).
     */
    private fun stopTts() {
        ttsSpeaking = false
        ttsCut = false
        stoppedTtsMessage = lastTtsMessage
        tts.stop()
    }

    /** A speak that produced no sound: a failure, unless another message is sounding (its end will guide). */
    private fun speechSkipped(reason: String) {
        if (tts.isBusy || ttsSpeaking) return
        activeController?.send(VoiceEvent.TtsFailed("speak skipped: $reason"))
    }

    private inner class TtsEvents : TtsQueue.Listener {
        override fun onStarted(message: TtsQueue.Message) = post {
            // A skip (stopTts) between the queue's start and this post: the machine already moved on. One that only
            // ended meanwhile did sound, and its end comes next.
            if (message.id <= stoppedTtsMessage) return@post
            ttsSpeaking = true
            pulses.noteSound()
            activeController?.send(VoiceEvent.TtsStartedSpeaking)
        }

        override fun onFinished(message: TtsQueue.Message, outcome: TtsQueue.Outcome, idle: Boolean) = post {
            if (outcome == TtsQueue.Outcome.Stopped || message.id <= stoppedTtsMessage) return@post
            if (outcome == TtsQueue.Outcome.Interrupted || outcome is TtsQueue.Outcome.Failed) ttsCut = true
            if (!idle) return@post
            val cut = ttsCut
            ttsCut = false
            if (ttsSpeaking) {
                ttsSpeaking = false
                activeController?.send(if (cut) VoiceEvent.TtsCut else VoiceEvent.TtsFinishedSpeaking)
            } else {
                speechSkipped(
                    when (outcome) {
                        is TtsQueue.Outcome.Failed -> outcome.error
                        else -> outcome.toString()
                    },
                )
            }
        }
    }

    // Tones

    /**
     * Another session ended its turn (the iPhone's background session chime): its tone, unless the user is
     * dictating or speech sounds, since it plays outside the machine's own tones. False when it did not sound.
     * Voice thread.
     */
    fun playSessionDoneTone(): Boolean {
        if (tts.isBusy || ttsSpeaking) return false
        when (activeController?.state?.value) {
            VoiceState.Capturing, VoiceState.Transcribing -> return false
            else -> Unit
        }
        return playTone(Tone.SessionDone)
    }

    /**
     * The tone of a voice mode the agent turns off; [onEnd] runs on the voice thread when it ended, or at once
     * when it must not sound (tones off, the speaker muted). Voice thread.
     */
    fun playListeningClosedTone(onEnd: () -> Unit): Boolean = playTone(Tone.ListeningClosed, onEnd)

    /**
     * Plays [tone]; [onEnd] runs on the voice thread when it really ended, or at once if it must not sound.
     * True when it sounds.
     */
    private fun playTone(tone: Tone, onEnd: (() -> Unit)? = null): Boolean {
        val sounds = services.output.playTone(tone, settings().tones, session().isSpeakerMuted) { onEnd?.let(::post) }
        if (sounds) pulses.noteSound()
        return sounds
    }

    /**
     * The ready tone ended. If speech started meanwhile (a reply that arrived during the tone), this end is
     * stale: it would open the VAD with the reply sounding (leak 1). Dropped; the reply's own end plays
     * another ready tone. The gate keeps the VAD deaf until the tone drained.
     */
    private fun readyToneEnded(controller: VoiceController) {
        if (tts.isBusy || ttsSpeaking) return
        controller.send(VoiceEvent.ReadyToneCompleted)
    }

    // Held replies (Swift's `scheduleHeldResponsesFlush`)

    /** Every transition restarts the wait; leaving listeningReady or reading them cancels it. */
    private fun scheduleHeldResponsesFlush(controller: VoiceController) {
        timers.cancel(HELD_FLUSH_KEY)
        if (controller.state.value != VoiceState.ListeningReady || (!controller.context.value.hasUnsentNotice && controller.context.value.heldResponses.isEmpty())) return
        timers.schedule(HELD_FLUSH_KEY, HELD_FLUSH_QUIET_MS) {
            if (controller === activeController) controller.send(VoiceEvent.HeldResponsesFlushDue)
        }
    }

    // ============================================================
    // AudioRouteEffectHandler
    // ============================================================

    override fun execute(controller: AudioRouteController, effect: AudioRouteEffect) {
        when (effect) {
            AudioRouteEffect.StartCapture -> capture.start(detector)
            AudioRouteEffect.TeardownEngine -> capture.teardown()
            AudioRouteEffect.DeactivateSession -> routes.deactivateSession()
            AudioRouteEffect.ReleaseCaptureResources -> {
                capture.stopWatchdog()
                transcriptions.clear()
            }
            is AudioRouteEffect.SetPreferredInput -> routes.setPreferredInput(effect.selection)
            // Posted: the voice machine's effects may send to the route machine, which is mid-transition.
            AudioRouteEffect.NotifyInterrupted -> postToVoice(VoiceEvent.AudioInterrupted)
            AudioRouteEffect.NotifyRecovered -> postToVoice(VoiceEvent.AudioRecovered)
            is AudioRouteEffect.NotifyRecoveryFailed ->
                postToVoice(VoiceEvent.AudioRecoveryFailed(describe(VoiceAudioFailure.Route(effect.message))))
            AudioRouteEffect.NotifyHeadphonesLost -> post { headphonesLost() }
            AudioRouteEffect.PlayReadyTone -> playTone(Tone.Ready)
            // The controller's own; never handed over.
            is AudioRouteEffect.ArmTimer, AudioRouteEffect.SnapshotBluetoothInputs -> Unit
        }
    }

    override fun onTimerFired(controller: AudioRouteController, timer: AudioRouteTimer) {
        val event = when (timer) {
            AudioRouteTimer.Coalesce -> AudioRouteEvent.CoalesceTimerFired
            is AudioRouteTimer.Retry -> AudioRouteEvent.RetryTimerFired
            // Worked out now, 2.5 s after the loss, when the device list is reliable.
            AudioRouteTimer.Settle -> {
                val inputs = routes.bluetoothInputIds()
                val leavers = controller.context.value.bluetoothLeaverIds
                AudioRouteEvent.SettleTimerFired(
                    BluetoothSettleOutcome(
                        remainingBluetooth = inputs.isNotEmpty(),
                        hasTakeover = inputs.any { it !in leavers },
                        stopVoicePreferred = settings().stopVoiceOnHeadphonesLost,
                    ),
                )
            }
            AudioRouteTimer.BtHandoffCheck ->
                AudioRouteEvent.BtHandoffCheckFired(!routes.routeHasBluetooth() && routes.bluetoothInputIds().isNotEmpty())
        }
        controller.send(event)
    }

    override fun bluetoothInputIds(controller: AudioRouteController): Set<String> = routes.bluetoothInputIds()

    private fun postToVoice(event: VoiceEvent) = post { activeController?.send(event) }

    /** The headphones went with no handover and the setting asks to stop: voice off, as on the iPhone. */
    private fun headphonesLost() {
        listener.onHeadphonesLost()
        val controller = activeController ?: return
        if (controller.isEnabled && controller.state.value != VoiceState.Inactive) controller.send(VoiceEvent.UserDeactivatedVoice)
    }

    private inner class PipelineEvents(private val isCurrent: () -> Boolean) : UtterancePipeline.Listener {
        override fun onSpeechStarted(id: Long) = post {
            if (!isCurrent()) return@post
            transcriptions.speechStarted()
            activeController?.send(VoiceEvent.SpeechStarted)
        }

        override fun onUtterance(id: Long, utterance: Utterance, streamed: Boolean) = post {
            if (!isCurrent()) return@post
            transcriptions.utteranceEnded(id, streamed) { activeController?.send(VoiceEvent.SpeechEnded(utterance.toClip())) }
        }

        override fun onDiscarded(id: Long, reason: String) = post {
            if (!isCurrent()) return@post
            activeController?.send(VoiceEvent.SpeechDiscarded)
        }

        override fun onPartial(id: Long, text: String) = post { transcriptions.partial(id, text) }

        override fun onResult(id: Long, result: RecognitionResult) = post { transcriptions.result(id, result) }

        override fun onGate(transition: PlaybackGate.Transition) = post { listener.onGate(transition) }
    }

    // ============================================================

    /** Voice is going away for good: stops and frees everything. Voice thread. */
    fun shutdown() {
        stopServices(unload = true)
        pulses.stop()
        capture.stopWatchdog()
        timers.cancel(HELD_FLUSH_KEY)
        scope.cancel()
    }

    private fun post(block: () -> Unit) = threads.voice.execute(block)

    companion object {
        /** Swift's watchdog period and its stale threshold. */
        const val WATCHDOG_INTERVAL_MS = 5_000L
        const val TAP_STALE_MS = 5_000L

        /** Absolute silence before the watchdog suspects the permission or a muted mic. */
        const val SILENT_MS = 10_000L

        /** Swift's state watchdog for `transcribing`: no result by then is a failure. */
        const val TRANSCRIPTION_TIMEOUT_MS = 20_000L

        /** How often the processing pulses check the silence. */
        const val PROCESSING_CHECK_MS = 2_000L

        /** Quiet time in listeningReady before the held replies are read. */
        const val HELD_FLUSH_QUIET_MS = 2_000L

        // Keys on the shared TimerScheduler, namespaced like the route controller's.
        const val WATCHDOG_KEY = "voiceAudio.watchdog"
        const val TRANSCRIPTION_TIMEOUT_KEY = "voiceAudio.transcriptionTimeout"
        const val PROCESSING_FEEDBACK_KEY = "voiceAudio.processingFeedback"
        const val HELD_FLUSH_KEY = "voiceAudio.heldFlush"
    }
}
