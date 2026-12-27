// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.tunnel

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/**
 * The app's one loopback rule, on the host as written: no name is ever resolved. The URL cases every app shares are
 * in [LoopbackUrlCasesTest]; here, the host forms a URL cannot carry (bare IPv6, zones, odd brackets and dots).
 */
class LoopbackTest {
    @Test
    fun `loopback hosts`() {
        val loopback = listOf(
            "LocalHost", "localhost..", "a.b.localhost.", "APP.LOCALHOST", "a_b.localhost",
            "127.255.255.255", "127.0.0.1.", "127.0.1", "127.000.0.1", "0x7F000001", "0x", "0",
            "::1", "[::1]", "[0000::0001]", "::", "[0:0:0:0:0:0:0:0]", "0::0",
            "::ffff:127.0.0.1", "[::ffff:7f00:1]", "[::ffff:7f00:2]", "[::1%25lo0]", "::1%lo0",
            "[127.0.0.1]", "[localhost]",
        )
        for (host in loopback) assertEquals(true, Loopback.isLoopbackHost(host), host)
    }

    @Test
    fun `hosts that are not loopback, whatever they resolve to`() {
        val outside = listOf(
            "", ".", "[]", "localhostx", "xlocalhost", "localhost.evil.com.", "127.0.0.256", "256.0.0.1",
            "1.2.3.4.5", "127..1", "4294967296", "08.0.0.1", "0x7g.1", "::2", "[::ffff:192.168.1.10]",
            "[::1", "1::1::1", "::ffff:127.0.0.256", "::ffff:127.1",
        )
        for (host in outside) assertEquals(false, Loopback.isLoopbackHost(host), host)
    }

    @Test
    fun `urls are judged by their host as written`() {
        val loopback = listOf(
            "http://localhost:5173/", "https://localhost/", "ws://127.0.0.1:3000/hmr", "wss://[::1]:8443/",
            "http://0.0.0.0:8080/x?y#z", "http://[::]:8080/", "http://user:pw@localhost:1/", "HTTP://LOCALHOST:1/",
            "http://app.localhost:5173/", "http://[::ffff:127.0.0.1]:5173/", "http://localhost.:5173/",
        )
        for (url in loopback) assertEquals(true, Loopback.isLoopbackUrl(url), url)
        val outside = listOf(
            "http://example.com/", "http://localhost.evil.com:5173/", "http://127.0.0.1.nip.io:5173/",
            "http://localhost@evil.com/", "file:///etc/hosts",
            "about:blank", "javascript:alert(1)", "ftp://localhost/", "not a url", "localhost:5173",
        )
        for (url in outside) assertEquals(false, Loopback.isLoopbackUrl(url), url)
        assertEquals("[::1]", Loopback.loopbackHostOf("http://[::1]:5173/"))
        assertNull(Loopback.loopbackHostOf("http://example.com/"))
    }

    @Test
    fun `wildcards are the unspecified addresses in any form`() {
        for (host in listOf("0.0.0.0", "0", "00.0.0.0", "0x0", "0.0.0.0.", "::", "[::]", "[0:0:0:0:0:0:0:0]", "0::0")) {
            assertEquals(true, Loopback.isWildcardHost(host), host)
        }
        for (host in listOf("localhost", "127.0.0.1", "[::1]", "0.0.0.1", "[::ffff:0.0.0.1]", "", "example.com")) {
            assertEquals(false, Loopback.isWildcardHost(host), host)
        }
    }

    @Test
    fun `the port of a loopback url, else its scheme's`() {
        assertEquals(5173, Loopback.loopbackPortOf("http://localhost:5173/x"))
        assertEquals(80, Loopback.loopbackPortOf("http://127.0.0.1/"))
        assertEquals(443, Loopback.loopbackPortOf("https://[::1]/"))
        assertEquals(3000, Loopback.loopbackPortOf("ws://localhost:3000/hmr"))
        assertNull(Loopback.loopbackPortOf("http://example.com:5173/"))
        assertNull(Loopback.loopbackPortOf("ftp://localhost:21/"))
        assertNull(Loopback.loopbackPortOf("http://localhost:x/"))
    }

    @Test
    fun `authorities split into host and port`() {
        assertEquals("localhost" to 5173, Loopback.splitHostPort("localhost:5173"))
        assertEquals("[::1]" to 80, Loopback.splitHostPort("[::1]:80"))
        assertEquals("[::1]" to null, Loopback.splitHostPort("[::1]"))
        assertEquals("example.com" to null, Loopback.splitHostPort("example.com"))
        assertEquals("localhost" to 0, Loopback.splitHostPort("localhost:0"))
        assertEquals("localhost" to 99999, Loopback.splitHostPort("localhost:99999"))
        for (bad in listOf("::1:80", "[::1]80", "localhost:", "localhost:x", "localhost:+1", "localhost:080", "localhost:123456", "[::1")) {
            assertNull(Loopback.splitHostPort(bad), bad)
        }
    }
}
