// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.settings

/** Persist the first run so an interrupted setup can resume after pairing. */
enum class OnboardingStep(val key: String) {
    Welcome("welcome"),
    Pairing("pairing"),
    VoiceTest("voice_test"),
    Alerts("alerts"),
    Final("final"),

    /** The first run is over (or never shown: the app already had an engine paired). */
    Done("done"),
    ;

    companion object {
        fun fromKey(key: String?): OnboardingStep? = if (key == "agents") VoiceTest else entries.firstOrNull { it.key == key }

        /**
         * Where the app starts, from the step [stored] (null when none was ever stored) and whether an engine is
         * paired ([paired]). Once a single time per install: an install with an engine paired before the first
         * run was stored (one from before it existed) never sees it; with an engine paired the welcome and the
         * pairing are behind; without one (unpaired meanwhile), the pairing is still ahead.
         */
        fun resume(stored: OnboardingStep?, paired: Boolean): OnboardingStep = when (stored) {
            Done -> Done
            null -> if (paired) Done else Welcome
            Welcome, Pairing -> if (paired) VoiceTest else stored
            VoiceTest, Alerts, Final -> if (paired) stored else Pairing
        }
    }
}
