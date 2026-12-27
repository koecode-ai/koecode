// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * The push relay's permits for the engines shown, as Apple's registrar keeps
 * them: one request to the relay with the proof, the FCM token and the engines' fingerprints, asked again when the
 * engines or the token change, or with a renewed proof once the permits in hand are past half their life. A refused
 * request is not sent again until it changes; a transient failure keeps the permits in hand and waits the
 * `Retry-After` the relay gave. Without a relay or a proof valid for push nothing is asked and there are no permits,
 * so each engine registers without one and its last permit goes.
 */
class RelayPermits(
    /** The relay's `/v1/register` ([Account.registerPush]): each engine's permit by fingerprint. */
    private val register: suspend (Ask) -> Map<String, RelayPermit>,
    /** Unix seconds. */
    private val now: () -> Long = { System.currentTimeMillis() / 1000 },
) {
    /** One request to the relay. */
    data class Ask(val relay: RelayConfig, val proof: String, val token: String, val engines: List<String>) {
        /** The same relay, token and engines: only the proof may differ. */
        fun sameDestination(other: Ask): Boolean = relay == other.relay && token == other.token && engines == other.engines
    }

    private val mutex = Mutex()
    private var permits: Map<String, String> = emptyMap()
    private var held: Ask? = null
    private var halfLife: Long? = null
    private var refused: Ask? = null
    private var notBefore: Long? = null

    /** Each of [engines]' permit, by fingerprint; asks the relay only when the request in hand no longer serves. */
    suspend fun permits(relay: RelayConfig?, proof: String?, token: String, engines: Set<String>): Map<String, String> = mutex.withLock {
        if (relay == null || proof == null || engines.isEmpty()) {
            permits = emptyMap()
            held = null
            halfLife = null
            return@withLock emptyMap()
        }
        val ask = Ask(relay, proof, token, engines.sorted())
        val clock = now()
        val current = held?.takeIf { it.sameDestination(ask) }?.let { halfLife?.let { half -> clock < half } } == true
        val waiting = notBefore?.let { clock < it } == true
        if (!current && ask != refused && !waiting) {
            try {
                val got = register(ask)
                permits = got.mapValues { it.value.permit }
                held = ask
                halfLife = got.values.minOfOrNull { it.expiresAt }?.let { earliest -> clock + (earliest - clock) / 2 }
                refused = null
                notBefore = null
            } catch (e: RelayError.Refused) {
                permits = emptyMap()
                held = null
                halfLife = null
                refused = ask
            } catch (e: RelayError.Transient) {
                e.retryAfter?.let { notBefore = clock + it }
            }
        }
        permits.filterKeys { it in engines }
    }
}
