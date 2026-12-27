// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.ClientDescription
import ai.koecode.koewire.Capability
import ai.koecode.koewire.DeviceCapability
import android.content.Context
import android.content.res.Configuration
import android.os.Build
import android.provider.Settings
import java.util.Locale

/** What this device tells every host (`hello.client`, `pairing.claim`), read fresh on each connection. */
object DeviceDescription {
    /** What the app does of what a KoeWire client may or may not do. */
    val CAPABILITIES: List<Capability> = listOf(
        Capability.DeviceRpc,
        // The loopback tunnel: the preview reaches the engine computer's localhost through the engine
        // (protocol/schema/koewire/README.md, «Transport»); the engine lets this device's tunnels in only while this connection is open.
        Capability.LocalhostTunnel,
        Capability.PushRelay,
        Capability.Deflate,
    )

    /** The device calls the app answers (`hello.device_capabilities`): the iPhone's, plus `open_url`. `editor`: the session's Files. */
    val DEVICE_CAPABILITIES: List<DeviceCapability> = listOf(
        DeviceCapability.Webview,
        DeviceCapability.Screenshot,
        DeviceCapability.ConsoleLogs,
        DeviceCapability.Clipboard,
        DeviceCapability.SelectSession,
        // `voice.end`: the agent of the session the user speaks to turns voice mode off.
        DeviceCapability.VoiceEnd,
        DeviceCapability.OpenUrl,
        DeviceCapability.Editor,
    )

    /** Smallest width from which Android lays out for tablets. */
    private const val TABLET_MIN_WIDTH_DP = 600

    fun of(context: Context): ClientDescription {
        val configuration = context.resources.configuration
        return ClientDescription(
            deviceName = deviceName(context),
            appVersion = appVersion(context),
            osVersion = "Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})",
            deviceModel = deviceModel(),
            isTablet = isTablet(configuration),
            capabilities = CAPABILITIES,
            deviceCapabilities = DEVICE_CAPABILITIES,
        )
    }

    /**
     * Whether the device is a tablet: its smallest width, which neither a rotation nor the keyboard changes, is a
     * tablet's, or the system lays it out as a large screen.
     */
    fun isTablet(configuration: Configuration): Boolean =
        configuration.smallestScreenWidthDp >= TABLET_MIN_WIDTH_DP ||
            (configuration.screenLayout and Configuration.SCREENLAYOUT_SIZE_MASK) >= Configuration.SCREENLAYOUT_SIZE_LARGE

    /** The name the user gave the device (Settings › About), or its model. */
    fun deviceName(context: Context): String =
        Settings.Global.getString(context.contentResolver, Settings.Global.DEVICE_NAME)?.trim()?.takeIf { it.isNotEmpty() }
            ?: deviceModel()

    private fun deviceModel(): String {
        val model = Build.MODEL.orEmpty().trim()
        val manufacturer = Build.MANUFACTURER.orEmpty().trim()
        return when {
            model.isEmpty() -> manufacturer.ifEmpty { "Android" }
            manufacturer.isEmpty() || model.startsWith(manufacturer, ignoreCase = true) -> model
            else -> "${manufacturer.replaceFirstChar { it.titlecase(Locale.ROOT) }} $model"
        }
    }

    private fun appVersion(context: Context): String =
        runCatching { context.packageManager.getPackageInfo(context.packageName, 0).versionName }.getOrNull() ?: "0"
}
