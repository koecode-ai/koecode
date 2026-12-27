// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.SessionPatch

/**
 * What changed between two versions of one session, as a `session.patch` tells it: the fields whose
 * value changed or that appeared ([changes]), and those that went ([unset]). `id` and `rev` are not
 * fields of the patch. Whoever tells a session's changes as patches writes them with this: the fake
 * engine's scenarios. [patched] applies them.
 */
class SessionDiff(before: Session, after: Session) {
    val changes: Map<String, KoeValue>
    val unset: List<String>

    init {
        val old = fieldsOf(before)
        val new = fieldsOf(after)
        changes = new.filter { (key, value) -> old[key] != value }
        unset = old.keys.filter { it !in new }
    }

    /** Whether no field changed: there is nothing to tell. */
    val isEmpty: Boolean get() = changes.isEmpty() && unset.isEmpty()

    /** The `session.patch` of session [sessionId] that takes it to [rev]. */
    fun patch(sessionId: String, rev: Long): SessionPatch = SessionPatch(
        sessionId = sessionId,
        rev = rev,
        changes = SessionChanges.fromValue(KoeValue.Obj(changes)),
        unset = unset.ifEmpty { null },
    )

    private companion object {
        fun fieldsOf(session: Session): Map<String, KoeValue> = session.toFields() - "id" - "rev"
    }
}

/**
 * [this] session with a `session.patch` applied: the fields present in [changes] take their new value,
 * those named in [unset] become absent, and the revision becomes [rev]. Done over the wire form, as
 * [SessionDiff] writes it, so a field added to the schema needs nothing here. A name in [unset] that is
 * not an optional field of this version's `Session` (one it does not know yet, or a required one) is
 * ignored.
 */
fun Session.patched(rev: Long, changes: SessionChanges, unset: List<String>?): Session {
    val fields = toFields() + changes.toFields() + ("rev" to KoeValue.Int(rev))
    val gone = unset.orEmpty().filter { it in fields }.toSet()
    if (gone.isEmpty()) return Session.fromValue(KoeValue.Obj(fields))
    return decodedOrNull(fields - gone)
        // Some name is required here: only the optional ones go.
        ?: Session.fromValue(KoeValue.Obj(fields - gone.filter { decodedOrNull(fields - it) != null }.toSet()))
}

private fun decodedOrNull(fields: Map<String, KoeValue>): Session? = try {
    Session.fromValue(KoeValue.Obj(fields))
} catch (e: Exception) {
    null
}
