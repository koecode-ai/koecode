// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.TestFixtures
import ai.koecode.android.text.AppStrings
import ai.koecode.koewire.ChatPeerKind
import ai.koecode.koewire.ChatPeer
import ai.koecode.koewire.SessionKoeFootprint
import ai.koecode.android.TestFixtures.waitingOn
import ai.koecode.android.feature.sessions.SessionAction
import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatPermissionOutcome
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.SessionKind
import ai.koecode.koewire.ToolApproval
import ai.koecode.koewire.Diff
import ai.koecode.koewire.DiffHunk
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.TurnOrigin
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionPhase
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import ai.koecode.koewire.QuestionRoute
import ai.koecode.koewire.PendingPermission
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import ai.koecode.koewire.Session

class ChatModelTest {
    private fun state(vararg engines: ai.koecode.state.EngineView) = ClientState(engines.toList())

    private val twoQuestions = TestFixtures.question(
        toolUseId = "toolu_q",
        items = listOf(
            QuestionItem(question = "Which database?", header = "DB", options = listOf(QuestionOption("Postgres"), QuestionOption("SQLite", "Local file"))),
            QuestionItem(question = "Which port?", options = listOf(QuestionOption("5432"))),
        ),
        index = 1,
    )

    @Test
    fun `the pages are the open sessions of the opened one's engine in the Active list's order, plus the stopped ones kept`() {
        val client = state(
            TestFixtures.engine(
                "e1",
                projects = listOf(TestFixtures.project(TestFixtures.P1, "KoeCode"), TestFixtures.project(TestFixtures.P2, "Web")),
                sessions = listOf(
                    TestFixtures.session("loose", projectId = null, sortOrder = 0),
                    TestFixtures.session("a", projectId = TestFixtures.P2, sortOrder = 1),
                    TestFixtures.session("z", status = SessionStatus.Stopped, sortOrder = 2),
                    TestFixtures.session("b", status = SessionStatus.Starting, sortOrder = 3),
                ),
            ),
            TestFixtures.engine("e2", sessions = listOf(TestFixtures.session("c"))),
        )
        fun refs(vararg ids: String) = ids.map { SessionRef("e1", it) }
        val a = SessionRef("e1", "a")
        assertEquals("by project, then loose; not the other engine's", refs("b", "a", "loose"), chatPages(client, a, ChatScope.Running, emptySet()))
        assertEquals(refs("z", "b", "a", "loose"), chatPages(client, a, ChatScope.Running, setOf(SessionRef("e1", "z"))))
        assertEquals("the project open", refs("a"), chatPages(client, a, ChatScope.Project(TestFixtures.P2), emptySet()))
        assertEquals("a session of another project: every one", refs("b", "a", "loose"), chatPages(client, a, ChatScope.Project(TestFixtures.P1), emptySet()))
        assertEquals("the frozen inbox, its stopped ones out", refs("loose", "a"), chatPages(client, a, ChatScope.Inbox(listOf("loose", "z", "a")), emptySet()))
        assertEquals("not in the inbox: every one", refs("b", "a", "loose"), chatPages(client, a, ChatScope.Inbox(listOf("loose")), emptySet()))
    }

    @Test
    fun `a chat opened from the list swipes through the project open, or what waits for the user as the engine lists it then`() {
        val client = state(
            TestFixtures.engine(
                "e1",
                sessions = listOf(
                    TestFixtures.session("idle", sortOrder = 0),
                    TestFixtures.session("asks", pending = TestFixtures.permission(), sortOrder = 1),
                    TestFixtures.session("replied", awaitingSince = 5, sortOrder = 2),
                ),
            ).waitingOn("replied", "asks"),
        )
        assertEquals(ChatScope.Project(TestFixtures.P1), ChatScope.of(client, "e1", TestFixtures.P1, fromInbox = true))
        assertEquals("in the engine's order", ChatScope.Inbox(listOf("replied", "asks")), ChatScope.of(client, "e1", null, fromInbox = true))
        assertEquals(ChatScope.Running, ChatScope.of(client, "e1", null, fromInbox = false))
    }

    @Test
    fun `a page has the session, its chat and what the user can do`() {
        val chat = SessionChat()
            .upsert(ChatEntry.Assistant("m1", "s", 1, 10, "**hi**"))
            .copy(loaded = true, hasMoreBefore = true)
        val client = state(
            TestFixtures.engine(
                "e1",
                name = "Mac",
                sessions = listOf(TestFixtures.session("s", name = "koecode", activity = SessionActivity.Working)),
                chats = mapOf("s" to chat),
            ),
        )
        val page = ChatPageModel.of(client, SessionRef("e1", "s"))!!
        assertEquals("koecode", page.name)
        assertEquals("Mac", page.engineName)
        assertEquals(SessionPhase.Working, page.phase)
        assertTrue(page.processing)
        assertTrue(page.online)
        assertTrue(page.loaded)
        assertTrue(page.hasMoreBefore)
        assertEquals(listOf("m1"), page.entries.map { it.id })
        assertTrue(page.canCancel)
        assertNull(page.permission)
        assertNull(page.question)
    }

    @Test
    fun `a turn the engine opened is no «procesando» of the user's, and the stop button leaves it alone`() {
        fun page(origin: TurnOrigin?) = page(TestFixtures.session("s", activity = SessionActivity.Working, turnOrigin = origin))
        val background = page(TurnOrigin.Background)
        assertTrue(background.processing)
        assertTrue(background.background)
        assertFalse(background.canCancel)
        for (origin in listOf(TurnOrigin.User, null)) {
            val user = page(origin)
            assertTrue(user.processing)
            assertFalse(user.background)
            assertTrue(user.canCancel)
        }
    }

    /** The page of [session], alone in engine e1. */
    @Test
    fun `a stopped credential block offers retry without inventing a command`() {
        val session = TestFixtures.session("s").copy(
            status = SessionStatus.Stopped,
            state = SessionState.WaitingForUser,
            waitingFor = SessionWait(SessionWaitKind.Blocked, WaitSignal.Engine, reason = SessionBlockReason.Credentials),
        )
        val ref = SessionRef("e1", session.id)
        val client = state(TestFixtures.engine("e1", sessions = listOf(session)))
        assertEquals(listOf(ref), chatPages(client, ref, ChatScope.Running, emptySet()))
        assertNull(page(session).signIn!!.command)
        assertNull(page(session.copy(status = SessionStatus.Running)).signIn)
    }

    private fun page(session: Session) =
        ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(session))), SessionRef("e1", session.id))!!

    @Test
    fun `a session Koe looks after wears the fox in its header, one without it or taken by the user does not`() {
        assertTrue(page(TestFixtures.session("s").copy(koeFootprint = SessionKoeFootprint.Koe)).hasKoeFootprint)
        assertFalse(page(TestFixtures.session("s").copy(koeFootprint = SessionKoeFootprint.TakenByUser)).hasKoeFootprint)
        assertFalse(page(TestFixtures.session("s")).hasKoeFootprint)
        val koe = page(TestFixtures.koeSession("s").copy(koeFootprint = SessionKoeFootprint.Koe))
        assertTrue("Koe's own header wears Koe's fox", koe.isKoe)
        assertFalse(koe.hasKoeFootprint)
    }

    @Test
    fun `the chat's menu offers Koe the session or takes it, running and not Koe`() {
        fun actions(session: Session) =
            ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(session))), SessionRef("e1", session.id))!!.sessionActions
        assertEquals(listOf(SessionAction.Close, SessionAction.Clear, SessionAction.GiveToKoe), actions(TestFixtures.session("s")))
        assertEquals(
            listOf(SessionAction.Close, SessionAction.Clear, SessionAction.TakeFromKoe),
            actions(TestFixtures.session("s").copy(koeFootprint = SessionKoeFootprint.Koe)),
        )
        assertTrue("a stopped session", actions(TestFixtures.session("s", status = SessionStatus.Stopped)).none { it == SessionAction.GiveToKoe })
        assertEquals("Koe itself", emptyList<SessionAction>(), actions(TestFixtures.koeSession("s")))
    }

    @Test
    fun `a message Koe sent keeps its kind live and from the history, and reads as Koe's`() {
        val item = ChatItem(
            id = "p1", sessionId = "s", rev = 1, ts = 1_000, kind = ChatItemKind.Peer,
            peer = ChatPeer(messageId = "m1", text = "Corre los tests, por favor", outgoing = false, peerKind = ChatPeerKind.Koe),
        )
        val live = SessionChat().upsert(ChatEntry.from(item)!!)
        // After the engine restarts the chat comes back from chat.history, from the wire.
        val history = SessionChat().upsertAll(listOf(ChatEntry.from(ChatItem.fromValue(item.toValue()))!!))
        for (chat in listOf(live, history)) {
            val shown = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")), chats = mapOf("s" to chat))), SessionRef("e1", "s"))!!
            val peer = shown.entries.filterIsInstance<ChatEntry.Peer>().single().peer
            assertEquals(ChatPeerKind.Koe, peer.peerKind)
            assertEquals("Koe, en tu nombre", peer.shownName(AppStrings.spanishString))
        }
    }

    @Test
    fun `an unknown session or engine has no page`() {
        val client = state(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))))
        assertNull(ChatPageModel.of(client, SessionRef("e1", "nope")))
        assertNull(ChatPageModel.of(client, SessionRef("e9", "s")))
    }

    @Test
    fun `a pending permission gives the permission card, answerable while connected`() {
        val session = TestFixtures.session("s", activity = SessionActivity.WaitingPermission, pending = TestFixtures.permission("Bash"))
        val online = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(session))), SessionRef("e1", "s"))!!
        assertEquals(PermissionCard(requestId = "r-toolu_1", tool = "Bash", message = KoeWireFixtures.permissionMessage("rm -rf build/"), allowAlways = true, canAnswer = true, options = KoeWireFixtures.permissionOptions(allowAlways = true)), online.permission)
        assertNull(online.question)
        assertFalse(online.canCancel)

        val offline = ChatPageModel.of(
            state(TestFixtures.engine("e1", status = EngineStatus.Reconnecting, sessions = listOf(session))),
            SessionRef("e1", "s"),
        )!!
        assertEquals(false, offline.permission?.canAnswer)
        assertFalse(offline.online)
        // Prompts queue while the engine is away.
    }

    @Test
    fun `a pending question gives the question card at its current question`() {
        val session = TestFixtures.session("s", activity = SessionActivity.WaitingPermission, pending = twoQuestions)
        val page = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(session))), SessionRef("e1", "s"))!!
        assertNull(page.permission)
        assertNotNull(page.question)
        val card = page.question!!
        assertEquals(1L, card.questionIndex)
        assertEquals(2, card.count)
        assertEquals("Which port?", card.text)
        assertNull(card.header)
        assertEquals(listOf("5432"), card.options.map { it.label })
        assertTrue(card.canAnswer)
        assertEquals("its Cancel declines this question", "r-toolu_q", card.requestId)
        assertTrue(card.canCancel)

        val offline = ChatPageModel.of(state(TestFixtures.engine("e1", status = EngineStatus.Unreachable, sessions = listOf(session))), SessionRef("e1", "s"))!!
        assertFalse("no Cancel while the engine is away", offline.question!!.canCancel)
    }

    @Test
    fun `a question routed to Koe is still shown and answerable, marked so, and Koe's note shows on its card`() {
        fun page(pending: PendingPermission) = ChatPageModel.of(
            state(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s", activity = SessionActivity.WaitingPermission, pending = pending)))),
            SessionRef("e1", "s"),
        )!!.question!!
        val withKoe = page(twoQuestions.copy(route = QuestionRoute.Koe))
        assertTrue(withKoe.withKoe)
        assertTrue("answerable here", withKoe.canAnswer)
        assertNull(withKoe.koeNote)

        val handed = page(twoQuestions.copy(route = QuestionRoute.User, koeNote = "I'd pick the **staging** fixture"))
        assertFalse(handed.withKoe)
        assertEquals("verbatim, plain", "I'd pick the **staging** fixture", handed.koeNote)
        assertNull("a blank note is none", page(twoQuestions.copy(koeNote = "  ")).koeNote)
        assertFalse("no route: the user's", page(twoQuestions).withKoe)
    }

    @Test
    fun `the chat's menu offers the list's Clear context and Close session, not for Koe nor while the engine is away`() {
        val running = TestFixtures.session("s")
        val ref = SessionRef("e1", "s")
        val page = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(running))), ref)!!
        assertEquals(listOf(SessionAction.Close, SessionAction.Clear, SessionAction.GiveToKoe), page.sessionActions)

        val koe = TestFixtures.koeSession("s")
        assertEquals(emptyList<SessionAction>(), ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(koe))), ref)!!.sessionActions)
        val away = TestFixtures.engine("e1", status = EngineStatus.Reconnecting, sessions = listOf(running))
        assertEquals(emptyList<SessionAction>(), ChatPageModel.of(state(away), ref)!!.sessionActions)
        val stopped = TestFixtures.session("s", status = SessionStatus.Stopped)
        assertEquals("a stopped session has neither", emptyList<SessionAction>(), ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(stopped))), ref)!!.sessionActions)
    }

    @Test
    fun `an AskUserQuestion whose question has not arrived gives a question card to answer on the host, not Allow or Deny`() {
        val unknown = twoQuestions.copy(question = null)
        val session = TestFixtures.session("s", activity = SessionActivity.WaitingPermission, pending = unknown)
        val page = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(session))), SessionRef("e1", "s"))!!
        assertNull(page.permission)
        val card = page.question!!
        assertNull(card.text)
        assertTrue(card.options.isEmpty())
        assertFalse(card.canAnswer)
        assertEquals(SessionPhase.HasQuestion, page.phase)
    }

    @Test
    fun `the screen waits while the session on screen is not known`() {
        val screen = ChatScreenModel(pages = emptyList(), current = SessionRef("e1", "s"))
        assertTrue(screen.waiting)
        assertEquals(-1, screen.currentIndex)
    }

    // --- Tool summaries ------------------------------------------------------------------------------

    @Test
    fun `a tool's summary is the host's, else its most telling input`() {
        assertEquals("Edit App.kt", ToolText.summary("Edit App.kt\nmore", null))
        val input = mapOf("timeout" to KoeValue.of(5), "command" to KoeValue.of("ls -la\nwc -l"))
        assertEquals("ls -la", ToolText.summary(null, input))
        assertNull(ToolText.summary(" ", mapOf("timeout" to KoeValue.of(5))))
    }

    @Test
    fun `a tool's input is summarized field by field, values cut`() {
        val long = "x".repeat(ToolText.MAX_VALUE_CHARS + 50)
        val text = ToolText.input(mapOf("file_path" to KoeValue.of("/a.kt"), "content" to KoeValue.of(long), "flags" to KoeValue.of(listOf(1, true))))!!
        val lines = text.lines()
        assertEquals("file_path: /a.kt", lines[0])
        assertEquals(ToolText.MAX_VALUE_CHARS + "content: ".length, lines[1].length)
        assertTrue(lines[1].endsWith("…"))
        assertEquals("flags: [1, true]", lines[2])
        assertNull(ToolText.input(emptyMap()))
    }

    @Test
    fun `a diff is unified text, at most so many lines`() {
        val diff = Diff(
            filePath = "a.kt",
            isNewFile = false,
            hunks = listOf(DiffHunk(oldStart = 1, oldLines = 1, newStart = 1, newLines = 1, lines = listOf("-old", "+new"))),
        )
        assertEquals("@@ -1,1 +1,1 @@\n-old\n+new" to 0, ToolText.diff(diff))

        val big = diff.copy(hunks = listOf(DiffHunk(1, 0, 1, 100, List(100) { "+$it" })))
        val (text, more) = ToolText.diff(big)
        assertEquals(ToolText.MAX_DIFF_LINES, text.lines().size)
        assertEquals(101 - ToolText.MAX_DIFF_LINES, more)
    }

    @Test
    fun `each delivery of a prompt has its mark, the clock while it waits for the engine`() {
        val marks = ChatEntry.Delivery.entries.associateWith { DeliveryMark.of(it, online = true) }
        assertEquals(
            mapOf(
                ChatEntry.Delivery.Sending to DeliveryMark.Sending,
                ChatEntry.Delivery.Received to DeliveryMark.Received,
                ChatEntry.Delivery.Delivered to DeliveryMark.Delivered,
                ChatEntry.Delivery.Failed to DeliveryMark.Failed,
                ChatEntry.Delivery.Discarded to DeliveryMark.Discarded,
            ),
            marks,
        )
        assertEquals(DeliveryMark.Queued, DeliveryMark.of(ChatEntry.Delivery.Sending, online = false))
        assertEquals(DeliveryMark.Delivered, DeliveryMark.of(ChatEntry.Delivery.Delivered, online = false))
    }

    // --- Sessions of any agent (ACP) and automatic approvals ------------------------------------------------

    /** A session of «Fake ACP», an ACP agent this app does not know, with no terminal of its own. */
    private fun fakeAcp(id: String = "s", pending: ai.koecode.koewire.PendingPermission? = null) =
        TestFixtures.session(id, pending = pending, activity = if (pending != null) SessionActivity.WaitingPermission else SessionActivity.Idle)
            .copy(provider = AgentProvider.Acp, agent = "fake-acp", providerCapabilities = listOf(ProviderCapability.Resume, ProviderCapability.ToolDeny))

    @Test
    fun `a session without agent_terminal shows its chat and offers no terminal, even if the terminal was chosen`() {
        val page = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(fakeAcp()))), SessionRef("e1", "s"), ownView = SessionView.Terminal)!!
        assertFalse(page.hasTerminal)
        assertFalse(page.showsTerminal)
        assertTrue("marked «Chat only»", page.chatOnly)

        val withTerminal = fakeAcp().copy(providerCapabilities = listOf(ProviderCapability.AgentTerminal), agentTerminalOpenOn = TestFixtures.DEVICE)
        val shown = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(withTerminal))), SessionRef("e1", "s"), ownView = SessionView.Terminal)!!
        assertTrue("an agent announcing agent_terminal has it", shown.hasTerminal)
        assertTrue(shown.showsTerminal)
        assertFalse(shown.chatOnly)

        val claudeCode = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))), SessionRef("e1", "s"))!!
        assertTrue(claudeCode.hasTerminal)
        assertNull("Claude Code is not named in the header", claudeCode.agent)
        assertFalse(claudeCode.chatOnly)
    }

    @Test
    fun `chat only marks an agent without a terminal, even stopped, but never a shell nor Claude Code stopped`() {
        fun page(session: ai.koecode.koewire.Session) =
            ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(session))), SessionRef("e1", session.id))!!
        val codex = TestFixtures.session("s").copy(provider = AgentProvider.Codex, providerCapabilities = listOf(ProviderCapability.Resume))
        assertTrue(page(codex).chatOnly)
        assertTrue("stopped too", page(codex.copy(status = SessionStatus.Stopped)).chatOnly)
        assertFalse("a stopped Claude Code has no terminal now, but has one", page(TestFixtures.session("s", status = SessionStatus.Stopped)).chatOnly)
        assertFalse(page(TestFixtures.session("s").copy(kind = SessionKind.Shell)).chatOnly)
    }

    @Test
    fun `Koe's page wears the fox, a project's session does not`() {
        fun page(session: ai.koecode.koewire.Session) =
            ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(session))), SessionRef("e1", session.id))!!
        assertTrue(page(TestFixtures.session("koe").copy(role = ai.koecode.koewire.SessionRole.Orchestrator)).isKoe)
        assertFalse(page(TestFixtures.session("s")).isKoe)
    }

    @Test
    fun `an ACP session's page works like Claude Code's, with its chat, prompts and the same permission card`() {
        val chat = SessionChat().upsert(ChatEntry.Assistant("m1", "s", 1, 10, "Hello from Fake ACP")).copy(loaded = true)
        val engine = TestFixtures.engine("e1", sessions = listOf(fakeAcp(pending = TestFixtures.permission("Bash"))), chats = mapOf("s" to chat))
            .let { it.copy(state = it.state.withAgentCatalog(listOf(CatalogAgent("fake-acp", "Fake ACP", AgentProvider.Acp, AgentOrigin.Included, installed = true, login = AgentLogin.Ok)))) }
        val page = ChatPageModel.of(state(engine), SessionRef("e1", "s"))!!
        assertEquals(listOf("m1"), page.entries.map { it.id })
        assertEquals(PermissionCard(requestId = "r-toolu_1", tool = "Bash", message = KoeWireFixtures.permissionMessage("rm -rf build/"), allowAlways = true, canAnswer = true, options = KoeWireFixtures.permissionOptions(allowAlways = true)), page.permission)
        assertEquals("Fake ACP", page.agent?.name)
    }

    @Test
    fun `N automatic approvals and one answered permission give one card and N marks, live and from the history`() {
        fun tool(n: Int, approval: ToolApproval?) = ChatItem(
            id = "t$n", sessionId = "s", rev = n.toLong(), ts = n.toLong(), kind = ChatItemKind.Tool,
            tool = ChatTool(toolUseId = "toolu_$n", name = "Bash", state = ChatToolState.Succeeded, approval = approval),
        )
        val items = listOf(
            tool(1, ToolApproval.Auto),
            tool(2, ToolApproval.Always),
            tool(3, ToolApproval.Unknown("by_policy")),
            ChatItem(
                id = "koewire", sessionId = "s", rev = 4, ts = 4, kind = ChatItemKind.Permission,
                permission = ChatPermission(requestId = "r-1", tool = "Bash", message = KoeWireFixtures.permissionMessage("rm -rf build/"), toolUseId = "toolu_5", outcome = ChatPermissionOutcome.AllowedAlways),
            ),
            tool(5, null),
        )
        // Live: one item at a time. History: the page as `chat.history` gives it, decoded from the wire.
        val live = items.fold(SessionChat()) { chat, item -> chat.upsert(ChatEntry.from(item)!!) }
        val history = SessionChat().upsertAll(items.map { ChatEntry.from(ChatItem.fromValue(it.toValue()))!! })
        for ((how, chat) in listOf("live" to live, "history" to history)) {
            val page = ChatPageModel.of(state(TestFixtures.engine("e1", sessions = listOf(fakeAcp()), chats = mapOf("s" to chat))), SessionRef("e1", "s"))!!
            val cards = page.entries.filterIsInstance<ChatEntry.Permission>()
            val marks = page.entries.filterIsInstance<ChatEntry.Tool>().associate { it.id to ToolApprovalMark.of(it.tool) }
            assertEquals(how, 1, cards.size)
            assertEquals(how, ChatPermissionOutcome.AllowedAlways, cards.single().permission.outcome)
            assertEquals(how, mapOf("t1" to ToolApprovalMark.Auto, "t2" to ToolApprovalMark.Always, "t3" to ToolApprovalMark.Auto, "t5" to null), marks)
            assertNull("an automatic approval is no pending permission: nothing to answer or to speak", page.permission)
        }
    }
}
