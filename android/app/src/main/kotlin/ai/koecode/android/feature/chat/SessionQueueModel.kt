// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.koewire.QueueEntry
import ai.koecode.koewire.QueueEntryKind
import ai.koecode.koewire.QueueSender
import ai.koecode.koewire.QueueSenderKind
import ai.koecode.koewire.QueueWaiting
import ai.koecode.koewire.Session
import ai.koecode.state.EngineView
import ai.koecode.state.isKoe

/** Who a waiting message is from, as the queue line and its sheet name it. */
sealed interface QueueSenderName {
    /** Another session, by the name it had when it sent the entry. */
    data class Named(val name: String) : QueueSenderName

    /** A session the engine does not name (deleted, or a name it did not keep): «Otra sesión». */
    data object OtherSession : QueueSenderName

    data object Koe : QueueSenderName

    /** The engine itself: «KoeCode». */
    data object Engine : QueueSenderName

    /** The user: «Tú». */
    data object User : QueueSenderName
}

/** What a waiting message waits for (`QueueEntry.waiting`), in the user's words; a value this app does not know has none. */
enum class QueueWait { User, TurnEnd, SafePoint, UserTyping, Starting, Behind, Held }

/** One waiting message in the sheet, as the engine gave it: nothing added to its excerpt. */
data class QueueItem(
    val id: String,
    /** Who sent it. */
    val sender: QueueSenderName,
    /** Milliseconds since 1970, shown in the phone's local time. */
    val queuedAt: Long,
    /** Verbatim, as the engine clipped it; the screen only clips it further to its lines. */
    val excerpt: String,
    /** Null for a value this app does not know: the entry shows without a reason. */
    val waits: QueueWait?,
)

/**
 * The messages waiting for a session (`session.queue`), as its chat shows them: the compact line, «4 mensajes
 * esperando: de lighthouse api» (or «de A, B…» with more than two senders, as the Mac and the iPhone), and on a
 * tap its sheet with every entry in delivery order.
 * Null — no line — while nothing waits and while the queue is not read yet.
 */
data class SessionQueueModel(
    /** How many wait: the session's count when the engine lists fewer than it holds (it lists at most 50). */
    val count: Int,
    /** The distinct senders, by delivery order: the line names the first [LINE_SENDERS], then «…». */
    val senders: List<QueueSenderName>,
    val entries: List<QueueItem>,
) {
    companion object {
        /** At most this many distinct senders on the line, then an ellipsis (the Mac's `lineSenders`). */
        const val LINE_SENDERS = 2

        /** The line's senders: the first [LINE_SENDERS] of [names] joined by ", ", then «…» when there are more. */
        fun lineSenders(names: List<String>): String =
            names.take(LINE_SENDERS).joinToString(", ") + if (names.size > LINE_SENDERS) "…" else ""

        /**
         * [session]'s queue as [engine] holds it ([ai.koecode.state.SessionQueueRef]). Koe's session leaves out the
         * engine's internal notices ([shownEntries]), and then counts only what it shows: the session's own count
         * includes them.
         */
        fun of(engine: EngineView, session: Session): SessionQueueModel? {
            val entries = engine.state.queues[session.id] ?: return null
            return if (session.isKoe) of(shownEntries(entries, koe = true)) else of(entries, session.queuedMessages?.toInt() ?: 0)
        }

        /**
         * The entries a session's queue line shows: in Koe's session, not the engine's own notices to Koe (`notice`, a
         * digest, a plan's notice, the user's answer to an escalation), which are internal to Koe; what the user or a
         * session sends to Koe still shows. Every entry of any other session.
         */
        fun shownEntries(entries: List<QueueEntry>, koe: Boolean): List<QueueEntry> =
            if (koe) entries.filterNot { it.kind == QueueEntryKind.Notice } else entries

        /** [entries] in delivery order, with the session's own count [queuedMessages] (0 when it has none). */
        fun of(entries: List<QueueEntry>, queuedMessages: Int = 0): SessionQueueModel? {
            if (entries.isEmpty()) return null
            return SessionQueueModel(
                count = maxOf(entries.size, queuedMessages),
                senders = entries.map { sender(it.sender) }.distinct(),
                entries = entries.map { entry ->
                    QueueItem(
                        id = entry.id,
                        sender = sender(entry.sender),
                        queuedAt = entry.queuedAt,
                        excerpt = entry.excerpt,
                        waits = waits(entry.waiting),
                    )
                },
            )
        }

        /** Who sent it: a session by its name («Otra sesión» without one), Koe, the engine or the user. */
        fun sender(sender: QueueSender): QueueSenderName {
            val name = sender.name?.takeIf { it.isNotBlank() }
            return when (sender.kind) {
                QueueSenderKind.Session -> name?.let(QueueSenderName::Named) ?: QueueSenderName.OtherSession
                QueueSenderKind.Koe -> QueueSenderName.Koe
                QueueSenderKind.Engine -> QueueSenderName.Engine
                QueueSenderKind.User -> QueueSenderName.User
                is QueueSenderKind.Unknown -> name?.let(QueueSenderName::Named) ?: QueueSenderName.Engine
            }
        }

        fun waits(waiting: QueueWaiting): QueueWait? = when (waiting) {
            QueueWaiting.User -> QueueWait.User
            QueueWaiting.TurnEnd -> QueueWait.TurnEnd
            QueueWaiting.SafePoint -> QueueWait.SafePoint
            QueueWaiting.UserTyping -> QueueWait.UserTyping
            QueueWaiting.Starting -> QueueWait.Starting
            QueueWaiting.Behind -> QueueWait.Behind
            QueueWaiting.Held -> QueueWait.Held
            is QueueWaiting.Unknown -> null
        }
    }
}
