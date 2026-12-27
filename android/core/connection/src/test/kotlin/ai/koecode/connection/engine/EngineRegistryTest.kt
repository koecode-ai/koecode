// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.identity.ClientIdentityStore
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.koewire.EngineColor
import java.io.File
import java.nio.file.Files
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest

/** The registry of paired engines and its JSON file. */
class EngineRegistryTest {
    private val dir: File = Files.createTempDirectory("engines").toFile()

    @AfterTest
    fun cleanUp() {
        dir.deleteRecursively()
    }

    @Test
    fun `pairing a host again updates it without duplicating it`() = runBlocking<Unit> {
        val registry = EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore())
        registry.upsert(pairedEngine(addedAt = 1_000))
        registry.setRemoteHost("engine-1", "dev-box.tailnet.ts.net")
        val again = registry.upsert(pairedEngine(addedAt = 9_000, localHost = "10.0.0.7").copy(deviceId = "device-2"))
        assertEquals(1, registry.engines.value.size)
        assertEquals(1_000, again.addedAt, "keeps when it was first added")
        assertEquals("10.0.0.7", again.localHost)
        assertEquals("device-2", again.deviceId)
        assertEquals("dev-box.tailnet.ts.net", again.remoteHost, "keeps the remote host typed by hand")
    }

    @Test
    fun `the same pinned server under another id is the same host`() = runBlocking<Unit> {
        val registry = EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore())
        registry.upsert(pairedEngine(id = "old-id"))
        registry.upsert(pairedEngine(id = "new-id"))
        assertEquals(listOf("new-id"), registry.engines.value.map { it.id })
    }

    @Test
    fun `unpairing is per host, and the identity goes only with the last one`() = runBlocking<Unit> {
        val identity = InMemoryIdentityStore()
        identity.getOrCreate()
        val registry = EngineRegistry(InMemoryPairedEngineStore(), identity)
        registry.upsert(pairedEngine(id = "engine", pin = "01".repeat(32)))
        registry.upsert(pairedEngine(id = "other", pin = "02".repeat(32)))

        assertTrue(registry.remove("other", ConnectionError.Unpaired("forgotten")))
        assertEquals(listOf("engine"), registry.engines.value.map { it.id })
        assertTrue(identity.exists(), "another host still knows the identity")

        assertFalse(registry.remove("other"), "already gone")
        assertTrue(registry.remove("engine", ConnectionError.Unpaired("revoked")))
        assertFalse(identity.exists(), "deleted with the last host")
        assertEquals(1, identity.created, "never regenerated meanwhile")
    }

    @Test
    fun `the identity stays while a pairing is under way`() = runBlocking<Unit> {
        val identity = InMemoryIdentityStore()
        identity.getOrCreate()
        val registry = EngineRegistry(InMemoryPairedEngineStore(), identity)
        registry.upsert(pairedEngine())
        registry.beginPairing().use {
            registry.remove("engine-1")
            assertTrue(identity.exists())
        }
    }

    @Test
    fun `a pairing that starts while the last host is removed waits for the identity's deletion`() = runBlocking<Unit> {
        // It must not take the identity that the removal is about to delete.
        val deleting = CountDownLatch(1)
        val release = CountDownLatch(1)
        val identity = object : ClientIdentityStore by InMemoryIdentityStore() {
            override fun delete() {
                deleting.countDown()
                release.await()
            }
        }
        val registry = EngineRegistry(InMemoryPairedEngineStore(), identity)
        registry.upsert(pairedEngine())
        val removal = thread { runBlocking { registry.remove("engine-1") } }
        assertTrue(deleting.await(5, TimeUnit.SECONDS))
        val began = AtomicBoolean(false)
        val pairing = thread { registry.beginPairing().use { began.set(true) } }
        Thread.sleep(200)
        assertFalse(began.get(), "the pairing began while the identity was being deleted")
        release.countDown()
        removal.join(5_000)
        pairing.join(5_000)
        assertTrue(began.get())
    }

    @Test
    fun `the file is written on the registry's I-O dispatcher, never on the caller's thread`() = runBlocking<Unit> {
        val io = Executors.newSingleThreadExecutor { Thread(it, "registry-io") }
        try {
            val writers = mutableListOf<String>()
            val store = object : PairedEngineStore by InMemoryPairedEngineStore() {
                override fun save(engines: List<PairedEngine>) {
                    writers += Thread.currentThread().name
                }
            }
            val registry = EngineRegistry(store, InMemoryIdentityStore(), io = io.asCoroutineDispatcher())
            registry.upsert(pairedEngine())
            registry.markConnected("engine-1", at = 5_000)
            registry.remove("engine-1")
            assertEquals(listOf(true, true, true), writers.map { it.startsWith("registry-io") }, writers.toString())
        } finally {
            io.shutdown()
        }
    }

    @Test
    fun `removals are published with their reason`() = runTest {
        val registry = EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore())
        registry.upsert(pairedEngine())
        val seen = mutableListOf<EngineRemoved>()
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) { registry.removed.collect { seen += it } }
        val reason = ConnectionError.Unpaired("revoked")
        registry.remove("engine-1", reason)
        assertEquals("engine-1", seen.single().engine.id)
        assertEquals(reason, seen.single().reason)
    }

    @Test
    fun `engine renamed keeps the new name, and a blank one keeps the old`() = runBlocking<Unit> {
        val registry = EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore())
        registry.upsert(pairedEngine())
        registry.rename("engine-1", "Studio", null)
        assertEquals("Studio", registry.engines.value.single().name)
        registry.rename("engine-1", " ", null)
        assertEquals("Studio", registry.engines.value.single().name)
    }

    @Test
    fun `the engine's colour comes with welcome, and a welcome without one or with an unknown one leaves none`() = runBlocking<Unit> {
        val registry = EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore())
        registry.upsert(pairedEngine())
        assertNull(registry.get("engine-1")?.color, "none until an engine with colours connects")

        registry.markConnected("engine-1", at = 2_000, name = "Studio", color = EngineColor.Teal)
        assertEquals(EngineColor.Teal, registry.get("engine-1")?.color)
        registry.markConnected("engine-1", at = 3_000, color = EngineColor.Pink)
        assertEquals(EngineColor.Pink, registry.get("engine-1")?.color, "the engine's own, also with no name")
        assertEquals("Studio", registry.get("engine-1")?.name)

        registry.markConnected("engine-1", at = 4_000, color = EngineColor.Unknown("crimson"))
        assertNull(registry.get("engine-1")?.color, "a colour this app does not know is none")
        registry.markConnected("engine-1", at = 5_000, color = EngineColor.Blue)
        registry.markConnected("engine-1", at = 6_000, name = "Studio")
        assertNull(registry.get("engine-1")?.color, "an engine that says no colour has none")
    }

    @Test
    fun `engine renamed changes the colour with the name, an unknown one being none`() = runBlocking<Unit> {
        val registry = EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore())
        registry.upsert(pairedEngine())
        registry.markConnected("engine-1", at = 2_000, color = EngineColor.Teal)

        registry.rename("engine-1", "dev-box", EngineColor.Orange)
        assertEquals(EngineColor.Orange, registry.get("engine-1")?.color)
        assertEquals("dev-box", registry.get("engine-1")?.name)
        registry.rename("engine-1", "Studio", EngineColor.Orange)
        assertEquals(EngineColor.Orange, registry.get("engine-1")?.color, "a new name keeps the colour the engine still says")
        registry.rename("engine-1", "Studio", EngineColor.Unknown("crimson"))
        assertNull(registry.get("engine-1")?.color)
    }

    @Test
    fun `pairing again keeps the colour when the engine gives none, and takes the one it gives`() = runBlocking<Unit> {
        val registry = EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore())
        registry.upsert(pairedEngine().copy(color = EngineColor.Indigo))
        assertEquals(EngineColor.Indigo, registry.upsert(pairedEngine()).color)
        assertEquals(EngineColor.Mint, registry.upsert(pairedEngine().copy(color = EngineColor.Mint)).color)
        assertEquals(EngineColor.Mint, registry.upsert(pairedEngine().copy(color = EngineColor.Unknown("crimson"))).color)
        assertNull(registry.upsert(pairedEngine(id = "other", pin = "02".repeat(32)).copy(color = EngineColor.Unknown("crimson"))).color)
    }

    @Test
    fun `the colour is kept in the file, so an engine offline shows its last one, and an unknown one reads as none`() = runBlocking<Unit> {
        val file = File(dir, JsonFilePairedEngineStore.FILE_NAME)
        val registry = EngineRegistry(JsonFilePairedEngineStore(file), InMemoryIdentityStore())
        registry.upsert(pairedEngine())
        registry.markConnected("engine-1", at = 5_000, color = EngineColor.Brown)
        assertTrue(Regex(""""color"\s*:\s*"brown"""").containsMatchIn(file.readText()), file.readText())

        val reloaded = EngineRegistry(JsonFilePairedEngineStore(file), InMemoryIdentityStore())
        assertEquals(EngineColor.Brown, reloaded.get("engine-1")?.color)
        reloaded.rename("engine-1", "Studio", EngineColor.Purple)
        assertEquals(EngineColor.Purple, JsonFilePairedEngineStore(file).load().single().color)

        // A newer version's colour: the engine is kept, without colour.
        file.writeText(file.readText().replace("purple", "crimson"))
        val newer = JsonFilePairedEngineStore(file).load().single()
        assertEquals("Studio", newer.name)
        assertNull(newer.color)
    }

    @Test
    fun `the JSON file keeps every field and survives a restart`() = runBlocking<Unit> {
        val file = File(dir, JsonFilePairedEngineStore.FILE_NAME)
        val registry = EngineRegistry(JsonFilePairedEngineStore(file), InMemoryIdentityStore())
        val engine = pairedEngine(remoteHost = "dev-box.tailnet.ts.net")
        registry.upsert(engine)
        registry.markConnected("engine-1", at = 5_000, name = "Dev box")

        val reloaded = EngineRegistry(JsonFilePairedEngineStore(file), InMemoryIdentityStore()).engines.value.single()
        assertEquals(engine.copy(lastConnectedAt = 5_000, name = "Dev box"), reloaded)
        val text = file.readText()
        for (field in listOf("id", "name", "routes", "rows", "port", "spkiPin", "deviceId", "addedAt", "lastConnectedAt")) {
            assertTrue("\"$field\"" in text, "$field missing in $text")
        }
        assertFalse(File(dir, "${file.name}.tmp").exists())
    }

    @Test
    fun `an unreadable file is preserved before replacement`() {
        val file = File(dir, JsonFilePairedEngineStore.FILE_NAME)
        file.writeText("{not json")
        assertEquals(emptyList(), JsonFilePairedEngineStore(file).load())
        assertTrue(file.exists())
        JsonFilePairedEngineStore(file).save(listOf(pairedEngine()))
        assertEquals("{not json", File(dir, "${file.name}.corrupt").readText())
    }

    @Test
    fun `a file from an older version keeps its engines and drops the Mac app and what cannot be read`() = runBlocking<Unit> {
        val file = File(dir, JsonFilePairedEngineStore.FILE_NAME)
        val engine = """{"id": "engine-1", "name": "Dev box", "kind": "engine", "protocol": "koewire", "localHost": "192.168.1.10",
            |"port": 4711, "spkiPin": "${"01".repeat(32)}", "deviceId": "device-1", "addedAt": 1000, "lastConnectedAt": 2000,
            |"someFutureField": {"a": 1}}""".trimMargin()
        val mac = """{"id": "mac-1", "name": "MacBook", "kind": "legacy-mac", "protocol": "legacy-p2", "localHost": "192.168.1.11",
            |"port": 9000, "spkiPin": "${"02".repeat(32)}", "addedAt": 1000}""".trimMargin()
        val withoutKind = """{"id": "engine-2", "name": "Server", "protocol": "koewire", "remoteHost": "server.ts.net",
            |"port": 4711, "spkiPin": "${"03".repeat(32)}", "addedAt": 3000}""".trimMargin()
        val badPin = """{"id": "engine-3", "name": "Broken", "kind": "engine", "protocol": "koewire", "localHost": "10.0.0.1",
            |"port": 4711, "spkiPin": "abcd", "addedAt": 1000}""".trimMargin()
        file.writeText("""{"version": 1, "engines": [$mac, $engine, 42, $badPin, $withoutKind], "extra": true}""")
        val events = mutableListOf<Pair<String, Map<String, Any?>>>()

        val registry = EngineRegistry(JsonFilePairedEngineStore(file) { event, fields -> events += event to fields }, InMemoryIdentityStore())

        assertEquals(listOf("engine-1", "engine-2"), registry.engines.value.map { it.id })
        val kept = registry.engines.value.first()
        assertEquals("Dev box", kept.name)
        assertNull(kept.color, "older files have no colour")
        assertEquals("device-1", kept.deviceId)
        assertEquals(2_000, kept.lastConnectedAt)
        assertEquals("Server", registry.engines.value.last().name)
        assertTrue(file.exists(), "the file stays where it was")
        assertTrue(File(dir, "${file.name}.corrupt").readText().contains("legacy-mac"))
        assertEquals(listOf("kind", "unreadable", "unreadable"), events.filter { it.first == "engine_store_entry_dropped" }.map { it.second["reason"] })

        registry.markConnected("engine-2", at = 4_000)
        val reloaded = JsonFilePairedEngineStore(file).load()
        assertEquals(listOf("engine-1", "engine-2"), reloaded.map { it.id }, "the next save writes only the engines")
        assertFalse("legacy-mac" in file.readText())
    }

    @Test
    fun `a destination needs a nonblank host and a pairing needs a SHA-256 pin`() = runBlocking<Unit> {
        assertFailsWith<IllegalArgumentException> { pairedEngine(localHost = null, remoteHost = " ") }
        assertFailsWith<IllegalArgumentException> { pairedEngine(pin = "abcd") }
        assertNull(EngineRegistry(InMemoryPairedEngineStore(), InMemoryIdentityStore()).setRemoteHost("nobody", "x"))
    }

    @Test
    fun `a newer registry cannot be replaced by an empty view`() {
        val file = File(dir, JsonFilePairedEngineStore.FILE_NAME)
        val newer = """{"version":99,"engines":[]}"""
        file.writeText(newer)
        val store = JsonFilePairedEngineStore(file)
        store.load()
        assertFailsWith<java.io.IOException> { store.save(listOf(pairedEngine())) }
        assertEquals(newer, file.readText())
    }
}
