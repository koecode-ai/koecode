// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.FakeHosts
import ai.koecode.android.FakeHostsRule
import ai.koecode.android.UiWaits
import ai.koecode.android.allowNotifications
import ai.koecode.android.appGraph
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.voice.showsControls
import ai.koecode.android.notifications.NotificationChannels
import ai.koecode.testing.control.pollUntil
import ai.koecode.koewire.KoeValue
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.VoiceBarTestTags
import ai.koecode.voice.audio.AudioFeed
import ai.koecode.voice.audio.Wav
import ai.koecode.voice.fsm.VoiceState
import android.Manifest
import android.app.ActivityManager
import android.app.Notification
import android.app.NotificationManager
import android.media.AudioManager
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Collections
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * Voice mode on the emulator against the fake engine. Voice is turned on from the chat's wave button, in
 * Spanish; what is «said» comes from the WAVs of `androidTest/assets/voice` (Piper's davefx voice, 16 kHz mono,
 * scripts/voice/generate_audio.py), queued into the live capture with [AudioFeed] in place of the microphone's
 * frames: the recorder, the route, Silero VAD, the recognizer, the TTS and the service are the real ones.
 *
 * - The dictated turn: the host gets `session.send` with `voice`, its fixed answer is read
 *   to the end and voice listens again.
 * - A permission answered by voice («Sí, adelante») and one answered by touch with voice on.
 * - The service's notification and its buttons; «Finalizar» stops the service and lets go of the mic.
 * - Another device's `voice.handoff request` stops the phone's voice, which answers `response`.
 *
 * What needs the recognizer is skipped (assume) when none can transcribe es-ES here: the system's needs its
 * language pack, Parakeet its model.
 */
@RunWith(Parameterized::class)
class VoiceModeUiTest(private val pair: FakeHosts.HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair, setUp = {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        instrumentation.uiAutomation.grantRuntimePermission(instrumentation.targetContext.packageName, Manifest.permission.RECORD_AUDIO)
        allowNotifications()
        val graph = instrumentation.targetContext.appGraph
        runBlocking { graph.settings.setVoiceLanguage(SPANISH) }
        graph.voice.audio.routes.feed = feed
    })
    private val ui = UiWaits(compose, VOICE_TIMEOUT_MS)

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph
    private val feed = AudioFeed()

    /** Every state voice mode published since [recordStates], in order. */
    private val states: MutableList<VoiceState> = Collections.synchronizedList(mutableListOf())
    private val recorder = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @After
    fun voiceOff() {
        recorder.cancel()
        graph.voice.modeIfBuilt?.deactivate()
        pollUntil("voice off", VOICE_TIMEOUT_MS, 200) { !graph.voice.ui.value.running }
        graph.voice.audio.routes.feed = null
        runBlocking { graph.settings.setVoiceLanguage(null) }
    }

    // --- The dictated turn -----------------------------------------------------------------------------

    @Test
    fun aDictatedTurnIsSentWithVoiceItsAnswerIsReadAndVoiceListensAgain() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        voiceOn(koecode)
        assumeRecognizer()
        listening(VoiceState.ListeningReady)
        val before = prompts(koecode).size
        recordStates()

        say(COMMIT_WAV)

        // The host gets the dictated prompt, marked as voice in the voice's language.
        pollUntil("the dictated prompt on the host", VOICE_TIMEOUT_MS, 200) { prompts(koecode).size > before }
        val prompt = prompts(koecode).last()
        assertEquals(KoeValue.Bool(true), prompt["voice"])
        assertEquals(KoeValue.Str(SPANISH), prompt["language"])
        val text = prompt["text"]?.asString.orEmpty()
        assertTrue("«$text»", "cambios" in text.lowercase())

        // Its answer arrives and is read to the end; then voice listens again.
        pollUntil("the answer", VOICE_TIMEOUT_MS, 200) {
            graph.client.state.value.chat(koecode).entries.any { it is ChatEntry.Assistant && "Recibido" in it.text && "cambios" in it.text }
        }
        pollUntil("the answer read and voice listening again", VOICE_TIMEOUT_MS, 200) {
            val seen = states.toList()
            val spoke = seen.indexOf(VoiceState.Speaking)
            spoke >= 0 && seen.drop(spoke).contains(VoiceState.ListeningReady) && graph.voice.ui.value.state == VoiceState.ListeningReady
        }
        val seen = states.toList()
        assertTrue("$seen", seen.indexOf(VoiceState.WaitingForAgent) in 0 until seen.indexOf(VoiceState.Speaking))
        assertEquals(koecode, graph.voice.ui.value.session)
    }

    // --- Permissions ----------------------------------------------------------------------------------

    @Test
    fun aPermissionIsAnsweredByVoice() {
        val api = FakeHosts.ref(graph, app.hosts.first.id, "api")
        val page = voiceOn(api, fromInbox = true)
        assumeRecognizer()
        // Voice reads the permission waiting, then waits for the answer.
        listening(VoiceState.AwaitingPermission)

        say(YES_WAV)

        pollUntil("the permission answered", VOICE_TIMEOUT_MS, 200) { pendingPermission(api) == null }
        ui.waitUntilGone(page and hasTestTag(ChatTestTags.PERMISSION_CARD))
        pollUntil("the agent's answer", VOICE_TIMEOUT_MS, 200) {
            graph.client.state.value.chat(api).entries.any { it is ChatEntry.Assistant && "Hecho" in it.text }
        }
        assertTrue(graph.voice.ui.value.isActive)
    }

    @Test
    fun aPermissionIsAnsweredByTouchWithVoiceOn() {
        val api = FakeHosts.ref(graph, app.hosts.first.id, "api")
        val page = voiceOn(api, fromInbox = true)
        pollUntil("voice waiting for the answer", VOICE_TIMEOUT_MS, 200) { graph.voice.ui.value.state == VoiceState.AwaitingPermission }

        compose.onNode(page and hasTestTag(ChatTestTags.ALLOW)).performClick()

        pollUntil("the permission answered", VOICE_TIMEOUT_MS, 200) { pendingPermission(api) == null }
        ui.waitUntilGone(page and hasTestTag(ChatTestTags.PERMISSION_CARD))
        // The machine heard the answer: it no longer waits for one, and voice is still on.
        pollUntil("voice past the permission", VOICE_TIMEOUT_MS, 200) {
            graph.voice.ui.value.state.let { it != VoiceState.AwaitingPermission && it.isActive }
        }
    }

    // --- The service -----------------------------------------------------------------------------------

    @Test
    fun theNotificationHasItsButtonsAndFinishStopsTheServiceAndLetsGoOfTheMic() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        val page = voiceOn(koecode)
        pollUntil("voice listening", VOICE_TIMEOUT_MS, 200) { graph.voice.ui.value.state == VoiceState.ListeningReady }

        // The service runs in the foreground with the mic open, and its notification says the session and the state.
        pollUntil("the voice service in the foreground", VOICE_TIMEOUT_MS, 200) { voiceServiceRunning() }
        pollUntil("the mic recording", VOICE_TIMEOUT_MS, 200) { recording() }
        pollUntil("the notification with «Silenciar» and «Finalizar»", VOICE_TIMEOUT_MS, 200) {
            actionsOf(voiceNotification()) == labels(VoiceNotificationAction.Mute, VoiceNotificationAction.Finish)
        }
        val notification = voiceNotification()!!
        assertEquals("koecode", notification.extras.getCharSequence(Notification.EXTRA_TITLE)?.toString())
        assertEquals(
            context.getString(VoiceState.ListeningReady.labelRes()),
            notification.extras.getCharSequence(Notification.EXTRA_TEXT)?.toString(),
        )
        assertNotNull("tapping it opens the chat", notification.contentIntent)

        // «Silenciar micrófono» mutes it, and the button becomes «Activar micrófono», which unmutes it.
        tapAction(VoiceNotificationAction.Mute)
        pollUntil("the mic muted", VOICE_TIMEOUT_MS, 200) { graph.voice.ui.value.micMuted }
        pollUntil("«Activar micrófono»", VOICE_TIMEOUT_MS, 200) {
            actionsOf(voiceNotification()) == labels(VoiceNotificationAction.Unmute, VoiceNotificationAction.Finish)
        }
        tapAction(VoiceNotificationAction.Unmute)
        pollUntil("the mic unmuted", VOICE_TIMEOUT_MS, 200) { !graph.voice.ui.value.micMuted }

        // «Finalizar»: voice off, the service gone and the mic released; the bar shows the wave button again.
        tapAction(VoiceNotificationAction.Finish)
        pollUntil("voice off", VOICE_TIMEOUT_MS, 200) { !graph.voice.ui.value.running }
        pollUntil("the voice service stopped", VOICE_TIMEOUT_MS, 200) { !voiceServiceRunning() }
        pollUntil("the mic released", VOICE_TIMEOUT_MS, 200) { !recording() }
        ui.waitFor(page and hasTestTag(VoiceBarTestTags.WAVE))
    }

    // --- The handoff -----------------------------------------------------------------------------------

    @Test
    fun anotherDevicesRequestStopsThePhonesVoiceWhichAnswersResponse() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        val page = voiceOn(koecode)
        pollUntil("voice on", VOICE_TIMEOUT_MS, 200) { graph.voice.ui.value.isActive && !graph.voice.ui.value.claiming }

        assertEquals("response", pair!!.first.control.requestVoice())

        pollUntil("voice off", VOICE_TIMEOUT_MS, 200) { !graph.voice.ui.value.running }
        assertFalse(graph.voice.ui.value.isActive)
        ui.waitFor(page and hasTestTag(VoiceBarTestTags.WAVE))
        pollUntil("the mic released", VOICE_TIMEOUT_MS, 200) { !recording() }
    }

    // --- Helpers ---------------------------------------------------------------------------------------

    /**
     * Opens [ref]'s chat from its project (or «Te necesitan», [fromInbox]) and turns voice on with its wave
     * button; returns the chat page. Skipped when voice cannot start on this device.
     */
    private fun voiceOn(ref: SessionRef, fromInbox: Boolean = false): SemanticsMatcher {
        if (fromInbox) ui.openFromInbox(ref) else ui.openSession(ref)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(ref)))
        compose.onNode(page and hasTestTag(VoiceBarTestTags.WAVE)).performClick()
        pollUntil("voice on", VOICE_TIMEOUT_MS, 200) { graph.voice.ui.value.let { it.showsControls || it.state == VoiceState.Error } }
        assumeTrue("voice could not start here: ${graph.voice.ui.value.error}", graph.voice.ui.value.state != VoiceState.Error)
        ui.waitFor(page and hasTestTag(VoiceBarTestTags.FINISH))
        assertEquals(ref, graph.voice.ui.value.session)
        return page
    }

    /** Skips the test when no recognizer can transcribe the voice's language here. */
    private fun assumeRecognizer() {
        pollUntil("the recognizer picked", VOICE_TIMEOUT_MS, 200) { graph.voice.ui.value.recognizer != null }
        val selection = graph.voice.ui.value.recognizer!!
        assumeTrue("no recognizer for $SPANISH here: ${selection.resolution}", selection.recognizer != null)
    }

    /** Waits until voice is in [state] with the VAD hearing (no tone nor reply sounding, their margin past). */
    private fun listening(state: VoiceState) {
        pollUntil("voice in $state, hearing", VOICE_TIMEOUT_MS, 100) {
            graph.voice.ui.value.state == state && !graph.voice.audio.gate.isPaused()
        }
        Thread.sleep(SETTLE_MS)
    }

    /** Records voice mode's states from now on into [states]. */
    private fun recordStates() {
        recorder.launch { graph.voice.ui.collect { states += it.state } }
    }

    /** «Says» the WAV [asset] into the microphone and waits until it was all heard. */
    private fun say(asset: String) {
        val samples = instrumentation.context.assets.open("$ASSETS/$asset").use { Wav.read(it.readBytes()) }.samples
        feed.push(samples)
        pollUntil("$asset heard", VOICE_TIMEOUT_MS, 100) { feed.pendingFrames == 0 }
    }

    /** The prompts the host of [ref] received for it. */
    private fun prompts(ref: SessionRef): List<Map<String, KoeValue>> =
        pair!!.first.control.prompts().filter { it["session_id"]?.asString.equals(ref.sessionId, ignoreCase = true) }

    private fun pendingPermission(ref: SessionRef) = graph.client.state.value.session(ref)?.pendingPermission

    private fun voiceNotification(): Notification? =
        context.getSystemService(NotificationManager::class.java).activeNotifications
            .map { it.notification }
            .firstOrNull { it.channelId == NotificationChannels.VOICE }

    private fun actionsOf(notification: Notification?): List<String>? = notification?.actions?.map { it.title.toString() }

    private fun labels(vararg actions: VoiceNotificationAction): List<String> = actions.map { context.getString(it.label) }

    /** Taps [action]'s button on the voice notification. */
    private fun tapAction(action: VoiceNotificationAction) {
        val label = context.getString(action.label)
        val button = voiceNotification()?.actions?.firstOrNull { it.title.toString() == label }
        assertNotNull("no «$label» on the voice notification", button)
        button!!.actionIntent.send()
    }

    @Suppress("DEPRECATION") // getRunningServices still lists the app's own services.
    private fun voiceServiceRunning(): Boolean =
        context.getSystemService(ActivityManager::class.java).getRunningServices(Int.MAX_VALUE)
            .any { it.service.className == VoiceService::class.java.name && it.foreground }

    /** Some recording is active: on the emulator, only ours. */
    private fun recording(): Boolean = context.getSystemService(AudioManager::class.java).activeRecordingConfigurations.isNotEmpty()

    companion object {
        private const val VOICE_TIMEOUT_MS = 45_000L

        /** After the VAD opens, so the WAV's first frames are not cut by its warm-up. */
        private const val SETTLE_MS = 300L

        private const val SPANISH = "es-ES"
        private const val ASSETS = "voice"

        /** «haz commit de los cambios». */
        private const val COMMIT_WAV = "p02_davefx.wav"

        /** «sí, adelante». */
        private const val YES_WAV = "p31_davefx.wav"

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<FakeHosts.HostPair?> = FakeHosts.parameters()

        @JvmStatic
        @AfterClass
        fun unpairAll() {
            FakeHosts.unpairAll(InstrumentationRegistry.getInstrumentation().targetContext.appGraph)
        }
    }
}
