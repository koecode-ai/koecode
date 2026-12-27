// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.tls.Spki
import ai.koecode.connection.transport.Endpoint
import io.tailcat.TailcatAddress
import java.net.URI
import java.net.URISyntaxException
import java.net.URLDecoder

/**
 * A pairing link, from a QR code, another app or the clipboard:
 * `koecode://pair?h=<hosts>&fp=<base64url SPKI SHA-256>&t=<one-time token>&n=<name>&tc=<Tailcat address>`.
 *
 * - `h`: the engine's addresses, comma separated, in the engine's order. All are retained
 *   at the link port. The field may
 *   be missing when the link has `tc` (an engine reachable only through its tunnel).
 * - `tc`: the engine's Tailcat address (its remote route), optional. A bearer secret: never logged or
 *   shown ([toString] hides it). One that does not parse makes the whole link invalid.
 * - `fp`: the SHA-256 of the engine's SPKI, unpadded base64url of all 32 bytes; the
 *   connection pins it from the first byte (no trust on first use).
 * - `p`: the port, 8765 when absent; `n`: the engine's name, optional.
 */
class PairingLink(
    val hosts: List<String>,
    val port: Int,
    val spkiSha256: ByteArray,
    val token: String,
    val name: String?,
    /** The engine's Tailcat address (`tc`), already checked to parse; null without remote access. */
    val tailcat: String? = null,
) {
    init {
        require(hosts.isNotEmpty() || tailcat != null) { "No host" }
        require(hosts.none { it.isBlank() }) { "Blank host" }
        Endpoint.requirePort(port)
        require(spkiSha256.size == Spki.PIN_BYTES) { "The fingerprint is not a SHA-256" }
        require(token.isNotEmpty()) { "No token" }
    }

    override fun toString(): String =
        "PairingLink(hosts=$hosts, port=$port, name=$name, token=…, tailcat=${if (tailcat != null) "…" else "none"})"

    companion object {
        const val DEFAULT_PORT: Int = 8765

        /** The longest Tailcat address taken from outside, `tc` prefix included: the engine's bound (`max_length` of the shared corpus). */
        const val MAX_TAILCAT_LENGTH: Int = 1024

        /** The link in [text], or an [IllegalArgumentException] saying what is wrong with it. */
        fun parse(text: String): PairingLink {
            val uri = try {
                URI(text.trim())
            } catch (e: URISyntaxException) {
                throw IllegalArgumentException("Not a link: ${e.message}", e)
            }
            require(uri.scheme.equals("koecode", ignoreCase = true) && uri.host.equals("pair", ignoreCase = true)) {
                "Not a koecode://pair link"
            }
            val query = (uri.rawQuery ?: "").split('&').filter { it.isNotEmpty() }.associate { part ->
                val key = part.substringBefore('=')
                val value = part.substringAfter('=', "")
                decode(key) to decode(value)
            }
            val hosts = query["h"].orEmpty().split(',').map { it.trim() }.filter { it.isNotEmpty() }
            val tailcat = query["tc"]?.trim()?.let(::checkTailcat)
            require(hosts.isNotEmpty() || tailcat != null) { "The link has no host (h)" }
            val port = query["p"]?.let { it.toIntOrNull() ?: throw IllegalArgumentException("Bad port (p): $it") } ?: DEFAULT_PORT
            // A base64 `fp` sent unencoded has its "+" read as a space by the query decoding.
            val fingerprint = query["fp"]?.replace(' ', '+')?.let(Spki::parsePin) ?: throw IllegalArgumentException("Missing or bad fingerprint (fp)")
            val token = query["t"]?.takeIf { it.isNotEmpty() } ?: throw IllegalArgumentException("The link has no token (t)")
            return PairingLink(hosts, port, fingerprint, token, query["n"]?.takeIf { it.isNotBlank() }, tailcat)
        }

        /**
         * [text] when it is a Tailcat address the client can use, else [IllegalArgumentException]; the
         * error never quotes it. The parser has its own size and nesting limits (third_party VENDORED.md).
         */
        fun checkTailcat(text: String): String {
            require(text.isNotEmpty()) { "Empty Tailcat address (tc)" }
            require(text.length <= MAX_TAILCAT_LENGTH) { "Tailcat address (tc) longer than $MAX_TAILCAT_LENGTH" }
            val address = try {
                TailcatAddress.parse(text)
            } catch (e: Exception) {
                throw IllegalArgumentException("Bad Tailcat address (tc): ${e::class.simpleName}")
            } catch (e: StackOverflowError) {
                throw IllegalArgumentException("Bad Tailcat address (tc): too deep")
            }
            // The engine refuses an all-zero server key too: no node has it, so the address leads nowhere.
            require(address.serverPublicKey.rawValue.any { it != 0.toByte() }) { "Bad Tailcat address (tc): no server key" }
            return text
        }

        /** The link in [text], or null when it is not a valid pairing link. */
        fun parseOrNull(text: String): PairingLink? = try {
            parse(text)
        } catch (_: IllegalArgumentException) {
            null
        }

        private fun decode(s: String): String = URLDecoder.decode(s, Charsets.UTF_8)
    }
}
