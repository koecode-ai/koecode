// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import java.util.Base64
import java.util.Locale

/** Where a proxy request goes: [host] as written (an IPv6 literal in brackets) and [port]. */
data class ProxyTarget(val host: String, val port: Int) {
    /** Whether it is the engine computer's loopback, decided on the host as written ([Loopback]). */
    val isLoopback: Boolean get() = Loopback.isLoopbackHost(host)

    /** Two requests with the same key go to the same place, so they can share one upstream connection. */
    internal val key: String get() = "${host.lowercase(Locale.ROOT)}:$port"
}

/** A request head as the proxy reads it: a [ProxyRequest], or a [BadProxyHead] it answers with `400`. */
internal sealed interface ProxyHead

/** Why a head is refused with `400`; the [reason] goes to the log. */
internal class BadProxyHead(val reason: String) : ProxyHead

/**
 * One request head read by the proxy, in proxy form: a `CONNECT host:port` ([isConnect]) or a request whose
 * target is an absolute `http://` URL, whose [forwardedHead] is the same request in origin form.
 */
internal class ProxyRequest(
    val method: String,
    val target: ProxyTarget,
    /** The `Proxy-Authorization` values, in order. */
    val proxyAuthorizations: List<String>,
    /** For an absolute URL: the head to send to the server. */
    val forwardedHead: ByteArray?,
    /** For an absolute URL: how its body ends. */
    val body: Body,
) : ProxyHead {
    val isConnect: Boolean get() = method == "CONNECT"

    /** How the request's body is delimited. */
    sealed interface Body {
        data object None : Body

        class Length(val bytes: Long) : Body

        data object Chunked : Body
    }

    companion object {
        private val TOKEN = Regex("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
        private val HOST_NAME = Regex("^[A-Za-z0-9._-]+$")
        private val IPV6_LITERAL = Regex("^\\[[0-9A-Fa-f:.]+]$")

        /** Headers the client meant for the proxy alone; never forwarded. */
        private val PROXY_ONLY = setOf("proxy-authorization", "proxy-connection")

        /**
         * Reads [head] (the request line and headers, up to and with its blank line, as received). Either a
         * [ProxyRequest] or a [BadProxyHead]: a request in origin form, another version than `HTTP/1.1`, a target without
         * port or with port 0 or above 65535, a method other than `CONNECT` without an absolute `http://` URL,
         * or headers that cannot be read.
         */
        fun parse(head: ByteArray): ProxyHead {
            val text = String(head, Charsets.ISO_8859_1)
            if (!text.endsWith("\r\n\r\n")) return BadProxyHead("unterminated")
            val lines = text.substring(0, text.length - 4).split("\r\n")
            if (lines.any { '\n' in it || '\r' in it || '\u0000' in it }) return BadProxyHead("bare_line_break")
            val parts = lines[0].split(' ')
            if (parts.size != 3) return BadProxyHead("request_line")
            val (method, rawTarget, version) = parts
            if (!TOKEN.matches(method)) return BadProxyHead("method")
            if (version != "HTTP/1.1") return BadProxyHead("version")

            val headers = ArrayList<Pair<String, String>>()
            for (line in lines.drop(1)) {
                if (line.startsWith(" ") || line.startsWith("\t")) return BadProxyHead("folded_header")
                val colon = line.indexOf(':')
                if (colon <= 0) return BadProxyHead("header")
                val name = line.substring(0, colon)
                if (!TOKEN.matches(name)) return BadProxyHead("header")
                headers += name.lowercase(Locale.ROOT) to line.substring(colon + 1).trim(' ', '\t')
            }
            val proxyAuthorizations = headers.filter { it.first == "proxy-authorization" }.map { it.second }

            if (method == "CONNECT") {
                val target = authority(rawTarget, defaultPort = null) ?: return BadProxyHead("target")
                return ProxyRequest(method, target, proxyAuthorizations, forwardedHead = null, body = Body.None)
            }

            if (rawTarget.startsWith("/") || rawTarget == "*") return BadProxyHead("origin_form")
            val schemeEnd = rawTarget.indexOf("://")
            if (schemeEnd <= 0 || rawTarget.substring(0, schemeEnd).lowercase(Locale.ROOT) != "http") return BadProxyHead("scheme")
            val afterScheme = rawTarget.substring(schemeEnd + 3)
            if ('#' in afterScheme) return BadProxyHead("fragment")
            val pathStart = afterScheme.indexOfFirst { it == '/' || it == '?' }
            val rawAuthority = if (pathStart < 0) afterScheme else afterScheme.substring(0, pathStart)
            val target = authority(rawAuthority, defaultPort = 80) ?: return BadProxyHead("target")
            val rest = if (pathStart < 0) "" else afterScheme.substring(pathStart)
            val origin = when {
                rest.isEmpty() -> "/"
                rest.startsWith("?") -> "/$rest"
                else -> rest
            }
            if (headers.any { it.first == "upgrade" }) return BadProxyHead("upgrade")
            val body = body(headers) ?: return BadProxyHead("body_length")

            val forwarded = StringBuilder("$method $origin HTTP/1.1\r\n")
            for (line in lines.drop(1)) {
                if (line.substringBefore(':').lowercase(Locale.ROOT) in PROXY_ONLY) continue
                forwarded.append(line).append("\r\n")
            }
            forwarded.append("\r\n")
            return ProxyRequest(method, target, proxyAuthorizations, forwarded.toString().toByteArray(Charsets.ISO_8859_1), body)
        }

        /** `host:port` (an IPv6 literal in brackets); [defaultPort] when it has none; null when it cannot be read or has no port and no default. */
        private fun authority(text: String, defaultPort: Int?): ProxyTarget? {
            if (text.isEmpty() || '@' in text) return null
            val (host, port) = Loopback.splitHostPort(text) ?: return null
            if (host.isEmpty() || !(HOST_NAME.matches(host) || IPV6_LITERAL.matches(host))) return null
            val resolvedPort = port ?: defaultPort ?: return null
            if (resolvedPort !in 1..65535) return null
            return ProxyTarget(host, resolvedPort)
        }

        /** The body's framing; null when it is ambiguous (both lengths, an unknown coding, lengths that differ). */
        private fun body(headers: List<Pair<String, String>>): Body? {
            val codings = headers.filter { it.first == "transfer-encoding" }.map { it.second.lowercase(Locale.ROOT) }
            val lengths = headers.filter { it.first == "content-length" }.flatMap { it.second.split(',') }.map { it.trim() }
            if (codings.isNotEmpty()) {
                if (lengths.isNotEmpty() || codings != listOf("chunked")) return null
                return Body.Chunked
            }
            if (lengths.isEmpty()) return Body.None
            if (lengths.any { it.isEmpty() || it.length > 18 || !it.all { c -> c in '0'..'9' } }) return null
            if (lengths.toSet().size != 1) return null
            val length = lengths.first().toLong()
            return if (length == 0L) Body.None else Body.Length(length)
        }
    }
}

/**
 * The Basic credentials of one run of the proxy and the realm of its `407`, random each run, kept in memory
 * only. [toString] never shows them, so they cannot reach a log by accident.
 */
class ProxyCredentials internal constructor(val username: String, val password: String, val realm: String) {
    /** The `Basic` token the client sends, as bytes for a constant-time comparison. */
    internal val token: ByteArray = Base64.getEncoder().encodeToString("$username:$password".toByteArray(Charsets.UTF_8))
        .toByteArray(Charsets.ISO_8859_1)

    override fun toString(): String = "ProxyCredentials(…)"
}
