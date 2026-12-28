// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.R
import ai.koecode.android.common.problemText
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.chat.AgentMarkdown
import ai.koecode.android.feature.chat.minuteClock
import ai.koecode.android.feature.sessions.SessionAgent
import ai.koecode.android.feature.sessions.agentName
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.PlanContract
import ai.koecode.koewire.PlanFindingKind
import ai.koecode.koewire.PlanHandoff
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepVerdict
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopAnswer
import ai.koecode.testtags.PlanTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.KoeFox
import ai.koecode.ui.MenuButton
import ai.koecode.ui.theme.KcScaffold
import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.HelpOutline
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.filled.Notes
import androidx.compose.material.icons.automirrored.filled.PlaylistAdd
import androidx.compose.material.icons.automirrored.outlined.Assignment
import androidx.compose.material.icons.automirrored.outlined.Forward
import androidx.compose.material.icons.filled.Autorenew
import androidx.compose.material.icons.filled.Build
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.PauseCircle
import androidx.compose.material.icons.filled.SkipNext
import androidx.compose.material.icons.filled.ViewColumn
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Report
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Speed
import androidx.compose.material.icons.outlined.TaskAlt
import androidx.compose.material.icons.outlined.Verified
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * A step of a plan, on a screen of its own: what it is and where, its facts, its stop and the answers to it, what followed a
 * review that did not pass, its contract, verdict, handoff and brief in tabs, and what it spent. The step's status and its
 * stop are the plan's; the rest is what `plan.step` gave of the step as the plan lists it now, and nothing of an earlier
 * reading. Giving the step up is in «⋮» alone.
 */
@Composable
internal fun PlanStepScreen(stepId: String, view: PlanView, page: PlanPage, viewModel: PlanViewModel, snackbar: SnackbarHostState, onBack: () -> Unit) {
    val tree = view.stepTree
    val node = tree.node(stepId)
    val texts = planTexts()
    val listing = remember(stepId, tree) { StepListing.of(stepId, tree) }
    val outcome = listing?.let { StepOutcome.of(page.reading, it) } ?: StepOutcome.Reading
    val contract = (outcome as? StepOutcome.Read)?.contract
    val form = page.form(stepId)
    val answer = { sent: PlanStopAnswer -> viewModel.answerStep(stepId, sent, contract) }
    var confirmingSkip by rememberSaveable(stepId) { mutableStateOf(false) }
    KcScaffold(
        topBar = {
            BackTopBar(
                onBack = onBack,
                actions = {
                    if (node != null && node.offersSkip(view.plan.status)) {
                        MenuButton(rememberVectorPainter(Icons.Filled.MoreVert), stringResource(R.string.project_more), Modifier.testTag(PlanTestTags.STEP_MENU)) {
                            item(
                                stringResource(R.string.plan_step_skip),
                                icon = rememberVectorPainter(Icons.Filled.SkipNext),
                                destructive = true,
                                enabled = form.send(PlanStopAnswer.Skip, node.step.stop, contract) != null,
                                modifier = Modifier.testTag(PlanTestTags.STEP_SKIP),
                                onClick = { confirmingSkip = true },
                            )
                        }
                    }
                },
            ) { if (node != null) BarTitle(node, tree, texts) }
        },
        bottomBar = {
            val stop = node?.step?.stop
            if (stop != null && (stop.offer.plain != null || stop.offer.text)) {
                StopAnswers(stop, node.waitsFor, form, contract, texts, onEdit = { viewModel.editAnswer(stepId, it) }, onAnswer = answer)
            }
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        if (node == null) {
            // The step left the plan while its screen was open.
            EmptyState(message = stringResource(R.string.plan_step_gone), modifier = Modifier.padding(padding))
        } else {
            val agents by viewModel.agents.collectAsStateWithLifecycle()
            val agent = StepAgent.of(node, agents)
            val name = agent?.id?.let { agentName(SessionAgent.named(it, agents)) }
            Box(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).testTag(PlanTestTags.STEP), contentAlignment = Alignment.TopCenter) {
                Column(verticalArrangement = Arrangement.spacedBy(16.dp), modifier = Modifier.widthIn(max = READING_WIDTH).fillMaxWidth().padding(16.dp)) {
                    StepHeading(node, tree, texts, agent, name)
                    node.step.stop?.let { StopBox(it, node.waitsFor, contract, tree.stepAfterContract(node.step), texts) }
                    if (node.state == StepState.Paused) {
                        // Its badge says «En pausa»: it is the plan that is, and it says how it goes on.
                        Note(Icons.Filled.PauseCircle, stringResource(R.string.plan_status_paused)) {
                            Text(stringResource(R.string.plan_step_on_hold, stringResource(R.string.plan_resume)), style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                    ReviewSequel.of(node.step, tree, (outcome as? StepOutcome.Read)?.nextVerdict)?.let { SequelBox(it, texts) }
                    StepTabs(node, tree, outcome, contract, texts, onRetry = viewModel::retryStep)
                    StepSpend(node, texts, agents)
                }
            }
        }
    }
    if (confirmingSkip && node != null) {
        AlertDialog(
            onDismissRequest = { confirmingSkip = false },
            modifier = Modifier.testTag(PlanTestTags.CONFIRM_SKIP),
            title = { Text(stringResource(R.string.plan_step_skip_title, node.step.number.toInt())) },
            text = { Text(stringResource(R.string.plan_step_skip_message)) },
            confirmButton = {
                TextButton(onClick = { confirmingSkip = false; answer(PlanStopAnswer.Skip) }) {
                    Text(stringResource(R.string.plan_step_skip), color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { confirmingSkip = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

/** «Contrato», with «#11 · Bloque 3 · Escritorio» under it. */
@Composable
private fun BarTitle(node: StepTree.Node, tree: StepTree, texts: PlanTexts) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Icon(node.type.icon, contentDescription = null, tint = MaterialTheme.colorScheme.primary)
        Column {
            Text(texts.type(node.type), style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(
                texts.place(node, tree),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

private val StepType.icon: ImageVector
    get() = when (this) {
        StepType.Contract -> Icons.AutoMirrored.Outlined.Assignment
        StepType.Review -> Icons.Outlined.Verified
        StepType.Fix -> Icons.Filled.Autorenew
        StepType.Planner -> Icons.AutoMirrored.Filled.PlaylistAdd
        StepType.Block -> Icons.Outlined.Folder
        StepType.Parallel -> Icons.Filled.ViewColumn
        StepType.Build, StepType.Work, is StepType.Other -> Icons.Filled.Build
    }

// --- What it is -----------------------------------------------------------------------------------------

@Composable
private fun StepHeading(node: StepTree.Node, tree: StepTree, texts: PlanTexts, agent: StepAgent?, agentName: String?) {
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        SelectionContainer {
            Text(
                texts.title(node.step),
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.semantics { heading() },
            )
        }
        val path = tree.path(node)
        if (path.isNotEmpty()) Text(path.joinToString(StepRowText.SEPARATOR, transform = texts::title), style = MaterialTheme.typography.bodyMedium, color = gray)
        // The time goes on by itself while the step does.
        val times = node.times(minuteClock().toEpochMilli())
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
            itemVerticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.padding(top = 4.dp),
        ) {
            StatusChip(texts.badge(node), badgeColor(node), maxLines = if (node.step.readyReason == null) 1 else Int.MAX_VALUE)
            val spent = times.spent?.let(texts::planElapsed) ?: node.step.skippedAt?.let { texts.skipped(it) }
            if (spent != null) Fact(Icons.Outlined.Schedule, spent)
            times.waiting?.let {
                val color = if (node.waitsFor == StopWaiter.Person) SystemColor.Orange.current else gray
                Text(texts.waitingSince(it), style = MaterialTheme.typography.bodyMedium, color = color)
            }
            if (node.type == StepType.Review) node.step.metrics?.round?.let { Fact(Icons.Filled.Autorenew, texts.round(it.toInt())) }
            if (agent != null) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    agent.id?.let { StepAgentIcon(agent, agentName.orEmpty(), texts, size = 16.dp) }
                    Text(texts.agentLine(agent, agentName), style = MaterialTheme.typography.bodyMedium, color = gray)
                }
            }
            texts.addedBy(node.step, tree)?.let { Fact(Icons.AutoMirrored.Filled.PlaylistAdd, it) }
        }
    }
}

@Composable
private fun Fact(icon: ImageVector, text: String) {
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Icon(icon, contentDescription = null, tint = gray, modifier = Modifier.size(16.dp))
        Text(text, style = MaterialTheme.typography.bodyMedium, color = gray)
    }
}

/** Orange when it waits for the person, red for a review that did not pass, green done and blue at work; gray the rest. */
@Composable
private fun badgeColor(node: StepTree.Node): Color {
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    val outcome = node.step.reviewOutcome
    return when {
        node.waitsFor != null -> if (node.waitsFor == StopWaiter.Person) SystemColor.Orange.current else gray
        outcome?.outdated == true -> gray
        outcome?.passed == false -> SystemColor.Red.current
        node.state == StepState.Done -> SystemColor.Green.current
        node.state == StepState.Working || node.state == StepState.Underway -> SystemColor.Blue.current
        else -> gray
    }
}

// --- Its stop -------------------------------------------------------------------------------------------

/**
 * What the step waits for and why. A contract is asked about, with what approving it does once it is read; anything else is
 * said in the engine's words.
 */
@Composable
private fun StopBox(stop: PlanStop, waitsFor: StopWaiter?, contract: PlanContract?, next: PlanStep?, texts: PlanTexts) {
    val person = waitsFor == StopWaiter.Person
    val color = if (person) SystemColor.Orange.current else MaterialTheme.colorScheme.onSurfaceVariant
    Surface(
        color = color.copy(alpha = 0.10f),
        shape = BOX,
        border = BorderStroke(1.dp, color.copy(alpha = 0.45f)),
        modifier = Modifier.fillMaxWidth().testTag(PlanTestTags.STEP_STOP),
    ) {
        Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (waitsFor == StopWaiter.Koe) KoeFox(size = 20.dp) else Icon(Icons.Filled.PauseCircle, contentDescription = null, tint = color, modifier = Modifier.size(20.dp))
                Text(
                    texts.stopTitle(stop),
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = if (person) color else MaterialTheme.colorScheme.onSurface,
                )
            }
            val detail = when {
                !stop.approvesContract -> texts.engine(stop.text)
                contract != null -> texts.contractApproval(stop, contract.criteria.size, next)
                else -> null
            }
            if (detail != null) SelectionContainer { Text(detail, style = MaterialTheme.typography.bodyMedium) }
        }
    }
}

/**
 * The buttons of a stop, fixed at the foot of the screen, or the field to write in once one that takes a text is pressed. A
 * button is on when it sends something now ([StopForm.send]): none is while an answer is on its way, once the engine took
 * one, or before a contract is shown.
 */
@Composable
private fun StopAnswers(
    stop: PlanStop,
    waitsFor: StopWaiter?,
    form: StopForm,
    contract: PlanContract?,
    texts: PlanTexts,
    onEdit: ((StopForm) -> StopForm) -> Unit,
    onAnswer: (PlanStopAnswer) -> Unit,
) {
    val color = if (waitsFor == StopWaiter.Person) SystemColor.Orange.current else MaterialTheme.colorScheme.primary
    val colors = ButtonDefaults.buttonColors(containerColor = color, contentColor = Color.White)
    Surface(color = MaterialTheme.colorScheme.surfaceContainer, tonalElevation = 3.dp, modifier = Modifier.imePadding()) {
        Box(Modifier.fillMaxWidth().navigationBarsPadding(), contentAlignment = Alignment.Center) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.widthIn(max = READING_WIDTH).fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
                if (form.isWriting(stop)) {
                    val focus = remember { FocusRequester() }
                    LaunchedEffect(Unit) { focus.requestFocus() }
                    OutlinedTextField(
                        value = form.draft,
                        onValueChange = { text -> onEdit { it.copy(draft = text) } },
                        enabled = !form.inFlight,
                        placeholder = { Text(texts.answerPlaceholder(stop)) },
                        supportingText = { Text(texts.answerDoes(stop)) },
                        minLines = 2,
                        maxLines = 6,
                        modifier = Modifier.fillMaxWidth().focusRequester(focus).testTag(PlanTestTags.STEP_ANSWER),
                    )
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End), modifier = Modifier.fillMaxWidth()) {
                        TextButton(onClick = { onEdit(StopForm::stopWriting) }, enabled = !form.inFlight, modifier = Modifier.testTag(PlanTestTags.STEP_CANCEL)) {
                            Text(stringResource(R.string.cancel))
                        }
                        Button(
                            onClick = { onAnswer(PlanStopAnswer.Text) },
                            enabled = form.send(PlanStopAnswer.Text, stop, contract) != null,
                            colors = colors,
                            modifier = Modifier.testTag(PlanTestTags.STEP_SEND),
                        ) { Sending(form.inFlight); Text(texts.sendAnswer(stop)) }
                    }
                } else {
                    val offer = stop.offer
                    val write = { onEdit { it.write(stop, contract) } }
                    val canWrite = form.canWrite(stop, contract)
                    val canGoOn = form.send(PlanStopAnswer.AsIs, stop, contract) != null
                    // The answer that comes first stands out, at the end of the line.
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        val half = Modifier.weight(1f)
                        if (offer.textGoesFirst) {
                            offer.plain?.let { plain ->
                                OutlinedButton(onClick = { onAnswer(PlanStopAnswer.AsIs) }, enabled = canGoOn, modifier = half.testTag(PlanTestTags.STEP_AS_IS)) { Text(texts.plainAnswer(plain)) }
                            }
                            Button(onClick = write, enabled = canWrite, colors = colors, modifier = half.testTag(PlanTestTags.STEP_WRITE)) { Text(texts.writeAnswer(stop)) }
                        } else {
                            if (offer.text) OutlinedButton(onClick = write, enabled = canWrite, modifier = half.testTag(PlanTestTags.STEP_WRITE)) { Text(texts.writeAnswer(stop)) }
                            offer.plain?.let { plain ->
                                Button(onClick = { onAnswer(PlanStopAnswer.AsIs) }, enabled = canGoOn, colors = colors, modifier = half.testTag(PlanTestTags.STEP_AS_IS)) {
                                    if (form.inFlight) Sending(true) else if (plain != PlainAnswer.Retry) Icon(Icons.Filled.Check, contentDescription = null, modifier = Modifier.padding(end = 6.dp).size(18.dp))
                                    Text(texts.plainAnswer(plain))
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Sending(inFlight: Boolean) {
    if (inFlight) CircularProgressIndicator(strokeWidth = 2.dp, modifier = Modifier.padding(end = 8.dp).size(16.dp))
}

// --- What followed a review -----------------------------------------------------------------------------

/** What was done about a review that did not pass: green once its correction was judged and is good. */
@Composable
private fun SequelBox(sequel: ReviewSequel, texts: PlanTexts) {
    val green = SystemColor.Green.current
    val color = if (sequel.passed) green else MaterialTheme.colorScheme.onSurface
    Surface(color = color.copy(alpha = if (sequel.passed) 0.12f else 0.05f), shape = BOX, modifier = Modifier.fillMaxWidth().testTag(PlanTestTags.STEP_SEQUEL)) {
        Row(modifier = Modifier.padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(Icons.Filled.Autorenew, contentDescription = null, tint = if (sequel.passed) green else MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
            Text(texts.sequel(sequel), style = MaterialTheme.typography.bodyMedium)
        }
    }
}

// --- What there is to read ------------------------------------------------------------------------------

@Composable
private fun StepTabs(node: StepTree.Node, tree: StepTree, outcome: StepOutcome, contract: PlanContract?, texts: PlanTexts, onRetry: () -> Unit) {
    val tabs = node.tabs
    var chosen by rememberSaveable(node.id) { mutableStateOf<StepTab?>(null) }
    val shown = chosen?.takeIf { it in tabs } ?: tabs.first()
    if (tabs.size > 1) {
        PrimaryTabRow(selectedTabIndex = tabs.indexOf(shown), containerColor = Color.Transparent) {
            tabs.forEach { tab ->
                Tab(
                    selected = tab == shown,
                    onClick = { chosen = tab },
                    unselectedContentColor = MaterialTheme.colorScheme.onSurfaceVariant,
                    text = { Text(texts.tab(tab, contract), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                    modifier = Modifier.testTag(PlanTestTags.stepTab(tab.name)),
                )
            }
        }
    }
    when (outcome) {
        is StepOutcome.Failed -> Note(Icons.Outlined.WarningAmber, stringResource(R.string.plan_step_load_failed)) {
            Text(LocalResources.current.problemText(outcome.problem), style = MaterialTheme.typography.bodyMedium)
            OutlinedButton(onClick = onRetry) { Text(stringResource(R.string.retry)) }
        }
        StepOutcome.Reading -> Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            CircularProgressIndicator(strokeWidth = 2.dp, modifier = Modifier.size(18.dp))
            Quiet(stringResource(R.string.loading))
        }
        is StepOutcome.Read -> when (shown) {
            StepTab.Contract -> if (contract != null && contract.criteria.isNotEmpty()) Criteria(contract, texts) else Quiet(texts.absence(node.absence, shown))
            StepTab.Verdict -> outcome.step.verdict?.let { Verdict(it, contract, texts) } ?: Quiet(texts.absence(node.absence, shown))
            StepTab.Handoff -> outcome.step.handoff?.let { Handoff(it) } ?: Quiet(texts.absence(node.absence, shown))
            StepTab.Brief -> Brief(outcome.step, node, tree, texts)
        }
    }
}

@Composable
private fun Quiet(text: String) = Text(text, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)

/** The criteria of a contract, each with how it is checked. */
@Composable
private fun Criteria(contract: PlanContract, texts: PlanTexts) {
    SelectionContainer {
        Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
            contract.criteria.forEachIndexed { index, criterion ->
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    CriterionNumber(index)
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(criterion.text, style = MaterialTheme.typography.bodyLarge)
                        if (criterion.check.isNotEmpty()) {
                            Text(texts.criterionCheck(criterion.check), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun CriterionNumber(index: Int) =
    Text((index + 1).toString(), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.widthIn(min = 18.dp))

/**
 * What a review found: whether it passed, its findings by kind, the blocking ones first, and each criterion it judged, those
 * not met first. An outdated verdict covers nothing: it says so first, and what it judged follows without the colours of a
 * pass or a failure.
 */
@Composable
private fun Verdict(verdict: PlanStepVerdict, contract: PlanContract?, texts: PlanTexts) {
    val outdated = verdict.outdated == true
    val plain = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.05f)
    val red = SystemColor.Red.current
    SelectionContainer {
        Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
            if (outdated) {
                Note(Icons.Outlined.History, stringResource(R.string.plan_step_verdict_outdated_title)) {
                    Text(stringResource(R.string.plan_step_verdict_outdated), style = MaterialTheme.typography.bodyMedium)
                }
            }
            Text(texts.verdict(verdict).styled(), style = MaterialTheme.typography.titleSmall)
            if (verdict.findings.isEmpty()) Quiet(stringResource(R.string.plan_step_no_findings))
            verdict.findingsByKind.forEach { (kind, found) ->
                val blocking = kind == PlanFindingKind.Blocking && !outdated
                val icon = when (kind) {
                    PlanFindingKind.Blocking -> Icons.Outlined.Report
                    PlanFindingKind.Preexisting -> Icons.Outlined.History
                    else -> Icons.AutoMirrored.Filled.Notes
                }
                Section(texts.findings(kind, found.size), icon, if (blocking) red else MaterialTheme.colorScheme.onSurfaceVariant) {
                    found.forEach { Boxed(it, if (blocking) red.copy(alpha = 0.10f) else plain) }
                }
            }
            if (verdict.criteria.isNotEmpty()) {
                Section(texts.criteriaTitle(verdict), Icons.Outlined.Verified) {
                    verdict.criteriaToRead.forEach { (index, judged) ->
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            CriterionNumber(index)
                            val said = stringResource(if (judged.met) R.string.plan_step_criterion_met else R.string.plan_step_criterion_not_met)
                            Icon(
                                if (judged.met) Icons.Filled.Check else Icons.Filled.Close,
                                contentDescription = said,
                                tint = if (outdated) MaterialTheme.colorScheme.onSurfaceVariant else if (judged.met) SystemColor.Green.current else red,
                                modifier = Modifier.padding(top = 3.dp).size(18.dp),
                            )
                            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                // The verdict's criteria go in the contract's order.
                                Text(contract?.criteria?.getOrNull(index)?.text ?: texts.criterionNumber(index), style = MaterialTheme.typography.bodyMedium)
                                if (judged.evidence.isNotEmpty()) {
                                    if (judged.met) {
                                        Text(judged.evidence, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    } else {
                                        Boxed(judged.evidence, plain)
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Boxed(text: String, color: Color) = Surface(color = color, shape = RoundedCornerShape(8.dp), modifier = Modifier.fillMaxWidth()) {
    Text(text, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(10.dp))
}

@Composable
private fun Handoff(handoff: PlanHandoff) {
    val parts = listOf(
        Triple(R.string.plan_step_handoff_done, Icons.Filled.Check, handoff.done),
        Triple(R.string.plan_step_handoff_deviations, Icons.AutoMirrored.Outlined.Forward, handoff.deviations),
        Triple(R.string.plan_step_handoff_doubts, Icons.AutoMirrored.Filled.HelpOutline, handoff.doubts),
        Triple(R.string.plan_step_handoff_next, Icons.AutoMirrored.Filled.KeyboardArrowRight, handoff.next),
    )
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        parts.filter { it.third.isNotBlank() }.forEach { (title, icon, text) -> Section(stringResource(title), icon) { AgentMarkdown(text, Modifier.fillMaxWidth()) } }
    }
}

@Composable
private fun Brief(step: PlanStep, node: StepTree.Node, tree: StepTree, texts: PlanTexts) {
    val brief = step.brief.orEmpty()
    val deliverable = step.deliverable.orEmpty()
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        if (brief.isBlank() && deliverable.isBlank()) Quiet(texts.absence(node.absence, StepTab.Brief))
        if (brief.isNotBlank()) Section(stringResource(R.string.plan_step_brief), Icons.Outlined.Description) { AgentMarkdown(brief, Modifier.fillMaxWidth()) }
        if (deliverable.isNotBlank()) Section(stringResource(R.string.plan_step_deliverable), Icons.Outlined.TaskAlt) { AgentMarkdown(deliverable, Modifier.fillMaxWidth()) }
        texts.dependencies(step, tree)?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
    }
}

// --- What it spent --------------------------------------------------------------------------------------

@Composable
private fun StepSpend(node: StepTree.Node, texts: PlanTexts, agents: List<CatalogAgent>?) {
    val rows = texts.spent(node.step, agents)
    if (rows.isEmpty() && !node.isAtWork) return
    Column(verticalArrangement = Arrangement.spacedBy(12.dp), modifier = Modifier.testTag(PlanTestTags.STEP_SPEND)) {
        HorizontalDivider()
        Section(stringResource(R.string.plan_step_took), Icons.Outlined.Speed) {
            if (rows.isEmpty()) Quiet(stringResource(R.string.plan_step_spend_later)) else PlanDataRows(rows, stacked = false)
            if (node.step.relaunched == true) Quiet(stringResource(R.string.plan_step_relaunched))
        }
    }
}

// --- Pieces ---------------------------------------------------------------------------------------------

@Composable
private fun Section(title: String, icon: ImageVector, color: Color = MaterialTheme.colorScheme.onSurfaceVariant, content: @Composable ColumnScope.() -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(18.dp))
            Text(title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, color = color, modifier = Modifier.semantics { heading() })
        }
        content()
    }
}

/** Something to know, in a gray box with its [title]. */
@Composable
private fun Note(icon: ImageVector, title: String, modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Surface(color = MaterialTheme.colorScheme.onSurface.copy(alpha = 0.05f), shape = BOX, modifier = modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(icon, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
                Text(title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
            }
            content()
        }
    }
}

private val BOX = RoundedCornerShape(16.dp)

/** As wide as lines of text read well, on a tablet's screen. */
private val READING_WIDTH = 760.dp
