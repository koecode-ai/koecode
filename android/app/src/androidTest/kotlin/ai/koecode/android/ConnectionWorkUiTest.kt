// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.chat.*
import ai.koecode.android.feature.common.*
import ai.koecode.android.feature.sessions.*
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ProtocolSide
import ai.koecode.connection.engine.*
import ai.koecode.koewire.SessionRole
import ai.koecode.state.*
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import android.content.res.Configuration
import android.os.SystemClock
import android.view.InputDevice
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.View
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.*
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.onEach
import org.junit.*
import org.junit.Assert.*
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/** Production views, a snapshot of the demo engines and deterministic connection signals. */
@RunWith(Parameterized::class)
class ConnectionWorkUiTest(private val pair: FakeHosts.HostPair?) {
    @get:Rule(order = 0) val compose = createComposeRule()
    @get:Rule(order = 1) val app = FakeHostsRule(pair, launch = false)
    @get:Rule val locale: org.junit.rules.TestRule = ConnectionCaptureLocale()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val graph = context.appGraph
    private val resources = context.createConfigurationContext(Configuration(context.resources.configuration).apply {
        setLocale(Locale.forLanguageTag("es"))
    }).resources
    private val ui = UiWaits(compose)

    private fun AccessibilityNodeInfo.nodes(): Sequence<AccessibilityNodeInfo> = sequence {
        yield(this@nodes)
        for (i in 0 until childCount) getChild(i)?.let { yieldAll(it.nodes()) }
    }

    private fun outside() {
        val now = SystemClock.uptimeMillis()
        for (action in listOf(MotionEvent.ACTION_DOWN, MotionEvent.ACTION_UP)) {
            val event = MotionEvent.obtain(now, now + action, action, 32f, context.resources.displayMetrics.heightPixels * 0.8f, 0)
            event.source = InputDevice.SOURCE_TOUCHSCREEN
            instrumentation.sendPointerSync(event)
            event.recycle()
        }
    }

    @Test fun emptyListAndFirstAttempt() {
        val target = graph.client.state.value.engines.first()
        val client = MutableStateFlow(ClientState(listOf(target.copy(
            state = EngineState(target.engineId), notice = ConnectionNotice.Connecting, status = EngineStatus.Connecting,
        ))))
        compose.setContent {
            KoeCodeTheme(darkTheme = false) {
                val model = viewModel { SessionsViewModel(client, SessionActions.of(graph.dispatcher), graph.settings) }
                SessionsScreen(model, { _, _, _ -> }, {}, {}, {}, {}, { _, _ -> }, { _, _ -> })
            }
        }
        ui.waitForTag(SessionsTestTags.engine(target.engineId))
        compose.onAllNodesWithText(target.name).assertCountEquals(2)
        ui.waitForTag(SessionsTestTags.ENGINE_DETAILS)
        client.value = ClientState()
        ui.waitForTag(SessionsTestTags.PAIR)
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_DETAILS))
    }

    @Test fun reducedMotionKeepsAPartialArcStill() {
        compose.setContent {
            KoeCodeTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize().background(Color.White), contentAlignment = Alignment.Center) {
                    AttemptArc(Modifier.size(38.dp).testTag("still"), moving = false)
                }
            }
        }
        fun pixels() = compose.onNodeWithTag("still").captureToImage().asAndroidBitmap()
        // Sample the centreline of the stroke, away from antialiased edges.
        fun darkSegments(): List<Int> {
            val image = pixels()
            val mid = image.width / 2f
            val radius = mid * 36 / 38
            return (0 until 36).filter { index ->
                val angle = Math.toRadians(index * 10.0 - 90)
                val x = (mid + radius * kotlin.math.cos(angle)).toInt()
                val y = (mid + radius * kotlin.math.sin(angle)).toInt()
                android.graphics.Color.red(image.getPixel(x, y)) < 200
            }
        }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(300)
        val arc = darkSegments()
        assertTrue("38 percent arc: $arc", arc.size in 13..16)
        compose.mainClock.advanceTimeBy(600)
        assertEquals(arc, darkSegments())
    }

    /** The same checks exercise the compact list header, the project icon and the fox. */
    @Test fun session() = sequence("session")
    @Test fun koe() = sequence("koe")
    @Test fun list() = sequence("list")

    private fun sequence(destination: String) {
        val id = app.hosts.first.id
        val ref = FakeHosts.ref(graph, id, "koecode")
        val chat = destination != "list"
        kotlinx.coroutines.runBlocking { graph.dispatcher.openChat(ref) }
        compose.waitUntil(5_000) { graph.client.state.value.chat(ref).entries.isNotEmpty() }
        val initial = graph.client.state.value
        val engine = checkNotNull(initial.engine(id))
        val session = checkNotNull(initial.session(ref))
        val subject = if (destination == "koe") session.copy(name = "Koe", role = SessionRole.Orchestrator)
            else session.copy(name = "KoeCode · Mejoras de la conversación y del proyecto")
        val base = engine.copy(state = engine.state.copy(sessions = engine.state.sessions + (session.id to subject)))
        val client = MutableStateFlow(initial)
        val presentation = ConnectionPresentation()
        val emitted = mutableListOf<ConnectionNotice>()
        val changes = presentation.changes.onEach { emitted.add(it) }
        val retry = mutableListOf<String>()
        val pairAgain = mutableListOf<String>()
        val details = mutableListOf<String>()
        var dark by mutableStateOf(false)
        lateinit var input: androidx.compose.ui.input.InputModeManager
        compose.setContent {
            input = androidx.compose.ui.platform.LocalInputModeManager.current
            CompositionLocalProvider(LocalResources provides resources) {
                ConnectionCaptureBars(dark)
                KoeCodeTheme(darkTheme = dark) {
                    Box {
                        if (chat) {
                            val model = viewModel { ChatViewModel(client, ChatActions.of(graph.dispatcher), ref) }
                            ChatScreen(model, {}, onRetryEngine = { retry.add(it) }, onRepair = { pairAgain.add(it) }, onEngineDetails = { details.add(it) })
                        } else {
                            val model = viewModel { SessionsViewModel(client, SessionActions.of(graph.dispatcher), graph.settings, retryEngine = { retry.add(it) }) }
                            SessionsScreen(model, { _, _, _ -> }, {}, { pairAgain.add(it) }, {}, { details.add(it) }, { _, _ -> }, { _, _ -> })
                        }
                        ConnectionRegion(id, changes) { engine.name }
                    }
                }
            }
        }
        instrumentation.uiAutomation.rootInActiveWindow
        compose.waitForIdle()
        fun show(signal: ConnectionState) {
            compose.runOnIdle {
                presentation.accept(signal)
                val notice = presentation.notice.value
                val status = when (notice) {
                    is ConnectionNotice.Failed -> EngineStatus.Unreachable
                    ConnectionNotice.Connected -> EngineStatus.Connected
                    ConnectionNotice.Reconnecting -> EngineStatus.Reconnecting
                    else -> EngineStatus.Connecting
                }
                client.value = initial.copy(engines = listOf(base.copy(notice = notice, host = signal, status = status), initial.engines.last()))
            }
            compose.waitForIdle()
        }
        fun capture(stage: String) {
            if (!connectionShots) return
            for (theme in listOf("light", "dark")) {
                dark = theme == "dark"
                compose.waitForIdle()
                Thread.sleep(400)
                val file = "/sdcard/Download/connection-$destination-$stage-$theme.png"
                instrumentation.uiAutomation.executeShellCommand("screencap -p $file").use {
                    android.os.ParcelFileDescriptor.AutoCloseInputStream(it).readBytes()
                }
            }
        }
        val trigger = if (chat) "sessionAvatar" else SessionsTestTags.engine(id)
        val polite = SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, LiveRegionMode.Polite)
        val button = SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button)
        fun checkChange(count: Int, title: Int, failed: Boolean = false, detail: Int? = null) {
            val reason = if (detail == null) resources.getString(title)
                else resources.getString(R.string.engine_notice_detail, resources.getString(title), resources.getString(detail))
            val status = if (failed) resources.getString(R.string.engine_notice_failed, reason) else reason
            val label = resources.getString(R.string.engine_status_label, engine.name, status)
            ui.waitFor(polite and hasContentDescription(label))
            compose.onAllNodes(polite).assertCountEquals(1)
            assertEquals(count, emitted.size)
            if (count == 1) {
                compose.waitUntil(5_000) {
                    val nodes = instrumentation.uiAutomation.rootInActiveWindow?.nodes()?.toList().orEmpty()
                    nodes.any { it.contentDescription?.toString() == label && it.isClickable && it.className == "android.widget.Button" } &&
                        nodes.count { it.liveRegion == View.ACCESSIBILITY_LIVE_REGION_POLITE && it.contentDescription?.toString() == label } == 1
                }
            }
            if (title != R.string.connected) {
                ui.waitFor(hasTestTag(trigger) and button and hasClickAction() and hasContentDescription(label))
            }
        }
        val connecting = ConnectionState.Connecting(ConnectionRoute.Host("demo"))
        val failure = ConnectionState.Unreachable(ConnectionError.Unreachable(), 2_000)
        show(connecting)
        checkChange(1, R.string.engine_notice_connecting)
        if (chat) {
            ui.waitFor(hasText("Arregla el test de a.go"))
            val target = compose.onNodeWithTag(trigger).assertWidthIsEqualTo(48.dp).assertHeightIsEqualTo(48.dp)
            compose.onNodeWithTag("sessionRing", true).assertWidthIsEqualTo(38.dp).assertHeightIsEqualTo(38.dp)
            if (destination == "koe") compose.onNodeWithTag(ChatTestTags.KOE_FOX, true).assertExists()
            if (destination == "session") {
                val menu = compose.onNodeWithTag(ChatTestTags.MORE)
                assertTrue(target.fetchSemanticsNode().boundsInRoot.right <= menu.fetchSemanticsNode().boundsInRoot.left)
                menu.performClick()
                compose.onNodeWithTag(SessionsTestTags.ENGINE_DETAILS).assertDoesNotExist()
                instrumentation.sendKeyDownUpSync(KeyEvent.KEYCODE_BACK)
            }
        }
        capture("initial")
        ui.tap(trigger)
        ui.waitForTag(SessionsTestTags.ENGINE_DETAILS)
        compose.onNodeWithText(resources.getString(R.string.engine_notice_connecting)).assertIsDisplayed()
        capture("initial-open")
        outside()
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_DETAILS))
        compose.runOnIdle { input.requestInputMode(androidx.compose.ui.input.InputMode.Keyboard) }
        compose.onNodeWithTag(trigger).requestFocus().assertIsFocused().performKeyInput { pressKey(Key.Enter) }
        ui.waitFor(hasText(resources.getString(R.string.engine_notice_queue)))
        compose.onNodeWithText(resources.getString(R.string.retry)).assertDoesNotExist()
        show(failure)
        checkChange(2, R.string.host_status_unreachable, true)
        ui.waitFor(hasText(resources.getString(R.string.engine_remedy_unreachable)))
        repeat(2) {
            show(connecting)
            show(failure)
            checkChange(2, R.string.host_status_unreachable, true)
        }
        capture("failure")
        val anchor = compose.onNodeWithTag(trigger).fetchSemanticsNode()
        val action = compose.onNodeWithTag(SessionsTestTags.ENGINE_DETAILS).assertHasClickAction().fetchSemanticsNode()
        assertTrue("actions below the anchor", action.positionOnScreen.y > anchor.positionOnScreen.y)
        instrumentation.sendKeyDownUpSync(KeyEvent.KEYCODE_BACK)
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_DETAILS))
        checkChange(2, R.string.host_status_unreachable, true)
        capture("failure-closed")
        ui.tap(trigger)
        ui.waitForTag(SessionsTestTags.ENGINE_DETAILS)
        compose.onNodeWithText(resources.getString(R.string.retry)).performClick()
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_DETAILS))
        assertEquals(listOf(id), retry)
        ui.tap(trigger)
        ui.waitForTag(SessionsTestTags.ENGINE_DETAILS)
        show(engine.host)
        checkChange(3, R.string.connected)
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_DETAILS))
        if (chat) {
            compose.onNodeWithTag(trigger).assertHasNoClickAction()
            ui.waitFor(hasText("Arregla el test de a.go"))
        }
        capture("back")
        show(connecting)
        checkChange(4, R.string.engine_notice_reconnecting)
        capture("returning")
        ui.tap(trigger)
        ui.waitForTag(SessionsTestTags.ENGINE_DETAILS)
        capture("returning-open")
        show(ConnectionState.Disconnected(ConnectionError.PinRejected(null)))
        checkChange(5, R.string.host_status_repair_needed, true, R.string.host_status_certificate_rejected)
        compose.onNodeWithText(resources.getString(R.string.host_repair_action)).performClick()
        assertEquals(listOf(id), pairAgain)
        show(ConnectionState.Incompatible(ConnectionError.ProtocolIncompatible("", ProtocolSide.Engine)))
        checkChange(6, R.string.host_status_mac_needs_update, true)
        ui.tap(trigger)
        ui.waitFor(hasText(resources.getString(R.string.retry)))
        show(ConnectionState.Incompatible(ConnectionError.ProtocolIncompatible("", ProtocolSide.App)))
        checkChange(7, R.string.host_status_update_koecode, true)
        ui.waitFor(hasText(resources.getString(R.string.update)))
        assertEquals(context.packageName, updateIntent(context.packageName).data?.getQueryParameter("id"))
        ui.tap(SessionsTestTags.ENGINE_DETAILS)
        assertEquals(listOf(id), details)
    }

    companion object {
        @JvmStatic @Parameterized.Parameters(name = "{0}") fun hosts() = FakeHosts.parameters()
        @JvmStatic @AfterClass fun clean() = FakeHosts.unpairAll(InstrumentationRegistry.getInstrumentation().targetContext.appGraph)
    }
}
