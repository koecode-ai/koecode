// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class MarkdownFileTest {
    @Test fun onlyMarkdownFilesOfferFormatting() {
        for (name in listOf("README.md", "notes.MARKDOWN", "a.Md")) assertTrue(name.isMarkdownFile())
        for (name in listOf("md", "a.md.txt", "a.html")) assertFalse(name.isMarkdownFile())
    }

    @Test fun onlyAbsoluteWebLinksOpen() {
        for (url in listOf("https://example.org", "HTTP://example.org/a")) assertTrue(webLink(url))
        for (url in listOf("file:///tmp/a", "javascript:test", "koecode://open", "//example.org", "../a", "https://")) {
            assertFalse(webLink(url))
        }
    }
}
