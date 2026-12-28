// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.settings

import ai.koecode.android.feature.common.privacyPolicyAction
import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll

import ai.koecode.android.BuildConfig
import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.testtags.AboutTestTags
import ai.koecode.testtags.SettingsTestTags
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.HelpOutline
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material3.Icon
@Composable
fun AboutScreen(onGuide: () -> Unit, onNews: () -> Unit, onLicenses: () -> Unit, onHelp: () -> Unit, onBack: () -> Unit) {
    KcScaffold(
        topBar = { BackTopBar(title = stringResource(R.string.settings_help_about), onBack = onBack, onHelp = onHelp) },
    ) { padding ->
        Column(
            modifier = Modifier
                .settingsFrame(padding).settingsScroll()
                .testTag(AboutTestTags.SCREEN),
        ) {
            SettingsGroup(stringResource(R.string.app_name), Icons.Outlined.Info) {
                SettingsRow(
                    headlineContent = { Text(stringResource(R.string.about_version)) },
                    trailingContent = { Text(BuildConfig.VERSION_NAME) },
                    modifier = Modifier.testTag(AboutTestTags.VERSION),
                )
            }
            SettingsGroup(stringResource(R.string.help), Icons.Outlined.HelpOutline) {
                HelpLink(R.string.guide_open, SettingsTestTags.GUIDE, onGuide)
                HelpLink(R.string.whats_new_title, SettingsTestTags.WHATS_NEW, onNews)
                HelpLink(R.string.settings_licenses, SettingsTestTags.LICENSES, onLicenses)
                HelpLink(R.string.settings_privacy_policy, SettingsTestTags.PRIVACY_POLICY, privacyPolicyAction())
            }
        }
    }
}

@Composable
private fun HelpLink(label: Int, tag: String, onClick: () -> Unit) {
    SettingsRow(
        headlineContent = { Text(stringResource(label)) },
        trailingContent = { Icon(Icons.Filled.ChevronRight, null) },
        modifier = Modifier.clickable(onClick = onClick).testTag(tag),
    )
}
