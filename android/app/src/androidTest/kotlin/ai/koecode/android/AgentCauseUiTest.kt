// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.common.blockText
import ai.koecode.android.feature.plan.AgentHolds
import ai.koecode.android.feature.plan.planTexts
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.engine.*
import ai.koecode.koewire.PlanAgentHold
import ai.koecode.koewire.PlanHoldCause
import ai.koecode.koewire.SessionBlockReason
import android.content.res.Configuration
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.Text
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.collectAsState
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class AgentCauseUiTest {
    @get:Rule val compose = createComposeRule()

    @Test fun agentFailuresWhileConnected() {
        val projection = ConnectionPresentation()
        val info = ConnectionInfo(4, true, null, "", null, "client", null, capabilities = emptySet(), maxFrameBytes = 1, lastSeq = 0)
        projection.accept(ConnectionState.Connected(ConnectionRoute.Host("a"), info))
        val text = ai.koecode.koewire.Text("alert_blocked_service", text = "service")
        val holds = listOf(PlanHoldCause.Network, PlanHoldCause.Service).map {
            PlanAgentHold("Codex", it, retryAt = 3_720_000, text = text)
        }
        compose.setContent {
            val context = LocalContext.current
            val config = Configuration(LocalConfiguration.current).apply { setLocale(Locale.forLanguageTag("es-ES")) }
            CompositionLocalProvider(LocalResources provides context.createConfigurationContext(config).resources) {
                if (projection.notice.collectAsState().value == ConnectionNotice.Connected) Column {
                    AgentHolds(holds, planTexts())
                    Text(blockText(SessionBlockReason.Network, null))
                    Text(blockText(SessionBlockReason.Service, null))
                }
            }
        }
        for (expected in listOf("Sin conexión con el servicio de Codex", "El servicio del agente ha fallado", "Sin conexión con el servicio del agente", "servicio caído")) {
            compose.onAllNodesWithText(expected, substring = true).assertCountEquals(1)
        }
        assertEquals(ConnectionNotice.Connected, projection.notice.value)
    }
}
