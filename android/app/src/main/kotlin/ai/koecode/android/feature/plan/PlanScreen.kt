// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.R
import ai.koecode.android.feature.chat.minuteClock
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ProjectScreen
import ai.koecode.android.feature.common.ProjectScreenTopBar
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.android.feature.guide.GuidePage
import ai.koecode.android.feature.sessions.planStatusText
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanSummary
import ai.koecode.testtags.PlanTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.FormSheet
import ai.koecode.ui.LoadingState
import ai.koecode.ui.MenuButton
import ai.koecode.ui.theme.KcScaffold
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.FormatListBulleted
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.StopCircle
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.delay

/**
 * A plan, to read and decide, the same as the iPhone's: the plan with its steps ([PlanOverview]) and, over it, the step
 * opened from a row or a card ([PlanStepScreen]), which back closes. The plan's page keeps its place and its folding
 * meanwhile.
 */
@Composable
fun PlanScreen(
    viewModel: PlanViewModel,
    onBack: () -> Unit,
    onHelp: (GuidePage) -> Unit = {},
    onOpenPlan: (String) -> Unit = {},
) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    val snackbar = rememberProblemSnackbar(viewModel)
    val states = rememberSaveableStateHolder()
    BackHandler(enabled = page.planStepId != null) { viewModel.openPlanStep(null) }
    AnimatedContent(targetState = page.planStepId, transitionSpec = { fadeIn() togetherWith fadeOut() }, label = "plan") { stepId ->
        val view = page.content.loaded
        if (stepId != null && view != null) {
            PlanStepScreen(stepId, view, page, viewModel, snackbar, onBack = { viewModel.openPlanStep(null) })
        } else {
            states.SaveableStateProvider("overview") { PlanOverview(viewModel, page, snackbar, onBack, onHelp, onOpenPlan) }
        }
    }
}

/**
 * The plan: «Plan» in the bar with «?» and «⋮» (abort, archive, delete); its title, its status and the one action due, its
 * goal and how far it is ([PlanHeader]); what waits for the person, in cards; what there is to know of it; its steps as a
 * table; and more of its data, folded.
 */
@Composable
private fun PlanOverview(
    viewModel: PlanViewModel,
    page: PlanPage,
    snackbar: SnackbarHostState,
    onBack: () -> Unit,
    onHelp: (GuidePage) -> Unit,
    onOpenPlan: (String) -> Unit,
) {
    val others by viewModel.otherPlans.collectAsStateWithLifecycle()
    val view = page.content.loaded
    var confirmingAbort by rememberSaveable { mutableStateOf(false) }
    var confirmingDelete by rememberSaveable { mutableStateOf(false) }
    KcScaffold(
        topBar = {
            ProjectScreenTopBar(ProjectScreen.Plan, title = stringResource(R.string.project_tab_plan), onHelp = onHelp, onBack = onBack) {
                if (view != null) {
                    PlanMenu(view, page.busy, onAbort = { confirmingAbort = true }, onArchive = viewModel::archive, onDelete = { confirmingDelete = true })
                }
            }
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        val modifier = Modifier.padding(padding)
        when (val content = page.content) {
            Loadable.Loading -> LoadingState(stringResource(R.string.loading), modifier)
            Loadable.Failed -> FailedState(stringResource(R.string.plan_load_failed), viewModel::retry, modifier)
            is Loadable.Loaded -> {
                val loaded = content.value
                if (loaded == null) Gone(onBack, modifier) else PlanBoard(loaded, page.busy, page.folding, others, viewModel, onOpenPlan, modifier)
            }
        }
    }
    if (view != null && confirmingAbort) {
        AlertDialog(
            onDismissRequest = { confirmingAbort = false },
            modifier = Modifier.testTag(PlanTestTags.CONFIRM_ABORT),
            title = { Text(stringResource(R.string.plan_abort)) },
            text = { Text(stringResource(R.string.plan_abort_confirm, view.plan.title)) },
            confirmButton = {
                TextButton(onClick = { confirmingAbort = false; viewModel.abort() }) { Text(stringResource(R.string.plan_abort), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmingAbort = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    if (view != null && page.asksUnreviewed) {
        AcceptUnreviewed(view, onAnswer = viewModel::answerUnreviewed)
    }
    if (view != null && confirmingDelete) {
        AlertDialog(
            onDismissRequest = { confirmingDelete = false },
            modifier = Modifier.testTag(PlanTestTags.CONFIRM_DELETE),
            title = { Text(stringResource(R.string.plan_delete)) },
            text = { Text(stringResource(R.string.plan_delete_confirm, view.plan.title)) },
            confirmButton = {
                TextButton(onClick = { confirmingDelete = false; viewModel.delete() }) { Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmingDelete = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

/** The engine integrated nothing: which steps left changes no review covers, and whether to integrate all the same. */
@Composable
private fun AcceptUnreviewed(view: PlanView, onAnswer: (Boolean) -> Unit) {
    val steps = view.stepTree.nodes.filter { it.unreviewed }.map { it.step }
    val texts = planTexts()
    AlertDialog(
        onDismissRequest = { onAnswer(false) },
        title = { Text(stringResource(R.string.plan_integrate_unreviewed_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp), modifier = Modifier.verticalScroll(rememberScrollState())) {
                // An engine may mark the plan without saying which steps.
                Text(stringResource(if (steps.isEmpty()) R.string.plan_unreviewed_help else R.string.plan_unreviewed_steps))
                steps.forEach { Text(PlanTexts.BULLET + texts.reference(it)) }
            }
        },
        confirmButton = {
            TextButton(onClick = { onAnswer(true) }) {
                Text(stringResource(R.string.plan_integrate_unreviewed_accept))
            }
        },
        dismissButton = { TextButton(onClick = { onAnswer(false) }) { Text(stringResource(R.string.cancel)) } },
    )
}

/** Deleted or archived while open: it says so, and goes back to the list. */
@Composable
private fun Gone(onBack: () -> Unit, modifier: Modifier) {
    LaunchedEffect(Unit) {
        delay(GONE_NOTICE_MS)
        onBack()
    }
    EmptyState(message = stringResource(R.string.plan_gone), modifier = modifier.testTag(PlanTestTags.GONE))
}

/** «⋯»: aborting, rare and final, waits here with its confirmation, beside archiving and deleting. */
@Composable
private fun PlanMenu(view: PlanView, busy: Boolean, onAbort: () -> Unit, onArchive: () -> Unit, onDelete: () -> Unit) {
    val running = view.plan.status == PlanStatus.Running || view.plan.status == PlanStatus.Paused
    MenuButton(rememberVectorPainter(Icons.Filled.MoreVert), stringResource(R.string.project_more), Modifier.testTag(PlanTestTags.MENU)) {
        if (view.canAbort) {
            item(
                stringResource(R.string.plan_abort),
                icon = rememberVectorPainter(Icons.Outlined.StopCircle),
                destructive = true,
                enabled = !busy,
                modifier = Modifier.testTag(PlanTestTags.ABORT),
                onClick = onAbort,
            )
            divider()
        }
        item(
            stringResource(R.string.plan_archive),
            icon = rememberVectorPainter(Icons.Outlined.Archive),
            enabled = !busy && !running,
            modifier = Modifier.testTag(PlanTestTags.ARCHIVE),
            onClick = onArchive,
        )
        item(
            stringResource(R.string.plan_delete),
            icon = rememberVectorPainter(Icons.Outlined.Delete),
            destructive = true,
            enabled = !busy && !running,
            modifier = Modifier.testTag(PlanTestTags.DELETE),
            onClick = onDelete,
        )
    }
}

@Composable
private fun PlanBoard(view: PlanView, busy: Boolean, folding: StepFolding, others: OtherPlans, viewModel: PlanViewModel, onOpenPlan: (String) -> Unit, modifier: Modifier) {
    var choosing by rememberSaveable { mutableStateOf(false) }
    val canChoose = (others.open + others.closed).any { it.id != view.plan.id }
    val tree = view.stepTree
    val texts = planTexts()
    val agents by viewModel.agents.collectAsStateWithLifecycle()
    val onBattery by viewModel.onBattery.collectAsStateWithLifecycle()
    val notices = remember(view, onBattery) { view.notices(onBattery) }
    val now = minuteClock().toEpochMilli()
    val actions = remember(viewModel) { StepTableActions(viewModel::toggleBlock, viewModel::toggleAllBlocks, viewModel::openPlanStep) }
    BoxWithConstraints(modifier.fillMaxSize()) {
        val table = maxWidth - 32.dp
        val layout = StepTableLayout.of(table)
        val scene = StepTableScene(layout, stepColumns(layout, table, tree, folding, texts, agents), now, texts, agents)
        LazyColumn(modifier = Modifier.fillMaxSize().testTag(PlanTestTags.VIEW)) {
            item {
                PlanHeader(view, scene, busy, canChoose, onChoose = { choosing = true }, onRun = viewModel::run)
            }
            // What waits for the person comes before what the plan is made of.
            if (view.waitingCards.isNotEmpty()) {
                item(key = "waiting") {
                    Column(modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        view.waitingCards.forEach { WaitingCardView(it, scene, busy, viewModel::openPlanStep, viewModel::integrate) }
                    }
                }
            }
            if (notices.isNotEmpty()) item(key = "notices") { Column { notices.forEach { PlanNoticeLine(it, texts) } } }
            if (view.hasSteps) stepTable(tree, folding, scene, actions) else noSteps(texts, tree)
            item(key = "more") { PlanMoreData(texts.moreData(view.plan), key = view.plan.id, narrow = scene.layout == StepTableLayout.Narrow) }
        }
    }
    if (choosing) {
        PlanPicker(others, current = view.plan.id, onDismiss = { choosing = false }) { planId ->
            choosing = false
            if (planId != view.plan.id) onOpenPlan(planId)
        }
    }
}

/** The project's plans to go to: the open ones as cards, the closed ones by title with their status. */
@Composable
private fun PlanPicker(others: OtherPlans, current: String, onDismiss: () -> Unit, onPick: (String) -> Unit) {
    FormSheet(onDismiss = onDismiss, modifier = Modifier.testTag(PlanTestTags.PICKER)) {
        Text(
            text = if (others.open.isEmpty()) stringResource(R.string.plan_no_open_plans) else pluralStringResource(R.plurals.plan_open_plans, others.open.size, others.open.size),
            style = MaterialTheme.typography.titleSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        others.open.forEach { plan -> PlanCard(plan, selected = plan.id == current) { onPick(plan.id) } }
        if (others.closed.isNotEmpty()) {
            Text(
                text = stringResource(R.string.plan_closed_plans_count, others.closed.size),
                style = MaterialTheme.typography.titleSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(top = 8.dp),
            )
            Surface(color = MaterialTheme.colorScheme.surfaceContainer, shape = RoundedCornerShape(10.dp), modifier = Modifier.fillMaxWidth()) {
                Column {
                    others.closed.forEachIndexed { index, plan ->
                        if (index > 0) HorizontalDivider(modifier = Modifier.padding(start = 16.dp))
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            modifier = Modifier.fillMaxWidth().clickable { onPick(plan.id) }.padding(horizontal = 16.dp, vertical = 12.dp)
                                .testTag(PlanTestTags.pickerPlan(plan.number)),
                        ) {
                            Text(text = plan.title, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurface, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                            StatusChip(stringResource(planStatusText(plan.status)), planStatusColor(plan.status))
                            if (plan.id == current) Icon(Icons.Filled.Check, contentDescription = null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                        }
                    }
                }
            }
        }
    }
}

/** An open plan in the picker: what it is, its status and how far it got (the iPhone's plan card). */
@Composable
private fun PlanCard(plan: PlanSummary, selected: Boolean, onClick: () -> Unit) {
    Surface(
        color = MaterialTheme.colorScheme.surfaceContainer,
        shape = RoundedCornerShape(10.dp),
        border = if (selected) BorderStroke(2.dp, MaterialTheme.colorScheme.primary) else null,
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick).testTag(PlanTestTags.pickerPlan(plan.number)),
    ) {
        Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(text = plan.title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurface, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                StatusChip(stringResource(planStatusText(plan.status)), planStatusColor(plan.status))
            }
            PlanProgress.of(plan)?.let { progress ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    LinearProgressIndicator(
                        progress = { progress.done.toFloat() / progress.total },
                        color = planStatusColor(plan.status),
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = stringResource(R.string.plan_card_progress, progress.done.toInt(), progress.total.toInt()),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                Text(
                    text = stringResource(R.string.plan_steps_progress, progress.done.toInt(), progress.total.toInt()),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

/** A plan with no steps yet says where they come from, not a table of none. */
private fun LazyListScope.noSteps(texts: PlanTexts, tree: StepTree) {
    item(key = "steps") { StepsHeading(tree, StepFolding(), texts, onToggleAll = {}) }
    item(key = "steps/none") {
        EmptyState(
            message = stringResource(R.string.plan_no_steps),
            modifier = Modifier.testTag(PlanTestTags.NO_STEPS),
            image = {
                Icon(
                    Icons.AutoMirrored.Outlined.FormatListBulleted,
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.outline,
                    modifier = Modifier.size(28.dp),
                )
            },
        )
    }
}

private const val GONE_NOTICE_MS = 2_000L
