// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalUriHandler

internal fun privacyPolicyUrl(language: String): String =
    if (language == "es") "https://koecode.ai/privacy-es" else "https://koecode.ai/privacy-en"

@Composable
internal fun privacyPolicyAction(): () -> Unit {
    val handler = LocalUriHandler.current
    val url = privacyPolicyUrl(LocalConfiguration.current.locales[0].language)
    return { handler.openUri(url) }
}
