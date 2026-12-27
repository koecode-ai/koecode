// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.R
import ai.koecode.android.feature.sessions.AgentIcon
import ai.koecode.android.feature.sessions.AgentIconView
import ai.koecode.android.feature.sessions.SessionAgent
import ai.koecode.android.feature.sessions.agentName
import ai.koecode.koewire.CatalogAgent
import ai.koecode.testtags.PlanTestTags
import ai.koecode.ui.KoeFox
import ai.koecode.ui.MenuBox
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.SystemColor
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.PauseCircle
import androidx.compose.material.icons.filled.RadioButtonUnchecked
import androidx.compose.material.icons.filled.SkipNext
import androidx.compose.material.icons.filled.ViewColumn
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.PI

/*
 * The plan's table of steps: one row per step, each under the one that holds it. A block folds over its steps, with how
 * many of them are done; a step shows who did it, where it is and how long it took, and opens its detail. What each row
 * is and says is the model's (StepTree, StepFolding, PlanTexts); here it is only drawn, in one of three layouts by the
 * width the table has. Nothing but the row of a step an agent works on has an activity indicator, and nothing but what
 * waits for the person is orange.
 */

/** How the table lays its rows out, by its own width and not by the device: a tablet's right pane is narrower than its screen. */
enum class StepTableLayout {
    /** Every column. */
    Wide,

    /** The type, the agent and the model on a second line under the title. */
    Medium,

    /** No columns: the state before the title, and what it says on a line of its own. */
    Narrow,
    ;

    companion object {
        fun of(width: Dp): StepTableLayout = when {
            width >= 864.dp -> Wide
            width >= 560.dp -> Medium
            else -> Narrow
        }
    }
}

/** Shared by the heading and every visible row. Reserve the state, then the model, leaving the rest for the title. */
internal class StepTableColumns(layout: StepTableLayout, table: Dp, fontScale: Float, modelWidth: Dp, statusWidth: Dp) {
    private val factor = fontScale.coerceIn(1f, 1.3f)
    val number = 30.dp * factor
    val type = 96.dp * factor
    val agent = 48.dp * factor
    val time = 120.dp * factor

    private val wide = layout == StepTableLayout.Wide
    private val available = (table - INSET * 2 - DISCLOSURE - number - time -
        if (wide) type + agent + COLUMN_GAP * 7 else COLUMN_GAP * 4).coerceAtLeast(0.dp)
    val status = minOf(statusWidth, available)
    val model = if (wide) minOf(modelWidth, available - status) else 0.dp
}

@Composable
internal fun stepColumns(
    layout: StepTableLayout, table: Dp, tree: StepTree, folding: StepFolding, texts: PlanTexts, agents: List<CatalogAgent>?,
): StepTableColumns {
    val density = LocalDensity.current
    if (layout == StepTableLayout.Narrow) return StepTableColumns(layout, table, density.fontScale, 0.dp, 0.dp)
    val measurer = rememberTextMeasurer()
    val heading = MaterialTheme.typography.labelMedium
    val body = MaterialTheme.typography.bodyMedium
    val modelTitle = stringResource(R.string.usage_model)
    val statusTitle = stringResource(R.string.status)
    val (model, status) = remember(tree, folding, texts, agents, layout, density, measurer, heading, body, modelTitle, statusTitle) {
        fun width(text: String, style: TextStyle) = with(density) { measurer.measure(text, style, maxLines = 1).size.width.toDp() }
        var model = width(modelTitle, heading)
        var status = width(statusTitle, heading)
        val wide = layout == StepTableLayout.Wide
        for (node in folding.rows(tree)) {
            if (wide) StepAgent.of(node, agents)?.let(texts::model)?.let { model = maxOf(model, width(it, body)) }
            if (node.rowClass == StepRowClass.Parallel && node.step.stop == null) continue
            val said = texts.row(node) ?: continue
            var required = width(said.text, body)
            if (!node.rowClass.isGroup) required += STATE_ICON + STATE_GAP
            if (node.rowClass == StepRowClass.Block) {
                if ((node.progress?.total ?: 0) > 0) required += barWidth(wide) + STATE_GAP
                if (node.waitsFor == StopWaiter.Koe) required += STATE_FOX + STATE_GAP
            }
            status = maxOf(status, required)
        }
        model to status
    }
    return StepTableColumns(layout, table, density.fontScale, model, status)
}

/** What the table shows besides the steps: its [layout] and its [columns], the time [now] and how the engine names the agents. */
internal class StepTableScene(val layout: StepTableLayout, val columns: StepTableColumns, val now: Long, val texts: PlanTexts, val agents: List<CatalogAgent>?)

/** What touching the table does. */
internal class StepTableActions(val onToggle: (StepTree.Node) -> Unit, val onToggleAll: () -> Unit, val onOpen: (String) -> Unit)

/**
 * The table's heading and, in the lines of the list, its rows: a plan of many steps draws only those on screen, and the
 * list keeps its place by the step when others appear or go.
 */
internal fun LazyListScope.stepTable(tree: StepTree, folding: StepFolding, scene: StepTableScene, actions: StepTableActions) {
    item(key = "steps") { StepsHeading(tree, folding, scene.texts, actions.onToggleAll) }
    if (scene.layout != StepTableLayout.Narrow) {
        item(key = "steps/columns") {
            TableFrame(first = true, last = false) { ColumnTitles(scene) }
        }
    }
    val rows = folding.rows(tree)
    itemsIndexed(rows, key = { _, node -> "step/" + node.id }) { index, node ->
        TableFrame(first = index == 0 && scene.layout == StepTableLayout.Narrow, last = index == rows.lastIndex) {
            StepRow(node, scene, isUnfolded = folding.isUnfolded(node), inWorktrees = node.rowClass == StepRowClass.Parallel && tree.worksInWorktrees(node), actions)
        }
    }
}

/** «Pasos · 45 en 6 bloques» and the button that unfolds every block, or folds them once all are. */
@Composable
internal fun StepsHeading(tree: StepTree, folding: StepFolding, texts: PlanTexts, onToggleAll: () -> Unit) {
    val size = tree.size
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(start = SIDE + 2.dp, end = SIDE),
    ) {
        Text(
            text = stringResource(R.string.plan_steps_title),
            style = MaterialTheme.typography.titleMedium,
            color = MaterialTheme.colorScheme.primary,
            maxLines = 1,
            modifier = Modifier.alignByBaseline(),
        )
        if (size.steps > 0) {
            Text(
                text = texts.size(size),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).alignByBaseline(),
            )
        }
        if (size.blocks > 0) {
            TextButton(
                onClick = onToggleAll,
                contentPadding = PaddingValues(horizontal = 8.dp),
                modifier = Modifier.alignByBaseline().testTag(PlanTestTags.UNFOLD_ALL),
            ) {
                Text(
                    text = stringResource(if (folding.isAllUnfolded(tree)) R.string.plan_steps_fold_all else R.string.plan_steps_unfold_all),
                    maxLines = 1,
                )
            }
        }
    }
}

/** A line of the table's frame, which rounds its [first] and its [last] one and draws a rule between two. */
@Composable
private fun TableFrame(first: Boolean, last: Boolean, content: @Composable ColumnScope.() -> Unit) {
    val top = if (first) CORNER else 0.dp
    val bottom = if (last) CORNER else 0.dp
    Column(
        modifier = Modifier.fillMaxWidth().padding(horizontal = SIDE)
            .clip(RoundedCornerShape(topStart = top, topEnd = top, bottomStart = bottom, bottomEnd = bottom))
            .background(MaterialTheme.colorScheme.surfaceContainer),
    ) {
        content()
        if (!last) HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
    }
}

@Composable
private fun ColumnTitles(scene: StepTableScene) {
    val widths = scene.columns
    val style = MaterialTheme.typography.labelMedium
    val color = MaterialTheme.colorScheme.onSurfaceVariant
    Row(
        horizontalArrangement = Arrangement.spacedBy(COLUMN_GAP),
        // The rows say it all to who hears them.
        modifier = Modifier.fillMaxWidth().padding(horizontal = INSET, vertical = 8.dp).clearAndSetSemantics {},
    ) {
        Spacer(Modifier.width(DISCLOSURE))
        Text(PlanTexts.NUMBER, Modifier.width(widths.number), color = color, style = style, textAlign = TextAlign.End, maxLines = 1)
        Text(stringResource(R.string.plan_column_step), Modifier.weight(1f), color = color, style = style, maxLines = 1)
        if (scene.layout == StepTableLayout.Wide) {
            Text(stringResource(R.string.plan_column_type), Modifier.width(widths.type), color = color, style = style, maxLines = 1)
            Text(stringResource(R.string.agent), Modifier.width(widths.agent), color = color, style = style, maxLines = 1)
            Text(stringResource(R.string.usage_model), Modifier.width(widths.model), color = color, style = style, maxLines = 1)
        }
        Text(stringResource(R.string.status), Modifier.width(widths.status), color = color, style = style, maxLines = 1)
        Text(stringResource(R.string.plan_column_time), Modifier.width(widths.time), color = color, style = style, textAlign = TextAlign.End, maxLines = 1)
    }
}

/**
 * A step's row. A step opens its detail. A block folds, and a parallel step is a label; either opens when it has a stop of
 * its own to answer, and by its menu (a long press) always.
 */
@Composable
private fun StepRow(node: StepTree.Node, scene: StepTableScene, isUnfolded: Boolean, inWorktrees: Boolean, actions: StepTableActions) {
    val isBlock = node.rowClass == StepRowClass.Block
    val waits = node.waitsFor == StopWaiter.Person
    val background = when {
        waits -> KcColors.StatusPending.copy(alpha = 0.13f)
        isBlock -> MaterialTheme.colorScheme.onSurface.copy(alpha = 0.035f)
        else -> Color.Transparent
    }
    val base = Modifier.fillMaxWidth().testTag(PlanTestTags.planStep(node.step.number)).background(background)
    val open = { actions.onOpen(node.id) }
    val folds = isBlock && node.step.stop == null
    val row: @Composable (Modifier) -> Unit = { modifier ->
        if (scene.layout == StepTableLayout.Narrow) {
            NarrowRow(node, scene, isUnfolded, inWorktrees, actions.onToggle, modifier)
        } else {
            ColumnsRow(node, scene, isUnfolded, inWorktrees, actions.onToggle, modifier)
        }
    }
    if (!node.rowClass.isGroup) {
        row(base.clickable(onClick = open))
        return
    }
    val openLabel = stringResource(R.string.plan_step_open)
    val foldLabel = foldLabel(isUnfolded)
    MenuBox(
        anchor = { menu ->
            row(
                when {
                    folds -> base.combinedClickable(
                        onClickLabel = foldLabel,
                        onLongClickLabel = openLabel,
                        onLongClick = menu,
                        onClick = { actions.onToggle(node) },
                    )
                    node.step.stop != null -> base.combinedClickable(onLongClickLabel = openLabel, onLongClick = menu, onClick = open)
                    // A label: nothing happens when it is touched, so it does not read as a button.
                    else -> base.semantics(mergeDescendants = true) {}
                },
            )
        },
        items = { item(openLabel, onClick = open) },
    )
}

@Composable
private fun foldLabel(isUnfolded: Boolean): String = stringResource(if (isUnfolded) R.string.plan_block_fold else R.string.plan_block_unfold)

// With columns

@Composable
private fun ColumnsRow(
    node: StepTree.Node,
    scene: StepTableScene,
    isUnfolded: Boolean,
    inWorktrees: Boolean,
    onToggle: (StepTree.Node) -> Unit,
    modifier: Modifier,
) {
    val widths = scene.columns
    val wide = scene.layout == StepTableLayout.Wide
    val isGroup = node.rowClass.isGroup
    val isParallel = node.rowClass == StepRowClass.Parallel
    val style = MaterialTheme.typography.bodyMedium
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(COLUMN_GAP),
        modifier = modifier.heightIn(min = 48.dp).padding(horizontal = INSET, vertical = 6.dp),
    ) {
        Box(Modifier.width(DISCLOSURE), contentAlignment = Alignment.Center) { Disclosure(node, isUnfolded, onToggle) }
        Text(
            text = if (isParallel) "" else node.step.number.toString(),
            style = MaterialTheme.typography.bodySmall,
            color = gray,
            textAlign = TextAlign.End,
            maxLines = 1,
            modifier = Modifier.width(widths.number),
        )
        Column(Modifier.weight(1f).padding(start = INDENT * node.depth)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(title(node, inWorktrees, numbered = false), style = style, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                if (node.unreviewed) UnreviewedBadge()
            }
            if (!wide && !isGroup) KindLine(node, scene)
        }
        // A parallel step is a label: its line has the room of the columns it says nothing in.
        if (wide && !isParallel) {
            Text(scene.texts.type(node.type), style = style, color = gray, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.width(widths.type))
            val agent = StepAgent.of(node, scene.agents)
            Box(Modifier.width(widths.agent)) { agent?.let { StepAgentIcon(it, scene, size = 18.dp) } }
            Box(Modifier.width(widths.model)) { agent?.let { StepModelText(it, scene.texts, style) } }
        }
        if (!isParallel || node.step.stop != null) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(STATE_GAP),
                modifier = Modifier.width(widths.status),
            ) {
                if (!isGroup) Box(Modifier.size(STATE_ICON), contentAlignment = Alignment.Center) { StepStateIcon(node, 16.dp) }
                StateLine(node, scene.texts, barWidth = barWidth(wide), style = style)
            }
        }
        Box(Modifier.width(widths.time), contentAlignment = Alignment.CenterEnd) { TimeText(node, scene, style) }
    }
}

// On a phone's width

@Composable
private fun NarrowRow(
    node: StepTree.Node,
    scene: StepTableScene,
    isUnfolded: Boolean,
    inWorktrees: Boolean,
    onToggle: (StepTree.Node) -> Unit,
    modifier: Modifier,
) {
    val isGroup = node.rowClass.isGroup
    val said = scene.texts.row(node)
    Row(
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        // Deeper steps stop moving right, so a title keeps its room.
        modifier = modifier.heightIn(min = 48.dp).padding(start = INSET + INDENT * minOf(node.depth, 3), end = INSET, top = 10.dp, bottom = 10.dp),
    ) {
        Box(Modifier.padding(top = 1.dp).size(20.dp), contentAlignment = Alignment.Center) {
            // With nothing written for it, the icon is what says the state.
            if (isGroup) Disclosure(node, isUnfolded, onToggle) else StepStateIcon(node, 18.dp, description = said?.takeIf { it.repeatsIcon }?.text)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(
                    text = title(node, inWorktrees, numbered = true),
                    style = MaterialTheme.typography.bodyLarge,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f).alignByBaseline(),
                )
                TimeText(node, scene, MaterialTheme.typography.bodySmall, Modifier.alignByBaseline())
            }
            if (!isGroup) KindLine(node, scene)
            if (said != null && !said.repeatsIcon && said.pieces.isNotEmpty()) {
                StateLine(node, scene.texts, barWidth = barWidth(false), style = MaterialTheme.typography.bodySmall)
            }
            if (node.unreviewed) UnreviewedBadge()
        }
    }
}

// Pieces

/** What folds a block, or the mark of the steps that run at the same time. */
@Composable
private fun Disclosure(node: StepTree.Node, isUnfolded: Boolean, onToggle: (StepTree.Node) -> Unit) {
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    when (node.rowClass) {
        StepRowClass.Block -> {
            val turn by animateFloatAsState(if (isUnfolded) 90f else 0f, label = "disclosure")
            // The whole row folds, but one with a stop of its own opens: then the chevron is its own button.
            val own = node.step.stop != null
            Icon(
                Icons.Filled.ChevronRight,
                contentDescription = if (own) foldLabel(isUnfolded) else null,
                tint = gray,
                modifier = Modifier.then(if (own) Modifier.clickable { onToggle(node) } else Modifier).size(20.dp).rotate(turn),
            )
        }
        StepRowClass.Parallel -> Icon(Icons.Filled.ViewColumn, contentDescription = null, tint = gray, modifier = Modifier.size(18.dp))
        else -> Unit
    }
}

/** «#12 Title», the number only in the layout without its column; a parallel step says that it is one before its title. */
@Composable
private fun title(node: StepTree.Node, inWorktrees: Boolean, numbered: Boolean): AnnotatedString {
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    val text = planTexts().title(node.step)
    if (node.rowClass == StepRowClass.Parallel) {
        val label = stringResource(R.string.plan_step_type_parallel)
        val worktrees = stringResource(R.string.plan_parallel_worktrees)
        return buildAnnotatedString {
            withStyle(SpanStyle(color = gray)) {
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(label + StepRowText.SEPARATOR + text) }
                if (inWorktrees) append(StepRowText.SEPARATOR + worktrees)
            }
        }
    }
    val color = if (node.state == StepState.Pending) gray else MaterialTheme.colorScheme.onSurface
    val weight = if (node.rowClass == StepRowClass.Block) FontWeight.SemiBold else FontWeight.Normal
    return buildAnnotatedString {
        if (numbered) withStyle(SpanStyle(color = gray)) { append("#${node.step.number} ") }
        withStyle(SpanStyle(color = color, fontWeight = weight)) { append(text) }
    }
}

/** «Revisión · [icon] Opus 5.5»: what the columns say in the layouts without them. */
@Composable
private fun KindLine(node: StepTree.Node, scene: StepTableScene) {
    val style = MaterialTheme.typography.bodySmall
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
        val agent = StepAgent.of(node, scene.agents)
        Text(scene.texts.type(node.type) + if (agent != null) StepRowText.SEPARATOR.trimEnd() else "", style = style, color = gray, maxLines = 1)
        if (agent != null) {
            StepAgentIcon(agent, scene, size = 14.dp)
            StepModelText(agent, scene.texts, style)
        }
    }
}

/** How faint the icon of an agent that is to do a step is. */
private const val PLANNED_ICON = 0.45f

/** A step's model, in gray while no agent has said it, as the title of a step to come, when who hears it is told it is planned. */
@Composable
private fun StepModelText(agent: StepAgent, texts: PlanTexts, style: TextStyle) {
    val model = texts.model(agent) ?: return
    val planned = agent.modelIsPlanned
    Text(
        model,
        style = style,
        color = if (planned) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.onSurface,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = if (planned) texts.planned(model).let { said -> Modifier.semantics { contentDescription = said } } else Modifier,
    )
}

/**
 * The icon of the agent that did a step, with how many when there were several; who hears it is told its name. Faint for
 * the one that is to do it.
 */
@Composable
private fun StepAgentIcon(agent: StepAgent, scene: StepTableScene, size: Dp) {
    val id = agent.id ?: return
    StepAgentIcon(agent, agentName(SessionAgent.named(id, scene.agents)), scene.texts, size)
}

@Composable
internal fun StepAgentIcon(agent: StepAgent, name: String, texts: PlanTexts, size: Dp) {
    val id = agent.id ?: return
    val said = texts.agents(if (agent.isPlanned) texts.planned(name) else name, agent.launched)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp),
        modifier = Modifier.clearAndSetSemantics { contentDescription = said },
    ) {
        Box(Modifier.alpha(if (agent.isPlanned) PLANNED_ICON else 1f)) { AgentIconView(AgentIcon.of(id), size = size) }
        if (agent.launched > 1) {
            Text(PlanTexts.times(agent.launched), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
        }
    }
}

/** A block's bar, and what the row says of where its step is, each piece in its colour. */
@Composable
private fun StateLine(node: StepTree.Node, texts: PlanTexts, barWidth: Dp, style: TextStyle) {
    val said = texts.row(node) ?: return
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(STATE_GAP)) {
        val progress = node.progress
        if (node.rowClass == StepRowClass.Block) {
            if (progress != null && progress.total > 0) PlanBar(progress.done, progress.total, barColor(node), Modifier.width(barWidth))
            // Koe's own stop in a block, which has no icon of its own.
            if (node.waitsFor == StopWaiter.Koe) KoeFox(size = STATE_FOX)
        }
        Text(said.styled(), style = style, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** The pieces in a line, each in its colour; the plain ones take the colour of where they are. */
@Composable
internal fun StepRowText.styled(): AnnotatedString {
    val green = SystemColor.Green.current
    val red = SystemColor.Red.current
    return buildAnnotatedString {
        pieces.forEachIndexed { index, piece ->
            if (index > 0) append(StepRowText.SEPARATOR)
            val color = when (piece.tone) {
                StepRowText.Tone.Plain -> Color.Unspecified
                StepRowText.Tone.Good -> green
                StepRowText.Tone.Bad -> red
                StepRowText.Tone.Waiting -> KcColors.StatusPending
            }
            withStyle(SpanStyle(color = color)) { append(piece.text) }
        }
    }
}

@Composable
private fun barColor(node: StepTree.Node): Color = when {
    node.state == StepState.Done -> SystemColor.Green.current
    node.state == StepState.Stopped && node.waitsFor == StopWaiter.Person -> KcColors.StatusPending
    node.state == StepState.Underway -> SystemColor.Blue.current
    else -> MaterialTheme.colorScheme.onSurfaceVariant
}

@Composable
private fun TimeText(node: StepTree.Node, scene: StepTableScene, style: TextStyle, modifier: Modifier = Modifier) {
    val elapsed = node.elapsed(scene.now) ?: return
    val waits = elapsed is PlanElapsed.Waiting && node.waitsFor == StopWaiter.Person
    Text(
        text = scene.texts.elapsed(elapsed),
        // Figures of one width: the times line up and do not move as they grow.
        style = style.copy(fontFeatureSettings = "tnum"),
        color = if (waits) KcColors.StatusPending else MaterialTheme.colorScheme.onSurfaceVariant,
        maxLines = 1,
        softWrap = false,
        modifier = modifier,
    )
}

/** «Sin revisar»: the step left changes no review covers. */
@Composable
private fun UnreviewedBadge() = StatusChip(stringResource(R.string.plan_unreviewed), SystemColor.Orange.current)

/** How a step's state is drawn, for a test to read as the table does. */
internal enum class StepIcon {
    /** The only one that turns: an agent works on the step. */
    Working,
    Koe,
    Done,

    /** It waits for the person. */
    Waits,

    /** Stopped or paused, waiting for nobody. */
    OnHold,
    Ready,
    Pending,
    Skipped,
    ;

    companion object {
        fun of(node: StepTree.Node): StepIcon = when {
            node.waitsFor == StopWaiter.Koe -> Koe
            // A split step is at work in its pieces: until it is done its icon says only that it is not.
            node.rowClass == StepRowClass.Split && node.waitsFor == null && !node.step.isSettled -> Pending
            else -> when (node.state) {
                StepState.Working -> Working
                StepState.Done -> Done
                StepState.Stopped -> if (node.waitsFor == StopWaiter.Person) Waits else OnHold
                StepState.Paused -> OnHold
                StepState.Ready -> Ready
                StepState.Skipped -> Skipped
                StepState.Pending, StepState.Underway, is StepState.Other -> Pending
            }
        }
    }
}

/** Where a step is, as its icon; [description] says it to who does not see it, where no text beside it does. */
@Composable
internal fun StepStateIcon(node: StepTree.Node, size: Dp, description: String? = null) {
    val gray = MaterialTheme.colorScheme.onSurfaceVariant
    val light = gray.copy(alpha = 0.45f)
    val modifier = Modifier.size(size).semantics { if (description != null) contentDescription = description }
    when (StepIcon.of(node)) {
        StepIcon.Working -> CircularProgressIndicator(strokeWidth = 2.dp, color = SystemColor.Blue.current, modifier = modifier.padding(1.dp))
        StepIcon.Koe -> KoeFox(modifier, size = size)
        StepIcon.Done -> StateSymbol(Icons.Filled.CheckCircle, SystemColor.Green.current, modifier)
        StepIcon.Waits -> StateSymbol(Icons.Filled.PauseCircle, KcColors.StatusPending, modifier)
        StepIcon.OnHold -> StateSymbol(Icons.Filled.PauseCircle, gray, modifier)
        StepIcon.Ready -> DashedCircle(gray, modifier)
        StepIcon.Pending -> StateSymbol(Icons.Filled.RadioButtonUnchecked, light, modifier)
        StepIcon.Skipped -> StateSymbol(Icons.Filled.SkipNext, light, modifier)
    }
}

@Composable
private fun StateSymbol(icon: ImageVector, tint: Color, modifier: Modifier) =
    Icon(icon, contentDescription = null, tint = tint, modifier = modifier)

/** The step waits for a free agent: Material has no dashed circle. */
@Composable
private fun DashedCircle(color: Color, modifier: Modifier) {
    Canvas(modifier) {
        // The size of Material's circles, 20 of 24, with twelve dashes.
        val radius = size.minDimension * 9 / 24
        val dash = (2 * PI * radius / 24).toFloat()
        drawCircle(color, radius, style = Stroke(size.minDimension / 12, pathEffect = PathEffect.dashPathEffect(floatArrayOf(dash, dash))))
    }
}

/** How far something is, as a thin bar of its own width, which the count beside it says in words. */
@Composable
internal fun PlanBar(done: Int, total: Int, color: Color, modifier: Modifier = Modifier) {
    Box(modifier.heightIn(min = 4.dp, max = 4.dp).clip(CircleShape).background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.12f))) {
        Box(Modifier.fillMaxHeight().fillMaxWidth(if (total > 0) done.toFloat() / total else 0f).clip(CircleShape).background(color))
    }
}

private val STATE_ICON = 18.dp
private val STATE_FOX = 16.dp
private val STATE_GAP = 8.dp
private fun barWidth(wide: Boolean) = if (wide) 56.dp else 36.dp

private val SIDE = 16.dp
private val INSET = 14.dp
private val INDENT = 14.dp
private val COLUMN_GAP = 10.dp
private val DISCLOSURE = 20.dp
private val CORNER = 16.dp
