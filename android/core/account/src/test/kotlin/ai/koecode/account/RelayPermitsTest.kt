// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlinx.coroutines.runBlocking
import okhttp3.HttpUrl.Companion.toHttpUrl

/** When the relay is asked again and when not, against a fake relay and clock. */
class RelayPermitsTest {
    private val relay = RelayConfig("https://push.test/".toHttpUrl(), "push.test", 20)
    private val a = "0a".repeat(32)
    private val b = "0b".repeat(32)
    private var clock = 1_000_000L
    private val asks = mutableListOf<RelayPermits.Ask>()
    private var answer: (RelayPermits.Ask) -> Map<String, RelayPermit> = { ask -> ask.engines.associateWith { RelayPermit("{\"e\":\"$it\"}", clock + 1_000) } }
    private val permits = RelayPermits(register = { asks += it; answer(it) }, now = { clock })

    private fun get(proof: String? = "proof-1", token: String = "token-1", engines: Set<String> = setOf(a, b)) =
        runBlocking { permits.permits(relay, proof, token, engines) }

    @Test
    fun oneAskServesUntilHalfItsLifeAndTheSameEngines() {
        assertEquals(setOf(a, b), get().keys)
        clock += 499
        get(proof = "proof-2")
        assertEquals(1, asks.size, "before half its life a renewed proof asks nothing")
        clock += 1
        get(proof = "proof-2")
        assertEquals(2, asks.size, "past half its life the renewed proof asks again")
        assertEquals("proof-2", asks.last().proof)
    }

    @Test
    fun newEnginesOrANewTokenAskAgainAndAnEngineThatLeavesLosesItsPermit() {
        get()
        assertEquals(setOf(a), get(engines = setOf(a)).keys)
        assertEquals(2, asks.size)
        get(engines = setOf(a), token = "token-2")
        assertEquals(3, asks.size)
    }

    @Test
    fun withoutAProofOrARelayNothingIsAskedAndNoPermitStays() {
        get()
        assertEquals(emptyMap(), get(proof = null))
        assertEquals(emptyMap(), runBlocking { permits.permits(null, "proof-1", "token-1", setOf(a)) })
        assertEquals(1, asks.size)
        get()
        assertEquals(2, asks.size, "Pro again asks again")
    }

    @Test
    fun aRefusedAskIsNotSentAgainUntilItChanges() {
        answer = { throw RelayError.Refused("not_entitled") }
        assertEquals(emptyMap(), get())
        get()
        assertEquals(1, asks.size)
        answer = { ask -> ask.engines.associateWith { RelayPermit("{}", clock + 1_000) } }
        assertEquals(setOf(a, b), get(proof = "proof-2").keys)
        assertEquals(2, asks.size)
    }

    @Test
    fun aTransientFailureKeepsThePermitsInHandAndWaitsItsRetryAfter() {
        get()
        clock += 600
        answer = { throw RelayError.Transient(retryAfter = 120) }
        assertEquals(setOf(a, b), get(proof = "proof-2").keys, "the permits in hand stay")
        clock += 60
        get(proof = "proof-2")
        assertEquals(2, asks.size, "not before Retry-After")
        clock += 60
        answer = { ask -> ask.engines.associateWith { RelayPermit("{}", clock + 1_000) } }
        get(proof = "proof-2")
        assertEquals(3, asks.size)
    }
}
