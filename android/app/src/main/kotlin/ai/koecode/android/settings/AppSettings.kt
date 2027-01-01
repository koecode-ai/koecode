// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

import ai.koecode.android.ScreenDuration
import androidx.datastore.preferences.core.intPreferencesKey
import ai.koecode.android.feature.chat.SessionView
import ai.koecode.android.feature.account.HiddenEnginesStore
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.tone.ToneSettings
import ai.koecode.voice.tone.ToneVolume
import android.app.UiModeManager
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.MutablePreferences
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.booleanPreferencesKey
import androidx.datastore.preferences.core.doublePreferencesKey
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.emptyPreferences
import androidx.datastore.preferences.core.floatPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.core.stringSetPreferencesKey
import java.io.IOException
import java.util.Locale
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map

/** The user's settings, over a Preferences DataStore. A setting that cannot be read is its default. */
class AppSettings(
    private val dataStore: DataStore<Preferences>,
    private val device: DataStore<Preferences> = dataStore,
) :
    VoiceSettingsEditor, SessionListPrefs, GitScopePrefs, HiddenEnginesStore {

    override suspend fun hiddenEnginesTold(): Set<String> = setting { it[HIDDEN_ENGINES_TOLD] ?: emptySet() }.first()

    override suspend fun hiddenEnginesNotice(): Boolean = setting { it[HIDDEN_ENGINES_NOTICE] ?: false }.first()

    override suspend fun setHiddenEngines(told: Set<String>, notice: Boolean) {
        dataStore.edit {
            it[HIDDEN_ENGINES_TOLD] = told
            it[HIDDEN_ENGINES_NOTICE] = notice
        }
    }

    /** The system's (the default, also when none was ever chosen), light or dark. */
    val appearance: Flow<Appearance> = setting { Appearance.fromKey(it[APPEARANCE]) }

    private fun Preferences.recentSessions() = this[RECENT_SESSIONS]?.lines().orEmpty()

    val recentSessions = device.data
        .catch { if (it is IOException) emit(emptyPreferences()) else throw it }
        .map { it.recentSessions() }.distinctUntilChanged()

    suspend fun recordInteraction(key: String) {
        device.edit { prefs ->
            val recent = prefs.recentSessions()
            if (recent.lastOrNull() != key) prefs[RECENT_SESSIONS] = (recent.filterNot { it == key } + key).joinToString("\n")
        }
    }

    val screenDuration = device.data
        .catch { if (it is IOException) emit(emptyPreferences()) else throw it }
        .map { prefs -> ScreenDuration.entries.firstOrNull { it.minutes == prefs[SCREEN_DURATION] } ?: ScreenDuration.System }
        .distinctUntilChanged()

    suspend fun setScreenDuration(value: ScreenDuration) {
        device.edit { it[SCREEN_DURATION] = value.minutes }
    }

    fun openingView(isTablet: Boolean): Flow<SessionView> = setting { prefs ->
        SessionView.entries.firstOrNull { it.name == prefs[OPENING_VIEW] } ?: SessionView.own(isTablet)
    }

    suspend fun setOpeningView(view: SessionView) {
        dataStore.edit { it[OPENING_VIEW] = view.name }
    }

    suspend fun setAppearance(appearance: Appearance) {
        dataStore.edit { it[APPEARANCE] = appearance.key }
    }

    /**
     * The notifications permission (Android 13+) was asked once already, with its explanation: it is never
     * asked again by the app, whatever the user answered.
     */
    val notificationsAsked: Flow<Boolean> = setting { it[NOTIFICATIONS_ASKED] ?: false }

    suspend fun setNotificationsAsked() {
        dataStore.edit { it[NOTIFICATIONS_ASKED] = true }
    }

    suspend fun dropRetired() {
        dataStore.edit { prefs -> prefs.remove(booleanPreferencesKey("voice_auto_activate")) }
    }

    /** The step of the first run reached ([OnboardingStep]); null when none was ever stored. */
    val onboardingStep: Flow<OnboardingStep?> = setting { OnboardingStep.fromKey(it[ONBOARDING_STEP]) }

    suspend fun setOnboardingStep(step: OnboardingStep) {
        dataStore.edit { it[ONBOARDING_STEP] = step.key }
    }

    /** The last version whose «What's new» was seen ([WhatsNew]); null when none was ever stored. Local. */
    val whatsNewLastSeen: Flow<AppVersion?> = setting { AppVersion.parse(it[WHATS_NEW_LAST_SEEN]) }

    suspend fun setWhatsNewLastSeen(version: AppVersion) {
        dataStore.edit { it[WHATS_NEW_LAST_SEEN] = version.toString() }
    }

    /** The first run's voice test was done (true) or skipped (false), for its final page. */
    val onboardingVoiceDone: Flow<Boolean> = setting { it[ONBOARDING_VOICE_DONE] ?: false }

    suspend fun setOnboardingVoiceDone(done: Boolean) {
        dataStore.edit { it[ONBOARDING_VOICE_DONE] = done }
    }

    /**
     * The microphone permission was asked once already, with its explanation (voice mode): from
     * then on the wave button asks Android at once, without explaining again.
     */
    val micAsked: Flow<Boolean> = setting { it[MIC_ASKED] ?: false }

    suspend fun setMicAsked() {
        dataStore.edit { it[MIC_ASKED] = true }
    }

    /**
     * The voice settings (Settings › Voice), each clamped to its range; a recognizer this
     * version does not know is the default one. Voice reads them as they change, without restarting.
     */
    val voice: Flow<VoicePreferences> = setting { prefs ->
        val defaults = VoicePreferences()
        VoicePreferences(
            languageTag = prefs[VOICE_LANGUAGE]?.takeIf { it.isNotBlank() },
            voiceId = (prefs[voiceKey(prefs, VOICE_ID)] ?: prefs[VOICE_ID])?.takeIf { it.isNotBlank() },
            speed = clamp(prefs[VOICE_SPEED], defaults.speed, SpeechSettings.MIN_SPEED, SpeechSettings.MAX_SPEED),
            // ToneSettings clamps the volumes; a stored NaN is the default.
            tones = ToneVolume.entries.fold(ToneSettings(prefs[TONES_ENABLED] ?: defaults.tones.enabled)) { tones, kind ->
                tones.with(kind, prefs[kind.key]?.takeUnless { it.isNaN() } ?: defaults.tones.volume(kind))
            },
            silenceSec = prefs[SILENCE_SEC]?.takeUnless { it.isNaN() }
                ?.coerceIn(VadConfig.USER_SILENCE_MIN_SEC, VadConfig.USER_SILENCE_MAX_SEC) ?: defaults.silenceSec,
            stopOnHeadphonesLost = prefs[STOP_ON_HEADPHONES_LOST] ?: defaults.stopOnHeadphonesLost,
            recognizer = RecognizerChoice.entries.firstOrNull { it.name == prefs[RECOGNIZER] } ?: defaults.recognizer,
            handoff = prefs[HANDOFF] ?: defaults.handoff,
            readOnEnter = prefs[READ_ON_ENTER] ?: defaults.readOnEnter,
            showLiveTranscript = prefs[SHOW_LIVE_TRANSCRIPT] ?: defaults.showLiveTranscript,
            sessionDoneTone = prefs[SESSION_DONE_TONE] ?: defaults.sessionDoneTone,
            koeVoiceId = (prefs[voiceKey(prefs, KOE_VOICE_ID)] ?: prefs[KOE_VOICE_ID])?.takeIf { it.isNotBlank() },
        )
    }.combine(device.data.catch { e -> if (e is IOException) emit(emptyPreferences()) else throw e }) { voice, local ->
        voice.copy(autoActivate = local[AUTO_ACTIVATE] ?: false)
    }.distinctUntilChanged()

    private fun voiceKey(prefs: Preferences, base: Preferences.Key<String>): Preferences.Key<String> {
        val locale = prefs[VOICE_LANGUAGE]?.let(Locale::forLanguageTag)?.takeIf { it.language.isNotEmpty() }
            ?: Locale.getDefault()
        return stringPreferencesKey("${base.name}.${locale.toLanguageTag()}")
    }

    // Move both legacy choices before any edit can change the language they belong to.
    private suspend fun editVoices(change: (MutablePreferences) -> Unit) {
        dataStore.edit { prefs ->
            for (base in listOf(VOICE_ID, KOE_VOICE_ID)) {
                prefs.remove(base)?.let { prefs[voiceKey(prefs, base)] = it }
            }
            change(prefs)
        }
    }

    override suspend fun setVoiceLanguage(tag: String?) {
        editVoices {
            if (tag == null) it.remove(VOICE_LANGUAGE) else it[VOICE_LANGUAGE] = tag
        }
    }

    override suspend fun setKoeVoiceId(id: String?) {
        editVoices {
            val key = voiceKey(it, KOE_VOICE_ID)
            if (id == null) it.remove(key) else it[key] = id
        }
    }

    override suspend fun setAutoActivate(on: Boolean) {
        device.edit { it[AUTO_ACTIVATE] = on }
    }

    override suspend fun setHandoff(on: Boolean) {
        dataStore.edit { it[HANDOFF] = on }
    }

    override suspend fun setReadOnEnter(on: Boolean) {
        dataStore.edit { it[READ_ON_ENTER] = on }
    }

    override suspend fun setShowLiveTranscript(on: Boolean) {
        dataStore.edit { it[SHOW_LIVE_TRANSCRIPT] = on }
    }

    override suspend fun setSessionDoneTone(on: Boolean) {
        dataStore.edit { it[SESSION_DONE_TONE] = on }
    }

    override suspend fun setVoiceId(id: String?) {
        editVoices {
            val key = voiceKey(it, VOICE_ID)
            if (id == null) it.remove(key) else it[key] = id
        }
    }

    override suspend fun setVoiceSpeed(speed: Float) {
        dataStore.edit { it[VOICE_SPEED] = speed }
    }

    override suspend fun setTonesEnabled(enabled: Boolean) {
        dataStore.edit { it[TONES_ENABLED] = enabled }
    }

    override suspend fun setToneVolume(kind: ToneVolume, volume: Float) {
        dataStore.edit { it[kind.key] = volume }
    }

    /** Where [ToneVolume]'s volume is stored. */
    private val ToneVolume.key
        get() = when (this) {
            ToneVolume.Feedback -> FEEDBACK_VOLUME
            ToneVolume.Tool -> TOOL_VOLUME
            ToneVolume.Processing -> PROCESSING_VOLUME
        }

    override suspend fun setSilence(seconds: Double) {
        dataStore.edit { it[SILENCE_SEC] = seconds }
    }

    override suspend fun setStopOnHeadphonesLost(stop: Boolean) {
        dataStore.edit { it[STOP_ON_HEADPHONES_LOST] = stop }
    }

    override suspend fun setRecognizer(choice: RecognizerChoice) {
        dataStore.edit { it[RECOGNIZER] = choice.name }
    }

    suspend fun settingsEngine(): String? = setting { it[SETTINGS_ENGINE] }.first()

    suspend fun setSettingsEngine(engineId: String) {
        dataStore.edit { it[SETTINGS_ENGINE] = engineId }
    }

    override val sessionListFilter: Flow<SessionListFilter> =
        setting { prefs -> SessionListFilter.entries.firstOrNull { it.name == prefs[SESSION_LIST_FILTER] } ?: SessionListFilter.Projects }

    override suspend fun setSessionListFilter(filter: SessionListFilter) {
        dataStore.edit { it[SESSION_LIST_FILTER] = filter.name }
    }

    override suspend fun gitWholeRepo(folder: String): Boolean = setting { folder in it[GIT_WHOLE_REPO].orEmpty() }.first()

    override suspend fun setGitWholeRepo(folder: String, whole: Boolean) {
        dataStore.edit { prefs ->
            val held = prefs[GIT_WHOLE_REPO].orEmpty()
            prefs[GIT_WHOLE_REPO] = if (whole) held + folder else held - folder
        }
    }

    private fun clamp(value: Float?, default: Float, min: Float, max: Float): Float =
        value?.takeUnless { it.isNaN() }?.coerceIn(min, max) ?: default

    /** One setting, read by [read] from the stored preferences: none when they cannot be read (its default). */
    private fun <T> setting(read: (Preferences) -> T): Flow<T> = dataStore.data
        .catch { e -> if (e is IOException) emit(emptyPreferences()) else throw e }
        .map(read)
        .distinctUntilChanged()

    companion object {
        /** The DataStore file, under the app's private files. */
        const val FILE_NAME = "settings"

        private val OPENING_VIEW = stringPreferencesKey("opening_view")
        private val RECENT_SESSIONS = stringPreferencesKey("recentSessions")
        private val SCREEN_DURATION = intPreferencesKey("keepScreenMinutes")
        private val APPEARANCE = stringPreferencesKey("appearance")
        private val GIT_WHOLE_REPO = stringSetPreferencesKey("git_whole_repo")
        private val NOTIFICATIONS_ASKED = booleanPreferencesKey("notifications_asked")
        private val HIDDEN_ENGINES_TOLD = stringSetPreferencesKey("hidden_engines_told")
        private val HIDDEN_ENGINES_NOTICE = booleanPreferencesKey("hidden_engines_notice")

        private val MIC_ASKED = booleanPreferencesKey("mic_asked")
        private val ONBOARDING_STEP = stringPreferencesKey("onboarding_step")
        private val ONBOARDING_VOICE_DONE = booleanPreferencesKey("onboarding_voice_done")
        private val WHATS_NEW_LAST_SEEN = stringPreferencesKey("whats_new_last_seen")
        private val VOICE_LANGUAGE = stringPreferencesKey("voice_language")
        private val VOICE_ID = stringPreferencesKey("voice_id")
        private val VOICE_SPEED = floatPreferencesKey("voice_speed")
        private val TONES_ENABLED = booleanPreferencesKey("voice_tones_enabled")
        private val FEEDBACK_VOLUME = floatPreferencesKey("voice_feedback_volume")
        private val TOOL_VOLUME = floatPreferencesKey("voice_tool_volume")
        private val PROCESSING_VOLUME = floatPreferencesKey("voice_processing_volume")
        private val SILENCE_SEC = doublePreferencesKey("voice_silence_sec")
        private val STOP_ON_HEADPHONES_LOST = booleanPreferencesKey("voice_stop_on_headphones_lost")
        private val RECOGNIZER = stringPreferencesKey("voice_recognizer")
        private val KOE_VOICE_ID = stringPreferencesKey("voice_koe_id")
        private val AUTO_ACTIVATE = booleanPreferencesKey("voice_at_launch")
        private val HANDOFF = booleanPreferencesKey("voice_handoff")
        private val READ_ON_ENTER = booleanPreferencesKey("voice_read_on_enter")
        private val SHOW_LIVE_TRANSCRIPT = booleanPreferencesKey("voice_show_live_transcript")
        private val SESSION_DONE_TONE = booleanPreferencesKey("voice_session_done_tone")
        private val SETTINGS_ENGINE = stringPreferencesKey("settings_engine")
        private val SESSION_LIST_FILTER = stringPreferencesKey("session_list_filter")
    }
}

/**
 * Dark until a theme is chosen. System follows changes to the device theme.
 */
enum class Appearance(val key: String) {
    System("system"),
    Light("light"),
    Dark("dark"),
    ;

    /**
     * The app's night mode (`UiModeManager.setApplicationNightMode`, applied in AppGraph): the system's while it
     * follows the system, else its own. The one decision of the theme: Compose reads it from the configuration, and
     * every `-night` resource (the agents' icons) follows it.
     */
    val nightMode: Int
        get() = when (this) {
            System -> UiModeManager.MODE_NIGHT_AUTO
            Light -> UiModeManager.MODE_NIGHT_NO
            Dark -> UiModeManager.MODE_NIGHT_YES
        }

    companion object {
        val Default = Dark

        fun fromKey(key: String?): Appearance = entries.firstOrNull { it.key == key } ?: Default
    }
}
