// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.account.ProState
import ai.koecode.android.R
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.chat.terminal
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.sessions.SessionAction
import ai.koecode.android.feature.sessions.action
import ai.koecode.android.feature.sessions.session
import ai.koecode.android.feature.tasks.TaskColumn
import ai.koecode.android.feature.voice.VoiceSettingsTestTags
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.navigation.SettingsSection
import ai.koecode.android.navigation.intent
import ai.koecode.android.settings.Appearance
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.android.web.LinkDestination
import ai.koecode.android.web.PreviewEngineDevice
import ai.koecode.android.web.linkDestination
import ai.koecode.connection.engine.ConnectionRoute
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.AlertReplyKind
import ai.koecode.koewire.FilesReadParams
import ai.koecode.koewire.FilesWriteParams
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult
import ai.koecode.state.SessionRef
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.AccountTestTags
import ai.koecode.testtags.AgentsTestTags
import ai.koecode.testtags.EngineDetailTestTags
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.EditorTestTags
import ai.koecode.testtags.FilesTestTags
import ai.koecode.testtags.GitTestTags
import ai.koecode.testtags.HomeTestTags
import ai.koecode.testtags.NotificationSettingsTestTags
import ai.koecode.testtags.PairingTestTags
import ai.koecode.testtags.PlanTestTags
import ai.koecode.testtags.RemoteTerminalTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.testtags.SettingsTestTags
import ai.koecode.testtags.TasksTestTags
import ai.koecode.testtags.TerminalTestTags
import ai.koecode.testtags.VoiceBarTestTags
import ai.koecode.testtags.WebViewTestTags
import ai.koecode.voice.fsm.VoiceState
import android.Manifest
import android.app.LocaleManager
import android.app.NotificationManager
import android.content.res.Configuration
import android.os.LocaleList
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.compose.ui.test.performTouchInput
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.lifecycle.Lifecycle
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The app's screenshots against the two fake KoeWire engines, in two sets (the instrumentation argument
 * `koecodeScreenshotsSet`, `app` by default):
 *
 * - `app`, the app's main screens in light and dark, with the engines playing
 *   «demo» and «demo-2»: the list grouped by engine with «Te necesitan» (its top, `list-*`, and its end with
 *   the second engine, `engines-*`), the chat with markdown and a tool unfolded (and with the keyboard up, then with text in the field), the permission card and
 *   the question card. scripts/screenshots.sh pulls them into the build folder.
 * - `play`, those of the Play listing (docs/release/screenshots.md), in the language
 *   `koecodeScreenshotsLanguage` (`es` with «store», `en` with «store-en»; the app's own language is set to it)
 *   ([takesThePlayScreenshots]).
 *   `scripts/screenshots.sh play` runs it once per language and leaves them in docs/screenshots/play/.
 * - `microphone`, the video of the microphone in the background that Play asks for ([recordsTheMicrophoneVideo]).
 *   `scripts/screenshots.sh microphone` leaves one per language in the build folder.
 * - `koe`, the sessions' states, their waiting messages, the user's orders Koe relays, the blocks of auto mode
 *   and the questions Koe has first, in light and dark, with the first engine playing «koe-sessions»
 *   ([takesTheKoeSessionsScreenshots]). `scripts/screenshots.sh koe` pulls them into the build folder, for review.
 * - `files`, the files' viewer in light and dark ([takesTheFilesScreenshots]), with the first engine playing «demo».
 *   `scripts/screenshots.sh files` pulls them into the build folder, for review.
 * - `home`, the empty home and Koe’s chat, in light and dark, in Spanish and in English
 *   ([takesTheHomeScreenshots]), with the first engine playing «home». `scripts/screenshots.sh home` pulls them into
 *   the build folder, for review.
 * - `voice`, Settings › Conversación at its «Comportamiento» switches, in light and dark, in Spanish
 *   ([takesTheVoiceSettingsScreenshots]). `scripts/screenshots.sh voice` pulls them into the build folder, for review.
 * - `settings`, Settings' steps: an engine's page and an agent's, and back, on a phone and a tablet, in light and dark, in Spanish
 *   ([takesTheSettingsScreenshots]). `scripts/screenshots.sh settings` pulls them into the build folder, for review.
 * - `chat`, the chat's work thread on a phone and a tablet, in light and dark ([takesTheChatThreadScreenshots]), with the
 *   first engine playing «chat-thread». `scripts/screenshots.sh chat` pulls them into the build folder, for review.
 * - `preview`, the preview's own pages in light and dark ([takesThePreviewScreenshots]), against the first fake
 *   engine and the real engine of scripts/preview-engine.sh. `scripts/screenshots.sh preview` pulls them into the
 *   build folder, for review.
 *
 * Only when asked: the instrumentation argument `koecodeScreenshots` names a folder on the device (the
 * shell's, e.g. /data/local/tmp/koecode-screenshots) where `screencap` writes them. Otherwise it is skipped.
 */
@RunWith(AndroidJUnit4::class)
class ScreenshotsTest {

    @get:Rule
    val compose = createEmptyComposeRule()
    private val ui = UiWaits(compose, TIMEOUT_MS)

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val graph = instrumentation.targetContext.appGraph
    private lateinit var folder: String
    private lateinit var set: String
    private var language: String = SPANISH
    private lateinit var hosts: FakeHosts.Paired
    private lateinit var pair: FakeHosts.HostPair
    private var activity: ActivityScenario<MainActivity>? = null

    @Before
    fun asked() {
        val arguments = InstrumentationRegistry.getArguments()
        folder = arguments.getString(ARG_FOLDER).orEmpty()
        set = arguments.getString(ARG_SET) ?: SET_APP
        language = arguments.getString(ARG_LANGUAGE) ?: SPANISH
        val koewire = FakeHosts.pairs().firstOrNull { it.name == FakeHosts.KoeWire }
        assumeTrue("Screenshots only when asked (scripts/screenshots.sh)", folder.isNotBlank() && koewire != null)
        shell("mkdir -p $folder")
        pair = koewire!!
        hosts = FakeHosts.prepare(graph, pair)
    }

    @After
    fun cleanUp() {
        graph.voice.modeIfBuilt?.deactivate()
        activity?.close()
        // The terminal shown back to the chat, in the scenes that have «koecode» («koe-sessions» has not).
        if (::hosts.isInitialized) {
            graph.client.state.value.engines.firstOrNull { it.engineId == hosts.first.id }
                ?.state?.sessions?.values?.firstOrNull { it.name == "koecode" }
                ?.let { runBlocking { graph.dispatcher.chooseAgentTerminal(SessionRef(hosts.first.id, it.id), terminal = false) } }
        }
        runBlocking {
            graph.settings.setAppearance(Appearance.Default)
            graph.settings.setVoiceLanguage(null)
        }
        if (set == SET_PLAY || set == SET_MICROPHONE || set == SET_PRO || set == SET_HOME || set == SET_VOICE || set == SET_CHAT || set == SET_PLANS || set == SET_SETTINGS || set == SET_GENERAL || set == SET_MCP) setAppLanguage(null)
        FakeHosts.unpairAll(graph)
    }

    @Test
    fun takesTheAppScreenshots() {
        assumeTrue("The app set only when asked for", set == SET_APP)
        for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
            applyAppearance(appearance)
            val mode = appearance.key

            // The list: the first engine's projects, Koe at the foot.
            launch()
            val koecode = ref("koecode")
            showSessions()
            capture("list-$mode")
            // A project open: its sessions, the main one first.
            ui.showProjectOf(koecode)
            ui.waitForTag(SessionsTestTags.session(koecode))
            capture("project-$mode")
            // «Lo que te espera»: the permission and the question.
            ui.showList(hosts.first.id, SessionListFilter.Inbox)
            ui.waitFor(hasTestTag(ui.waitingTag(ref("web"))))
            capture("inbox-$mode")

            // The chat: markdown with code, a list and a link; the tool unfolded with its diff.
            ui.openSession(koecode)
            val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(koecode)))
            ui.waitFor(page and hasText("Listo: el test pasa.", substring = true))
            compose.onNode(page and hasTestTag(ChatTestTags.entry(TOOL_ID))).performClick()
            ui.waitFor(page and hasTestTag(ChatTestTags.toolDetail(TOOL_ID)))
            capture("chat-$mode")
            // Typing: the keyboard up, the list and the bar just above it, the header where it was.
            compose.onNode(page and hasTestTag(ChatTestTags.INPUT)).performClick()
            pollUntil("the keyboard up", TIMEOUT_MS, 100) { keyboardUp() }
            capture("chat-keyboard-$mode")
            // With text: send in the wave's place; the field is emptied after, so no draft is left.
            compose.onNode(page and hasTestTag(ChatTestTags.INPUT)).performTextInput("Sí, pruébalo con 3G y dime cómo va")
            compose.waitForIdle()
            capture("chat-text-$mode")
            compose.onNode(page and hasTestTag(ChatTestTags.INPUT)).performTextClearance()

            // The permission card.
            launch()
            val api = ref("api")
            ui.openFromInbox(api)
            ui.waitFor(hasAnyAncestor(hasTestTag(ChatTestTags.page(api))) and hasTestTag(ChatTestTags.PERMISSION_CARD))
            capture("permission-$mode")

            // The question card.
            launch()
            val web = ref("web")
            ui.openFromInbox(web)
            ui.waitFor(hasAnyAncestor(hasTestTag(ChatTestTags.page(web))) and hasTestTag(ChatTestTags.QUESTION_CARD))
            capture("question-$mode")

            // Its top bar's «⋯» menu, the bar's only button: the agent's terminal, the project's places and the
            // session's actions.
            ui.tap(ChatTestTags.MORE)
            ui.waitForTag(ChatTestTags.CLOSE)
            capture("chat-menu-$mode")

            // A stopped session read again: its «⋯» menu still offers its terminal, which starts it.
            runBlocking { graph.dispatcher.close(koecode) }
            pollUntil("koecode stopped", TIMEOUT_MS, 100) { graph.client.state.value.session(koecode)?.status == SessionStatus.Stopped }
            launch()
            ui.openSession(koecode)
            ui.tap(ChatTestTags.MORE)
            ui.waitForTag(ChatTestTags.TERMINAL_TOGGLE)
            capture("chat-menu-stopped-$mode")
            ui.tap(ChatTestTags.TERMINAL_TOGGLE)
            ui.waitForTag(TerminalTestTags.VIEW)
            ui.waitUntilGone(hasTestTag(RemoteTerminalTestTags.LOADING))
            ui.toggleTerminal()
            ui.waitUntilGone(hasTestTag(ChatTestTags.terminal(koecode)))
        }
    }

    /**
     * The agent's terminal taken by another device, in light and dark: the session back on its chat, with the top
     * bar's button to take it back (`terminal-to-another-device-*`).
     */
    @Test
    fun takesTheTerminalScreenshots() {
        assumeTrue("The terminal set only when asked for", set == SET_TERMINAL)
        // The notice of engines hidden without Pro (which pairing two raised) dismissed, so it does not cover the terminal.
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
            applyAppearance(appearance)
            val mode = appearance.key
            launch()
            val koecode = ref("koecode")
            ui.openSession(koecode)
            ui.toggleTerminal()
            ui.waitForTag(TerminalTestTags.VIEW)
            ui.waitUntilGone(hasTestTag(RemoteTerminalTestTags.LOADING))
            pair.first.control.driveAgentTerminal(koecode.sessionId)
            ui.waitUntilGone(hasTestTag(ChatTestTags.terminal(koecode)))
            ui.waitForTag(ChatTestTags.page(koecode))
            capture("terminal-to-another-device-$mode")
        }
    }

    /**
     * The files' viewer, in light and dark, with the first engine playing «demo» (its assets/: testing/fake-engine
     * FakeDomain.DEMO_OTHER_FILES): a PDF (`files-pdf-*`), the large image zoomed by a double tap
     * (`files-image-zoomed-*`), the video and the audio ready to play (`files-video-*`, `files-audio-*`), a download
     * under way (`files-downloading-*`, the PDF the engine serves slowly) and a Word document offered to «Abrir con…»
     * (`files-open-with-*`). Then a file outside the project that the agent opened (`files-outside-*`), and it in the
     * editor (`files-outside-edit-*`), a save over another program's change (`files-overwrite-*`) and leaving with
     * changes (`files-discard-*`).
     */
    @Test
    fun takesTheFilesScreenshots() {
        assumeTrue("The files set only when asked for", set == SET_FILES)
        setAppLanguage(SPANISH)
        // Two engines paired without Pro: the notice of the hidden one would cover the files.
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
            applyAppearance(appearance)
            val mode = appearance.key
            launch()
            ui.openSession(ref("koecode"))
            ui.openPlace(ProjectPlace.Files)
            ui.tap(FilesTestTags.row("assets"))

            ui.tap(FilesTestTags.row("manual.pdf"))
            ui.waitForTag(FilesTestTags.pdfPage(0))
            capture("files-pdf-$mode")
            back()

            ui.tap(FilesTestTags.row("plano.bmp"))
            ui.waitForTag(FilesTestTags.IMAGE_INFO)
            compose.onNode(hasTestTag(FilesTestTags.IMAGE)).performTouchInput { doubleClick(center + Offset(width * 0.15f, -height * 0.1f)) }
            capture("files-image-zoomed-$mode")
            back()

            ui.tap(FilesTestTags.row("demo.mp4"))
            ui.waitFor(hasTestTag(FilesTestTags.MEDIA_PLAY) and isEnabled())
            capture("files-video-$mode")
            back()

            ui.tap(FilesTestTags.row("voz.m4a"))
            ui.waitFor(hasTestTag(FilesTestTags.MEDIA_PLAY) and isEnabled())
            capture("files-audio-$mode")
            back()

            // The slow PDF: once its first ranges arrived, before the last.
            ui.tap(FilesTestTags.row("catalogo.pdf"))
            ui.waitForTag(FilesTestTags.DOWNLOAD_PROGRESS)
            Thread.sleep(DOWNLOAD_UNDER_WAY_MS)
            capture("files-downloading-$mode")
            ui.tap(FilesTestTags.DOWNLOAD_CANCEL)
            back()

            ui.tap(FilesTestTags.row("informe.docx"))
            ui.waitForTag(FilesTestTags.OPEN_WITH)
            capture("files-open-with-$mode")
            back()

            val koecode = ref("koecode")
            val outside = AppLink.Files(koecode.engineId, koecode.sessionId, OUTSIDE_FILE)
            activity?.onActivity {
                // ActivityScenario knows the activity by the intent it was launched with.
                val launched = it.intent
                instrumentation.callActivityOnNewIntent(it, outside.intent(it))
                it.intent = launched
            }
            ui.waitForTag(FilesTestTags.TEXT)
            capture("files-outside-$mode")
            ui.tap(FilesTestTags.EDIT)
            ui.waitForTag(FilesTestTags.EDITOR)
            capture("files-outside-edit-$mode")

            // Another program changed it since: saving asks, and so does leaving without saving.
            val before = fileOnEngine(koecode, OUTSIDE_FILE)
            compose.onNode(hasTestTag(FilesTestTags.EDITOR)).performTextReplacement("$before\n- Repasar los textos con Ana\n")
            writeOnEngine(koecode, OUTSIDE_FILE, "$before\n- Añadido por el agente\n")
            ui.tap(FilesTestTags.SAVE)
            ui.waitForTag(FilesTestTags.OVERWRITE)
            capture("files-overwrite-$mode")
            ui.tap(FilesTestTags.OVERWRITE_KEEP_EDITING)
            ui.tap(FilesTestTags.CANCEL)
            ui.waitForTag(EditorTestTags.DISCARD)
            capture("files-discard-$mode")
            ui.tap(EditorTestTags.DISCARD)
            writeOnEngine(koecode, OUTSIDE_FILE, before)
        }
    }

    private fun fileOnEngine(ref: SessionRef, path: String): String = runBlocking {
        val read = graph.engineCalls.request(ref.engineId, RpcMethods.FilesRead, FilesReadParams(sessionId = ref.sessionId, path = path))
        checkNotNull((read as ActionResult.Done).value.content)
    }

    /** [text] written at [path] by another client (an agent, say). */
    private fun writeOnEngine(ref: SessionRef, path: String, text: String) = runBlocking {
        val result = graph.engineCalls.request(ref.engineId, RpcMethods.FilesWrite, FilesWriteParams(sessionId = ref.sessionId, path = path, content = text))
        check(result is ActionResult.Done) { "files.write answered $result" }
    }

    /**
     * The chat's work thread, with the first engine playing «chat-thread»: an ACP
     * agent's turn and Claude Code's in its chat, each working (the plan above the composer), waiting for a command's
     * permission (the card in the thread) and done (the final message and the turn's line), on a phone and on a tablet's
     * screen, in light and dark, in Spanish: `android-<movil|tableta>-<acp|claude>-<trabajando|permiso|terminado>-<claro|oscuro>`.
     * The failed and long ACP turns share the first two moments and add two endings per screen and theme.
     */
    @Test
    fun takesTheChatThreadScreenshots() {
        assumeTrue("The chat set only when asked for", set == SET_CHAT)
        setAppLanguage(SPANISH)
        // Two engines paired without Pro: the notice of the hidden one would cover the chat.
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        val moments = listOf(
            Triple("acp", "trabajando", CHAT_ACP_WORKING),
            Triple("acp", "permiso", CHAT_ACP_PERMISSION),
            Triple("acp", "terminado", CHAT_ACP_DONE),
            Triple("acp-fallo", "terminado", CHAT_ACP_FAILURE),
            Triple("acp-larga", "terminado", CHAT_ACP_LONG),
            Triple("claude", "trabajando", CHAT_CLAUDE_WORKING),
            Triple("claude", "permiso", CHAT_CLAUDE_PERMISSION),
            Triple("claude", "terminado", CHAT_CLAUDE_DONE),
        )
        try {
            for (screen in listOf("movil", "tableta")) {
                if (screen == "tableta") {
                    shell("wm size $TABLET_SIZE")
                    shell("wm density $TABLET_DENSITY")
                }
                for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
                    applyAppearance(appearance)
                    val mode = if (appearance == Appearance.Dark) "oscuro" else "claro"
                    for ((agent, moment, id) in moments) {
                        val session = SessionRef(hosts.first.id, id)
                        // Claude Code's agent view in its chat, not its terminal.
                        if (agent == "claude") runBlocking { graph.dispatcher.chooseAgentTerminal(session, terminal = false) }
                        launch()
                        ui.openSession(session)
                        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(session)))
                        // A wide screen may still open its terminal: back to the chat from the «⋯» menu.
                        compose.waitForIdle()
                        if (compose.onAllNodes(hasTestTag(ChatTestTags.terminal(session))).fetchSemanticsNodes().isNotEmpty()) {
                            ui.toggleTerminal()
                            ui.waitUntilGone(hasTestTag(ChatTestTags.terminal(session)))
                        }
                        when (moment) {
                            "trabajando" -> ui.waitFor(page and hasTestTag(ChatTestTags.PLAN_BAR))
                            "permiso" -> ui.waitFor(page and hasTestTag(ChatTestTags.PERMISSION_CARD))
                            else -> ui.waitFor(page and hasTestTag(ChatTestTags.entry(CHAT_THREAD_FINAL_ID)))
                        }
                        capture("android-$screen-$agent-$moment-$mode")
                    }
                }
            }
        } finally {
            shell("wm size reset")
            shell("wm density reset")
        }
    }

    /**
     * The project's task board, in light and dark, with the first engine playing «demo»: a phone's board on «Todas»
     * (`tasks-phone-*`), «Ordenar el backlog» held above «Publicar la guía» (`tasks-drag-*`; dropped, it changes
     * only the manual order, which priority sorts again, so the next pass shows the same) and a wide screen's
     * three columns (`tasks-wide-*`, the screen as a tablet's meanwhile).
     */
    @Test
    fun takesTheTasksScreenshots() {
        assumeTrue("The tasks set only when asked for", set == SET_TASKS)
        try {
            for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
                applyAppearance(appearance)
                val mode = appearance.key
                launch()
                ui.openSession(ref("koecode"))
                ui.openPlace(ProjectPlace.Tasks)
                ui.tap(TasksTestTags.area("all"))
                ui.waitFor(hasText("Ordenar el backlog"))
                capture("tasks-phone-$mode")

                val tasks = graph.client.state.value.engine(hosts.first.id)?.state?.taskLists?.values?.flatMap { it.tasks }.orEmpty()
                fun card(title: String) = TasksTestTags.card(tasks.first { it.title == title }.id)
                ui.drag(card("Ordenar el backlog"), card("Publicar la guía")) { capture("tasks-drag-$mode") }

                shell("wm size $TABLET_SIZE")
                shell("wm density $TABLET_DENSITY")
                ui.waitForTag(TasksTestTags.column(TaskColumn.Done.name))
                ui.waitFor(hasText("Cambiar el icono"))
                capture("tasks-wide-$mode")
                shell("wm size reset")
                shell("wm density reset")
            }
        } finally {
            shell("wm size reset")
            shell("wm density reset")
        }
    }

    /**
     * The plan view on a phone and on a tablet's screen, in light and dark, in Spanish, with the first engine playing
     * «plans» (LongPlan, more than forty steps): the running plan with a contract that waits (`android-*-en-marcha-*`),
     * with its blocks unfolded (`android-*-bloque-*`), a review of it that did not pass (`android-*-revision-*`), the
     * contract to approve (`android-*-contrato-*`), and the completed plan, still to integrate (`android-*-completado-*`).
     * Nothing is answered.
     */
    @Test
    fun takesThePlansScreenshots() {
        assumeTrue("The plans set only when asked for", set == SET_PLANS)
        setAppLanguage(SPANISH)
        // The notice of engines hidden without Pro (which pairing two raised) dismissed, so it does not cover the plan.
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        try {
            for (screen in listOf("movil", "tableta")) {
                if (screen == "tableta") {
                    shell("wm size $TABLET_SIZE")
                    shell("wm density $TABLET_DENSITY")
                }
                for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
                    applyAppearance(appearance)
                    val mode = if (appearance == Appearance.Dark) "oscuro" else "claro"
                    launch()
                    ui.showProjectOf(ref("recetas"))
                    ui.scrollTo(SessionsTestTags.plan(PLANS_RUNNING))
                    ui.tap(SessionsTestTags.plan(PLANS_RUNNING))
                    ui.waitForTag(PlanTestTags.UNFOLD_ALL)
                    capture("android-$screen-en-marcha-$mode")
                    ui.tap(PlanTestTags.UNFOLD_ALL)
                    ui.waitForTag(PlanTestTags.planStep(PLANS_UNFOLDED_STEP))
                    compose.onNode(hasTestTag(PlanTestTags.VIEW)).performScrollToNode(hasTestTag(PlanTestTags.planStep(PLANS_LOWER_STEP)))
                    capture("android-$screen-bloque-$mode")

                    // The review that did not pass, then the contract, each on its screen with its tabs read.
                    compose.onNode(hasTestTag(PlanTestTags.VIEW)).performScrollToNode(hasTestTag(PlanTestTags.planStep(PLANS_REVIEW)))
                    ui.tap(PlanTestTags.planStep(PLANS_REVIEW))
                    ui.waitForTag(PlanTestTags.stepTab("verdict"))
                    capture("android-$screen-revision-$mode")
                    back()
                    ui.waitForTag(PlanTestTags.VIEW)
                    compose.onNode(hasTestTag(PlanTestTags.VIEW)).performScrollToIndex(0)
                    ui.tap(PlanTestTags.stoppedStep(PLANS_CONTRACT))
                    ui.waitForTag(PlanTestTags.STEP_STOP)
                    // Approving is on once the contract is read.
                    ui.waitFor(hasTestTag(PlanTestTags.STEP_AS_IS) and isEnabled())
                    capture("android-$screen-contrato-$mode")
                    back()
                    ui.waitForTag(PlanTestTags.VIEW)
                    compose.onNode(hasTestTag(PlanTestTags.VIEW)).performScrollToIndex(0)

                    ui.tap(PlanTestTags.TITLE)
                    ui.tap(PlanTestTags.pickerPlan(PLANS_COMPLETED))
                    ui.waitFor(hasText(instrumentation.targetContext.getString(R.string.plan_status_completed)) and hasTestTag(PlanTestTags.STATUS))
                    capture("android-$screen-completado-$mode")
                }
            }
        } finally {
            shell("wm size reset")
            shell("wm density reset")
        }
    }

    /** The system's back, as the activity gets it. */
    private fun back() {
        activity?.onActivity { it.onBackPressedDispatcher.onBackPressed() }
    }

    /**
     * What the engine tells of each session, in light and dark, with the first engine playing
     * «koe-sessions»: the project's sessions with their states (`koe-project-*`), «Te necesitan» without the question
     * Koe has (`koe-inbox-*`), orbit docs' line of 4 waiting messages and its sheet (`koe-queue-*`, `koe-queue-sheet-*`), the
     * line once the first one is delivered (`koe-queue-delivered-*`), the user's order in web's chat with the permission
     * card that confirms it (`koe-order-*`), api's tool blocked by auto mode with its reason (`koe-blocked-*`), and the
     * questions with Koe (`koe-question-koe-*`) and with Koe's note (`koe-question-note-*`).
     */
    @Test
    fun takesTheKoeSessionsScreenshots() {
        assumeTrue("The koe set only when asked for", set == SET_KOE)
        for ((index, appearance) in listOf(Appearance.Light, Appearance.Dark).withIndex()) {
            applyAppearance(appearance)
            val mode = appearance.key
            // Each appearance from the scene's start: orbit docs' 4 messages waiting again.
            if (index > 0) {
                activity?.close()
                activity = null
                hosts = FakeHosts.prepare(graph, pair)
            }

            // The project's sessions: working with a queue, a held message, a question Koe has, a folder's trust…
            launch()
            val orbit = ref("orbit docs")
            ui.showProjectOf(orbit)
            ui.waitForTag(SessionsTestTags.queued(orbit.sessionId))
            capture("koe-project-$mode")
            // «Lo que te espera»: what the engine lists (the permissions, the blocks with their reason, the escalations).
            ui.showList(hosts.first.id, SessionListFilter.Inbox)
            ui.waitForTag(SessionsTestTags.WAITING)
            capture("koe-inbox-$mode")

            // orbit docs' waiting messages: the line above the chat bar, then its sheet.
            ui.openSession(orbit)
            val orbitPage = hasAnyAncestor(hasTestTag(ChatTestTags.page(orbit)))
            ui.waitFor(orbitPage and hasTestTag(ChatTestTags.QUEUE_LINE))
            capture("koe-queue-$mode")
            compose.onNode(orbitPage and hasTestTag(ChatTestTags.QUEUE_LINE)).performClick()
            ui.waitForTag(ChatTestTags.QUEUE_SHEET)
            capture("koe-queue-sheet-$mode")
            // The first one delivered: in the chat, and the line one less.
            launch()
            pair.first.control.deliverQueued(orbit.sessionId)
            ui.openSession(orbit)
            ui.waitFor(orbitPage and hasText("orbit docs: ¿puedes revisar la página 42", substring = true))
            pollUntil("3 messages waiting", TIMEOUT_MS, 100) {
                graph.client.state.value.engine(orbit.engineId)?.state?.queues?.get(orbit.sessionId)?.size == 3
            }
            capture("koe-queue-delivered-$mode")

            // api's Bash, blocked by the agent's auto mode, with the engine's reason.
            launch()
            val api = ref("api")
            ui.openSession(api)
            ui.waitFor(hasAnyAncestor(hasTestTag(ChatTestTags.page(api))) and hasTestTag(ChatTestTags.toolBlocked(KOE_DENIED_TOOL_ID)))
            capture("koe-blocked-$mode")

            // informe's question, which Koe has: «Koe lo está mirando», still answerable.
            launch()
            val report = ref("informe")
            ui.openSession(report)
            ui.waitFor(hasAnyAncestor(hasTestTag(ChatTestTags.page(report))) and hasTestTag(ChatTestTags.QUESTION_WITH_KOE))
            capture("koe-question-koe-$mode")

            // datos's question, the user's, with Koe's note.
            launch()
            val data = ref("datos")
            ui.openFromInbox(data)
            ui.waitFor(hasAnyAncestor(hasTestTag(ChatTestTags.page(data))) and hasTestTag(ChatTestTags.QUESTION_KOE_NOTE))
            capture("koe-question-note-$mode")
        }
    }

    /**
     * The engine's alerts and Koe's footprint, in light and dark, with the first engine playing «koe-sessions» and the
     * second «demo-2»: the notification shade with what the engines have in force, the permission, the question, the
     * escalations and the blocks (`alerts-notifications-*`; the system's own night mode follows the appearance meanwhile),
     * then each alone and expanded with its buttons: the permission (`alerts-notification-permission-*`), the escalation
     * with its options (`alerts-notification-escalation-*`) and Koe's action with «Hecho» (`alerts-notification-action-*`),
     * «Lo que te espera» (`alerts-waiting-*`), the project with informe's 🦊 (`alerts-footprint-*`), informe's chat with
     * 🦊 in its header (`alerts-footprint-chat-*`), Koe's message in web's chat (`alerts-koe-message-*`), orbit docs' menu
     * with «Llévala tú, Koe» (`alerts-menu-*`), Settings › Notificaciones with the engine's four switches
     * (`alerts-notification-settings-*`).
     */
    @Test
    fun takesTheAlertsScreenshots() {
        assumeTrue("The alerts set only when asked for", set == SET_ALERTS)
        val context = instrumentation.targetContext
        instrumentation.uiAutomation.grantRuntimePermission(context.packageName, Manifest.permission.POST_NOTIFICATIONS)
        val nightBefore = shell("cmd uimode night").substringAfter(":").trim().ifEmpty { "no" }
        val manager = context.getSystemService(NotificationManager::class.java)
        try {
            for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
                applyAppearance(appearance)
                val mode = appearance.key
                shell("cmd uimode night ${if (appearance == Appearance.Dark) "yes" else "no"}")

                // The notifications: every alert the two engines have in force, shown by the app as they come.
                launch()
                // The previous test's unpairing forgets the engines' alerts in the background (AppGraph, registry.removed),
                // and may do it after this pairing showed them: shown again, as when notifications are allowed.
                pollUntil("the engines' alerts loaded", TIMEOUT_MS, 200) {
                    graph.client.state.value.engines.count { it.state.alerts.inForce?.isNotEmpty() == true } == 2
                }
                Thread.sleep(SETTLE_MS)
                graph.client.state.value.engines.forEach { engine ->
                    engine.state.alerts.inForce?.let { graph.engineAlerts.showAgain(engine.engineId, it.values) }
                }
                pollUntil("the engines' alerts shown", TIMEOUT_MS, 200) {
                    manager.activeNotifications.count { it.tag?.startsWith("alert/") == true } >= MIN_ALERTS_SHOWN
                }
                Thread.sleep(SETTLE_MS)
                shell("cmd statusbar expand-notifications")
                Thread.sleep(NOTIFICATIONS_SETTLE_MS)
                shell("screencap -p $folder/alerts-notifications-$mode.png")
                shell("cmd statusbar collapse")

                // One notification at a time, alone in the shade so that the system draws it expanded, with its buttons:
                // the permission (Permitir/Rechazar), the escalation (its options) and Koe's action («Hecho»).
                val engines = graph.client.state.value.engines
                listOf<Pair<String, (Alert) -> Boolean>>(
                    "alerts-notification-permission" to { it.reason == AlertReason.Permission && it.reply != null },
                    "alerts-notification-escalation" to { it.reply?.kind == AlertReplyKind.Decision },
                    "alerts-notification-action" to { it.reply?.kind == AlertReplyKind.Action },
                ).forEach { (name, wanted) ->
                    val (engineId, alert) = engines.firstNotNullOf { engine ->
                        engine.state.alerts.inForce?.values?.firstOrNull(wanted)?.let { engine.engineId to it }
                    }
                    manager.activeNotifications.filter { it.tag?.startsWith("alert/") == true }.forEach { manager.cancel(it.tag, it.id) }
                    graph.engineAlerts.showAgain(engineId, listOf(alert))
                    pollUntil("$name alone in the shade", TIMEOUT_MS, 200) {
                        manager.activeNotifications.count { it.tag?.startsWith("alert/") == true } == 1
                    }
                    Thread.sleep(SETTLE_MS)
                    shell("cmd statusbar expand-notifications")
                    Thread.sleep(NOTIFICATIONS_SETTLE_MS)
                    shell("screencap -p $folder/$name-$mode.png")
                    shell("cmd statusbar collapse")
                }

                // «Lo que te espera»: what the engine lists, the newest on top.
                launch()
                ui.showList(hosts.first.id, SessionListFilter.Inbox)
                ui.waitForTag(SessionsTestTags.WAITING)
                capture("alerts-waiting-$mode")

                // informe carries Koe's footprint: 🦊 in its row, then in its chat's header.
                val report = ref("informe")
                ui.showProjectOf(report)
                ui.scrollTo(SessionsTestTags.session(report))
                capture("alerts-footprint-$mode")
                ui.open(SessionsTestTags.session(report))
                capture("alerts-footprint-chat-$mode")

                // Koe's message to web, with Koe's fox.
                launch()
                val web = ref("web")
                ui.openSession(web)
                ui.waitFor(hasAnyAncestor(hasTestTag(ChatTestTags.page(web))) and hasTestTag(ChatTestTags.PEER_KOE))
                capture("alerts-koe-message-$mode")

                // orbit docs' menu (a long press on its card): «Llévala tú, Koe».
                launch()
                val orbit = ref("orbit docs")
                ui.showProjectOf(orbit)
                ui.scrollTo(SessionsTestTags.session(orbit))
                compose.onNode(hasTestTag(SessionsTestTags.session(orbit))).performTouchInput { longClick() }
                ui.waitForTag(SessionsTestTags.action(SessionAction.GiveToKoe))
                capture("alerts-menu-$mode")

                // Settings › Notificaciones (the engines' four switches), then Settings › Koe (no modes, the pause).
                launch()
                compose.onNode(hasContentDescription(context.getString(R.string.settings)), useUnmergedTree = true).performClick()
                ui.tap(SettingsTestTags.NOTIFICATIONS)
                ui.waitFor(hasTestTag(NotificationSettingsTestTags.NEEDS_YOU) and isEnabled())
                capture("alerts-notification-settings-$mode")
                back()
            }
        } finally {
            shell("cmd statusbar collapse")
            shell("cmd uimode night $nightBefore")
        }
    }

    /**
     * The preview's own pages, in light and dark, for review: «Actualiza el motor» for a `localhost` page of the first
     * fake engine, which has no loopback tunnel (`preview-update-engine-*`), and the page of a port where nothing
     * listens on the real engine's computer (`preview-port-not-served-*`), with the real engine of
     * scripts/preview-engine.sh paired by its address ([PreviewEngineDevice]). Both opened as an engine's link.
     */
    @Test
    fun takesThePreviewScreenshots() {
        assumeTrue("The preview set only when asked for", set == SET_PREVIEW)
        val engine = checkNotNull(PreviewEngineDevice.fromArguments()) { "no preview engine (scripts/screenshots.sh preview)" }
        val real = PreviewEngineDevice.pair(graph, engine.linkFor(PreviewEngineDevice.ROUTE_HOST)) { it is ConnectionRoute.Host }
        val closed = PreviewEngineDevice.closedPort(graph, real.id)
        for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
            applyAppearance(appearance)
            val mode = appearance.key
            capturePreview(hosts.first.id, "http://localhost:5173/", "preview-update-engine-$mode")
            compose.onNode(hasText(instrumentation.targetContext.getString(R.string.web_preview_update_engine_title))).assertExists()
            capturePreview(real.id, "http://localhost:$closed/", "preview-port-not-served-$mode")
            compose.onNode(hasText(instrumentation.targetContext.getString(R.string.web_preview_port_not_served_message, closed.toString()))).assertExists()
        }
    }

    /**
     * Pro's screens, in light and dark, for review (`pro-*`): Settings with the account's row, Settings › Account signed
     * out, the code asked for and a wrong one, signed in with Pro, «Pro has ended» and the account without Pro, the
     * pairing of a second engine refused without Pro, and Settings › Notifications without Pro. The account is the real
     * one, against `appsim` on the computer (scripts/screenshots.sh pro hands the debug build its ready file and
     * reaches it by `adb reverse`); the second fake engine is the one hidden without Pro.
     */
    @Test
    fun takesTheProScreenshots() {
        assumeTrue("The Pro set only when asked for", set == SET_PRO)
        // Each theme change recreates the activity. Use the current screen's navigation action.
        fun tapBack() {
            compose.onNode(hasContentDescription(instrumentation.targetContext.getString(R.string.back))).performClick()
        }

        val service = checkNotNull(InstrumentationRegistry.getArguments().getString(ARG_PRO_SERVICE)) { "no appsim (scripts/screenshots.sh pro)" }
        val account = graph.account.account
        if (account.view.value.state != ProState.SignedOut) runBlocking { account.signOut() }
        setAppLanguage(language)
        val email = PRO_EMAILS.getValue(language)
        val accountId = billingLocal(service, "/_local/checkout", """{"plan":"yearly","email":"$email"}""").substringAfter("\"account_id\":\"").substringBefore('"')
        launch()

        openSettings()
        captureBoth("pro-ajustes-sin-sesion")
        openRow(SettingsTestTags.NOTIFICATIONS)
        ui.waitForTag(NotificationSettingsTestTags.SCREEN)
        captureBoth("pro-notificaciones-sin-pro")
        tapBack()

        openRow(SettingsTestTags.ACCOUNT)
        ui.waitForTag(AccountTestTags.ADDRESS)
        captureBoth("pro-cuenta-sin-sesion")
        compose.onNodeWithTag(AccountTestTags.ADDRESS).performTextReplacement(email)
        hideKeyboard()
        ui.tap(AccountTestTags.SEND_CODE)
        ui.waitForTag(AccountTestTags.CODE)
        captureBoth("pro-cuenta-codigo")
        compose.onNodeWithTag(AccountTestTags.CODE).performTextReplacement("000000")
        hideKeyboard()
        ui.waitForTag(AccountTestTags.FAILURE)
        captureBoth("pro-cuenta-codigo-incorrecto")

        val code = billingLocal(service, "/_local/email/last", """{"email":"$email"}""").substringAfter("\"code\":\"").substringBefore('"')
        compose.onNodeWithTag(AccountTestTags.CODE).performTextReplacement(code)
        hideKeyboard()
        ui.waitForTag(AccountTestTags.SIGN_OUT)
        compose.waitUntil(TIMEOUT_MS) { graph.registry.shown.value.size == 2 }
        captureBoth("pro-cuenta-con-pro")
        tapBack()
        ui.waitForTag(SettingsTestTags.ACCOUNT)
        captureBoth("pro-ajustes-con-pro")

        // The subscription ends: the next answer is no Pro, the second engine hides and the notice says so once.
        billingLocal(service, "/_local/subscription", """{"account_id":"$accountId","status":"canceled"}""")
        runBlocking { account.refresh() }
        ui.waitForTag(AccountTestTags.HIDDEN_ENGINES)
        captureBoth("pro-termino-aviso")
        compose.onNodeWithText(instrumentation.targetContext.getString(R.string.ok)).performClick()
        ui.waitUntilGone(hasTestTag(AccountTestTags.HIDDEN_ENGINES))
        // Connection lists the hidden engine after the one still in view.
        openRow(SettingsTestTags.CONNECTION)
        ui.waitForTag(SettingsTestTags.HIDDEN_HOST)
        captureBoth("pro-motores-necesitan-pro")
        openRow(SettingsTestTags.HIDDEN_HOST)
        ui.waitForTag(EngineDetailTestTags.NEEDS_PRO)
        captureBoth("pro-motor-necesita-pro")
        tapBack()
        ui.waitUntilGone(hasTestTag(EngineDetailTestTags.NEEDS_PRO))
        ui.waitForTag(SettingsTestTags.HIDDEN_HOST)
        tapBack()
        ui.waitForTag(SettingsTestTags.ACCOUNT)
        openRow(SettingsTestTags.ACCOUNT)
        ui.waitForTag(AccountTestTags.STATE)
        captureBoth("pro-cuenta-sin-pro")

        // Pairing the second engine again, as its link opens the app: refused before anything is sent.
        val second = graph.registry.engines.value.single { it.id == hosts.second.id }
        val link = "koecode://pair?h=${second.localHost}&p=${second.port}&fp=${second.spkiPin}&t=screenshots&n=${second.name}"
        activity?.close()
        activity = ActivityScenario.launch(
            android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse(link))
                .setClassName(instrumentation.targetContext, MainActivity::class.java.name),
        )
        ui.waitForTag(PairingTestTags.CONFIRM_LINK)
        ui.tap(PairingTestTags.CONFIRM_LINK)
        ui.waitForTag(PairingTestTags.NEEDS_PRO)
        captureBoth("pro-emparejar-segundo-motor-sin-pro")

        runBlocking { account.signOut() }
    }

    /** Settings, from the session list's top bar. */
    private fun openSettings() {
        compose.onNode(hasContentDescription(instrumentation.targetContext.getString(R.string.settings)), useUnmergedTree = true).performClick()
        ui.waitForTag(SettingsTestTags.ACCOUNT)
    }

    /** Opens Settings' row tagged [tag], scrolled into view. */
    private fun openRow(tag: String) {
        ui.waitForTag(tag)
        compose.onNodeWithTag(tag).performScrollTo().performClick()
    }

    /** The screen as it is, as `<name>-<language>-light.png` and `<name>-<language>-dark.png`. */
    private fun captureBoth(name: String) {
        for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
            applyAppearance(appearance)
            capture("$name-$language-${appearance.key}")
        }
        applyAppearance(Appearance.Light)
    }

    /** The keyboard put away, so the screen shows whole. */
    private fun hideKeyboard() {
        activity?.onActivity { androidx.core.view.WindowCompat.getInsetsController(it.window, it.window.decorView).hide(WindowInsetsCompat.Type.ime()) }
        compose.waitUntil(TIMEOUT_MS) { !keyboardUp() }
    }

    /** A control call of `appsim` ([service], reached by `adb reverse`): its answer's text. */
    private fun billingLocal(service: String, path: String, body: String): String {
        val connection = java.net.URL(service.trimEnd('/') + path).openConnection() as java.net.HttpURLConnection
        connection.requestMethod = "POST"
        connection.doOutput = true
        connection.setRequestProperty("Content-Type", "application/json")
        connection.outputStream.use { it.write(body.toByteArray()) }
        check(connection.responseCode in 200..299) { "$path: ${connection.responseCode}" }
        return connection.inputStream.use { it.readBytes().decodeToString() }
    }

    /**
     * The preview of [engineId]'s own page with [url], as an engine's link opens it, the app launched on it, captured
     * as [name]. On this emulator the screen sometimes comes up with nothing drawn behind the top bar and the system
     * bars (pure black, also in light): that screen is launched again, at most twice.
     */
    private fun capturePreview(engineId: String, url: String, name: String) {
        repeat(3) { attempt ->
            val destination = linkDestination(url, engineId, null) as LinkDestination.Preview
            var link: AppLink? = null
            instrumentation.runOnMainSync { link = graph.webLinks.place(destination) }
            activity?.close()
            activity = ActivityScenario.launch(link!!.intent(instrumentation.targetContext))
            ui.waitForTag(WebViewTestTags.LOAD_ERROR)
            // The top bar's title, the page's host: the screen drawn whole, not still coming in.
            ui.waitFor(hasText(java.net.URI(url).host))
            compose.waitForIdle()
            Thread.sleep(SETTLE_MS)
            val screen = instrumentation.uiAutomation.takeScreenshot()
            val blank = screen != null && listOf(screen.height / 16, screen.height - 8).all { y ->
                screen.getPixel(screen.width / 2, y) and 0xFFFFFF == 0
            }
            if (!blank || attempt == 2) {
                capture(name)
                return
            }
        }
    }

    /**
     * The Play listing's phone screenshots in [language], dark, with the first engine playing «store» or «store-en» and
     * the second one unpaired, numbered in the listing's order: voice mode on a question with Koe's note, the chat, a
     * permission's notification, the list, a plan, the agent's terminal, the tasks and the repository.
     */
    @Test
    fun takesThePlayScreenshots() {
        assumeTrue("The Play set only when asked for", set == SET_PLAY)
        val texts = PlayTexts.of(language)
        prepareStoreDemo(texts)
        val recipes = ref(texts.recipes)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(recipes)))
        try {
            // The list: six projects, what waits and what works.
            launch()
            showSessions()
            capture("04-sessions")

            // The chat: a finished turn, from the spoken prompt to the commit.
            ui.openSession(recipes)
            ui.waitFor(page and hasText(texts.answer, substring = true))
            capture("02-chat")

            // The agent's terminal: what the agent printed in it.
            ui.toggleTerminal()
            ui.waitForTag(ChatTestTags.terminal(recipes))
            ui.waitForTag(TerminalTestTags.VIEW)
            ui.waitUntilGone(hasTestTag(RemoteTerminalTestTags.LOADING))
            pair.first.control.printAgentTerminal(recipes.sessionId, texts.terminal)
            pollUntil("the agent's text in the terminal", TIMEOUT_MS, 100) { terminalShows(texts.terminalLastLine) }
            capture("06-terminal")
            ui.toggleTerminal()
            ui.waitUntilGone(hasTestTag(ChatTestTags.terminal(recipes)))

            // The project's tasks.
            ui.openPlace(ProjectPlace.Tasks)
            ui.waitForTag(TasksTestTags.BOARD)
            ui.waitFor(hasText(texts.task))
            capture("07-tasks")

            // The repository: what is staged and what changed.
            launch()
            ui.openSession(recipes)
            ui.openPlace(ProjectPlace.Git)
            ui.waitForTag(GitTestTags.LIST)
            ui.waitForTag(GitTestTags.row("changes:${texts.changedFile}"))
            capture("08-git")

            // The plan at work.
            launch()
            ui.showProjectOf(recipes)
            ui.scrollTo(SessionsTestTags.plan(STORE_PLAN))
            ui.tap(SessionsTestTags.plan(STORE_PLAN))
            ui.waitForTag(PlanTestTags.VIEW)
            capture("05-plan")

            // What waits and what has ended in the notification shade, the permission and the question with their buttons.
            launch()
            val manager = instrumentation.targetContext.getSystemService(NotificationManager::class.java)
            val permission = pollFor("the shop's permission in force") {
                graph.client.state.value.engine(hosts.first.id)?.state?.alerts?.inForce?.values?.firstOrNull { it.reason == AlertReason.Permission }
            }
            Thread.sleep(SETTLE_MS)
            manager.activeNotifications.forEach { manager.cancel(it.tag, it.id) }
            snoozeOtherNotifications()
            val question = pollFor("the photos' question in force") {
                graph.client.state.value.engine(hosts.first.id)?.state?.alerts?.inForce?.values?.firstOrNull { it.reason == AlertReason.Question }
            }
            val shown = listOf(permission, question) + endedAlerts(texts, permission)
            graph.engineAlerts.showAgain(hosts.first.id, shown)
            pollUntil("the alerts in the shade", TIMEOUT_MS, 200) {
                manager.activeNotifications.count { it.tag?.startsWith("alert/") == true } == shown.size
            }
            Thread.sleep(SETTLE_MS)
            shell("cmd statusbar expand-notifications")
            Thread.sleep(NOTIFICATIONS_SETTLE_MS)
            unfoldNotifications()
            // Up to the end of the list, so the alerts take the room of the quick settings.
            shell("input swipe 540 1500 540 700 1500")
            Thread.sleep(NOTIFICATIONS_SETTLE_MS)
            shell("screencap -p $folder/03-notification.png")
            shell("cmd statusbar collapse")

            // Voice mode on in the photos' chat, which asks a question: voice read it and waits for the answer.
            // The last one, as the system's microphone indicator stays on screen for a while after it.
            launch()
            val photos = ref(texts.photos)
            val photosPage = hasAnyAncestor(hasTestTag(ChatTestTags.page(photos)))
            ui.openFromInbox(photos)
            ui.waitFor(photosPage and hasTestTag(ChatTestTags.QUESTION_KOE_NOTE))
            compose.onNode(photosPage and hasTestTag(VoiceBarTestTags.WAVE)).performClick()
            waitForVoice()
            ui.waitFor(photosPage and hasTestTag(VoiceBarTestTags.FINISH))
            // Opening the shade brought the status bar's icons back.
            shell("am broadcast -a com.android.systemui.demo -e command notifications -e visible false")
            Thread.sleep(SETTLE_MS)
            capture("01-voice")
        } finally {
            shell("cmd statusbar collapse")
        }
    }

    /**
     * The video of the microphone in the background, for the foreground service's declaration in Play, in [language]:
     * voice mode turned on in a chat, its notification, the app left, the screen locked, and voice mode ended.
     * An emulator hears nobody, so nothing is said in it.
     */
    @Test
    fun recordsTheMicrophoneVideo() {
        assumeTrue("The microphone set only when asked for", set == SET_MICROPHONE)
        val texts = PlayTexts.of(language)
        prepareStoreDemo(texts)
        val recipes = ref(texts.recipes)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(recipes)))
        // Android's own lock screen, which an emulator may have turned off.
        val lockScreenOff = shell("locksettings get-disabled").trim() == "true"
        shell("locksettings set-disabled false")
        shell("input keyevent KEYCODE_WAKEUP")
        shell("wm dismiss-keyguard")
        launch()
        showSessions()
        val recording = kotlin.concurrent.thread { shell("screenrecord --time-limit 120 $folder/microphone.mp4") }
        try {
            playFor(VIDEO_PAUSE_MS)
            ui.openSession(recipes)
            playFor(VIDEO_PAUSE_MS)
            compose.onNode(page and hasTestTag(VoiceBarTestTags.WAVE)).performClick()
            ui.waitFor(page and hasTestTag(VoiceBarTestTags.FINISH))
            waitForVoice()
            playFor(2 * VIDEO_PAUSE_MS)
            snoozeOtherNotifications()
            shell("cmd statusbar expand-notifications")
            playFor(2 * VIDEO_PAUSE_MS)
            shell("cmd statusbar collapse")
            playFor(VIDEO_PAUSE_MS)
            shell("input keyevent KEYCODE_HOME")
            Thread.sleep(2 * VIDEO_PAUSE_MS)
            shell("input keyevent KEYCODE_SLEEP")
            Thread.sleep(VIDEO_PAUSE_MS)
            shell("input keyevent KEYCODE_WAKEUP")
            Thread.sleep(2 * VIDEO_PAUSE_MS)
            assertTrue("voice stopped with the screen locked", graph.voice.ui.value.running)
            shell("wm dismiss-keyguard")
            Thread.sleep(VIDEO_PAUSE_MS)
            // Named whole: am only resolves an unnamed activity with the default category.
            shell("am start -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -n ${instrumentation.targetContext.packageName}/${MainActivity::class.java.name}")
            // With the app away there is no tree to look in yet.
            pollUntil("the app back", TIMEOUT_MS, 200) { runCatching { compose.onAllNodes(page).fetchSemanticsNodes().isNotEmpty() }.getOrDefault(false) }
            ui.waitFor(page and hasTestTag(VoiceBarTestTags.FINISH))
            playFor(VIDEO_PAUSE_MS)
            compose.onNode(page and hasTestTag(VoiceBarTestTags.FINISH)).performClick()
            pollUntil("voice off", TIMEOUT_MS, 200) { !graph.voice.ui.value.running }
            ui.waitFor(page and hasTestTag(VoiceBarTestTags.WAVE))
            playFor(VIDEO_PAUSE_MS)
        } finally {
            shell("input keyevent KEYCODE_WAKEUP")
            shell("wm dismiss-keyguard")
            if (lockScreenOff) shell("locksettings set-disabled true")
            shell("pkill -INT screenrecord")
            recording.join(TIMEOUT_MS)
        }
    }

    /** A session's ended turn and a finished plan, worded as the engine does; the demo engine tells neither. */
    private fun endedAlerts(texts: PlayTexts, waiting: Alert): List<Alert> {
        fun ended(reason: AlertReason, title: String, code: String, minutes: Long) = waiting.copy(
            id = "store-${reason.rawValue}", family = AlertFamily.InformsYou, reason = reason, reply = null, sessionId = null,
            title = Text("push_title", args = mapOf("title" to KoeValue.Str(title)), text = title), body = Text(code, text = code),
            since = System.currentTimeMillis() - minutes * 60_000,
        )
        return listOf(
            ended(AlertReason.TurnEnded, texts.garden, "alert_turn_ended", 6),
            ended(AlertReason.PlanFinished, texts.finishedPlan, "alert_plan_finished", 14),
        )
    }

    /** Unfolds every notification the shade shows folded, one at a time: each one moves the rest. */
    private fun unfoldNotifications() {
        fun foldedIn(node: AccessibilityNodeInfo?): AccessibilityNodeInfo? {
            if (node == null) return null
            // The shade itself can be unfolded too, into the quick settings.
            val isRow = node.viewIdResourceName?.endsWith("/expandableNotificationRow") == true
            if (isRow && AccessibilityNodeInfo.AccessibilityAction.ACTION_EXPAND in node.actionList) return node
            return (0 until node.childCount).firstNotNullOfOrNull { foldedIn(node.getChild(it)) }
        }
        repeat(MAX_UNFOLDED) {
            val folded = foldedIn(instrumentation.uiAutomation.rootInActiveWindow) ?: return
            folded.performAction(AccessibilityNodeInfo.ACTION_EXPAND)
            Thread.sleep(SETTLE_MS)
        }
    }

    /** The system's own notices (an emulator's keyboard, its console) out of the shade. */
    private fun snoozeOtherNotifications() {
        shell("cmd notification list").lines().map { it.trim() }
            .filter { "|" in it && instrumentation.targetContext.packageName !in it }
            .forEach { shell("cmd notification snooze --for 3600000 $it") }
    }

    /** The app at work for [ms]: Compose only draws while the test's clock runs, which a sleep would stop. */
    private fun playFor(ms: Long) {
        runCatching { compose.waitUntil(ms) { false } }
    }

    /** One engine with the store's demo, in [language], dark, the microphone and notifications allowed. */
    private fun prepareStoreDemo(texts: PlayTexts) {
        instrumentation.uiAutomation.grantRuntimePermission(instrumentation.targetContext.packageName, Manifest.permission.RECORD_AUDIO)
        allowNotifications()
        runBlocking {
            graph.connections.unpair(hosts.second.id)
            graph.settings.setVoiceLanguage(texts.voiceLanguage)
        }
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        setAppLanguage(language)
        applyAppearance(Appearance.Dark)
    }

    /** Voice mode on, what it had to read read, and waiting to hear. */
    private fun waitForVoice() = pollUntil("voice waiting to hear", VOICE_TIMEOUT_MS, 200) {
        graph.voice.ui.value.state in setOf(VoiceState.AwaitingPermission, VoiceState.ListeningReady) && !graph.voice.audio.gate.isPaused()
    }

    private fun <T : Any> pollFor(what: String, find: () -> T?): T {
        var found: T? = null
        pollUntil(what, TIMEOUT_MS, 200) { found = find(); found != null }
        return found!!
    }

    /**
     * Capture the empty list before the first tap creates Koe, then open the same chat again.
     */
    @Test
    fun takesTheHomeScreenshots() {
        assumeTrue("The home set only when asked for", set == SET_HOME)
        // One engine, as a first home is: the second unpaired, and the notice of engines hidden without Pro (which
        // pairing two raised) dismissed, so it does not cover the home.
        runBlocking { graph.connections.unpair(hosts.second.id) }
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        fun eachAppearance(captureScreen: (String) -> Unit) {
            for (lang in listOf(SPANISH, ENGLISH)) {
                setAppLanguage(lang)
                for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
                    applyAppearance(appearance)
                    launchHome()
                    captureScreen("$lang-${appearance.key}")
                }
            }
        }
        eachAppearance { suffix -> capture("home-$suffix") }
        eachAppearance { suffix ->
            ui.tap(SessionsTestTags.koeBand(hosts.first.id))
            ui.waitForTag(ChatTestTags.PAGER)
            ui.waitForTag(ChatTestTags.page(ref("Koe")))
            capture("home-koe-$suffix")

            launchHome()
            openSettings()
            openRow(SettingsTestTags.GENERAL)
            ui.waitFor(hasText(instrumentation.targetContext.getString(R.string.theme_dark)))
            capture("general-$suffix")
        }
        // The theme chosen in the app against the system's: the drawings follow the app's (its night mode).
        val nightBefore = shell("cmd uimode night").substringAfter(":").trim().takeIf { it == "yes" || it == "no" || it == "auto" } ?: "no"
        try {
            for ((night, appearance) in listOf("no" to Appearance.Dark, "yes" to Appearance.Light)) {
                shell("cmd uimode night $night")
                applyAppearance(appearance)
                launchHome()
                capture("home-crossed-system-${if (night == "yes") "dark" else "light"}-app-${appearance.key}-$ENGLISH")
            }
        } finally {
        }
    }

    /**
     * Settings › Conversación at its «Comportamiento» switches, «Mostrar la transcripción mientras hablo» among them, in
     * light and dark, in Spanish, for review (`voice-settings-es-<light|dark>`).
     */
    @Test
    fun takesTheVoiceSettingsScreenshots() {
        assumeTrue("The voice set only when asked for", set == SET_VOICE)
        setAppLanguage(SPANISH)
        // The notice of engines hidden without Pro (which pairing two raised) dismissed, so it does not cover the screen.
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        val context = instrumentation.targetContext.applicationContext
        launch()
        compose.onNode(hasContentDescription(context.getString(R.string.settings)), useUnmergedTree = true).performClick()
        compose.onNode(hasText(context.getString(R.string.settings_conversation))).performScrollTo().performClick()
        ui.waitForTag(VoiceSettingsTestTags.SHOW_LIVE_TRANSCRIPT)
        for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
            applyAppearance(appearance)
            // The switches' end in view again: the theme recreates the activity.
            compose.onNodeWithTag(VoiceSettingsTestTags.SESSION_DONE_TONE).performScrollTo()
            capture("voice-settings-$language-${appearance.key}")
        }
    }

    @Test
    fun takesTheGeneralSettingsScreenshots() {
        assumeTrue("The General set only when asked for", set == SET_GENERAL)
        setAppLanguage(SPANISH)
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        FakeHosts.serveAgents(graph, pair, hosts)
        for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
            applyAppearance(appearance)
            launch()
            openSettings()
            openRow(SettingsTestTags.GENERAL)
            ui.waitForTag(SettingsTestTags.START_ON_USE)
            capture("general-$language-${appearance.key}")
        }
    }

    /**
     * Settings' steps on a phone and on a tablet's screen, in light and dark, in Spanish, for review
     * (`android-<movil|tableta>-<camino>-<paso>-<claro|oscuro>`), the engines playing «demo»/«demo-2» with their agents:
     *
     * - on the phone, the list, Settings, an engine's page and back twice (`motor-1-lista`, `motor-2-ajustes`, `motor-3-motor`,
     *   `motor-4-atras-ajustes`, `motor-5-atras-lista`), and five states of Agents.
     * - on the tablet, a session, Settings on Connection, an engine's page and back twice (`motor-1-sesion`,
     *   `motor-2-ajustes-conexion`, `motor-3-motor`, `motor-4-atras-conexion`, `motor-5-atras-sesion`), and the same agent settings.
     */
    @Test
    fun takesTheSettingsScreenshots() {
        assumeTrue("The settings set only when asked for", set == SET_SETTINGS)
        setAppLanguage(SPANISH)
        // The notice of engines hidden without Pro (which pairing two raised) dismissed, so it does not cover the screens.
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        FakeHosts.serveAgents(graph, pair, hosts)
        try {
            for (screen in listOf("movil", "tableta")) {
                val tablet = screen == "tableta"
                if (tablet) {
                    shell("wm size $WIDE_SIZE")
                    shell("wm density $TABLET_DENSITY")
                }
                for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
                    applyAppearance(appearance)
                    val mode = if (appearance == Appearance.Dark) "oscuro" else "claro"
                    fun step(name: String) = capture("android-$screen-$name-$mode")
                    graph.lastSettingsSection.value = SettingsSection.Connection
                    launch()
                    openSettings()
                    step("indice")
                    for ((name, tag) in listOf(
                        "general" to SettingsTestTags.GENERAL,
                        "cuenta" to SettingsTestTags.ACCOUNT,
                        "conversacion" to SettingsTestTags.CONVERSATION,
                        "notificaciones" to SettingsTestTags.NOTIFICATIONS,
                        "motores" to SettingsTestTags.CONNECTION,
                        "agentes" to SettingsTestTags.AGENTS,
                        "mcp" to SettingsTestTags.MCP,
                        "ayuda" to SettingsTestTags.ABOUT,
                    )) {
                        openRow(tag)
                        if (name == "agentes") ui.waitForTag(AgentsTestTags.agent("codex"))
                        Thread.sleep(700)
                        step(name)
                        if (name in listOf("conversacion", "notificaciones", "agentes", "mcp")) {
                            val metrics = instrumentation.targetContext.resources.displayMetrics
                            val x = metrics.widthPixels * 3 / 4
                            repeat(if (name == "conversacion") 2 else 1) { index ->
                                shell("input swipe $x ${metrics.heightPixels * 4 / 5} $x ${metrics.heightPixels / 4} 650")
                                Thread.sleep(450)
                                step("$name-${index + 2}")
                            }
                        }
                        if (!tablet) {
                            back()
                            ui.waitForTag(SettingsTestTags.ACCOUNT)
                        }
                    }
                    back()
                    ui.waitForTag(SessionsTestTags.LIST)
                    if (tablet) engineOnATablet(::step) else engineOnAPhone(::step)
                    agent(::step)
                }
            }
        } finally {
            shell("wm size reset")
            shell("wm density reset")
        }
    }

    @Test
    fun takesTheMcpScreenshots() {
        assumeTrue("The MCP set only when asked for", set == SET_MCP)
        setAppLanguage(SPANISH)
        graph.hiddenEngines.dismiss()
        pollUntil("the hidden engines' notice dismissed", TIMEOUT_MS, 100) { !graph.hiddenEngines.notice.value }
        try {
            for (screen in listOf("movil", "tableta")) {
                if (screen == "tableta") {
                    shell("wm size $WIDE_SIZE")
                    shell("wm density $TABLET_DENSITY")
                }
                for (appearance in listOf(Appearance.Light, Appearance.Dark)) {
                    activity?.close()
                    activity = null
                    applyAppearance(appearance)
                    val mode = if (appearance == Appearance.Dark) "oscuro" else "claro"
                    runBlocking {
                        pair.first.control.reset()
                        graph.settings.setSettingsEngine(hosts.first.id)
                    }
                    graph.lastSettingsSection.value = SettingsSection.Connection
                    launch()
                    showSessions()
                    openSettings()
                    openRow(SettingsTestTags.MCP)
                    mcp { capture("android-$screen-mcp$it-$mode") }
                }
            }
        } finally {
            shell("wm size reset")
            shell("wm density reset")
        }
    }

    private fun mcp(step: (String) -> Unit) {
        val context = instrumentation.targetContext
        fun button(id: Int) = compose.onNodeWithText(context.getString(id)).performClick()
        fun fill(tag: String, value: String) {
            ui.waitForTag(tag)
            compose.onNodeWithTag(tag).performTextReplacement(value)
            // The dialog owns the input window, so the activity's insets alone miss its keyboard.
            compose.waitForIdle()
            Thread.sleep(SETTLE_MS)
            if ("mInputShown=true" in shell("dumpsys input_method")) shell("input keyevent KEYCODE_BACK")
        }
        ui.waitForTag("mcp-row-docs")
        step("List")
        openRow("mcp-row-docs")
        ui.waitForTag("mcp-line")
        step("Edit")
        openRow("mcp-remove")
        ui.waitFor(hasText(context.getString(R.string.mcp_global_remove_detail)))
        step("Remove")
        shell("input keyevent KEYCODE_BACK")
        compose.waitForIdle()
        fill("mcp-line", "https://other.example/mcp")
        ui.waitFor(hasText(context.getString(R.string.mcp_change_keys)))
        step("Destination")
        button(R.string.cancel)
        openRow("mcp-add")
        ui.waitForTag("mcp-paste")
        step("Paste")
        fill("mcp-paste", "https://")
        ui.tap("mcp-next")
        ui.waitFor(hasText(context.getString(R.string.engine_text_mcp_paste_invalid)))
        step("Error")
        fill("mcp-paste", "npx -y maps-mcp")
        ui.tap("mcp-next")
        ui.waitForTag("mcp-line")
        step("Review")
        button(R.string.cancel)
        openRow("mcp-add")
        fill("mcp-paste", """{"mcpServers":{"maps":{"url":"https://maps.example/mcp"},"weather":{"url":"https://weather.example/mcp"}}}""")
        ui.tap("mcp-next")
        ui.waitForTag("mcp-choice-maps")
        step("Many")
        ui.tap("mcp-choice-maps")
        ui.tap("mcp-save")
        ui.waitForTag("mcp-added")
        step("Added")
        button(R.string.done)
        openRow("mcp-switch-docs")
        ui.waitForTag("mcp-pending")
        compose.onNodeWithTag("mcp-pending").performScrollTo()
        step("Pending")
        ui.tap("mcp-engine")
        ui.tap("mcp-engine-" + hosts.second.id)
        ui.waitForTag("mcp-add")
        graph.connections.disconnect(hosts.second.id)
        try {
            ui.waitFor(hasText(context.getString(R.string.engine_remedy_unreachable)))
            step("Offline")
        } finally {
            graph.connections.connect(hosts.second.id)
            ui.waitForTag("mcp-add")
        }
    }

    private fun engineOnAPhone(step: (String) -> Unit) {
        showSessions()
        step("motor-1-lista")
        openSettings()
        openRow(SettingsTestTags.CONNECTION)
        step("motor-2-ajustes")
        openEngine()
        step("motor-3-motor")
        back()
        ui.waitForTag(SettingsTestTags.HOST)
        step("motor-4-atras-ajustes")
        back()
        back()
        ui.waitForTag(SessionsTestTags.LIST)
        step("motor-5-atras-lista")
    }

    private fun engineOnATablet(step: (String) -> Unit) {
        val koecode = ref("koecode")
        ui.openSession(koecode)
        ui.settleOnChat(koecode)
        // The gear is in the list's top bar, out of the project.
        ui.tap(SessionsTestTags.PROJECT_BACK)
        step("motor-1-sesion")
        openSettings()
        ui.tap(SettingsTestTags.CONNECTION)
        ui.waitForTag(SettingsTestTags.HOST)
        step("motor-2-ajustes-conexion")
        openEngine()
        step("motor-3-motor")
        back()
        ui.waitForTag(SettingsTestTags.HOST)
        step("motor-4-atras-conexion")
        back()
        ui.waitForTag(ChatTestTags.page(koecode))
        ui.waitForTag(SessionsTestTags.LIST)
        step("motor-5-atras-sesion")
    }

    /** The first engine's page, from its row. */
    private fun openEngine() {
        compose.onNode(hasTestTag(SettingsTestTags.HOST) and hasText(FakeHosts.DEMO_HOST)).performClick()
        ui.waitUntilGone(hasTestTag(SettingsTestTags.HOST))
    }

    /** The same expandable rows and registration dialog as on a paired device. */
    private fun agent(step: (String) -> Unit) {
        val context = instrumentation.targetContext
        openSettings()
        openRow(SettingsTestTags.AGENTS)
        ui.waitForTag(AgentsTestTags.agent("codex"))
        step("agente-1-agentes")
        compose.onNodeWithTag(AgentsTestTags.agent("codex")).performScrollTo().performClick()
        ui.waitForTag(AgentsTestTags.MODE)
        step("agente-2-agente")
        openRow(AgentsTestTags.agent("codex"))
        openRow(AgentsTestTags.ADD)
        ui.waitForTag(AgentsTestTags.ADD_NAME)
        step("agente-3-anadir")
        compose.onNodeWithTag(AgentsTestTags.ADD_NAME).performTextInput("Atlas")
        compose.onNodeWithTag(AgentsTestTags.ADD_COMMAND).performTextInput("atlas acp")
        ui.tap(AgentsTestTags.ADD_CONFIRM)
        ui.waitFor(hasText(context.getString(R.string.agents_check_failed)))
        if (keyboardUp()) shell("input keyevent KEYCODE_BACK")
        step("agente-4-fallo")
        compose.onNodeWithText(context.getString(R.string.cancel)).performClick()
        val selected = graph.client.state.value.engines.first { it.isConnected }.engineId
        graph.connections.disconnect(selected)
        try {
            ui.waitFor(hasText(context.getString(R.string.engine_remedy_unreachable)))
            step("agente-5-sin-conexion")
        } finally {
            graph.connections.connect(selected)
            ui.waitForTag(AgentsTestTags.RECHECK)
        }
    }

    /**
     * The app in [appearance], once its configuration says so: AppGraph applies it as the app's night mode, which
     * Compose and the -night drawables read (as FirstRunScreenshotsTest.setNight waits for the system's). Every set
     * changes the theme through it, as the screen takes the new one only once the activity is recreated: with an
     * activity open, it also waits for the new one, resumed in that mode, and for Compose to be idle in it.
     */
    private fun applyAppearance(appearance: Appearance) {
        runBlocking { graph.settings.setAppearance(appearance) }
        val wanted = if (appearance == Appearance.Dark) Configuration.UI_MODE_NIGHT_YES else Configuration.UI_MODE_NIGHT_NO
        pollUntil("the app's night mode for ${appearance.key}", TIMEOUT_MS, 100) {
            (instrumentation.targetContext.applicationContext.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK) == wanted
        }
        val open = activity ?: return
        pollUntil("the activity recreated for ${appearance.key}", TIMEOUT_MS, 100) {
            var night = -1
            runCatching { open.onActivity { night = it.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK } }
            night == wanted && open.state == Lifecycle.State.RESUMED
        }
        compose.waitForIdle()
    }

    private fun launchHome() {
        activity?.close()
        activity = ActivityScenario.launch(MainActivity::class.java)
        ui.waitFor(hasTestTag(HomeTestTags.SCREEN))
    }

    /** The app in [tag]'s language (null: the system's again), as Settings › Apps › Language does. */
    private fun setAppLanguage(tag: String?) {
        val locales = instrumentation.targetContext.getSystemService(LocaleManager::class.java)
        locales.applicationLocales = tag?.let(LocaleList::forLanguageTags) ?: LocaleList.getEmptyLocaleList()
        if (tag == null) return
        pollUntil("the app in $tag", TIMEOUT_MS, 100) {
            instrumentation.targetContext.applicationContext.resources.configuration.locales[0].language == tag
        }
    }

    /** Whether the terminal on screen shows [text]. */
    private fun terminalShows(text: String): Boolean {
        var shown = ""
        activity?.onActivity { activity ->
            shown = findTerminal(activity.window.decorView)?.mEmulator?.screen?.transcriptText.orEmpty()
        }
        return text in shown
    }

    private fun findTerminal(view: android.view.View): com.termux.view.TerminalView? = when (view) {
        is com.termux.view.TerminalView -> view
        is android.view.ViewGroup -> (0 until view.childCount).firstNotNullOfOrNull { findTerminal(view.getChildAt(it)) }
        else -> null
    }

    private fun ref(name: String): SessionRef = FakeHosts.ref(graph, hosts.first.id, name)

    /** The first engine's projects, every card there. */
    private fun showSessions() {
        ui.showList(hosts.first.id)
        graph.client.state.value.engine(hosts.first.id)!!.state.projects.keys.forEach { ui.waitForTag(SessionsTestTags.project(it)) }
    }

    private fun launch() {
        activity?.close()
        activity = ActivityScenario.launch(MainActivity::class.java)
        ui.waitFor(hasTestTag(SessionsTestTags.LIST))
    }

    /** The keyboard is on screen. */
    private fun keyboardUp(): Boolean {
        var up = false
        activity?.onActivity { activity ->
            up = ViewCompat.getRootWindowInsets(activity.window.decorView)?.isVisible(WindowInsetsCompat.Type.ime()) == true
        }
        return up
    }

    /** The whole screen (status bar included) as `<folder>/<name>.png`, once everything settled. */
    private fun capture(name: String) {
        compose.waitForIdle()
        Thread.sleep(SETTLE_MS)
        shell("screencap -p $folder/$name.png")
    }

    /** What the Play set waits for and shows in each language (the scenario's texts: testing/fake-engine, StoreScenario). */
    private class PlayTexts(
        val voiceLanguage: String,
        /** The sessions of the finished turn and of the question. */
        val recipes: String,
        val photos: String,
        /** Part of the finished turn's last answer. */
        val answer: String,
        /** A task of the board. */
        val task: String,
        val changedFile: String,
        /** What the recipes' agent prints in its terminal (an agent's session, in its colours). */
        val terminal: String,
        val terminalLastLine: String,
        /** The titles of the alerts of what has ended: a session and a plan. */
        val garden: String,
        val finishedPlan: String,
    ) {
        companion object {
            fun of(language: String): PlayTexts = when (language) {
                SPANISH -> PlayTexts(
                    voiceLanguage = "es-ES", recipes = "Recetas", photos = "Fotos",
                    answer = "Con 3G simulado", task = "Miniaturas en la vista de detalle", changedFile = "src/api/recetas.ts",
                    terminal = transcript(
                        "La lista de recetas tarda mucho en cargar", "ListaRecetas.tsx", "24 líneas", "recetas.ts", "fetchRecetas",
                        "Pide las 400 recetas de golpe.", "La pagino de 20 en 20.", "Listo: carga en menos de 1 s.",
                    ),
                    terminalLastLine = "Listo: carga en menos de 1 s.",
                    garden = "Diario del huerto", finishedPlan = "Buscador del blog",
                )
                ENGLISH -> PlayTexts(
                    voiceLanguage = "en-US", recipes = "Recipes", photos = "Photos",
                    answer = "On simulated 3G", task = "Thumbnails in the detail view", changedFile = "src/api/recipes.ts",
                    terminal = transcript(
                        "The recipe list takes ages to load", "RecipeList.tsx", "24 lines", "recipes.ts", "fetchRecipes",
                        "It asks for all 400 at once.", "Paging it 20 at a time.", "Done: it loads in under 1 s.",
                    ),
                    terminalLastLine = "Done: it loads in under 1 s.",
                    garden = "Garden diary", finishedPlan = "Blog search",
                )
                else -> throw IllegalArgumentException("No screenshots in $language (es, en)")
            }

            /** An agent's turn in a terminal: the prompt, its steps with their tools, and its answer. */
            private fun transcript(
                prompt: String, list: String, read: String, calls: String, fetch: String, found: String, fixing: String, done: String,
            ): String = buildString {
                val dot = "\u001b[38;5;208m●\u001b[0m"
                val dim = "\u001b[2m"
                val off = "\u001b[0m"
                fun say(text: String) = append("$dot $text\r\n\r\n")
                fun tool(name: String, about: String) = append("$dot \u001b[1m$name\u001b[0m($about)\r\n")
                append("$prompt\r\n\r\n")
                tool("Read", list)
                append("$dim  └ $read$off\r\n\r\n")
                say(found)
                say(fixing)
                tool("Edit", calls)
                append("    \u001b[31m- $fetch()$off\r\n")
                append("    \u001b[32m+ $fetch(page, 20)$off\r\n\r\n")
                tool("Bash", "npm test")
                append("$dim  └ 42 passed$off\r\n\r\n")
                say(done)
                append("\u001b[1;36m>\u001b[0m ")
            }
        }
    }

    private companion object {
        const val ARG_FOLDER = "koecodeScreenshots"
        const val ARG_SET = "koecodeScreenshotsSet"
        const val ARG_LANGUAGE = "koecodeScreenshotsLanguage"
        const val SET_APP = "app"
        const val SET_TERMINAL = "terminal"
        const val SET_PLAY = "play"
        const val SET_MICROPHONE = "microphone"

        /** The plan of «store» (testing/fake-engine, StoreDemo). */
        const val STORE_PLAN = 1L
        const val MAX_UNFOLDED = 4
        const val VIDEO_PAUSE_MS = 2_000L
        /** With a question read aloud on the way. */
        const val VOICE_TIMEOUT_MS = 90_000L
        const val SET_KOE = "koe"
        const val SET_PREVIEW = "preview"
        const val SET_FILES = "files"

        /** The fake engine's file outside the project (FakeDomain.DEMO_OUTSIDE_FILE). */
        const val OUTSIDE_FILE = "/home/dev/documentos/plan-lanzamiento.md"
        const val SET_TASKS = "tasks"
        const val SET_PLANS = "plans"

        /** «plans»' two plans, the step to wait for once its blocks are unfolded and one below it (testing/fake-engine, LongPlan). */
        const val PLANS_RUNNING = 21L
        const val PLANS_COMPLETED = 20L
        const val PLANS_UNFOLDED_STEP = 1L
        const val PLANS_LOWER_STEP = 20L
        const val PLANS_REVIEW = 13L
        const val PLANS_CONTRACT = 36L
        const val SET_CHAT = "chat"

        /** The sessions of «chat-thread» and the final message of a finished turn (testing/fake-engine ChatThreadSessions). */
        const val CHAT_ACP_WORKING = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d50"
        const val CHAT_ACP_PERMISSION = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d51"
        const val CHAT_ACP_FAILURE = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d53"
        const val CHAT_ACP_LONG = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d54"
        const val CHAT_ACP_DONE = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d52"
        const val CHAT_CLAUDE_WORKING = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d60"
        const val CHAT_CLAUDE_PERMISSION = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d61"
        const val CHAT_CLAUDE_DONE = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d62"
        const val CHAT_THREAD_FINAL_ID = "a2"

        /** A tablet's screen in portrait for the wide board: 800 × 1200 dp. */
        const val TABLET_SIZE = "1600x2400"
        const val TABLET_DENSITY = 320

        /** A tablet's screen in landscape, wide enough for the two panes: 1280 × 800 dp. */
        const val WIDE_SIZE = "2560x1600"
        const val SET_ALERTS = "alerts"
        const val SET_PRO = "pro"
        const val SET_HOME = "home"
        const val SET_VOICE = "voice"
        const val SET_MCP = "mcp"
        const val SET_GENERAL = "general"
        const val SET_SETTINGS = "settings"

        const val ARG_PRO_SERVICE = "koecodeProService"
        /** The account of each language's run, both on the same appsim. */
        val PRO_EMAILS = mapOf(SPANISH to "ana@example.com", ENGLISH to "ann@example.com")
        /** The notification shade, down and drawn. */
        const val NOTIFICATIONS_SETTLE_MS = 1_500L
        /** The permission, the question and an escalation at least (the blocks too, «koe-sessions» has three). */
        const val MIN_ALERTS_SHOWN = 3
        /** From the slow PDF's first range: some of it there, most of it still coming (FakeFiles.SLOW_RANGE_MS a range). */
        const val DOWNLOAD_UNDER_WAY_MS = 1_500L
        /** The order item of web's chat and api's denied tool (scenario «koe-sessions»: testing/fake-engine KoeSessions). */
        const val KOE_DENIED_TOOL_ID = "toolu_01PURGE"
        const val SPANISH = "es"
        const val ENGLISH = "en"
        /** The tool of koecode's chat (the fixture chat.upsert@tool_diff: an Edit with its diff). */
        const val TOOL_ID = "toolu_01EDIT"
        const val TIMEOUT_MS = 30_000L
        const val SETTLE_MS = 800L
    }
}
