// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.settings.VoicePreferences
import ai.koecode.state.ClientDispatcher
import ai.koecode.state.ClientStore
import ai.koecode.state.SessionRef
import android.content.Context
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/**
 * The voice part of the composition root, as `AppGraph.voice`: the voice settings, what voice
 * mode shows, the voice screens' services and voice mode itself. Built with the app; what is heavy (the
 * threads, the models, the audio: [audio]) and voice mode ([mode]) are built only the first time they are used.
 *
 * @param scope work that lives as long as the process.
 * @param isForeground whether the app is in the foreground (the audio routes follow it).
 * @param isOnline the device has internet now: network voices only speak with it.
 * @param storedPreferences the voice settings as stored (Settings › Voice).
 * @param client the state of every engine, and their stores (for the voice handoff).
 * @param dispatcher the calls to the engines: the agent's, and `session.voice_exchange`.
 * @param onScreen the session whose chat is on screen: voice mode follows it.
 */
class VoiceGraph(
    context: Context,
    private val scope: CoroutineScope,
    isForeground: StateFlow<Boolean>,
    isOnline: () -> Boolean,
    storedPreferences: Flow<VoicePreferences>,
    private val client: ClientStore,
    private val dispatcher: ClientDispatcher,
    private val onScreen: Flow<SessionRef?>,
    private val pictures: ai.koecode.android.feature.chat.PictureStore? = null,
) {
    private val appContext: Context = context.applicationContext
    val launchVoice = LaunchVoice()

    /**
     * Voice's threads, audio routes and audio services, built the first time voice is needed. Never closed: it
     * lives as long as the process.
     */
    val audio: VoiceAudioGraph by lazy { VoiceAudioGraph(appContext, isForeground, isOnline = isOnline) }

    /**
     * The voice settings (Settings › Voice), read from the start so they are there when voice starts; voice
     * reads every change as it happens.
     */
    val preferences: StateFlow<VoicePreferences> = storedPreferences.stateIn(scope, SharingStarted.Eagerly, VoicePreferences())

    /** [preferences] as the voice machines and the voice test read them. */
    private val settings: VoiceSettingsReader = VoiceSettingsReader(preferences)

    /** The TTS for Settings › Conversation; it builds [audio] only when used. */
    val speech: VoiceSpeech = VoiceSpeech.of(appContext) { audio }

    /** The recognizers' state, the language pack and Parakeet's model, for the voice screens; it builds [audio] only when used. */
    val recognizerSetup: RecognizerSetup =
        RecognizerSetup.of(recognizers = { audio.recognizers }, models = { audio.parakeetModels })

    /**
     * The voice test's audio (onboarding and Settings › Conversation): voice's VAD, recognizers and TTS without
     * its machines; voice mode stops first, since the test needs the microphone.
     */
    fun trial(): VoiceTrial = AndroidVoiceTrial(
        graph = audio,
        settings = settings,
        phrases = VoicePhrases(appContext, settings::locale),
        stopVoice = { modeIfBuilt?.deactivate() },
    )

    /** Voice mode once built ([mode]); null while voice was never used. */
    private val builtMode = MutableStateFlow<VoiceCoordinator?>(null)

    /** Voice mode, if it was built: for what must not build it (a service restarted by the system). */
    val modeIfBuilt: VoiceCoordinator? get() = builtMode.value

    /**
     * Voice mode: a voice machine per session, following the chat on screen, its replies
     * read aloud and its permissions answered by voice. Built the first time voice mode is used.
     */
    val mode: VoiceCoordinator by lazy {
        audio.coordinator(
            client = client.state,
            agent = VoiceAgent.of(dispatcher, pictures),
            onScreen = onScreen,
            scope = scope,
            stores = client.engineStores,
            settings = settings,
            service = AndroidVoiceServiceStarter(appContext, LogcatVoiceLogger),
        ).also { builtMode.value = it }
    }

    /**
     * What voice mode shows, without building it: while voice runs the connections stay open in the
     * background ([ai.koecode.android.connection.ConnectionLifecycle]).
     */
    @OptIn(ExperimentalCoroutinesApi::class)
    val ui: StateFlow<VoiceUiState> = builtMode
        .flatMapLatest { it?.ui ?: flowOf(VoiceUiState()) }
        .stateIn(scope, SharingStarted.Eagerly, VoiceUiState())

    init {
        // While the user talks with Koe by voice here, its engine holds Koe's notices (`session.voice_exchange`):
        // a wake neither starts a turn over the user's voice nor an answer over the one being read.
        scope.launch {
            combine(ui, client.state) { ui, clients -> voiceExchangeSession(ui.state, ui.session, clients) }
                .reportVoiceExchange(send = dispatcher::voiceExchange)
        }
    }
}
