// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class OnboardingStepTest {

    @Test
    fun aFreshInstallStartsOnTheWelcome() {
        assertEquals(OnboardingStep.Welcome, OnboardingStep.resume(stored = null, paired = false))
    }

    @Test
    fun anInstallWithAnEnginePairedBeforeTheFirstRunExistedNeverSeesIt() {
        assertEquals(OnboardingStep.Done, OnboardingStep.resume(stored = null, paired = true))
    }

    @Test
    fun aFinishedFirstRunIsNotShownAgainEvenWithoutEngines() {
        assertEquals(OnboardingStep.Done, OnboardingStep.resume(OnboardingStep.Done, paired = false))
        assertEquals(OnboardingStep.Done, OnboardingStep.resume(OnboardingStep.Done, paired = true))
    }

    @Test
    fun anInterruptedFirstRunGoesOnWhereItStopped() {
        assertEquals(OnboardingStep.Welcome, OnboardingStep.resume(OnboardingStep.Welcome, paired = false))
        assertEquals(OnboardingStep.Pairing, OnboardingStep.resume(OnboardingStep.Pairing, paired = false))
        assertEquals(OnboardingStep.VoiceTest, OnboardingStep.resume(OnboardingStep.VoiceTest, paired = true))
        assertEquals(OnboardingStep.Alerts, OnboardingStep.resume(OnboardingStep.Alerts, paired = true))
        assertEquals(OnboardingStep.Final, OnboardingStep.resume(OnboardingStep.Final, paired = true))
    }

    @Test
    fun withAnEnginePairedItNeverGoesBackToTheWelcome() {
        assertEquals(OnboardingStep.VoiceTest, OnboardingStep.resume(OnboardingStep.Welcome, paired = true))
        assertEquals(OnboardingStep.VoiceTest, OnboardingStep.resume(OnboardingStep.Pairing, paired = true))
    }

    @Test
    fun theEngineUnpairedMidwayTakesItBackToPairing() {
        assertEquals(OnboardingStep.Pairing, OnboardingStep.resume(OnboardingStep.VoiceTest, paired = false))
        assertEquals(OnboardingStep.Pairing, OnboardingStep.resume(OnboardingStep.Alerts, paired = false))
        assertEquals(OnboardingStep.Pairing, OnboardingStep.resume(OnboardingStep.Final, paired = false))
    }

    @Test
    fun interruptedLegacySetupResumesAtVoice() {
        assertEquals(OnboardingStep.VoiceTest, OnboardingStep.fromKey("agents"))
    }

    @Test
    fun keysRoundTripAndAnUnknownOneIsNone() {
        OnboardingStep.entries.forEach { assertEquals(it, OnboardingStep.fromKey(it.key)) }
        assertNull(OnboardingStep.fromKey("later"))
        assertNull(OnboardingStep.fromKey(null))
    }
}
