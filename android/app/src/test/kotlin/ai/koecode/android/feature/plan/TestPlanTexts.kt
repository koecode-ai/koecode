// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.R
import ai.koecode.android.text.AppStrings
import java.util.Locale

/** [PlanTexts] over the texts the build packages ([AppStrings]), without Android. */
internal object TestPlanTexts {
    val spanish: PlanTexts by lazy { PlanTexts(Locale.forLanguageTag("es-ES"), AppStrings.spanishString, plural("values-es")) }
    val english: PlanTexts by lazy { PlanTexts(Locale.ENGLISH, AppStrings.englishString, plural("values")) }

    private val names: Map<Int, String> by lazy { R.plurals::class.java.fields.associate { it.getInt(null) to it.name } }

    /** `getQuantityString` of both languages: one, or any other number. */
    private fun plural(folder: String): (Int, Int) -> String = { id, count ->
        AppStrings.plurals(folder, names.getValue(id)).getValue(if (count == 1) "one" else "other")
    }
}
