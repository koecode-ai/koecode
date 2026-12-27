// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.state.ActionResult
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

/** When this phone registers its FCM channel on each engine, with a fake FCM. */
class PushRegistrarTest {
    private class FakeTokens(override val availability: PushAvailability = PushAvailability.Ready) : PushTokens {
        var token: String? = "t1"
        var failing = false
        var asked = 0

        /** Holds the next token until the test lets it go, when set. */
        var gate: kotlinx.coroutines.CompletableDeferred<Unit>? = null

        override suspend fun token(): String? {
            asked++
            gate?.also { gate = null }?.await()
            if (failing) throw IllegalStateException("SERVICE_NOT_AVAILABLE")
            return token
        }
    }

    private class FakeCalls : PushChannelCalls {
        val sent = mutableListOf<String>()

        /** Holds each register until the test lets it go, when set. */
        var gate: kotlinx.coroutines.CompletableDeferred<Unit>? = null
        val auths = mutableMapOf<String, String>()

        val permits = mutableMapOf<String, String?>()

        override suspend fun register(engineId: String, token: String, p256dh: String, auth: String, permit: String?): ActionResult<Unit> {
            // Only the first register waits: the one a newer token's might overtake.
            val waiting = gate
            gate = null
            waiting?.await()
            sent += "register $engineId $token ${p256dh.length}"
            auths[engineId] = auth
            permits[engineId] = permit
            return ActionResult.Done(Unit)
        }

        override suspend fun unregister(engineId: String): ActionResult<Unit> {
            sent += "unregister $engineId"
            return ActionResult.Done(Unit)
        }
    }

    private val keys = SoftwarePushKeys.random()
    private val tokens = FakeTokens()
    private val calls = FakeCalls()
    private val offering = MutableStateFlow(emptySet<EngineConnectionRef>())
    private var paired = setOf("e1", "e2")

    private fun previous(): Set<String> = offering.value.mapTo(HashSet()) { it.engineId }

    /** [engines] connected now; [again]: these connected anew (by default, those not connected before). */
    private fun connect(vararg engines: String, again: Set<String> = engines.toSet() - previous()) {
        val kept = offering.value.filter { it.engineId in engines && it.engineId !in again }
        offering.value = (kept + again.map { EngineConnectionRef(it, PushTestSession()) }).toSet()
    }
    private val newTokens = MutableSharedFlow<String>()
    private val permission = MutableStateFlow(true)
    private var allowed by permission::value

    /** The account's proof for push, and the relay's permits it gets: by engine, for the token asked with. */
    private val proof = MutableStateFlow<String?>(null)
    private val permitAsks = mutableListOf<Set<String>>()
    private val permits: suspend (String, Set<String>) -> Map<String, String> = { token, engines ->
        permitAsks += engines
        proof.value?.let { p -> engines.associateWith { "permit:$it:$token:$p" } }.orEmpty()
    }

    /** The engines whose connection is closed with the app: opened, they connect, as the real ones. */
    private var asleep = emptySet<String>()
    private val woken = mutableListOf<String>()
    private val wake: suspend (String, suspend () -> Unit) -> Unit = { engine, block ->
        if (engine in asleep) {
            woken += engine
            connect(*(previous() + engine).toTypedArray())
            try {
                block()
            } finally {
                connect(*(previous() - engine).toTypedArray())
            }
        }
    }

    private fun kotlinx.coroutines.test.TestScope.start(tokens: PushTokens = this@PushRegistrarTest.tokens) =
        PushRegistrar(tokens, { keys }, calls, offering, { paired }, newTokens, { allowed }, permission, permits, proof, wake, backgroundScope).start()

    @Test
    fun `with Pro each engine gets its relay permit, and without it registers with none`() = runTest(UnconfinedTestDispatcher()) {
        start()
        connect("e1")
        assertEquals("no proof, no permit: the engine drops the last one", null, calls.permits["e1"])
        proof.value = "p1"
        assertEquals("a proof for push registers again, now with the permit", "permit:e1:t1:p1", calls.permits["e1"])
        proof.value = null
        assertEquals(null, calls.permits["e1"])
        assertEquals(3, calls.sent.size)
    }

    @Test
    fun `a renewed proof registers again only the engines whose permit changed`() = runTest(UnconfinedTestDispatcher()) {
        // The relay's request in hand still serves e1 (the same permit); e2's permit is new with the renewed proof.
        val relay: suspend (String, Set<String>) -> Map<String, String> = { _, engines ->
            engines.associateWith { if (it == "e2") "permit:e2:${proof.value}" else "permit:e1" }
        }
        proof.value = "p1"
        PushRegistrar(tokens, { keys }, calls, offering, { paired }, newTokens, { allowed }, permission, relay, proof, wake, backgroundScope).start()
        connect("e1", "e2")
        calls.sent.clear()
        proof.value = "p2"
        assertEquals(listOf("register e2 t1 87"), calls.sent)
        assertEquals("permit:e2:p2", calls.permits["e2"])
    }

    @Test
    fun `each engine that connects gets the token and keys, once per connection`() = runTest(UnconfinedTestDispatcher()) {
        start()
        connect("e1")
        connect("e1", "e2")
        connect("e2")
        connect("e1", "e2")
        assertEquals(listOf("register e1 t1 87", "register e2 t1 87", "register e1 t1 87"), calls.sent)
    }

    @Test
    fun `each engine gets its own auth secret, and the same one every time`() = runTest(UnconfinedTestDispatcher()) {
        start()
        connect("e1", "e2")
        val first = calls.auths.toMap()
        assertEquals(2, first.values.toSet().size)
        connect()
        connect("e1", "e2")
        assertEquals(first, calls.auths)
        assertEquals(PushKeys.base64Url(keys.authFor("e1")), first["e1"])
    }

    @Test
    fun `a register still on its way never lands after a newer token's`() = runTest(UnconfinedTestDispatcher()) {
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        calls.gate = gate
        start()
        connect("e1")
        tokens.token = "t2"
        newTokens.emit("t2")
        gate.complete(Unit)
        assertEquals(listOf("register e1 t1 87", "register e1 t2 87"), calls.sent)
    }

    @Test
    fun `an engine that reconnects while a register is on its way is registered again`() = runTest(UnconfinedTestDispatcher()) {
        val gate = kotlinx.coroutines.CompletableDeferred<Unit>()
        calls.gate = gate
        start()
        connect("e1")
        // Dropped and back before the first register returns: the same engine, a new connection.
        connect("e1", again = setOf("e1"))
        gate.complete(Unit)
        assertEquals(listOf("register e1 t1 87", "register e1 t1 87"), calls.sent)
    }

    @Test
    fun `no secret is made for an engine unpaired on the way`() = runTest(UnconfinedTestDispatcher()) {
        paired = setOf("e2")
        start()
        connect("e1", "e2")
        assertEquals(listOf("register e2 t1 87"), calls.sent)
        assertEquals(setOf("e2"), keys.auths().keys)
    }

    @Test
    fun `a second start follows nothing twice`() = runTest(UnconfinedTestDispatcher()) {
        val registrar = PushRegistrar(tokens, { keys }, calls, offering, { paired }, newTokens, { allowed }, scope = backgroundScope)
        registrar.start()
        registrar.start()
        connect("e1")
        assertEquals(listOf("register e1 t1 87"), calls.sent)
    }

    @Test
    fun `a new token goes to every engine connected now`() = runTest(UnconfinedTestDispatcher()) {
        start()
        connect("e1", "e2")
        calls.sent.clear()
        tokens.token = "t2"
        newTokens.emit("t2")
        assertEquals(listOf("register e1 t2 87", "register e2 t2 87"), calls.sent)
    }

    @Test
    fun `with notifications not allowed the channel is withdrawn`() = runTest(UnconfinedTestDispatcher()) {
        allowed = false
        start()
        connect("e1")
        assertEquals(listOf("unregister e1"), calls.sent)
    }

    @Test
    fun `a new token with the app closed opens each engine only to register it`() = runTest(UnconfinedTestDispatcher()) {
        asleep = setOf("e1", "e2")
        start()
        assertEquals(emptyList<String>(), woken)
        tokens.token = "t2"
        newTokens.emit("t2")
        assertEquals(setOf("register e1 t2 87", "register e2 t2 87"), calls.sent.toSet())
        assertEquals(2, calls.sent.size)
        assertEquals(emptySet<String>(), previous())

        // With notifications blocked there is nothing to open them for.
        allowed = false
        newTokens.emit("t3")
        assertEquals(2, woken.size)
    }

    @Test
    fun `notifications allowed or blocked on the same connection set the channel once`() = runTest(UnconfinedTestDispatcher()) {
        allowed = false
        proof.value = "p1"
        start()
        connect("e1")
        assertEquals("FCM is not asked while nothing may be shown", 0, tokens.asked)
        allowed = true
        assertEquals(listOf("unregister e1", "register e1 t1 87"), calls.sent)
        assertEquals("permit:e1:t1:p1", calls.permits["e1"])
        allowed = false
        assertEquals(listOf("unregister e1", "register e1 t1 87", "unregister e1"), calls.sent)
        // A proof that changes meanwhile has nothing to say.
        proof.value = "p2"
        assertEquals(3, calls.sent.size)
    }

    @Test
    fun `no token from FCM sends nothing, and the next connection asks again`() = runTest(UnconfinedTestDispatcher()) {
        tokens.failing = true
        start()
        connect("e1")
        assertEquals(emptyList<String>(), calls.sent)
        tokens.failing = false
        connect()
        connect("e1")
        assertEquals(listOf("register e1 t1 87"), calls.sent)
    }

    @Test
    fun `without FCM on this phone nothing is ever sent`() = runTest(UnconfinedTestDispatcher()) {
        start(FakeTokens(PushAvailability.NoGooglePlay))
        connect("e1")
        newTokens.emit("t2")
        assertEquals(emptyList<String>(), calls.sent)
    }

    @Test
    fun `a registration carries nothing of the switches, and nothing about them registers again`() =
        runTest(UnconfinedTestDispatcher()) {
            // The four alert switches are the engine's (`alert.settings`): the registration names only the channel.
            start()
            connect("e1")
            assertEquals(listOf("register e1 t1 87"), calls.sent)
        }
}
