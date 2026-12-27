// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.connection.tunnel.Loopback
import java.net.URI

/**
 * The URL the preview loads for the agent's [url]: the agent's own, host and port untouched, so that the page
 * reaches the engine computer's loopback through the tunnel as it would there. Only a wildcard host (`0.0.0.0`,
 * `[::]`, which Chromium refuses to load) becomes `localhost`, with the same port, path, query and fragment, as on
 * the iPhone.
 */
fun previewUrl(url: String): String {
    val uri = runCatching { URI(url) }.getOrNull() ?: return url
    val authority = uri.rawAuthority ?: return url
    val userInfo = authority.substringBeforeLast('@', missingDelimiterValue = "")
    val hostPort = authority.substringAfterLast('@')
    val (host, port) = Loopback.splitHostPort(hostPort) ?: return url
    if (!Loopback.isWildcardHost(host)) return url
    return buildString {
        append(uri.scheme).append("://")
        if (userInfo.isNotEmpty()) append(userInfo).append('@')
        append("localhost")
        if (port != null) append(':').append(port)
        append(uri.rawPath.orEmpty())
        uri.rawQuery?.let { append('?').append(it) }
        uri.rawFragment?.let { append('#').append(it) }
    }
}
