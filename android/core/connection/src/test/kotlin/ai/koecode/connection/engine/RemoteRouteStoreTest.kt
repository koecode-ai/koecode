// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.SoftwareSecretCipher
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.testing.tailcatAddress
import java.io.File
import java.nio.file.Files
import java.util.Base64
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking

/** The remote route of a paired engine: kept sealed in the file, one node key per engine, gone with it. */
class RemoteRouteStoreTest {
    private val dir: File = Files.createTempDirectory("engines").toFile()
    private val file = File(dir, JsonFilePairedEngineStore.FILE_NAME)
    private val cipher = SoftwareSecretCipher()
    private val logs = CopyOnWriteArrayList<String>()
    private val logger = ConnectionLogger { event, fields -> logs += "$event $fields" }

    @AfterTest
    fun tearDown() {
        dir.deleteRecursively()
    }

    private fun store(secrets: SecretCipher? = cipher) = JsonFilePairedEngineStore(file, secrets, logger)

    private fun registry(store: PairedEngineStore = store()) = EngineRegistry(store, InMemoryIdentityStore(), logger, Dispatchers.Unconfined)

    private fun secretsOf(route: RemoteRoute): List<String> = listOfNotNull(
        route.tailcat?.drop(2)?.take(16),
        route.nodeKey?.privateKey?.rawValue?.let { Base64.getEncoder().encodeToString(it) },
        route.nodeKey?.privateKey?.rawValue?.joinToString("") { "%02x".format(it) },
    )

    @Test
    fun `the address and the node key are written only sealed, and read back`() {
        val route = RemoteRoute(tailcatAddress(), NodeKey.generate())
        val engine = pairedEngine().copy(remote = route)
        store().save(listOf(engine))

        val text = file.readText()
        secretsOf(route).forEach { assertFalse(text.contains(it), "A secret is in clear in the file") }
        assertTrue(text.contains("\"remote\""))
        assertEquals(listOf(engine), store().load())
        assertEquals(route, store().load().single().remote)
        // Nothing of it in the logs or the engine's text either.
        secretsOf(route).forEach { secret ->
            assertFalse(logs.any { it.contains(secret) })
            assertFalse(engine.toString().contains(secret))
        }
    }

    @Test
    fun `an engine with only a Tailcat address is kept`() {
        val engine = pairedEngine(localHost = null, remote = RemoteRoute(tailcatAddress(), NodeKey.generate()))
        store().save(listOf(engine))
        assertEquals(listOf(engine), store().load())
        assertEquals(emptyList(), engine.routes.snapshot())
    }

    @Test
    fun `a version 1 file of an older app reads as before`() {
        file.writeText(
            """{"version":1,"engines":[{"id":"e1","name":"dev-box","localHost":"192.168.1.10","remoteHost":null,""" +
                """"port":8765,"spkiPin":"${"ab".repeat(32)}","deviceId":"d1","addedAt":1000,"lastConnectedAt":2000}]}""",
        )
        val engines = store().load()
        assertEquals(1, engines.size)
        assertEquals("192.168.1.10", engines.single().localHost)
        assertNull(engines.single().remote)
        assertEquals(2000, engines.single().lastConnectedAt)
        store().save(engines)
        assertTrue(Regex("\"version\"\\s*:\\s*2\\b").containsMatchIn(file.readText()))
    }

    @Test
    fun `a route that cannot be opened leaves the engine without it`() {
        val withHost = pairedEngine(id = "e1").copy(remote = RemoteRoute(tailcatAddress(), NodeKey.generate()))
        val onlyTailcat = pairedEngine(id = "e2", pin = "cd".repeat(32), localHost = null, remote = RemoteRoute(tailcatAddress(), null))
        store().save(listOf(withHost, onlyTailcat))
        cipher.lose()

        val engines = store().load()
        assertEquals(listOf(withHost.copy(remote = null), onlyTailcat.copy(remote = null)), engines)
        assertTrue(logs.any { it.startsWith("engine_store_remote_unreadable") })
    }

    @Test
    fun `a changed sealed route or a missing cipher never breaks the engine`() {
        store().save(listOf(pairedEngine().copy(remote = RemoteRoute(tailcatAddress(), null))))
        val tampered = file.readText().replace(Regex("\"remote\"\\s*:\\s*\"([A-Za-z0-9+/]{8})")) { "\"remote\":\"AAAAAAAA" }
        file.writeText(tampered)
        assertNull(store().load().single().remote)
        assertNull(store(secrets = null).load().single().remote)
        file.writeText(file.readText().replace(Regex("\"remote\"\\s*:\\s*\"[^\"]*\""), "\"remote\":\"%%%\""))
        assertNull(store().load().single().remote)
        file.writeText(file.readText().replace(Regex("\"remote\"\\s*:\\s*\"[^\"]*\""), "\"remote\":42"))
        assertEquals(1, store().load().size)
    }

    @Test
    fun `without a cipher the secrets are never written`() {
        val route = RemoteRoute(tailcatAddress(), NodeKey.generate())
        kotlin.test.assertFailsWith<java.io.IOException> { store(secrets = null).save(listOf(pairedEngine().copy(remote = route))) }
        assertFalse(file.exists())
    }

    @Test
    fun `one node key per engine, the same over reconnections and restarts`() = runBlocking {
        val registry = registry()
        registry.upsert(pairedEngine(id = "e1"))
        registry.upsert(pairedEngine(id = "e2", pin = "cd".repeat(32)))
        val key = assertNotNull(registry.nodeKey("e1"))
        repeat(20) { assertSame(key, registry.nodeKey("e1")) }
        assertEquals(key, registry().nodeKey("e1"))
        assertFalse(key == registry.nodeKey("e2"))
        assertNull(registry.nodeKey("unknown"))
    }

    @Test
    fun `the address is stored, replaced and cleared, keeping the node key`() = runBlocking {
        val registry = registry()
        registry.upsert(pairedEngine())
        val key = registry.nodeKey("engine-1")
        val first = tailcatAddress()
        assertEquals(first, registry.setTailcat("engine-1", first)?.tailcat)
        val second = tailcatAddress()
        assertEquals(second, registry.setTailcat("engine-1", second)?.tailcat)
        assertEquals(second, registry().get("engine-1")?.tailcat)
        assertNull(registry.setTailcat("engine-1", null)?.tailcat)
        assertEquals(key, registry().get("engine-1")?.remote?.nodeKey)
    }

    @Test
    fun `pairing again keeps the node key and takes the new address`() = runBlocking {
        val registry = registry()
        registry.upsert(pairedEngine())
        val key = registry.nodeKey("engine-1")
        val address = tailcatAddress()
        val stored = registry.upsert(pairedEngine().copy(remote = RemoteRoute(address, null)))
        assertEquals(address, stored.tailcat)
        assertEquals(key, stored.remote?.nodeKey)
    }

    @Test
    fun `unpairing or a revocation deletes the address and the node key`() = runBlocking {
        val registry = registry()
        registry.upsert(pairedEngine(id = "e1").copy(remote = RemoteRoute(tailcatAddress(), NodeKey.generate())))
        val other = registry.upsert(pairedEngine(id = "e2", pin = "cd".repeat(32)).copy(remote = RemoteRoute(tailcatAddress(), NodeKey.generate())))
        val e1Secrets = secretsOf(registry.get("e1")!!.remote!!)
        val sealedBefore = file.readText()

        val removed = async(start = CoroutineStart.UNDISPATCHED) { registry.removed.first() }
        assertTrue(registry.remove("e1", ConnectionError.Unpaired("revoked")))
        assertNull(removed.await().engine.remote)
        val text = file.readText()
        e1Secrets.forEach { assertFalse(text.contains(it)) }
        assertFalse(text.contains("\"e1\""))
        assertTrue(sealedBefore.length > text.length)
        // The other engine keeps its own.
        assertEquals(other.remote, registry().get("e2")?.remote)
        // A new pairing of the same engine makes a new key: the old one is gone.
        registry.upsert(pairedEngine(id = "e1"))
        assertNull(registry.get("e1")?.remote)

        assertTrue(registry.remove("e2"))
        assertFalse(Regex("\"remote\"\\s*:\\s*\"").containsMatchIn(file.readText()))
    }
}
