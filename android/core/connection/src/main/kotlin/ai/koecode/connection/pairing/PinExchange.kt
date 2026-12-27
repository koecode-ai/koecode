// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.pairing

import java.security.MessageDigest
import java.security.SecureRandom

/**
 * The KoeWire PIN exchange (`koecode-p4-pin/1`, `engine/internal/pairing/pin.go`, engine/docs/protocol.md «Pairing»): CPace
 * with `PRS` = the PIN's six ASCII digits, `CI` = the SHA-256 of the two TLS certificates as each side
 * sees them ([channelId]), empty `ADa`/`ADb`, then key confirmation with HMAC-SHA-512. A machine in the
 * middle sees other certificates than each end, so the two sides derive different generators and the
 * confirmation fails, even with the right PIN.
 *
 * - [Initiator], the app (A): `pairing.pin_exchange {sid, share}` → [Initiator.confirm] with the engine's
 *   share gives `Ta` for `pairing.pin_confirm`; [Initiator.verify] checks the engine's `Tb`.
 * - [Responder], the engine (B), for the test doubles: built from the client's `sid` and share;
 *   [Responder.verify] checks `Ta` and gives `Tb`.
 *
 * Nothing secret (the PIN, the scalars, `K`, `ISK`, `mac_key`) leaves these classes nor appears in their
 * `toString`; each party is used once and wiped after.
 */
object PinExchange {
    /** The protocol label at the start of [channelId]. */
    const val PROTOCOL = "koecode-p4-pin/1"
    const val SID_SIZE = 16
    const val SHARE_SIZE = CPace.FIELD_SIZE
    const val CONFIRMATION_SIZE = 64

    /** `CI = lv_cat("koecode-p4-pin/1", SHA-256(server certificate DER), SHA-256(client certificate DER))`. */
    fun channelId(serverCertificateDer: ByteArray, clientCertificateDer: ByteArray): ByteArray =
        CPace.lvCat(PROTOCOL.toByteArray(Charsets.US_ASCII), CPace.sha256(serverCertificateDer), CPace.sha256(clientCertificateDer))

    /** A share the other side cannot use: wrong length, or of low order (`K` would be the neutral element). */
    class InvalidShareException(message: String) : Exception(message)

    /** What both parties keep: once [derive]d, the secrets of the confirmation. */
    sealed class Party(pin: String, ci: ByteArray, internal val sid: ByteArray, private var y: ByteArray?) {
        private var g: ByteArray? = CPace.calculateGenerator(pin.toByteArray(Charsets.US_ASCII), ci, sid)

        /** This party's share, `Ya` or `Yb`. */
        val share: ByteArray = CPace.scalarMultVfy(y!!, g!!) ?: throw InvalidShareException("own share is the neutral element")

        internal var k: ByteArray? = null
        internal var isk: ByteArray? = null
        internal var macKey: ByteArray? = null
        protected var own: ByteArray? = null
        protected var peer: ByteArray? = null

        /** Whether the party was used (confirmed and checked, or abandoned): it is then wiped. */
        var used = false
            private set

        protected fun derive(ya: ByteArray, yb: ByteArray, peerShare: ByteArray) {
            val k = CPace.scalarMultVfy(y!!, peerShare) ?: throw InvalidShareException("low-order share")
            this.k = k
            val isk = CPace.isk(sid, k, ya, ByteArray(0), yb, ByteArray(0))
            this.isk = isk
            val macKey = CPace.macKey(sid, isk)
            this.macKey = macKey
            own = CPace.tag(macKey, share)
            peer = CPace.tag(macKey, peerShare)
        }

        /** Checks [received] against the tag expected from the other side, in constant time. */
        protected fun matchesPeer(received: ByteArray): Boolean = peer?.let { MessageDigest.isEqual(it, received) } ?: false

        protected fun wipe() {
            listOfNotNull(y, g, k, isk, macKey).forEach { it.fill(0) }
            y = null
            g = null
            k = null
            isk = null
            macKey = null
            used = true
        }

        override fun toString(): String = "${this::class.simpleName}(…)"
    }

    /** The app's side (A). */
    class Initiator private constructor(pin: String, ci: ByteArray, sid: ByteArray, y: ByteArray) : Party(pin, ci, sid, y) {
        /** A fresh exchange for [pin] on the connection whose certificates are these (DER, as seen in TLS). */
        constructor(pin: String, serverCertificateDer: ByteArray, clientCertificateDer: ByteArray, random: SecureRandom = SecureRandom()) :
            this(pin, channelId(serverCertificateDer, clientCertificateDer), random.bytes(SID_SIZE), random.bytes(CPace.FIELD_SIZE))

        /** The session id this side chose: `pairing.pin_exchange.sid`. */
        val sessionId: ByteArray get() = sid.copyOf()

        /**
         * The confirmation `Ta` for the engine's share `Yb` (`pairing.pin_exchange`'s result). Throws
         * [InvalidShareException] for an unusable share (the exchange is then abandoned), and
         * [IllegalStateException] when called twice.
         */
        fun confirm(engineShare: ByteArray): ByteArray {
            check(!used && own == null) { "PIN exchange already used" }
            try {
                if (engineShare.size != SHARE_SIZE) throw InvalidShareException("share of ${engineShare.size} bytes")
                derive(share, engineShare, engineShare)
            } catch (e: InvalidShareException) {
                wipe()
                throw e
            }
            return own!!.copyOf()
        }

        /** Whether [engineConfirmation] is the `Tb` this exchange expects. Once only: the party is wiped after. */
        fun verify(engineConfirmation: ByteArray): Boolean {
            check(!used && peer != null) { "PIN exchange not confirmed, or already used" }
            val ok = matchesPeer(engineConfirmation)
            wipe()
            return ok
        }

        /** Abandons the exchange (a call failed, or was cancelled): its secrets are wiped. */
        fun abandon() {
            if (!used) wipe()
        }

        internal companion object {
            /** With a given `CI`, `sid` and scalar: the shared vectors. */
            fun of(pin: String, ci: ByteArray, sid: ByteArray, y: ByteArray) = Initiator(pin, ci, sid, y)
        }
    }

    /** The engine's side (B), for the fake engines and the tests. */
    class Responder private constructor(pin: String, ci: ByteArray, sid: ByteArray, clientShare: ByteArray, y: ByteArray) :
        Party(pin, ci, checkedSid(sid), y) {
        /**
         * The engine's answer to `pairing.pin_exchange {sid, share}` for [pin], on the connection whose
         * certificates are these (DER, as the engine sees them). Throws [InvalidShareException] for a
         * wrong `sid` or an unusable share.
         */
        constructor(
            pin: String,
            serverCertificateDer: ByteArray,
            clientCertificateDer: ByteArray,
            sid: ByteArray,
            clientShare: ByteArray,
            random: SecureRandom = SecureRandom(),
        ) : this(pin, channelId(serverCertificateDer, clientCertificateDer), sid, checkedShare(clientShare), random.bytes(CPace.FIELD_SIZE))

        init {
            derive(clientShare, share, clientShare)
        }

        /** `Tb` when [clientConfirmation] is the `Ta` expected; null otherwise (`invalid_credentials`). Once only. */
        fun verify(clientConfirmation: ByteArray): ByteArray? {
            check(!used) { "PIN exchange already used" }
            val ok = matchesPeer(clientConfirmation)
            val tb = own!!.copyOf()
            wipe()
            return if (ok) tb else null
        }

        internal companion object {
            /** With a given `CI` and scalar: the shared vectors. */
            fun of(pin: String, ci: ByteArray, sid: ByteArray, clientShare: ByteArray, y: ByteArray) = Responder(pin, ci, sid, clientShare, y)
        }
    }

    private fun checkedSid(sid: ByteArray): ByteArray {
        if (sid.size != SID_SIZE) throw InvalidShareException("sid of ${sid.size} bytes")
        return sid
    }

    /** `CheckShare`: a share of the right length whose product with a scalar is not the neutral element. */
    private fun checkedShare(share: ByteArray): ByteArray {
        if (share.size != SHARE_SIZE) throw InvalidShareException("share of ${share.size} bytes")
        val probe = ByteArray(CPace.FIELD_SIZE).also { it[0] = 1 }
        CPace.scalarMultVfy(probe, share) ?: throw InvalidShareException("low-order share")
        return share
    }

    private fun SecureRandom.bytes(n: Int): ByteArray = ByteArray(n).also { nextBytes(it) }
}
