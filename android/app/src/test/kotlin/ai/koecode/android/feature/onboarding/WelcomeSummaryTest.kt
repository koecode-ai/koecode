// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.onboarding

import ai.koecode.android.R
import ai.koecode.connection.engine.RemoteRoute
import ai.koecode.connection.testing.pairedEngine
import ai.koecode.connection.testing.tailcatAddress
import org.junit.Assert.assertEquals
import org.junit.Test

class WelcomeSummaryTest {
    @Test fun summaryUsesThePairedRouteAndIndependentVoiceAndNotificationResults() {
        val states = listOf(false, true)
        for (remote in states) for (voice in states) for (alerts in states) {
            val engine = pairedEngine(remote = if (remote) RemoteRoute(tailcatAddress(), null) else null)
            val summary = WelcomeSummary(engine, voice, alerts)
            assertEquals(engine.name, summary.name)
            assertEquals(if (remote) R.string.welcome_summary_any else R.string.welcome_summary_local, summary.connection)
            assertEquals(if (voice) R.string.welcome_summary_ready else R.string.welcome_summary_pending, summary.voiceState)
            assertEquals(if (alerts) R.string.welcome_summary_alerts_on else R.string.welcome_summary_alerts_off, summary.alertState)
            assertEquals(if (voice) R.string.all_setup_subtitle else R.string.welcome_follow, summary.subtitle)
            assertEquals(!(voice && alerts), summary.pending)
        }
    }
}
