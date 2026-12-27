// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.SoftwareSecretCipher
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.testing.tailcatAddress
import ai.koecode.koewire.DirectAddress
import ai.koecode.koewire.DirectAddressKind
import ai.koecode.koewire.EngineColor
import java.io.IOException
import java.nio.file.Files
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking

class EngineRegistryMigrationTest {
    private val dir = Files.createTempDirectory("paired").toFile()
    private val file = dir.resolve(JsonFilePairedEngineStore.FILE_NAME)
    private val backup = dir.resolve("${file.name}.corrupt")
    private val identity = InMemoryIdentityStore().also { it.getOrCreate() }
    private val cipher = SoftwareSecretCipher()
    private val pin = "12".repeat(32)
    private val other = "34".repeat(32)

    @AfterTest
    fun cleanUp() {
        dir.deleteRecursively()
    }

    private fun open(key: SecretCipher = cipher) = EngineRegistry(JsonFilePairedEngineStore(file, key), identity)

    private fun legacy(remote: String = "Mine.Example", extra: String = ""): String =
        """{"version":1,"engines":[{"id":"a","deviceId":"device","name":"A","color":"brown",
            "localHost":"old.ts.net","remoteHost":"$remote","port":7711,"spkiPin":"$pin",
            "addedAt":12,"lastConnectedAt":17}$extra]}"""

    private fun address(host: String, port: Long = 8811) = DirectAddress(DirectAddressKind.Additional, host, port)

    @Test
    fun migrationPreservesNeighboursSecretsAndHiddenOrder() = runBlocking<Unit> {
        val secret = RemoteRoute(tailcatAddress(), NodeKey.generate())
        JsonFilePairedEngineStore(file, cipher).save(listOf(pairedEngine(remote = secret)))
        val sealed = file.readText().substringAfter("\"remote\":\"").substringBefore('"')
        val original = legacy(extra = """,
            {"id":"bad","name":"B","port":1,"addedAt":1,"spkiPin":"${"z".repeat(64)}"},
            {"id":"t","name":"Tunnel","remote":"$sealed","port":7132,"addedAt":20,"spkiPin":"$other"}""")
        file.writeText(original)
        val first = open()
        val migrated = file.readText()
        assertEquals(original, backup.readText())
        assertFalse(migrated.contains(secret.tailcat!!))
        assertEquals(listOf("a", "t"), first.engines.value.map { it.id })
        val a = first.shown.value.single()
        assertEquals("device", a.deviceId)
        assertEquals(EngineColor.Brown, a.color)
        assertEquals(12L, a.addedAt)
        assertEquals(17L, a.lastConnectedAt)
        assertEquals(pin, a.spkiPin)
        assertEquals(listOf(DirectRoute("old.ts.net", 7711), DirectRoute("Mine.Example", 7711)), a.routes.snapshot())
        val tunnel = first.hidden.value.single()
        assertEquals(7132, tunnel.port)
        assertEquals(secret, tunnel.remote)
        assertTrue(tunnel.routes.snapshot().isEmpty())
        repeat(2) {
            assertEquals(first.engines.value, open().engines.value)
            assertEquals(migrated, file.readText())
        }
        first.replaceAddresses("a", other, emptyList())
        first.replaceAddresses("a", pin, null)
        first.replaceAddresses("a", pin, listOf(address("good"), address("bad host")))
        first.replaceAddresses("a", pin, listOf(address("good", Long.MAX_VALUE)))
        first.replaceAddresses("a", pin, List(9) { address("good") })
        assertEquals(a, open().get("a"))
        open().replaceAddresses("a", pin, emptyList())
        val after = open()
        assertEquals(listOf(DirectRoute("Mine.Example", 7711)), after.get("a")!!.routes.snapshot())
        assertEquals(tunnel, after.get("t"))
        after.setRemoteHost("a", null)
        open().replaceAddresses("a", pin, emptyList())
        assertTrue(open().get("a")!!.routes.snapshot().isEmpty())
        assertEquals(1, identity.created)
    }

    @Test
    fun hostPresenceIgnoresPortAndLaterWithdrawalNeverPromotes() = runBlocking<Unit> {
        file.writeText(legacy("personal.ts.net"))
        val first = listOf(address("PERSONAL.ts.net."), address("personal.ts.net"), address("personal.ts.net", 9911))
        open().replaceAddresses("a", pin, first)
        val stored = open().get("a")!!.routes
        assertNull(stored.additional)
        assertNull(stored.candidate)
        assertEquals(listOf(8811, 9911), stored.snapshot().map { it.port })
        open().replaceAddresses("a", pin, emptyList())
        assertTrue(open().get("a")!!.routes.snapshot().isEmpty())

        file.writeText(legacy("personal.ts.net"))
        open().replaceAddresses("a", pin, emptyList())
        assertEquals(DirectRoute("personal.ts.net", 7711), open().get("a")!!.routes.additional)
    }

    @Test
    fun explicitEditsOverridePromotionWithoutEditingAnnouncements() = runBlocking<Unit> {
        for (edit in listOf(null, "app.example")) {
            file.writeText(legacy())
            open().setRemoteHost("a", edit)
            open().replaceAddresses("a", pin, emptyList())
            assertEquals(edit, open().get("a")!!.remoteHost)
        }
        val listing = listOf(
            address("APP.example", 7711), address("app.example", 7711),
            DirectAddress(DirectAddressKind.Ip, "2001:db8::1", 80), address("2001:0db8:0:0:0:0:0:1", 80),
        )
        open().replaceAddresses("a", pin, listing)
        val routes = open().get("a")!!.routes
        assertEquals(listing.map { it.kind }, routes.rows.map { it.kind })
        assertEquals(listOf("APP.example", "2001:db8::1"), routes.snapshot().map { it.host })
        open().setRemoteHost("a", null)
        assertEquals(routes.rows, open().get("a")!!.routes.rows)
        open().setRemoteHost("a", "[2001:db8::2]:9999")
        assertEquals(DirectRoute("2001:db8::2", 9999), open().get("a")!!.routes.additional)
        assertEquals(null, DirectRoutes.additional("https://desk.example", 8765))
        assertEquals(null, DirectRoutes.additional("desk.example:99999", 8765))
        open().setRemoteHost("a", "changed.example:9999")
        assertEquals(routes.rows, open().get("a")!!.routes.rows)
        open().replaceAddresses("a", pin, emptyList())
        assertEquals(listOf(DirectRoute("changed.example", 9999)), open().get("a")!!.routes.snapshot())
    }

    @Test
    fun failedBackupOrCommitLeavesOriginalAndMemoryUnchanged() = runBlocking<Unit> {
        val original = legacy(extra = ",42")
        file.writeText(original)
        backup.writeText("previous recovery")
        val registry = open()
        assertEquals(original, file.readText())
        assertFailsWith<IOException> { registry.replaceAddresses("a", pin, emptyList()) }
        assertEquals("previous recovery", backup.readText())
        assertEquals(original, file.readText())
        assertEquals(RouteSource.Legacy, registry.get("a")!!.routes.source)
        backup.delete()
        open()
        val before = file.readText()
        val stage = dir.resolve("${file.name}.tmp")
        stage.mkdir()
        assertFailsWith<IOException> { open().replaceAddresses("a", pin, emptyList()) }
        assertEquals(before, file.readText())
        stage.delete()
        open().replaceAddresses("a", pin, emptyList())
        assertEquals(RouteSource.Engine, open().get("a")!!.routes.source)
    }

    @Test
    fun missingKeyDoesNotEraseCiphertextOnMetadataWrites() = runBlocking<Unit> {
        val route = RemoteRoute(tailcatAddress(), NodeKey.generate())
        open().upsert(pairedEngine(id = "a", remote = route))
        val locked = open(SoftwareSecretCipher())
        assertNull(locked.get("a")!!.remote)
        locked.rename("a", "New", null)
        assertEquals(route, open().get("a")!!.remote)
    }

    @Test
    fun futureEntryVersionIsNeverDowngraded() = runBlocking<Unit> {
        val registry = open()
        registry.upsert(pairedEngine(id = "a", pin = pin))
        registry.upsert(pairedEngine(id = "b", pin = other))
        val newer = file.readText().replaceFirst(""""version":1""", """"version":77""")
        file.writeText(newer)
        val current = open()
        assertEquals(listOf("b"), current.engines.value.map { it.id })
        assertFailsWith<IOException> { current.remove("b") }
        assertEquals(newer, file.readText())
        assertTrue(identity.exists())
    }

    @Test
    fun truncatedRegistryStaysRecoverableAfterASecondLaunchAndPairing() = runBlocking<Unit> {
        val truncated = legacy().dropLast(4)
        file.writeText(truncated)
        repeat(2) {
            assertTrue(open().engines.value.isEmpty())
            assertEquals(truncated, file.readText())
        }
        open().upsert(pairedEngine(id = "new"))
        assertEquals("new", open().engines.value.single().id)
        assertEquals(truncated, backup.readText())
        open().remove("new")
        assertTrue(identity.exists())
    }
}
