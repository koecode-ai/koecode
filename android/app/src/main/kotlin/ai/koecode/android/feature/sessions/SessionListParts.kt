// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.feature.common.blockText
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.koewire.PlanStatus
import ai.koecode.state.SessionBell
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.KoeFox
import ai.koecode.ui.KoePixelArt
import ai.koecode.ui.MenuBox
import ai.koecode.ui.MenuButton
import ai.koecode.ui.StatusDot
import ai.koecode.ui.theme.SystemColor
import androidx.annotation.StringRes
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.AccountTree
import androidx.compose.material.icons.filled.Bolt
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.Inbox
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Pets
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Inbox
import androidx.compose.material.icons.outlined.Mail
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.takeOrElse

// The pieces of the session list, as the iPhone draws them (SessionRowView.swift): rows on rounded cards over the app's background.

/** A card of the list: the iPhone's glass rectangle (12 pt corners), [tint] behind it when it calls for attention. */
@Composable
fun Modifier.listCard(tint: Color? = null): Modifier {
    val base = MaterialTheme.colorScheme.surfaceContainer.copy(alpha = 0.75f)
    return clip(RoundedCornerShape(12.dp)).background(base).then(if (tint != null) Modifier.background(tint) else Modifier)
}

/**
 * The session open in the right pane, with two panes (the iPad's selected row): the card tinted and outlined
 * in the accent colour, and announced as selected.
 */
@Composable
fun Modifier.selectedMark(selected: Boolean): Modifier {
    if (!selected) return this
    val accent = MaterialTheme.colorScheme.primary
    return background(accent.copy(alpha = 0.12f))
        .border(1.5.dp, accent, RoundedCornerShape(12.dp))
        .semantics { this.selected = true }
}

/** The colour of a status dot (the iPhone's: system orange, purple, blue, green; grey at half for none). */
@Composable
fun StatusTone?.color(): Color = when (this) {
    StatusTone.Failure -> SystemColor.Red.current
    StatusTone.Attempt -> SystemColor.Gray.current
    StatusTone.Attention -> SystemColor.Orange.current
    StatusTone.Compacting -> SystemColor.Purple.current
    StatusTone.Working -> SystemColor.Blue.current
    StatusTone.Ready -> SystemColor.Green.current
    StatusTone.Off, null -> SystemColor.Gray.current.copy(alpha = 0.5f)
}

@Composable
private fun ToneDot(tone: StatusTone?) = StatusDot(tone.color(), Modifier.size(DOT_SIZE))

private val DOT_SIZE = 8.dp

/**
 * The bell of a row that needs the user, before its dot. It takes the dot's height, so a card's dot stays where it is
 * without it.
 */
@Composable
private fun SessionBell(reason: SessionBell) {
    val orange = SystemColor.Orange.current
    Box(
        modifier = Modifier
            .size(width = BELL_SIZE, height = DOT_SIZE)
            .requiredSize(BELL_SIZE)
            .background(orange.copy(alpha = 0.18f), CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            painter = painterResource(R.drawable.ic_bell_badge),
            contentDescription = stringResource(if (reason == SessionBell.Waiting) R.string.attention_waiting else R.string.session_finished_while_away),
            tint = orange,
            modifier = Modifier.size(14.dp),
        )
    }
}

private val BELL_SIZE = 20.dp

@Composable
private fun Chevron() {
    Icon(
        imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
        contentDescription = null,
        tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f),
        modifier = Modifier.size(18.dp),
    )
}

// --- The view selector ----------------------------------------------------------------------------------

/**
 * Projects, Active, «Lo que te espera»: the iPhone's three icons in a capsule (`SessionListFilterSelector`). The last
 * one always carries how many things wait for the user ([waitingCount], of every connected engine) while above 0.
 */
@Composable
fun SessionListFilterSelector(filter: SessionListFilter, onSelect: (SessionListFilter) -> Unit, modifier: Modifier = Modifier, waitingCount: Int = 0) {
    val pickerLabel = stringResource(R.string.session_list_view_picker)
    Row(
        modifier = modifier
            .background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.06f), CircleShape)
            .padding(2.dp)
            .semantics { contentDescription = pickerLabel },
        horizontalArrangement = Arrangement.spacedBy(1.dp),
    ) {
        SessionListFilter.entries.forEach { option ->
            val selected = option == filter
            val accent = MaterialTheme.colorScheme.primary
            val touches = remember { MutableInteractionSource() }
            Box(
                modifier = Modifier
                    .size(width = 36.dp, height = 30.dp)
                    .clickable(interactionSource = touches, indication = null, role = Role.Tab) { onSelect(option) }
                    .semantics { this.selected = selected }
                    .testTag(SessionsTestTags.filter(option.name.lowercase())),
                contentAlignment = Alignment.Center,
            ) {
                // The capsule clips its fill and the touch's ripple alone: the count reaches the button's corner.
                Box(
                    Modifier
                        .matchParentSize()
                        .clip(CircleShape)
                        .background(if (selected) accent.copy(alpha = 0.18f) else Color.Transparent)
                        .indication(touches, LocalIndication.current),
                )
                Icon(
                    imageVector = option.icon(selected),
                    contentDescription = stringResource(option.title),
                    tint = if (selected) accent else MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.size(18.dp),
                )
                if (option == SessionListFilter.Inbox && waitingCount > 0) {
                    Text(
                        text = if (waitingCount > 99) "99+" else waitingCount.toString(),
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        color = Color.White,
                        modifier = Modifier
                            .align(Alignment.TopEnd)
                            .clip(CircleShape)
                            .background(SystemColor.Orange.current)
                            .padding(horizontal = 4.dp)
                            .testTag(SessionsTestTags.WAITING_COUNT),
                    )
                }
            }
        }
    }
}

@get:StringRes
private val SessionListFilter.title: Int
    get() = when (this) {
        SessionListFilter.Projects -> R.string.projects
        SessionListFilter.Active -> R.string.filter_active_sessions
        SessionListFilter.Inbox -> R.string.waiting_list
    }

private fun SessionListFilter.icon(selected: Boolean): ImageVector = when (this) {
    SessionListFilter.Projects -> if (selected) Icons.Filled.Folder else Icons.Outlined.Folder
    SessionListFilter.Active -> if (selected) Icons.Filled.Bolt else Icons.Outlined.Bolt
    SessionListFilter.Inbox -> if (selected) Icons.Filled.Inbox else Icons.Outlined.Inbox
}

// --- A project ------------------------------------------------------------------------------------------

/** A project on the first level: its badge, its name, how many sessions, the bell while one of them has it, its dot, and the way in. */
@Composable
fun ProjectCardRow(project: ProjectCard, onOpen: () -> Unit, modifier: Modifier = Modifier) {
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp)
            .listCard()
            .clickable(role = Role.Button, onClick = onOpen)
            .padding(horizontal = 16.dp, vertical = 14.dp)
            .testTag(SessionsTestTags.project(project.projectId)),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        ProjectBadgeIcon(project.badge, size = 28.dp)
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(text = project.name, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            project.engineName?.let { EngineLabel(it) }
            Text(
                text = pluralStringResource(R.plurals.session_count, project.sessions.size, project.sessions.size),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (project.tone != null || project.bell != null) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                project.bell?.let { SessionBell(it) }
                // Without a dot its room stays, so the bells fall on one column.
                if (project.tone != null) ToneDot(project.tone) else Spacer(Modifier.size(DOT_SIZE))
            }
        }
        Chevron()
    }
}

/** The header of a project in «Activas»: its badge and name, the way into it. */
@Composable
fun ActiveProjectHeader(project: ProjectCard, onOpen: () -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(role = Role.Button, onClick = onOpen)
            .padding(start = 24.dp, end = 24.dp, top = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        ProjectBadgeIcon(project.badge, size = 20.dp)
        Text(
            text = project.name,
            style = MaterialTheme.typography.titleSmall,
            fontWeight = FontWeight.SemiBold,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Chevron()
    }
}

/** An open plan of the project (the iPhone's `ProjectPlanCard`): orange when it needs the user. */
@Composable
fun PlanCardRow(plan: PlanCard, onOpen: () -> Unit, modifier: Modifier = Modifier) {
    val orange = SystemColor.Orange.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp)
            .listCard(tint = if (plan.needsAttention) orange.copy(alpha = 0.15f) else null)
            .clickable(onClick = onOpen)
            .padding(horizontal = 16.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Icon(
            imageVector = if (plan.needsAttention) Icons.Filled.Error else Icons.Filled.AccountTree,
            contentDescription = null,
            tint = if (plan.needsAttention) orange else MaterialTheme.colorScheme.primary,
            modifier = Modifier.size(22.dp),
        )
        Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(
                text = stringResource(R.string.dot_joined, plan.title, stringResource(planStatusText(plan.status))),
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                color = if (plan.needsAttention) orange else MaterialTheme.colorScheme.onSurface,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            if (plan.total > 0) {
                Text(
                    text = stringResource(R.string.plan_steps_progress, plan.done, plan.total),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@StringRes
internal fun planStatusText(status: PlanStatus): Int = when (status) {
    PlanStatus.Drafting -> R.string.plan_status_drafting
    PlanStatus.Running -> R.string.plan_status_running
    PlanStatus.Paused -> R.string.plan_status_paused
    PlanStatus.NeedsAttention -> R.string.plan_status_needs_attention
    PlanStatus.Completed -> R.string.plan_status_completed
    PlanStatus.Merged -> R.string.plan_status_merged
    PlanStatus.Aborted -> R.string.plan_status_aborted
    PlanStatus.Archived, is PlanStatus.Unknown -> R.string.plan_status_archived
}

// --- A session ------------------------------------------------------------------------------------------

/**
 * A session on its card (the iPhone's `SessionRowView`): the main session of its project wears the project's
 * badge and its name stressed; a running one, its name in bold. Under the name, the start of its last message
 * (its folder until one is held). Tapping opens its chat; a long press, its actions.
 */
@Composable
fun SessionCardRow(row: SessionRow, onOpen: () -> Unit, onAction: (SessionRow, SessionAction) -> Unit, modifier: Modifier = Modifier, selected: Boolean = false) {
    SessionMenuBox(row, onAction) { openMenu ->
        Row(
            modifier = modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .listCard()
                .selectedMark(selected)
                .combinedClickable(role = Role.Button, onClick = onOpen, onLongClick = openMenu.takeIf { row.actions.isNotEmpty() })
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (row.isMain && row.badge != null) ProjectBadgeIcon(row.badge, size = 22.dp)
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(
                        text = row.name,
                        style = if (row.isMain) MaterialTheme.typography.titleMedium else MaterialTheme.typography.bodyLarge,
                        fontWeight = if (row.isMain || row.running) FontWeight.SemiBold else FontWeight.Normal,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
                row.agent?.let { AgentLabel(it, Modifier.testTag(SessionsTestTags.agentLabel(row.ref.sessionId))) }
                row.engineName?.let { EngineLabel(it) }
                row.block?.let {
                    Text(
                        text = blockText(it),
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.Medium,
                        color = SystemColor.Orange.current,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.testTag(SessionsTestTags.blocked(row.ref.sessionId)),
                    )
                }
                Text(
                    text = row.lastMessage ?: row.path,
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = if (row.lastMessage != null) 2 else 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            SessionTrailingColumn(row, titleStyle = if (row.isMain) MaterialTheme.typography.titleMedium else MaterialTheme.typography.bodyLarge)
        }
    }
}

/**
 * A session card's right column, at the top of the card: Koe's paw print on the title's line when Koe looks after the
 * session, the queued count, the bell and the status dot under it. A card without the paw print keeps its place empty, so every
 * card's dot falls on the same spot and the dots line up down the list.
 */
@Composable
private fun RowScope.SessionTrailingColumn(row: SessionRow, titleStyle: TextStyle) {
    Column(
        modifier = Modifier.align(Alignment.Top),
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        // One line of the title high, so the paw print sits on the name's line.
        val titleLine = with(LocalDensity.current) { titleStyle.lineHeight.takeOrElse { titleStyle.fontSize * 1.2f }.toDp() }
        Box(modifier = Modifier.width(FOOTPRINT_SIZE).height(titleLine), contentAlignment = Alignment.Center) {
            if (row.hasKoeFootprint) KoeFootprintMark(Modifier.testTag(SessionsTestTags.koeFootprint(row.ref.sessionId)))
        }
        // The dot (the last item) under the paw print's centre; the queued count and the bell, when there are, to its left.
        Row(
            modifier = Modifier.padding(end = (FOOTPRINT_SIZE - DOT_SIZE) / 2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (row.queued > 0) QueuedCount(row)
            row.bell?.let { SessionBell(it) }
            ToneDot(row.tone)
        }
    }
}

/** The paw print's size in a session card. */
private val FOOTPRINT_SIZE = 20.dp

/** The messages waiting for the session, next to its state: a discreet mail mark and their count. */
@Composable
private fun QueuedCount(row: SessionRow) {
    val description = pluralStringResource(R.plurals.queue_count, row.queued, row.queued)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(2.dp),
        modifier = Modifier
            .testTag(SessionsTestTags.queued(row.ref.sessionId))
            .clearAndSetSemantics { contentDescription = description },
    ) {
        Icon(
            Icons.Outlined.Mail,
            contentDescription = null,
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.size(14.dp),
        )
        Text(text = row.queued.toString(), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** [content] with the session's menu, opened by the function it gets (a long press, as the iPhone's context menu). */
@Composable
private fun SessionMenuBox(row: SessionRow, onAction: (SessionRow, SessionAction) -> Unit, content: @Composable (openMenu: () -> Unit) -> Unit) {
    MenuBox(modifier = Modifier.testTag(SessionsTestTags.actions(row.ref)), anchor = content) {
        row.actions.forEach { action ->
            item(
                stringResource(actionText(action)),
                Modifier.testTag(SessionsTestTags.action(action)),
                destructive = action == SessionAction.Delete,
            ) { onAction(row, action) }
        }
    }
}

@StringRes
private fun actionText(action: SessionAction): Int = when (action) {
    SessionAction.Start -> R.string.session_start
    SessionAction.Close -> R.string.close_session
    SessionAction.Clear -> R.string.clear_context
    SessionAction.Dismiss -> R.string.session_mark_read
    SessionAction.Delete -> R.string.delete_session
    SessionAction.GiveToKoe -> R.string.koe_footprint_give
    SessionAction.TakeFromKoe -> R.string.koe_footprint_take
}

/**
 * The paw print of a session Koe looks after (`koe_footprint` `koe`), at the top of its card's right column and after
 * its name in its chat's header:
 * Material's `Pets` in Koe's orange, read as «Koe looks after it». The same mark as `pawprint.fill` on Apple and the
 * desktop; Koe's own messages keep the fox, which names who speaks.
 */
@Composable
fun KoeFootprintMark(modifier: Modifier = Modifier, size: Dp = FOOTPRINT_SIZE) {
    Icon(
        imageVector = Icons.Filled.Pets,
        contentDescription = stringResource(R.string.koe_footprint_mark),
        tint = KoeOrange,
        modifier = modifier.size(size),
    )
}

/** Koe's orange, the fox's own. */
private val KoeOrange = KoePixelArt.palette.getValue('O')

// --- Koe ------------------------------------------------------------------------------------------------

/**
 * Koe's band at the foot of the list, outside projects and views, as on the iPhone and the Mac. Its «⋯» is Koe's menu, as
 * the iPhone's (`KoeMenu.swift`): «Pausar a Koe» or «Reanudar a Koe» as [paused] says (null: the engine has no pause), and
 * «What Koe did» ([onLog], null while the engine keeps no log). Paused, the band says so under Koe's name.
 */
@Composable
fun KoeBand(
    engineId: String,
    engineName: String?,
    koe: SessionRow?,
    onOpen: () -> Unit,
    onLog: (() -> Unit)? = null,
    paused: Boolean? = null,
    onPause: (Boolean) -> Unit = {},
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp, vertical = 8.dp)
            .listCard()
            .clickable(role = Role.Button, onClick = onOpen)
            .padding(horizontal = 16.dp, vertical = 10.dp)
            .testTag(SessionsTestTags.koeBand(engineId)),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        KoeFox(size = 28.dp)
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = stringResource(R.string.orchestrator_session_name),
                fontWeight = if (koe?.running != false) FontWeight.SemiBold else FontWeight.Normal,
            )
            if (paused == true) {
                Text(
                    text = stringResource(R.string.koe_paused_note),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.testTag(SessionsTestTags.KOE_PAUSED),
                )
            }
            engineName?.let { EngineLabel(it) }
        }
        koe?.let { ToneDot(it.tone) }
        if (onLog != null || paused != null) {
            MenuButton(rememberVectorPainter(Icons.Filled.MoreVert), stringResource(R.string.project_more), Modifier.testTag(SessionsTestTags.KOE_MENU)) {
                paused?.let { now ->
                    item(stringResource(if (now) R.string.koe_menu_resume else R.string.koe_menu_pause), Modifier.testTag(SessionsTestTags.KOE_PAUSE)) {
                        onPause(!now)
                    }
                }
                onLog?.let { log ->
                    item(stringResource(R.string.autonomy_log_title), Modifier.testTag(SessionsTestTags.KOE_LOG)) { log() }
                }
            }
        }
    }
}


