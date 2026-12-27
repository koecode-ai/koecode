// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.files.decodeFitted
import android.graphics.Bitmap
import java.io.ByteArrayOutputStream
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** An image is decoded at most as large as the viewer can draw, keeping its own size. */
class ImageFittingTest {
    private fun png(width: Int, height: Int): ByteArray {
        val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
        return ByteArrayOutputStream().also { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray().also { bitmap.recycle() }
    }

    @Test
    fun aLargeImageIsSampledDownAndKeepsItsSize() {
        val fitted = required(decodeFitted(png(1_000, 800), maxPixels = 10_000))
        assertEquals(1_000 to 800, fitted.width to fitted.height)
        assertTrue("${fitted.bitmap.width}×${fitted.bitmap.height}", fitted.bitmap.width.toLong() * fitted.bitmap.height <= 10_000)
    }

    @Test
    fun aSmallImageIsWholeAndNotAnImageIsNothing() {
        val fitted = required(decodeFitted(png(40, 30), maxPixels = 10_000))
        assertEquals(40 to 30, fitted.bitmap.width to fitted.bitmap.height)
        assertNull(decodeFitted(byteArrayOf(1, 2, 3)))
    }

    private fun <T : Any> required(value: T?): T {
        assertNotNull(value)
        return value!!
    }
}
