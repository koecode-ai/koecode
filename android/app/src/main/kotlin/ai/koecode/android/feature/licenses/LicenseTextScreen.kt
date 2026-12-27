// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.licenses

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.testtags.LicensesTestTags
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * A component's license in full (Settings › Licencias › a row): its notice, what it is for, its website and the
 * license's text, reflowed to the screen's width, one paragraph per item so the GPL's 35 KB scroll smoothly.
 */
@Composable
fun LicenseTextScreen(componentId: String, onBack: () -> Unit) {
    val catalog by rememberLicenseCatalog()
    val component = catalog?.component(componentId)
    val assets = LocalContext.current.assets
    val paragraphs by produceState<List<String>>(initialValue = emptyList(), component) {
        val found = component ?: return@produceState
        value = withContext(Dispatchers.IO) {
            LicenseCatalog.paragraphs(LicenseCatalog.licenseText(assets, found))
        }
    }
    val uriHandler = LocalUriHandler.current
    KcScaffold(topBar = { BackTopBar(title = component?.name.orEmpty(), onBack = onBack) }) { padding ->
        val shown = component ?: return@KcScaffold
        LazyColumn(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .testTag(LicensesTestTags.TEXT),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            item(key = "header") {
                Text(text = stringResource(R.string.license_label, shown.license), style = MaterialTheme.typography.titleSmall)
            }
            licenseNote(shown.id)?.let { note ->
                item(key = "note") { Text(text = stringResource(note), style = MaterialTheme.typography.bodyMedium) }
            }
            item(key = "notice") { Text(text = shown.notice, style = MaterialTheme.typography.bodyMedium) }
            item(key = "website") {
                TextButton(onClick = { uriHandler.openUri(shown.url) }) {
                    Text(text = stringResource(R.string.license_website))
                }
            }
            itemsIndexed(paragraphs, key = { index, _ -> "paragraph_$index" }) { _, paragraph ->
                Text(text = paragraph, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}
