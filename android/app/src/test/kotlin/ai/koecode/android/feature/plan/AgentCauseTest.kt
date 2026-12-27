// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.R
import ai.koecode.android.feature.common.blockReasonText
import ai.koecode.koewire.*
import java.time.ZoneOffset
import org.junit.Assert.*
import org.junit.Test

class AgentCauseTest {
    @Test fun causesComeFromTheWireEvenWithIdenticalText() {
        val text = Text("alert_blocked_service", mapOf("agent" to KoeValue.Str("Codex")), "service")
        val hold = PlanAgentHold("codex", PlanHoldCause.Network, retryAt = 3_720_000, text = text)
        val es = TestPlanTexts.spanish
        val en = TestPlanTexts.english
        assertEquals("Sin conexión con el servicio de Codex. El plan volverá a intentarlo a las 1:02.", es.hold(hold, ZoneOffset.UTC))
        assertTrue(en.hold(hold, ZoneOffset.UTC).startsWith("No connection to the service for Codex."))
        val service = hold.copy(cause = PlanHoldCause.Service)
        assertEquals(es.engine(text), es.hold(service))
        assertEquals(en.engine(text), en.hold(service))
        assertEquals(R.string.block_reason_service, blockReasonText(SessionBlockReason.Service))
        assertEquals(R.string.block_reason_network, blockReasonText(SessionBlockReason.Network))
    }
}
