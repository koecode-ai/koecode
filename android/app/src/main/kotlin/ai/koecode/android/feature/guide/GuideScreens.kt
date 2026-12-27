// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.guide

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.chat.AgentMarkdown
import ai.koecode.android.settings.AppVersion
import ai.koecode.android.settings.WhatsNew
import ai.koecode.testtags.GuideTestTags
import ai.koecode.testtags.WhatsNewTestTags
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** The widest the guide's text grows on a wide screen: centred, a comfortable reading width. */
private val ReadingWidth = 560.dp

/** Settings › Help and About › User Guide: the guide's sections, as its index has them, each with its pages; What's new is one of them. */
@Composable
fun GuideScreen(onPage: (GuidePage) -> Unit, onWhatsNew: () -> Unit, onBack: () -> Unit) {
    val language = stringResource(R.string.content_language)
    val assets = LocalContext.current.assets
    val index by produceState(initialValue = null as GuideIndex?) {
        value = withContext(Dispatchers.IO) { GuideIndex.bundled(assets) }
    }
    KcScaffold(topBar = { BackTopBar(title = stringResource(R.string.guide), onBack = onBack) }) { padding ->
        Reading(Modifier.padding(padding), tag = GuideTestTags.SCREEN, contentPadding = PaddingValues(vertical = 8.dp), spacing = 0.dp) {
            index?.sections?.forEach { section ->
                Text(
                    text = section.title(language),
                    style = MaterialTheme.typography.titleSmall,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier
                        .padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 4.dp)
                        .semantics { heading() }
                        .testTag(GuideTestTags.section(section.id)),
                )
                section.pages.forEach { page ->
                    val whatsNew = page.page == GuidePage.WhatsNew
                    ListItem(
                        headlineContent = { Text(text = page.title(language)) },
                        leadingContent = GuideIcons.of(page.symbol)?.let { icon -> { Icon(icon, contentDescription = null) } },
                        modifier = Modifier
                            .clickable { if (whatsNew) onWhatsNew() else onPage(page.page) }
                            .testTag(if (whatsNew) GuideTestTags.WHATS_NEW else GuideTestTags.page(page.id)),
                    )
                }
            }
        }
    }
}

/** One page of the guide, in the app's language; its `koe-guide:` links open other pages ([onPage]). */
@Composable
fun GuidePageScreen(pageId: String, onPage: (GuidePage) -> Unit, onBack: () -> Unit) {
    val page = GuidePage(pageId)
    val language = stringResource(R.string.content_language)
    val assets = LocalContext.current.assets
    val content by produceState<Pair<GuideIndex.Page?, String?>>(initialValue = null to null, page, language) {
        value = withContext(Dispatchers.IO) {
            GuideIndex.bundled(assets)?.page(page) to BundledText.read(assets, page::path, language)
        }
    }
    val (entry, text) = content
    val system = LocalUriHandler.current
    val links = remember(system, onPage) {
        object : UriHandler {
            override fun openUri(uri: String) {
                GuidePage.ofLink(uri)?.let(onPage) ?: system.openUri(uri)
            }
        }
    }
    KcScaffold(topBar = { BackTopBar(title = entry?.title(language).orEmpty(), onBack = onBack) }) { padding ->
        Reading(Modifier.padding(padding), tag = GuideTestTags.PAGE) {
            text?.let {
                CompositionLocalProvider(LocalUriHandler provides links) {
                    AgentMarkdown(text = it, modifier = Modifier.fillMaxWidth())
                }
            }
        }
    }
}

/**
 * What's new: the notes of [versions], newest first, with a heading per version when there are several. After an
 * update ([afterUpdate]) it ends in «Continue»; from Settings it is only read.
 */
@Composable
fun WhatsNewScreen(versions: List<AppVersion>, afterUpdate: Boolean, onClose: () -> Unit) {
    val language = stringResource(R.string.content_language)
    val assets = LocalContext.current.assets
    val notes by produceState(initialValue = emptyList<Pair<AppVersion, String>>(), versions, language) {
        value = withContext(Dispatchers.IO) {
            versions.mapNotNull { version -> BundledText.read(assets, { lang -> WhatsNew.path(version, lang) }, language)?.let { version to it } }
        }
    }
    val title = versions.singleOrNull()?.let { stringResource(R.string.whats_new_version_title, it.toString()) }
        ?: stringResource(R.string.whats_new_title)
    KcScaffold(topBar = { BackTopBar(title = title, onBack = onClose) }) { padding ->
        Reading(Modifier.padding(padding), tag = WhatsNewTestTags.SCREEN) {
            if (versions.isEmpty()) {
                Text(text = stringResource(R.string.whats_new_none), style = MaterialTheme.typography.bodyLarge)
            }
            notes.forEach { (version, text) ->
                if (versions.size > 1) {
                    Text(
                        text = stringResource(R.string.whats_new_version_title, version.toString()),
                        style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.testTag(WhatsNewTestTags.version(version.toString())),
                    )
                }
                AgentMarkdown(text = text, modifier = Modifier.fillMaxWidth().testTag(WhatsNewTestTags.notes(version.toString())))
            }
            if (afterUpdate) {
                Button(onClick = onClose, modifier = Modifier.fillMaxWidth().testTag(WhatsNewTestTags.CONTINUE)) {
                    Text(text = stringResource(R.string.whats_new_continue))
                }
            }
        }
    }
}

/** A scrolling column centred within the reading width. */
@Composable
private fun Reading(
    modifier: Modifier,
    tag: String,
    contentPadding: PaddingValues = PaddingValues(horizontal = 16.dp, vertical = 16.dp),
    spacing: Dp = 16.dp,
    content: @Composable ColumnScope.() -> Unit,
) {
    Box(modifier = modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        Column(
            modifier = Modifier
                .widthIn(max = ReadingWidth)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(contentPadding)
                .testTag(tag),
            verticalArrangement = Arrangement.spacedBy(spacing),
            content = content,
        )
    }
}
