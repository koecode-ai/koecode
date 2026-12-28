// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.git.DiffRows
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.koewire.Diff
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.withStyle
import ai.koecode.state.chat.ChatThreadBlock
import ai.koecode.state.chat.ChatThreadStep
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.LocalThreadDetail
import ai.koecode.ui.theme.ThreadDetailColors
import ai.koecode.ui.theme.LocalDarkTheme
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.DriveFileMove
import androidx.compose.material.icons.automirrored.outlined.NoteAdd
import androidx.compose.material.icons.filled.Build
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.ui.draw.alpha
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.material.icons.filled.GppMaybe
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.outlined.Checklist
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.RadioButtonUnchecked
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.runtime.key
import androidx.compose.ui.draw.rotate
import androidx.compose.material3.HorizontalDivider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.onVisibilityChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.delay

// The chat's work thread, drawn: each block of ChatThread.blocks as one item of the chat's list. The views word
// nothing and decide nothing: the texts, whether a row opens and whether it starts open come from ChatThreadRows.

/** The widest the thread grows: on a tablet or a foldable it is a centred column. */
private val THREAD_MAX_WIDTH = 700.dp

/** The height of a step's line, at least a touch target. */
private val STEP_HEIGHT = 48.dp

private val STEP_ICON = 18.dp

/** A thread's text in the app's language. */
@Composable
internal fun ThreadText.text(): String = when (this) {
    is ThreadText.Res -> stringResource(id, *args.toTypedArray())
    is ThreadText.Plural -> pluralStringResource(id, count, *args.toTypedArray())
    is ThreadText.Plain -> text
}

/** The Material icon of each of the thread's icons: the one place they are mapped. */
internal val ThreadIcon.vector: ImageVector
    get() = when (this) {
        ThreadIcon.Description -> Icons.Outlined.Description
        ThreadIcon.Search -> Icons.Filled.Search
        ThreadIcon.Edit -> Icons.Outlined.Edit
        ThreadIcon.NoteAdd -> Icons.AutoMirrored.Outlined.NoteAdd
        ThreadIcon.Terminal -> Icons.Outlined.Terminal
        ThreadIcon.Delete -> Icons.Outlined.Delete
        ThreadIcon.DriveFileMove -> Icons.AutoMirrored.Outlined.DriveFileMove
        ThreadIcon.Language -> Icons.Outlined.Language
        ThreadIcon.Tool -> Icons.Filled.Build
    }

/** What a block of the thread can do: everything it sends goes through these. */
internal class ThreadActions(
    val online: Boolean,
    val onRetry: (messageId: String) -> Unit,
    /** Opens a file of the session in its Files viewer; null when it cannot ([ThreadFileOpener]). */
    val openFile: (file: ThreadFile) -> (() -> Unit)?,
    /** The pending permission's card and what each of its buttons answers. */
    val permission: PermissionCard?,
    val onAnswer: (ThreadPermissionButton) -> Unit,
    val usesACPToolTitles: Boolean = false,
    /** Loads a call of the chat with its whole input; false when it could not. */
    val loadWholeItem: suspend (itemId: String) -> Boolean = { true },
)

/**
 * One block of the thread in its column: full width on a phone, centred and at most 700 dp on a tablet.
 */
@Composable
internal fun ThreadBlockItem(block: ChatThreadBlock, footer: ChatThreadBlock.Meta?, actions: ThreadActions, modifier: Modifier = Modifier) {
    Box(modifier = modifier.fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
        Box(modifier = Modifier.widthIn(max = THREAD_MAX_WIDTH).fillMaxWidth().testTag(ChatTestTags.entry(block.id))) {
            when (block) {
                is ChatThreadBlock.User -> UserMessage(block.entry, actions.online, actions.onRetry, Modifier)
                is ChatThreadBlock.Text -> AssistantMessage(block.entry, Modifier)
                is ChatThreadBlock.Steps -> StepsBlock(block.steps, actions, footer)
                is ChatThreadBlock.Meta -> TurnLine(block)
                is ChatThreadBlock.Permission -> PermissionBlock(block, actions)
                is ChatThreadBlock.Row -> ChatEntryItem(block.entry, actions.online, actions.onRetry)
            }
        }
    }
}

// --- Steps -------------------------------------------------------------------------------------------

@Composable
private fun StepsBlock(steps: List<ChatThreadStep>, actions: ThreadActions, footer: ChatThreadBlock.Meta? = null) {
    Surface(color = MaterialTheme.colorScheme.surfaceContainerLow, shape = RoundedCornerShape(18.dp)) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
            steps.forEachIndexed { index, step ->
                key(step.id) {
                    var choice by rememberSaveable { mutableStateOf<Boolean?>(null) }
                    if (index > 0) HorizontalDivider()
                    val base = ThreadStepRow.of(step)
                    val command = base as? ThreadCommandRow
                    var clipped by remember(command?.command, actions.usesACPToolTitles) { mutableStateOf(false) }
                    val showPrompt = command?.needsPrompt(clipped, actions.usesACPToolTitles) == true
                    val row = if (command != null && showPrompt) command.copy(opens = true) else base
                    val open = row.opens && (choice ?: row.opensByDefault)
                    val disclose = LocalChatDisclosure.current
                    StepLine(row, open, actions, step.runningSince(), { clipped = it }) {
                        disclose()
                        choice = !open
                    }
                    if (open) StepDetail(step, row, actions, showPrompt)
                }
            }
            if (footer != null) {
                HorizontalDivider()
                Box(Modifier.padding(vertical = 6.dp)) { TurnLine(footer) }
            }
        }
    }
}

/**
 * A step's line: the icon of its kind, the tool name in onSurface and the object in grey, then its counts or duration, the
 * option chosen, any failure and, when it opens, the chevron. The end stays whole; the object is what gets cut.
 */
@Composable
private fun StepLine(row: ThreadStepRow, open: Boolean, actions: ThreadActions, start: Long?, onClip: (Boolean) -> Unit, onToggle: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    val toggle = stringResource(ThreadFormat.disclosureLabel(open))
    val icon: ThreadIcon
    val verb: String?
    val name: String?
    val obj: String?
    var additions: Int? = null
    var deletions: Int? = null
    var answer: ThreadText? = null
    val state = row.state
    when (row) {
        is ThreadGroupRow -> {
            icon = row.icon
            verb = row.title.text()
            name = null
            obj = null
        }
        is ThreadEditRow -> {
            icon = row.look.icon
            name = row.look.name
            verb = row.look.verb?.let { stringResource(it) }
            obj = row.name
            additions = row.additions
            deletions = row.deletions
            answer = row.answer
        }
        is ThreadCommandRow -> {
            icon = row.look.icon
            name = row.look.name
            verb = row.look.verb?.let { stringResource(it) }
            obj = row.command
            answer = row.answer
        }
        is ThreadToolRow -> {
            icon = row.look.icon
            name = row.look.name ?: row.title
            verb = row.look.verb?.let { stringResource(it) } ?: row.title
            obj = row.obj
            answer = row.answer
        }
    }
    val failure = row.failure?.text()
    val status = if (failure == null) stringResource(state.label) else null
    val expansion = if (row.opens) stringResource(if (open) R.string.expanded else R.string.collapsed) else null
    val file = row.file
    val launch = file?.let(actions.openFile)
    val answerText = answer?.text()
    var visible by remember { mutableStateOf(false) }
    val disclosure = Modifier.heightIn(min = STEP_HEIGHT)
        .then(if (start != null) Modifier.onVisibilityChanged(minFractionVisible = 0.01f) { visible = it } else Modifier)
        .then(if (row.opens) Modifier.clickable(role = Role.Button, onClickLabel = toggle, onClick = onToggle) else Modifier)
        .semantics(mergeDescendants = true) {
            if (launch != null) contentDescription = listOfNotNull(verb, obj, failure, answerText).joinToString(", ")
            if (status != null || expansion != null) stateDescription = listOfNotNull(status, expansion).joinToString(", ")
        }
        .padding(end = 4.dp)
    @Composable
    fun Tail() {
        ChangeCounts(additions, deletions)
        if (start != null && visible) StepClock(start)
        answerText?.let { Text(text = it, style = MaterialTheme.typography.labelMedium, color = colors.onSurfaceVariant, maxLines = 1) }
        failure?.let {
            Text(it, style = MaterialTheme.typography.labelMedium, color = colors.error,
                modifier = if (launch == null) Modifier else Modifier.clearAndSetSemantics {})
        }
    }
    if (file != null && launch != null && obj != null) {
        // The prefix also toggles on touch. Only the trailing control takes keyboard and accessibility focus.
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Row(
                Modifier.heightIn(min = STEP_HEIGHT).clearAndSetSemantics {}
                    .then(if (row.opens) Modifier.pointerInput(open) { detectTapGestures { onToggle() } } else Modifier)
                    .padding(end = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically,
            ) {
                StepIcon(icon, state)
                if (!actions.usesACPToolTitles) name?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = colors.onSurface) }
            }
            BoxWithConstraints(Modifier.weight(1f)) {
                val limit = (maxWidth * 0.52f).coerceAtLeast(STEP_HEIGHT)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    FileName(if (actions.usesACPToolTitles) name ?: obj else obj, file, launch, MaterialTheme.typography.bodyMedium, Modifier.widthIn(max = limit))
                    Row(
                        Modifier.weight(1f).then(disclosure).testTag("step-detail-" + row.id),
                        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        FlowRow(
                            Modifier.weight(1f),
                            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
                        ) { Tail() }
                        if (row.opens) Chevron(open)
                    }
                }
            }
        }
        return
    }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        modifier = Modifier.fillMaxWidth().then(disclosure),
    ) {
        StepIcon(icon, state)
        Row(modifier = Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            if (row is ThreadGroupRow) {
                val spoken = listOfNotNull(verb, row.detail?.text()).joinToString(" ")
                val label = buildAnnotatedString {
                    if (actions.usesACPToolTitles) append(row.acpTitle)
                    else row.parts.forEachIndexed { index, part ->
                        if (index > 0) append(" · ")
                        append(part.name)
                        val value = part.value.text()
                        if (value != part.name) {
                            withStyle(SpanStyle(color = colors.onSurfaceVariant)) { append(" $value") }
                        }
                    }
                }
                Text(label, Modifier.clearAndSetSemantics { contentDescription = spoken },
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                    style = MaterialTheme.typography.bodyMedium, color = colors.onSurface)
            } else {
                name?.let {
                    Text(text = it, modifier = Modifier.clearAndSetSemantics { contentDescription = verb ?: it },
                        onTextLayout = { layout -> if (row is ThreadCommandRow && obj == name) onClip(layout.hasVisualOverflow) },
                        style = MaterialTheme.typography.bodyMedium, color = colors.onSurface, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (!actions.usesACPToolTitles && !obj.isNullOrEmpty() && obj != name) {
                    Text(
                        text = obj,
                        onTextLayout = { if (row is ThreadCommandRow) onClip(it.hasVisualOverflow) },
                        style = if (row is ThreadCommandRow) MaterialTheme.typography.bodyMedium.monospaced else MaterialTheme.typography.bodyMedium,
                        color = colors.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
            }
        }
        Tail()
        if (row.opens) Chevron(open)
    }
}

@Composable
private fun StepClock(start: Long) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var now by remember(start) { mutableStateOf(System.currentTimeMillis()) }
    LaunchedEffect(lifecycle, start) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                now = System.currentTimeMillis()
                val elapsed = now - start
                delay(if (elapsed < 10_000) 10_000 - elapsed else 1000 - elapsed % 1000)
            }
        }
    }
    ThreadFormat.stepDuration(start, now)?.let {
        Text(it, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
    }
}

@Composable
private fun FileName(name: String, file: ThreadFile?, launch: (() -> Unit)?, style: TextStyle, modifier: Modifier = Modifier) {
    val color = MaterialTheme.colorScheme.onSurfaceVariant
    val linked = file != null && launch != null
    val target = if (file != null && launch != null) {
        val label = stringResource(R.string.thread_open_in_files) + " " + file.path
        Modifier.widthIn(min = STEP_HEIGHT).heightIn(min = STEP_HEIGHT)
            .testTag(ChatTestTags.openInFiles(file.path))
            .clickable(role = Role.Button, onClick = launch)
            .semantics { contentDescription = label }
    } else Modifier
    Box(modifier.then(target), contentAlignment = Alignment.CenterStart) {
        Text(name, style = style, color = color, maxLines = 1, overflow = TextOverflow.MiddleEllipsis,
            modifier = if (!linked) Modifier else Modifier.clearAndSetSemantics {}.drawBehind {
                drawLine(color.copy(alpha = 0.4f), Offset(0f, size.height), Offset(size.width, size.height), 1.dp.toPx())
            })
    }
}

@Composable
private fun ChangeCounts(additions: Int?, deletions: Int?) {
    val colors = MaterialTheme.colorScheme
    additions?.let { Text(text = stringResource(R.string.git_additions, it), style = MaterialTheme.typography.labelMedium, color = KcColors.StatusOnline, maxLines = 1) }
    deletions?.let { Text(text = stringResource(R.string.git_deletions, it), style = MaterialTheme.typography.labelMedium, color = colors.error, maxLines = 1) }
}

@Composable
internal fun StepIcon(icon: ThreadIcon, state: ThreadStepState) {
    val colors = MaterialTheme.colorScheme
    val tint = when (state) {
        ThreadStepState.Running -> colors.primary
        // Deepen the status green against the light card.
        ThreadStepState.Succeeded -> if (LocalDarkTheme.current) {
            KcColors.StatusOnline
        } else {
            lerp(KcColors.StatusOnline, Color.Black, 0.25f)
        }
        ThreadStepState.Failed -> colors.error
    }
    val opacity = if (state == ThreadStepState.Running && android.animation.ValueAnimator.areAnimatorsEnabled()) {
        rememberInfiniteTransition(label = "running").animateFloat(
            initialValue = 0.55f, targetValue = 1f,
            animationSpec = infiniteRepeatable(tween(900), RepeatMode.Reverse), label = "pulse",
        ).value
    } else 1f
    Icon(icon.vector, null, Modifier.size(STEP_ICON).alpha(opacity), tint = tint)
}

/** ExpandMore, turned when open. */
@Composable
private fun Chevron(open: Boolean) {
    val angle by animateFloatAsState(if (open) 180f else 0f, label = "chevron")
    Icon(Icons.Outlined.ExpandMore, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp).rotate(angle))
}

/** A grey card under a line: the group's list, an edit's diff, a command's output. */
@Composable
private fun DetailSurface(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    Surface(
        color = MaterialTheme.colorScheme.surfaceContainer,
        shape = RoundedCornerShape(12.dp),
        modifier = modifier.fillMaxWidth().padding(bottom = 8.dp),
        content = content,
    )
}

@Composable
private fun StepDetail(step: ChatThreadStep, row: ThreadStepRow, actions: ThreadActions, showPrompt: Boolean) {
    val dark = LocalDarkTheme.current
    val detail = remember(dark) { ThreadDetailColors(dark) }
    val colors = MaterialTheme.colorScheme.copy(
        surfaceContainer = detail.background,
        surfaceContainerHighest = detail.background,
        onSurfaceVariant = detail.secondary,
        outline = detail.secondary,
    )
    CompositionLocalProvider(LocalThreadDetail provides detail) {
        MaterialTheme(colorScheme = colors) {
            val legacy = row is ThreadToolRow && row.look.verb == null && step is ChatThreadStep.Tool
            Column(if (legacy) Modifier else Modifier.testTag(ChatTestTags.toolDetail(row.id))) {
                when (row) {
                    is ThreadGroupRow -> GroupDetail(row, actions)
                    is ThreadEditRow -> row.diff?.let { EditDetail(row, it, actions) }
                    is ThreadCommandRow -> Unit
                    is ThreadToolRow -> if (legacy) ToolDetail((step as ChatThreadStep.Tool).call)
                }
                if (row.output != null || showPrompt) OutputDetail(row, showPrompt)
                when (step) {
                    is ChatThreadStep.Group -> WholeCalls(step.calls, actions.loadWholeItem)
                    is ChatThreadStep.Tool -> if (row is ThreadCommandRow) WholeCalls(listOf(step.call), actions.loadWholeItem)
                    is ChatThreadStep.Permission -> Unit
                }
            }
        }
    }
}

@Composable
private fun GroupDetail(row: ThreadGroupRow, actions: ThreadActions) {
    DetailSurface {
        Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            row.entries.forEach { entry ->
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(
                        (if (entry.search) ThreadIcon.Search else ThreadIcon.Description).vector,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.size(14.dp),
                    )
                    FileName(entry.text, entry.file, entry.file?.let(actions.openFile),
                        MaterialTheme.typography.bodySmall.monospaced, Modifier.weight(1f, fill = false))
                    entry.detail?.let {
                        Text(text = it.text(), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
                    }
                }
            }
        }
    }
}

/** An edit's diff: its linked path and cut notice over the rows of Git's diff. */
@Composable
private fun EditDetail(row: ThreadEditRow, diff: Diff, actions: ThreadActions) {
    DetailSurface {
        Column {
            DiffHeader(row.path ?: diff.filePath, row.truncatedNotice, row.file, actions)
            DiffRows(diff.hunks, Modifier.padding(bottom = 8.dp))
        }
    }
}

@Composable
private fun DiffHeader(path: String, truncated: ThreadText?, file: ThreadFile?, actions: ThreadActions) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().padding(start = 12.dp, end = 4.dp, top = 4.dp),
    ) {
        Column(modifier = Modifier.weight(1f).padding(vertical = 6.dp)) {
            FileName(path, file, file?.let(actions.openFile), MaterialTheme.typography.labelMedium.monospaced)
            truncated?.let { Text(text = it.text(), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
    }
}

/** Tool output, with the prompt above a command. */
@Composable
private fun OutputDetail(row: ThreadStepRow, showPrompt: Boolean) {
    val colors = MaterialTheme.colorScheme
    DetailSurface {
        Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (showPrompt && row is ThreadCommandRow) {
                Text(row.prompt, style = MaterialTheme.typography.labelMedium.monospaced, color = colors.onSurfaceVariant)
            }
            row.lastLines?.let { Text(text = it.text(), style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant) }
            row.output?.let { output ->
                SelectionContainer {
                    Text(
                        text = output,
                        style = MaterialTheme.typography.bodySmall.monospaced,
                        softWrap = false,
                        modifier = Modifier.horizontalScroll(rememberScrollState()),
                    )
                }
            }
        }
    }
}

// --- The end of a turn -------------------------------------------------------------------------------

/**
 * The turn's line: «9:33–9:37 · 4 min · 9 pasos» once finished; while the user's turn works, «Trabajando · 1 min 4 s»
 * with the spinner, ticking each second.
 */
@Composable
private fun TurnLine(meta: ChatThreadBlock.Meta) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    if (meta.working) {
        LaunchedEffect(meta.id) {
            while (true) {
                now = System.currentTimeMillis()
                delay(1000)
            }
        }
    }
    val line = ThreadTurnLine.of(meta, now)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier = Modifier.padding(vertical = 4.dp).testTag(ChatTestTags.turnLine(meta.id)),
    ) {
        if (line.working) CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
        Text(text = line.text.text(), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

// --- The permission ----------------------------------------------------------------------------------

/**
 * A pending permission as a card where its call is: an orange border and fill (the colour of what waits on the user),
 * GppMaybe, its title by the call's kind with the command, the diff, or the tool and message, and one full-width
 * button per option with the agent's names. A card the session no longer waits on draws its call's step, if any.
 */
@Composable
private fun PermissionBlock(block: ChatThreadBlock.Permission, actions: ThreadActions) {
    val card = actions.permission
    if (card == null) {
        block.call?.let { StepsBlock(listOf(ChatThreadStep.Tool(it, null, opensByDefault = false)), actions) }
        return
    }
    val prompt = ThreadPermissionPrompt.of(block)
    val orange = KcColors.StatusPending
    Surface(
        color = orange.copy(alpha = 0.08f),
        border = BorderStroke(1.dp, orange.copy(alpha = 0.45f)),
        shape = RoundedCornerShape(16.dp),
        modifier = Modifier.fillMaxWidth().testTag(ChatTestTags.PERMISSION_CARD),
    ) {
        Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Filled.GppMaybe, contentDescription = null, tint = orange, modifier = Modifier.size(20.dp))
                Text(text = prompt.title.text(), style = MaterialTheme.typography.titleSmall)
            }
            prompt.command?.let { command ->
                Surface(color = MaterialTheme.colorScheme.surfaceContainer, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth()) {
                    SelectionContainer {
                        Text(text = ThreadFormat.prompt(command), style = MaterialTheme.typography.bodySmall.monospaced, modifier = Modifier.padding(12.dp))
                    }
                }
                WholeCalls(listOfNotNull(block.call), actions.loadWholeItem)
            }
            prompt.diff?.let { diff ->
                Surface(color = MaterialTheme.colorScheme.surfaceContainer, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth()) {
                    Column {
                        DiffHeader(diff.filePath, prompt.truncatedNotice, null, actions)
                        DiffRows(diff.hunks, Modifier.padding(bottom = 8.dp))
                    }
                }
            }
            prompt.tool?.let { tool ->
                Text(text = tool, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            prompt.message?.let { message ->
                Text(text = engineTextRenderer().render(message), style = MaterialTheme.typography.bodyMedium)
            }
            PermissionButtons(card, actions)
        }
    }
}

/**
 * One stacked full-width button per option: the first filled, the others outlined, a rejection as a red text button.
 * The first allow keeps the tag the voice and the chat's tests tap.
 */
@Composable
private fun PermissionButtons(card: PermissionCard, actions: ThreadActions) {
    val buttons = card.buttons
    val firstAllow = buttons.firstOrNull { !it.reject }?.id
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        buttons.forEach { button ->
            val modifier = Modifier
                .fillMaxWidth()
                .testTag(if (button.id == firstAllow) ChatTestTags.ALLOW else ChatTestTags.permissionOption(button.id))
            val onClick = { actions.onAnswer(button) }
            val title = button.title.text()
            when {
                button.reject && !button.primary -> TextButton(
                    onClick = onClick,
                    enabled = card.canAnswer,
                    colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error),
                    modifier = modifier,
                ) { Text(text = title) }
                button.primary -> Button(onClick = onClick, enabled = card.canAnswer, modifier = modifier) { Text(text = title) }
                else -> OutlinedButton(onClick = onClick, enabled = card.canAnswer, modifier = modifier) { Text(text = title) }
            }
        }
    }
}

// --- The plan ----------------------------------------------------------------------------------------

/**
 * The agent's plan above the chat bar, never in the thread: a tonal card with Checklist, the progress, «N de M», the
 * step in course cut at its end and ExpandLess. It unfolds upwards with every entry: done with a green CheckCircle, in
 * course with the spinner, pending with RadioButtonUnchecked, and «Prioridad alta» in orange.
 */
@Composable
internal fun PlanBar(bar: ThreadPlanBar, modifier: Modifier = Modifier) {
    var open by rememberSaveable(bar.id) { mutableStateOf(false) }
    val colors = MaterialTheme.colorScheme
    val toggle = stringResource(ThreadFormat.disclosureLabel(open))
    val angle by animateFloatAsState(if (open) 180f else 0f, label = "chevron")
    Box(modifier = modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp), contentAlignment = Alignment.TopCenter) {
        Surface(
            color = colors.surfaceContainerHigh,
            shape = RoundedCornerShape(16.dp),
            modifier = Modifier.widthIn(max = THREAD_MAX_WIDTH).fillMaxWidth().testTag(ChatTestTags.PLAN_BAR),
        ) {
            Column {
                if (open) {
                    Column(
                        modifier = Modifier
                            .heightIn(max = 240.dp)
                            .verticalScroll(rememberScrollState())
                            .padding(start = 16.dp, end = 16.dp, top = 12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        bar.entries.forEach { entry -> PlanEntry(entry) }
                    }
                }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = STEP_HEIGHT)
                        .clickable(role = Role.Button, onClickLabel = toggle) { open = !open }
                        .semantics(mergeDescendants = true) {}
                        .padding(horizontal = 16.dp),
                ) {
                    Icon(Icons.Outlined.Checklist, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
                    // «Plan» before its progress, as on the Apple apps and the desktop.
                    Text(text = bar.title.text(), style = MaterialTheme.typography.labelLarge, color = colors.onSurface, maxLines = 1)
                    LinearProgressIndicator(progress = { bar.fraction }, modifier = Modifier.width(48.dp))
                    Text(text = bar.progress.text(), style = MaterialTheme.typography.labelMedium, color = colors.onSurfaceVariant, maxLines = 1)
                    Text(
                        text = bar.current.orEmpty(),
                        style = MaterialTheme.typography.bodyMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Icon(Icons.Outlined.ExpandLess, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp).rotate(angle))
                }
            }
        }
    }
}

@Composable
private fun PlanEntry(entry: ThreadPlanBar.Entry) {
    val colors = MaterialTheme.colorScheme
    val state = entry.stateLabel.text()
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        modifier = Modifier.semantics(mergeDescendants = true) { stateDescription = state },
    ) {
        Box(modifier = Modifier.size(20.dp), contentAlignment = Alignment.Center) {
            when (entry.state) {
                ThreadPlanBar.Entry.State.Done -> Icon(Icons.Filled.CheckCircle, contentDescription = null, tint = KcColors.StatusOnline, modifier = Modifier.size(18.dp))
                ThreadPlanBar.Entry.State.InProgress -> CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                ThreadPlanBar.Entry.State.Pending -> Icon(Icons.Outlined.RadioButtonUnchecked, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(18.dp))
            }
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = entry.content,
                style = MaterialTheme.typography.bodyMedium,
                color = if (entry.state == ThreadPlanBar.Entry.State.Done) colors.onSurfaceVariant else colors.onSurface,
            )
            entry.priority?.let { Text(text = it.text(), style = MaterialTheme.typography.labelSmall, color = KcColors.StatusPending) }
        }
    }
}
