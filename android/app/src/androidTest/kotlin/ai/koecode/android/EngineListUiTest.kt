// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ProtocolSide
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.testtags.SessionsTestTags
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The session list of two engines on the emulator, against the fake engines «demo» and «demo-2» ([FakeHosts]):
 * one joint list with the engine strip above it, each row with its engine's name while «Todos» is chosen; an
 * engine's chip filters the list to it and a second tap shows them all again; and «Nueva sesión» on an engine
 * down offers no project, agent nor name, only why, what to do and its action, until the engine is back.
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class EngineListUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    /** An engine a test took down comes back up. */
    @After
    fun hostsUp() {
        FakeHosts.up(pair!!)
    }

    @Test
    fun chatRoutesRepairAndStoreForTheSessionEngine() {
        val target = app.hosts.second
        val session = ref(target.id, "backend")
        ui.openSession(session)
        val connection = graph.connections.connections.value.getValue(target.id)
        val presentation = connection.presentation
        presentation.accept(ConnectionState.Incompatible(ConnectionError.ProtocolIncompatible("", ProtocolSide.App)))
        ui.waitFor(hasTestTag("sessionAvatar") and androidx.compose.ui.test.hasClickAction())
        ui.tap("sessionAvatar")
        val update = hasText(context.getString(R.string.update))
        ui.waitFor(update)
        // Intercept the Android launch at the framework boundary. No store or browser is opened.
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val filter = android.content.IntentFilter(android.content.Intent.ACTION_VIEW).apply {
            addDataScheme("https")
            addDataAuthority("play.google.com", null)
            addDataPath("/store/apps/details", android.os.PatternMatcher.PATTERN_LITERAL)
        }
        val monitor = instrumentation.addMonitor(filter, null, true)
        try {
            compose.onNode(update).performClick()
            compose.waitForIdle()
            org.junit.Assert.assertEquals(1, monitor.hits)
        } finally {
            instrumentation.removeMonitor(monitor)
        }
        presentation.accept(ConnectionState.Disconnected(ConnectionError.PinRejected(null)))
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_DETAILS))
        ui.tap("sessionAvatar")
        val pairAgain = hasText(context.getString(R.string.host_repair_action))
        ui.waitFor(pairAgain)
        compose.onNode(pairAgain).performClick()
        ui.waitFor(hasText(context.getString(R.string.dot_joined, context.getString(R.string.host_repair_action), target.name)))
        ui.waitFor(hasText(context.getString(R.string.welcome_connect_scan)))
    }

    @Test
    fun detailsFromASecondEngineOpenItsPageWhileShowingAll() {
        ui.waitForTag(SessionsTestTags.ENGINE_STRIP)
        val target = app.hosts.second
        pair!!.second.control.down()
        ui.waitForTag(SessionsTestTags.engine(target.id))
        val polite = SemanticsMatcher.expectValue(
            androidx.compose.ui.semantics.SemanticsProperties.LiveRegion,
            androidx.compose.ui.semantics.LiveRegionMode.Polite,
        )
        ui.waitFor(polite and androidx.compose.ui.test.hasContentDescription(target.name, substring = true))
        compose.onAllNodes(polite).assertCountEquals(2)
        ui.tap(SessionsTestTags.engine(target.id))
        ui.tap(SessionsTestTags.ENGINE_DETAILS)
        ui.waitForTag(ai.koecode.testtags.EngineDetailTestTags.OVERVIEW)
        ui.waitFor(hasText(target.name))
        compose.onNodeWithText(context.getString(R.string.engine_page_last_connected)).performScrollTo().assertIsDisplayed()
    }

    @Test
    fun theListJoinsBothEnginesAndAChipFiltersItToOne() {
        val first = app.hosts.first.id
        val second = app.hosts.second.id
        val koecode = projectOf(ref(first, "koecode"))
        val backend = projectOf(ref(second, "backend"))

        // «Todos» at start: both engines' projects in one list, each with its engine's name.
        ui.waitForTag(SessionsTestTags.ENGINE_STRIP)
        assertTrue("«Todos» chosen at start", ui.chosen(SessionsTestTags.ENGINE_ALL))
        ui.tap(SessionsTestTags.filter("projects"))
        ui.scrollTo(SessionsTestTags.project(koecode))
        ui.waitFor(labelOf(koecode))
        ui.scrollTo(SessionsTestTags.project(backend))
        ui.waitFor(labelOf(backend))

        // The first engine's chip: only its projects, and no labels.
        ui.tap(SessionsTestTags.engineChip(first))
        ui.waitUntilGone(hasTestTag(SessionsTestTags.project(backend)))
        ui.scrollTo(SessionsTestTags.project(koecode))
        assertTrue("one engine shown: no engine label", !labelled(koecode))
        assertTrue(ui.chosen(SessionsTestTags.engineChip(first)))

        // Tapped again: every engine, labelled again.
        ui.tap(SessionsTestTags.engineChip(first))
        assertTrue(ui.chosen(SessionsTestTags.ENGINE_ALL))
        ui.scrollTo(SessionsTestTags.project(backend))
        ui.waitFor(labelOf(backend))

        // The second engine's chip, then «Todos».
        ui.tap(SessionsTestTags.engineChip(second))
        ui.waitUntilGone(hasTestTag(SessionsTestTags.project(koecode)))
        ui.scrollTo(SessionsTestTags.project(backend))
        ui.tap(SessionsTestTags.ENGINE_ALL)
        ui.scrollTo(SessionsTestTags.project(koecode))

        // Inside a project, no strip: all of it is one engine's.
        compose.onNode(hasTestTag(SessionsTestTags.project(koecode))).performClick()
        ui.waitForTag(SessionsTestTags.PROJECT_BACK)
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_STRIP))
    }

    @Test
    fun newSessionOnAnEngineDownOffersOnlyWhyAndWhatToDo() {
        val first = app.hosts.first
        val second = app.hosts.second
        pair!!.second.control.down()
        compose.waitUntil(FALL_TIMEOUT_MS) { FakeHosts.status(graph, second.id) != EngineStatus.Connected }

        // Filtered to the engine down, «Nueva sesión» starts on it: no folder, agent nor name, and «Crear» off.
        ui.showList(second.id)
        ui.waitForTag(SessionsTestTags.engine(second.id))
        ui.tap(SessionsTestTags.NEW_SESSION)
        ui.waitForTag(SessionsTestTags.CREATE_OFFLINE)
        ui.waitForTag(SessionsTestTags.CREATE_OFFLINE_NOTE)
        assertTrue("an engine down offers no folder", !ui.exists(SessionsTestTags.FOLDER))
        compose.onNode(hasTestTag(SessionsTestTags.CREATE)).assertIsNotEnabled()
        // Both engines listed, each with its state's dot.
        ui.waitForTag(SessionsTestTags.createEngine(first.id))
        ui.waitForTag(SessionsTestTags.createEngine(second.id))

        // The connected engine: its fields.
        engineInDialog(first.name).performClick()
        ui.waitForTag(SessionsTestTags.FOLDER)
        ui.waitUntilGone(hasTestTag(SessionsTestTags.CREATE_OFFLINE))

        // Back on the engine down, which comes back: the dialog stays on it and its fields come with it.
        engineInDialog(second.name).performClick()
        ui.waitForTag(SessionsTestTags.CREATE_OFFLINE)
        pair.second.control.up()
        graph.connections.wakeUpAll()
        compose.waitUntil(FakeHosts.READY_TIMEOUT_MS) { FakeHosts.status(graph, second.id) == EngineStatus.Connected }
        ui.waitForTag(SessionsTestTags.FOLDER)
        ui.waitUntilGone(hasTestTag(SessionsTestTags.CREATE_OFFLINE))
    }

    // --- Helpers -------------------------------------------------------------------------------------

    private fun ref(engineId: String, name: String): SessionRef = FakeHosts.ref(graph, engineId, name)

    /** The project of [ref], read from its engine's state. */
    private fun projectOf(ref: SessionRef): String = checkNotNull(graph.client.state.value.session(ref)?.projectId) { "$ref has no project" }

    /** The engine label on [projectId]'s card. */
    private fun labelOf(projectId: String): SemanticsMatcher =
        hasTestTag(SessionsTestTags.ENGINE_LABEL) and hasAnyAncestor(hasTestTag(SessionsTestTags.project(projectId)))

    private fun labelled(projectId: String): Boolean =
        compose.onAllNodes(labelOf(projectId), useUnmergedTree = true).fetchSemanticsNodes().isNotEmpty()

    /** The row of the engine named [name] in «Nueva sesión»'s «Motor» (the first place the dialog names it). */
    private fun engineInDialog(name: String) = compose.onAllNodes(hasText(name) and hasAnyAncestor(isDialog())).onFirst()

    companion object {
        private const val FALL_TIMEOUT_MS = 30_000L

        /** One pass with the hosts given; none given, one skipped pass. */
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()

        @JvmStatic
        @AfterClass
        fun unpairAll() {
            // The other tests (the smoke test's empty list) start with no host.
            FakeHosts.unpairAll(InstrumentationRegistry.getInstrumentation().targetContext.appGraph)
        }
    }
}
