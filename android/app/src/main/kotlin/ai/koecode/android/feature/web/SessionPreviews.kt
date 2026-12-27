// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.web

import ai.koecode.android.web.WebPage
import ai.koecode.android.web.WebPages
import ai.koecode.android.web.WebPreview
import ai.koecode.state.SessionRef
import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.CoroutineScope

/** Keep WebViews with their sessions across destinations, but never beyond the activity that created them. */
@Composable
internal fun rememberSessionPreviews(pages: WebPages, preview: WebPreview): SessionPreviews {
    val scope = rememberCoroutineScope()
    val sessions = remember(pages, preview) { SessionPreviews(pages, preview, scope) }
    LaunchedEffect(sessions) { pages.pages.collect(sessions::keepOpen) }
    DisposableEffect(sessions) { onDispose { sessions.close() } }
    return sessions
}

internal class SessionPreviews(
    val pages: WebPages,
    val preview: WebPreview,
    private val scope: CoroutineScope,
) {
    // Only detached views. Device calls and the proxy still belong exclusively to the screen.
    private data class Saved(val view: PreviewPage, val requestedUrl: String)
    private val idle = mutableMapOf<SessionRef, Saved>()
    private var closed = false

    fun attach(context: Context, ref: SessionRef, page: WebPage): PreviewPage {
        val saved = idle.remove(ref)
        val view = saved?.view ?: PreviewPage(context, ref, pages, preview, PageState(), scope)
        pages.attach(ref, view)
        if (saved == null) view.load(page.shownUrl)
        else if (saved.requestedUrl != page.url) view.load(page.url)
        return view
    }

    fun detach(ref: SessionRef, view: PreviewPage) {
        val current = pages.view(ref) === view
        val page = pages.page(ref)
        pages.detach(ref, view)
        if (!closed && current && WebPages.isSession(ref) && page != null && !page.closed) {
            idle[ref] = Saved(view, page.url)
        } else {
            view.destroy()
        }
    }

    fun keepOpen(open: Map<SessionRef, WebPage>) {
        idle.entries.removeAll { (ref, saved) ->
            if (open[ref]?.closed == false) false else {
                saved.view.destroy()
                true
            }
        }
    }

    fun close() {
        closed = true
        keepOpen(emptyMap())
    }
}
