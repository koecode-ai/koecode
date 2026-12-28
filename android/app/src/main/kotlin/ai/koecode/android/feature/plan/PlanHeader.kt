// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.R
import ai.koecode.android.feature.chat.AgentMarkdown
import ai.koecode.android.feature.sessions.planStatusText
import ai.koecode.koewire.PlanAgentHold
import ai.koecode.koewire.PlanStatus
import ai.koecode.testtags.PlanTestTags
import ai.koecode.ui.theme.SystemColor
import android.text.format.Formatter
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.CallMerge
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.Pause
import androidx.compose.material.icons.filled.PauseCircle
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.outlined.Battery4Bar
import androidx.compose.material.icons.outlined.Bedtime
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Verified
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.ProvideTextStyle
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/**
 * The plan once: its whole title (a button to the project's other plans when there are some), its status with the one run
 * action, the goal cut to a few lines, and how far it is. On a phone's width the status and the action go under the title.
 */
@Composable
internal fun PlanHeader(view: PlanView, scene: StepTableScene, busy: Boolean, canChoose: Boolean, onChoose: () -> Unit, onRun: (PlanRunAction) -> Unit) {
    val narrow = scene.layout == StepTableLayout.Narrow
    Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (narrow) {
            PlanTitle(view, canChoose, onChoose, Modifier.fillMaxWidth())
            Row(verticalAlignment = Alignment.CenterVertically) {
                StatusChips(view, Modifier.weight(1f))
                RunAction(view, scene.texts, busy, onRun)
            }
        } else {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.weight(1f)) {
                    PlanTitle(view, canChoose, onChoose, Modifier.weight(1f, fill = false))
                    StatusChips(view)
                }
                RunAction(view, scene.texts, busy, onRun)
            }
        }
        if (view.plan.goal.isNotBlank()) Goal(view.plan.goal, key = view.plan.id, lines = if (narrow) 3 else 2)
        AgentHolds(view.plan.run?.holds.orEmpty(), scene.texts)
        PlanFacts(view, scene, narrow)
    }
}

@Composable
internal fun AgentHolds(holds: List<PlanAgentHold>, texts: PlanTexts) {
    holds.forEach { hold ->
        Text(texts.hold(hold), style = MaterialTheme.typography.bodyMedium)
    }
}

@Composable
private fun PlanTitle(view: PlanView, canChoose: Boolean, onChoose: () -> Unit, modifier: Modifier) {
    val chooseHint = stringResource(R.string.plan_choose_hint)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        modifier = modifier.testTag(PlanTestTags.TITLE).then(
            if (canChoose) Modifier.clickable(onClickLabel = chooseHint, role = Role.Button, onClick = onChoose) else Modifier,
        ),
    ) {
        Text(text = view.plan.title, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f, fill = false))
        if (canChoose) Icon(Icons.Filled.ExpandMore, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun StatusChips(view: PlanView, modifier: Modifier = Modifier) {
    val color = if (view.plan.needsKoe) MaterialTheme.colorScheme.onSurfaceVariant else planStatusColor(view.plan.status)
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = modifier) {
        StatusChip(stringResource(planStatusText(view.plan.status)), color, Modifier.testTag(PlanTestTags.STATUS))
        if (view.plan.unreviewed == true) StatusChip(stringResource(R.string.plan_unreviewed), SystemColor.Orange.current)
    }
}

/**
 * The one run action, a button as the app's others: pausing outlined, starting or resuming filled. Starting is off while
 * the plan has no steps or another holds its folders: the page says it where they are, and the button why it is off.
 */
@Composable
private fun RunAction(view: PlanView, texts: PlanTexts, busy: Boolean, onRun: (PlanRunAction) -> Unit) {
    val action = view.runAction ?: return
    val padding = PaddingValues(horizontal = 14.dp, vertical = 6.dp)
    when (action) {
        PlanRunAction.Start -> {
            val noSteps = stringResource(R.string.plan_no_steps_to_launch)
            val problem = if (!view.hasSteps) noSteps else view.notices().firstOrNull { it is PlanNotice.Blocked }?.let { texts.notice(it) { "" } }
            Button(
                onClick = { onRun(action) },
                enabled = !busy && view.canStart,
                contentPadding = padding,
                modifier = Modifier.testTag(PlanTestTags.START).semantics { if (problem != null) stateDescription = problem },
            ) {
                ButtonLabel(Icons.Filled.PlayArrow, stringResource(R.string.plan_start))
            }
        }
        PlanRunAction.Pause -> OutlinedButton(onClick = { onRun(action) }, enabled = !busy, contentPadding = padding, modifier = Modifier.testTag(PlanTestTags.PAUSE)) {
            ButtonLabel(Icons.Filled.Pause, stringResource(R.string.plan_pause))
        }
        PlanRunAction.Resume -> Button(onClick = { onRun(action) }, enabled = !busy, contentPadding = padding, modifier = Modifier.testTag(PlanTestTags.RESUME)) {
            ButtonLabel(Icons.Filled.PlayArrow, stringResource(R.string.plan_resume))
        }
        PlanRunAction.Integrate -> Button(onClick = { onRun(action) }, enabled = !busy, contentPadding = padding, modifier = Modifier.testTag(PlanTestTags.INTEGRATE)) {
            ButtonLabel(Icons.AutoMirrored.Filled.CallMerge, stringResource(R.string.plan_integrate))
        }
    }
}

@Composable
private fun ButtonLabel(icon: ImageVector, text: String) {
    Icon(icon, contentDescription = null, modifier = Modifier.size(18.dp))
    Spacer(Modifier.width(6.dp))
    Text(text)
}

/** A status in its colour: the colour's tint behind its text, which [modifier] marks. */
@Composable
internal fun StatusChip(text: String, color: Color, modifier: Modifier = Modifier, maxLines: Int = 1) {
    Surface(color = color.copy(alpha = 0.14f), shape = RoundedCornerShape(8.dp)) {
        Text(
            text = text,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.Medium,
            color = color,
            maxLines = maxLines,
            modifier = modifier.padding(horizontal = 10.dp, vertical = 4.dp),
        )
    }
}

/** The colour of a plan's status. Orange is of what waits for the person alone, so a paused plan is gray. */
@Composable
internal fun planStatusColor(status: PlanStatus): Color = when (status) {
    PlanStatus.Running -> SystemColor.Blue.current
    PlanStatus.NeedsAttention -> SystemColor.Orange.current
    PlanStatus.Completed -> SystemColor.Green.current
    PlanStatus.Merged -> SystemColor.Purple.current
    else -> MaterialTheme.colorScheme.onSurfaceVariant
}

/** The plan's goal, cut to [lines] with the whole of it on demand: goals carry paragraphs that buried the steps. */
@Composable
private fun Goal(text: String, key: String, lines: Int) {
    var expanded by rememberSaveable(key) { mutableStateOf(false) }
    var cut by remember(key, lines) { mutableStateOf(false) }
    val full = text.trim()
    Column(verticalArrangement = Arrangement.spacedBy(4.dp), modifier = Modifier.testTag(PlanTestTags.GOAL)) {
        if (expanded) {
            AgentMarkdown(text = full, modifier = Modifier.fillMaxWidth())
        } else {
            Text(
                text = full,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = lines,
                overflow = TextOverflow.Ellipsis,
                onTextLayout = { cut = it.hasVisualOverflow },
            )
        }
        if (expanded || cut) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                modifier = Modifier.clickable(role = Role.Button) { expanded = !expanded }.padding(vertical = 4.dp).testTag(PlanTestTags.GOAL_MORE),
            ) {
                Icon(if (expanded) Icons.Filled.ExpandLess else Icons.Filled.ExpandMore, contentDescription = null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                Text(text = stringResource(if (expanded) R.string.plan_show_less else R.string.plan_show_more), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
            }
        }
    }
}

/**
 * How far the plan is, its time, who works and what waits for the person, on a line that goes on below when it does not
 * fit. On a phone's width the bar has a line of its own.
 */
@Composable
private fun PlanFacts(view: PlanView, scene: StepTableScene, narrow: Boolean) {
    val gap = Arrangement.spacedBy(16.dp)
    if (narrow) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Progress(view, scene.texts, narrow = true)
            FlowRow(horizontalArrangement = gap, verticalArrangement = Arrangement.spacedBy(6.dp)) { Figures(view, scene) }
        }
    } else {
        FlowRow(horizontalArrangement = gap, verticalArrangement = Arrangement.spacedBy(6.dp), itemVerticalAlignment = Alignment.CenterVertically) {
            Progress(view, scene.texts, narrow = false)
            Figures(view, scene)
        }
    }
}

@Composable
private fun Progress(view: PlanView, texts: PlanTexts, narrow: Boolean) {
    val pulse = view.stepTree.pulse
    if (pulse.total == 0) return
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = if (narrow) Modifier.fillMaxWidth() else Modifier) {
        val color = if (view.plan.needsKoe) SystemColor.Blue.current else planStatusColor(view.plan.status)
        PlanBar(pulse.done, pulse.total, color, if (narrow) Modifier.weight(1f) else Modifier.width(150.dp))
        Text(
            text = texts.settled(pulse),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.testTag(PlanTestTags.PROGRESS),
        )
    }
}

@Composable
private fun Figures(view: PlanView, scene: StepTableScene) {
    val texts = scene.texts
    val pulse = view.stepTree.pulse
    view.plan.elapsed(scene.now)?.let { Figure(Icons.Outlined.Schedule, texts.planElapsed(it)) }
    if (pulse.working > 0) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Box(Modifier.size(8.dp).clip(CircleShape).background(SystemColor.Blue.current))
            Text(text = texts.working(pulse.working), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
    if (pulse.waiting > 0) Figure(Icons.Filled.PauseCircle, texts.waitsPerson(pulse.waiting), SystemColor.Orange.current)
    view.plan.correctionRounds(view.stepTree)?.let { Figure(Icons.Outlined.Verified, texts.allReviewed(it), SystemColor.Green.current) }
}

/** A figure with its icon. */
@Composable
private fun Figure(icon: ImageVector, text: String, color: Color = MaterialTheme.colorScheme.onSurfaceVariant) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(16.dp))
        Text(text = text, style = MaterialTheme.typography.bodyMedium, color = color)
    }
}

/**
 * Something that waits for the person: what it is, what is said of it and the button that opens it or does it. Orange, the
 * one colour of what waits for them.
 */
@Composable
internal fun WaitingCardView(card: WaitingCard, scene: StepTableScene, busy: Boolean, onOpenStep: (String) -> Unit, onIntegrate: () -> Unit) {
    val texts = scene.texts
    val narrow = scene.layout == StepTableLayout.Narrow
    val orange = SystemColor.Orange.current
    val colors = ButtonDefaults.buttonColors(containerColor = orange, contentColor = Color.White)
    val padding = PaddingValues(horizontal = 18.dp, vertical = 8.dp)
    val surface = Modifier.fillMaxWidth()
    when (card) {
        is WaitingCard.Stop -> CardFrame(
            icon = Icons.Filled.PauseCircle,
            title = texts.cardTitle(card),
            narrow = narrow,
            modifier = surface.clip(CARD).clickable { onOpenStep(card.node.id) }.testTag(PlanTestTags.stoppedStep(card.node.step.number)),
            detail = {
                Text(text = texts.engine(card.stop.text), maxLines = 4, overflow = TextOverflow.Ellipsis)
                card.node.elapsed(scene.now)?.let { Text(text = texts.waitingSince(it.millis), fontWeight = FontWeight.Medium, color = orange) }
            },
        ) {
            Button(onClick = { onOpenStep(card.node.id) }, colors = colors, contentPadding = padding) { Text(texts.cardButton(card.stop)) }
        }
        is WaitingCard.Integrate -> CardFrame(
            icon = Icons.AutoMirrored.Filled.CallMerge,
            title = texts.cardTitle(card),
            narrow = narrow,
            modifier = surface.testTag(PlanTestTags.TO_INTEGRATE),
            detail = {
                if (!card.reviewed) Text(stringResource(R.string.plan_unreviewed_help))
                card.branch?.let { Text(texts.toIntegrate(it)) }
            },
        ) {
            Button(onClick = onIntegrate, enabled = !busy, colors = colors, contentPadding = padding, modifier = Modifier.testTag(PlanTestTags.INTEGRATE)) {
                ButtonLabel(Icons.AutoMirrored.Filled.CallMerge, stringResource(R.string.plan_integrate))
            }
        }
    }
}

@Composable
private fun CardFrame(icon: ImageVector, title: String, narrow: Boolean, modifier: Modifier, detail: @Composable ColumnScope.() -> Unit, action: @Composable () -> Unit) {
    val orange = SystemColor.Orange.current
    val symbol = @Composable { Icon(icon, contentDescription = null, tint = orange, modifier = Modifier.size(22.dp)) }
    val words = @Composable { wordsModifier: Modifier ->
        Column(verticalArrangement = Arrangement.spacedBy(4.dp), modifier = wordsModifier) {
            Text(text = title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onSurface)
            ProvideTextStyle(MaterialTheme.typography.bodyMedium.copy(color = MaterialTheme.colorScheme.onSurfaceVariant)) { detail() }
        }
    }
    Surface(color = orange.copy(alpha = 0.10f), shape = CARD, border = BorderStroke(1.dp, orange.copy(alpha = 0.45f)), modifier = modifier) {
        if (narrow) {
            Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    symbol()
                    words(Modifier.weight(1f))
                }
                Box(Modifier.align(Alignment.End)) { action() }
            }
        } else {
            Row(modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                symbol()
                words(Modifier.weight(1f))
                action()
            }
        }
    }
}

/** Something to know of the plan, in a line: orange what keeps it from going on or may spoil it, gray that the computer slept. */
@Composable
internal fun PlanNoticeLine(notice: PlanNotice, texts: PlanTexts) {
    val context = LocalContext.current
    val icon = when (notice) {
        is PlanNotice.Blocked -> Icons.Outlined.Lock
        is PlanNotice.Unintegrated -> Icons.AutoMirrored.Filled.CallMerge
        is PlanNotice.DiskWaiting -> Icons.Outlined.Storage
        is PlanNotice.DiskPaused -> Icons.Outlined.WarningAmber
        is PlanNotice.Slept -> Icons.Outlined.Bedtime
        PlanNotice.OnBattery -> Icons.Outlined.Battery4Bar
    }
    val color = if (notice is PlanNotice.Slept) MaterialTheme.colorScheme.onSurfaceVariant else SystemColor.Orange.current
    Row(
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
    ) {
        Icon(icon, contentDescription = null, tint = color, modifier = Modifier.size(18.dp))
        Text(text = texts.notice(notice) { Formatter.formatShortFileSize(context, it) }, style = MaterialTheme.typography.bodyMedium, color = color)
    }
}

/** «Más datos del plan»: its branch, worktrees, agents and cost, folded, for what is seldom looked for. */
@Composable
internal fun PlanMoreData(rows: List<PlanDatum>, key: String, narrow: Boolean) {
    if (rows.isEmpty()) return
    var unfolded by rememberSaveable(key) { mutableStateOf(false) }
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    val state = stringResource(if (unfolded) R.string.expanded else R.string.collapsed)
    Column(modifier = Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 20.dp, bottom = 24.dp)) {
        HorizontalDivider()
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.fillMaxWidth().clickable(role = Role.Button) { unfolded = !unfolded }
                .semantics { stateDescription = state }.padding(vertical = 14.dp).testTag(PlanTestTags.MORE_DATA),
        ) {
            Icon(if (unfolded) Icons.Filled.ExpandMore else Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null, tint = gray, modifier = Modifier.size(20.dp))
            Text(text = stringResource(R.string.plan_more_data), style = MaterialTheme.typography.bodyMedium, color = gray)
        }
        if (unfolded) PlanDataRows(rows, stacked = narrow, Modifier.padding(start = 26.dp))
    }
}

/** Rows of a label and its value, in two columns or, [stacked], each under its label. */
@Composable
internal fun PlanDataRows(rows: List<PlanDatum>, stacked: Boolean, modifier: Modifier = Modifier) {
    SelectionContainer(modifier) {
        Column(verticalArrangement = Arrangement.spacedBy(if (stacked) 10.dp else 6.dp)) {
            rows.forEach { row ->
                val label = @Composable { labelModifier: Modifier ->
                    Text(row.label, style = if (stacked) MaterialTheme.typography.bodySmall else MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = labelModifier)
                }
                val value = @Composable { Text(row.value, style = MaterialTheme.typography.bodyMedium) }
                if (stacked) {
                    Column { label(Modifier); value() }
                } else {
                    Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) { label(Modifier.width(190.dp)); value() }
                }
            }
        }
    }
}

private val CARD = RoundedCornerShape(16.dp)
