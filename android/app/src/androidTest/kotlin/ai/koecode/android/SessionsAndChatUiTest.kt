// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.common.key

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.chat.page
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.sessions.SessionAction
import ai.koecode.android.feature.sessions.action
import ai.koecode.android.feature.sessions.session
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.koewire.Alert
import ai.koecode.koewire.SessionStatus
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.hasKoeFootprint
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.GitTestTags
import ai.koecode.testtags.SessionsTestTags
import android.os.SystemClock
import android.view.InputDevice
import android.view.KeyCharacterMap
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.click
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performKeyPress
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeRight
import androidx.compose.ui.test.hasStateDescription
import androidx.compose.ui.test.assertIsFocused
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The sessions and the chat on the emulator, against two fake
 * engines playing the scenarios «demo» and «demo-2», built from the KoeWire fixtures ([FakeHosts.pairs]).
 *
 * The scenarios: the list with two engines (each one's chip of the engine strip), «Lo que te espera» (both engines'
 * items, newest first, and an escalation answered from it), Koe's footprint from the chat's and the list's menus,
 * entering a session and sending a message, answering a permission, answering a question and cancelling one, clearing and closing a session from the chat's menu,
 * pulling the list down, and an engine that falls.
 *
 * scripts/check.sh runs them with `KOECODE_CHECK_DEVICE=<serial>`, starting the hosts; by hand:
 *
 *     scripts/fake-hosts.sh --scenario demo --second --keep-window-open
 *     ./gradlew connectedDebugAndroidTest \
 *         -Pandroid.testInstrumentationRunnerArguments.koecodeFakeEngine=10.0.2.2:8767 \
 *         -Pandroid.testInstrumentationRunnerArguments.koecodeFakeEngine2=10.0.2.2:8768
 *
 * Without hosts the tests are skipped.
 */
@RunWith(Parameterized::class)
class SessionsAndChatUiTest(private val pair: HostPair?) {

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

    // --- The list with two engines -------------------------------------------------------------------

    @Test
    fun listShowsEachEngineWithItsProjectsAndNeedingYou() {
        val first = app.hosts.first.id
        val second = app.hosts.second.id

        // Each engine's projects, and in each its sessions (the main one first).
        mapOf(first to listOf("koecode", "api", "web", "docs"), second to listOf("backend", "infra")).forEach { (engineId, names) ->
            names.forEach { name ->
                val session = ref(engineId, name)
                ui.showProjectOf(session)
                ui.scrollTo(SessionsTestTags.session(session))
            }
        }
        // The first engine's main session is first in its project.
        ui.showProjectOf(ref(first, "koecode"))
        assertEquals(
            SessionsTestTags.session(ref(first, "koecode")),
            compose.onAllNodes(isSessionCard()).fetchSemanticsNodes().first().config[SemanticsProperties.TestTag],
        )

        // «Lo que te espera», of the first engine: api's permission and web's question; koecode waits for nothing.
        ui.showList(first, SessionListFilter.Inbox)
        ui.waitForTag(SessionsTestTags.WAITING)
        listOf("api", "web").forEach { name -> ui.scrollTo(ui.waitingTag(ref(first, name))) }
        assertTrue("koecode is not waiting for the user", waitingOf(first).none { it.sessionId == ref(first, "koecode").sessionId })
    }

    // --- «Lo que te espera» ---------------------------------------------------------------------------

    @Test
    fun waitingListsBothEnginesNewestFirstAndAnswersAnEscalation() {
        val first = app.hosts.first.id
        val second = app.hosts.second.id
        ui.waitForTag(SessionsTestTags.LIST)
        // Both engines: the chip of none chosen, the view «Lo que te espera».
        if (ui.exists(SessionsTestTags.PROJECT_BACK)) ui.tap(SessionsTestTags.PROJECT_BACK)
        ui.tap(SessionsTestTags.filter(SessionListFilter.Inbox.name.lowercase()))
        ui.waitForTag(SessionsTestTags.WAITING)

        // What the engines list, as they list it: api's permission and web's question on the first; infra's
        // question and Koe's escalation on the second. The count on the selector is their sum.
        val expected = (waitingOf(first).map { first to it } + waitingOf(second).map { second to it })
            .sortedByDescending { it.second.since }
        assertEquals(4, expected.size)
        ui.waitFor(hasTestTag(SessionsTestTags.WAITING_COUNT) and hasText("4"))
        expected.forEach { (engineId, alert) -> ui.scrollTo(SessionsTestTags.waiting(engineId, alert.id)) }
        // Newest at the top, oldest at the bottom (the user's choice).
        ui.scrollTo(SessionsTestTags.waiting(expected.first().first, expected.first().second.id))
        val shown = compose.onAllNodes(isWaitingItem()).fetchSemanticsNodes()
            .sortedBy { it.positionInRoot.y }
            .map { it.config[SemanticsProperties.TestTag] }
        assertEquals(expected.map { (engineId, alert) -> SessionsTestTags.waiting(engineId, alert.id) }, shown)

        // Koe's escalation answers from its sheet; the engine closes it and it leaves the list.
        val escalation = expected.first { it.second.decisionId != null }
        ui.scrollTo(SessionsTestTags.waiting(escalation.first, escalation.second.id))
        compose.onNode(hasTestTag(SessionsTestTags.waiting(escalation.first, escalation.second.id))).performClick()
        ui.waitForTag(SessionsTestTags.DECISION_DETAIL)
        ui.tap(SessionsTestTags.decisionOption(0))
        ui.waitUntilGone(hasTestTag(SessionsTestTags.waiting(escalation.first, escalation.second.id)))
        ui.waitFor(hasTestTag(SessionsTestTags.WAITING_COUNT) and hasText("3"))
    }

    @Test
    fun aWaitingSessionAndItsProjectHaveTheBellUntilItIsAnswered() {
        val api = ref(app.hosts.first.id, "api")
        ui.showList(api.engineId)
        ui.scrollTo(SessionsTestTags.project(projectOf(api)))
        waitForBell(SessionsTestTags.project(projectOf(api)), shown = true)
        ui.showProjectOf(api)
        waitForBell(SessionsTestTags.session(api), shown = true)
        waitForBell(SessionsTestTags.session(ref(api.engineId, "koecode")), shown = false)

        ui.openSession(api)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(api)))
        ui.waitFor(page and hasTestTag(ChatTestTags.ALLOW))
        compose.onNode(page and hasTestTag(ChatTestTags.ALLOW)).performClick()
        ui.waitUntilGone(page and hasTestTag(ChatTestTags.PERMISSION_CARD))
        app.back()
        ui.showProjectOf(api)
        waitForBell(SessionsTestTags.session(api), shown = false)
    }

    /** The row tagged [tag], as a screen reader reads it (one node), says that it waits, or not. */
    private fun waitForBell(tag: String, shown: Boolean) {
        val bell = hasContentDescription(text(R.string.attention_waiting))
        compose.waitUntil(UI_TIMEOUT_MS) {
            compose.onAllNodes(hasTestTag(tag) and if (shown) bell else !bell).fetchSemanticsNodes().isNotEmpty()
        }
    }

    // --- Koe's footprint ------------------------------------------------------------------------------

    @Test
    fun givesASessionToKoeAndTakesItBack() {
        val backend = ref(app.hosts.second.id, "backend")
        ui.openSession(backend)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(backend)))
        ui.waitFor(page and hasText("Pasa los tests de integración", substring = true))
        assertTrue("backend starts without Koe's footprint", !ui.exists(ChatTestTags.KOE_FOOTPRINT))

        // «Llévala tú, Koe»: the engine sets the footprint, and the chat's header shows 🦊.
        ui.tap(ChatTestTags.MORE)
        ui.tap(ChatTestTags.GIVE_TO_KOE)
        ui.waitForTag(ChatTestTags.KOE_FOOTPRINT)
        pollUntil("backend with Koe's footprint ($pair)", UI_TIMEOUT_MS, intervalMs = 100) { session(backend).hasKoeFootprint }

        // «La llevo yo»: gone again.
        ui.tap(ChatTestTags.MORE)
        ui.tap(ChatTestTags.TAKE_FROM_KOE)
        ui.waitUntilGone(hasTestTag(ChatTestTags.KOE_FOOTPRINT))
        pollUntil("backend without Koe's footprint ($pair)", UI_TIMEOUT_MS, intervalMs = 100) { !session(backend).hasKoeFootprint }
    }

    @Test
    fun givesASessionToKoeFromTheListMenu() {
        val backend = ref(app.hosts.second.id, "backend")
        ui.showProjectOf(backend)
        ui.scrollTo(SessionsTestTags.session(backend))
        assertTrue("backend starts without Koe's footprint", !ui.exists(SessionsTestTags.koeFootprint(backend.sessionId)))

        // The card's menu (a long press): «Llévala tú, Koe»; its row then shows 🦊, and the menu offers «La llevo yo».
        compose.onNode(hasTestTag(SessionsTestTags.session(backend))).performTouchInput { longClick() }
        ui.tap(SessionsTestTags.action(SessionAction.GiveToKoe))
        ui.waitForTag(SessionsTestTags.koeFootprint(backend.sessionId))
        compose.onNode(hasTestTag(SessionsTestTags.session(backend))).performTouchInput { longClick() }
        ui.tap(SessionsTestTags.action(SessionAction.TakeFromKoe))
        ui.waitUntilGone(hasTestTag(SessionsTestTags.koeFootprint(backend.sessionId)))
        assertTrue(!session(backend).hasKoeFootprint)
    }

    // --- Entering a session and sending a message ----------------------------------------------------

    @Test
    fun entersASessionAndSendsAMessage() {
        val koecode = ref(app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(koecode)))

        // The history: the prompt, and the answer in markdown.
        ui.waitFor(page and hasText("Arregla el test de a.go"))
        ui.waitFor(page and hasText("Listo: el test pasa.", substring = true))

        compose.onNode(page and hasTestTag(ChatTestTags.INPUT)).performTextInput("Hola desde el emulador")
        compose.onNode(page and hasTestTag(ChatTestTags.SEND)).performClick()

        // The prompt in the chat, then the agent's answer.
        ui.waitFor(page and hasText("Hola desde el emulador"))
        ui.waitFor(page and hasText("Recibido: Hola desde el emulador. Hecho.", substring = true))
    }

    @Test
    fun swipeAcrossProjectsAndEnginesAndSend() {
        val first = app.hosts.first.id
        val docs = ref(first, "docs")
        val earlier = ref(first, "koecode")
        // The fake engines retain their identities across runs. Seed a known history
        // with the last two sessions reversed from Active so the test observes it.
        val second = app.hosts.second.id
        runBlocking {
            listOf(earlier, ref(first, "api"), ref(first, "web"), docs, ref(second, "infra"), ref(second, "backend"))
                .forEach { graph.settings.recordInteraction(it.key) }
        }
        val pager = compose.onNode(hasTestTag(ChatTestTags.PAGER))
        fun at(name: String, index: Int, count: Int = 6) {
            val position = context.getString(R.string.chat_page_position, index, count)
            ui.waitFor(hasStateDescription(position) and hasAnyDescendant(hasText(name)))
            val engine = if (name == "backend" || name == "infra") app.hosts.second.id else first
            compose.onNode(hasTestTag(ChatTestTags.page(ref(engine, name)))).assertIsDisplayed()
        }
        ui.openSession(docs)
        at("docs", 4)
        pager.performTouchInput { swipeRight() }
        at("web", 3)
        pager.performTouchInput { swipeRight() }
        at("api", 2)
        pager.performTouchInput { swipeLeft() }
        at("web", 3)
        pager.performTouchInput { swipeLeft() }
        at("docs", 4)
        pager.performTouchInput { swipeLeft() }
        at("infra", 5)
        pager.performTouchInput { swipeRight() }
        at("docs", 4)

        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(docs)))
        val input = compose.onNode(page and hasTestTag(ChatTestTags.INPUT))
        input.performClick()
        awaitKeyboard(app.activity!!, input)
        input.performTextInput("draft")
        runBlocking { graph.dispatcher.close(earlier) }
        at("docs", 3, 5)
        runBlocking { graph.dispatcher.start(earlier) }
        at("docs", 4)
        input.assertIsFocused()
        ui.waitFor(page and hasText("draft"))
        compose.onNode(page and hasTestTag(ChatTestTags.SEND)).performClick()
        at("docs", 6)
        input.assertIsFocused()
        awaitKeyboard(app.activity!!, input)
        repeat(2) {
            pager.performTouchInput { swipeRight() }
            at("backend", 5)
            pager.performTouchInput { swipeLeft() }
            at("docs", 6)
        }
    }

    @Test
    fun streamingAcrossScreens() {
        val chat = ref(app.hosts.first.id, "koecode")
        val control = requireNotNull(pair).first.control
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(chat)))
        val viewport = compose.onNode(page and hasTestTag(ChatTestTags.CONVERSATION))
        fun capture(name: String) {
            if (InstrumentationRegistry.getArguments().getString("chatShots") != "true") return
            compose.waitForIdle()
            val image = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            context.openFileOutput("$name.png", 0).use { image.compress(android.graphics.Bitmap.CompressFormat.PNG, 100, it) }
            image.recycle()
        }
        fun stream(lines: Int) {
            val text = (1..lines).joinToString("\n\n") { "Streaming line $it." }
            control.reply(chat.sessionId, "response", text)
            compose.waitUntil(UI_TIMEOUT_MS) {
                (graph.client.state.value.chat(chat).entries.lastOrNull() as? ChatEntry.Assistant)?.text == text
            }
        }
        val failures = mutableListOf<String>()
        fun assertEnd(lines: Int) {
            compose.waitForIdle()
            val marker = page and hasText("Streaming line $lines.", substring = true)
            val bounds = viewport.fetchSemanticsNode().boundsInRoot
            val last = compose.onAllNodes(marker).fetchSemanticsNodes().singleOrNull()
            if (last == null || last.boundsInRoot.height <= 0 ||
                last.positionInRoot.y + last.size.height > bounds.bottom + 1
            ) failures.add("Line $lines outside viewport")
        }
        repeat(30) { control.reply(chat.sessionId, "history-$it", "History entry $it") }
        control.reply(chat.sessionId, "response", "Streaming line 1.")
        ui.openSession(chat)
        ui.settleOnChat(chat)
        assertEnd(1)
        capture("0-entry")
        stream(40)
        assertEnd(40)
        capture("1-chat")
        ui.openPlace(ProjectPlace.Git)
        ui.waitForTag(GitTestTags.LIST)
        stream(60)
        capture("2-git")
        app.back()
        ui.waitFor(page and hasTestTag(ChatTestTags.CONVERSATION))
        capture("3-return")
        assertEnd(60)
        stream(70)
        assertEnd(70)
        assertTrue(failures.joinToString(), failures.isEmpty())
        viewport.performTouchInput {
            swipe(Offset(centerX, height * 0.3f), Offset(centerX, height * 0.6f), durationMillis = 600)
        }
        // The reply's unclipped top tracks the same line as the engine extends it below the viewport.
        fun replyBounds() = compose.onNode(page and hasTestTag(ChatTestTags.entry("response"))).getUnclippedBoundsInRoot()
        val bounds = replyBounds()
        assertTrue(bounds.bottom > viewport.getUnclippedBoundsInRoot().bottom)
        val before = bounds.top
        capture("4-reading")
        stream(80)
        capture("5-reading")
        assertEquals(before, replyBounds().top)
        ui.openPlace(ProjectPlace.Git)
        ui.waitForTag(GitTestTags.LIST)
        stream(90)
        app.back()
        ui.waitFor(page and hasTestTag(ChatTestTags.CONVERSATION))
        capture("6-reading")
        assertEquals(before, replyBounds().top)
    }

    // --- Return on a hardware keyboard ---------------------------------------------------------------

    /**
     * The chat bar's Return: a hardware keyboard's sends, with Shift it breaks
     * the line, and the on-screen keyboard's breaks the line too (the button sends).
     */
    @Test
    fun aHardwareReturnSendsAndShiftOrTheScreenKeyboardBreaksTheLine() {
        val page = openKoecodeChat()
        val input = compose.onNode(page and hasTestTag(ChatTestTags.INPUT))
        input.performClick()
        input.performTextInput("una")
        input.performKeyPress(enter(hardware = true, shift = true))
        input.performTextInput("dos")
        input.performKeyPress(enter(hardware = false))
        input.performTextInput("tres")
        input.assert(hasText("una\ndos\ntres"))

        input.performKeyPress(enter(hardware = true))
        // Sent: the field empties and the prompt is in the chat, its line breaks kept.
        ui.waitFor(page and hasText("una\ndos\ntres") and !hasTestTag(ChatTestTags.INPUT))
        input.assert(hasText(""))
    }

    /** A Return's press, from a hardware keyboard (a device of its own) or from the on-screen keyboard's IME. */
    private fun enter(hardware: Boolean, shift: Boolean = false): KeyEvent {
        val now = SystemClock.uptimeMillis()
        val native = android.view.KeyEvent(
            now, now, android.view.KeyEvent.ACTION_DOWN, android.view.KeyEvent.KEYCODE_ENTER, 0,
            if (shift) android.view.KeyEvent.META_SHIFT_ON or android.view.KeyEvent.META_SHIFT_LEFT_ON else 0,
            if (hardware) HARDWARE_KEYBOARD_ID else KeyCharacterMap.VIRTUAL_KEYBOARD, 0,
            if (hardware) 0 else android.view.KeyEvent.FLAG_SOFT_KEYBOARD,
            InputDevice.SOURCE_KEYBOARD,
        )
        return KeyEvent(native)
    }

    // --- Typing with the keyboard on screen -----------------------------------------------------------

    /**
     * The keyboard comes up as on the iPhone: the header stays where it was, and the list and the bar go up
     * just what the keyboard takes (the window is not panned too: the gap was counted twice).
     */
    @Test
    fun theKeyboardLiftsTheBarAndLeavesTheHeader() {
        val page = openKoecodeChat()
        val back = hasContentDescription(text(R.string.back))
        val headerTop = compose.onAllNodes(back).onFirst().fetchSemanticsNode().positionOnScreen.y

        val input = compose.onNode(page and hasTestTag(ChatTestTags.INPUT))
        input.performClick()
        val activity = app.activity!!
        awaitKeyboard(activity, input)
        assertEquals(headerTop, compose.onAllNodes(back).onFirst().fetchSemanticsNode().positionOnScreen.y, 1f)
        // The last message is still on screen, above the bar.
        compose.onNode(page and LAST_ANSWER).assertIsDisplayed()
    }

    /**
     * The keyboard goes as in the chat apps of reference: a tap on the conversation that nothing
     * there answers, or a drag down into the bar. A scroll inside it and a long press on a message keep it, but
     * selecting text takes it; the draft stays and the last message stays on screen.
     */
    @Test
    fun aTapOrADragDownHidesTheKeyboardAndKeepsTheDraft() {
        val page = openKoecodeChat()
        val answer = compose.onNode(page and LAST_ANSWER)
        val input = compose.onNode(page and hasTestTag(ChatTestTags.INPUT))
        val conversation = compose.onNode(page and hasTestTag(ChatTestTags.CONVERSATION))
        val activity = app.activity!!
        fun openKeyboard() {
            input.performClick()
            awaitKeyboard(activity, input)
        }
        fun stillUp(what: String) {
            compose.waitForIdle()
            SystemClock.sleep(KEYBOARD_SETTLE_MS)
            assertTrue("$what keeps the keyboard", activity.keyboard().up)
        }
        fun hiddenBy(what: String) {
            pollUntil("the keyboard hidden by $what", UI_TIMEOUT_MS, 100) { !activity.keyboard().up }
            input.assert(hasText("borrador"))
            answer.assertIsDisplayed()
        }

        openKeyboard()
        input.performTextInput("borrador")
        conversation.performTouchInput { swipe(Offset(centerX, height * 0.3f), Offset(centerX, height * 0.6f)) }
        // Select the first prompt while the drag has paused bottom following and brought it into view.
        assertTrue("scrolling back to the prompt keeps the keyboard", activity.keyboard().up)
        compose.onNode(page and hasText("Arregla el test de a.go")).assertIsDisplayed().performTouchInput { longClick() }
        hiddenBy("selecting a message's text")

        openKeyboard()
        conversation.performTouchInput { swipe(Offset(centerX, height * 0.6f), Offset(centerX, height * 0.3f)) }
        stillUp("a scroll inside the conversation")
        answer.performTouchInput { longClick() }
        stillUp("a long press on a message")

        // A tap where nothing answers: the conversation's bottom margin, under the last message.
        conversation.performTouchInput { click(Offset(centerX, height - 3 * density)) }
        hiddenBy("a tap")

        openKeyboard()
        conversation.performTouchInput { swipe(Offset(centerX, height * 0.5f), Offset(centerX, height + 40 * density)) }
        hiddenBy("a drag into the bar")
    }

    private fun awaitKeyboard(activity: ActivityScenario<MainActivity>, input: SemanticsNodeInteraction) {
        // Above the keyboard by the bar's padding, once its animation ended.
        pollUntil("the bar just above the keyboard", UI_TIMEOUT_MS, 100) {
            val keyboard = activity.keyboard()
            val field = input.fetchSemanticsNode()
            val gap = keyboard.top - (field.positionOnScreen.y + field.size.height)
            keyboard.up && gap >= 0 && gap <= 24 * density
        }
    }

    /** koecode's chat, open on its last answer: its page's matcher. */
    private fun openKoecodeChat(): SemanticsMatcher {
        val koecode = ref(app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        return hasAnyAncestor(hasTestTag(ChatTestTags.page(koecode))).also { ui.waitFor(it and LAST_ANSWER) }
    }

    // --- Answering a permission ----------------------------------------------------------------------

    @Test
    fun answersAPermission() {
        val api = ref(app.hosts.first.id, "api")
        ui.openFromInbox(api)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(api)))

        ui.waitFor(page and hasTestTag(ChatTestTags.PERMISSION_CARD))
        compose.onNode(page and hasText("rm -rf build/", substring = true) and hasAnyAncestor(hasTestTag(ChatTestTags.PERMISSION_CARD)))
            .assertIsDisplayed()
        compose.onNode(page and hasTestTag(ChatTestTags.ALLOW)).performClick()

        // The tool runs and the agent answers; nothing waits any more.
        // («Hecho: `rm -rf build/`.»: the renderer may space the inline code its own way.)
        ui.waitFor(page and hasText("Hecho:", substring = true) and hasText("rm -rf build/", substring = true))
        ui.waitUntilGone(page and hasTestTag(ChatTestTags.PERMISSION_CARD))
        assertNull(session(api).pendingPermission)
    }

    // --- Answering a question ------------------------------------------------------------------------

    @Test
    fun answersAQuestion() {
        val web = ref(app.hosts.first.id, "web")
        ui.openFromInbox(web)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(web)))
        val card = hasAnyAncestor(hasTestTag(ChatTestTags.QUESTION_CARD))

        // Two questions, one after the other.
        ui.waitFor(page and card and hasText("¿Qué base de datos?"))
        compose.onNode(page and hasTestTag(ChatTestTags.option(0))).performClick()
        ui.waitFor(page and card and hasText("¿Con migraciones?"))
        compose.onNode(page and hasTestTag(ChatTestTags.option(1))).performClick()

        ui.waitFor(page and hasText("Elegido: Postgres, No.", substring = true))
        ui.waitUntilGone(page and hasTestTag(ChatTestTags.QUESTION_CARD))
        assertNull(session(web).pendingPermission)
    }

    @Test
    fun cancelsAQuestionFromItsCard() {
        val web = ref(app.hosts.first.id, "web")
        ui.openFromInbox(web)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(web)))

        // As iOS's «Cancel»: the question is declined in the engine, and the session waits no more.
        ui.waitFor(page and hasAnyAncestor(hasTestTag(ChatTestTags.QUESTION_CARD)) and hasText("¿Qué base de datos?"))
        compose.onNode(page and hasTestTag(ChatTestTags.QUESTION_CANCEL)).performClick()
        ui.waitUntilGone(page and hasTestTag(ChatTestTags.QUESTION_CARD))
        ui.waitFor(page and hasText("De acuerdo, sigo sin esa respuesta.", substring = true))
        assertNull(session(web).pendingPermission)
    }

    // --- The session's own entries of the chat's «⋯» menu --------------------------------------------

    @Test
    fun clearsAndClosesASessionFromTheChatMenu() {
        val page = openKoecodeChat()
        val koecode = ref(app.hosts.first.id, "koecode")

        // «Clear context»: a new conversation, the chat stays.
        ui.tap(ChatTestTags.MORE)
        ui.tap(ChatTestTags.CLEAR)
        ui.waitFor(page and hasText(text(R.string.session_started), substring = true))
        assertTrue(ui.exists(ChatTestTags.PAGER))

        // «Close session»: the agent stops and the app goes back to the list.
        ui.tap(ChatTestTags.MORE)
        ui.tap(ChatTestTags.CLOSE)
        ui.waitForTag(SessionsTestTags.LIST)
        ui.waitUntilGone(hasTestTag(ChatTestTags.PAGER))
        compose.waitUntil(UI_TIMEOUT_MS) { session(koecode).status == SessionStatus.Stopped }
    }

    @Test
    fun aChatClosedUnderAnotherScreenLeavesThatScreenAndGoesBackToTheListWhenShownAgain() {
        openKoecodeChat()
        val koecode = ref(app.hosts.first.id, "koecode")
        ui.openPlace(ProjectPlace.Git)
        ui.waitForTag(GitTestTags.LIST)

        // The session stops while its chat is under Git (as another device closing it): Git stays on top.
        runBlocking { graph.dispatcher.close(koecode) }
        compose.waitUntil(UI_TIMEOUT_MS) { session(koecode).status == SessionStatus.Stopped }
        compose.waitForIdle()
        assertTrue("Git is still on top", ui.exists(GitTestTags.LIST))

        // Back from Git: the chat, closed, goes back to the list.
        app.back()
        ui.waitForTag(SessionsTestTags.LIST)
        ui.waitUntilGone(hasTestTag(ChatTestTags.PAGER))
    }

    // --- Pulling the list down -----------------------------------------------------------------------

    @Test
    fun pullingTheListDownReconnectsAnEngineAndLoadsItAgain() {
        val first = app.hosts.first.id
        val second = app.hosts.second.id
        ui.showList(first)
        ui.waitForTag(SessionsTestTags.LIST)

        // Connected: the list is loaded again and stays.
        compose.onNode(hasTestTag(SessionsTestTags.REFRESH)).performTouchInput { swipeDown() }
        ui.showProjectOf(ref(first, "koecode"))
        ui.scrollTo(SessionsTestTags.session(ref(first, "koecode")))

        // The second engine fell: its card shows on its list; back up, a pull connects it now.
        pair!!.second.control.down()
        compose.waitUntil(FALL_TIMEOUT_MS) { FakeHosts.status(graph, second) != EngineStatus.Connected }
        ui.showList(second)
        compose.waitUntil(FALL_TIMEOUT_MS) { ui.exists(SessionsTestTags.engine(second)) }
        pair.second.control.up()
        compose.onNode(hasTestTag(SessionsTestTags.REFRESH)).performTouchInput { swipeDown() }
        compose.waitUntil(FakeHosts.READY_TIMEOUT_MS) { FakeHosts.status(graph, second) == EngineStatus.Connected }
        ui.waitUntilGone(hasTestTag(SessionsTestTags.engine(second)))
    }

    // --- An engine that falls ------------------------------------------------------------------------

    @Test
    fun anEngineThatFallsOnlyChangesItsOwnSessions() {
        val first = app.hosts.first.id
        val second = app.hosts.second.id
        val backend = ref(second, "backend")
        ui.showProjectOf(backend)
        ui.scrollTo(SessionsTestTags.session(backend))

        pair!!.second.control.down()
        compose.waitUntil(FALL_TIMEOUT_MS) {
            FakeHosts.status(graph, second) in setOf(EngineStatus.Reconnecting, EngineStatus.Unreachable)
        }
        ui.scrollTo(SessionsTestTags.session(backend))
        ui.waitForTag(SessionsTestTags.engine(second))
        ui.showList(second)
        ui.tap(SessionsTestTags.engine(second))
        ui.waitFor(hasText(context.getString(R.string.retry)))
        ui.waitForTag(SessionsTestTags.ENGINE_DETAILS)
        app.back()
        ui.waitUntilGone(hasTestTag(SessionsTestTags.ENGINE_DETAILS))
        // Its rows stay; with the other engine connected the list stays too.
        ui.scrollTo(SessionsTestTags.project(projectOf(backend)))
        assertTrue("one engine connected: no offline screen", !ui.exists(SessionsTestTags.OFFLINE))

        // «Todos» still shows the affected engine.
        ui.tap(SessionsTestTags.ENGINE_ALL)
        ui.waitForTag(SessionsTestTags.engine(second))
        assertEquals(EngineStatus.Connected, FakeHosts.status(graph, first))
        ui.showList(first)
        ui.scrollTo(SessionsTestTags.project(projectOf(ref(first, "koecode"))))
        assertTrue("a connected engine has no card", !ui.exists(SessionsTestTags.engine(first)))

        // Back: connected again, its card gone.
        ui.showList(second)
        ui.waitForTag(SessionsTestTags.engine(second))
        pair.second.control.up()
        graph.connections.wakeUpAll()
        compose.waitUntil(FakeHosts.READY_TIMEOUT_MS) { FakeHosts.status(graph, second) == EngineStatus.Connected }
        ui.waitUntilGone(hasTestTag(SessionsTestTags.engine(second)))
    }

    @Test
    fun bothEnginesDownKeepTheListAndChatAndQueueUntilRecovery() {
        val first = app.hosts.first.id
        val second = app.hosts.second.id
        val session = ref(first, "koecode")
        ui.openSession(session)
        ui.waitFor(hasText("Arregla el test de a.go"))
        app.back()
        ui.showList(first)
        ui.waitForTag(SessionsTestTags.LIST)

        pair!!.first.control.down()
        pair.second.control.down()
        compose.waitUntil(FALL_TIMEOUT_MS) {
            listOf(first, second).all { FakeHosts.status(graph, it) != EngineStatus.Connected }
        }
        ui.waitForTag(SessionsTestTags.engine(first))
        ui.tap(SessionsTestTags.ENGINE_ALL)
        ui.waitForTag(SessionsTestTags.engine(second))
        ui.scrollTo(SessionsTestTags.project(projectOf(ref(second, "backend"))))
        ui.openSession(session)
        val page = hasAnyAncestor(hasTestTag(ChatTestTags.page(session)))
        ui.waitFor(page and hasText("Arregla el test de a.go"))
        ui.waitFor(page and hasText(context.getString(R.string.chat_bar_offline_hint)))
        compose.onNode(page and hasTestTag(ChatTestTags.INPUT)).performTextInput("Mensaje en cola")
        compose.onNode(page and hasTestTag(ChatTestTags.SEND)).performClick()
        ui.waitFor(page and hasText("Mensaje en cola"))
        ui.waitFor(page and hasText(context.getString(R.string.message_queued)))

        // Back by itself, without a tap.
        FakeHosts.up(pair)
        graph.connections.wakeUpAll()
        compose.waitUntil(FakeHosts.READY_TIMEOUT_MS) { FakeHosts.status(graph, first) == EngineStatus.Connected }
        ui.waitFor(page and hasText("Recibido: Mensaje en cola. Hecho.", substring = true))
    }

    // --- Helpers -------------------------------------------------------------------------------------

    private fun ref(engineId: String, name: String): SessionRef = FakeHosts.ref(graph, engineId, name)

    /** The project of [ref], read from its engine's state. */
    private fun projectOf(ref: SessionRef): String = checkNotNull(graph.client.state.value.session(ref)?.projectId) { "$ref has no project" }

    /**
     * Where the keyboard starts on the screen (the screen's bottom less the keyboard: a panned window would move
     * the app's own views, not the keyboard), and whether it is up.
     */
    /** Where the keyboard begins on screen, and whether it is up. */
    private data class Keyboard(val top: Float, val up: Boolean)

    private fun ActivityScenario<MainActivity>.keyboard(): Keyboard {
        var result = Keyboard(0f, false)
        onActivity { activity ->
            val insets = ViewCompat.getRootWindowInsets(activity.window.decorView)
            val ime = insets?.getInsets(WindowInsetsCompat.Type.ime())?.bottom ?: 0
            val bottom = activity.windowManager.currentWindowMetrics.bounds.bottom
            result = Keyboard((bottom - ime).toFloat(), insets?.isVisible(WindowInsetsCompat.Type.ime()) == true)
        }
        return result
    }

    private fun session(ref: SessionRef) =
        graph.client.state.value.engines.first { it.engineId == ref.engineId }.state.sessions.getValue(ref.sessionId)

    private fun text(id: Int): String = context.getString(id)

    /** What [engineId] lists in «Lo que te espera» (`waiting.list` and `waiting.changed`), once loaded. */
    private fun waitingOf(engineId: String): List<Alert> {
        var list: List<Alert>? = null
        pollUntil("$engineId's waiting list ($pair)", UI_TIMEOUT_MS, intervalMs = 100) {
            list = graph.client.state.value.engine(engineId)?.state?.alerts?.waiting
            list != null
        }
        return list!!
    }

    /** An item of «Lo que te espera». */
    private fun isWaitingItem() = SemanticsMatcher("an item of «Lo que te espera»") { node ->
        node.config.getOrNull(SemanticsProperties.TestTag).orEmpty().startsWith("waiting_")
    }

    private val density: Float get() = context.resources.displayMetrics.density

    /** A session's card (not the box of its menu, whose tag starts the same). */
    private fun isSessionCard() = SemanticsMatcher("a session's card") { node ->
        val tag = node.config.getOrNull(SemanticsProperties.TestTag).orEmpty()
        tag.startsWith(SessionsTestTags.SESSION_PREFIX) && !tag.startsWith(SessionsTestTags.actions(""))
    }

    companion object {
        private const val FALL_TIMEOUT_MS = 30_000L

        /** Long enough for the keyboard to have started going, had something hidden it. */
        private const val KEYBOARD_SETTLE_MS = 800L

        /** Any id but the on-screen keyboard's (`KeyCharacterMap.VIRTUAL_KEYBOARD`): a keyboard attached to the device. */
        private const val HARDWARE_KEYBOARD_ID = 1

        /** koecode's last answer in the scenario. */
        private val LAST_ANSWER = hasText("Listo: el test pasa.", substring = true)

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
