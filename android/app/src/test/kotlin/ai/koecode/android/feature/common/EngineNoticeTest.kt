// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.text.AppStrings
import ai.koecode.connection.*
import ai.koecode.connection.engine.*
import ai.koecode.ui.theme.KcDarkColorScheme
import ai.koecode.ui.theme.KcLightColorScheme
import androidx.compose.ui.graphics.luminance
import java.io.File
import kotlinx.serialization.json.*
import org.junit.Assert.*
import org.junit.Test

class EngineNoticeTest {
    private val table = Json.parseToJsonElement(File(requireNotNull(System.getProperty("koecode.connectionNotices"))).readText()).jsonObject
    private fun JsonObject.text(name: String) = getValue(name).jsonPrimitive.content

    @Test fun noticeActionsAndHintsRemainLegibleOnCardsAndTooltips() {
        for (scheme in listOf(KcLightColorScheme, KcDarkColorScheme)) {
            for (background in listOf(scheme.surface, scheme.surfaceContainer, scheme.surfaceContainerHigh)) {
                for (foreground in listOf(scheme.connectionAccent, scheme.connectionHint)) {
                    val a = foreground.luminance() + 0.05f
                    val b = background.luminance() + 0.05f
                    assertTrue("$foreground on $background", maxOf(a, b) / minOf(a, b) >= 4.5f)
                }
            }
        }
    }

    @Test fun allRemoteSignalsUseTheSharedRemedyAndTheirOwnEngine() {
        val engines = mapOf("a" to "Mac", "b" to "PC")
        val projections = engines.mapValues { ConnectionPresentation() }
        val details = mutableSetOf<Int>()
        for (row in table.getValue("reasons").jsonArray.map { it.jsonObject }) {
            if (row.text("key") == "local_start_failed") continue
            for (signal in row.getValue("signals").jsonArray.map { it.jsonPrimitive.content }) {
                val error = when (signal) {
                    "macNeedsUpdate", "Incompatible.engine_older" -> ConnectionError.ProtocolIncompatible("", ProtocolSide.Engine)
                    "updateRequired", "Incompatible.app_older" -> ConnectionError.ProtocolIncompatible("", ProtocolSide.App)
                    "Unreachable", "unreachable" -> ConnectionError.Unreachable()
                    else -> ConnectionError.Unpaired("", PairingFailure.entries.single { it.name.equals(signal, ignoreCase = true) })
                }
                val state = when (error) {
                    is ConnectionError.Unpaired -> ConnectionState.Disconnected(error)
                    is ConnectionError.Unreachable -> ConnectionState.Unreachable(error, 10)
                    else -> ConnectionState.Incompatible(error)
                }
                val target = projections.getValue("b")
                target.accept(state)
                target.accept(ConnectionState.Connecting(ConnectionRoute.Tailcat))
                val failed = target.notice.value as ConnectionNotice.Failed
                assertEquals(row.text("key"), failed.reason.key)
                assertEquals(row.getValue("auto_retry").jsonPrimitive.boolean, error.reconnect)
                val notice = checkNotNull(failed.explain("b", engines.getValue("b")))
                assertEquals("b", notice.engineId)
                assertEquals("PC", notice.name)
                assertNull(projections.getValue("a").notice.value)
                assertEquals(row.text("title"), AppStrings.spanishString(notice.title))
                assertEquals(row.text("advice"), AppStrings.spanishString(notice.advice))
                assertEquals(row.text("action"), notice.primary?.key)
                assertEquals(table.text("secondary_action"), notice.secondary.key)
                val icon = row.getValue("icons").jsonObject.text("android").replace("_", "")
                assertEquals(icon, notice.icon?.name?.substringAfterLast('.')?.lowercase())
                if (error is ConnectionError.Unpaired) {
                    details.add(checkNotNull(notice.detail))
                    assertEquals(signal != "notPaired", notice.displayDetail != null)
                }
                for (id in listOfNotNull(notice.title, notice.advice, notice.detail, notice.primary?.label, notice.secondary.label)) {
                    assertTrue(AppStrings.englishString(id).isNotBlank())
                    assertTrue(AppStrings.spanishString(id).isNotBlank())
                }
            }
        }
        assertEquals(3, details.size)
        assertNull(ConnectionNotice.Connected.explain("a", "Mac"))
        for (attempt in listOf(ConnectionNotice.Connecting, ConnectionNotice.Reconnecting)) {
            assertNull(checkNotNull(attempt.explain("a", "Mac")).primary)
        }
    }
}
