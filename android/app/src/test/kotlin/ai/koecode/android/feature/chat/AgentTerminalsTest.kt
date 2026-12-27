// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.FakeTerminalFeed
import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.R
import ai.koecode.android.RecordingScreen
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.feature.terminal.ImagePasteProblem
import ai.koecode.android.held
import ai.koecode.connection.CallException
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.PromptImage
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.TerminalClosedReason
import ai.koecode.koewire.TerminalPasteImagesParams
import ai.koecode.koewire.TerminalPasteImagesResult
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.terminals.TerminalDevice
import ai.koecode.state.terminals.TerminalFrame
import ai.koecode.state.terminals.TerminalKey
import ai.koecode.state.terminals.TerminalOpenOn
import androidx.lifecycle.ViewModelStore
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * The agents' terminals of a chat (slot `agent`), against a fake feed and a recording screen: one per session,
 * kept until it leaves, taken only after the Terminal button; whether the page shows it is the session's state
 * (ChatViewModelTest), never the frames'. What every terminal does is in TerminalFollowerTest.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class AgentTerminalsTest {
    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val calls = FakeEngineCalls()
    private val ref = SessionRef("e1", "a")
    private val client = MutableStateFlow(ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("a"))))))

    private lateinit var recorded: RecordingScreen

    private val takes = AgentTerminalTakes()
    private val store = ViewModelStore()
    private val inputs = AgentTerminalInputs(CoroutineScope(dispatcher + SupervisorJob()), calls, worker = dispatcher)
    private val terminals = store.held { AgentTerminals(client, calls, { input -> RecordingScreen(input).also { recorded = it } }, takes, inputs) }

    private fun model() = terminals.of(ref)

    /** The terminal, opened when its view measured [cols]×[rows]. */
    private fun measured(cols: Int = 80, rows: Int = 24): FakeTerminalFeed {
        recorded.input.viewMeasured(cols, rows)
        return calls.terminals.last()
    }

    @Test
    fun `subscribes the session's agent slot with the view's size once it is measured`() {
        model()
        assertTrue(calls.terminals.isEmpty())

        val feed = measured(100, 30)

        assertEquals(TerminalKey("a", TerminalKey.AGENT), feed.key)
        assertEquals(100 to 30, feed.openedSize)
        assertFalse("a view that appeared took the terminal", feed.took)
    }

    @Test
    fun `only the Terminal button takes the terminal, once per press`() {
        takes.take(ref)
        model()
        assertTrue("the press takes it", measured().took)
        terminals.close(ref)

        // The session shown again on its terminal (a swipe, the chat opened again) takes nothing.
        model()
        assertFalse(measured().took)
        terminals.close(ref)

        // Back to the chat before the view opened: the press is gone.
        takes.take(ref)
        takes.drop(ref)
        model()
        assertFalse(measured().took)
    }

    @Test
    fun `open on another device, the terminal shows no notice of its own and takes nothing`() {
        takes.take(ref)
        val model = model()
        val feed = measured()
        feed.push(TerminalFrame.Output("buffer".toByteArray()))

        feed.push(TerminalFrame.Driver("ipad", 132, 43, isMe = false, openOn = TerminalOpenOn.Elsewhere(TerminalDevice("iPad de Ana", ClientKind.Ipad, isTablet = true))))

        assertNull("no «Abierta en …» over the agent's terminal: the session's state takes the page to its chat", model.state.value.openElsewhere)
        assertEquals("nothing taken in answer", emptyList<String>(), feed.sent)
    }

    @Test
    fun `the end of the terminal goes back to the chat`() {
        val model = model()
        val feed = measured()
        feed.push(TerminalFrame.Output("bye".toByteArray()))

        feed.push(TerminalFrame.Closed(TerminalClosedReason.Exited))

        assertTrue(model.state.value.leave)
        assertTrue(feed.closed)
    }

    @Test
    fun `the terminal on screen is the same until it leaves, and leaving unsubscribes it`() {
        val model = model()
        val feed = measured()
        assertSame("a configuration change finds it followed", model, terminals.of(ref))

        terminals.close(ref)

        assertEquals(listOf("close"), feed.sent)
        assertNotSame(model, terminals.of(ref))
    }

    @Test
    fun `leaving the chat unsubscribes every terminal`() {
        model()
        val first = measured()
        terminals.of(SessionRef("e1", "b"))
        val second = measured()

        store.clear()

        assertEquals(listOf("close"), first.sent)
        assertEquals(listOf("close"), second.sent)
    }

    private val image = PromptImage(data = byteArrayOf(1, 2, 3), mimeType = "image/jpeg")
    private val problems = mutableListOf<ImagePasteProblem>()

    /** The terminal, its failed pastes noted in [problems]. */
    private fun pasting(): FakeTerminalFeed {
        model()
        CoroutineScope(dispatcher).launch { inputs.problems.collect { problems += it } }
        return measured()
    }

    @Test
    fun `pasted images go to the engine, and what is typed meanwhile after them`() {
        val feed = pasting()
        val answered = CompletableDeferred<Unit>()
        calls.before = { _, _ -> answered.await() }
        calls.answer(RpcMethods.TerminalPasteImages, TerminalPasteImagesResult())

        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("look\r".toByteArray())
        assertTrue(model().pastingImages.value)
        assertEquals(emptyList<String>(), feed.sent)
        answered.complete(Unit)

        assertEquals(listOf(RpcMethods.TerminalPasteImages.name to TerminalPasteImagesParams("a", TerminalKey.AGENT, listOf(image))), calls.calls)
        assertEquals(listOf("type look\r"), feed.sent)
        assertFalse(model().pastingImages.value)
        assertEquals(emptyList<ImagePasteProblem>(), problems)
    }

    @Test
    fun `an engine without the call says what to do, and what was typed meanwhile is dropped`() {
        val feed = pasting()
        val answered = CompletableDeferred<Unit>()
        calls.before = { _, _ -> answered.await() }
        calls.answers[RpcMethods.TerminalPasteImages.name] =
            { ActionResult.Failed(CallException.Remote(RpcMethods.TerminalPasteImages.name, RpcError(RpcErrorCode.UnknownMethod, "unknown method"))) }

        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("look\r".toByteArray())
        answered.complete(Unit)

        assertEquals(listOf(ImagePasteProblem.Text(R.string.engine_remedy_update_engine)), problems)
        assertEquals("the Return would send the message without its image", emptyList<String>(), feed.sent)
        recorded.input.typed("again".toByteArray())
        assertEquals(listOf("type again"), feed.sent)
    }

    @Test
    fun `images that cannot go are refused here, each with its reason`() {
        pasting()
        recorded.input.pasted(17) { error("not read") }
        recorded.input.pasted(1) { throw java.io.IOException("not an image") }
        calls.frameLimit = 64
        recorded.input.pasted(1) { listOf(image) }

        assertEquals(listOf(R.string.chat_image_limit, R.string.chat_image_refused, R.string.chat_image_too_large).map(ImagePasteProblem::Text), problems)
        assertTrue(calls.calls.isEmpty())
    }

    @Test
    fun `without connection it says so`() {
        pasting()
        recorded.input.pasted(1) { listOf(image) }
        assertEquals(listOf(ImagePasteProblem.Action(ActionProblem.NotConnected)), problems)
    }

    /** Each paste of images waits for its own answer here, in order. */
    private fun answers(count: Int): List<CompletableDeferred<ActionResult<TerminalPasteImagesResult>>> {
        val answers = List(count) { CompletableDeferred<ActionResult<TerminalPasteImagesResult>>() }
        var asked = 0
        lateinit var answered: ActionResult<TerminalPasteImagesResult>
        calls.before = { _, _ -> answered = answers[asked++].await() }
        calls.answers[RpcMethods.TerminalPasteImages.name] = { answered }
        return answers
    }

    private val done = ActionResult.Done(TerminalPasteImagesResult())
    private val cut = ActionResult.Failed(CallException.Disconnected(RpcMethods.TerminalPasteImages.name, null))

    @Test
    fun `images pasted while others are on their way go after them, each with what was typed behind it`() {
        val feed = pasting()
        val (first, second) = answers(2)
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("a".toByteArray())
        var read = false
        recorded.input.pasted(1) { listOf(image).also { read = true } }
        recorded.input.typed("b\r".toByteArray())
        assertTrue("the clipboard is read when it is pasted", read)
        assertEquals("one at a time", 1, calls.calls.size)

        first.complete(done)
        assertEquals(listOf("type a"), feed.sent)
        assertEquals(2, calls.calls.size)
        assertTrue(model().pastingImages.value)
        second.complete(done)
        assertEquals(listOf("type a", "type b\r"), feed.sent)
        assertFalse(model().pastingImages.value)
    }

    @Test
    fun `the connection lost on the way says so once and drops all behind the images`() {
        val feed = pasting()
        val (first) = answers(1)
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("a".toByteArray())
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("\r".toByteArray())
        first.complete(cut)

        assertEquals(1, problems.size)
        assertEquals("the second images did not go", 1, calls.calls.size)
        assertEquals(emptyList<String>(), feed.sent)
        assertFalse(model().pastingImages.value)
        recorded.input.typed("again".toByteArray())
        assertEquals(listOf("type again"), feed.sent)
    }

    @Test
    fun `images go on when their terminal leaves the screen, and what was typed behind them follows`() {
        val feed = pasting()
        val (first) = answers(1)
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("look".toByteArray())
        recorded.input.typed("\r".toByteArray())
        store.clear()
        assertEquals(listOf("close"), feed.sent)
        assertTrue("shown again, it still says so", inputs.of(ref).pastingImages.value)

        first.complete(done)
        assertEquals(listOf("look", "\r"), calls.typedUnfollowed)
        assertEquals(emptyList<ImagePasteProblem>(), problems)
    }

    @Test
    fun `images that fail once their terminal left the screen are still told`() {
        pasting()
        val (first) = answers(1)
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("look\r".toByteArray())
        terminals.close(ref)
        first.complete(cut)

        assertEquals(1, problems.size)
        assertEquals(emptyList<String>(), calls.typedUnfollowed)
    }

    @Test
    fun `once the terminal left the screen and opened on another device, nothing behind the images on their way goes`() {
        pasting()
        val (first) = answers(1)
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("look\r".toByteArray())
        terminals.close(ref)
        calls.terminalsElsewhere = true
        first.complete(done)

        assertEquals("the second images did not go", 1, calls.calls.size)
        assertEquals(emptyList<String>(), calls.typedUnfollowed)
        assertEquals(emptyList<ImagePasteProblem>(), problems)
        assertFalse(inputs.of(ref).pastingImages.value)
    }

    @Test
    fun `opened on another device meanwhile, nothing behind the images goes, though they bring the terminal back`() {
        val feed = pasting()
        val (first) = answers(1)
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("look\r".toByteArray())
        feed.push(TerminalFrame.Driver("ipad", 80, 24, isMe = false, openOn = TerminalOpenOn.Elsewhere(null)))
        feed.push(TerminalFrame.Driver("me", 80, 24, isMe = true, openOn = TerminalOpenOn.Here))
        first.complete(done)

        assertEquals("the second images did not go", 1, calls.calls.size)
        assertEquals(emptyList<String>(), feed.sent.filter { it.startsWith("type") })
        recorded.input.typed("again".toByteArray())
        assertEquals(listOf("type again"), feed.sent.filter { it.startsWith("type") })
    }

    @Test
    fun `an error nobody expected fails as any other, and typing goes on`() {
        val feed = pasting()
        val answered = CompletableDeferred<Unit>()
        calls.before = { _, _ ->
            answered.await()
            error("broken")
        }
        recorded.input.pasted(1) { listOf(image) }
        recorded.input.typed("look\r".toByteArray())
        answered.complete(Unit)

        assertEquals(listOf(ImagePasteProblem.Action(ActionProblem.Failed())), problems)
        assertFalse(model().pastingImages.value)
        recorded.input.typed("again".toByteArray())
        assertEquals(listOf("type again"), feed.sent)
    }
}
