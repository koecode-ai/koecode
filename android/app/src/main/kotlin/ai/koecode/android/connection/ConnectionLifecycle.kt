// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.EngineConnections
import ai.koecode.connection.log
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.launch

/**
 * When the hosts' connections are open.
 * Pure Kotlin: Android comes in through [hosts].
 *
 * - **App in the foreground, or voice mode on** ([voiceOn]): every connection open. Coming back, the
 *   connections this class closed are connected again (each [ai.koecode.connection.engine.EngineConnection]
 *   keeps its continuity, so they resync from their last `seq`), and the ones waiting to retry try now. With
 *   voice on a turn goes on with the screen locked (the voice's own foreground service keeps the process
 *   alive); once voice ends in the background, the grace starts.
 * - **App in the background with voice off**: after [graceMs] (30 s, so a quick switch to another app does
 *   not cut them) every running connection is closed. A host the user disconnected by hand is not running,
 *   so it is neither closed here nor connected again on return. Android 15 may cut a cached app's sockets a
 *   few seconds after it leaves the screen (seen on the emulator, API 35): the connections then wait to retry
 *   until this closes them, and come back, with their resync, as soon as the app is visible again. Meanwhile
 *   the engines reach the phone by push (docs/push.md); an answer from a notification opens its host's connection
 *   for as long as it takes ([withConnection]).
 * - **A process started with the app closed** (a push, a notification's button): nothing is connected until the app is
 *   in use, only what a job opens. [start] goes before the connections' own, so they wait from the first.
 *
 * An engine's Tailcat tunnel follows its connection: open while the connection runs through
 * it, so the rules above decide it too; closed with the connection after the grace. Coming back, the
 * open tunnels are woken ([LifecycleHosts.wakeUpAll]).
 */
class ConnectionLifecycle(
    private val foreground: Flow<Boolean>,
    private val hosts: LifecycleHosts,
    private val scope: CoroutineScope,
    private val graceMs: Long = GRACE_MS,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    /** Whether voice mode runs (its foreground service keeps the process alive). */
    private val voiceOn: Flow<Boolean> = flowOf(false),
) {
    private data class Inputs(val foreground: Boolean, val voiceOn: Boolean)

    /**
     * Guards the state below, and each decision is carried out under it too ([hosts]' calls do not
     * suspend): a return to the foreground cannot slip between closing a host and the decision to.
     */
    private val lock = Any()
    private var job: Job? = null

    /** The hosts this class closed in the background, to connect again on return. */
    private var suspended: Set<String> = emptySet()
    private var wasForeground: Boolean? = null

    /** A connection opened for a short job ([withConnection]): how many jobs hold it, and whether it was off. */
    private data class Borrow(val holders: Int, val wasOff: Boolean)

    private var borrowed: Map<String, Borrow> = emptyMap()

    /**
     * The app is not in use, so what a job opens is closed after it: the grace passed in this background period, or
     * the app has not been in use since the process started.
     */
    private var closedInBackground = true

    /** Follows the app's visibility and voice mode from now on. Idempotent. */
    fun start() {
        synchronized(lock) {
            if (job != null) return
            hosts.deferNewConnections()
            job = scope.launch {
                combine(foreground, voiceOn, ::Inputs)
                    .distinctUntilChanged()
                    .collectLatest(::apply)
            }
        }
    }

    fun stop() {
        synchronized(lock) {
            job?.cancel()
            job = null
        }
    }

    /** Whether [id]'s connection is closed only because the app is not in use, not by the user. */
    fun isAsleep(id: String): Boolean = synchronized(lock) { id in suspended || id in hosts.deferred() }

    /**
     * Runs [block] with [id]'s connection open: an answer from a notification, with the app in the
     * background. A connection this class closed, or one not running in a
     * process the notification just started, is connected now; the grace does not close it while [block]
     * runs. Afterwards it is left as the rules above want it: closed again (and connected on return) if
     * the grace already passed in this background period; closed if the user had disconnected it; open
     * otherwise.
     */
    suspend fun <T> withConnection(id: String, block: suspend () -> T): T {
        synchronized(lock) {
            val held = borrowed[id]
            if (held != null) {
                borrowed = borrowed + (id to held.copy(holders = held.holders + 1))
            } else {
                val wasAsleep = isAsleep(id)
                suspended = suspended - id
                val running = id in hosts.running()
                borrowed = borrowed + (id to Borrow(holders = 1, wasOff = !running && !wasAsleep))
                if (!running) {
                    logger.log("connection_opened_for_job", "engine_id" to id)
                    hosts.resume(setOf(id))
                }
            }
        }
        try {
            return block()
        } finally {
            release(id)
        }
    }

    private fun release(id: String) = synchronized(lock) {
        val held = borrowed[id] ?: return
        if (held.holders > 1) {
            borrowed = borrowed + (id to held.copy(holders = held.holders - 1))
            return
        }
        borrowed = borrowed - id
        val close = when {
            held.wasOff -> true
            closedInBackground -> {
                suspended = suspended + id
                true
            }
            else -> false
        }
        if (close && id in hosts.running()) {
            logger.log("connection_closed_after_job", "engine_id" to id)
            hosts.suspend(setOf(id))
        }
    }

    private suspend fun apply(inputs: Inputs) {
        val inUse = inputs.foreground || inputs.voiceOn
        val neverInUse = synchronized(lock) {
            if (inUse) closedInBackground = false
            closedInBackground
        }
        val cameBack = inputs.foreground && wasForeground == false
        wasForeground = inputs.foreground

        if (inUse) {
            // Wake existing waits before starting fresh loops for the suspended engines.
            if (cameBack) hosts.wakeUpAll()
            resumeSuspended()
            return
        }

        // Started in the background: nothing was opened, so there is nothing to close.
        if (neverInUse) return

        // In the background with voice off: close them once the grace period passes. A change of either
        // input meanwhile (back to the foreground, voice turned on) cancels this wait.
        delay(graceMs)
        // A connection opened for a job ([withConnection]) is closed when the job ends.
        synchronized(lock) {
            closedInBackground = true
            hosts.deferNewConnections()
            val running = hosts.running() - borrowed.keys
            if (running.isEmpty()) return
            suspended = suspended + running
            logger.log("connections_suspended", "hosts" to running.size)
            hosts.suspend(running)
        }
    }

    private fun resumeSuspended() = synchronized(lock) {
        val ids = suspended
        suspended = emptySet()
        if (ids.isNotEmpty()) logger.log("connections_resumed", "hosts" to ids.size)
        hosts.resumeAfterBackground(ids)
    }

    companion object {
        /** How long the connections stay open once the app goes to the background. */
        const val GRACE_MS = 30_000L
    }
}

/** The hosts' connections, as [ConnectionLifecycle] drives them. */
interface LifecycleHosts {
    /** The hosts whose connection is running (connected, connecting or waiting to retry). */
    fun running(): Set<String>

    /** Hold newly visible engines too, even if none are currently running. */
    fun deferNewConnections() = Unit

    /** The hosts held so. */
    fun deferred(): Set<String> = emptySet()

    fun resumeAfterBackground(ids: Set<String>) {
        if (ids.isNotEmpty()) resume(ids)
    }

    /** Closes these hosts' connections. */
    fun suspend(ids: Set<String>)

    /** Connects these hosts again (those still paired). */
    fun resume(ids: Set<String>)

    /** Back to the foreground: every connection waiting to retry tries now, its backoff reset, and the open tunnels wake. */
    fun wakeUpAll()
}

/** [LifecycleHosts] over the app's [EngineConnections]. */
class EngineConnectionsHosts(private val connections: EngineConnections) : LifecycleHosts {
    override fun running(): Set<String> =
        connections.connections.value.filterValues { it.isRunning }.keys

    override fun deferNewConnections() = connections.deferNewConnections()

    override fun deferred(): Set<String> = connections.deferred()

    override fun resumeAfterBackground(ids: Set<String>) = connections.resumeAfterBackground(ids)

    override fun suspend(ids: Set<String>) = ids.forEach { connections[it]?.disconnect() }

    override fun resume(ids: Set<String>) = ids.forEach { connections[it]?.connect() }

    override fun wakeUpAll() = connections.returnedToForeground()
}
