// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.connection.log
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStore
import ai.koecode.state.SessionRef
import ai.koecode.voice.adapter.VoiceAudioServices
import ai.koecode.voice.adapter.VoiceAudioThreads
import ai.koecode.voice.adapter.VoiceOutput
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.audio.SpeechDetector
import ai.koecode.voice.recognition.SharedSpeechToText
import ai.koecode.voice.recognition.SpeechToText
import ai.koecode.voice.recognition.shared
import ai.koecode.voice.route.AudioRouteEvent
import ai.koecode.voice.time.MonotonicClock
import ai.koecode.voice.time.TimerScheduler
import ai.koecode.voice.tone.ToneSynth
import android.content.Context
import android.content.pm.ApplicationInfo
import android.media.AudioAttributes
import android.media.AudioManager
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Handler
import android.os.HandlerThread
import android.os.Looper
import android.os.SystemClock
import java.io.File
import java.util.concurrent.Executor
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.android.asCoroutineDispatcher
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import okhttp3.OkHttpClient

/**
 * Voice's audio: the threads, the clock and the timers of the voice machines,
 * and the Android audio services the `VoiceAudioAdapter` drives. Built lazily by [VoiceGraph.audio] the
 * first time voice needs it, so an app that never uses voice starts no thread and loads no model.
 *
 * - `koe-voice`: one thread, in order, where the controllers, the adapter and the [timers] live and where
 *   every system callback is posted before it becomes an event.
 * - `koe-capture`: the recorder loop, the VAD and the segmenter.
 * - `koe-tts`: the TTS synthesis worker of [output].
 * - `koe-out-tts` and `koe-out-tone`: the playback threads of the TTS and the tones.
 * - Loading models: [Dispatchers.IO].
 */
class VoiceAudioGraph(
    context: Context,
    isForeground: StateFlow<Boolean>,
    val logger: VoiceLogger = LogcatVoiceLogger,
    /** The device has internet now: network voices only speak with it. */
    private val isOnline: () -> Boolean = { true },
) : AutoCloseable {
    private val appContext = context.applicationContext

    private val voiceThread = HandlerThread(VOICE_THREAD).apply { start() }

    /** The `koe-voice` thread's handler. */
    val voiceHandler: Handler = Handler(voiceThread.looper)

    private val voiceExecutor = Executor { voiceHandler.post(it) }

    /** Work confined to `koe-voice` (collecting flows for the voice machines). */
    val voiceScope: CoroutineScope = CoroutineScope(SupervisorJob() + voiceHandler.asCoroutineDispatcher(VOICE_THREAD))

    private val captureExecutor: ExecutorService = Executors.newSingleThreadExecutor { Thread(it, CAPTURE_THREAD) }
    private val synthesisExecutor: ExecutorService = Executors.newSingleThreadExecutor { Thread(it, SYNTHESIS_THREAD) }

    /** The threads the `VoiceAudioAdapter` runs on. */
    val threads: VoiceAudioThreads = VoiceAudioThreads(
        voice = voiceExecutor,
        capture = captureExecutor,
        work = Dispatchers.IO,
    )

    /** Monotonic milliseconds, the clock of the voice machines. */
    val clock: MonotonicClock = MonotonicClock { SystemClock.elapsedRealtime() }

    /** The voice machines' timers, on `koe-voice`. */
    val timers: TimerScheduler = HandlerTimerScheduler(voiceHandler)

    /** Makes the VAD deaf while our own audio sounds; [routes] keeps its Bluetooth margin current. */
    val gate: PlaybackGate = PlaybackGate(clock)

    /**
     * Where [routes] sends its events: the adapter's `postRouteEvent`, set when voice mode is built (the route
     * machine logs them from then on). Until then the events are only logged.
     */
    @Volatile
    var routeEvents: ((AudioRouteEvent) -> Unit)? = null

    /** The platform routes: devices, calls, the communication device and the input of each capture. */
    val routes: AndroidAudioRoutes = AndroidAudioRoutes(
        context = appContext,
        gate = gate,
        voiceHandler = voiceHandler,
        voiceExecutor = voiceExecutor,
        scope = voiceScope,
        isForeground = isForeground,
        logger = logger,
        events = { event -> routeEvents?.invoke(event) ?: logger.log("route_event", "event" to event.shortName) },
    )

    /** The network in use is metered (mobile data, or a hotspot that says so); no network is not. */
    private fun isNetworkMetered(): Boolean {
        val connectivity = appContext.getSystemService(ConnectivityManager::class.java) ?: return false
        val capabilities = connectivity.activeNetwork?.let(connectivity::getNetworkCapabilities) ?: return false
        return !capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
    }

    /** Loads Silero VAD from the assets (on the work dispatcher, when voice starts). */
    fun loadDetector(): SpeechDetector = SileroVad(appContext.assets)

    /** Downloads in the background (Parakeet's model), cancelled by [close]. */
    private val workScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /**
     * Parakeet's model: downloaded into `noBackupFilesDir/models`, or in debug builds the copy pushed with adb
     * to `files/models/<dir>` of the app's external storage.
     */
    val parakeetModels: ParakeetModelStore by lazy {
        val debuggable = appContext.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0
        ParakeetModelStore(
            root = File(appContext.noBackupFilesDir, MODELS_DIR),
            http = OkHttpClient(),
            localOverride = appContext.getExternalFilesDir(null)
                ?.takeIf { debuggable }
                ?.let { File(it, "$MODELS_DIR/${ModelArchive.PARAKEET_V3_INT8.dirName}") },
            scope = workScope,
            logger = logger,
            isMetered = ::isNetworkMetered,
        )
    }

    private val recognizersLazy = lazy {
        listOf(systemSpeechToText(appContext, logger), ParakeetSpeechToText(parakeetModels, logger)).shared()
    }

    /**
     * The recognizers the user can choose from: the system's (the default) and Parakeet. Lent
     * ([SharedSpeechToText]): voice mode, the voice test and the debug commands each pair their `prepare`
     * with one `release`, and a recognizer is freed when the last one gives it back.
     */
    val recognizers: List<SpeechToText> by recognizersLazy

    private val ttsEngineLazy = lazy { SystemTextToSpeech(appContext, logger, isOnline = isOnline) }

    /** The system TTS, rendered to PCM sentence by sentence; it binds the first time it speaks. */
    val ttsEngine: SystemTextToSpeech by ttsEngineLazy

    private fun attributes(contentType: Int): AudioAttributes =
        voicePlaybackAttributes(routes.communicationIsBluetooth, contentType)

    private val ttsFocus = VoiceAudioFocus(appContext, { attributes(AudioAttributes.CONTENT_TYPE_SPEECH) }, logger)

    /**
     * Where the TTS sounds: our streaming `AudioTrack`, its attributes following the communication route,
     * ducking other apps while it speaks. Raw: [output] gates it.
     */
    private val ttsOutput: AudioTrackOutput = AudioTrackOutput(
        threadName = TTS_OUTPUT_THREAD,
        openSink = { rate -> AudioTrackSink(rate) { attributes(AudioAttributes.CONTENT_TYPE_SPEECH) } },
        clock = clock,
        logger = logger,
        onActiveChanged = ttsFocus::onActiveChanged,
    )

    /** The tones' own output, the same path as the TTS, so a tone never waits behind an answer. Raw too. */
    private val toneOutput: AudioTrackOutput = AudioTrackOutput(
        threadName = TONE_OUTPUT_THREAD,
        openSink = { rate -> AudioTrackSink(rate) { attributes(AudioAttributes.CONTENT_TYPE_SONIFICATION) } },
        clock = clock,
        logger = logger,
    )

    /**
     * Our own audio, the only one: the one TTS queue and the tones, behind the
     * [gate]. Voice mode, the [speaker] and the debug commands speak through clients of its queue; the tones
     * sound at the device's native output rate, so nothing resamples them.
     */
    val output: VoiceOutput by lazy {
        VoiceOutput(ttsEngine, ttsOutput, toneOutput, ToneSynth(nativeOutputRate()), gate, synthesisExecutor)
    }

    /** Speaks outside voice mode and waits for the end (Settings' «Probar voz», the voice test). */
    val speaker: VoiceSpeaker by lazy { VoiceSpeaker(output.tts) }

    private fun nativeOutputRate(): Int = appContext.getSystemService(AudioManager::class.java)
        .getProperty(AudioManager.PROPERTY_OUTPUT_SAMPLE_RATE)?.toIntOrNull()?.takeIf { it > 0 } ?: DEFAULT_OUTPUT_RATE

    /** The services the `VoiceAudioAdapter` drives. */
    private fun audioServices(): VoiceAudioServices = VoiceAudioServices(
        routes = routes,
        loadDetector = ::loadDetector,
        recognizers = recognizers,
        output = output,
        gate = gate,
    )

    /**
     * Voice mode: the machines of the sessions and the adapter that runs their audio, following
     * [client] and the chat [onScreen]. Built once, by [VoiceGraph.mode], the first time voice mode
     * is needed; the routes' events go to its adapter from then on.
     *
     * @param scope where the calls to the engines run.
     * @param stores the engines' stores, for the voice handoff ([HandoffLink.of]).
     * @param settings the user's voice settings, read at each use: a change applies without restarting.
     * @param service starts the foreground service when voice goes on ([AndroidVoiceServiceStarter]).
     */
    fun coordinator(
        client: StateFlow<ClientState>,
        agent: VoiceAgent,
        onScreen: Flow<SessionRef?>,
        scope: CoroutineScope,
        stores: StateFlow<List<EngineStore>>,
        settings: VoiceSettingsReader,
        service: VoiceServiceStarter = VoiceServiceStarter.NONE,
    ): VoiceCoordinator {
        val phrases = VoicePhrases(appContext, settings::locale)
        val coordinator = VoiceCoordinator(
            client = client,
            agent = agent,
            services = audioServices(),
            threads = threads,
            clock = clock,
            timers = timers,
            settings = settings::current,
            phrases = phrases,
            engineText = phrases::engineText,
            scope = scope,
            logger = logger,
            handoffLink = HandoffLink.of(stores, scope, logger),
            service = service,
            koeSettings = settings::koe,
            behaviour = settings::behaviour,
        )
        routeEvents = coordinator.adapter::postRouteEvent
        coordinator.start(voiceScope, onScreen)
        return coordinator
    }

    init {
        voiceHandler.post { routes.start() }
    }

    /** Stops the routes and the threads (the tests; the app's graph lives as long as the process). */
    override fun close() {
        workScope.cancel()
        if (recognizersLazy.isInitialized()) recognizers.forEach { it.close() }
        if (ttsEngineLazy.isInitialized()) ttsEngine.close()
        ttsOutput.close()
        toneOutput.close()
        voiceHandler.post {
            routes.stop()
            timers.cancelAll()
            voiceScope.cancel()
            voiceThread.quitSafely()
        }
        captureExecutor.shutdown()
        synthesisExecutor.shutdown()
    }

    companion object {
        const val VOICE_THREAD = "koe-voice"
        const val CAPTURE_THREAD = "koe-capture"
        const val SYNTHESIS_THREAD = "koe-tts"
        const val TTS_OUTPUT_THREAD = "koe-out-tts"
        const val TONE_OUTPUT_THREAD = "koe-out-tone"

        /** When the device does not say its native output rate. */
        const val DEFAULT_OUTPUT_RATE = 48_000

        /** The models' folder, in `noBackupFilesDir` and (debug copy) in the external files. */
        const val MODELS_DIR = "models"
    }
}

/**
 * [TimerScheduler] on a [Handler]: the timers fire on its thread (`koe-voice`), the one they are armed
 * from. Not thread-safe, like the controllers that use it.
 */
class HandlerTimerScheduler(private val handler: Handler) : TimerScheduler {
    private val pending = HashMap<String, Runnable>()

    override fun schedule(key: String, delayMs: Long, fire: () -> Unit) {
        checkThread()
        cancel(key)
        val runnable = object : Runnable {
            override fun run() {
                // A timer replaced or cancelled after this one was queued never fires.
                if (pending[key] !== this) return
                pending.remove(key)
                fire()
            }
        }
        pending[key] = runnable
        handler.postDelayed(runnable, delayMs.coerceAtLeast(0))
    }

    override fun cancel(key: String) {
        checkThread()
        pending.remove(key)?.let(handler::removeCallbacks)
    }

    override fun cancelAll() {
        checkThread()
        pending.values.forEach(handler::removeCallbacks)
        pending.clear()
    }

    private fun checkThread() = check(Looper.myLooper() == handler.looper) { "voice timers are used on ${handler.looper.thread.name} only" }
}
