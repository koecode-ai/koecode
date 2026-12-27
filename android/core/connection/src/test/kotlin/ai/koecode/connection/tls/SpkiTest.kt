// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tls

import ai.koecode.connection.identity.IdentityDefaults
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.testing.SoftwareIdentity
import java.util.Base64
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

class SpkiTest {
    private val identity = SoftwareIdentity.generate("Pixel")
    private val pin = Spki.sha256(identity.certificate)

    @Test
    fun pinsAreReadAsHexOrBase64() {
        assertEquals(32, pin.size)
        assertContentEquals(pin, Spki.parsePin(pin.toHex()))
        assertContentEquals(pin, Spki.parsePin(pin.toHex().uppercase()))
        assertContentEquals(pin, Spki.parsePin(Base64.getUrlEncoder().withoutPadding().encodeToString(pin)))
        assertContentEquals(pin, Spki.parsePin(Base64.getEncoder().encodeToString(pin)))
        assertNull(Spki.parsePin("q1w2e3r4t5y6u7i8o9p0"))
        assertNull(Spki.parsePin(""))
    }

    @Test
    fun theShortFingerprintIsTheFirstEightBytes() {
        val short = Spki.shortFingerprint(pin)
        assertEquals(19, short.length)
        assertEquals(pin.copyOf(8).toHex().uppercase(), short.replace(" ", ""))
    }

    @Test
    fun aPinHas32Bytes() {
        assertFailsWith<IllegalArgumentException> { ServerTrustPolicy.Pinned(ByteArray(16)) }
    }

    @Test
    fun theSoftwareIdentityLooksLikeTheKeystoreOne() {
        val cert = identity.certificate
        assertEquals("CN=${IdentityDefaults.commonName("Pixel")}", cert.subjectX500Principal.name)
        assertEquals(cert.subjectX500Principal, cert.issuerX500Principal)
        assertEquals("EC", cert.publicKey.algorithm)
        val days = (cert.notAfter.time - cert.notBefore.time) / 86_400_000
        assertTrue(days in IdentityDefaults.VALIDITY_DAYS - 1..IdentityDefaults.VALIDITY_DAYS + 1)
    }

    @Test
    fun theIdentityStoreKeepsOneIdentity() {
        val store = InMemoryIdentityStore()
        val first = store.getOrCreate()
        assertSame(first, store.getOrCreate())
        assertEquals(1, store.created)
    }
}
