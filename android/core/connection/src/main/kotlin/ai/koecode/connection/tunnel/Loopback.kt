// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import java.net.URI
import java.util.Locale

/**
 * The app's one answer to «is this the engine computer's loopback?», on the host **as written**: never
 * resolved, so a name that would resolve to `127.0.0.1` (DNS rebinding, `127.0.0.1.nip.io`) is not loopback.
 * The tunnel's proxy, the preview and the routing of links all ask here. It decides «tunnel or direct»: a
 * loopback host goes through the engine's tunnel, always as `CONNECT localhost:<port>`, and the engine decides
 * what it admits.
 *
 * It is the same definition as the Apple apps' `LoopbackHost` and the desktop's `is_loopback_host`, and the
 * three are tested against the same table of cases (`assets/loopback/url-cases.json`): `localhost` and its
 * subdomains, any address of `127.0.0.0/8` in the forms a browser reads (`127.0.0.2`, `127.1`, `0x7f.1`,
 * `2130706433`, `0177.0.0.1`), the unspecified addresses `0.0.0.0` and `::`, `::1` and IPv4-mapped loopback
 * (`::ffff:127.0.0.1`). Brackets, a trailing dot, an IPv6 zone and case do not matter. A form left out would
 * load the device's own loopback.
 */
object Loopback {
    /** [host] as written in a URL or a request target, with or without the brackets of an IPv6 literal. */
    fun isLoopbackHost(host: String): Boolean {
        val name = bare(host)
        if (name.isEmpty()) return false
        if (name == "localhost" || name.endsWith(".localhost")) return true
        if (':' in name) {
            val v6 = ipv6(name) ?: return false
            return v6.isLoopback() || v6.isUnspecified() || v6.mappedIpv4()?.let(::isLoopbackIpv4) == true
        }
        return ipv4Number(name)?.let(::isLoopbackIpv4) == true
    }

    /**
     * [host] as written is a wildcard address (`0.0.0.0`, `0`, `::`, with or without brackets): a server «on
     * every interface», reached as `localhost`. Never a name.
     */
    fun isWildcardHost(host: String): Boolean {
        val name = bare(host)
        if (':' in name) return ipv6(name)?.isUnspecified() == true
        return ipv4Number(name) == 0L
    }

    /**
     * The host of [url] (`http`, `https`, `ws` or `wss`), as written, if it is loopback. A URL that cannot be
     * read, or of another scheme, is not.
     */
    fun isLoopbackUrl(url: String): Boolean = loopbackHostOf(url) != null

    /** The host of [url] as written (IPv6 in brackets) when it is loopback; null otherwise. */
    fun loopbackHostOf(url: String): String? {
        val uri = runCatching { URI(url) }.getOrNull() ?: return null
        if (uri.scheme?.lowercase(Locale.ROOT) !in WEB_SCHEMES) return null
        val authority = uri.rawAuthority ?: return null
        val host = splitHostPort(authority.substringAfterLast('@'))?.first ?: return null
        return host.takeIf { isLoopbackHost(it) }
    }

    /**
     * The port of [url] when its host is loopback: the one written, else its scheme's (80 for `http` and `ws`,
     * 443 for `https` and `wss`); null when it is not loopback.
     */
    fun loopbackPortOf(url: String): Int? {
        val uri = runCatching { URI(url) }.getOrNull() ?: return null
        val authority = uri.rawAuthority ?: return null
        val (host, port) = splitHostPort(authority.substringAfterLast('@')) ?: return null
        if (!isLoopbackHost(host)) return null
        return when (uri.scheme?.lowercase(Locale.ROOT)) {
            "http", "ws" -> port ?: 80
            "https", "wss" -> port ?: 443
            else -> null
        }
    }

    /**
     * [authority] (`host:port`, `[v6]:port`, or a host alone) split into its host as written and its port,
     * null when there is none. Null when it cannot be read: an IPv6 literal without brackets, a port that is
     * not a number.
     */
    fun splitHostPort(authority: String): Pair<String, Int?>? {
        if (authority.startsWith("[")) {
            val end = authority.indexOf(']')
            if (end < 0) return null
            val host = authority.substring(0, end + 1)
            val rest = authority.substring(end + 1)
            if (rest.isEmpty()) return host to null
            if (!rest.startsWith(":")) return null
            return host to (port(rest.substring(1)) ?: return null)
        }
        val colon = authority.indexOf(':')
        if (colon < 0) return authority to null
        if (authority.indexOf(':', colon + 1) >= 0) return null
        return authority.substring(0, colon) to (port(authority.substring(colon + 1)) ?: return null)
    }

    private val WEB_SCHEMES = setOf("http", "https", "ws", "wss")

    /** A decimal port as written, without sign or leading zeros; range is the caller's. */
    private fun port(text: String): Int? {
        if (text.isEmpty() || text.length > 5 || !text.all { it in '0'..'9' }) return null
        if (text.length > 1 && text[0] == '0') return null
        return text.toInt()
    }

    /** [host] in lower case, without the brackets of an IPv6 literal and without trailing dots. */
    private fun bare(host: String): String {
        var name = host.lowercase(Locale.ROOT)
        if (name.length >= 2 && name.startsWith("[") && name.endsWith("]")) name = name.substring(1, name.length - 1)
        return name.trimEnd('.')
    }

    private fun isLoopbackIpv4(address: Long): Boolean = address ushr 24 == 127L || address == 0L

    /**
     * The address `inet_aton` (and a browser's URL parser) reads in [name]: one to four parts separated by dots,
     * each decimal, octal (a leading `0`) or hexadecimal (`0x`), the last one filling the bytes left. Null when
     * it is not an address (a name with letters, an empty part, a part too large).
     */
    private fun ipv4Number(name: String): Long? {
        val parts = name.split('.')
        if (parts.size > 4) return null
        val numbers = parts.map { ipv4Part(it) ?: return null }
        val last = numbers.last()
        val leading = numbers.dropLast(1)
        if (leading.any { it > 255 }) return null
        val freeBits = 8 * (4 - leading.size)
        if (last >= 1L shl freeBits) return null
        var address = last
        leading.forEachIndexed { i, n -> address = address or (n shl (24 - 8 * i)) }
        return address
    }

    private fun ipv4Part(part: String): Long? {
        val (digits, radix) = when {
            part.startsWith("0x") -> part.substring(2) to 16
            part.length > 1 && part.startsWith("0") -> part.substring(1) to 8
            else -> part to 10
        }
        // `0x` alone is 0, as `inet_aton` reads it; an empty part is not an address.
        if (digits.isEmpty()) return if (radix == 16) 0L else null
        if (digits.length > 12 || !digits.all { Character.digit(it, radix) >= 0 }) return null
        return digits.toLong(radix)
    }

    /**
     * An IPv6 literal's eight groups: hex groups with at most one `::`, the last two of which may be written as
     * a dotted IPv4 address; a zone (`%lo0`) does not change the address. Null when it is not one.
     */
    private fun ipv6(text: String): IntArray? {
        val address = text.substringBefore('%')
        val lastColon = address.lastIndexOf(':')
        if (lastColon < 0) return null
        val tail = address.substring(lastColon + 1)
        val hex = if ('.' in tail) {
            val v4 = dottedIpv4(tail) ?: return null
            address.substring(0, lastColon + 1) + "%x:%x".format(v4 ushr 16, v4 and 0xffff)
        } else {
            address
        }
        if (!hex.all { it in '0'..'9' || it in 'a'..'f' || it == ':' }) return null
        val halves = hex.split("::")
        if (halves.size > 2) return null
        fun groups(part: String): List<Int>? =
            if (part.isEmpty()) emptyList() else part.split(':').map { g ->
                if (g.isEmpty() || g.length > 4) return null
                g.toInt(16)
            }
        val head = groups(halves[0]) ?: return null
        if (halves.size == 1) return if (head.size == 8) head.toIntArray() else null
        val rest = groups(halves[1]) ?: return null
        if (head.size + rest.size > 7) return null
        return (head + List(8 - head.size - rest.size) { 0 } + rest).toIntArray()
    }

    /** Four decimal octets, 0–255, as the tail of an IPv6 literal takes them; null otherwise. */
    private fun dottedIpv4(text: String): Int? {
        val parts = text.split('.')
        if (parts.size != 4) return null
        var address = 0
        for (part in parts) {
            if (part.isEmpty() || part.length > 3 || !part.all { it in '0'..'9' }) return null
            val octet = part.toInt().takeIf { it <= 255 } ?: return null
            address = (address shl 8) or octet
        }
        return address
    }

    /** The IPv4 address of an IPv4-mapped one (`::ffff:a.b.c.d`); null for any other. */
    private fun IntArray.mappedIpv4(): Long? =
        if ((0 until 5).all { this[it] == 0 } && this[5] == 0xffff) (this[6].toLong() shl 16) or this[7].toLong() else null

    private fun IntArray.isLoopback(): Boolean = (0 until 7).all { this[it] == 0 } && this[7] == 1

    private fun IntArray.isUnspecified(): Boolean = all { it == 0 }
}
