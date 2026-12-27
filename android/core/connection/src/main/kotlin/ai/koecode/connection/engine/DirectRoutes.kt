// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.transport.Endpoint
import ai.koecode.koewire.DirectAddress
import ai.koecode.koewire.DirectAddressKind
import kotlinx.serialization.Serializable
import okhttp3.HttpUrl

@Serializable
data class DirectRoute(val host: String, val port: Int, val kind: DirectAddressKind? = null) {
    init {
        require(host.isNotBlank())
        Endpoint.requirePort(port)
    }

    // OkHttp normalizes IPv6 (including mapped IPv4) and DNS spelling without resolving names.
    internal val canonical: String
        get() = try {
            HttpUrl.Builder().scheme("https").host(host).build().host.removeSuffix(".")
        } catch (_: IllegalArgumentException) {
            host.lowercase()
        }
}

@Serializable
enum class RouteSource { Legacy, Link, Pin, Engine }

/** The source is replaced as a unit. Legacy alone awaits a one-time promotion decision. */
@Serializable
data class DirectRoutes(
    val source: RouteSource,
    val rows: List<DirectRoute>,
    val additional: DirectRoute? = null,
    val candidate: DirectRoute? = null,
    val version: Int = 1,
) {
    init {
        require(version == 1)
        require(candidate == null || (source == RouteSource.Legacy && candidate in rows && additional == null))
        require(additional?.kind == null)
        require(rows.all { (it.kind != null) == (source == RouteSource.Engine) })
    }

    fun snapshot(): List<DirectRoute> =
        (rows + listOfNotNull(additional)).distinctBy { it.canonical to it.port }

    internal fun replace(addresses: List<DirectAddress>): DirectRoutes {
        if (addresses.size > 8) return this
        val next = addresses.map {
            if (it.port !in 1L..65535 || it.kind !in DirectAddressKind.knownCases || !validHost(it.host)) return this
            DirectRoute(it.host, it.port.toInt(), it.kind)
        }
        val promoted = candidate?.takeUnless { old -> next.any { it.canonical == old.canonical } }
        return DirectRoutes(RouteSource.Engine, next, additional ?: promoted)
    }

    companion object {
        fun link(hosts: List<String>, port: Int) = DirectRoutes(RouteSource.Link, hosts.map { DirectRoute(it, port) })

        /** A device-only override. IPv6 with an explicit port requires brackets. */
        fun additional(text: String, defaultPort: Int): DirectRoute? {
            val value = text.trim()
            val host = when {
                value.startsWith('[') -> value.substringAfter('[').substringBefore(']')
                value.count { it == ':' } == 1 -> value.substringBefore(':')
                else -> value
            }
            if (!validHost(host)) return null
            val prefix = if (value.startsWith('[')) "[$host]" else host
            if (!value.startsWith(prefix)) return null
            val suffix = value.removePrefix(prefix)
            val port = when {
                suffix.isEmpty() -> defaultPort
                !suffix.startsWith(':') -> return null
                else -> suffix.drop(1).toIntOrNull()?.takeIf { it in 1..65535 } ?: return null
            }
            return DirectRoute(host, port)
        }

        private val label = Regex("[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?")

        private fun validHost(host: String): Boolean {
            if (host.length !in 1..253) return false
            if (':' in host) {
                if (host.any { it !in "0123456789abcdefABCDEF:." }) return false
                return runCatching { HttpUrl.Builder().host(host) }.isSuccess
            }
            val name = host.removeSuffix(".")
            val parts = name.split('.')
            if (name.all { it in '0'..'9' || it == '.' }) {
                return parts.size == 4 && parts.all { it.toIntOrNull() in 0..255 && it.toInt().toString() == it }
            }
            return parts.all(label::matches)
        }
    }
}
