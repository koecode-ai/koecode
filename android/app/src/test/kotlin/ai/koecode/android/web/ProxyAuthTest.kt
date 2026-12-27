// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The proxy's credentials go once, to its own host and realm; a page's challenge never gets them. */
class ProxyAuthTest {
    @Test
    fun onlyTheFirstCallWithTheProxysHostAndRealmIsAnswered() {
        val auth = ProxyAuth("127.0.0.1", "koecode-abc")
        assertTrue(auth.answers("127.0.0.1", "koecode-abc"))
        // A page on 127.0.0.1 that copies the realm asks exactly the same, later: cancelled.
        assertFalse(auth.answers("127.0.0.1", "koecode-abc"))
    }

    @Test
    fun aPagesOwnChallengeIsCancelled() {
        val auth = ProxyAuth("127.0.0.1", "koecode-abc")
        assertFalse(auth.answers("localhost", "koecode-abc"))
        assertFalse(auth.answers("127.0.0.1", "Dev server"))
        assertFalse(auth.answers("127.0.0.1", null))
        assertFalse(auth.answers(null, "koecode-abc"))
        // Those did not use up the proxy's one answer.
        assertTrue(auth.answers("127.0.0.1", "koecode-abc"))
    }

    @Test
    fun theWildcardHostOfAnAgentsUrlBecomesLocalhostAndNothingElseChanges() {
        assertEquals("http://localhost:5173/a?b=1#c", previewUrl("http://0.0.0.0:5173/a?b=1#c"))
        assertEquals("https://localhost:8443/", previewUrl("https://[::]:8443/"))
        assertEquals("http://localhost", previewUrl("http://0.0.0.0"))
        for (url in listOf("http://localhost:5173/", "http://127.0.0.1:3000/x", "http://[::1]:5173/", "https://koecode.ai/", "not a url")) {
            assertEquals(url, previewUrl(url))
        }
    }
}
