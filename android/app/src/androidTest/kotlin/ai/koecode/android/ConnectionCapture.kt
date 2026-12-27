// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import android.graphics.Color
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.LocalActivity
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import org.junit.rules.ExternalResource

// DateUtils uses the process locale even when the strings come from Spanish resources.
internal class ConnectionCaptureLocale : ExternalResource() {
    private val previous = Locale.getDefault()

    override fun before() {
        if (connectionShots) Locale.setDefault(Locale.forLanguageTag("es-ES"))
    }

    override fun after() {
        if (connectionShots) Locale.setDefault(previous)
    }
}

internal val connectionShots: Boolean
    get() = InstrumentationRegistry.getArguments().getString("connectionShots") == "true"

// The Compose test activity bypasses MainActivity, including its system bar theme.
@Composable
internal fun ConnectionCaptureBars(dark: Boolean) {
    if (!connectionShots) return
    val activity = LocalActivity.current as ComponentActivity
    LaunchedEffect(activity, dark) {
        val style = if (dark) SystemBarStyle.dark(Color.TRANSPARENT)
            else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
        activity.enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
    }
}
