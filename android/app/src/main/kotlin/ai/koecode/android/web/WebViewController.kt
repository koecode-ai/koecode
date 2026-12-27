// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import android.graphics.Bitmap
import android.graphics.Canvas
import android.webkit.WebView
import androidx.annotation.WorkerThread
import java.io.ByteArrayOutputStream
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * [WebPageController] over the screen's live [WebView], which registers it with [WebPages.attach] while
 * it is composed. Every call on the main thread, as WebView requires; the capture's PNG is encoded on
 * [encoding].
 */
class WebViewController(
    private val webView: WebView,
    private val encoding: CoroutineContext = Dispatchers.Default,
) : WebPageController {
    override fun load(url: String) = webView.loadUrl(url)

    override fun canGoBack(): Boolean = webView.canGoBack()

    override fun canGoForward(): Boolean = webView.canGoForward()

    override fun goBack() = webView.goBack()

    override fun goForward() = webView.goForward()

    override fun reload() = webView.reload()

    /** What shows on screen (the visible part of the page), drawn into a bitmap here and encoded as PNG off the main thread. */
    override suspend fun capture(): ByteArray? {
        val bitmap = draw() ?: return null
        return try {
            withContext(encoding) { png(bitmap) }
        } finally {
            bitmap.recycle()
        }
    }

    private fun draw(): Bitmap? {
        val width = webView.width
        val height = webView.height
        if (width <= 0 || height <= 0) return null
        val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
        val canvas = Canvas(bitmap)
        // The page is scrolled inside the view: draw what shows, not the top of the page.
        canvas.translate(-webView.scrollX.toFloat(), -webView.scrollY.toFloat())
        webView.draw(canvas)
        return bitmap
    }

    private companion object {
        @WorkerThread
        fun png(bitmap: Bitmap): ByteArray? = ByteArrayOutputStream().use { out ->
            if (bitmap.compress(Bitmap.CompressFormat.PNG, PNG_QUALITY, out)) out.toByteArray() else null
        }

        /** Ignored for PNG (lossless). */
        const val PNG_QUALITY = 100
    }
}
