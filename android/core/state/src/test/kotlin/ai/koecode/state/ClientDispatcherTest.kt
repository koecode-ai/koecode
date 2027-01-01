// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.LoopbackPortsParams
import ai.koecode.koewire.PermissionAnswerParams
import ai.koecode.koewire.PermissionAnswerParamsDecision
import ai.koecode.koewire.PermissionOption
import ai.koecode.koewire.PermissionOptionKind
import ai.koecode.koewire.ProjectCreateParams
import ai.koecode.koewire.ProjectMainSession
import ai.koecode.koewire.QuestionAnswerParams
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.SessionSetWebViewParams
import ai.koecode.koewire.VoiceOptions
import ai.koecode.koewire.WebView
import ai.koecode.state.chat.ChatEntry
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** `ClientDispatcher` and the host's capabilities: every action as its KoeWire call, routed by `SessionRef`. */
@OptIn(ExperimentalCoroutinesApi::class)
class ClientDispatcherTest {
    private val StoreRig.ref get() = SessionRef(host.engineId, KoeWire.S1)

    private fun StoreRig.chat() = store.state.value.chat(KoeWire.S1)

    private fun TestScope.rig(connect: Boolean = true, onInteraction: (SessionRef) -> Unit = {}): StoreRig {
        val host = FakeHost("engine-1").apply {
            sessions = listOf(KoeWire.session())
            projects = listOf(KoeWire.project())
            seq = 10
        }
        val ids = generateSequence(1) { it + 1 }.map { "00000000-0000-4000-8000-%012d".format(it) }.iterator()
        return storeRig(host, connect) { ClientDispatcher(it, backgroundScope, wallClock = { 42 }, onInteraction = onInteraction, newMessageId = { ids.next() }) }
    }

    @Test
    fun lostImageAcknowledgementMergesIntoOneRow() = runTest {
        val r = rig(connect = false)
        r.host.sessions = listOf(KoeWire.session().copy(
            status = ai.koecode.koewire.SessionStatus.Running, imageInput = true,
        ))
        r.link.connect()
        runCurrent()
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        r.host.gates[RpcMethods.SessionSend.name] = gate
        val id = r.dispatcher.send(r.ref, "photo", images = listOf(ai.koecode.koewire.PromptImage(byteArrayOf(1), "image/png")))!!
        runCurrent()
        assertEquals(1, r.host.calls(RpcMethods.SessionSend.name).size)
        val accepted = KoeWire.userItem(id, ts = 50, text = "photo", delivery = ChatUserDelivery.Delivered, rev = 2)
        r.link.drop()
        gate.completeExceptionally(ai.koecode.connection.CallException.Disconnected(RpcMethods.SessionSend.name, null, true))
        r.host.gates.remove(RpcMethods.SessionSend.name)
        runCurrent()
        val next = r.link.connect()
        r.link.continuity.outbox.flush(next, backgroundScope)
        runCurrent()
        next.emit(KoeWire.chat(accepted))
        runCurrent()
        assertEquals(listOf(id, id), r.host.calls(RpcMethods.SessionSend.name).map { it.params(RpcMethods.SessionSend).messageId })
        assertEquals(1, r.chat().entries.count { it.id == id })
        assertEquals(ChatEntry.Delivery.Delivered, (r.chat()[id] as ChatEntry.User).delivery)
    }

    @Test
    fun imageCapabilityPatchReleasesQueueWithoutReload() = runTest {
        val r = rig(connect = false)
        r.host.sessions = listOf(KoeWire.session().copy(
            status = ai.koecode.koewire.SessionStatus.Running, imageInput = null,
        ))
        val images = listOf(ai.koecode.koewire.PromptImage(data = byteArrayOf(5, 6), mimeType = "image/png"))
        val id = r.dispatcher.send(r.ref, "", images = images)!!
        val after = r.dispatcher.send(r.ref, "after")!!
        runCurrent()
        assertTrue(r.host.calls.isEmpty())
        val session = r.link.connect()
        repeat(2) { r.link.continuity.outbox.flush(session, backgroundScope) }
        runCurrent()
        assertTrue(r.host.calls(RpcMethods.SessionSend.name).isEmpty())
        val lists = r.host.calls(RpcMethods.SessionList.name).size
        session.emit(KoeWire.patch(2, ai.koecode.koewire.SessionChanges(imageInput = true)))
        runCurrent()
        assertEquals(lists, r.host.calls(RpcMethods.SessionList.name).size)
        val sends = r.host.calls(RpcMethods.SessionSend.name).map { it.params(RpcMethods.SessionSend) }
        assertEquals(listOf(id, after), sends.map { it.messageId })
        val params = sends.first()
        assertEquals(id, params.messageId)
        assertEquals(images, params.images)
    }

    @Test
    fun imageOnlyReconnection() = runTest {
        val r = rig(connect = false)
        r.host.sessions = listOf(KoeWire.session().copy(
            status = ai.koecode.koewire.SessionStatus.Running, imageInput = true,
        ))
        val images = listOf(ai.koecode.koewire.PromptImage(data = byteArrayOf(5, 6), mimeType = "image/png"))
        val id = r.dispatcher.send(r.ref, "", images = images)!!
        val after = r.dispatcher.send(r.ref, "after")!!
        runCurrent()
        assertTrue(r.host.calls.isEmpty())
        val session = r.link.connect()
        repeat(2) { r.link.continuity.outbox.flush(session, backgroundScope) }
        runCurrent()
        val sends = r.host.calls(RpcMethods.SessionSend.name).map { it.params(RpcMethods.SessionSend) }
        assertEquals(listOf(id, after), sends.map { it.messageId })
        val params = sends.first()
        assertEquals(id, params.messageId)
        assertEquals(images, params.images)
    }

    @Test
    fun `send shows the prompt at once and marks it received when the host takes it`() = runTest {
        val r = rig()
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        r.host.gates[RpcMethods.SessionSend.name] = gate
        val id = r.dispatcher.send(r.ref, "hola")!!
        val local = r.chat()[id] as ChatEntry.User
        assertEquals(ChatEntry.Delivery.Sending, local.delivery)
        assertEquals("hola", local.text)
        assertEquals(42L, local.ts)

        gate.complete(Unit)
        runCurrent()
        val call = r.host.calls(RpcMethods.SessionSend.name).single()
        assertEquals(SessionSendParams(sessionId = KoeWire.S1, messageId = id, text = "hola"), call.params(RpcMethods.SessionSend))
        assertEquals(ChatEntry.Delivery.Received, (r.chat()[id] as ChatEntry.User).delivery)

        // The host's copy says where it is from then on.
        r.link.current.emit(KoeWire.chat(KoeWire.userItem(id, ts = 50, text = "hola", delivery = ChatUserDelivery.Delivered, rev = 2)))
        runCurrent()
        assertEquals(ChatEntry.Delivery.Delivered, (r.chat()[id] as ChatEntry.User).delivery)
    }

    @Test
    fun `send while disconnected waits in the outbox and goes with the next session`() = runTest {
        val r = rig(connect = false)
        val id = r.dispatcher.send(r.ref, "offline")!!
        runCurrent()
        assertTrue(r.host.calls.isEmpty())
        assertEquals(ChatEntry.Delivery.Sending, (r.chat()[id] as ChatEntry.User).delivery)
        assertEquals(listOf(id), r.link.continuity.outbox.pending())

        val session = r.link.connect()
        // What a real protocol session does once its handshake is done.
        r.link.continuity.outbox.flush(session, backgroundScope)
        runCurrent()
        assertEquals(id, r.host.calls(RpcMethods.SessionSend.name).single().params(RpcMethods.SessionSend).messageId)
        assertEquals(ChatEntry.Delivery.Received, (r.chat()[id] as ChatEntry.User).delivery)
    }

    @Test
    fun `a prompt the host refuses fails and can be retried with the same id`() = runTest {
        val r = rig()
        r.host.failing[RpcMethods.SessionSend.name] = RpcErrorCode.NotFound
        val id = r.dispatcher.send(r.ref, "hola")!!
        runCurrent()
        assertEquals(ChatEntry.Delivery.Failed, (r.chat()[id] as ChatEntry.User).delivery)

        r.host.failing.clear()
        assertTrue(r.dispatcher.retry(r.ref, id))
        runCurrent()
        val sends = r.host.calls(RpcMethods.SessionSend.name).map { it.params(RpcMethods.SessionSend).messageId }
        assertEquals(listOf(id, id), sends)
        assertEquals(ChatEntry.Delivery.Received, (r.chat()[id] as ChatEntry.User).delivery)
        assertFalse(r.dispatcher.retry(r.ref, id))
    }

    @Test
    fun `a dictated prompt carries its voice options, and a retry keeps them`() = runTest {
        val interactions = mutableListOf<SessionRef>()
        val r = rig { interactions.add(it) }
        r.host.failing[RpcMethods.SessionSend.name] = RpcErrorCode.NotFound
        val voice = VoiceOptions(language = "es-ES")
        val id = r.dispatcher.send(r.ref, "hola", voice = voice)!!
        assertTrue((r.chat()[id] as ChatEntry.User).voice)
        runCurrent()
        assertEquals(ChatEntry.Delivery.Failed, (r.chat()[id] as ChatEntry.User).delivery)

        r.host.failing.clear()
        assertTrue(r.dispatcher.retry(r.ref, id))
        runCurrent()
        val sends = r.host.calls(RpcMethods.SessionSend.name).map { it.params(RpcMethods.SessionSend) }
        assertEquals(List(2) { SessionSendParams(sessionId = KoeWire.S1, messageId = id, text = "hola", voice = voice) }, sends)

        // A typed prompt has none.
        val typed = r.dispatcher.send(r.ref, "escrito")!!
        assertEquals(List(3) { r.ref }, interactions)
        runCurrent()
        assertFalse((r.chat()[typed] as ChatEntry.User).voice)
        assertNull(r.host.calls(RpcMethods.SessionSend.name).last().params(RpcMethods.SessionSend).voice)
    }

    @Test
    fun `a prompt never delivered expires and fails`() = runTest {
        val r = rig(connect = false)
        val id = r.dispatcher.send(r.ref, "lost")!!
        advanceTimeBy(ai.koecode.connection.ProtocolTimeouts.OUTBOX_TTL_MS + 1)
        runCurrent()
        assertEquals(ChatEntry.Delivery.Failed, (r.chat()[id] as ChatEntry.User).delivery)
    }

    @Test
    fun `nothing is sent for a blank text or an engine that is not paired`() = runTest {
        val r = rig()
        assertNull(r.dispatcher.send(r.ref, "  \n"))
        assertNull(r.dispatcher.send(SessionRef("other-engine", KoeWire.S1), "hola"))
        runCurrent()
        assertTrue(r.host.calls.isEmpty())
    }

    @Test
    fun `a card's option is answered with its option_id and its kind's decision`() = runTest {
        val options = listOf(
            PermissionOption("allow", PermissionOptionKind.AllowOnce, "Permitir una vez"),
            PermissionOption("always", PermissionOptionKind.AllowAlways),
            PermissionOption("reject", PermissionOptionKind.RejectOnce, "Rechazar"),
            PermissionOption("never", PermissionOptionKind.RejectAlways),
            PermissionOption("odd", PermissionOptionKind.of("ask_later")),
        )
        val decisions = listOf(
            PermissionAnswerParamsDecision.Allow,
            PermissionAnswerParamsDecision.AllowAlways,
            PermissionAnswerParamsDecision.Deny,
            PermissionAnswerParamsDecision.Deny,
            PermissionAnswerParamsDecision.Deny,
        )

        val thread = rig()
        for (option in options) {
            assertEquals(ActionResult.Done(Unit), thread.dispatcher.answerPermission(thread.ref, "r-01", option))
        }
        assertEquals(
            options.zip(decisions).map { (option, decision) -> PermissionAnswerParams(KoeWire.S1, "r-01", decision, option.optionId) },
            thread.host.calls.map { it.params(RpcMethods.PermissionAnswer) },
        )

        // The decision alone (the voice, the notifications, the question's «Cancel») never carries an option.
        thread.host.calls.clear()
        thread.dispatcher.answerPermission(thread.ref, "r-01", PermissionDecision.AllowAlways)
        assertEquals(
            PermissionAnswerParams(KoeWire.S1, "r-01", PermissionAnswerParamsDecision.AllowAlways),
            thread.host.calls.single().params(RpcMethods.PermissionAnswer),
        )
    }

    @Test
    fun `every session action is its KoeWire call with its params`() = runTest {
        val r = rig()
        assertEquals(ActionResult.Done(Unit), r.dispatcher.cancel(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.answerPermission(r.ref, "r-01", PermissionDecision.Allow))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.answerPermission(r.ref, "r-02", PermissionDecision.AllowAlways))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.answerPermission(r.ref, "r-03", PermissionDecision.Deny))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.answerQuestion(r.ref, "q1", questionIndex = 1, optionIndex = 2))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.answerQuestion(r.ref, "q2", questionIndex = 0, optionIndex = 1))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.close(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.start(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.clear(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.dismiss(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.delete(r.ref))

        // Without tunnel support a session can still publish its preview, but cannot ask for ports.
        assertEquals(Capability.LocalhostTunnel, EngineAction.of(RpcMethods.LoopbackPorts.name).capability)
        assertEquals(ActionResult.Unavailable, r.dispatcher.request(r.host.engineId, RpcMethods.LoopbackPorts, LoopbackPortsParams()))
        assertNull(EngineAction.of(RpcMethods.SessionSetWebView.name).capability)
        val preview = SessionSetWebViewParams(sessionId = KoeWire.S1, webView = WebView(url = "http://localhost:5173/"))
        assertIs<ActionResult.Done<*>>(r.dispatcher.request(r.host.engineId, RpcMethods.SessionSetWebView, preview))

        val calls = r.host.calls
        assertEquals(
            listOf(
                "session.cancel", "permission.answer", "permission.answer", "permission.answer", "question.answer", "question.answer",
                "session.close", "session.start", "session.clear", "session.dismiss", "session.delete", "session.set_web_view",
            ),
            calls.map { it.method },
        )
        assertEquals(KoeWire.S1, calls[0].params(RpcMethods.SessionCancel).sessionId)
        assertEquals(PermissionAnswerParams(KoeWire.S1, "r-01", PermissionAnswerParamsDecision.Allow), calls[1].params(RpcMethods.PermissionAnswer))
        assertEquals(PermissionAnswerParams(KoeWire.S1, "r-02", PermissionAnswerParamsDecision.AllowAlways), calls[2].params(RpcMethods.PermissionAnswer))
        assertEquals(PermissionAnswerParams(KoeWire.S1, "r-03", PermissionAnswerParamsDecision.Deny), calls[3].params(RpcMethods.PermissionAnswer))
        assertEquals(QuestionAnswerParams(KoeWire.S1, "q1", questionIndex = 1, optionIndex = 2), calls[4].params(RpcMethods.QuestionAnswer))
        assertEquals(QuestionAnswerParams(KoeWire.S1, "q2", questionIndex = 0, optionIndex = 1), calls[5].params(RpcMethods.QuestionAnswer))
        assertEquals(KoeWire.S1, calls[6].params(RpcMethods.SessionClose).sessionId)
        assertEquals(KoeWire.S1, calls[7].params(RpcMethods.SessionStart).sessionId)
        assertEquals(KoeWire.S1, calls[8].params(RpcMethods.SessionClear).sessionId)
        assertEquals(KoeWire.S1, calls[9].params(RpcMethods.SessionDismiss).sessionId)
        assertEquals(KoeWire.S1, calls[10].params(RpcMethods.SessionDelete).sessionId)
        assertEquals(preview, calls[11].params(RpcMethods.SessionSetWebView))
    }

    @Test
    fun `create sends the agent it is given and no model, which the engine puts`() = runTest {
        val r = rig()
        r.dispatcher.create(r.host.engineId, KoeWire.P1, agent = "codex")
        val params = r.host.calls.single().params(RpcMethods.SessionCreate)
        assertEquals("codex", params.agent)
        assertNull(params.model)
    }

    @Test
    fun `create returns the new session's ref and holds it at once`() = runTest {
        val r = rig()
        val result = r.dispatcher.create(r.host.engineId, KoeWire.P1, name = "nueva")
        val ref = assertIs<ActionResult.Done<SessionRef>>(result).value
        assertEquals(SessionRef(r.host.engineId, FakeHost.NEW_SESSION), ref)
        val params = r.host.calls.single().params(RpcMethods.SessionCreate)
        assertEquals(KoeWire.P1, params.projectId)
        assertEquals("nueva", params.name)
        assertTrue(FakeHost.NEW_SESSION in r.store.state.value.sessions)
    }

    @Test
    fun `a session in a subfolder sends its cwd`() = runTest {
        val r = rig()
        r.dispatcher.create(r.host.engineId, KoeWire.P1, cwd = "api/v2")
        assertEquals("api/v2", r.host.calls.single().params(RpcMethods.SessionCreate).cwd)
    }

    @Test
    fun `a project is created with its main session in one call, both held at once and the session's address returned`() = runTest {
        val r = rig()
        val main = ProjectMainSession(name = "api", agent = "fake-acp", cwd = "api", start = true)
        val result = r.dispatcher.createProject(r.host.engineId, "site", "/srv/site", main)
        assertEquals(SessionRef(r.host.engineId, FakeHost.NEW_SESSION), assertIs<ActionResult.Done<SessionRef>>(result).value)
        // One `project.create`, with the session: no `session.create`, no `project.update`.
        val params = r.host.calls.single().params(RpcMethods.ProjectCreate)
        assertEquals(ProjectCreateParams(name = "site", rootDirectory = "/srv/site", mainSession = main), params)
        assertEquals(listOf<ProjectMainSession?>(main), r.host.mainSessionsAsked)
        val state = r.store.state.value
        assertEquals("/srv/site", state.projects[FakeHost.NEW_PROJECT]?.rootDirectory)
        assertEquals(FakeHost.NEW_SESSION, state.projects[FakeHost.NEW_PROJECT]?.mainSessionId)
        // Its one session, the main one.
        assertEquals(listOf(FakeHost.NEW_SESSION), state.sessions.values.filter { it.projectId == FakeHost.NEW_PROJECT }.map { it.id })
        assertEquals("api", state.sessions[FakeHost.NEW_SESSION]?.name)

        // The host's events that follow change nothing.
        r.host.published.forEach { r.link.current.emit(KoeWire.event(it)) }
        runCurrent()
        assertEquals(state.projects, r.store.state.value.projects)
        assertEquals(state.sessions, r.store.state.value.sessions)
    }

    @Test
    fun `a project refused is not held, nor any session`() = runTest {
        val r = rig()
        r.host.failing[RpcMethods.ProjectCreate.name] = RpcErrorCode.InvalidParams
        assertIs<ActionResult.Failed>(r.dispatcher.createProject(r.host.engineId, "site", "relative"))
        assertNull(r.store.state.value.projects[FakeHost.NEW_PROJECT])
        assertNull(r.store.state.value.sessions[FakeHost.NEW_SESSION])
    }

    @Test
    fun `chat history opens the newest page and pages back while there is more`() = runTest {
        val r = rig()
        r.host.history = { _, before, _ ->
            when (before) {
                null -> page(KoeWire.userItem("m3", ts = 3, text = "c"), hasMore = true, cursor = "b1")
                "b1" -> page(KoeWire.userItem("m2", ts = 2, text = "b"), hasMore = false, cursor = "b2")
                else -> error("no page before $before")
            }
        }
        assertEquals(ActionResult.Done(Unit), r.dispatcher.openChat(r.ref))
        assertTrue(r.chat().loaded)
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadOlder(r.ref))
        assertEquals(listOf("m2", "m3"), r.chat().entries.map { it.id })
        // Nothing further back: no call.
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadOlder(r.ref))

        val pages = r.host.calls(RpcMethods.ChatHistory.name).map { it.params(RpcMethods.ChatHistory) }
        assertEquals(2, pages.size)
        assertEquals(KoeWire.S1, pages[0].sessionId)
        assertNull(pages[0].before)
        assertEquals("b1", pages[1].before)
    }

    @Test
    fun `an item loaded whole replaces its clipped copy unless a newer one came`() = runTest {
        val r = rig()
        fun call(command: String, rev: Long, clipped: Boolean) = KoeWire.toolItem("x1", ts = 1, ChatToolState.Running, rev).let {
            it.copy(tool = it.tool!!.copy(input = mapOf("command" to KoeValue.Str(command)), inputTruncated = if (clipped) true else null))
        }
        fun command() = (r.chat()["x1"] as ChatEntry.Tool).tool.input?.get("command")
        r.link.current.emit(KoeWire.chat(call("cat…", rev = 2, clipped = true)))
        runCurrent()
        r.host.items["x1"] = call("cat whole", rev = 2, clipped = false)
        assertEquals(ActionResult.Done(Unit), r.dispatcher.loadWholeItem(r.ref, "x1"))
        assertEquals(KoeValue.Str("cat whole"), command())
        r.host.items["x1"] = call("cat old", rev = 1, clipped = false)
        r.dispatcher.loadWholeItem(r.ref, "x1")
        assertEquals(KoeValue.Str("cat whole"), command())
    }

    @Test
    fun `chat watch asks each engine for its visible sessions once and remembers it`() = runTest {
        val r = rig()
        val other = SessionRef("engine-2", KoeWire.S2)
        r.dispatcher.watch(setOf(r.ref, other))
        r.dispatcher.watch(setOf(r.ref, other))
        val watch = r.host.calls(RpcMethods.ChatWatch.name).single().params(RpcMethods.ChatWatch)
        assertEquals(ChatWatchParams(sessionIds = listOf(KoeWire.S1)), watch)
        assertEquals(watch, r.link.continuity.chatWatch)
    }

    @Test
    fun `a session kept watched stays live whatever is on screen`() = runTest {
        val r = rig()
        val voice = SessionRef(r.host.engineId, KoeWire.S2)
        r.dispatcher.keepWatched(setOf(voice))
        r.dispatcher.watch(setOf(r.ref))
        // Off screen (the screen locked, another screen shown): the voice session is still watched.
        r.dispatcher.watch(emptySet())
        r.dispatcher.keepWatched(emptySet())
        val watched = r.host.calls(RpcMethods.ChatWatch.name).map { it.params(RpcMethods.ChatWatch).sessionIds }
        assertEquals(listOf(listOf(KoeWire.S2), listOf(KoeWire.S1, KoeWire.S2).sorted(), listOf(KoeWire.S2), emptyList()), watched)
    }

    @Test
    fun `a chat loaded and left unwatched gets what it missed once watched again`() = runTest {
        val r = rig()
        r.host.history = { _, _, after ->
            when (after) {
                null -> page(KoeWire.userItem("m1", ts = 1, text = "¿Qué tal?"))
                "m1" -> page(KoeWire.assistantItem("m2", ts = 2, text = "Todo bien."))
                else -> page()
            }
        }
        r.dispatcher.watch(setOf(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.openChat(r.ref))
        // The user goes to the list: the chat is not watched, and the reply's chat.upsert goes elsewhere.
        r.dispatcher.watch(setOf(SessionRef(r.host.engineId, KoeWire.S2)))
        assertEquals(listOf("m1"), r.chat().entries.map { it.id })
        // Back on the chat: watched again, and it asks for what came after its newest item.
        r.dispatcher.watch(setOf(r.ref))
        runCurrent()
        assertEquals(listOf("m1", "m2"), r.chat().entries.map { it.id })
        val after = r.host.calls(RpcMethods.ChatHistory.name).map { it.params(RpcMethods.ChatHistory).after }
        assertEquals(listOf(null, "m1"), after)
        // A chat that stays watched is not asked for again.
        r.dispatcher.watch(setOf(r.ref, SessionRef(r.host.engineId, KoeWire.S2)))
        runCurrent()
        assertEquals(2, r.host.calls(RpcMethods.ChatHistory.name).size)
    }

    @Test
    fun `a chat watched again while offline gets what it missed when the next session opens`() = runTest {
        val r = rig()
        r.host.history = { _, _, after ->
            when (after) {
                null -> page(KoeWire.userItem("m1", ts = 1, text = "¿Qué tal?"))
                "m1" -> page(KoeWire.assistantItem("m2", ts = 2, text = "Todo bien."))
                else -> page()
            }
        }
        r.dispatcher.watch(setOf(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.openChat(r.ref))
        r.dispatcher.watch(setOf(SessionRef(r.host.engineId, KoeWire.S2)))
        r.link.drop()
        // Back on the chat with no connection: remembered for the next session, which catches it up.
        r.dispatcher.watch(setOf(r.ref))
        r.link.connect()
        runCurrent()
        assertEquals(listOf("m1", "m2"), r.chat().entries.map { it.id })
    }

    @Test
    fun `a catch-up that failed is tried again with the next watch`() = runTest {
        val r = rig()
        r.host.history = { _, _, after ->
            when (after) {
                null -> page(KoeWire.userItem("m1", ts = 1, text = "¿Qué tal?"))
                "m1" -> page(KoeWire.assistantItem("m2", ts = 2, text = "Todo bien."))
                else -> page()
            }
        }
        val list = setOf(SessionRef(r.host.engineId, KoeWire.S2))
        r.dispatcher.watch(setOf(r.ref))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.openChat(r.ref))
        r.dispatcher.watch(list)
        r.host.failing[RpcMethods.ChatHistory.name] = RpcErrorCode.Unavailable
        r.dispatcher.watch(setOf(r.ref))
        runCurrent()
        assertEquals(listOf("m1"), r.chat().entries.map { it.id })
        // The history answers again: the chat is still known to miss something, and the next watch fills it.
        r.host.failing.remove(RpcMethods.ChatHistory.name)
        r.dispatcher.watch(list)
        r.dispatcher.watch(setOf(r.ref))
        runCurrent()
        assertEquals(listOf("m1", "m2"), r.chat().entries.map { it.id })
    }

    @Test
    fun `a chat watch that failed is asked again, and then what it missed is asked for`() = runTest {
        val r = rig()
        assertEquals(ActionResult.Done(Unit), r.dispatcher.openChat(r.ref))
        r.host.failing[RpcMethods.ChatWatch.name] = RpcErrorCode.Unavailable
        r.dispatcher.watch(setOf(r.ref))
        r.host.failing.remove(RpcMethods.ChatWatch.name)
        r.dispatcher.watch(setOf(r.ref))
        runCurrent()
        assertEquals(2, r.host.calls(RpcMethods.ChatWatch.name).size)
        // Loaded before it was watched: what came in between.
        assertEquals(2, r.host.calls(RpcMethods.ChatHistory.name).size)
    }

    @Test
    fun `a watch that failed is not sent again by the store when the next session opens`() = runTest {
        val r = rig()
        r.host.failing[RpcMethods.ChatWatch.name] = RpcErrorCode.Unavailable
        r.dispatcher.watch(setOf(r.ref))
        r.host.failing.remove(RpcMethods.ChatWatch.name)
        assertTrue(r.link.continuity.watchUnsent)
        r.link.drop()
        r.link.connect()
        runCurrent()
        // The session's hello says it: no second send from here.
        assertEquals(1, r.host.calls(RpcMethods.ChatWatch.name).size)
    }

    @Test
    fun `chat watch while disconnected is kept for the next session`() = runTest {
        val r = rig(connect = false)
        r.dispatcher.watch(setOf(r.ref))
        assertTrue(r.host.calls.isEmpty())
        assertEquals(ChatWatchParams(sessionIds = listOf(KoeWire.S1)), r.link.continuity.chatWatch)
    }

    @Test
    fun `actions on an engine that is not connected send nothing`() = runTest {
        val r = rig(connect = false)
        assertEquals(ActionResult.NotConnected, r.dispatcher.cancel(r.ref))
        assertEquals(ActionResult.NotConnected, r.dispatcher.cancel(SessionRef("unpaired", KoeWire.S1)))
        assertTrue(r.host.calls.isEmpty())
    }

    @Test
    fun `a host's error comes back as failed`() = runTest {
        val r = rig()
        r.host.failing[RpcMethods.SessionClose.name] = RpcErrorCode.Conflict
        val result = assertIs<ActionResult.Failed>(r.dispatcher.close(r.ref))
        assertIs<ai.koecode.connection.CallException.Remote>(result.error)
    }
}
