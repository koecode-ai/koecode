// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import java.io.File
import java.net.URI
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlin.test.fail
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The common table of loopback URL cases (`assets/loopback/url-cases.json`, read where it is, never copied) against
 * the classifier ([Loopback]), the proxy's reading of what WebView asks it for the URL the preview loads
 * ([ProxyRequest]) and the `CONNECT` the dialer sends the engine, always `localhost:<port>`. The URL the preview
 * loads is checked in the app (`PreviewUrlCasesTest`).
 */
class LoopbackUrlCasesTest {
    @Test
    fun `the table has every row it had`() {
        val rows = table()
        assertEquals(COUNTS, rows.groupingBy { it.kind }.eachCount())
        assertEquals(rows.size, rows.map { it.url }.toSet().size, "a URL twice")
    }

    @Test
    fun `the classifier gives every row's verdict`() {
        for (row in table()) assertEquals(row.loopback, Loopback.isLoopbackUrl(row.url), row.url)
    }

    @Test
    fun `the proxy tunnels exactly the rows with a CONNECT, always to localhost`() {
        for (row in table()) {
            val loaded = row.proxy ?: row.url
            val uri = URI(loaded)
            val authority = uri.rawAuthority
            val head = if (uri.scheme == "https") {
                val target = if (Loopback.splitHostPort(authority)?.second == null) "$authority:443" else authority
                "CONNECT $target HTTP/1.1\r\nHost: $target\r\n\r\n"
            } else {
                "GET http://$authority/ HTTP/1.1\r\nHost: $authority\r\n\r\n"
            }
            when (val request = ProxyRequest.parse(head.toByteArray(Charsets.ISO_8859_1))) {
                is BadProxyHead -> assertEquals(null, row.connectPort, "${row.url}: the proxy refused $head")
                is ProxyRequest -> {
                    val port = row.connectPort
                    if (port == null) {
                        assertTrue(!request.target.isLoopback, "${row.url}: tunnelled as ${request.target}")
                    } else {
                        assertTrue(request.target.isLoopback, "${row.url}: not tunnelled")
                        assertEquals(port, request.target.port, row.url)
                        assertEquals(
                            "CONNECT localhost:$port HTTP/1.1\r\nHost: localhost:$port\r\n\r\n",
                            LoopbackTunnelDialer.connectRequest(request.target.port),
                            row.url,
                        )
                    }
                }
            }
        }
    }

    /** One row; [proxy] is the URL Android loads, null when the table does not compare it. */
    private class Row(val kind: String, val url: String, val loopback: Boolean, val connectPort: Int?, val proxy: String?)

    private fun table(): List<Row> {
        val path = System.getProperty("koecode.loopbackUrlCases") ?: fail("koecode.loopbackUrlCases is not set")
        val cases = Json.parseToJsonElement(File(path).readText()).jsonObject.getValue("cases").jsonArray
        return cases.map { element ->
            val item = element.jsonObject
            val url = item.getValue("url").jsonPrimitive.content.replace("{alias}", ALIAS)
            val connect = item["connect"]?.jsonPrimitive?.contentOrNull
            val proxy = when (val loads = item["loads"]) {
                null -> url
                is JsonNull -> null
                is JsonObject -> loads["proxy"]?.jsonPrimitive?.contentOrNull?.replace("{alias}", ALIAS)
                else -> fail("${url}: loads")
            }
            Row(
                kind = item.getValue("kind").jsonPrimitive.content,
                url = url,
                loopback = item.getValue("loopback").jsonPrimitive.boolean,
                connectPort = connect?.let {
                    assertTrue(it.startsWith("localhost:"), it)
                    it.removePrefix("localhost:").toInt()
                },
                proxy = proxy,
            )
        }
    }

    companion object {
        /** How many rows of each kind the table has: removing a row fails here, and adding one is a change every app's test takes in the same commit. */
        val COUNTS = mapOf("loopback" to 19, "rebinding" to 6, "port" to 3, "outside" to 10)

        /** `{alias}` of the table: the Mac's alias of a test engine. */
        const val ALIAS = "e-6f1c2b9a-0d3e-8f5a-9b7c-1e2d3c4b5a69.localhost"
    }
}
