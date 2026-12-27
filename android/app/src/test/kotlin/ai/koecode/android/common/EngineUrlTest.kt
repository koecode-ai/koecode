// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.common

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** What the browser call and the web view open: http(s) only, a `localhost` one as it is (nothing rewrites it). */
class EngineUrlTest {
    @Test
    fun `http and https are web URLs, whatever their host`() {
        for (url in listOf(
            "http://localhost:4200/app?x=1#top",
            "https://127.0.0.1:8443",
            "HTTP://LOCALHOST/",
            "http://[::1]:5173/",
            "https://koecode.ai/docs",
        )) {
            assertTrue(url, isWebUrl(url))
        }
    }

    @Test
    fun `any other scheme, or none, is not`() {
        for (url in listOf(
            "localhost:4200",
            "/no-scheme",
            "ws://localhost:5173/",
            "file:///data/data/ai.koecode.android/files/paired_engines.json",
            "javascript:alert(1)",
            "tel:+34600000000",
            "koecode://pair?code=1",
        )) {
            assertFalse(url, isWebUrl(url))
        }
    }
}
