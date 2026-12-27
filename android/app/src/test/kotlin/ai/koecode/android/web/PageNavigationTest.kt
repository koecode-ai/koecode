// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import org.junit.Assert.assertEquals
import org.junit.Test

/** The web view loads http(s) only, `localhost` as it is (the tunnel takes it to the engine's machine). */
class PageNavigationTest {
    @Test
    fun httpAndHttpsLoad() {
        assertEquals(PageNavigation.Load, PageNavigation.of("https://koecode.ai/docs"))
        assertEquals(PageNavigation.Load, PageNavigation.of("HTTP://192.168.1.20:5173/app"))
    }

    @Test
    fun localhostLoadsAsItIs() {
        assertEquals(PageNavigation.Load, PageNavigation.of("http://localhost:5173/next"))
        assertEquals(PageNavigation.Load, PageNavigation.of("http://[::1]:5173/next"))
    }

    @Test
    fun anythingButHttpIsRefused() {
        for (url in listOf(
            "file:///data/data/ai.koecode.android/files/paired_engines.json",
            "content://ai.koecode.android.files/x",
            "intent://scan#Intent;scheme=zxing;end",
            "tel:+34600000000",
            "mailto:a@b.c",
            "koecode://pair?code=1",
            "javascript:alert(1)",
            "data:text/html,<p>hi</p>",
            "localhost:5173",
        )) {
            assertEquals(url, PageNavigation.Refuse, PageNavigation.of(url))
        }
    }
}
