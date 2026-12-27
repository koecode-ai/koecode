// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The image viewer's zoom: pinch, drag, double tap, the limits and a new size. */
class ImageZoomTest {
    private val view = ImageZoom.Size(1000f, 2000f)
    private val image = ImageZoom.Size(1000f, 750f)
    @Test
    fun `chat fits the limiting axis even for a small image while files keep their cap`() {
        val space = ImageZoom.Size(960f, 720f)
        for ((w, h) in listOf(1600f to 900f, 390f to 844f, 96f to 64f)) {
            val fit = ImageZoom.Size(w, h).fittedIn(space)
            assertEquals(w / h, fit.width / fit.height, 0.001f)
            assertEquals(1f, maxOf(fit.width / space.width, fit.height / space.height), 0.001f)
        }
        assertEquals(image, image.fittedIn(view, 1f))
    }

    private val centre = 500f to 1000f

    private fun ImageZoom.pinch(factor: Float, x: Float = centre.first, y: Float = centre.second) = gesture(x, y, 0f, 0f, factor, image, view)

    private fun ImageZoom.drag(dx: Float, dy: Float) = gesture(centre.first, centre.second, dx, dy, 1f, image, view)

    @Test
    fun `a pinch zooms to at least 4x and no further than the limit`() {
        val zoomed = ImageZoom().pinch(2f).pinch(2f)
        assertEquals(4f, zoomed.scale)
        assertEquals(ImageZoom.MAX, zoomed.pinch(10f).scale)
        assertTrue(ImageZoom.MAX >= 4f)
        assertEquals("never below fitted", ImageZoom(), zoomed.pinch(0.01f))
    }

    @Test
    fun `what is under the fingers stays under them`() {
        // Pinched on a point right of the centre: that point of the image does not move.
        val zoomed = ImageZoom().pinch(2f, x = 700f, y = 1000f)
        assertEquals(2f, zoomed.scale)
        // The image point 200 px right of the centre is now 400 px right of it, moved back 200 px.
        assertEquals(-200f, zoomed.x)
        assertEquals(0f, zoomed.y)
    }

    @Test
    fun `a drag moves the zoomed image only as far as its edges`() {
        val zoomed = ImageZoom().pinch(2f)
        assertEquals(300f, zoomed.drag(300f, 0f).x)
        // 2000 px wide in 1000: 500 px on each side.
        assertEquals(500f, zoomed.drag(5000f, 0f).x)
        assertEquals(-500f, zoomed.drag(-5000f, 0f).x)
        // 1500 px high in 2000: it fits, so it does not move up or down.
        assertEquals(0f, zoomed.drag(0f, 300f).y)
    }

    @Test
    fun `a fitted image does not move`() {
        assertEquals(ImageZoom(), ImageZoom().drag(300f, 300f))
    }

    @Test
    fun `a double tap zooms in around the tap, and another goes back to fitted`() {
        val zoomed = ImageZoom().doubleTap(600f, 1000f, image, view)
        assertTrue(zoomed.zoomed)
        assertEquals(ImageZoom.DOUBLE_TAP, zoomed.scale)
        assertEquals(-100f * (ImageZoom.DOUBLE_TAP - 1), zoomed.x, 0.001f)
        val fitted = zoomed.doubleTap(10f, 10f, image, view)
        assertFalse(fitted.zoomed)
        assertEquals(ImageZoom(), fitted)
    }

    @Test
    fun `a smaller space keeps the zoom and brings the image back inside`() {
        val zoomed = ImageZoom(scale = 3f, x = 1000f, y = 0f)
        val turned = zoomed.within(image, ImageZoom.Size(2000f, 1000f))
        assertEquals(3f, turned.scale)
        assertEquals(500f, turned.x)
    }

    @Test
    fun `the double tap animation goes from one zoom to the other`() {
        val from = ImageZoom()
        val to = ImageZoom(scale = 3f, x = -100f, y = 50f)
        assertEquals(from, from.lerp(to, 0f))
        assertEquals(to, from.lerp(to, 1f))
        assertEquals(ImageZoom(2f, -50f, 25f), from.lerp(to, 0.5f))
    }

    @Test
    fun `a downloaded image is sampled down to what the screen draws`() {
        assertEquals(1, sampleFor(4_000, 3_000))
        assertEquals(2, sampleFor(8_000, 6_000))
        assertEquals(4, sampleFor(16_000, 12_000))
        assertEquals(1, sampleFor(100, 100, maxPixels = 10_000))
        assertEquals(2, sampleFor(101, 100, maxPixels = 10_000))
    }
}
