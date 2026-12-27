// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.RecordingActions
import ai.koecode.android.TestFixtures
import ai.koecode.android.TestFixtures.waitingOn
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.feature.agents.AgentFixtures
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.sessions.SessionAction
import ai.koecode.android.text.AppStrings
import ai.koecode.android.web.FakeWebView
import ai.koecode.android.web.WebPages
import ai.koecode.android.web.sessionWebViews
import ai.koecode.connection.CallException
import ai.koecode.koewire.SessionKoeFootprint
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPeer
import ai.koecode.koewire.ChatPeerKind
import ai.koecode.koewire.ChatUser
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionKind
import ai.koecode.koewire.Text
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.SubscriptionUsage
import ai.koecode.koewire.UsageWindow
import ai.koecode.koewire.WebView
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.HeldList
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionQueueRef
import ai.koecode.state.SessionRef
import ai.koecode.state.agents.SubscriptionMeter
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ChatViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private class FakeActions : RecordingActions(), ChatActions {
        var history: ActionResult<Unit> = ActionResult.Done(Unit)
        var sendResult: String? = "m1"

        override fun send(ref: SessionRef, text: String): String? {
            record("send", ref, text)
            return sendResult
        }
        override fun retry(ref: SessionRef, messageId: String): Boolean {
            record("retry", ref, messageId)
            return true
        }
        override suspend fun cancel(ref: SessionRef) = record("cancel", ref)
        override suspend fun answerPermission(ref: SessionRef, requestId: String, decision: PermissionDecision) =
            record("permission $requestId ${decision.name}", ref)
        override suspend fun answerQuestion(ref: SessionRef, requestId: String, questionIndex: Long, optionIndex: Long) =
            record("question $requestId $questionIndex $optionIndex", ref)
        override suspend fun openChat(ref: SessionRef): ActionResult<Unit> {
            record("open", ref)
            return history
        }
        override suspend fun loadOlder(ref: SessionRef) = record("older", ref)
        override suspend fun loadWholeItem(ref: SessionRef, itemId: String) = record("item", ref, itemId)
        val lists = mutableListOf<Pair<String, HeldList<*, *>>>()
        override suspend fun loadList(engineId: String, list: HeldList<*, *>): ActionResult<Unit> {
            lists += engineId to list
            return ActionResult.Done(Unit)
        }
        override suspend fun refreshSubscriptionUsage(engineId: String): ActionResult<Unit> {
            calls += "subscription $engineId"
            return result
        }
        override suspend fun clear(ref: SessionRef) = record("clear", ref)
        override suspend fun close(ref: SessionRef) = record("close", ref)

        /** Holds `session.start`'s answer until it completes, when set. */
        var startAnswer: CompletableDeferred<Unit>? = null
        override suspend fun start(ref: SessionRef, ifOpen: Boolean?): ActionResult<Unit> {
            val answer = record("start", ref)
            startAnswer?.await()
            return answer
        }
        /** The state the Chat/Terminal button changes, as the dispatcher changes its engine's. */
        var state: MutableStateFlow<ClientState>? = null

        /** The Chat/Terminal choices sent (true: the terminal), in order. */
        val choices = mutableListOf<Pair<SessionRef, Boolean>>()

        /** The `session.open_view` sent, in order. */
        val views = mutableListOf<Pair<SessionRef, SessionView>>()

        private fun change(ref: SessionRef, transform: (ai.koecode.state.EngineState) -> ai.koecode.state.EngineState) {
            val flow = state ?: return
            flow.value = ClientState(flow.value.engines.map { if (it.engineId == ref.engineId) it.copy(state = transform(it.state)) else it })
        }
        override suspend fun chooseAgentTerminal(ref: SessionRef, terminal: Boolean): ActionResult<Unit> {
            choices += ref to terminal
            change(ref) { it.withAgentTerminalChoice(ref.sessionId, terminal) }
            return ActionResult.Done(Unit)
        }
        override fun forgetAgentTerminalChoice(ref: SessionRef) = change(ref) { it.withAgentTerminalChoice(ref.sessionId, null) }
        override suspend fun openView(ref: SessionRef, view: SessionView): ActionResult<Unit> {
            views += ref to view
            change(ref) { it.withOpeningView(ref.sessionId) }
            return ActionResult.Done(Unit)
        }
        override suspend fun setKoeFootprint(ref: SessionRef, koe: Boolean) = record("footprint $koe", ref)
        override suspend fun setPermissionMode(ref: SessionRef, mode: PermissionMode, continueWork: Boolean) =
            record("mode ${mode.rawValue} $continueWork", ref)
        var repository: Boolean? = true
        override suspend fun hasGitRepository(ref: SessionRef): Boolean? {
            return repository
        }
        var catalog: (() -> Unit)? = null
        override suspend fun loadAgents(engineId: String): ActionResult<Unit> {
            calls += "agents $engineId"
            catalog?.invoke()
            return ActionResult.Done(Unit)
        }
    }

    private val actions = FakeActions()

    @Test fun textWinsOverClipboardImage() {
        assertTrue(isImageFileName("photo.HEIC"))
        assertFalse(isImageFileName("preview"))
        assertFalse(isImageFileName(null))
        assertTrue(prefersClipboardText(listOf(null, "a\tb")))
        assertFalse(prefersClipboardText(listOf(null, "")))
    }

    @Test
    fun `an engine unpaired takes its sessions' drafts with it`() = runTest {
        val store = PictureStore(actions, this)
        val ref = SessionRef("e", "s")
        val other = SessionRef("other", "s")
        val kept = store.get(other)
        val draft = store.get(ref)

        store.forget(ref.engineId)

        assertNotSame(draft, store.get(ref))
        assertSame(kept, store.get(other))
    }

    @Test fun additionsDuringPreparationStayInSelectionOrder() = runTest {
        val store = PictureStore(actions, this)
        val ref = SessionRef("e", "s")
        val draft = store.get(ref)
        val first = ai.koecode.koewire.PromptImage(byteArrayOf(1), "image/png")
        val second = first.copy(data = byteArrayOf(2))
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        draft.prepare(1) { gate.await(); listOf(first) }
        testScheduler.runCurrent()
        draft.prepare(1) { listOf(second) }
        testScheduler.runCurrent()
        assertTrue(draft.busy)
        assertTrue(draft.draft.isEmpty())
        gate.complete(Unit)
        testScheduler.runCurrent()
        assertFalse(draft.busy)
        assertEquals(listOf(first, second), store.get(ref).draft)
    }

    @Test fun blockedAndPreparingDictationRemainEditable() = runTest {
        val ref = SessionRef("e","s")
        val voice = ai.koecode.koewire.VoiceOptions("es")
        val photo = ai.koecode.koewire.PromptImage(byteArrayOf(1), "image/png")
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        val draft = ChatPictures(ref, object : ChatActions by actions {
            override fun imageInput(ref: SessionRef) = false
        }, this)
        draft.prepare(1) { gate.await(); listOf(photo) }
        assertNull(draft.dictate("first", voice))
        assertEquals("first", draft.takeDictation())
        assertEquals(ai.koecode.android.R.string.chat_image_busy, draft.error)
        gate.complete(Unit)
        testScheduler.runCurrent()
        assertNull(draft.dictate("second", voice))
        assertEquals("second", draft.takeDictation())
        assertEquals(ai.koecode.android.R.string.chat_image_unavailable, draft.error)
        assertEquals(listOf(photo), draft.draft)
    }

    @Test fun aDictationKeptBeforeItsChatOpensIsThereOnceItDoes() = runTest {
        val store = PictureStore(actions, this)
        val ref = SessionRef("e", "s")
        store.get(ref).keepDictation("first")
        store.get(ref).keepDictation("second")
        assertEquals("first second", store.get(ref).takeDictation())
        assertNull(store.get(ref).takeDictation())
    }

    @Test fun cacheEvictsBySizeAndReloadsAFailedImage() = runTest {
        val ref = SessionRef("e","s")
        var requests = 0
        val draft = ChatPictures(ref, object : ChatActions by actions {
            override suspend fun image(ref: SessionRef, id: String): ai.koecode.koewire.ChatImageResult {
                if (++requests == 1) error("disconnected")
                return ai.koecode.koewire.ChatImageResult(data = ByteArray(300), expired = false)
            }
        }, this, PictureCache(500))
        assertNull(draft.load("a"))
        assertNotNull(draft.load("a"))
        assertNotNull(draft.load("a"))
        assertEquals(2, requests)
        draft.load("b")
        draft.load("a")
        assertEquals(4, requests)
    }

    @Test fun terminalRefusalRestoresOnlyIntoAnEmptyField() = runTest {
        val draft = ChatPictures(SessionRef("e", "s"), actions, this)
        val local = ai.koecode.state.chat.ChatEntry.User("m", "s", 0, 0, "chat", false,
            ai.koecode.state.chat.ChatEntry.Delivery.Failed, null, failureCode = "session_input_in_use")
        draft.reconcile(listOf(local), "newer") { error("overwrote a draft") }
        var text = ""
        draft.reconcile(listOf(local), text) { text = it }
        assertEquals("chat", text)
        assertTrue(draft.retrying(text))
        assertEquals("m", draft.send(text))
    }

    @Test fun acceptedImageDoesNotLeaveARetryDraft() = runTest {
        val ref = SessionRef("e", "s")
        val draft = ChatPictures(ref, actions, this)
        val local = ai.koecode.state.chat.ChatEntry.User("m", "s", 0, 0, "caption", false,
            ai.koecode.state.chat.ChatEntry.Delivery.Failed, null,
            pendingImages = listOf(ai.koecode.koewire.PromptImage(byteArrayOf(1), "image/png")))
        var text = ""
        draft.reconcile(listOf(local), text) { text = it }
        assertEquals("caption", text)
        draft.reconcile(listOf(local.copy(delivery = ai.koecode.state.chat.ChatEntry.Delivery.Delivered)), text) { text = it }
        assertTrue(text.isEmpty())
        assertTrue(draft.draft.isEmpty())
    }
    private val a = SessionRef("e1", "a")
    private val b = SessionRef("e1", "b")

    private fun client(
        status: EngineStatus = EngineStatus.Connected,
        sessions: List<ai.koecode.koewire.Session> = listOf(TestFixtures.session("a"), TestFixtures.session("b", sortOrder = 1)),
        chats: Map<String, SessionChat> = emptyMap(),
        /** The sessions the engine lists in «Lo que te espera». */
        waiting: List<String> = emptyList(),
    ) = ClientState(listOf(TestFixtures.engine("e1", status = status, sessions = sessions, chats = chats).waitingOn(*waiting.toTypedArray())))

    @Test
    fun `foreign events do not traverse histories and swiping only builds the new neighbour`() {
        class History(val id: String) : AbstractList<ChatEntry>() {
            var reads = 0
            override val size = 100
            override fun get(index: Int): ChatEntry {
                reads++
                return ChatEntry.User("$index", id, index.toLong(), index.toLong(), "message", false, ChatEntry.Delivery.Delivered, null)
            }
        }

        val sessions = List(30) { TestFixtures.session("$it", sortOrder = it.toLong()) }
        val histories = sessions.associate { it.id to History(it.id) }
        val chats = histories.mapValues { SessionChat(entries = it.value, loaded = true) }
        val source = MutableStateFlow(client(sessions = sessions, chats = chats))
        val ref = SessionRef("e1", "12")
        val vm = ChatViewModel(source, actions, ref, modelDispatcher = dispatcher)
        val before = vm.model.value
        assertEquals(30, before.refs.size)
        assertEquals(12, before.currentIndex)
        fun readPages() = histories.filterValues { it.reads > 0 }.keys
        assertEquals(setOf("11", "12", "13"), readPages())
        histories.values.forEach { it.reads = 0 }

        repeat(10) { event ->
            val id = "${20 + event}"
            source.value = client(sessions = sessions, chats = chats + (id to SessionChat(loaded = true)))
        }
        assertEquals(0, histories.values.sumOf { it.reads })
        val neighbour = SessionRef("e1", "13")
        source.value = client(sessions = sessions, chats = chats + ("13" to SessionChat(loaded = true)))
        assertSame(before.currentPage, vm.model.value.currentPage)
        assertEquals(0, histories.values.sumOf { it.reads })
        vm.select(neighbour)
        assertEquals(13, vm.model.value.currentIndex)
        assertEquals(setOf("14"), readPages())
        assertSame(before.currentPage, vm.model.value.pages.first())
    }

    @Test
    fun `the Git entry waits for git repos to find a repository`() {
        val withFolders = { ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(
            TestFixtures.session("a").copy(fullPath = "/w/a"), TestFixtures.session("b", sortOrder = 1).copy(fullPath = "/w/b"))))) }
        actions.repository = false
        val noRepository = ChatViewModel(MutableStateFlow(withFolders()), actions, b, modelDispatcher = dispatcher)
        assertFalse(ProjectPlace.Git in noRepository.model.value.pages[1].places)

        actions.repository = true
        val withRepository = ChatViewModel(MutableStateFlow(withFolders()), actions, b, modelDispatcher = dispatcher)
        assertTrue(ProjectPlace.Git in withRepository.model.value.pages[1].places)
        // Only the page on screen was asked.
        assertFalse(ProjectPlace.Git in withRepository.model.value.pages[0].places)
    }

    @Test
    fun `the queue of the session on screen is read once`() {
        val with = MutableStateFlow(ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(
            TestFixtures.session("a"), TestFixtures.session("b", sortOrder = 1))))))
        val viewModel = ChatViewModel(with, actions, b, modelDispatcher = dispatcher)
        assertEquals(listOf("e1" to SessionQueueRef("b")), actions.lists)
        // Held from then on: its events keep it, nothing asks again (no polling).
        with.value = ClientState(listOf(with.value.engines.single().let { it.copy(state = it.state.withQueue("b", emptyList())) }))
        viewModel.select(a)
        assertEquals(listOf("e1" to SessionQueueRef("b"), "e1" to SessionQueueRef("a")), actions.lists)
    }

    @Test
    fun `opening shows every open session and loads the one on screen once`() {
        val state = MutableStateFlow(client())
        val viewModel = ChatViewModel(state, actions, b, modelDispatcher = dispatcher)
        assertEquals(listOf(a, b), viewModel.model.value.pages.map { it.ref })
        assertEquals(1, viewModel.model.value.currentIndex)
        assertEquals(listOf("open e1/b"), actions.calls)

        // Other changes do not ask again.
        state.value = client(sessions = listOf(TestFixtures.session("a", name = "renamed"), TestFixtures.session("b", sortOrder = 1)))
        assertEquals(listOf("open e1/b"), actions.calls)

        // A swipe to a: its history.
        viewModel.select(a)
        assertEquals(listOf("open e1/b", "open e1/a"), actions.calls)
    }

    @Test
    fun `from what waits for the user, an answered session stays until the user swipes away, and new ones join`() {
        val asking = listOf(
            TestFixtures.session("a", pending = TestFixtures.permission(), sortOrder = 0),
            TestFixtures.session("b", pending = TestFixtures.permission(), sortOrder = 1),
            TestFixtures.session("c", sortOrder = 2),
        )
        val state = MutableStateFlow(client(sessions = asking, waiting = listOf("a", "b")))
        val viewModel = ChatViewModel(state, actions, a, ChatScope.of(state.value, "e1", null, fromInbox = true), modelDispatcher = dispatcher)
        fun pages() = viewModel.model.value.pages.map { it.ref.sessionId }
        assertEquals(listOf("a", "b"), pages())
        state.value = client(sessions = listOf(asking[0].copy(pendingPermission = null), asking[1], asking[2]), waiting = listOf("b"))
        assertEquals("answered, but on screen", listOf("a", "b"), pages())
        viewModel.select(b)
        assertEquals("left behind", listOf("b"), pages())
        state.value = client(
            sessions = listOf(asking[0].copy(pendingPermission = null), asking[1], asking[2].copy(pendingPermission = TestFixtures.permission())),
            waiting = listOf("b", "c"),
        )
        assertEquals("a new one at the end", listOf("b", "c"), pages())
    }

    @Test
    fun `a session the app keeps a web page for offers Web, as the pages come and go`() {
        val withPage = MutableStateFlow<Set<SessionRef>>(emptySet())
        val viewModel = ChatViewModel(MutableStateFlow(client()), actions, a, webPages = withPage, modelDispatcher = dispatcher)
        fun offersWeb(ref: SessionRef) = viewModel.model.value.pages.single { it.ref == ref }.places.contains(ProjectPlace.Web)
        assertFalse(offersWeb(a))
        withPage.value = setOf(a)
        assertTrue(offersWeb(a))
        assertFalse(offersWeb(b))
    }

    @Test
    fun `a session whose web_view another client published offers Web, until it is cleared`() {
        val state = MutableStateFlow(client())
        val webPages = WebPages()
        fun follow() = webPages.follow(sessionWebViews(state.value))
        val viewModel = ChatViewModel(state, actions, a, webPages = webPages.offered, modelDispatcher = dispatcher)
        fun offersWeb(ref: SessionRef) = viewModel.model.value.pages.single { it.ref == ref }.places.contains(ProjectPlace.Web)
        follow()
        assertFalse(offersWeb(a))
        state.value = client(sessions = listOf(TestFixtures.session("a").copy(webView = WebView("http://localhost:5173/")), TestFixtures.session("b", sortOrder = 1)))
        follow()
        assertTrue(offersWeb(a))
        assertFalse(offersWeb(b))
        state.value = client()
        follow()
        assertFalse(offersWeb(a))
    }

    @Test
    fun `the page on screen that the engine cleared is no longer offered, and is again when the agent opens one`() {
        val withPage = SessionRef("e1", "a")
        val state = MutableStateFlow(client(sessions = listOf(TestFixtures.session("a").copy(webView = WebView("http://localhost:5173/")), TestFixtures.session("b", sortOrder = 1))))
        val webPages = WebPages()
        webPages.follow(sessionWebViews(state.value))
        webPages.attach(withPage, FakeWebView())
        val viewModel = ChatViewModel(state, actions, a, webPages = webPages.offered, modelDispatcher = dispatcher)
        fun offersWeb() = viewModel.model.value.pages.single { it.ref == a }.places.contains(ProjectPlace.Web)
        assertTrue(offersWeb())
        state.value = client()
        webPages.follow(sessionWebViews(state.value))
        assertFalse(offersWeb())
        webPages.open(a, "http://localhost:3000/", null, null)
        assertTrue(offersWeb())
    }

    /** This device as the engines of these tests name it for terminals. */
    private val me = "device-pixel"

    /**
     * An engine that names this device [me], its sessions «a» and «b» with their agent terminal
     * open on [aOn] and [bOn] (null: nobody's).
     */
    private fun owned(aOn: String? = null, bOn: String? = null, status: SessionStatus = SessionStatus.Running): ClientState {
        val engine = TestFixtures.engine(
            "e1",
            sessions = listOf(
                TestFixtures.session("a", status = status).copy(agentTerminalOpenOn = aOn),
                TestFixtures.session("b", sortOrder = 1).copy(agentTerminalOpenOn = bOn),
            ),
        )
        return ClientState(listOf(engine.copy(state = engine.state.withTerminalDevice(me))))
    }

    /** [state] with [ref]'s agent terminal open on [device], as the engine's patch leaves it. */
    private fun MutableStateFlow<ClientState>.openOn(ref: SessionRef, device: String?) {
        value = ClientState(
            value.engines.map { engine ->
                val session = engine.state.sessions.getValue(ref.sessionId)
                val patch = if (device != null) {
                    ai.koecode.koewire.SessionPatch(ref.sessionId, session.rev + 1, ai.koecode.koewire.SessionChanges(agentTerminalOpenOn = device))
                } else {
                    ai.koecode.koewire.SessionPatch(ref.sessionId, session.rev + 1, ai.koecode.koewire.SessionChanges(), unset = listOf("agent_terminal_open_on"))
                }
                engine.copy(state = engine.state.reduce(ai.koecode.koewire.Frame(patch)))
            },
        )
    }

    /** Every session of [this] state running, what else it holds kept (the choices on their way). */
    private fun MutableStateFlow<ClientState>.running() {
        value = ClientState(
            value.engines.map { engine ->
                engine.copy(state = engine.state.copy(sessions = engine.state.sessions.mapValues { it.value.copy(status = SessionStatus.Running) }))
            },
        )
    }

    private fun ChatViewModel.terminal(ref: SessionRef) = model.value.pages.single { it.ref == ref }.showsTerminal

    @Test
    fun `each page shows the terminal its engine says is this device's, also after switching session or leaving the chat`() {
        val state = MutableStateFlow(owned(aOn = me, bOn = "device-ipad"))
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        assertEquals(listOf(true, false), listOf(a, b).map { viewModel.terminal(it) })

        // A swipe and back, and the chat left and opened again: the same, nothing taken.
        viewModel.select(b)
        viewModel.select(a)
        assertEquals(listOf(true, false), listOf(a, b).map { viewModel.terminal(it) })
        val again = ChatViewModel(state, actions, b, modelDispatcher = dispatcher)
        assertEquals(listOf(true, false), listOf(a, b).map { again.terminal(it) })
        assertTrue(actions.choices.isEmpty())
    }

    @Test
    fun `the buttons show at once, Chat releases, and another device's take goes to the chat`() {
        val state = MutableStateFlow(owned())
        actions.state = state
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        assertFalse("nobody's: the chat", viewModel.terminal(a))

        viewModel.toggleTerminal(a)
        assertTrue("shown before the engine answers", viewModel.terminal(a))
        state.openOn(a, me)
        assertTrue(viewModel.terminal(a))

        state.openOn(a, "device-ipad")
        assertFalse("the iPad took it", viewModel.terminal(a))

        viewModel.toggleTerminal(a)
        state.openOn(a, me)
        viewModel.toggleTerminal(a)
        assertFalse("the chat at once", viewModel.terminal(a))
        state.openOn(a, null)
        assertFalse("released: nobody's", viewModel.terminal(a))
        assertEquals(listOf(a to true, a to true, a to false), actions.choices)
    }

    @Test
    fun `with an engine that does not say where terminals are open, the button alone decides, else the device's own view`() {
        val state = MutableStateFlow(client())
        actions.state = state
        val phone = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        assertFalse(phone.terminal(a))
        val tablet = ChatViewModel(state, actions, a, ownView = { SessionView.Terminal }, modelDispatcher = dispatcher)
        assertTrue(tablet.terminal(a))

        phone.toggleTerminal(a)
        assertTrue(phone.terminal(a))
        assertFalse("each session its own", phone.terminal(b))
        phone.toggleTerminal(a)
        assertFalse(phone.terminal(a))
    }

    @Test
    fun `a change of session on screen tells the engine this device's own view, and nothing else does`() {
        val state = MutableStateFlow(owned())
        val viewModel = ChatViewModel(state, actions, a, ownView = { SessionView.Terminal }, modelDispatcher = dispatcher)
        assertEquals("opened from the list", listOf(a to SessionView.Terminal), actions.views)
        viewModel.select(b)
        viewModel.select(a)
        assertEquals(listOf(a to SessionView.Terminal, b to SessionView.Terminal, a to SessionView.Terminal), actions.views)

        // Other changes, a reconnection, the same session again: nothing.
        actions.views.clear()
        state.openOn(a, me)
        state.value = ClientState(state.value.engines.map { it.copy(status = EngineStatus.Reconnecting) })
        state.value = ClientState(state.value.engines.map { it.copy(status = EngineStatus.Connected) })
        viewModel.select(a)
        assertTrue(actions.views.isEmpty())

        // Not connected when the user changes session: nothing, now or later.
        state.value = ClientState(state.value.engines.map { it.copy(status = EngineStatus.Reconnecting) })
        viewModel.select(b)
        state.value = ClientState(state.value.engines.map { it.copy(status = EngineStatus.Connected) })
        assertTrue(actions.views.isEmpty())

        // A phone says the chat; a chat brought back as the app starts again, nothing.
        ChatViewModel(MutableStateFlow(owned()), actions, b, modelDispatcher = dispatcher)
        assertEquals(listOf(b to SessionView.Chat), actions.views)
        actions.views.clear()
        ChatViewModel(MutableStateFlow(owned()), actions, b, ownView = { SessionView.Terminal }, openedByUser = false, modelDispatcher = dispatcher)
        assertTrue(actions.views.isEmpty())
    }

    @Test
    fun `a session just opened draws neither view until its engine answers, unless it has no terminal to show`() {
        val state = MutableStateFlow(owned())
        actions.state = state
        val viewModel = ChatViewModel(state, actions, a, ownView = { SessionView.Terminal }, modelDispatcher = dispatcher)
        val page = { viewModel.model.value.pages.single { it.ref == a } }
        assertTrue("neither the chat nor the terminal", page().deciding)
        assertFalse("only the one opened", viewModel.model.value.pages.single { it.ref == b }.deciding)
        state.openOn(a, me)
        assertEquals(false to true, page().deciding to page().showsTerminal)

        // Stopped: its chat, which nothing but the user changes.
        state.value = owned(status = SessionStatus.Stopped)
        val stopped = ChatViewModel(state, actions, a, ownView = { SessionView.Terminal }, modelDispatcher = dispatcher)
        assertEquals(listOf(false), stopped.model.value.pages.filter { it.ref == a }.map { it.deciding })
    }

    @Test
    fun `a closed terminal shows the chat while its agent is stopped, and its terminal again when it runs`() {
        val state = MutableStateFlow(owned(aOn = me))
        actions.state = state
        val viewModel = ChatViewModel(state, actions, b, modelDispatcher = dispatcher)
        viewModel.terminalClosed(a)
        state.value = owned(aOn = me, status = SessionStatus.Stopped)
        assertFalse(viewModel.model.value.pages.firstOrNull { it.ref == a }?.showsTerminal == true)
        state.value = owned(aOn = me)
        assertTrue("still this device's", viewModel.terminal(a))
    }

    @Test
    fun `an ACP session that announces agent_terminal shows its agent's terminal, and without it its chat alone`() {
        // Qwen Code in its own terminal stays provider acp, agent qwen: the engine's mark gives it the terminal.
        val inTerminal = listOf(
            ProviderCapability.AgentTerminal, ProviderCapability.PtyTerminal, ProviderCapability.Hooks,
            ProviderCapability.ToolDeny, ProviderCapability.Resume,
        )
        fun qwen(id: String, capabilities: List<ProviderCapability>, sortOrder: Long = 0) =
            TestFixtures.session(id, sortOrder = sortOrder).copy(provider = AgentProvider.Acp, agent = "qwen", providerCapabilities = capabilities)
        val sessions = listOf(
            qwen("a", inTerminal),
            // The same agent over ACP (another system, an older CLI, or the fallback at start).
            qwen("b", listOf(ProviderCapability.ToolDeny, ProviderCapability.Resume), sortOrder = 1),
        )
        val state = ClientState(listOf(TestFixtures.engine("e1", sessions = sessions)))
        val flow = MutableStateFlow(state).also { actions.state = it }
        val viewModel = ChatViewModel(flow, actions, a, modelDispatcher = dispatcher)
        fun page(ref: SessionRef) = viewModel.model.value.pages.single { it.ref == ref }

        assertTrue(page(a).hasTerminal)
        assertFalse(page(a).chatOnly)
        viewModel.toggleTerminal(a)
        assertTrue(page(a).showsTerminal)

        assertFalse(page(b).hasTerminal)
        assertTrue("marked «Chat only»", page(b).chatOnly)
        viewModel.toggleTerminal(b)
        assertFalse("no terminal to switch to", page(b).showsTerminal)
    }

    @Test
    fun `without a terminal to show, a page shows its chat even when its terminal is this device's`() {
        fun pages(state: ClientState, opened: SessionRef = a) = ChatViewModel(MutableStateFlow(state), actions, opened, modelDispatcher = dispatcher).model.value.pages
        fun mine(state: ClientState) = ClientState(
            state.engines.map { engine ->
                val sessions = engine.state.sessions.mapValues { it.value.copy(agentTerminalOpenOn = me) }
                engine.copy(state = engine.state.copy(sessions = sessions).withTerminalDevice(me))
            },
        )

        // A stopped session read from the list (its terminal is offered, but not shown until the user opens it), and a
        // shell session: no agent's terminal.
        val noAgent = mine(client(sessions = listOf(TestFixtures.session("a", status = SessionStatus.Stopped), TestFixtures.session("b", sortOrder = 1).copy(kind = SessionKind.Shell))))
        assertEquals(listOf(false, false), pages(noAgent).map { it.showsTerminal })
        assertEquals(listOf(true, false), pages(noAgent).map { it.hasTerminal })
        assertFalse("reading it started nothing", "start e1/a" in actions.calls)

        // Running again: its terminal.
        assertEquals(listOf(true, true), pages(mine(client())).map { it.showsTerminal })
    }

    @Test
    fun `a failed launch stays in chat and starts only on explicit retry`() {
        val starting = TestFixtures.session("a", status = SessionStatus.Starting)
        val state = MutableStateFlow(client(sessions = listOf(starting))).also { actions.state = it }
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        val failed = starting.copy(
            status = SessionStatus.Stopped,
            state = SessionState.WaitingForUser,
            waitingFor = SessionWait(SessionWaitKind.Blocked, WaitSignal.Engine, reason = SessionBlockReason.Credentials),
        )
        state.value = client(sessions = listOf(failed))
        assertFalse(viewModel.closed.value)
        assertFalse(viewModel.terminal(a))
        assertFalse("start e1/a" in actions.calls)
        val answer = CompletableDeferred<Unit>().also { actions.startAnswer = it }
        viewModel.retryStart(a)
        viewModel.retryStart(a)
        assertEquals(1, actions.calls.count { it == "start e1/a" })
        answer.complete(Unit)
    }

    @Test
    fun `opening a stopped session's terminal starts it, and the terminal is followed once the start is answered and it runs`() {
        val stopped = client(sessions = listOf(TestFixtures.session("a", status = SessionStatus.Stopped)))
        val state = MutableStateFlow(stopped).also { actions.state = it }
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        fun page() = viewModel.model.value.pages.single()
        assertFalse("reading it starts nothing", "start e1/a" in actions.calls)

        val answer = CompletableDeferred<Unit>().also { actions.startAnswer = it }
        viewModel.toggleTerminal(a)
        assertEquals(1, actions.calls.count { it == "start e1/a" })
        assertTrue(page().showsTerminal)
        assertTrue("nothing to follow yet", page().terminalStarting)

        // Running before the answer: still waiting for it.
        state.running()
        assertTrue(page().terminalStarting)
        answer.complete(Unit)
        assertEquals(true to false, page().showsTerminal to page().terminalStarting)

        // From now on an ordinary session: stopped again, it is closed (back to the list), and nothing starts it.
        state.value = stopped
        assertTrue(viewModel.closed.value)
        assertEquals(1, actions.calls.count { it == "start e1/a" })
    }

    @Test
    fun `a starting session's terminal is followed at once, as its agent may be asking there`() {
        val starting = client(sessions = listOf(TestFixtures.session("a", status = SessionStatus.Starting)))
        val state = MutableStateFlow(starting).also { actions.state = it }
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        viewModel.toggleTerminal(a)
        fun shown() = viewModel.model.value.pages.single().let { it.showsTerminal to it.terminalStarting }
        assertEquals(true to false, shown())
        state.running()
        assertEquals(true to false, shown())
        assertFalse("start e1/a" in actions.calls)
    }

    @Test
    fun `a start that fails goes back to the chat and says why, unless the session runs anyway`() = runTest(dispatcher) {
        val stopped = client(sessions = listOf(TestFixtures.session("a", status = SessionStatus.Stopped)))
        val state = MutableStateFlow(stopped).also { actions.state = it }
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }

        actions.result = ActionResult.Failed(CallException.Disconnected("session.start", null))
        viewModel.toggleTerminal(a)
        assertFalse(viewModel.model.value.pages.single().showsTerminal)
        assertTrue("the choice went with the failure", state.value.engines.single().state.agentTerminalChoices.isEmpty())
        assertEquals(1, problems.size)

        // Another device started it meanwhile: its refusal is no failure.
        val answer = CompletableDeferred<Unit>().also { actions.startAnswer = it }
        viewModel.toggleTerminal(a)
        state.running()
        answer.complete(Unit)
        assertEquals(true to false, viewModel.model.value.pages.single().let { it.showsTerminal to it.terminalStarting })
        assertEquals(1, problems.size)
        job.cancel()
    }

    @Test
    fun `a loaded chat is not asked for, and an engine away loads when it comes back`() {
        val loaded = mapOf("a" to SessionChat(loaded = true))
        val state = MutableStateFlow(client(status = EngineStatus.Reconnecting, chats = loaded))
        ChatViewModel(state, actions, b, modelDispatcher = dispatcher)
        assertEquals(emptyList<String>(), actions.calls)
        state.value = client(chats = loaded)
        assertEquals(listOf("open e1/b"), actions.calls)
    }

    @Test
    fun `a failed history is asked again only after a reconnection`() {
        actions.history = ActionResult.Failed(CallException.Disconnected("chat.history", null))
        val state = MutableStateFlow(client())
        ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        state.value = client(sessions = listOf(TestFixtures.session("a", name = "x"), TestFixtures.session("b", sortOrder = 1)))
        assertEquals(listOf("open e1/a"), actions.calls)
        state.value = client(status = EngineStatus.Reconnecting)
        state.value = client()
        assertEquals(listOf("open e1/a", "open e1/a"), actions.calls)
    }

    @Test
    fun `a stopped session entered from the list is a page, the others are not`() {
        val state = MutableStateFlow(client(sessions = listOf(TestFixtures.session("a"), TestFixtures.session("b", status = SessionStatus.Stopped, sortOrder = 1), TestFixtures.session("c", status = SessionStatus.Stopped, sortOrder = 2))))
        val viewModel = ChatViewModel(state, actions, b, modelDispatcher = dispatcher)
        assertEquals(listOf(a, b), viewModel.model.value.pages.map { it.ref })
    }

    @Test
    fun `the question card's Cancel declines the question, as iOS's`() {
        val state = MutableStateFlow(client(sessions = listOf(TestFixtures.session("a", pending = TestFixtures.question(toolUseId = "toolu_q")))))
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        actions.calls.clear()
        viewModel.cancelQuestion(a, "r-toolu_q")
        assertEquals(listOf("permission r-toolu_q Deny e1/a"), actions.calls)
    }

    @Test
    fun `the menu's Clear context clears and stays, its Close session closes and goes back to the list`() = runTest(dispatcher) {
        val state = MutableStateFlow(client())
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        actions.calls.clear()
        viewModel.perform(a, SessionAction.Clear)
        assertEquals(listOf("clear e1/a"), actions.calls)
        assertFalse(viewModel.closed.value)

        actions.result = ActionResult.Failed(CallException.Disconnected("session.close", null))
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        viewModel.perform(a, SessionAction.Close)
        assertFalse("refused: it stays", viewModel.closed.value)
        assertEquals(1, problems.size)

        actions.result = ActionResult.Done(Unit)
        viewModel.perform(a, SessionAction.Close)
        assertTrue(viewModel.closed.value)
        // The engine's event has not arrived yet: the session is still a page, and the chat still goes back.
        state.value = client(sessions = listOf(TestFixtures.session("a", name = "renamed"), TestFixtures.session("b", sortOrder = 1)))
        assertTrue(viewModel.closed.value)
        job.cancel()
    }

    @Test
    fun `the menu gives the session to Koe or takes it, and the fox only follows what the engine publishes`() {
        val withKoe = { footprint: SessionKoeFootprint? ->
            ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("a").copy(koeFootprint = footprint)))))
        }
        val state = MutableStateFlow(withKoe(null))
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        assertTrue(SessionAction.GiveToKoe in viewModel.model.value.pages.single().sessionActions)
        actions.calls.clear()
        viewModel.perform(a, SessionAction.GiveToKoe)
        assertEquals(listOf("footprint true e1/a"), actions.calls)
        assertFalse("no fox until the engine says so", viewModel.model.value.pages.single().hasKoeFootprint)

        state.value = withKoe(SessionKoeFootprint.Koe)
        val page = viewModel.model.value.pages.single()
        assertTrue(page.hasKoeFootprint)
        assertTrue(SessionAction.TakeFromKoe in page.sessionActions)

        // Writing to a session Koe looks after leaves the footprint to the engine.
        actions.calls.clear()
        assertTrue(viewModel.send(a, "sigo yo"))
        assertEquals(listOf("send e1/a sigo yo"), actions.calls)
        viewModel.perform(a, SessionAction.TakeFromKoe)
        assertEquals("footprint false e1/a", actions.calls.last())
    }

    @Test
    fun `the session on screen closing or going away goes back`() = runTest(dispatcher) {
        val state = MutableStateFlow(client())
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        var closed = 0
        val job = launch { viewModel.closed.collect { if (it) closed++ } }
        // Another session stopping only leaves the pager.
        state.value = client(sessions = listOf(TestFixtures.session("a"), TestFixtures.session("b", status = SessionStatus.Stopped, sortOrder = 1)))
        assertEquals(listOf(a), viewModel.model.value.pages.map { it.ref })
        assertEquals(0, closed)
        // The one on screen stopping: closed.
        state.value = client(sessions = listOf(TestFixtures.session("a", status = SessionStatus.Stopped)))
        assertEquals(1, closed)
        job.cancel()
    }

    @Test
    fun `a session removed while on screen goes back`() = runTest(dispatcher) {
        val state = MutableStateFlow(client())
        val viewModel = ChatViewModel(state, actions, b, modelDispatcher = dispatcher)
        var closed = 0
        val job = launch { viewModel.closed.collect { if (it) closed++ } }
        state.value = client(sessions = listOf(TestFixtures.session("a")))
        assertEquals(1, closed)
        job.cancel()
    }

    @Test
    fun `a chat under another screen when its session stops goes back when it shows again`() = runTest(dispatcher) {
        // Nobody collects: the chat is under Git or a terminal while the engine restarts and stops its agents.
        val state = MutableStateFlow(client())
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        state.value = client(status = EngineStatus.Connecting, sessions = listOf(TestFixtures.session("a", status = SessionStatus.Stopped)))
        state.value = client(sessions = listOf(TestFixtures.session("a", status = SessionStatus.Stopped)))
        // Shown again (Back): it still knows, and goes back to the list.
        assertTrue(viewModel.closed.value)
        var closed = 0
        val job = launch { viewModel.closed.collect { if (it) closed++ } }
        assertEquals(1, closed)
        job.cancel()
    }

    @Test
    fun `a session that runs again before its chat shows is not closed`() = runTest(dispatcher) {
        val state = MutableStateFlow(client())
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        state.value = client(sessions = listOf(TestFixtures.session("a", status = SessionStatus.Stopped)))
        assertTrue(viewModel.closed.value)
        state.value = client()
        assertFalse(viewModel.closed.value)
    }

    @Test
    fun `a link opened before its engine connects waits, and does not go back`() = runTest(dispatcher) {
        val state = MutableStateFlow(ClientState())
        val viewModel = ChatViewModel(state, actions, b, modelDispatcher = dispatcher)
        var closed = 0
        val job = launch { viewModel.closed.collect { if (it) closed++ } }
        assertTrue(viewModel.model.value.waiting)
        state.value = client(status = EngineStatus.Connecting, sessions = emptyList())
        assertEquals(0, closed)
        state.value = client()
        assertFalse(viewModel.model.value.waiting)
        assertEquals(listOf("open e1/b"), actions.calls)
        // It ran when it arrived: stopping now is closing it.
        state.value = client(sessions = listOf(TestFixtures.session("a"), TestFixtures.session("b", status = SessionStatus.Stopped, sortOrder = 1)))
        assertEquals(1, closed)
        job.cancel()
    }

    @Test
    fun `each action goes to its session with its arguments`() {
        val viewModel = ChatViewModel(MutableStateFlow(client()), actions, a, modelDispatcher = dispatcher)
        actions.calls.clear()
        assertTrue(viewModel.send(b, "  hello\n"))
        assertFalse(viewModel.send(b, "   "))
        viewModel.retry(b, "m9")
        viewModel.cancel(b)
        viewModel.answerPermission(b, "r-toolu_1", PermissionDecision.AllowAlways)
        viewModel.answerQuestion(b, "r-q", 1, 0)
        viewModel.loadOlder(b)
        assertEquals(
            listOf(
                "send e1/b hello",
                "retry e1/b m9",
                "cancel e1/b",
                "permission r-toolu_1 AllowAlways e1/b",
                "question r-q 1 0 e1/b",
                "older e1/b",
            ),
            actions.calls,
        )
        viewModel.watch(setOf(a, b))
        assertEquals(setOf(a, b), actions.watched)
    }

    @Test
    fun `what was not done comes out as a problem`() = runTest(dispatcher) {
        val viewModel = ChatViewModel(MutableStateFlow(client()), actions, a, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        actions.sendResult = null
        assertFalse(viewModel.send(a, "hi"))
        actions.result = ActionResult.NotConnected
        viewModel.cancel(a)
        actions.result = ActionResult.Failed(CallException.Disconnected("permission.answer", null))
        viewModel.answerPermission(a, "r-toolu_1", PermissionDecision.Deny)
        actions.result = ActionResult.Failed(CallException.Remote("chat.cancel", RpcError(RpcErrorCode.Conflict, "the turn already ended")))
        viewModel.cancel(a)
        assertEquals(
            listOf(
                ActionProblem.Unavailable,
                ActionProblem.NotConnected,
                ActionProblem.Failed(),
                ActionProblem.Failed(EngineRefusal.Message("the turn already ended")),
            ),
            problems,
        )
        job.cancel()
    }

    @Test
    fun `an answer to a card already answered elsewhere is no problem`() = runTest(dispatcher) {
        val viewModel = ChatViewModel(MutableStateFlow(client()), actions, a, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        actions.result = ActionResult.Failed(CallException.Remote("permission.answer", RpcError(RpcErrorCode.Conflict, "no longer pending")))
        // Voice is told that neither was taken.
        assertFalse(viewModel.answerPermission(a, "r-toolu_1", PermissionDecision.Allow).await())
        assertFalse(viewModel.answerQuestion(a, "r-q", 0, 0).await())
        assertEquals(emptyList<ActionProblem>(), problems)
        actions.result = ActionResult.Done(Unit)
        assertTrue(viewModel.answerPermission(a, "r-toolu_1", PermissionDecision.Allow).await())
        job.cancel()
    }

    @Test
    fun `an internal message reaching Koe is painted as KoeCode's and sends nothing, and a user's «KoeCode» text stays the user's`() {
        // What decides is the item's type, never its text; nothing that arrives is ever sent.
        val koe = TestFixtures.koeSession()
        val notice = "[KoeCode] Plan «Web»\n- The checkout step is stopped\n\n[KoeCode] Plan «API»\n- The login step finished"
        fun item(id: String, rev: Long, kind: ChatItemKind, user: ChatUser? = null, peer: ChatPeer? = null) =
            ChatEntry.from(ChatItem(id = id, sessionId = "koe", rev = rev, ts = rev, kind = kind, user = user, peer = peer))!!
        val typed = item("u1", 1, ChatItemKind.User, user = ChatUser("[KoeCode] this is me", voice = false, delivery = ChatUserDelivery.Delivered))
        val arrived = item("p1", 2, ChatItemKind.Peer, peer = ChatPeer("m1", notice, outgoing = false, peerKind = ChatPeerKind.App))
        val ref = SessionRef("e1", "koe")
        val state = MutableStateFlow(client(sessions = listOf(koe), chats = mapOf("koe" to SessionChat(entries = listOf(typed), loaded = true))))
        val viewModel = ChatViewModel(state, actions, ref, modelDispatcher = dispatcher)
        val sent = actions.calls.toList()

        state.value = client(sessions = listOf(koe), chats = mapOf("koe" to SessionChat(entries = listOf(typed, arrived), loaded = true)))

        val entries = viewModel.model.value.pages.single { it.ref == ref }.entries
        assertTrue("the user's own text stays a user bubble", entries[0] is ChatEntry.User)
        val peer = (entries[1] as ChatEntry.Peer).peer
        assertEquals("KoeCode", peer.shownName(AppStrings.englishString))
        assertEquals("read whole, with its line breaks", notice, peer.text)
        assertEquals("an arrival sends nothing and asks nothing", sent, actions.calls)
        assertTrue(actions.calls.none { it.startsWith("send") })
    }

    // --- «Approve the plan and continue» ---------------------------------------------------------------

    private val planned = SessionChat()
        .upsert(ChatEntry.User("u1", "a", 1, 10, "Plan it", voice = false, delivery = ChatEntry.Delivery.Delivered, deviceName = null))
        .upsert(ChatEntry.Assistant("m1", "a", 2, 11, "The plan: …"))
        .copy(loaded = true)

    private fun inPlan(mode: PermissionMode = PermissionMode.Plan, activity: SessionActivity = SessionActivity.Idle) =
        TestFixtures.session("a", activity = activity)
            .copy(provider = AgentProvider.Codex, permissionMode = mode, providerCapabilities = listOf(ProviderCapability.PermissionModeSwitch))

    private fun planClient(session: ai.koecode.koewire.Session = inPlan(), catalog: Boolean = true) = ClientState(
        listOf(
            TestFixtures.engine(
                "e1", sessions = listOf(session), chats = mapOf("a" to planned),
            ).let { if (catalog) it.copy(state = it.state.withAgentCatalog(listOf(AgentFixtures.codex))) else it },
        ),
    )

    private fun ChatViewModel.planCard(ref: SessionRef = a) = model.value.pages.single { it.ref == ref }.plan

    @Test
    fun `approving the plan asks for the agent's default mode with continue, and the card goes until the session leaves plan`() {
        val state = MutableStateFlow(planClient())
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        assertEquals(PlanCard(PermissionMode.AutoMode, canApprove = true), viewModel.planCard())
        viewModel.approvePlan(a)
        assertEquals(listOf("mode autoMode true e1/a"), actions.calls.filter { it.startsWith("mode") })
        // Done, but the session's patch has not come yet: no card meanwhile, and a second press sends nothing.
        assertNull(viewModel.planCard())
        viewModel.approvePlan(a)
        assertEquals(1, actions.calls.count { it.startsWith("mode") })
        // The new mode arrives, then the session ends up idle in plan again (a new plan): the card is back.
        state.value = planClient(inPlan(mode = PermissionMode.AutoMode))
        assertNull(viewModel.planCard())
        state.value = planClient()
        assertNotNull(viewModel.planCard())
    }

    @Test
    fun `without the catalogue, it is loaded first to know the agent's default mode`() {
        val state = MutableStateFlow(planClient(catalog = false))
        actions.catalog = { state.value = planClient() }
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        viewModel.approvePlan(a)
        assertEquals(listOf("agents e1", "mode autoMode true e1/a"), actions.calls.filter { it.startsWith("agents") || it.startsWith("mode") })
    }

    @Test
    fun `a refusal shows the engine's reason and the card comes back while the session is in plan and idle`() = runTest(dispatcher) {
        val state = MutableStateFlow(planClient())
        val viewModel = ChatViewModel(state, actions, a, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        val busy = Text(code = "session_mode_busy", text = "Wait until the session is idle to change its mode")
        actions.result = ActionResult.Failed(CallException.Remote("session.set_permission_mode", RpcError(RpcErrorCode.Conflict, "busy", detail = busy)))
        viewModel.approvePlan(a)
        assertEquals(listOf<ActionProblem>(ActionProblem.Failed(EngineRefusal.Detail(busy))), problems)
        assertNotNull(viewModel.planCard())
        job.cancel()
    }

    @Test
    fun `a refusal once the session left plan is no error`() = runTest(dispatcher) {
        val state = MutableStateFlow(planClient())
        val refused = ActionResult.Failed(CallException.Remote("session.set_permission_mode", RpcError(RpcErrorCode.Conflict, "busy")))
        // Another device approved first: by the time the refusal comes, the session is in Auto and working.
        val late = object : ChatActions by actions {
            override suspend fun setPermissionMode(ref: SessionRef, mode: PermissionMode, continueWork: Boolean): ActionResult<Unit> {
                state.value = planClient(inPlan(mode = PermissionMode.AutoMode, activity = SessionActivity.Working))
                return refused
            }
        }
        val viewModel = ChatViewModel(state, late, a, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        viewModel.approvePlan(a)
        assertTrue(problems.isEmpty())
        assertNull(viewModel.planCard())
        job.cancel()
    }

    private fun meterClient(windows: Boolean = true): ClientState {
        val window = UsageWindow("primary", Text(code = "usage_window_five_hour", args = emptyMap(), text = "5 h"), usedPercent = 45, reportedAt = 1)
        val engine = TestFixtures.engine(
            "e1",
            sessions = listOf(TestFixtures.session("a").copy(provider = AgentProvider.Codex)),
        )
        val meter = SubscriptionMeter().loaded(listOf(SubscriptionUsage("codex", if (windows) listOf(window) else emptyList())))
        return ClientState(listOf(engine.copy(state = engine.state.copy(subscription = meter))))
    }

    @Test
    fun `opening the usage detail asks the engine's agents again, only while it shows the subscription`() = runTest(dispatcher) {
        val viewModel = ChatViewModel(MutableStateFlow(meterClient()), actions, a, modelDispatcher = dispatcher)
        val problems = mutableListOf<ActionProblem>()
        val job = launch { viewModel.problems.collect { problems += it } }
        actions.calls.clear()
        viewModel.openedUsage(a)
        assertEquals(listOf("subscription e1"), actions.calls)

        actions.calls.clear()
        actions.result = ActionResult.NotConnected
        viewModel.openedUsage(a)
        assertEquals(emptyList<ActionProblem>(), problems)
        actions.result = ActionResult.Failed(CallException.Disconnected("agents.subscription_usage", null))
        viewModel.openedUsage(a)
        assertEquals("only a failure is told", listOf(ActionProblem.Failed()), problems)

        val tokensOnly = ChatViewModel(MutableStateFlow(meterClient(windows = false)), actions, a, modelDispatcher = dispatcher)
        actions.calls.clear()
        tokensOnly.openedUsage(a)
        assertEquals("no subscription shown: nothing asked", emptyList<String>(), actions.calls)
        job.cancel()
    }
}
