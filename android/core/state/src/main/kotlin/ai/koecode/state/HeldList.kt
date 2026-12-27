// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.RpcMethod

/**
 * A list that a screen loads into [EngineState] and the engine's events keep current:
 * the key of its place in the state, with the call that loads it and where its result lands. The
 * store loads it under its lock ([EngineStore.load]) and loads every held list again with the sessions
 * ([EngineState.heldLists]), whatever its kind: tasks, knowledge…
 */
interface HeldList<P : KoeValueConvertible, R : KoeValueConvertible> {
    /** The loading call (`task.list`, `knowledge.list`…). */
    val method: RpcMethod<P, R>

    /** Its parameters: the whole list, or its first page ([next]). */
    val params: P

    /** [state] with [result], current at the event [asOfSeq], as this list. */
    fun applyTo(state: EngineState, result: R, asOfSeq: Long): EngineState

    /**
     * For a list that comes in pages: the parameters of the page that follows what [state] has of it; null when it has
     * them all. The store asks for them one after another, with the events waiting, and the state gets the list once
     * it has them. By default one answer is all of it.
     */
    fun next(state: EngineState): P? = null

    /** [state] with another [page] in this list, which stays at the event of its first one: later events say the rest. */
    fun add(state: EngineState, page: R): EngineState = state

    /** What the host must offer to load it. */
    val action: EngineAction get() = EngineAction.of(method.name)
}

/** A held list's contents: the `seq` it is current at, so that events at or below it are skipped. */
interface SeqList {
    val seq: Long
}

/**
 * This map with [key]'s list changed by [change], or null when it does not hold that list (a list no
 * screen loaded is not kept: it comes whole when one asks for it) or the event ([seq]) is already in it.
 */
internal fun <K, L : SeqList> Map<K, L>.withHeldChange(key: K, seq: Long?, change: (L) -> L): Map<K, L>? {
    val list = this[key] ?: return null
    if (seq != null && seq <= list.seq) return null
    return withHeldChange(key, change)
}

/**
 * This map with [key]'s list changed by [change], or null when it does not hold that list: for a list
 * without a `seq` (`process.list`), whose events are all newer than it because it loads under the lock.
 */
internal fun <K, L> Map<K, L>.withHeldChange(key: K, change: (L) -> L): Map<K, L>? {
    val list = this[key] ?: return null
    return this + (key to change(list))
}
