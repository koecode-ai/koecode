// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.terminal

import ai.koecode.android.FakeTerminalFeed
import ai.koecode.android.RecordingScreen
import ai.koecode.android.TestFixtures
import ai.koecode.android.web.LinkDestination
import ai.koecode.android.web.WebPages
import ai.koecode.connection.CallException
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.TerminalClosedReason
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.state.terminals.TerminalDevice
import ai.koecode.state.terminals.TerminalFrame
import ai.koecode.state.terminals.TerminalKey
import ai.koecode.state.terminals.TerminalOpenOn
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * What every remote terminal does (the process's and the agent's), against a fake feed
 * and a recording screen. What the end means for each screen is in ProcessViewModelTest and AgentTerminalsTest.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class TerminalFollowerTest {
    private val dispatcher = UnconfinedTestDispatcher()
    private val scope = CoroutineScope(dispatcher + Job())

    private val client = MutableStateFlow(TestFixtures.processesClient())

    /** Every terminal opened, in order. */
    private val feeds = mutableListOf<FakeTerminalFeed>()
    private var paired = true
    private val closedWith = mutableListOf<TerminalClosedReason>()

    private lateinit var recorded: RecordingScreen

    private val follower = TerminalFollower(
        scope = scope,
        client = client,
        engineId = "e1",
        screenOf = { input -> RecordingScreen(input).also { recorded = it } },
        subscribe = { cols, rows, take ->
            if (paired) FakeTerminalFeed(TerminalKey("t", TerminalKey.PROCESS), cols to rows, take).also { feeds += it } else null
        },
        onClosed = { closedWith += it },
    )

    @After
    fun tearDown() {
        scope.cancel()
    }

    /** The terminal, opened when its view measured [cols]×[rows]. */
    private fun measured(cols: Int = 80, rows: Int = 24): FakeTerminalFeed {
        recorded.input.viewMeasured(cols, rows)
        return feeds.last()
    }

    @Test
    fun `opens once its view is measured, with that size`() {
        assertTrue(feeds.isEmpty())
        assertFalse(follower.measured)

        val feed = measured(100, 30)

        assertEquals(100 to 30, feed.openedSize)
        assertTrue(follower.following)
        recorded.input.viewMeasured(90, 30)
        assertEquals("only once", 1, feeds.size)
    }

    @Test
    fun `paints the frames in order and is ready with the buffer`() {
        val feed = measured()
        assertFalse(follower.state.value.ready)

        feed.push(TerminalFrame.Output("buffer".toByteArray()))
        feed.push(TerminalFrame.Output("live".toByteArray()))

        assertEquals(listOf("append buffer", "append live"), recorded.log)
        assertTrue(follower.state.value.ready)
    }

    @Test
    fun `what the user types goes to the terminal`() {
        val feed = measured()

        recorded.input.typed("ls\r".toByteArray())
        recorded.input.typed(byteArrayOf(3))

        assertEquals(listOf("type ls\r", "type \u0003"), feed.sent)
    }

    @Test
    fun `sends the view's size 150 ms after it stops changing`() = runTest(dispatcher) {
        val feed = measured(80, 24)

        recorded.input.viewMeasured(90, 30)
        advanceTimeBy(100)
        recorded.input.viewMeasured(100, 40)
        advanceTimeBy(149)
        runCurrent()
        assertEquals(emptyList<String>(), feed.sent)

        advanceTimeBy(1)
        runCurrent()
        assertEquals(listOf("resize 100x40"), feed.sent)
    }

    @Test
    fun `subscribed again after a reconnection, it wipes the screen before the engine's buffer`() {
        val feed = measured()
        feed.push(TerminalFrame.Output("old".toByteArray()))

        feed.push(TerminalFrame.Resubscribed)
        feed.push(TerminalFrame.Output("buffer".toByteArray()))
        feed.push(TerminalFrame.Output("new".toByteArray()))

        assertEquals(listOf("append old", "clear", "append buffer", "append new"), recorded.log)
        assertTrue(follower.state.value.ready)
    }

    @Test
    fun `the emulator's answers to a replayed buffer are not sent, live ones only while it drives`() {
        val feed = measured()
        recorded.answer = "\u001b[1;1R".toByteArray()

        feed.push(TerminalFrame.Output("buffer".toByteArray()))
        feed.push(TerminalFrame.Driver("other", 120, 40, isMe = false, openOn = IPAD))
        feed.push(TerminalFrame.Output("live".toByteArray()))
        assertEquals("nothing while another device drives", emptyList<String>(), feed.sent.filter { it.startsWith("type") })

        feed.push(TerminalFrame.Driver("me", 80, 24, isMe = true, openOn = TerminalOpenOn.Here))
        feed.push(TerminalFrame.Output("live".toByteArray()))
        feed.push(TerminalFrame.Resubscribed)
        feed.push(TerminalFrame.Output("buffer".toByteArray()))

        assertEquals(listOf("type \u001b[1;1R"), feed.sent.filter { it.startsWith("type") })
    }

    @Test
    fun `open on no device, it takes nothing and shows the terminal, and follows its view when it drives`() {
        val feed = measured(80, 24)

        // Another device let it go, or nobody opened it since the engine started: taking it in answer made the size
        // bounce between devices, so only the user takes it.
        feed.push(TerminalFrame.Driver(null, 80, 24, isMe = false, openOn = TerminalOpenOn.Nowhere))
        feed.push(TerminalFrame.Driver(null, 80, 24, isMe = false, openOn = TerminalOpenOn.Nowhere))
        assertEquals(emptyList<String>(), feed.sent)
        assertEquals(null, follower.state.value.openElsewhere)

        // Driving without having it open (the engine's implicit driver) follows the view all the same.
        feed.push(TerminalFrame.Driver("me", 80, 24, isMe = true, openOn = TerminalOpenOn.Nowhere))
        assertEquals("follow", recorded.log.last())
        assertEquals("the same size: no resize", emptyList<String>(), feed.sent)
    }

    @Test
    fun `driving at an old size, it sends the view's`() {
        val feed = measured(80, 24)
        recorded.input.viewMeasured(100, 30)

        feed.push(TerminalFrame.Driver("me", 80, 24, isMe = true, openOn = TerminalOpenOn.Here))

        assertEquals(listOf("resize 100x30"), feed.sent)
    }

    @Test
    fun `open on another device, it says where and only «Abrir aquí» takes it`() = runTest(dispatcher) {
        val feed = measured(80, 24)

        feed.push(TerminalFrame.Driver("ipad", 132, 43, isMe = false, openOn = IPAD))
        assertEquals("pin 132x43", recorded.log.last())
        assertEquals(OpenElsewhere(IPAD.device), follower.state.value.openElsewhere)

        // Its own relayout (the keyboard) is only a resize, which the feed keeps while the iPad has it; a key
        // goes nowhere.
        recorded.input.viewMeasured(80, 14)
        advanceTimeBy(TerminalFollower.RESIZE_DELAY_MS + 1)
        recorded.input.typed("x".toByteArray())
        assertEquals(listOf("resize 80x14"), feed.sent)

        assertEquals("opening it took nothing", false, feed.took)
        follower.take()
        assertEquals("«Abrir aquí» takes it at the view's size", listOf("resize 80x14", "drive 80x14"), feed.sent)
        feed.push(TerminalFrame.Driver("me", 80, 14, isMe = true, openOn = TerminalOpenOn.Here))
        assertEquals("follow", recorded.log.last())
        assertEquals(null, follower.state.value.openElsewhere)

        // The iPad opens it again: the notice comes back, and nothing is taken in answer.
        feed.push(TerminalFrame.Driver("ipad", 132, 43, isMe = false, openOn = IPAD))
        assertEquals(OpenElsewhere(IPAD.device), follower.state.value.openElsewhere)
        assertEquals(2, feed.sent.size)
    }

    @Test
    fun `an engine that does not say which device has it is open on another device, without a name`() {
        val feed = measured(80, 24)
        feed.push(TerminalFrame.Driver("mac", 132, 43, isMe = false, openOn = TerminalOpenOn.Elsewhere(null)))
        assertEquals(OpenElsewhere(null), follower.state.value.openElsewhere)
        assertEquals(emptyList<String>(), feed.sent)
    }

    @Test
    fun `terminal closed stops following it and tells its owner`() {
        val feed = measured()
        feed.push(TerminalFrame.Output("buffer".toByteArray()))

        feed.push(TerminalFrame.Closed(TerminalClosedReason.Exited))

        assertEquals(listOf(TerminalClosedReason.Exited), closedWith)
        assertTrue(feed.closed)
        assertFalse(follower.following)
        recorded.input.typed("x".toByteArray())
        assertEquals("nothing typed after the end", listOf("close"), feed.sent)
    }

    @Test
    fun `a terminal the engine would not open says so`() {
        val feed = measured()

        feed.push(TerminalFrame.Failed(CallException.Remote("terminal.subscribe", RpcError(RpcErrorCode.NotFound, "no terminal"))))

        assertTrue(follower.state.value.failed)
        assertTrue(feed.closed)
    }

    @Test
    fun `a take before it opens takes it with its first subscription, once`() {
        follower.take()
        assertTrue("the take's subscription", measured().took)
        follower.close()
        follower.open()
        assertFalse("opened again, it takes nothing", feeds.last().took)
    }

    @Test
    fun `a terminal that did not open opens again when the engine comes back, taking nothing`() {
        follower.take()
        val feed = measured()
        feed.push(TerminalFrame.Failed(CallException.Timeout("terminal.subscribe", 10_000)))
        assertTrue(follower.state.value.failed)

        client.value = TestFixtures.processesClient(status = EngineStatus.Reconnecting)
        client.value = TestFixtures.processesClient()

        assertEquals(2, feeds.size)
        assertFalse("the take died with its connection", feeds.last().took)
        assertEquals("a fresh screen", "clear", recorded.log.last())
        assertFalse(follower.state.value.failed)
    }

    @Test
    fun `an engine not paired has no terminal`() {
        paired = false

        recorded.input.viewMeasured(80, 24)

        assertTrue(follower.state.value.failed)
        assertFalse(follower.following)
    }

    @Test
    fun `closing it unsubscribes the terminal`() {
        val feed = measured()

        follower.close()

        assertEquals(listOf("close"), feed.sent)
        assertFalse(follower.following)
    }

    @Test
    fun `a localhost link goes as it is to the engine's own preview, for a process's terminal`() {
        assertEquals(LinkDestination.Preview(WebPages.enginePage("e1"), "http://localhost:4200/x"), follower.link("http://localhost:4200/x"))
        assertEquals(LinkDestination.Preview(WebPages.enginePage("e1"), "http://127.0.0.1:4200/x"), follower.link("http://127.0.0.1:4200/x"))
    }

    @Test
    fun `a localhost link of an agent's terminal goes to its session's preview`() {
        val ref = SessionRef("e1", "6f9619ff-8b86-d011-b42d-00c04fc964ff")
        val agent = TerminalFollower(scope, client, "e1", { input -> RecordingScreen(input) }, session = ref, subscribe = { _, _, _ -> null })
        assertEquals(LinkDestination.Preview(ref, "http://127.0.0.1:5173/"), agent.link("http://127.0.0.1:5173/"))
    }

    @Test
    fun `any other link goes to the system browser as it is`() {
        assertEquals(LinkDestination.Browser("https://koecode.ai/docs"), follower.link("https://koecode.ai/docs"))
        assertEquals(LinkDestination.Browser("http://192.168.1.20:4200/"), follower.link("http://192.168.1.20:4200/"))
    }

    private companion object {
        val IPAD = TerminalOpenOn.Elsewhere(TerminalDevice("iPad de Ana", ClientKind.Ipad, isTablet = true))
    }
}
