// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.web

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.web.PreviewProblem
import ai.koecode.android.web.WebPage
import ai.koecode.android.web.WebPages
import ai.koecode.android.web.WebPreview
import ai.koecode.state.SessionRef
import ai.koecode.testtags.WebViewTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.theme.KcScaffold
import ai.koecode.ui.theme.appBackground
import android.view.View
import android.widget.FrameLayout
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * The web view of session [ref] (the iPhone's `WebPreviewScreen`): the page its
 * agent opened, kept in [sessions], with the progress on top and back, forward, the page's host and
 * reload below. While it is composed its view is the session's live one ([WebPages.attach]), and the
 * page's console goes to [WebPages] through the iPhone's script. The page loads as the agent wrote it: its
 * `localhost` is the engine computer's, through the engine proxy ([PreviewPage]). The × closes the page, here and
 * on every client ([WebPages.close]), and leaves.
 */
@Composable
internal fun WebViewScreen(
    ref: SessionRef,
    sessions: SessionPreviews,
    onBack: () -> Unit,
) {
    val webPages = sessions.pages
    val pages by webPages.pages.collectAsStateWithLifecycle()
    val page = pages[ref]
    KcScaffold(
        topBar = {
            BackTopBar(
                title = page?.shownTitle ?: stringResource(R.string.session_tab_web),
                onBack = onBack,
                actions = {
                    if (page != null && !page.closed) {
                        IconButton(
                            onClick = {
                                webPages.close(ref)
                                onBack()
                            },
                            modifier = Modifier.testTag(WebViewTestTags.CLOSE),
                        ) {
                            Icon(Icons.Filled.Close, contentDescription = stringResource(R.string.web_close))
                        }
                    }
                },
            )
        },
    ) { padding ->
        val modifier = Modifier.padding(padding).fillMaxSize()
        if (page == null) {
            EmptyState(message = stringResource(R.string.web_no_page), modifier = modifier)
        } else {
            // A link to another session's page reuses this destination (single top): its own view, then.
            key(ref) { PageContent(ref, page, sessions, modifier) }
        }
    }
}

@Composable
private fun PageContent(ref: SessionRef, page: WebPage, sessions: SessionPreviews, modifier: Modifier) {
    var live by remember { mutableStateOf<PreviewPage?>(null) }
    val state = live?.state ?: remember { PageState() }
    live?.let { PageLife(ref, it, sessions.preview) }
    // Back goes through the page's history first, as a browser.
    BackHandler(enabled = state.canGoBack) { live?.goBack() }

    Column(modifier) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            AndroidView(
                factory = { context ->
                    // Compose owns the container. The session can move its WebView into a new one.
                    FrameLayout(context).apply {
                        val view = sessions.attach(context, ref, page)
                        live = view
                        addView(view.webView)
                    }
                },
                modifier = Modifier.fillMaxSize().testTag(WebViewTestTags.PAGE),
                // Hidden under the preview's own page: a view that never loaded draws over the screen's background.
                update = { it.visibility = if (state.problem != null) View.INVISIBLE else View.VISIBLE },
                onRelease = {
                    it.removeAllViews()
                    live?.let { view -> sessions.detach(ref, view) }
                    live = null
                },
            )
            if (state.loading) {
                LinearProgressIndicator(
                    progress = { state.progress },
                    modifier = Modifier.fillMaxWidth().align(Alignment.TopCenter),
                )
            }
            val problem = state.problem
            val error = state.loadError
            when {
                problem != null -> LoadError(problemTitle(problem), problemMessage(problem), Modifier.matchParentSize())
                error != null && !state.loading -> LoadError(stringResource(R.string.webview_load_failed), error, Modifier.matchParentSize())
            }
        }
        PageToolbar(
            host = page.host.orEmpty(),
            state = state,
            onBack = { live?.goBack() },
            onForward = { live?.goForward() },
            onReload = { live?.reload() },
        )
    }
}

/**
 * While [previewPage] lives on screen: the session's live view ([WebPages.attach]), its proxy while the screen is
 * started, what waits for the proxy, and the engine's ports.
 */
@Composable
private fun PageLife(ref: SessionRef, previewPage: PreviewPage, preview: WebPreview) {
    // The proxy lives only while the preview is on screen with the app in the foreground.
    LifecycleStartEffect(previewPage) {
        previewPage.start()
        onStopOrDispose { previewPage.stop() }
    }
    LaunchedEffect(previewPage) { previewPage.followRoute() }
    LaunchedEffect(previewPage) { preview.engine.portsChanged(ref.engineId).collect(previewPage::portsChanged) }
}

@Composable
private fun problemTitle(problem: PreviewProblem): String = when (problem) {
    PreviewProblem.UpdateEngine -> stringResource(R.string.web_preview_update_engine_title)
    is PreviewProblem.PortNotServed -> stringResource(R.string.web_preview_port_not_served_title)
    PreviewProblem.TooManyConnections -> stringResource(R.string.web_preview_too_many_connections_title)
    PreviewProblem.EngineOffline -> stringResource(R.string.web_preview_engine_offline_title)
    PreviewProblem.Unavailable -> stringResource(R.string.web_preview_unavailable_title)
}

@Composable
private fun problemMessage(problem: PreviewProblem): String = when (problem) {
    PreviewProblem.UpdateEngine -> stringResource(R.string.web_preview_update_engine_message)
    // A port is a name, not a quantity: its digits as they are (never «5.173»).
    is PreviewProblem.PortNotServed -> stringResource(R.string.web_preview_port_not_served_message, problem.port.toString())
    PreviewProblem.TooManyConnections -> stringResource(R.string.web_preview_too_many_connections_message)
    PreviewProblem.EngineOffline -> stringResource(R.string.web_preview_engine_offline_message)
    PreviewProblem.Unavailable -> stringResource(R.string.web_preview_update_webview_message)
}

/** Back, forward, the page's host and reload (the iPhone's bottom toolbar). */
@Composable
private fun PageToolbar(host: String, state: PageState, onBack: () -> Unit, onForward: () -> Unit, onReload: () -> Unit) {
    Surface(color = MaterialTheme.colorScheme.surfaceContainer) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            IconButton(onClick = onBack, enabled = state.canGoBack) {
                Icon(Icons.AutoMirrored.Filled.KeyboardArrowLeft, contentDescription = stringResource(R.string.web_go_back))
            }
            IconButton(onClick = onForward, enabled = state.canGoForward) {
                Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = stringResource(R.string.web_go_forward))
            }
            Text(
                text = host,
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.Center,
                modifier = Modifier.weight(1f).testTag(WebViewTestTags.HOST),
            )
            IconButton(onClick = onReload) {
                Icon(Icons.Filled.Refresh, contentDescription = stringResource(R.string.web_reload))
            }
        }
    }
}

/**
 * «No se pudo cargar la página» and why (the iPhone's `WebLoadErrorOverlay`), over the whole page: WebView
 * draws its own error page where WKWebView stays blank, so it is covered.
 */
@Composable
private fun LoadError(title: String, message: String, modifier: Modifier) {
    Box(
        modifier = modifier.appBackground().testTag(WebViewTestTags.LOAD_ERROR),
        contentAlignment = Alignment.Center,
    ) {
        LoadErrorCard(title, message)
    }
}

@Composable
private fun LoadErrorCard(title: String, message: String) {
    Surface(
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surfaceContainerHigh,
        modifier = Modifier.padding(24.dp).widthIn(max = 320.dp),
    ) {
        Column(
            modifier = Modifier.padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Icon(Icons.Filled.Warning, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(text = title, style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
            Text(
                text = message,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
            )
        }
    }
}
