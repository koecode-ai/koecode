// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

/**
 * How an image in the viewer is zoomed: [scale] over its fitted size (1: fitted, up to [MAX]) and how far it is moved
 * from the centre ([x], [y], in pixels). Pure arithmetic, so the gestures are tested without a device.
 *
 * Every step keeps the image inside the viewer: moved only as far as its zoomed size passes the viewer's, and back to
 * the centre when fitted. Points are in the viewer's pixels, from its top left corner.
 */
data class ImageZoom(val scale: Float = 1f, val x: Float = 0f, val y: Float = 0f) {
    val zoomed: Boolean get() = scale > 1f

    /**
     * A pinch and a drag: zoomed by [factor] around [centroidX], [centroidY] (what is under the fingers stays under
     * them) and moved by [panX], [panY]. The image is [imageWidth] × [imageHeight] fitted, in a viewer of
     * [viewWidth] × [viewHeight].
     */
    fun gesture(
        centroidX: Float,
        centroidY: Float,
        panX: Float,
        panY: Float,
        factor: Float,
        image: Size,
        view: Size,
    ): ImageZoom {
        val next = (scale * factor).coerceIn(1f, MAX)
        // The point of the image under the fingers, from the image's centre, before the zoom.
        val px = (centroidX - view.width / 2 - x) / scale
        val py = (centroidY - view.height / 2 - y) / scale
        return ImageZoom(
            scale = next,
            x = centroidX - view.width / 2 - px * next + panX,
            y = centroidY - view.height / 2 - py * next + panY,
        ).within(image, view)
    }

    /** A double tap at [tapX], [tapY]: fitted → [DOUBLE_TAP] around the tap; zoomed → fitted. */
    fun doubleTap(tapX: Float, tapY: Float, image: Size, view: Size): ImageZoom =
        if (zoomed) ImageZoom() else ImageZoom().gesture(tapX, tapY, 0f, 0f, DOUBLE_TAP, image, view)

    /** Kept inside the viewer: moved at most half of what the zoomed image passes it on each side. */
    fun within(image: Size, view: Size): ImageZoom {
        if (scale <= 1f) return ImageZoom()
        val maxX = ((image.width * scale - view.width) / 2).coerceAtLeast(0f)
        val maxY = ((image.height * scale - view.height) / 2).coerceAtLeast(0f)
        return copy(x = x.coerceIn(-maxX, maxX), y = y.coerceIn(-maxY, maxY))
    }

    /** From this to [to] by [fraction] (0 to 1): a double tap's animation. */
    fun lerp(to: ImageZoom, fraction: Float): ImageZoom = ImageZoom(
        scale = scale + (to.scale - scale) * fraction,
        x = x + (to.x - x) * fraction,
        y = y + (to.y - y) * fraction,
    )

    /** A width and a height, in pixels. */
    data class Size(val width: Float, val height: Float) {
        fun fittedIn(space: Size, maxScale: Float = Float.POSITIVE_INFINITY): Size {
            val scale = minOf(space.width / width, space.height / height, maxScale)
            return Size(width * scale, height * scale)
        }
    }

    companion object {
        /** How far a pinch zooms, over the fitted size. */
        const val MAX = 5f

        /** Where a double tap zooms. */
        const val DOUBLE_TAP = 2.5f
    }
}
