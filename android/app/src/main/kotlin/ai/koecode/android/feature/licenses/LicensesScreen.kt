// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.licenses

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.testtags.LicensesTestTags
import ai.koecode.ui.SectionHeader
import ai.koecode.ui.theme.KcScaffold
import androidx.annotation.StringRes
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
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
 * Settings › Licencias, as the iPhone's LicensesView: KoeCode's GPLv3 with the link
 * to its code, then every third-party component of the release with its license and notice. A row opens the
 * license's full text ([LicenseTextScreen]).
 */
@Composable
fun LicensesScreen(onLicense: (String) -> Unit, onBack: () -> Unit) {
    val catalog by rememberLicenseCatalog()
    val uriHandler = LocalUriHandler.current
    KcScaffold(topBar = { BackTopBar(title = stringResource(R.string.settings_licenses), onBack = onBack) }) { padding ->
        val loaded = catalog ?: return@KcScaffold
        LazyColumn(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .testTag(LicensesTestTags.LIST),
        ) {
            item(key = LicenseCatalog.KOECODE) {
                Column {
                    SectionHeader(title = loaded.koecode.name)
                    Text(
                        text = loaded.koecode.notice,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp),
                    )
                    Text(
                        text = stringResource(R.string.licenses_koecode_free_software),
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                    )
                    ListItem(
                        headlineContent = { Text(text = stringResource(R.string.licenses_source_code)) },
                        supportingContent = { Text(text = loaded.koecode.url) },
                        modifier = Modifier
                            .clickable { uriHandler.openUri(loaded.koecode.url) }
                            .testTag(LicensesTestTags.SOURCE_CODE),
                    )
                    ListItem(
                        headlineContent = { Text(text = stringResource(R.string.licenses_koecode_license)) },
                        supportingContent = { Text(text = loaded.koecode.license) },
                        modifier = Modifier
                            .clickable { onLicense(loaded.koecode.id) }
                            .testTag(LicensesTestTags.KOECODE_LICENSE),
                    )
                    HorizontalDivider(modifier = Modifier.padding(vertical = 8.dp))
                    SectionHeader(title = stringResource(R.string.licenses_header))
                    Text(
                        text = stringResource(R.string.licenses_footer),
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = 16.dp),
                    )
                }
            }
            items(loaded.thirdParty, key = { it.id }) { component ->
                ListItem(
                    headlineContent = { Text(text = component.name) },
                    supportingContent = {
                        Column {
                            licenseNote(component.id)?.let { Text(text = stringResource(it)) }
                            Text(text = component.notice, style = MaterialTheme.typography.bodySmall)
                        }
                    },
                    trailingContent = { Text(text = component.license, style = MaterialTheme.typography.labelMedium) },
                    modifier = Modifier
                        .clickable { onLicense(component.id) }
                        .testTag(LicensesTestTags.component(component.id)),
                )
            }
        }
    }
}

/** The catalog, read from the assets off the main thread; null until it is. */
@Composable
internal fun rememberLicenseCatalog() = LocalContext.current.assets.let { assets ->
    produceState<LicenseCatalog?>(initialValue = null, assets) {
        value = withContext(Dispatchers.IO) { LicenseCatalog.load(assets) }
    }
}

/** What a component is for in KoeCode, when its name does not say it. */
@StringRes
internal fun licenseNote(id: String): Int? = when (id) {
    "termux" -> R.string.license_note_termux
    "sherpa-onnx" -> R.string.license_note_sherpa_onnx
    "onnxruntime" -> R.string.license_note_onnxruntime
    "silero-vad" -> R.string.license_note_silero_vad
    "parakeet" -> R.string.license_note_parakeet
    "protobuf" -> R.string.license_note_protobuf
    "camerax" -> R.string.license_note_camerax
    "zxing-cpp" -> R.string.license_note_zxing_cpp
    else -> null
}
