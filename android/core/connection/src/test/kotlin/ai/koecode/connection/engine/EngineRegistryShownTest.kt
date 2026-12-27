// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.pairedEngine
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking

/**
 * Which engines are shown: all while several are allowed, otherwise the
 * first paired; the others stay paired, and pairing is admitted only for an engine that would be shown.
 */
class EngineRegistryShownTest {
    private val a = pairedEngine(id = "a", pin = "0a".repeat(32), addedAt = 3_000)
    private val b = pairedEngine(id = "b", pin = "0b".repeat(32), addedAt = 1_000)
    private val c = pairedEngine(id = "c", pin = "0c".repeat(32), addedAt = 2_000)

    private fun registry(vararg engines: PairedEngine) = EngineRegistry(InMemoryPairedEngineStore(engines.toList()), InMemoryIdentityStore())

    private fun EngineRegistry.shownIds() = shown.value.map { it.id }

    @Test
    fun `without several only the first paired is shown, by addedAt, and the rest stay paired`() {
        val registry = registry(a, b, c)
        assertEquals(listOf("b"), registry.shownIds())
        assertEquals(listOf("a", "b", "c"), registry.engines.value.map { it.id })
    }

    @Test
    fun `a tie on addedAt goes to the first stored`() {
        val registry = registry(a.copy(addedAt = 5), c.copy(addedAt = 5))
        assertEquals(listOf("a"), registry.shownIds())
    }

    @Test
    fun `several allowed shows every engine at once, and taking it back hides them again untouched`() {
        val registry = registry(a, b, c)
        registry.allowSeveral(true)
        assertEquals(listOf("a", "b", "c"), registry.shownIds())
        registry.allowSeveral(false)
        assertEquals(listOf("b"), registry.shownIds())
        assertEquals(listOf(a, b, c), registry.engines.value)
    }

    @Test
    fun `hidden is every pairing shown leaves out, in their order, and empty while several are allowed`() = runBlocking<Unit> {
        val registry = registry(a, b, c)
        assertEquals(listOf("a", "c"), registry.hidden.value.map { it.id })
        registry.allowSeveral(true)
        assertEquals(emptyList(), registry.hidden.value)
        registry.allowSeveral(false)
        registry.remove("a")
        assertEquals(listOf("c"), registry.hidden.value.map { it.id })
    }

    @Test
    fun `removing the shown engine shows the next one kept`() = runBlocking<Unit> {
        val registry = registry(a, b, c)
        registry.remove("b")
        assertEquals(listOf("c"), registry.shownIds())
        registry.remove("c")
        assertEquals(listOf("a"), registry.shownIds())
        registry.remove("a")
        assertEquals(emptyList(), registry.shownIds())
    }

    @Test
    fun `pairing again keeps the first addedAt, so the shown engine stays the shown one`() = runBlocking<Unit> {
        val registry = registry(b, c)
        registry.upsert(b.copy(routes = DirectRoutes.link(listOf("10.0.0.9"), b.port), addedAt = 9_000))
        assertEquals(listOf("b"), registry.shownIds())
        assertEquals("10.0.0.9", registry.shown.value.single().localHost)
    }

    @Test
    fun `pairing is admitted for the first engine, the one shown, or any while several are allowed`() {
        val empty = registry()
        assertTrue(empty.admits(a.spkiSha256), "the first engine")

        val one = registry(b)
        assertTrue(one.admits(b.spkiSha256), "the shown engine, again")
        assertFalse(one.admits(a.spkiSha256), "another engine without several")

        val hiddenToo = registry(b, c)
        assertFalse(hiddenToo.admits(c.spkiSha256), "a hidden engine stays hidden: pairing it again shows nothing")

        one.allowSeveral(true)
        assertTrue(one.admits(a.spkiSha256))
    }
}
