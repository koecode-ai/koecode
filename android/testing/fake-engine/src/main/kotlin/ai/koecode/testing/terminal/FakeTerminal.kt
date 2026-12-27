// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.terminal

import ai.koecode.koewire.ClientInfo
import ai.koecode.koewire.ClientKind
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Message
import ai.koecode.koewire.TerminalClosed
import ai.koecode.koewire.TerminalClosedReason
import ai.koecode.koewire.TerminalDriver
import ai.koecode.koewire.TerminalOut
import ai.koecode.koewire.TerminalSubscribeResult
import java.io.ByteArrayOutputStream

/**
 * Who watches a [FakeTerminal]: a client connection of the fake engine (told in KoeWire frames), or another
 * device of the engine that has no wire ([OtherDevice]).
 */
interface TerminalViewer {
    /** The id the host gives it (`driver_client_id`); null for a client the host does not name. */
    val clientId: String?

    /** False once its connection is gone: it is then forgotten. */
    val isOpen: Boolean

    /** The device it is (`open_on` where it opens a terminal); null when it does not say. */
    val terminalDevice: ClientInfo? get() = null

    /** Its device's identity for terminals (`welcome.terminal_device`, `open_on_device`); null: it has none. */
    val terminalDeviceId: String? get() = null

    /** Sends it a stream frame: `terminal.out`, `terminal.driver`, `terminal.closed`. */
    fun stream(message: Message)
}

/**
 * Another device of the engine watching a terminal (an iPad, the desktop app): a viewer with no wire, always
 * open, that only counts as a subscriber, a driver and where the terminal is open. The tests play «open on
 * another device» with it.
 */
class OtherDevice(
    override val clientId: String = OTHER_DEVICE_CLIENT_ID,
    override val terminalDevice: ClientInfo? = OTHER_DEVICE,
    override val terminalDeviceId: String? = OTHER_DEVICE_ID,
) : TerminalViewer {
    override val isOpen: Boolean get() = true

    override fun stream(message: Message) = Unit

    companion object {
        /** The `driver_client_id` of [OtherDevice] unless told otherwise. */
        const val OTHER_DEVICE_CLIENT_ID = "other-device"

        /** The identity for terminals of [OtherDevice] unless told otherwise. */
        const val OTHER_DEVICE_ID = "other-device-id"

        /** The device [OtherDevice] is unless told otherwise. */
        val OTHER_DEVICE = ClientInfo(kind = ClientKind.Ipad, isTablet = true, deviceName = "iPad de Ana", appVersion = "1.0")
    }
}

/**
 * A fake PTY as its subscribers see it, shared by every fake terminal of the fake engine (a project
 * process's, `slot: process`; a session agent's, `slot: agent`): what it wrote ([screen], the last
 * [BUFFER_BYTES]), its size, who drives it and what was typed into it ([typed]).
 *
 * The semantics are the schema's (protocol/schema/koewire/rpc/terminal.*.json, messages/terminal.*.json):
 * - a subscriber gets the screen so far (`buffer`) in the answer, then what was written meanwhile, then
 *   `terminal.driver`, and only then the live output;
 * - it drives when it asks, when it already did, or when nobody drives and it is open on no device (and its view
 *   has a size);
 * - it is open on one device or on none (`open_on`, `open_on_device`): the one that subscribed with `drive`, drove or
 *   typed last, until another takes it or that device lets it go ([release]); unsubscribing there or a connection
 *   that goes leaves it open on its device, away, and that device's view drives it again when it subscribes with
 *   `resume`; [onOpenDevice] hears each change of device (a session's `agent_terminal_open_on`);
 * - typing echoes what was typed (Enter as a new line, Ctrl+C as `^C`) and opens it on the typist;
 * - once [end]ed, its subscribers get `terminal.closed {exited}` and leave; a late subscriber gets the
 *   last screen and `terminal.closed` at once.
 *
 * Not thread safe: its owner guards it with its own lock, the one under which its frames are sent.
 */
class FakeTerminal(
    val sessionId: String,
    val slot: String,
    initial: ByteArray = ByteArray(0),
    cols: Int = DEFAULT_COLS,
    rows: Int = DEFAULT_ROWS,
    /** The device it is open on from the start (a session's `agent_terminal_open_on`), away; null: none. */
    openOnDevice: String? = null,
    /**
     * Each change of the device it is open on, from one identity to another (null: none; to none is a release by the
     * first). Called under its owner's lock.
     */
    private val onOpenDevice: (from: String?, to: String?) -> Unit = { _, _ -> },
) {
    /** A subscriber: its view's size, and whether it already got the answer (only then its output flows). */
    private class Viewer(var cols: Int?, var rows: Int?, var ready: Boolean = false)

    var cols: Int = cols
        private set
    var rows: Int = rows
        private set

    private var buffer = initial.takeLast(BUFFER_BYTES)
    private var written = 0L
    private val viewers = LinkedHashMap<TerminalViewer, Viewer>()
    private var driver: TerminalViewer? = null

    /** Where it is open: the viewer, or only its device while it is away. */
    private var open: TerminalViewer? = null
    private var away: ClientInfo? = null
    private var awayId: String? = openOnDevice
    private val input = ByteArrayOutputStream()

    /** Whether it ended ([end]): no more typing, and its subscribers left. */
    var ended: Boolean = false
        private set

    /** What a new subscriber gets as `buffer`. */
    fun screen(): ByteArray = buffer

    /** Everything typed into it (`terminal.in`), in order, as the host got it. */
    fun typed(): ByteArray = input.toByteArray()

    /** The `driver_client_id` now, if someone drives. */
    val driverClientId: String?
        get() {
            live()
            return driver?.clientId
        }

    /** The `open_on_client_id` now, if it is open on a connected viewer. */
    val openOnClientId: String?
        get() {
            live()
            return open?.clientId
        }

    /** The ids of its subscribers now ([TerminalViewer.clientId]; null ones left out). */
    fun subscribers(): List<String> = live().mapNotNull { it.first.clientId }

    /** Whether [viewer] is subscribed. */
    fun watches(viewer: TerminalViewer): Boolean = viewer in viewers

    /** Its subscribers now, oldest first. */
    fun viewers(): List<TerminalViewer> = live().map { it.first }

    fun write(bytes: ByteArray) {
        if (bytes.isEmpty()) return
        buffer = (buffer + bytes).takeLast(BUFFER_BYTES)
        written += bytes.size
        for ((viewer, state) in live()) if (state.ready) viewer.stream(TerminalOut(sessionId = sessionId, slot = slot, data = bytes))
    }

    /**
     * Subscribes [viewer] (again: its old subscription ends quietly). It drives when it asks or nobody
     * does. Returns the answer and what follows it once it is on the wire: what was written meanwhile,
     * `terminal.driver`, and `terminal.closed` when the terminal already ended.
     */
    fun subscribe(viewer: TerminalViewer, cols: Int?, rows: Int?, drive: Boolean, resume: Boolean = false): Pair<TerminalSubscribeResult, () -> Unit> {
        val state = Viewer(cols, rows)
        viewers[viewer] = state
        val sized = cols != null && rows != null
        live()
        val before = openDeviceId()
        val returns = resume && viewer.terminalDeviceId != null && before == viewer.terminalDeviceId
        val free = (driver == null || driver !in viewers) && before == null
        val drives = !ended && sized && (drive || returns || free || driver == viewer)
        if (drives) {
            driver = viewer
            this.cols = cols!!
            this.rows = rows!!
        }
        if ((drive || returns) && !ended) {
            open = viewer
            away = null
            awayId = null
        }
        tellOpenDevice(before)
        val screen = buffer
        val at = written
        val result = TerminalSubscribeResult(
            buffer = screen,
            cols = this.cols.toLong(),
            rows = this.rows.toLong(),
            driverClientId = driver?.clientId,
            openOn = openDevice(),
            openOnClientId = open?.clientId,
            openOnDevice = openDeviceId(),
        )
        return result to then@{
            if (viewers[viewer] !== state) return@then
            val missed = (written - at).toInt().coerceAtMost(buffer.size)
            if (missed > 0) viewer.stream(TerminalOut(sessionId = sessionId, slot = slot, data = buffer.takeLast(missed)))
            state.ready = true
            if (drives) tellDriver() else viewer.stream(driverFrame())
            if (ended) {
                viewer.stream(closedFrame())
                viewers.remove(viewer)
            }
        }
    }

    /** [subscribe] for a viewer with no wire ([OtherDevice]): it is ready at once. */
    fun subscribeNow(viewer: TerminalViewer, cols: Int?, rows: Int?, drive: Boolean): TerminalSubscribeResult {
        val (result, then) = subscribe(viewer, cols, rows, drive)
        then()
        return result
    }

    fun unsubscribe(viewer: TerminalViewer) {
        viewers.remove(viewer) ?: return
        val wasOpen = open == viewer
        if (wasOpen) {
            open = null
            away = viewer.terminalDevice
            awayId = viewer.terminalDeviceId
        }
        if (driver == viewer) driver = null
        if (wasOpen || driver == null) tellDriver()
    }

    /** The view of [viewer] changed size: applied when it drives, else remembered for when it does. */
    fun resize(viewer: TerminalViewer, cols: Int, rows: Int) {
        val state = viewers[viewer] ?: return
        state.cols = cols
        state.rows = rows
        if (driver == viewer && (cols != this.cols || rows != this.rows)) {
            this.cols = cols
            this.rows = rows
            tellDriver()
        }
    }

    /** [viewer] drives at this size; false when it is not subscribed. */
    fun drive(viewer: TerminalViewer, cols: Int, rows: Int): Boolean {
        val state = viewers[viewer] ?: return false
        state.cols = cols
        state.rows = rows
        takeDriving(viewer, cols, rows)
        return true
    }

    /** Keystrokes: kept in [typed]; the PTY echoes them (Enter as a new line, Ctrl+C as `^C`) and it opens on the typist. */
    fun type(viewer: TerminalViewer, data: ByteArray) {
        if (ended || data.isEmpty()) return
        input.write(data)
        viewers[viewer]?.let { state -> takeDriving(viewer, state.cols ?: cols, state.rows ?: rows) }
        val echo = data.decodeToString().replace("\r", "\r\n").replace("\u0003", "^C")
        write(echo.toByteArray())
    }

    /**
     * The user of [viewer]'s device chose the chat (`terminal.release`): open on that device, it is open on none now;
     * open on another, it stays. Nothing is resized.
     */
    fun release(viewer: TerminalViewer) {
        live()
        val before = openDeviceId()
        if (before == null || before != viewer.terminalDeviceId) return
        open = null
        away = null
        awayId = null
        tellOpenDevice(before)
        tellDriver()
    }

    /**
     * It opens on device [deviceId] ([info] its name) with no gesture on a terminal, from whichever device had it: a
     * device showing the session in the terminal (`session.open_view`). Who drives the size stays until that device's
     * view subscribes.
     */
    fun openAway(deviceId: String, info: ClientInfo?) {
        live()
        if (openDeviceId() == deviceId) return
        open = null
        awayId = deviceId
        away = info
        tellDriver()
    }

    /** Its process ended: the subscribers get `terminal.closed {exited}` and leave. */
    fun end() {
        if (ended) return
        ended = true
        for ((viewer, state) in live()) if (state.ready) viewer.stream(closedFrame())
        viewers.entries.removeAll { it.value.ready }
        driver = null
        open = null
        away = null
        awayId = null
    }

    /** What the host shows of it to the tests (the control's `terminal`). */
    fun snapshot(): Snapshot = Snapshot(sessionId, slot, subscribers(), driverClientId, cols, rows, typed(), screen(), ended, openOnClientId)

    /** A [FakeTerminal] as it is at one moment. */
    class Snapshot(
        val sessionId: String,
        val slot: String,
        val subscribers: List<String>,
        val driverClientId: String?,
        val cols: Int,
        val rows: Int,
        val typed: ByteArray,
        val screen: ByteArray,
        val ended: Boolean,
        val openOnClientId: String? = null,
    ) {
        /** As the control answers it: `{session_id, slot, subscribers, driver_client_id?, open_on_client_id?, cols, rows, typed, screen, ended}` (text in UTF-8). */
        fun toValue(): KoeValue = KoeValue.Obj(
            buildMap {
                put("session_id", KoeValue.Str(sessionId))
                put("slot", KoeValue.Str(slot))
                put("subscribers", KoeValue.Arr(subscribers.map { KoeValue.Str(it) }))
                driverClientId?.let { put("driver_client_id", KoeValue.Str(it)) }
                openOnClientId?.let { put("open_on_client_id", KoeValue.Str(it)) }
                put("cols", KoeValue.Int(cols.toLong()))
                put("rows", KoeValue.Int(rows.toLong()))
                put("typed", KoeValue.Str(typed.decodeToString()))
                put("screen", KoeValue.Str(screen.decodeToString()))
                put("ended", KoeValue.Bool(ended))
            },
        )
    }

    private fun takeDriving(viewer: TerminalViewer, cols: Int, rows: Int) {
        if (driver == viewer && open == viewer && cols == this.cols && rows == this.rows) return
        val before = openDeviceId()
        driver = viewer
        open = viewer
        away = null
        awayId = null
        tellOpenDevice(before)
        this.cols = cols
        this.rows = rows
        tellDriver()
    }

    private fun tellDriver() {
        val frame = driverFrame()
        for ((viewer, state) in live()) if (state.ready) viewer.stream(frame)
    }

    private fun driverFrame() = TerminalDriver(
        sessionId = sessionId, slot = slot, driverClientId = driver?.clientId, openOn = openDevice(), openOnClientId = open?.clientId,
        openOnDevice = openDeviceId(), cols = cols.toLong(), rows = rows.toLong(),
    )

    private fun openDevice(): ClientInfo? = open?.terminalDevice ?: away

    /** The identity of the device it is open on (`open_on_device`), connected or away. */
    fun openDeviceId(): String? = open?.terminalDeviceId ?: awayId

    private fun tellOpenDevice(before: String?) {
        val now = openDeviceId()
        if (now != before) onOpenDevice(before, now)
    }

    private fun closedFrame() = TerminalClosed(sessionId = sessionId, slot = slot, reason = TerminalClosedReason.Exited)

    /** The subscribers whose connection is still open; the others are forgotten. */
    private fun live(): List<Pair<TerminalViewer, Viewer>> {
        viewers.keys.removeAll { !it.isOpen }
        if (driver?.isOpen == false) driver = null
        open?.takeIf { !it.isOpen }?.let {
            away = it.terminalDevice
            awayId = it.terminalDeviceId
            open = null
        }
        return viewers.map { it.key to it.value }
    }

    companion object {
        /** A new terminal's size until someone drives it. */
        const val DEFAULT_COLS = 80
        const val DEFAULT_ROWS = 24

        /** What a terminal keeps for a new subscriber. */
        const val BUFFER_BYTES = 64 * 1024

        private fun ByteArray.takeLast(n: Int): ByteArray = if (size <= n) this else copyOfRange(size - n, size)
    }
}
