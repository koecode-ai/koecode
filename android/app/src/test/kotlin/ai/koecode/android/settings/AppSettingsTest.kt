// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

import ai.koecode.android.ScreenDuration
import ai.koecode.android.feature.chat.SessionView
import ai.koecode.android.voice.VoiceBehaviour
import ai.koecode.android.voice.VoiceSettingsReader
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.tone.ToneSettings
import ai.koecode.voice.tone.ToneVolume
import android.app.UiModeManager
import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.stringPreferencesKey
import java.io.File
import java.util.Locale
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.job
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

@OptIn(ExperimentalCoroutinesApi::class)
class AppSettingsTest {

    @get:Rule
    val folder = TemporaryFolder()

    private fun settings(scope: CoroutineScope, file: File) = AppSettings(
        PreferenceDataStoreFactory.create(scope = scope, produceFile = { file }),
        device = PreferenceDataStoreFactory.create(scope = scope, produceFile = { File(file.parentFile, "device.preferences_pb") }),
    )

    @Test
    fun recentSessionsSurviveRestartInLastInteractionOrder() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val scope = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        val first = settings(scope, file)
        for (key in listOf("a/1", "b/1", "a/1")) first.recordInteraction(key)
        scope.coroutineContext.job.cancelAndJoin()
        assertEquals(listOf("b/1", "a/1"), settings(backgroundScope, file).recentSessions.first())
    }

    @Test
    fun screenDurationDefaultsToSystemAndSurvivesRestart() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val scope = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        val first = settings(scope, file)
        assertEquals(ScreenDuration.System, first.screenDuration.first())
        first.setScreenDuration(ScreenDuration.Fifteen)
        scope.coroutineContext.job.cancelAndJoin()
        assertEquals(ScreenDuration.Fifteen, settings(backgroundScope, file).screenDuration.first())
    }

    @Test
    fun settingsEngineSurvivesRestart() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val scope = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        val preferences = settings(scope, file)
        assertEquals(null, preferences.settingsEngine())
        preferences.setSettingsEngine("studio")
        scope.coroutineContext.job.cancelAndJoin()
        assertEquals("studio", settings(backgroundScope, file).settingsEngine())
    }

    @Test
    fun openingViewFollowsDeviceUntilChosenAndSurvivesRestart() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val scope = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        val first = settings(scope, file)
        assertEquals(SessionView.Chat, first.openingView(isTablet = false).first())
        assertEquals(SessionView.Terminal, first.openingView(isTablet = true).first())
        first.setOpeningView(SessionView.Terminal)
        scope.coroutineContext.job.cancelAndJoin()
        assertEquals(SessionView.Terminal, settings(backgroundScope, file).openingView(isTablet = false).first())
    }

    @Test
    fun darkByDefault() = runTest(UnconfinedTestDispatcher()) {
        val settings = settings(backgroundScope, File(folder.root, "settings.preferences_pb"))
        assertEquals(Appearance.Dark, settings.appearance.first())
    }

    @Test
    fun systemIsKept() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val firstRun = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        settings(firstRun, file).setAppearance(Appearance.System)
        firstRun.coroutineContext.job.cancelAndJoin()
        assertEquals(Appearance.System, settings(backgroundScope, file).appearance.first())
    }

    @Test
    fun lightIsKept() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        // A second DataStore on the same file only once the first is gone, as after a restart of the app.
        val firstRun = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        settings(firstRun, file).setAppearance(Appearance.Light)
        firstRun.coroutineContext.job.cancelAndJoin()
        assertEquals(Appearance.Light, settings(backgroundScope, file).appearance.first())
    }

    @Test
    fun notificationsAskedIsFalseUntilAskedAndKept() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val firstRun = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        val first = settings(firstRun, file)
        assertEquals(false, first.notificationsAsked.first())
        first.setNotificationsAsked()
        firstRun.coroutineContext.job.cancelAndJoin()
        assertEquals(true, settings(backgroundScope, file).notificationsAsked.first())
    }

    @Test
    fun micAskedIsFalseUntilAskedAndKept() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val firstRun = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        val first = settings(firstRun, file)
        assertEquals(false, first.micAsked.first())
        first.setMicAsked()
        firstRun.coroutineContext.job.cancelAndJoin()
        assertEquals(true, settings(backgroundScope, file).micAsked.first())
    }

    @Test
    fun voiceSettingsHaveTheIphoneDefaults() = runTest(UnconfinedTestDispatcher()) {
        val voice = settings(backgroundScope, File(folder.root, "settings.preferences_pb")).voice.first()
        assertEquals(VoicePreferences(), voice)
        assertNull(voice.languageTag)
        assertNull(voice.voiceId)
        assertEquals(1.0f, voice.speed)
        assertTrue(voice.tones.enabled)
        assertEquals(1.5, voice.silenceSec, 0.0)
        assertTrue(voice.stopOnHeadphonesLost)
        assertEquals(RecognizerChoice.System, voice.recognizer)
        assertEquals(Locale.GERMANY, voice.locale(Locale.GERMANY))
        // The behaviours, as on the iPhone (`CloudSettingsService`): only auto-activation is off.
        assertFalse(voice.autoActivate)
        assertTrue(voice.handoff)
        assertTrue(voice.readOnEnter)
        assertTrue(voice.showLiveTranscript)
        assertTrue(voice.sessionDoneTone)
        // Koe speaks with the general voice.
        assertNull(voice.koeVoiceId)
    }

    @Test
    fun voiceBehavioursAndKoesVoiceAreKept() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val firstRun = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        settings(firstRun, file).apply {
            setAutoActivate(true)
            setHandoff(false)
            setReadOnEnter(false)
            setShowLiveTranscript(false)
            setSessionDoneTone(false)
            setKoeVoiceId("en-gb-x-koe")
        }
        firstRun.coroutineContext.job.cancelAndJoin()
        val voice = settings(backgroundScope, file).voice.first()
        assertTrue(voice.autoActivate)
        val restored = file.copyTo(File(folder.root, "restored.preferences_pb"))
        assertFalse(AppSettings(PreferenceDataStoreFactory.create(scope = backgroundScope, produceFile = { restored })).voice.first().autoActivate)
        assertFalse(voice.handoff)
        assertFalse(voice.readOnEnter)
        assertFalse(voice.showLiveTranscript)
        assertFalse(voice.sessionDoneTone)
        assertEquals("en-gb-x-koe", voice.koeVoiceId)
    }

    @Test
    fun koesVoiceGoesBackToTheGeneralOne() = runTest(UnconfinedTestDispatcher()) {
        val settings = settings(backgroundScope, File(folder.root, "settings.preferences_pb"))
        settings.setKoeVoiceId("en-gb-x-koe")
        settings.setKoeVoiceId(null)
        assertNull(settings.voice.first().koeVoiceId)
        // An unconfigured language starts with the general voice.
        settings.setVoiceLanguage("en-GB")
        settings.setKoeVoiceId("en-gb-x-koe")
        settings.setVoiceLanguage("es-ES")
        assertNull(settings.voice.first().koeVoiceId)
    }

    @Test
    fun koeSpeaksWithItsOwnVoiceOrTheGeneralOne() = runTest(UnconfinedTestDispatcher()) {
        val settings = settings(backgroundScope, File(folder.root, "settings.preferences_pb"))
        val preferences = settings.voice.stateIn(backgroundScope, SharingStarted.Eagerly, VoicePreferences())
        val reader = VoiceSettingsReader(preferences, defaultLocale = { Locale.US })
        settings.setVoiceId("en-us-x-general")
        // «Same as the general one»: the same settings.
        assertSame(reader.current(), reader.koe())
        assertEquals("en-us-x-general", reader.koe().speech.voiceId)

        settings.setKoeVoiceId("en-us-x-koe")
        settings.setVoiceSpeed(1.5f)
        assertEquals("en-us-x-koe", reader.koe().speech.voiceId)
        assertEquals(1.5f, reader.koe().speech.speed)
        assertEquals(Locale.US, reader.koe().speech.locale)
        // The other sessions keep the general one.
        assertEquals("en-us-x-general", reader.current().speech.voiceId)
    }

    @Test
    fun theBehavioursAreReadAtEachUse() = runTest(UnconfinedTestDispatcher()) {
        val settings = settings(backgroundScope, File(folder.root, "settings.preferences_pb"))
        val preferences = settings.voice.stateIn(backgroundScope, SharingStarted.Eagerly, VoicePreferences())
        val reader = VoiceSettingsReader(preferences)
        assertEquals(VoiceBehaviour(), reader.behaviour())
        settings.setHandoff(false)
        settings.setReadOnEnter(false)
        assertEquals(VoiceBehaviour(handoff = false, readOnEnter = false), reader.behaviour())
    }

    @Test
    fun voiceSettingsAreKept() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val firstRun = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        settings(firstRun, file).apply {
            setVoiceLanguage("es-ES")
            setVoiceId("es-es-x-eea-local")
            setVoiceSpeed(1.4f)
            setTonesEnabled(false)
            setToneVolume(ToneVolume.Feedback, 0.25f)
            setToneVolume(ToneVolume.Tool, 0.5f)
            setToneVolume(ToneVolume.Processing, 0.1f)
            setSilence(2.2)
            setStopOnHeadphonesLost(false)
            setRecognizer(RecognizerChoice.Parakeet)
        }
        firstRun.coroutineContext.job.cancelAndJoin()
        val voice = settings(backgroundScope, file).voice.first()
        assertEquals(
            VoicePreferences(
                languageTag = "es-ES",
                voiceId = "es-es-x-eea-local",
                speed = 1.4f,
                tones = ToneSettings(enabled = false, feedbackVolume = 0.25f, toolVolume = 0.5f, processingVolume = 0.1f),
                silenceSec = 2.2,
                stopOnHeadphonesLost = false,
                recognizer = RecognizerChoice.Parakeet,
            ),
            voice,
        )
        assertEquals(Locale.forLanguageTag("es-ES"), voice.locale(Locale.US))
        assertEquals(0.5f, voice.tones.volume(ToneVolume.Tool))
    }

    @Test
    fun aStoredSpeedIsKeptWhateverTheDefault() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val firstRun = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        settings(firstRun, file).setVoiceSpeed(1.2f)
        firstRun.coroutineContext.job.cancelAndJoin()
        assertEquals(1.2f, settings(backgroundScope, file).voice.first().speed)
    }

    @Test
    fun voiceSettingsAreClampedToTheirRanges() = runTest(UnconfinedTestDispatcher()) {
        val settings = settings(backgroundScope, File(folder.root, "settings.preferences_pb"))
        settings.setVoiceSpeed(5f)
        settings.setSilence(0.1)
        settings.setToneVolume(ToneVolume.Feedback, 1.7f)
        settings.setToneVolume(ToneVolume.Tool, -1f)
        val high = settings.voice.first()
        assertEquals(2.0f, high.speed)
        assertEquals(0.5, high.silenceSec, 0.0)
        assertEquals(1f, high.tones.feedbackVolume)
        assertEquals(0f, high.tones.toolVolume)
        settings.setVoiceSpeed(0.1f)
        settings.setSilence(9.0)
        val low = settings.voice.first()
        assertEquals(0.5f, low.speed)
        assertEquals(3.0, low.silenceSec, 0.0)
    }

    @Test
    fun bothVoicesSurviveUpgradeAndLanguageChanges() = runTest(UnconfinedTestDispatcher()) {
        val file = File(folder.root, "settings.preferences_pb")
        val scope = CoroutineScope(Job() + UnconfinedTestDispatcher(testScheduler))
        val store = PreferenceDataStoreFactory.create(scope = scope, produceFile = { file })
        store.edit {
            it[stringPreferencesKey("voice_language")] = "es-ES"
            it[stringPreferencesKey("voice_id")] = "general"
            it[stringPreferencesKey("voice_koe_id")] = "koe"
        }
        val original = AppSettings(store)
        assertEquals("general", original.voice.first().voiceId)
        original.setVoiceLanguage("es-MX")
        assertEquals(VoicePreferences(languageTag = "es-MX"), original.voice.first())
        original.setVoiceId("mx")
        original.setKoeVoiceId("mx-koe")
        scope.coroutineContext.job.cancelAndJoin()
        val reopened = settings(backgroundScope, file)
        reopened.setVoiceLanguage("es-ES")
        assertEquals("general", reopened.voice.first().voiceId)
        assertEquals("koe", reopened.voice.first().koeVoiceId)
        reopened.setKoeVoiceId(null)
        reopened.setVoiceLanguage("es-MX")
        assertEquals("mx", reopened.voice.first().voiceId)
        assertEquals("mx-koe", reopened.voice.first().koeVoiceId)
    }

    @Test
    fun voiceReadsEveryChangeWithoutRestarting() = runTest(UnconfinedTestDispatcher()) {
        val settings = settings(backgroundScope, File(folder.root, "settings.preferences_pb"))
        val preferences = settings.voice.stateIn(backgroundScope, SharingStarted.Eagerly, VoicePreferences())
        val reader = VoiceSettingsReader(preferences, defaultLocale = { Locale.US })
        val before = reader.current()
        assertEquals(Locale.US, before.locale)
        assertEquals(RecognizerChoice.System, before.recognizer)
        assertTrue("yes" in before.permissionPhrases)
        // The same object while nothing changes: read at every frame or sentence, it costs nothing.
        assertSame(before, reader.current())

        settings.setVoiceLanguage("es-ES")
        settings.setVoiceSpeed(1.5f)
        settings.setSilence(2.0)
        settings.setTonesEnabled(false)
        settings.setStopOnHeadphonesLost(false)
        settings.setRecognizer(RecognizerChoice.Parakeet)
        val after = reader.current()
        assertEquals(Locale.forLanguageTag("es-ES"), after.locale)
        assertEquals(Locale.forLanguageTag("es-ES"), after.speech.locale)
        assertEquals(1.5f, after.speech.speed)
        assertEquals(2.0, after.userSilenceSec, 0.0)
        assertFalse(after.tones.enabled)
        assertFalse(after.stopVoiceOnHeadphonesLost)
        assertEquals(RecognizerChoice.Parakeet, after.recognizer)
        assertTrue("sí" in after.permissionPhrases)
        assertEquals(Locale.forLanguageTag("es-ES"), reader.locale())
    }

    @Test
    fun unknownValueFallsBackToDark() {
        assertEquals(Appearance.Dark, Appearance.fromKey("sepia"))
        assertEquals(Appearance.Dark, Appearance.fromKey(null))
        assertEquals(Appearance.Light, Appearance.fromKey("light"))
        assertEquals(Appearance.Dark, Appearance.fromKey("dark"))
    }

    @Test
    fun `the app's theme is its resources' night mode, the system's only while it follows the system`() {
        // So a -night drawable follows the theme on screen: the app dark on a light system, and the reverse.
        assertEquals(UiModeManager.MODE_NIGHT_YES, Appearance.Dark.nightMode)
        assertEquals(UiModeManager.MODE_NIGHT_NO, Appearance.Light.nightMode)
        assertEquals(UiModeManager.MODE_NIGHT_AUTO, Appearance.System.nightMode)
    }
}
