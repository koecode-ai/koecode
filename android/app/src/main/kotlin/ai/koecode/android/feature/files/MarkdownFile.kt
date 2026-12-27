// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.R
import ai.koecode.android.feature.chat.AgentMarkdown
import ai.koecode.android.feature.common.rememberSessionUriHandler
import ai.koecode.state.SessionRef
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Code
import androidx.compose.material.icons.filled.Visibility
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.dp
import java.net.URI

internal fun String.isMarkdownFile() = substringAfterLast('.', "").lowercase() in setOf("md", "markdown")

internal fun webLink(value: String): Boolean = runCatching {
    val uri = URI(value)
    uri.scheme?.lowercase() in setOf("http", "https") && !uri.host.isNullOrEmpty()
}.getOrDefault(false)

@Composable
internal fun MarkdownButton(formatted: Boolean, toggle: () -> Unit) {
    IconButton(onClick = toggle) {
        Icon(
            if (formatted) Icons.Filled.Code else Icons.Filled.Visibility,
            stringResource(if (formatted) R.string.files_show_source else R.string.files_show_markdown),
        )
    }
}

@Composable
internal fun MarkdownLayers(ref: SessionRef, source: String?, modifier: Modifier, editor: @Composable (Modifier) -> Unit) {
    Box(modifier) {
        val hidden = Modifier.graphicsLayer { alpha = 0f }.clearAndSetSemantics {}
        editor(if (source == null) Modifier.fillMaxSize() else Modifier.fillMaxSize().then(hidden))
        if (source != null) {
            val system = rememberSessionUriHandler(ref)
            val safe = remember(system) {
                object : UriHandler {
                    override fun openUri(uri: String) {
                        if (webLink(uri)) system.openUri(uri)
                    }
                }
            }
            CompositionLocalProvider(LocalUriHandler provides safe) {
                AgentMarkdown(source, Modifier.fillMaxSize().padding(12.dp), lazyDocument = true)
            }
        }
    }
}
