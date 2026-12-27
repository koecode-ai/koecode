// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.FakeHosts
import ai.koecode.android.FakeHostsRule
import ai.koecode.android.UiWaits
import ai.koecode.android.appGraph
import ai.koecode.android.connection.ConnectionLifecycle
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.voice.showsControls
import ai.koecode.android.notifications.NotificationChannels
import ai.koecode.testing.control.pollUntil
import ai.koecode.state.EngineStatus
import ai.koecode.state.chat.ChatEntry
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.VoiceBarTestTags
import ai.koecode.voice.fsm.VoiceState
import android.Manifest
import android.app.NotificationManager
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * Voice mode with the screen off, on the emulator against the fake hosts: with voice on,
 * the app leaves the screen (its only activity stopped, as when the screen locks) for longer than the 30 s
 * after which the connections would close; the turn sent meanwhile goes on (the voice service and the
 * connection stay), and back on the chat the reply is there and voice still runs. Voice is turned on with the
 * wave button; skipped (assume) when it cannot start on this device. The real lock screen needs a real phone.
 */
@RunWith(Parameterized::class)
class VoiceScreenOffUiTest(private val pair: FakeHosts.HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair, setUp = {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        instrumentation.uiAutomation.grantRuntimePermission(instrumentation.targetContext.packageName, Manifest.permission.RECORD_AUDIO)
    })
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    @After
    fun voiceOff() {
        graph.voice.modeIfBuilt?.deactivate()
        pollUntil("voice off", VOICE_TIMEOUT_MS, 200) { !graph.voice.ui.value.running }
    }

    @Test
    fun withTheScreenOffTheTurnGoesOnAndTheChatShowsItOnReturn() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(koecode)))

        // Voice on from the bar.
        compose.onNode(page and hasTestTag(VoiceBarTestTags.WAVE)).performClick()
        pollUntil("voice on", VOICE_TIMEOUT_MS, 200) { graph.voice.ui.value.let { it.showsControls || it.state == VoiceState.Error } }
        assumeTrue("voice could not start here: ${graph.voice.ui.value.error}", graph.voice.ui.value.state != VoiceState.Error)
        ui.waitFor(page and hasTestTag(VoiceBarTestTags.FINISH))
        assertTrue("no voice notification", voiceNotificationShown())

        // The screen goes off; a turn is sent meanwhile.
        app.activity!!.moveToState(Lifecycle.State.CREATED)
        pollUntil("the app in the background", VOICE_TIMEOUT_MS, 200) { !graph.foreground.isForeground.value }
        val left = System.currentTimeMillis()
        val prompt = "Hola con la pantalla apagada"
        assertTrue("not sent", graph.dispatcher.send(koecode, prompt) != null)

        // The reply arrives with no chat on screen, and past the grace the connection and voice are still there.
        pollUntil("the reply", VOICE_TIMEOUT_MS, 200) {
            graph.client.state.value.chat(koecode).entries.any { it is ChatEntry.Assistant && prompt in it.text }
        }
        while (System.currentTimeMillis() - left < ConnectionLifecycle.GRACE_MS + MARGIN_MS) {
            assertEquals(EngineStatus.Connected, FakeHosts.status(graph, koecode.engineId))
            assertTrue("voice stopped in the background", graph.voice.ui.value.running)
            Thread.sleep(1_000)
        }
        assertTrue("the voice notification went away", voiceNotificationShown())
        assertEquals(koecode, graph.voice.ui.value.session)

        // Back on the chat: the reply is shown and voice still runs; «Terminar» ends it.
        app.activity!!.moveToState(Lifecycle.State.RESUMED)
        ui.waitFor(page and hasText(prompt))
        ui.waitFor(page and hasText("Recibido: $prompt. Hecho.", substring = true))
        compose.onNode(page and hasTestTag(VoiceBarTestTags.FINISH)).performClick()
        pollUntil("voice off", VOICE_TIMEOUT_MS, 200) { !graph.voice.ui.value.running }
        ui.waitFor(page and hasTestTag(VoiceBarTestTags.WAVE))
    }

    /** The voice service's notification is up. */
    private fun voiceNotificationShown(): Boolean =
        context.getSystemService(NotificationManager::class.java).activeNotifications.any {
            it.notification.channelId == NotificationChannels.VOICE &&
                it.notification.extras.getCharSequence("android.title") != null
        }

    companion object {
        private const val VOICE_TIMEOUT_MS = 20_000L
        private const val MARGIN_MS = 5_000L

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
