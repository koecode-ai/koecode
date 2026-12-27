// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.ClientInfo
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.Frame
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.TerminalClosed
import ai.koecode.koewire.TerminalClosedReason
import ai.koecode.koewire.TerminalDriver
import ai.koecode.koewire.TerminalIn
import ai.koecode.koewire.TerminalOut as Out
import ai.koecode.state.terminals.TerminalDevice
import ai.koecode.state.terminals.TerminalFeed
import ai.koecode.state.terminals.TerminalFrame
import ai.koecode.state.terminals.TerminalKey
import ai.koecode.state.terminals.TerminalOpenOn
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertTrue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/**
 * The terminals a screen follows, in `core:state`. Their output in order and none
 * dropped, the engine's buffer before what follows it, subscribed again on each new connection and when the
 * screen falls too far behind, and closed.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class TerminalsStateTest {
    private val process = "7d2c0b4e-3f1a-4c5d-8e9f-0a1b2c3d4e5f"
    private val slot = TerminalKey.PROCESS

    /** This device as the engines of these tests name it for terminals (`welcome.terminal_device`). */
    private val device = "device-pixel"

    private fun StoreRig.subscribes() = host.calls(RpcMethods.TerminalSubscribe.name).map { it.params(RpcMethods.TerminalSubscribe) }

    private fun TestScope.rig(maxBytes: Long? = null, connect: Boolean = true): StoreRig =
        storeRig(FakeHost("engine-1").apply { terminalBuffers = mapOf(process to "buffer".toByteArray()) }, connect, maxBytes)

    private fun out(text: String, id: String = process) = Frame(Out(id, slot, text.toByteArray()))

    private fun TestScope.collect(feed: TerminalFeed): MutableList<TerminalFrame> {
        val frames = mutableListOf<TerminalFrame>()
        backgroundScope.launch { feed.frames.toList(frames) }
        runCurrent()
        return frames
    }

    private fun output(text: String): TerminalFrame = TerminalFrame.Output(text.toByteArray())

    /**
     * The answer to `terminal.subscribe`: this connection drives, at [cols]×[rows], and with no
     * `open_on` in the answer it is open where who drives is: here.
     */
    private fun StoreRig.drivingAt(cols: Int = 80, rows: Int = 24): TerminalFrame = TerminalFrame.Driver(session.host.clientId, cols, rows, isMe = true, openOn = TerminalOpenOn.Here)

    /** The answer to `terminal.subscribe` of a terminal nobody took: nobody drives, open on no device. */
    private fun drivingNobody(cols: Int = 80, rows: Int = 24): TerminalFrame = TerminalFrame.Driver(null, cols, rows, isMe = false, openOn = TerminalOpenOn.Nowhere)

    @Test
    fun `thousands of frames arrive in order, none dropped, after the buffer`() = runTest {
        val r = rig()
        val feed = r.store.openTerminal(process, slot, 100, 30, take = true)
        runCurrent()
        val subscribe = r.subscribes().single()
        assertEquals(listOf(process, slot), listOf(subscribe.sessionId, subscribe.slot))
        assertEquals(100L to 30L, subscribe.cols to subscribe.rows, "the view's size")
        assertEquals(true, subscribe.drive, "the user's take takes the terminal's size")

        // Nobody reads yet: the screen is slow, and [EngineStore.events] keeps only its last 256.
        repeat(5_000) { r.session.stream(out("line $it\n")) }
        runCurrent()
        val frames = collect(feed)
        assertEquals(listOf(output("buffer"), r.drivingAt(100, 30)) + List(5_000) { output("line $it\n") }, frames)
    }

    @Test
    fun `the terminal is registered before it subscribes, so output read before the answer follows the buffer`() = runTest {
        val r = rig()
        val gate = CompletableDeferred<Unit>().also { r.host.gates[RpcMethods.TerminalSubscribe.name] = it }
        val feed = r.store.openTerminal(process, slot, 80, 24, take = true)
        val frames = collect(feed)
        assertEquals(1, r.subscribes().size, "in flight")
        // The engine lets the output flow once it answered: the client may hand it out before the call resumes.
        r.session.stream(out("first"))
        r.session.stream(out("second"))
        runCurrent()
        assertTrue(frames.isEmpty(), "held until the buffer is in")
        gate.complete(Unit)
        runCurrent()
        assertEquals(listOf(output("buffer"), r.drivingAt(), output("first"), output("second")), frames)
    }

    @Test
    fun `a terminal opened while not connected subscribes when the session opens, and others are not followed`() = runTest {
        val r = rig(connect = false)
        val feed = r.store.openTerminal(process, slot, 80, 24)
        val frames = collect(feed)
        assertTrue(r.subscribes().isEmpty())
        r.link.connect()
        runCurrent()
        r.session.stream(out("live"))
        r.session.stream(out("another's", id = "11111111-2222-4333-8444-555555555555"))
        runCurrent()
        assertEquals(1, r.subscribes().size, "once: the store does not subscribe it twice on the same session")
        assertEquals(listOf(output("buffer"), drivingNobody(), output("live")), frames, "the engine lets it drive nobody: it was not taken")
    }

    @Test
    fun `a view opened without a take takes nothing, and a take dies with its connection`() = runTest {
        val r = rig(connect = false)
        // Taken while not connected: no intent waits for the next connection.
        collect(r.store.openTerminal(process, slot, 80, 24, take = true))
        r.link.connect()
        runCurrent()
        assertEquals(listOf(false), r.subscribes().map { it.drive }, "a take outlived its connection")

        // A view that appears (a session switch, the app starting on its terminal) is not a take.
        collect(r.store.openTerminal(process, TerminalKey.AGENT, 80, 24))
        runCurrent()
        assertEquals(listOf(false, false), r.subscribes().map { it.drive }, "a view that appeared took it")
        collect(r.store.openTerminal(process, TerminalKey.AGENT, 80, 24, take = true))
        runCurrent()
        assertEquals(listOf(false, false, true), r.subscribes().map { it.drive })
    }

    @Test
    fun `after a reconnection it subscribes again with its last size, preceded by Resubscribed`() = runTest {
        val r = rig()
        val feed = r.store.openTerminal(process, slot, 80, 24, take = true)
        val frames = collect(feed)
        r.session.stream(out("before"))
        runCurrent()
        val old = r.session
        r.link.drop()
        feed.resize(120, 40)
        runCurrent()
        assertTrue(r.host.calls(RpcMethods.TerminalResize.name).isEmpty(), "not driving: only remembered")

        r.host.terminalBuffers = mapOf(process to "replayed".toByteArray())
        r.link.connect()
        runCurrent()
        old.stream(out("stale"))
        r.session.stream(out("after"))
        runCurrent()
        assertEquals(listOf(80L to 24L, 120L to 40L), r.subscribes().map { it.cols to it.rows })
        assertEquals(listOf(true, false), r.subscribes().map { it.drive }, "a reconnection takes nothing: the engine gives the terminal back")
        assertEquals(listOf(null, true), r.subscribes().map { it.resume }, "a screen's subscription says resume: the engine decides")
        assertEquals(
            listOf(output("buffer"), r.drivingAt(), output("before"), TerminalFrame.Resubscribed, output("replayed"), r.drivingAt(120, 40), output("after")),
            frames,
        )
    }

    @Test
    fun `past its byte cap the channel is emptied and the terminal subscribed again, nothing dropped silently`() = runTest {
        val r = rig(maxBytes = 100)
        val feed = r.store.openTerminal(process, slot, 80, 24, take = true)
        runCurrent()
        r.host.terminalBuffers = mapOf(process to "screen".toByteArray())
        // 6 bytes of buffer, then 5 × 20 bytes nobody reads: the fifth pushes it past 100.
        repeat(5) { r.session.stream(out("x".repeat(19) + "$it")) }
        runCurrent()
        val frames = collect(feed)
        assertEquals(2, r.subscribes().size, "subscribed again")
        assertEquals(false, r.subscribes().last().drive, "to catch up: the engine keeps where it is open")
        assertEquals(listOf(TerminalFrame.Resubscribed, output("screen"), r.drivingAt()), frames, "what waited is replaced by the engine's buffer")

        r.session.stream(out("then"))
        runCurrent()
        assertEquals(output("then"), frames.last(), "and it follows on")
    }

    @Test
    fun `output the screen takes does not count against the cap`() = runTest {
        val r = rig(maxBytes = 100)
        val feed = r.store.openTerminal(process, slot, 80, 24)
        val frames = collect(feed)
        repeat(50) {
            r.session.stream(out("y".repeat(19) + "$it"))
            runCurrent()
        }
        assertEquals(1, r.subscribes().size)
        assertEquals(52, frames.size, "the buffer, who drives and the 50")
    }

    @Test
    fun `typing goes as terminal_in on the session, and is dropped while not connected`() = runTest {
        val r = rig()
        val feed = r.store.openTerminal(process, slot, 80, 24)
        runCurrent()
        feed.type("ls\r".toByteArray())
        runCurrent()
        val typed = r.session.sent.map { it.message }.single()
        assertIs<TerminalIn>(typed)
        assertEquals(listOf(process, slot), listOf(typed.sessionId, typed.slot))
        assertContentEquals("ls\r".toByteArray(), typed.data)

        r.link.drop()
        feed.type("lost".toByteArray())
        runCurrent()
        r.link.connect()
        runCurrent()
        assertTrue(r.session.sent.isEmpty(), "a keystroke from before is not resent")
    }

    @Test
    fun `the driver frame says who drives, and only the driver resizes`() = runTest {
        val r = rig()
        val feed = r.store.openTerminal(process, slot, 80, 24, take = true)
        val frames = collect(feed)
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = "someone-else", cols = 100, rows = 50)))
        runCurrent()
        feed.resize(90, 30)
        runCurrent()
        assertTrue(r.host.calls(RpcMethods.TerminalResize.name).isEmpty())

        feed.drive(90, 30)
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = r.session.host.clientId, openOnDevice = r.session.host.terminalDevice, cols = 90, rows = 30)))
        runCurrent()
        feed.resize(91, 31)
        runCurrent()
        assertEquals(listOf(90L to 30L), r.host.calls(RpcMethods.TerminalDrive.name).map { it.params(RpcMethods.TerminalDrive).let { p -> p.cols to p.rows } })
        assertEquals(listOf(91L to 31L), r.host.calls(RpcMethods.TerminalResize.name).map { it.params(RpcMethods.TerminalResize).let { p -> p.cols to p.rows } })
        assertEquals(
            listOf(
                output("buffer"),
                r.drivingAt(),
                TerminalFrame.Driver("someone-else", 100, 50, isMe = false, openOn = TerminalOpenOn.Nowhere),
                TerminalFrame.Driver(r.session.host.clientId, 90, 30, isMe = true, openOn = TerminalOpenOn.Here),
            ),
            frames,
        )
    }

    /** An engine that names this device [device] for terminals. */
    private fun TestScope.openOnRig(): StoreRig =
        storeRig(FakeHost("engine-1").apply { terminalDevice = device }, true, null)

    @Test
    fun `the frame says where the terminal is open by device, apart from who drives`() = runTest {
        val r = openOnRig()
        val feed = r.store.openTerminal(process, slot, 80, 24)
        val frames = collect(feed)
        val me = r.session.host.clientId
        val ipad = ClientInfo(kind = ClientKind.Ipad, isTablet = true, deviceName = "iPad de Ana", appVersion = "1.0")
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = "c-ipad", openOn = ipad, openOnClientId = "c-ipad", openOnDevice = "ipad", cols = 100, rows = 50)))
        // Away: still open on the iPad, with no connection; then this connection drives without having it open.
        r.session.stream(Frame(TerminalDriver(process, slot, openOn = ipad, openOnDevice = "ipad", cols = 100, rows = 50)))
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = me, cols = 100, rows = 50)))
        // Open on this device through another of its connections (its older one, not gone yet): here all the same.
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = "c-older", openOnClientId = "c-older", openOnDevice = device, cols = 100, rows = 50)))
        runCurrent()
        val elsewhere = TerminalOpenOn.Elsewhere(TerminalDevice("iPad de Ana", ClientKind.Ipad, isTablet = true))
        assertEquals(
            listOf(elsewhere, elsewhere, TerminalOpenOn.Nowhere, TerminalOpenOn.Here),
            frames.filterIsInstance<TerminalFrame.Driver>().drop(1).map { it.openOn },
        )
    }

    @Test
    fun `every subscription of a screen says resume and the engine decides`() = runTest {
        val r = storeRig(FakeHost("engine-1"), true, null)
        val feed = r.store.openTerminal(process, slot, 80, 24, take = true)
        collect(feed)
        val me = r.session.host.clientId
        val phone = ClientInfo(kind = ClientKind.Android, deviceName = "Pixel", appVersion = "1.0")
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = me, openOn = phone, openOnClientId = me, cols = 80, rows = 24)))
        runCurrent()
        r.link.drop()
        r.link.connect()
        runCurrent()

        val ipad = ClientInfo(kind = ClientKind.Ipad, isTablet = true, deviceName = "iPad de Ana", appVersion = "1.0")
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = "c-ipad", openOn = ipad, openOnClientId = "c-ipad", cols = 100, rows = 50)))
        runCurrent()
        r.link.drop()
        r.link.connect()
        runCurrent()

        assertEquals(listOf(true, false, false), r.subscribes().map { it.drive })
        assertEquals(listOf(null, true, true), r.subscribes().map { it.resume }, "the engine gives it back while it is this device's")
    }

    @Test
    fun `a screen opened with nothing remembered, as after the app started again, says resume`() = runTest {
        val r = storeRig(FakeHost("engine-1"), true, null)
        collect(r.store.openTerminal(process, TerminalKey.AGENT, 80, 24))
        runCurrent()
        assertEquals(listOf(false to true), r.subscribes().map { it.drive to it.resume })
    }

    @Test
    fun `a screen that comes back on a terminal open here resumes it, taking nothing`() = runTest {
        val r = storeRig(FakeHost("engine-1"), true, null)
        val me = r.session.host.clientId
        val phone = ClientInfo(kind = ClientKind.Android, deviceName = "Pixel", appVersion = "1.0")
        val first = r.store.openTerminal(process, slot, 80, 24, take = true)
        collect(first)
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = me, openOn = phone, openOnClientId = me, cols = 80, rows = 24)))
        runCurrent()
        first.close()
        runCurrent()

        collect(r.store.openTerminal(process, slot, 80, 24))
        runCurrent()
        assertEquals(listOf(true to null, false to true), r.subscribes().map { it.drive to it.resume }, "the screen that came back")
    }

    @Test
    fun `a device the engine names without a name is another device`() = runTest {
        val r = openOnRig()
        val feed = r.store.openTerminal(process, slot, 80, 24)
        val frames = collect(feed)
        val unnamed = ClientInfo(kind = ClientKind.Cli, deviceName = "", appVersion = "1.0")
        r.session.stream(Frame(TerminalDriver(process, slot, driverClientId = "c-cli", openOn = unnamed, openOnClientId = "c-cli", openOnDevice = "c-cli", cols = 100, rows = 50)))
        runCurrent()
        assertEquals(TerminalOpenOn.Elsewhere(null), frames.filterIsInstance<TerminalFrame.Driver>().last().openOn)
    }

    @Test
    fun `closing unsubscribes, ends the frames and is not subscribed again`() = runTest {
        val r = rig()
        val feed = r.store.openTerminal(process, slot, 80, 24, take = true)
        var ended = false
        val frames = mutableListOf<TerminalFrame>()
        backgroundScope.launch {
            feed.frames.toList(frames)
            ended = true
        }
        runCurrent()
        feed.close()
        runCurrent()
        assertTrue(ended, "the frames end")
        assertEquals(listOf(process), r.host.calls(RpcMethods.TerminalUnsubscribe.name).map { it.params(RpcMethods.TerminalUnsubscribe).sessionId })
        r.session.stream(out("late"))
        r.link.drop()
        r.link.connect()
        runCurrent()
        assertEquals(1, r.subscribes().size, "not followed any more")
        assertEquals(listOf(output("buffer"), r.drivingAt()), frames)
    }

    @Test
    fun `the engine closing the terminal ends it, no subscription on the next session, no unsubscribe`() = runTest {
        val r = rig()
        val feed = r.store.openTerminal(process, slot, 80, 24)
        val frames = collect(feed)
        r.session.stream(Frame(TerminalClosed(process, slot, TerminalClosedReason.Exited)))
        runCurrent()
        assertEquals(TerminalFrame.Closed(TerminalClosedReason.Exited), frames.last())
        r.link.drop()
        r.link.connect()
        runCurrent()
        feed.close()
        runCurrent()
        assertEquals(1, r.subscribes().size)
        assertTrue(r.host.calls(RpcMethods.TerminalUnsubscribe.name).isEmpty())
    }

    @Test
    fun `a refused subscription is told to the screen`() = runTest {
        val r = rig()
        r.host.failing[RpcMethods.TerminalSubscribe.name] = RpcErrorCode.NotFound
        val frames = collect(r.store.openTerminal(process, slot, 80, 24))
        assertIs<TerminalFrame.Failed>(frames.single())
    }

    @Test
    fun `a closed feed's late unsubscribe never lands after a new feed of the same terminal subscribed`() = runTest {
        val r = rig()
        val first = r.store.openTerminal(process, slot, 80, 24, take = true)
        runCurrent()
        // The first feed's outbox waits on a drive the engine has not answered yet.
        val drive = CompletableDeferred<Unit>().also { r.host.gates[RpcMethods.TerminalDrive.name] = it }
        first.drive(80, 24)
        runCurrent()
        first.close()
        val frames = collect(r.store.openTerminal(process, slot, 80, 24, take = true))
        drive.complete(Unit)
        runCurrent()
        val subscriptions = r.host.calls.map { it.method }.filter { it == RpcMethods.TerminalSubscribe.name || it == RpcMethods.TerminalUnsubscribe.name }
        assertEquals(RpcMethods.TerminalSubscribe.name, subscriptions.last(), "the new feed is still subscribed")
        r.session.stream(out("live"))
        runCurrent()
        assertEquals(listOf(output("buffer"), r.drivingAt(), output("live")), frames)
    }

    @Test
    fun `keys typed while it subscribes again after an overflow reach the engine`() = runTest {
        val r = rig(maxBytes = 100)
        val feed = r.store.openTerminal(process, slot, 80, 24)
        runCurrent()
        val again = CompletableDeferred<Unit>().also { r.host.gates[RpcMethods.TerminalSubscribe.name] = it }
        repeat(6) { r.session.stream(out("z".repeat(19) + "$it")) }
        runCurrent()
        assertEquals(2, r.subscribes().size, "subscribing again, in flight")
        feed.type(byteArrayOf(3))
        runCurrent()
        assertContentEquals(byteArrayOf(3), (r.session.sent.single().message as TerminalIn).data, "Ctrl-C is not lost")
        again.complete(Unit)
        runCurrent()
    }

    @Test
    fun `a terminal whose subscription after an overflow is refused is still unsubscribed when it closes`() = runTest {
        val r = rig(maxBytes = 100)
        val feed = r.store.openTerminal(process, slot, 80, 24)
        runCurrent()
        r.host.failing[RpcMethods.TerminalSubscribe.name] = RpcErrorCode.Unavailable
        repeat(6) { r.session.stream(out("z".repeat(19) + "$it")) }
        runCurrent()
        val frames = collect(feed)
        assertIs<TerminalFrame.Failed>(frames.last())
        feed.close()
        runCurrent()
        assertEquals(1, r.host.calls(RpcMethods.TerminalUnsubscribe.name).size, "the first subscription is still the engine's")
    }

    @Test
    fun `closing the store ends the feeds open`() = runTest {
        val r = rig()
        val feed = r.store.openTerminal(process, slot, 80, 24)
        var ended = false
        backgroundScope.launch {
            feed.frames.collect {}
            ended = true
        }
        runCurrent()
        r.store.close()
        runCurrent()
        assertTrue(ended)
    }

    @Test
    fun `a second screen on the same terminal takes it over`() = runTest {
        val r = rig()
        val first = r.store.openTerminal(process, slot, 80, 24, take = true)
        var firstEnded = false
        backgroundScope.launch {
            first.frames.collect {}
            firstEnded = true
        }
        val second = r.store.openTerminal(process, slot, 80, 24, take = true)
        val frames = collect(second)
        assertTrue(firstEnded)
        first.close()
        runCurrent()
        assertTrue(r.host.calls(RpcMethods.TerminalUnsubscribe.name).isEmpty(), "the first one's close leaves the second one alone")
        r.session.stream(out("live"))
        runCurrent()
        assertEquals(listOf(output("buffer"), r.drivingAt(), output("live")), frames)
    }

    @Test
    fun `what is typed in a terminal nobody follows still reaches it, in order, unless it is open on another device`() = runTest {
        val r = storeRig(
            FakeHost("engine-1").apply {
                terminalDevice = device
                sessions = listOf(KoeWire.session(KoeWire.S1), KoeWire.session(KoeWire.S2, name = "docs").copy(agentTerminalOpenOn = "device-ipad"))
            },
            true,
            null,
        )
        runCurrent()
        for (text in listOf("look", "\r")) r.store.typeInTerminal(KoeWire.S1, TerminalKey.AGENT, text.toByteArray())
        r.store.typeInTerminal(KoeWire.S2, TerminalKey.AGENT, "x".toByteArray())
        runCurrent()
        val typed = r.session.sent.map { it.message as TerminalIn }
        assertEquals(listOf(KoeWire.S1 to "look", KoeWire.S1 to "\r"), typed.map { it.sessionId to it.data.decodeToString() })
        assertTrue(r.subscribes().isEmpty(), "typing follows nothing")
        assertEquals(listOf(false, true), listOf(KoeWire.S1, KoeWire.S2).map { r.store.isTerminalElsewhere(it, TerminalKey.AGENT) })
    }
}
