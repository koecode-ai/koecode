// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

/**
 * Runs asynchronous resolutions one at a time, in arrival order: `NsdManager.resolveService` refuses a
 * second resolve while one is running (FAILURE_ALREADY_ACTIVE), so the services found wait here.
 * [resolve] must call its `done` exactly once, from any thread, when that resolution ends. An item
 * already waiting is not queued again; [clear] drops what waits (the one running still ends).
 */
class SerialResolver<T>(private val resolve: (item: T, done: () -> Unit) -> Unit) {
    private val pending = ArrayDeque<T>()
    private var running = false

    /** Queues [item], and starts it right away when nothing is resolving. */
    fun submit(item: T) {
        val next = synchronized(this) {
            if (item !in pending) pending.addLast(item)
            takeNextLocked()
        }
        next?.let(::start)
    }

    /** Forgets the items waiting (discovery stopped, or the service went away). */
    fun remove(predicate: (T) -> Boolean) = synchronized(this) { pending.removeAll(predicate) }

    fun clear() = synchronized(this) { pending.clear() }

    val waiting: Int get() = synchronized(this) { pending.size }

    private fun takeNextLocked(): T? {
        if (running) return null
        val next = pending.removeFirstOrNull() ?: return null
        running = true
        return next
    }

    private fun start(item: T) {
        var finished = false
        val done: () -> Unit = {
            val next = synchronized(this) {
                if (finished) return@synchronized null
                finished = true
                running = false
                takeNextLocked()
            }
            if (next != null) start(next)
        }
        try {
            resolve(item, done)
        } catch (e: RuntimeException) {
            done()
            throw e
        }
    }
}
