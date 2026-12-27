// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.guide.GuideIndex
import ai.koecode.android.feature.guide.GuidePage
import ai.koecode.testtags.GuideTestTags
import ai.koecode.testtags.PlanTestTags
import ai.koecode.testtags.ProjectHeaderTestTags
import ai.koecode.testtags.SessionsTestTags
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextInput
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The plan view on the emulator, against the fake KoeWire engine playing «demo» (its plan: testing/fake-engine
 * FakeDomain.demoPlan, made of steps, needing the user for two steps of a parallel branch, one with a question and
 * one that cannot go on): the project's card counts its steps and opens the view with its steps; the question is
 * answered with a text and the other step skipped after confirming, each on its own screen, opened from its card; then
 * the plan runs again, is paused, resumed and aborted after confirming. Each decision shows through the engine's
 * `plan.upsert`. The demo's second plan, with no steps yet, says where they come from and is not launched. The second
 * engine's long plan keeps its blocks as they were left; its contract is approved, or sent back with what was written to
 * it, and its completed plan integrated.
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class PlanViewUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    @Test
    fun theCardOpensThePlanWhereAStoppedStepIsAnsweredAnotherSkippedAndThePlanRun() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.showProjectOf(koecode)

        // The project's card counts the steps finished of all; it opens the view: the plan's whole title, its
        // status, its steps done of all, and the steps.
        ui.scrollTo(SessionsTestTags.plan(1))
        ui.waitFor(hasText(context.getString(R.string.plan_steps_progress, 2, 7)) and hasAnyAncestor(hasTestTag(SessionsTestTags.plan(1))))
        ui.tap(SessionsTestTags.plan(1))
        ui.waitForTag(PlanTestTags.VIEW)
        ui.waitFor(hasText("Modo oscuro") and hasAnyAncestor(hasTestTag(PlanTestTags.TITLE)))
        ui.waitFor(hasText(context.getString(R.string.plan_status_needs_attention)) and hasTestTag(PlanTestTags.STATUS))
        ui.waitFor(hasText(context.resources.getQuantityString(R.plurals.plan_steps_settled, 7, 2, 7)) and hasTestTag(PlanTestTags.PROGRESS))
        scrollPlanTo(PlanTestTags.planStep(7))
        ui.waitForTag(PlanTestTags.planStep(1))
        compose.onNode(hasTestTag(PlanTestTags.VIEW)).performScrollToIndex(0)

        // The project screens' header: «Plan», and «?» to the guide's page on plans, and back.
        ui.waitFor(hasTestTag(ProjectHeaderTestTags.TITLE) and hasText(context.getString(R.string.project_tab_plan)))
        ui.tap(ProjectHeaderTestTags.HELP)
        ui.waitForTag(GuideTestTags.PAGE)
        // The page's title, from the guide's generated index.
        val title = GuideIndex.bundled(context.assets)!!.page(GuidePage.Plans)!!.title(context.getString(R.string.content_language))
        ui.waitFor(hasText(title))
        app.back()
        ui.waitForTag(PlanTestTags.VIEW)

        // The step with a question: its card opens it on its own screen, and a text answers it; its card goes.
        ui.tap(PlanTestTags.stoppedStep(4))
        ui.waitForTag(PlanTestTags.STEP)
        ui.waitFor(hasText("El logo se queda claro", substring = true) and hasAnyAncestor(hasTestTag(PlanTestTags.STEP_STOP)))
        ui.tap(PlanTestTags.STEP_WRITE)
        ui.waitForTag(PlanTestTags.STEP_ANSWER)
        compose.onNode(hasTestTag(PlanTestTags.STEP_ANSWER)).performTextInput("Claro, con su versión para fondo oscuro")
        ui.tap(PlanTestTags.STEP_SEND)
        ui.waitUntilGone(hasTestTag(PlanTestTags.STEP_STOP))
        app.back()
        ui.waitForTag(PlanTestTags.VIEW)
        ui.waitUntilGone(hasTestTag(PlanTestTags.stoppedStep(4)))

        // The step that cannot go on: skipped from «⋮» once confirmed. No step waits, so the plan runs again.
        ui.tap(PlanTestTags.stoppedStep(5))
        ui.tap(PlanTestTags.STEP_MENU)
        ui.tap(PlanTestTags.STEP_SKIP)
        ui.waitForTag(PlanTestTags.CONFIRM_SKIP)
        compose.onNode(hasText(context.getString(R.string.plan_step_skip)) and hasAnyAncestor(hasTestTag(PlanTestTags.CONFIRM_SKIP))).performClick()
        ui.waitUntilGone(hasTestTag(PlanTestTags.STEP_STOP))
        app.back()
        ui.waitForTag(PlanTestTags.VIEW)
        ui.waitUntilGone(hasTestTag(PlanTestTags.stoppedStep(5)))
        ui.waitFor(hasText(context.getString(R.string.plan_status_running)) and hasTestTag(PlanTestTags.STATUS))
        ui.waitFor(hasText(context.resources.getQuantityString(R.plurals.plan_steps_settled, 7, 3, 7)) and hasTestTag(PlanTestTags.PROGRESS))

        // The header: pause, then resume; aborting is in «⋯», after confirming.
        ui.tap(PlanTestTags.PAUSE)
        ui.waitForTag(PlanTestTags.RESUME)
        ui.tap(PlanTestTags.RESUME)
        ui.waitForTag(PlanTestTags.PAUSE)
        ui.tap(PlanTestTags.MENU)
        ui.tap(PlanTestTags.ABORT)
        ui.waitForTag(PlanTestTags.CONFIRM_ABORT)
        // The dialog's title says the same as its button.
        compose.onNode(hasText(context.getString(R.string.plan_abort)) and hasClickAction() and hasAnyAncestor(hasTestTag(PlanTestTags.CONFIRM_ABORT))).performClick()
        ui.waitFor(hasText(context.getString(R.string.plan_status_aborted)) and hasTestTag(PlanTestTags.STATUS))
        ui.waitUntilGone(hasTestTag(PlanTestTags.PAUSE))
    }

    @Test
    fun theTableStaysAsItWasLeftBehindAStepAndWhenTheScreenIsMadeAgain() {
        // Every block starts folded.
        openLongPlan()
        ui.waitUntilGone(hasTestTag(PlanTestTags.planStep(REVIEW)))
        ui.tap(PlanTestTags.UNFOLD_ALL)
        showStep(REVIEW)
        ui.tap(PlanTestTags.planStep(REVIEW))
        ui.waitForTag(PlanTestTags.STEP)
        ui.waitUntilGone(hasTestTag(PlanTestTags.VIEW))
        // What followed the review, which did not pass.
        ui.waitForTag(PlanTestTags.STEP_SEQUEL)

        // Made again, the step is still open; behind it, the table unfolded and at the same place.
        app.activity!!.recreate()
        ui.waitForTag(PlanTestTags.STEP)
        app.back()
        ui.waitForTag(PlanTestTags.planStep(REVIEW))

        app.activity!!.recreate()
        ui.waitForTag(PlanTestTags.planStep(REVIEW))
        scrollPlanTo(PlanTestTags.UNFOLD_ALL)
        ui.tap(PlanTestTags.UNFOLD_ALL)
        showStep(AFTER_REVIEW_BLOCK)
        ui.waitUntilGone(hasTestTag(PlanTestTags.planStep(REVIEW)))
    }

    @Test
    fun aContractIsApprovedAndACompletedPlanIntegrated() {
        openLongPlan()
        scrollPlanTo(PlanTestTags.stoppedStep(CONTRACT))
        ui.tap(PlanTestTags.stoppedStep(CONTRACT))
        ui.waitFor(hasTestTag(PlanTestTags.STEP_AS_IS) and isEnabled())
        ui.tap(PlanTestTags.STEP_AS_IS)
        ui.waitUntilGone(hasTestTag(PlanTestTags.STEP_STOP))
        app.back()
        ui.waitForTag(PlanTestTags.VIEW)
        scrollPlanTo(PlanTestTags.UNFOLD_ALL)
        scrollPlanTo(PlanTestTags.TITLE)
        ui.waitUntilGone(hasTestTag(PlanTestTags.stoppedStep(CONTRACT)))

        ui.tap(PlanTestTags.TITLE)
        ui.tap(PlanTestTags.pickerPlan(COMPLETED_PLAN))
        ui.waitForTag(PlanTestTags.TO_INTEGRATE)
        ui.tap(PlanTestTags.INTEGRATE)
        ui.waitFor(hasText(context.getString(R.string.plan_status_merged)) and hasTestTag(PlanTestTags.STATUS))
        ui.waitUntilGone(hasTestTag(PlanTestTags.INTEGRATE))
        // Its cost is folded away at the end.
        scrollPlanTo(PlanTestTags.MORE_DATA)
        ui.waitUntilGone(hasText(context.getString(R.string.plan_data_cost)))
        ui.tap(PlanTestTags.MORE_DATA)
        compose.onNode(hasTestTag(PlanTestTags.VIEW)).performScrollToNode(hasText(context.getString(R.string.plan_data_cost)))
    }

    @Test
    fun theChangesAskedOfAContractStayWrittenUntilTheyAreSent() {
        openLongPlan()
        scrollPlanTo(PlanTestTags.stoppedStep(CONTRACT))
        ui.tap(PlanTestTags.stoppedStep(CONTRACT))
        ui.waitFor(hasTestTag(PlanTestTags.STEP_WRITE) and isEnabled())
        ui.tap(PlanTestTags.STEP_WRITE)
        ui.waitForTag(PlanTestTags.STEP_ANSWER)
        compose.onNode(hasTestTag(PlanTestTags.STEP_ANSWER)).assertIsFocused().performTextInput("Falta buscar sin red")
        ui.tap(PlanTestTags.STEP_CANCEL)
        app.back()
        ui.waitForTag(PlanTestTags.VIEW)
        scrollPlanTo(PlanTestTags.stoppedStep(CONTRACT))
        ui.tap(PlanTestTags.stoppedStep(CONTRACT))
        app.activity!!.recreate()
        ui.waitFor(hasTestTag(PlanTestTags.STEP_WRITE) and isEnabled())
        ui.tap(PlanTestTags.STEP_WRITE)
        ui.waitFor(hasTestTag(PlanTestTags.STEP_ANSWER) and hasText("Falta buscar sin red"))
        ui.tap(PlanTestTags.STEP_SEND)
        ui.waitUntilGone(hasTestTag(PlanTestTags.STEP_STOP))
    }

    /** The second engine's plan, of more than forty steps in blocks, with a contract to approve. */
    private fun openLongPlan() {
        ui.showProjectOf(FakeHosts.ref(graph, app.hosts.second.id, "backend"))
        ui.scrollTo(SessionsTestTags.plan(LONG_PLAN))
        ui.tap(SessionsTestTags.plan(LONG_PLAN))
        ui.waitForTag(PlanTestTags.VIEW)
        scrollPlanTo(PlanTestTags.UNFOLD_ALL)
    }

    private fun scrollPlanTo(tag: String) {
        compose.onNode(hasTestTag(PlanTestTags.VIEW)).performScrollToNode(hasTestTag(tag))
    }

    private fun showStep(number: Long) {
        scrollPlanTo(PlanTestTags.planStep(number))
        ui.waitForTag(PlanTestTags.planStep(number))
    }

    @Test
    fun aPlanWithNoStepsSaysWhereTheyComeFromAndIsNotLaunched() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.showProjectOf(koecode)

        // The demo's second plan, being defined with no steps yet (FakeDomain.demoEmptyPlan): its card has no count.
        ui.scrollTo(SessionsTestTags.plan(2))
        ui.tap(SessionsTestTags.plan(2))
        ui.waitForTag(PlanTestTags.VIEW)
        ui.waitFor(hasText("Exportar a PDF") and hasAnyAncestor(hasTestTag(PlanTestTags.TITLE)))
        ui.waitFor(hasText(context.getString(R.string.plan_status_drafting)) and hasTestTag(PlanTestTags.STATUS))
        ui.waitFor(hasText(context.getString(R.string.plan_no_steps)) and hasAnyAncestor(hasTestTag(PlanTestTags.NO_STEPS)))
        ui.waitUntilGone(hasTestTag(PlanTestTags.UNFOLD_ALL))
        ui.waitUntilGone(hasTestTag(PlanTestTags.PROGRESS))
        compose.onNode(hasTestTag(PlanTestTags.START)).assertIsNotEnabled()

        // From its title to the other plan of the project.
        ui.tap(PlanTestTags.TITLE)
        ui.waitForTag(PlanTestTags.PICKER)
        ui.waitFor(hasText(context.getString(R.string.plan_steps_progress, 2, 7)) and hasAnyAncestor(hasTestTag(PlanTestTags.pickerPlan(1))))
        ui.tap(PlanTestTags.pickerPlan(1))
        ui.waitFor(hasText("Modo oscuro") and hasAnyAncestor(hasTestTag(PlanTestTags.TITLE)))
    }

    private companion object {
        /** The long plans (testing/fake-engine LongPlan), and of the running one a review in its second block, the next block and the contract. */
        const val LONG_PLAN = 21L
        const val COMPLETED_PLAN = 20L
        const val CONTRACT = 36L
        const val REVIEW = 13L
        const val AFTER_REVIEW_BLOCK = 20L

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
