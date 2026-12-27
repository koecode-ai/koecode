// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.notifications

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.koewire.Alert
import java.io.IOException

/** Where [EngineAlerts] shows its notifications: one per alert, by engine and id. */
interface AlertDisplay {
    /** Posts or replaces the notification of [alert]; [quiet]: without sound (already shown, or a resync). */
    fun show(engineId: String, alert: Alert, quiet: Boolean)

    /** Takes away the notification of [alertId], if it is up. */
    fun withdraw(engineId: String, alertId: String)

    /** The ids of [engineId]'s alerts whose notifications are up now. */
    fun shown(engineId: String): Set<String>
}

/**
 * The app's one piece for the engines' alerts: it shows and withdraws
 * what each engine sends, by the connection (`alert.upsert`, `alert.removed`, the set in force of `alert.list`) and by
 * push (`PushPayload`, `PushResolved`), and decides nothing else: no session state, no session on screen, no kind of
 * alert. The engine already decided what alerts, and the user's switches live there.
 *
 * Both ways share [SeenAlerts], kept across processes: an alert that arrives twice (connection and push, in any order)
 * is one notification, which a second content only updates without sound. A withdrawn alert leaves the shown ones and
 * is marked withdrawn; the mark only holds back a push of it that arrives late (the race between the connection and the
 * push). Over the connection the order is the engine's, so an alert that comes after its withdrawal (`alert.upsert` or
 * in `alert.list`) is a new publication of the same id, which clears the mark and shows. A notification the user
 * dismissed stays dismissed: a new content of its alert only replaces one still up. Safe for concurrent use (the
 * connection's thread and FCM's); blocking: it saves [store].
 */
class EngineAlerts(
    private val display: AlertDisplay,
    private val store: SeenAlertsStore,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private var held: SeenAlerts? = null

    /** The engines whose `alert.list` already came in this process: after it, an id never seen sounds. */
    private val synced = HashSet<String>()

    /**
     * `alert.upsert` ([viaPush] false) or a push's `PushPayload` ([viaPush] true): [alert] is in force on [engineId].
     * A withdrawal holds back only the push; by the connection the alert is published again and shows.
     */
    @Synchronized
    fun upsert(engineId: String, alert: Alert, viaPush: Boolean) {
        val seen = seen()
        when {
            viaPush && seen.removed(engineId, alert.id) -> logger.log("alert_late", "engine_id" to engineId)
            seen.shown(engineId, alert.id) -> {
                // The same alert again (by the other way, or redelivered): updated without sound when it changed.
                val print = fingerprint(alert)
                if (seen.print(engineId, alert.id) != print) {
                    replace(engineId, alert)
                    save(seen.show(engineId, alert.id, print, now()))
                }
            }
            else -> {
                display.show(engineId, alert, quiet = false)
                save(seen.show(engineId, alert.id, fingerprint(alert), now()))
            }
        }
    }

    /** `alert.removed` or a push's `PushResolved`: [alertId] is no longer in force on [engineId]. */
    @Synchronized
    fun remove(engineId: String, alertId: String) {
        display.withdraw(engineId, alertId)
        save(seen().remove(engineId, alertId, now()))
    }

    /**
     * The set in force of [engineId] (`alert.list`, on connecting and after a resync): what is up and not in [inForce] is
     * withdrawn, and what is missing is shown. Without sound on the engine's first list of the process (what was in force
     * before the app started) and for an id seen before (shown, or withdrawn and published again); an id never seen
     * after that sounds, as by `alert.upsert` (one that came while the connection was down). An alert shown before with
     * a new content only replaces its notification while it is up.
     */
    @Synchronized
    fun sync(engineId: String, inForce: Collection<Alert>) {
        var seen = seen()
        val at = now()
        val ids = inForce.mapTo(HashSet()) { it.id }
        for (id in (seen.shownIds(engineId) + display.shown(engineId)) - ids) {
            display.withdraw(engineId, id)
            seen = seen.remove(engineId, id, at)
        }
        val first = synced.add(engineId)
        for (alert in inForce) {
            val print = fingerprint(alert)
            if (seen.shown(engineId, alert.id)) {
                // Shown before: not again with this content, and with a new one only while it is up (the user may have
                // dismissed it).
                if (seen.print(engineId, alert.id) == print) continue
                replace(engineId, alert)
            } else {
                display.show(engineId, alert, quiet = first || seen.removed(engineId, alert.id))
            }
            seen = seen.show(engineId, alert.id, print, at)
        }
        save(seen)
    }

    /** [alert], shown before with another content: its notification takes the new one, without sound, if still up. */
    private fun replace(engineId: String, alert: Alert) {
        if (alert.id in display.shown(engineId)) display.show(engineId, alert, quiet = true)
    }

    /** Shows each of [inForce], the connection's set, again without sound (notifications were just allowed). */
    @Synchronized
    fun showAgain(engineId: String, inForce: Collection<Alert>) {
        var seen = seen()
        for (alert in inForce) {
            display.show(engineId, alert, quiet = true)
            seen = seen.show(engineId, alert.id, fingerprint(alert), now())
        }
        save(seen)
    }

    /** [engineId] was unpaired: its notifications go, and what was remembered of it. */
    @Synchronized
    fun forget(engineId: String) {
        val seen = seen()
        (seen.shownIds(engineId) + display.shown(engineId)).forEach { display.withdraw(engineId, it) }
        synced.remove(engineId)
        save(seen.without(engineId))
    }

    /** Forgets every engine not in [paired] (unpaired while the app was not running). */
    @Synchronized
    fun retain(paired: Set<String>) {
        seen().engines.keys.filter { it !in paired }.forEach(::forget)
    }

    private fun seen(): SeenAlerts = held ?: try {
        store.load()
    } catch (e: IOException) {
        logger.log("alert_seen_load_failed", "error" to e.message)
        SeenAlerts()
    }.also { held = it }

    private fun save(seen: SeenAlerts) {
        val kept = seen.pruned(now())
        if (kept == held) return
        held = kept
        try {
            store.save(kept)
        } catch (e: IOException) {
            // Kept in memory for this process; after a restart one of these alerts could sound again.
            logger.log("alert_seen_save_failed", "error" to e.message)
        }
    }

    companion object {
        /** What tells two contents of one alert apart; stable across processes (a [String]'s hash). */
        fun fingerprint(alert: Alert): Int = alert.toString().hashCode()
    }
}

/**
 * What [EngineAlerts] remembers of each engine's alerts, by id: the ones shown, with when and their content's
 * fingerprint, and the ones withdrawn, with when. Kept [KEEP_MS], at most [MAX_PER_ENGINE] per engine.
 */
data class SeenAlerts(val engines: Map<String, Engine> = emptyMap()) {
    data class Engine(
        /** Id → when it was shown and its content's fingerprint. */
        val shown: Map<String, Shown> = emptyMap(),
        /** Id → when it was withdrawn: a push of it that arrives late shows nothing. */
        val removed: Map<String, Long> = emptyMap(),
    )

    data class Shown(val at: Long, val print: Int)

    fun shown(engineId: String, id: String): Boolean = engines[engineId]?.shown?.containsKey(id) == true

    fun removed(engineId: String, id: String): Boolean = engines[engineId]?.removed?.containsKey(id) == true

    fun print(engineId: String, id: String): Int? = engines[engineId]?.shown?.get(id)?.print

    fun shownIds(engineId: String): Set<String> = engines[engineId]?.shown?.keys.orEmpty()

    /** [id] is shown: no longer withdrawn (the engine published it again). */
    fun show(engineId: String, id: String, print: Int, at: Long): SeenAlerts = edit(engineId) {
        it.copy(shown = it.shown + (id to Shown(at, print)), removed = it.removed - id)
    }

    fun remove(engineId: String, id: String, at: Long): SeenAlerts = edit(engineId) {
        it.copy(shown = it.shown - id, removed = it.removed + (id to at))
    }

    fun without(engineId: String): SeenAlerts = SeenAlerts(engines - engineId)

    /** Without what is older than [KEEP_MS], and the newest [MAX_PER_ENGINE] of each engine. */
    fun pruned(now: Long): SeenAlerts = SeenAlerts(
        engines.mapValues { (_, engine) ->
            val shown = engine.shown.filterValues { now - it.at < KEEP_MS }
            val removed = engine.removed.filterValues { now - it < KEEP_MS }
            val newest = (shown.map { it.key to it.value.at } + removed.map { it.key to it.value })
                .sortedByDescending { it.second }.take(MAX_PER_ENGINE).mapTo(HashSet()) { it.first }
            Engine(shown.filterKeys { it in newest }, removed.filterKeys { it in newest })
        }.filterValues { it.shown.isNotEmpty() || it.removed.isNotEmpty() },
    )

    private fun edit(engineId: String, change: (Engine) -> Engine): SeenAlerts =
        SeenAlerts(engines + (engineId to change(engines[engineId] ?: Engine())))

    companion object {
        const val KEEP_MS = 7L * 24 * 60 * 60 * 1000
        const val MAX_PER_ENGINE = 500
    }
}

/** Where [EngineAlerts] keeps [SeenAlerts]. Blocking; throws [IOException]. */
interface SeenAlertsStore {
    fun load(): SeenAlerts

    fun save(seen: SeenAlerts)

    /** Nothing kept: a process starts from nothing (tests and previews). */
    object None : SeenAlertsStore {
        override fun load() = SeenAlerts()

        override fun save(seen: SeenAlerts) = Unit
    }
}

/**
 * [SeenAlerts] in `noBackupFilesDir/push/seen.json` (what was shown on one phone means nothing on another):
 * `{"version": 2, "engines": {"<engineId>": {"shown": {"<id>": {"at": ms, "print": n}}, "removed": {"<id>": ms}}}}`.
 * A file of version 1 (push only, before the connection shared it) or one that cannot be read starts from nothing.
 */
class SeenAlertsFile(file: java.io.File, logger: ConnectionLogger = ConnectionLogger.NONE) : SeenAlertsStore {
    @kotlinx.serialization.Serializable
    private data class Contents(val version: Int = VERSION, val engines: Map<String, EngineEntry> = emptyMap())

    @kotlinx.serialization.Serializable
    private data class EngineEntry(val shown: Map<String, ShownEntry> = emptyMap(), val removed: Map<String, Long> = emptyMap())

    @kotlinx.serialization.Serializable
    private data class ShownEntry(val at: Long, val print: Int)

    private val json = ai.koecode.connection.JsonFile(file, Contents.serializer(), "alert_seen_unreadable", logger)

    override fun load(): SeenAlerts {
        val contents = json.load()?.takeIf { it.version == VERSION } ?: return SeenAlerts()
        return SeenAlerts(
            contents.engines.mapValues { (_, e) ->
                SeenAlerts.Engine(e.shown.mapValues { SeenAlerts.Shown(it.value.at, it.value.print) }, e.removed)
            },
        )
    }

    override fun save(seen: SeenAlerts) = json.save(
        Contents(
            engines = seen.engines.mapValues { (_, e) ->
                EngineEntry(e.shown.mapValues { ShownEntry(it.value.at, it.value.print) }, e.removed)
            },
        ),
    )

    companion object {
        const val VERSION = 2
        const val FOLDER = "push"
        const val FILE_NAME = "seen.json"
    }
}
