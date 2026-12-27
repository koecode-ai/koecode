// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.PromptImage
import ai.koecode.koewire.SessionSendParams
import kotlin.test.Test
import kotlin.test.assertTrue

class PromptImagesTest {
    @Test fun measuresTextAndBinaryTogether() {
        val photo = PromptImage(data = ByteArray(768000), mimeType = "image/jpeg")
        val params = SessionSendParams("s", "m", "", images = listOf(photo))
        assertTrue(params.frameBytes() in 768001..769000)
        assertTrue(params.copy(text = "📷".repeat(75000)).frameBytes() > 1048576)
    }
}
