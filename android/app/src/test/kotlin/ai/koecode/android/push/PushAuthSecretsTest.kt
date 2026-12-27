// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import java.io.File
import java.io.IOException
import java.nio.file.Files
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** The engines' auth secrets on disk: one each, kept, forgotten, reconciled, and never sent unsaved. */
class PushAuthSecretsTest {
    private val folder: File = Files.createTempDirectory("push-auths").toFile()
    private val file = File(folder, "auths.json")

    @Test
    fun `each engine gets its own secret, kept across a reload`() {
        val secrets = PushAuthSecrets(file)
        val e1 = secrets.of("e1")
        val e2 = secrets.of("e2")
        assertEquals(16, e1.size)
        assertFalse(e1.contentEquals(e2))
        assertArrayEquals(e1, secrets.of("e1"))
        assertArrayEquals(e1, PushAuthSecrets(file).of("e1"))
    }

    @Test
    fun `forgetting and reconciling with the registry persist`() {
        val secrets = PushAuthSecrets(file)
        secrets.of("e1")
        secrets.of("e2")
        secrets.of("e3")
        secrets.forget("e1")
        assertEquals(setOf("e2", "e3"), PushAuthSecrets(file).all().keys)
        secrets.retain(setOf("e3", "e9"))
        assertEquals(setOf("e3"), PushAuthSecrets(file).all().keys)
    }

    @Test
    fun `an unreadable file starts from nothing, and a wrong entry is left out`() {
        file.writeText("not json")
        assertEquals(emptyMap<String, ByteArray>(), PushAuthSecrets(file).all())
        val good = PushKeys.base64Url(ByteArray(16) { 1 })
        file.writeText("""{"version": 1, "auths": {"e1": "$good", "short": "AAAA", "bad": "!!"}}""")
        assertEquals(setOf("e1"), PushAuthSecrets(file).all().keys)
    }

    @Test
    fun `a secret that cannot be saved is never handed out`() {
        // A folder that cannot be written: the save fails.
        val blocked = File(folder, "blocked").also { it.mkdirs() }
        val secrets = PushAuthSecrets(File(blocked, "auths.json"))
        assertTrue(blocked.setWritable(false))
        try {
            secrets.of("e1")
            fail("the secret was handed out unsaved")
        } catch (_: IOException) {
        } finally {
            blocked.setWritable(true)
        }
        assertTrue(secrets.all().isEmpty())
    }
}
