// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.plan.StepFolding
import ai.koecode.android.feature.plan.StepTableLayout
import ai.koecode.android.feature.plan.StepTree
import ai.koecode.android.feature.plan.planTexts
import ai.koecode.android.feature.plan.stepColumns
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepLaunch
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.ui.theme.KoeCodeTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.dp
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

class PlanModelWidthTest {
    @get:Rule val compose = createComposeRule()

    @Test
    fun modelColumnFitsTheWidestVisibleName() {
        val names = listOf("GPT-6.3 Astra", "Opus 5.5", "Predeterminado")
        val steps = names.mapIndexed { i, name ->
            PlanStep(
                id = "s$i", number = i + 1L, title = "Step $i", kind = PlanStepKind.Work, mode = PlanStepMode.Serial,
                dependsOn = emptyList(), checkpoint = false, planner = false, workspace = false, auto = false,
                status = PlanStepStatus.Done, launch = PlanStepLaunch(agent = if (i == 0) "codex" else "claude_code", model = name),
            )
        }
        val tree = StepTree.of(
            Plan(
                id = "p", projectId = "p", number = 1, title = "Store", goal = "", status = PlanStatus.Running,
                createdAt = 0, steps = steps,
            ),
        )
        var measured = 0
        var expected = 0
        compose.setContent {
            KoeCodeTheme {
                val columns = stepColumns(StepTableLayout.Wide, 1080.dp, tree, StepFolding(), planTexts(), null)
                val style = MaterialTheme.typography.bodyMedium
                val measurer = rememberTextMeasurer()
                expected = names.maxOf { measurer.measure(it, style).size.width }
                measured = with(LocalDensity.current) { columns.model.roundToPx() }
            }
        }
        compose.runOnIdle { assertEquals(expected, measured) }
    }
}
