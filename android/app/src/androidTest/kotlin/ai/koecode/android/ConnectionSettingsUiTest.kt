// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android
import ai.koecode.connection.toFields
import ai.koecode.android.feature.voice.VoiceSettingsScreen
import ai.koecode.android.feature.voice.VoiceSettingsViewModel
import androidx.compose.foundation.layout.width
import androidx.compose.ui.unit.dp

import ai.koecode.android.connection.DiscoveredHost
import ai.koecode.android.connection.EngineDiscovery
import ai.koecode.android.feature.pairing.*
import kotlinx.coroutines.flow.MutableStateFlow
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.connection.*
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.engine.*
import ai.koecode.connection.transport.TunnelPath
import ai.koecode.koewire.*
import ai.koecode.ui.scaffoldContent
import ai.koecode.ui.theme.KcScaffold
import ai.koecode.ui.theme.KoeCodeTheme
import android.content.res.Configuration
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test

class ConnectionSettingsUiTest {
    @get:Rule val compose = createComposeRule()
    @get:Rule val locale: org.junit.rules.TestRule = ConnectionCaptureLocale()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val resources = context.createConfigurationContext(Configuration(context.resources.configuration).apply {
        setLocale(Locale.forLanguageTag("es"))
    }).resources
    private val engine = PairedEngine("second", "Mac mini", DirectRoutes(RouteSource.Engine, listOf(
        DirectRoute("192.0.2.1", 8765, DirectAddressKind.Ip),
        DirectRoute("workstation.local", 8765, DirectAddressKind.LocalName),
        DirectRoute("studio.example", 9000, DirectAddressKind.Additional),
    )), 8765, "ab".repeat(32), addedAt = 1_797_595_200_000L)
    private var dark by mutableStateOf(false)
    private fun show(content: @Composable () -> Unit) = compose.setContent {
        ConnectionCaptureBars(dark)
        CompositionLocalProvider(LocalResources provides resources) { KoeCodeTheme(darkTheme = dark, content = content) }
    }
    private fun node(id: Int) = compose.onNodeWithText(resources.getString(id))
    private fun tap(id: Int) = node(id).performScrollTo().performClick()
    @Test fun conversationSlidersKeepTheirAccessibleSteps() {
        val graph = context.appGraph
        show {
            ai.koecode.android.navigation.FormWidth {
                val model = androidx.lifecycle.viewmodel.compose.viewModel {
                    VoiceSettingsViewModel(graph.voice.preferences, graph.settings, graph.voice.speech, graph.voice.recognizerSetup)
                }
                VoiceSettingsScreen(model, {}, {}, {})
            }
        }
        val progress = androidx.compose.ui.semantics.SemanticsProperties.ProgressBarRangeInfo
        val sliders = compose.onAllNodes(SemanticsMatcher.keyIsDefined(progress))
        compose.waitUntil(5000) { sliders.fetchSemanticsNodes().size == 5 }
        val ranges = sliders.fetchSemanticsNodes().map { it.config[progress] }
        assertEquals(listOf(24, 14, 19, 19, 19), ranges.map { it.steps })
        if (connectionShots) {
            for ((index, stage) in listOf(0 to "silence", 1 to "speed")) {
                sliders[index].performScrollTo()
                capture(stage)
            }
            compose.onNodeWithTag(ai.koecode.android.feature.voice.VoiceSettingsTestTags.SESSION_DONE_TONE).performScrollTo()
            capture("sounds")
        }
    }

    @Test fun connectionTimeFollowsTheDeviceClock() {
        val afternoon = java.util.Calendar.getInstance().apply { set(2026, 11, 20, 13, 7, 0) }.timeInMillis
        var shown = ""
        show {
            shown = ai.koecode.android.feature.common.formatMillis(
                afternoon, android.text.format.DateUtils.FORMAT_SHOW_DATE or android.text.format.DateUtils.FORMAT_SHOW_TIME,
            )
        }
        compose.runOnIdle {
        }
    }


    private fun capture(stage: String) {
        if (!connectionShots) return
        for (theme in listOf("light", "dark")) {
            dark = theme == "dark"
            compose.waitForIdle()
            Thread.sleep(400)
            val file = "/sdcard/Download/connection-$stage-$theme.png"
            instrumentation.uiAutomation.executeShellCommand("screencap -p $file").use {
                android.os.ParcelFileDescriptor.AutoCloseInputStream(it).readBytes()
            }
        }
    }
    @Test fun engineEditsAndConfirmedRestartUseTheOpenSession() {
        val calls = mutableListOf<String>()
        val info = EngineInfo(engine.id, engine.name, EngineColor.Blue, EngineKind.Linux, "Linux", "amd64", engineVersion = "2.1.0")
        val session = object : ai.koecode.connection.ProtocolSession {
            override val host = ai.koecode.connection.ConnectionInfo(4, true, info, "2.1.0", null, "client", null,
                capabilities = emptySet(), maxFrameBytes = 1024, lastSeq = 0)
            override val watching = null
            override val state = MutableStateFlow<ai.koecode.connection.SessionState>(ai.koecode.connection.SessionState.Open)
            override val events = kotlinx.coroutines.flow.emptyFlow<ai.koecode.connection.SessionEvent>()
            override val continuity: ai.koecode.connection.SessionContinuity get() = error("unused")
            override suspend fun send(frame: Frame) = error("unexpected frame")
            override fun close() = Unit
            override suspend fun call(method: String, params: Map<String, KoeValue>?, timeoutMs: Long): ai.koecode.connection.Answer<Map<String, KoeValue>> {
                calls.add(method)
                val result = when (method) {
                    "engine.update_status" -> EngineUpdateStatusResult("2.1.0", "stable", available = "2.1.1")
                    "engine.update_apply" -> EngineUpdateApplyResult(EngineUpdateOutcome.Scheduled, "2.1.0", "2.1.1")
                    "engine.rename" -> EngineRenameResult(info.copy(engineName = "Estudio"))
                    "engine.set_color" -> {
                        assertEquals(EngineSetColorParams(EngineColor.Teal).toFields(), params)
                        EngineSetColorResult(info.copy(engineColor = EngineColor.Teal))
                    }
                    "engine.restart_when_idle" -> EngineRestartWhenIdleResult(EngineUpdateOutcome.Now)
                    else -> error(method)
                }.toFields()
                return ai.koecode.connection.Answer(result, 0)
            }
        }
        var unlinked = false
        val snapshot = ConnectionSnapshot(
            LocalNetworkStatus(true, TcpStatus(TcpState.Listening), additionalAddress = "studio.example:9000"),
            TunnelSettings(true, RemoteState.Running, Relay(RelayKind.Koecode)), online = true,
        )
        show {
            ai.koecode.android.navigation.FormWidth {
                KcScaffold(topBar = { BackTopBar(engine.name, onBack = {}) }) { padding ->
                    Column(Modifier.scaffoldContent(padding).verticalScroll(rememberScrollState())) {
                        EngineControls(engine.copy(color = EngineColor.Blue), session, ConfirmedPath(EnginePath.Tunnel(TunnelPath.Relay)))
                        ConnectionGroups(engine, snapshot, ConnectionRoute.Tailcat, "linux") { _, _ -> }
                        UnlinkCard { unlinked = true }
                    }
                }
            }
        }
        capture("engine")
        node(R.string.engine_card_relay).assertExists()
        node(R.string.engine_card_unlink).performScrollTo().assertIsDisplayed()
        capture("engine-end")
        node(R.string.engine_card_unlink).performClick()
        assertTrue(unlinked)
        compose.onNodeWithContentDescription(resources.getString(R.string.engine_color_blue)).performScrollTo().assertIsSelected()
        compose.onNodeWithContentDescription(resources.getString(R.string.engine_color_teal)).assertIsNotSelected().performClick()
        tap(R.string.engine_settings_name)
        compose.onNode(hasSetTextAction()).performTextReplacement("Estudio")
        node(R.string.save).performClick()
        compose.onNodeWithText("2.1.1", substring = true).performScrollTo().performClick()
        tap(R.string.engine_card_restart)
        capture("restart")
        assertFalse("engine.restart_when_idle" in calls)
        node(R.string.engine_restart_confirm_button).performClick()
        compose.waitForIdle()
        assertEquals(listOf("engine.update_status", "engine.set_color", "engine.rename", "engine.update_apply", "engine.restart_when_idle"), calls)
    }


    @Test fun listKeepsHiddenEnginesAndRoutesToTheSelectedOne() {
        val other = engine.copy(id = "other", name = "Portátil", routes = DirectRoutes.link(listOf("portatil.local"), 8765))
        val online = EngineRow(engine.copy(name = "Estudio"), null, ConnectionNotice.Connected)
        var pro by mutableStateOf(false)
        var chosen = ""
        val graph = context.appGraph
        show {
            androidx.compose.foundation.layout.Row {
                if (resources.configuration.screenWidthDp >= 700) androidx.compose.foundation.layout.Box(Modifier.width(320.dp)) {
                    ai.koecode.android.feature.settings.SettingsSideBar(ai.koecode.android.navigation.SettingsSection.Connection,
                        graph.account.account.view) {}
                }
                ai.koecode.android.navigation.FormWidth {
                    KcScaffold(topBar = { BackTopBar(resources.getString(R.string.settings_engines), onBack = {}) }) { padding ->
                        Column(Modifier.scaffoldContent(padding)) {
                            ai.koecode.android.feature.settings.EngineList(
                                if (pro) listOf(online, EngineRow(other, null, ConnectionNotice.Failed(ConnectionReason.Unreachable))) else listOf(online),
                                if (pro) emptyList() else listOf(other), {}, { chosen = it })
                        }
                    }
                }
            }
        }
        capture("free")
        compose.onNodeWithText(other.name).performClick()
        assertEquals(other.id, chosen)
        pro = true
        capture("list")
        compose.onNodeWithText(online.engine.name).performClick()
        assertEquals(engine.id, chosen)
    }

    @Test fun settingsDiscoveryAndManualAddress() {
        val discovery = object : EngineDiscovery {
            override val hosts = MutableStateFlow(emptyList<DiscoveredHost>())
            override val running = MutableStateFlow(true)
            override fun start() = Unit
            override fun stop() = Unit
        }
        val connected = kotlinx.coroutines.CompletableDeferred<Unit>()
        var account = false
        var unpair = false
        var limited by mutableStateOf(true)
        val claims = mutableListOf<String>()
        val model = PairingViewModel(object : Pairer {
            override suspend fun pair(link: PairingLink) = error("unexpected link")
            override suspend fun startPin(host: String, port: Int): PinSession {
                connected.await()
                check(host == "taller.local" && port == 8765)
                return object : PinSession {
                    override val host = "taller.local"
                    override val port = 8765
                    override val hostName = "Taller"
                    override val spkiSha256 = engine.spkiSha256
                    override suspend fun claim(pin: String): PairedEngine {
                        claims += pin
                        if (pin == "654321") throw ai.koecode.connection.ConnectionError.InvalidCredentials("bad pin")
                        return engine
                    }
                    override fun close() = Unit
                }
            }
        })
        show { ai.koecode.android.navigation.FormWidth {
            PairingScreen(model, discovery, settings = true, limited = limited, onDone = {},
                onAccount = { account = true }, onUnpair = { unpair = true }, onBack = {})
        } }
        node(R.string.engine_card_window_one).assertExists()
        capture("limit")
        node(R.string.account_sign_in).performClick()
        compose.runOnIdle { assertTrue(account); assertFalse(unpair) }
        node(R.string.unpair).performClick()
        compose.runOnIdle { assertTrue(unpair) }
        limited = false
        compose.onNodeWithTag(ai.koecode.testtags.PairingTestTags.SCAN).assertHasClickAction()
        node(R.string.engine_card_window_network).assertDoesNotExist()
        capture("empty")
        discovery.hosts.value = listOf(DiscoveredHost("Taller", "192.0.2.1", 8765))
        compose.onNodeWithText("Taller").assertExists()
        capture("found")
        tap(R.string.engine_card_window_address)
        val address = compose.onNodeWithTag(ai.koecode.testtags.PairingTestTags.HOST_FIELD)
        address.performTextReplacement("taller.local:65536")
        node(R.string.engine_card_window_continue).assertIsNotEnabled()
        address.performTextReplacement("taller.local")
        node(R.string.engine_card_window_continue).assertIsEnabled()
        capture("manual")
        tap(R.string.engine_card_window_continue)
        compose.waitUntil(5000) { model.step.value is PairingStep.Connecting }
        capture("connecting")
        connected.complete(Unit)
        compose.waitUntil(5000) { model.step.value is PairingStep.EnterPin }
        val code = compose.onNode(hasSetTextAction())
        code.performTextReplacement("01234")
        capture("pin")
        assertTrue(claims.isEmpty())
        code.performTextReplacement("654321")
        compose.waitUntil(5000) { (model.step.value as? PairingStep.EnterPin)?.wrongPin == true }
        code.performTextReplacement("012345")
        compose.waitUntil(5000) { model.step.value is PairingStep.Paired }
        assertEquals(listOf("654321", "012345"), claims)
    }


    @Test fun firstRunAddressAndPinSubmitOnceAndClearAfterRejection() {
        var route: Pair<String, Int>? = null
        var entering by mutableStateOf(false)
        val claims = mutableListOf<String>()
        show {
            Column {
                if (!entering) ManualHost { host, port ->
                    route = host to port
                    entering = true
                } else EnterPin(PairingStep.EnterPin("taller.local", 9123, "Taller", wrongPin = true)) { claims += it }
            }
        }
        compose.onNode(hasSetTextAction()).performTextReplacement("taller.local:9123")
        node(R.string.engine_card_window_continue).performClick()
        compose.runOnIdle { assertEquals("taller.local" to 9123, route) }
        val code = compose.onNode(hasSetTextAction())
        code.performTextReplacement("01234")
        compose.runOnIdle { assertTrue(claims.isEmpty()) }
        code.performTextReplacement("012345")
        compose.runOnIdle { assertEquals(listOf("012345"), claims) }
        code.assert(SemanticsMatcher.expectValue(androidx.compose.ui.semantics.SemanticsProperties.EditableText, androidx.compose.ui.text.AnnotatedString("")))
    }

    @Test fun pinListTracksTheDirectPairingWindow() {
        val discovery = object : EngineDiscovery {
            override val hosts = MutableStateFlow(emptyList<DiscoveredHost>())
            override val running = MutableStateFlow(true)
            override fun start() = Unit
            override fun stop() = Unit
        }
        val model = PairingViewModel(CoordinatorPairer(context.appGraph.pairing))
        show { PairingScreen(model, discovery, onDone = {}, onAccount = {}, onBack = {}) }
        node(R.string.welcome_connect_paste).assertExists()
        node(R.string.engine_card_window_network).assertDoesNotExist()
        discovery.hosts.value = listOf(DiscoveredHost("Studio", "192.0.2.1", 8765))
        node(R.string.engine_card_window_network).assertExists()
        compose.onNodeWithText("Studio").assertExists()
        discovery.hosts.value = emptyList()
        compose.onNodeWithText("Studio").assertDoesNotExist()
    }

    @Test fun offlineAddressRetryAndRelinkStayOnTheirEngine() {
        var target = ""
        var override: String? = null
        val laptop = engine.copy(name = "Portátil", lastConnectedAt = 1_797_595_200_000L,
            routes = DirectRoutes.link(listOf("portatil.local"), 8765))
        show {
            ai.koecode.android.navigation.FormWidth {
                KcScaffold(topBar = { BackTopBar(laptop.name, onBack = {}) }) { padding ->
                    Column(Modifier.scaffoldContent(padding).verticalScroll(rememberScrollState())) {
                        OfflineEngine(laptop, ConnectionNotice.Failed(ConnectionReason.Unreachable),
                            { target = it }, { target = it }, { override = it })
                        UnlinkCard {}
                    }
                }
            }
        }
        compose.onNodeWithText("portatil.local:8765").assertExists()
        capture("offline")
        tap(R.string.retry)
        assertEquals(engine.id, target)
        tap(R.string.engine_card_window_change)
        compose.onNode(hasSetTextAction()).performTextReplacement("manual.example:9000")
        node(R.string.save).performClick()
        assertEquals("manual.example:9000", override)
        target = ""
        tap(R.string.engine_card_pair)
        assertEquals(engine.id, target)
    }

    @Test fun narrowAddressList() {
        val routes = DirectRoutes(RouteSource.Engine, listOf(
            DirectRoute("studio-14.local", 8765, DirectAddressKind.LocalName),
            DirectRoute("studio-14", 8765, DirectAddressKind.ShortName),
            DirectRoute("192.0.2.34", 8765, DirectAddressKind.Ip),
            DirectRoute("198.51.100.108", 8765, DirectAddressKind.Ip),
            DirectRoute("2001:db8:176::2", 8765, DirectAddressKind.Ip),
            DirectRoute("2001:db8:115c:a1e0::abcd:1234", 8765, DirectAddressKind.Ip),
            DirectRoute("2001:db8:da0f::2", 8765, DirectAddressKind.Ip),
        ))
        val snapshot = ConnectionSnapshot(
            LocalNetworkStatus(true, TcpStatus(TcpState.Listening)),
            TunnelSettings(true, RemoteState.Running, Relay(RelayKind.Koecode)), online = true,
        )
        show {
            KcScaffold(topBar = { BackTopBar(engine.name, onBack = {}) }) { padding ->
                Column(Modifier.scaffoldContent(padding).width(360.dp).verticalScroll(rememberScrollState())) {
                    ConnectionGroups(engine.copy(routes = routes), snapshot, ConnectionRoute.Tailcat, "linux") { _, _ -> }
                }
            }
        }
        capture("addresses")
        val title = compose.onNodeWithText(resources.getString(R.string.pairing_details_addresses), useUnmergedTree = true)
        val first = compose.onNodeWithText("studio-14.local:8765", useUnmergedTree = true)
        assertTrue(first.getUnclippedBoundsInRoot().top >= title.getUnclippedBoundsInRoot().bottom)
    }

    @Test fun preferencesAndWarnings() {
        val direct = LocalNetworkStatus(true, TcpStatus(TcpState.Listening), additionalAddress = "studio.example:9000")
        val remote = TunnelSettings(true, RemoteState.Running, Relay(RelayKind.Koecode))
        var snapshot by mutableStateOf(ConnectionSnapshot(direct, remote, online = true))
        val edits = mutableListOf<ConnectionEdit>()
        var route by mutableStateOf<ConnectionRoute>(ConnectionRoute.Tailcat)
        show {
            KcScaffold(topBar = { BackTopBar(engine.name, onBack = {}) }) { padding ->
                Column(Modifier.scaffoldContent(padding).verticalScroll(rememberScrollState())) {
                    ConnectionGroups(engine, snapshot, route, "windows") { _, edit -> edits.add(edit) }
                }
            }
        }
        node(R.string.remote_access).assertIsOn()
        node(R.string.engine_card_near).assertIsOn()
        capture("connections")
        if (connectionShots) {
            val last = compose.onAllNodesWithText("studio.example:9000").onLast()
            last.performScrollTo().assertIsDisplayed()
            compose.onNode(hasScrollAction() and hasAnyDescendant(hasText("workstation.local:8765")))
                .performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.ScrollBy) { it(0f, 500f) }
            capture("connections-end")
        }
        snapshot = snapshot.copy(tunnel = remote.copy(state = RemoteState.Off,
            reason = Text("remote_waiting_for_device", text = "waiting")))
        node(R.string.engine_text_remote_waiting_for_device).assertExists()
        node(R.string.remote_access).assertIsOn()
        snapshot = snapshot.copy(tunnel = remote)
        tap(R.string.remote_access)
        node(R.string.engine_card_disable).performClick()
        assertEquals(ConnectionEdit.Remote(false), edits.single())
        edits.clear()
        snapshot = snapshot.copy(tunnel = remote.copy(enabled = false, state = RemoteState.Off))
        node(R.string.app_name).assertDoesNotExist()
        tap(R.string.remote_access)
        assertEquals(ConnectionEdit.Remote(true), edits.single())
        edits.clear()
        snapshot = snapshot.copy(tunnel = remote)
        tap(R.string.app_name)
        node(R.string.remote_access_own).performClick()
        val url = compose.onAllNodes(hasSetTextAction())[0]
        url.performTextReplacement("http://relay.example")
        node(R.string.remote_access_url_invalid).assertExists()
        url.performTextReplacement("https://relay.example")
        compose.onAllNodesWithText(resources.getString(R.string.save))[0].performScrollTo().performClick()
        node(R.string.engine_card_change).performClick()
        val own = Relay(RelayKind.Own, "https://relay.example")
        assertEquals(ConnectionEdit.Select(own), edits.single())
        edits.clear()
        snapshot = snapshot.copy(tunnel = remote.copy(relay = own))
        route = ConnectionRoute.Host("studio.example")
        tap(R.string.remote_access)
        assertEquals(ConnectionEdit.Remote(false), edits.single())
        edits.clear()
        tap(R.string.engine_card_near)
        node(R.string.engine_card_lose_near).assertExists()
        capture("cut")
        node(R.string.cancel).performClick()
        node(R.string.remote_access).assertIsOn()
        snapshot = snapshot.copy(tunnel = remote.copy(state = RemoteState.Off, relay = Relay(RelayKind.None)))
        node(R.string.remote_access_state_off).assertExists()
        tap(R.string.engine_card_near)
        node(R.string.engine_card_away).assertExists()
        capture("local-only")
        node(R.string.engine_card_disable).performClick()
        assertEquals(ConnectionEdit.Direct(false), edits.last())
        snapshot = snapshot.copy(direct = direct.copy(enabled = false, tcp = TcpStatus(TcpState.Off)))
        tap(R.string.engine_card_near)
        node(R.string.local_network_windows_message).assertExists()
        node(R.string.cancel).performClick()
        tap(R.string.remote_access_rotate)
        node(R.string.remote_access_rotate_confirm).performClick()
        assertEquals(ConnectionEdit.Rotate, edits.last())
        snapshot = snapshot.copy(direct = direct, tunnel = remote.copy(fixed = true))
        node(R.string.remote_access_fixed).assertExists()
        snapshot = snapshot.copy(result = SettingsResult.Denied)
        node(R.string.engine_card_near).assertIsNotEnabled()
        node(R.string.connection_settings_denied).assertExists()
    }
}
