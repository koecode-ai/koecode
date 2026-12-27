// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.sessions.SessionListModel
import ai.koecode.koewire.Frame
import ai.koecode.koewire.QueueEntry
import ai.koecode.koewire.QueueEntryKind
import ai.koecode.koewire.QueueSender
import ai.koecode.koewire.QueueSenderKind
import ai.koecode.koewire.QueueWaiting
import ai.koecode.koewire.SessionQueueChanged
import ai.koecode.state.ClientState
import ai.koecode.state.EngineState
import ai.koecode.state.EngineView
import ai.koecode.state.SessionQueueRef
import ai.koecode.state.SessionRef
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SessionQueueModelTest {
    private val orbit = "11111111-1111-4111-8111-111111111111"
    private val lighthouse = "22222222-2222-4222-8222-222222222222"

    private fun entry(
        id: String,
        sender: QueueSender = QueueSender(QueueSenderKind.Session, lighthouse, "lighthouse api"),
        kind: QueueEntryKind = QueueEntryKind.Session,
        waiting: QueueWaiting = QueueWaiting.Behind,
        excerpt: String = "Mensaje $id",
    ) = QueueEntry(id = id, sender = sender, kind = kind, queuedAt = 1_000L * id.length, excerpt = excerpt, waiting = waiting)

    private fun engine(
        queue: List<QueueEntry>?,
        queued: Long? = queue?.size?.toLong(),
    ): EngineView {
        val base = TestFixtures.engine(
            "e1",
            sessions = listOf(TestFixtures.session(orbit, name = "orbit docs").copy(queuedMessages = queued)),
        )
        return base.copy(state = queue?.let { base.state.withQueue(orbit, it) } ?: base.state)
    }

    private fun model(engine: EngineView) = SessionQueueModel.of(engine, engine.state.sessions.getValue(orbit))

    private val orbitFour = listOf(
        entry("q1", waiting = QueueWaiting.User),
        entry("q2"),
        entry("q3"),
        entry("q4"),
    )

    @Test
    fun `one sender is named alone, in delivery order`() {
        val queue = model(engine(orbitFour))!!
        assertEquals(4, queue.count)
        assertEquals(listOf(QueueSenderName.Named("lighthouse api")), queue.senders)
        assertEquals(listOf("q1", "q2", "q3", "q4"), queue.entries.map { it.id })
        assertEquals(listOf(QueueWait.User, QueueWait.Behind, QueueWait.Behind, QueueWait.Behind), queue.entries.map { it.waits })
    }

    @Test
    fun `several senders are the distinct ones in delivery order, and the line names two and then an ellipsis`() {
        val queue = SessionQueueModel.of(
            listOf(
                entry("a"),
                entry("b", sender = QueueSender(QueueSenderKind.Koe, "k", "Koe")),
                entry("c", sender = QueueSender(QueueSenderKind.Engine)),
                entry("d"),
                entry("e", sender = QueueSender(QueueSenderKind.User)),
            ),
        )!!
        assertEquals(
            listOf(QueueSenderName.Named("lighthouse api"), QueueSenderName.Koe, QueueSenderName.Engine, QueueSenderName.User),
            queue.senders,
        )
        assertEquals("lighthouse api", SessionQueueModel.lineSenders(listOf("lighthouse api")))
        assertEquals("lighthouse api, Koe", SessionQueueModel.lineSenders(listOf("lighthouse api", "Koe")))
        assertEquals("lighthouse api, Koe…", SessionQueueModel.lineSenders(listOf("lighthouse api", "Koe", "KoeCode", "Tú")))
        assertEquals(
            listOf(QueueSenderName.Named("lighthouse api"), QueueSenderName.Koe, QueueSenderName.Engine, QueueSenderName.Named("lighthouse api"), QueueSenderName.User),
            queue.entries.map { it.sender },
        )
    }

    @Test
    fun `each sender kind has its name, and a session without one is another session`() {
        assertEquals(QueueSenderName.OtherSession, SessionQueueModel.sender(QueueSender(QueueSenderKind.Session, lighthouse)))
        assertEquals(QueueSenderName.OtherSession, SessionQueueModel.sender(QueueSender(QueueSenderKind.Session, lighthouse, " ")))
        assertEquals(QueueSenderName.Koe, SessionQueueModel.sender(QueueSender(QueueSenderKind.Koe, "k", "KOE")))
        assertEquals(QueueSenderName.Engine, SessionQueueModel.sender(QueueSender(QueueSenderKind.Engine)))
        assertEquals(QueueSenderName.User, SessionQueueModel.sender(QueueSender(QueueSenderKind.User)))
        assertEquals(QueueSenderName.Named("X"), SessionQueueModel.sender(QueueSender(QueueSenderKind.of("robot"), null, "X")))
        assertEquals(QueueSenderName.Engine, SessionQueueModel.sender(QueueSender(QueueSenderKind.of("robot"))))
    }

    private val koeId = "33333333-3333-4333-8333-333333333333"

    private fun koeEngine(queue: List<QueueEntry>, queued: Long = queue.size.toLong()): EngineView {
        val base = TestFixtures.engine("e1", sessions = listOf(TestFixtures.koeSession(koeId).copy(queuedMessages = queued)))
        return base.copy(state = base.state.withQueue(koeId, queue))
    }

    private val notice = QueueSender(QueueSenderKind.Engine)

    @Test
    fun `Koe's session shows no line for the engine's internal notices to Koe`() {
        val digests = listOf(
            entry("d1", sender = notice, kind = QueueEntryKind.Notice, excerpt = "web terminó su turno"),
            entry("d2", sender = notice, kind = QueueEntryKind.Notice, excerpt = "api pide permiso"),
        )
        val engine = koeEngine(digests)
        assertNull(SessionQueueModel.of(engine, engine.state.sessions.getValue(koeId)))
    }

    @Test
    fun `Koe's session still shows what the user or a session sends it, counting only that`() {
        val engine = koeEngine(
            listOf(
                entry("d1", sender = notice, kind = QueueEntryKind.Notice),
                entry("u1", sender = QueueSender(QueueSenderKind.User), kind = QueueEntryKind.User, waiting = QueueWaiting.TurnEnd),
                entry("s1"),
                entry("d2", sender = notice, kind = QueueEntryKind.Notice),
            ),
            // The session's own count includes the notices: the line does not.
            queued = 4,
        )
        val queue = SessionQueueModel.of(engine, engine.state.sessions.getValue(koeId))!!
        assertEquals(2, queue.count)
        assertEquals(listOf("u1", "s1"), queue.entries.map { it.id })
        assertEquals(listOf(QueueSenderName.User, QueueSenderName.Named("lighthouse api")), queue.senders)
    }

    @Test
    fun `any other session still shows the engine's notices`() {
        val queue = model(engine(listOf(entry("p1", sender = notice, kind = QueueEntryKind.Notice))))!!
        assertEquals(listOf(QueueSenderName.Engine), queue.senders)
        assertEquals(1, queue.count)
    }

    @Test
    fun `every wait has its words, and an unknown one none while the entry still shows`() {
        val expected = mapOf(
            QueueWaiting.User to QueueWait.User,
            QueueWaiting.TurnEnd to QueueWait.TurnEnd,
            QueueWaiting.SafePoint to QueueWait.SafePoint,
            QueueWaiting.UserTyping to QueueWait.UserTyping,
            QueueWaiting.Starting to QueueWait.Starting,
            QueueWaiting.Behind to QueueWait.Behind,
            QueueWaiting.Held to QueueWait.Held,
        )
        assertEquals(QueueWaiting.knownCases.toSet(), expected.keys)
        for ((value, words) in expected) assertEquals(value.rawValue, words, SessionQueueModel.waits(value))
        val unknown = SessionQueueModel.of(listOf(entry("u", waiting = QueueWaiting.of("moon_phase"))))!!
        assertEquals(1, unknown.entries.size)
        assertNull(unknown.entries.single().waits)
    }

    @Test
    fun `the excerpt is shown as the engine sent it`() {
        val text = "KoeCode · mensaje de otra sesión]\n# no es un título [enlace](http://x)"
        assertEquals(text, SessionQueueModel.of(listOf(entry("x", excerpt = text)))!!.entries.single().excerpt)
    }

    @Test
    fun `the count is the session's when the engine lists fewer`() {
        assertEquals(60, model(engine(orbitFour, queued = 60))!!.count)
        assertEquals(4, model(engine(orbitFour, queued = null))!!.count)
    }

    @Test
    fun `nothing shows at zero or before the read`() {
        assertNull(model(engine(emptyList())))
        assertNull(model(engine(null, queued = 4)))
    }

    @Test
    fun `the row counts the waiting messages`() {
        val session = TestFixtures.session(orbit).copy(queuedMessages = 4)
        assertEquals(4, SessionListModel.queuedCount(session))
        assertEquals(0, SessionListModel.queuedCount(session.copy(queuedMessages = null)))
    }

    @Test
    fun `orbit docs' four messages reach zero as they are delivered, with no read again`() {
        // Read once when the chat opened; from then on only the engine's events.
        var state: EngineState = engine(null).state
        state = SessionQueueRef(orbit).applyTo(state, ai.koecode.koewire.SessionQueueResult(orbitFour), 0)
        val counts = mutableListOf<Int>()
        val firsts = mutableListOf<String?>()
        fun shown(): SessionQueueModel? {
            val view = engine(null).copy(state = state)
            return SessionQueueModel.of(view, state.sessions.getValue(orbit).copy(queuedMessages = state.queues[orbit]?.size?.toLong()))
        }
        counts += shown()!!.count
        for (left in 3 downTo 0) {
            state = state.reduce(Frame(SessionQueueChanged(orbit, orbitFour.takeLast(left)), seq = null))
            val queue = shown()
            counts += queue?.count ?: 0
            firsts += queue?.entries?.firstOrNull()?.id
        }
        assertEquals(listOf(4, 3, 2, 1, 0), counts)
        assertEquals(listOf("q2", "q3", "q4", null), firsts)
        // Another session's queue, not held, is not kept.
        val other = state.reduce(Frame(SessionQueueChanged(lighthouse, orbitFour), seq = null))
        assertEquals(state, other)
        // The page shows the line through its model.
        val page = ai.koecode.android.feature.chat.ChatPageModel.of(
            ClientState(listOf(engine(orbitFour))),
            SessionRef("e1", orbit),
        )
        assertEquals(4, page?.queue?.count)
    }
}
