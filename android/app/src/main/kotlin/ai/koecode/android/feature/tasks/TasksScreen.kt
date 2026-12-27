// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.tasks

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskPriority
import ai.koecode.state.tasks.AreaFilter
import ai.koecode.state.tasks.hasSomeNotes
import ai.koecode.testtags.TasksTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.MenuButton
import ai.koecode.ui.MenuScope
import ai.koecode.ui.rememberMenuState
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Surface
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxDefaults
import androidx.compose.material3.SwipeToDismissBoxState
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch

/** The board's [column]. */
fun TasksTestTags.column(column: TaskColumn) = this.column(column.name)

/** «Mover a» [column]. */
fun TasksTestTags.moveTo(column: TaskColumn) = moveTo(column.name)

/**
 * The project's tasks from a session (the iPhone's board): the area chips; on a phone one column at a time with
 * the counts in its tabs (a swipe moves a card to the next column, or deletes it the other way), on a wide screen
 * the three columns side by side; a long press drags a card to another column or tab, or above a pending card;
 * ⋮ opens its menu; «Nueva tarea...» at the bottom, and a task's detail.
 */
@Composable
fun TasksScreen(viewModel: TasksViewModel, onBack: () -> Unit) {
    val board by viewModel.board.collectAsStateWithLifecycle()
    val detail by viewModel.detail.collectAsStateWithLifecycle()
    val opened by viewModel.opened.collectAsStateWithLifecycle()
    val loadingMore by viewModel.loadingMore.collectAsStateWithLifecycle()
    val snackbar = rememberProblemSnackbar(viewModel)
    var newAreaFor by remember { mutableStateOf<Task?>(null) }


    KcScaffold(
        topBar = { BackTopBar(title = stringResource(R.string.tasks), onBack = onBack) },
        bottomBar = { if (board.scope != null) NewTaskField(enabled = board.canEdit, onAdd = viewModel::create) },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        when {
            board.scope == null -> EmptyState(
                message = stringResource(R.string.tasks_no_project),
                modifier = Modifier.padding(padding),
            )
            board.list == Loadable.Loading -> LoadingState(stringResource(R.string.tasks_loading), Modifier.padding(padding))
            board.list == Loadable.Failed -> FailedState(
                message = stringResource(R.string.tasks_load_failed),
                onRetry = viewModel::retry,
                modifier = Modifier.padding(padding),
            )
            else -> BoxWithConstraints(modifier = Modifier.fillMaxSize().padding(padding).testTag(TasksTestTags.BOARD)) {
                val actions = CardActions(
                    onOpen = viewModel::open,
                    onMove = viewModel::move,
                    onPriority = viewModel::setPriority,
                    onArea = viewModel::setArea,
                    onNewArea = { newAreaFor = it },
                    onDelete = viewModel::delete,
                    onDrop = viewModel::drop,
                    onMore = viewModel::showMore.takeUnless { loadingMore },
                )
                val wide = maxWidth >= WIDE_BOARD_MIN_WIDTH
                Column(modifier = Modifier.fillMaxSize()) {
                    AreaChips(board, viewModel::select)
                    if (wide) {
                        ColumnsBoard(board, actions)
                    } else {
                        ColumnTabs(board, onSelect = viewModel::select, onDrop = viewModel::drop)
                        OneColumn(board, actions)
                    }
                }
            }
        }
    }

    detail?.let { task ->
        TaskDetailSheet(
            task = task,
            board = board,
            texts = opened,
            onRetry = viewModel::loadOpened,
            onDismiss = { before, texts ->
                viewModel.save(task, before, texts)
                viewModel.closeDetail()
            },
            onStatus = { viewModel.move(task, TaskColumn.of(it)) },
            onPriority = { viewModel.setPriority(task, it) },
            onArea = { viewModel.setArea(task, it) },
            onNewArea = { newAreaFor = task },
            onDelete = { viewModel.delete(task) },
        )
    }

    newAreaFor?.let { task ->
        NewAreaDialog(
            existing = board.areas,
            onCreate = { name ->
                viewModel.setArea(task, name)
                newAreaFor = null
            },
            onDismiss = { newAreaFor = null },
        )
    }
}

@Composable
private fun AreaChips(board: TaskBoard, onSelect: (AreaFilter) -> Unit) {
    val filters = listOf(AreaFilter.All, AreaFilter.General) + board.areas.map(AreaFilter::Area)
    LazyRow(
        contentPadding = PaddingValues(horizontal = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        items(filters, key = { filterKey(it) }) { filter ->
            FilterChip(
                selected = filter.same(board.filter),
                onClick = { onSelect(filter) },
                label = { Text(text = filterLabel(filter)) },
                modifier = Modifier.testTag(TasksTestTags.area(filterKey(filter))),
            )
        }
    }
}

private fun filterKey(filter: AreaFilter): String = when (filter) {
    AreaFilter.All -> "all"
    AreaFilter.General -> "general"
    is AreaFilter.Area -> filter.name.lowercase()
}

@Composable
private fun filterLabel(filter: AreaFilter): String = when (filter) {
    AreaFilter.All -> stringResource(R.string.task_board_filter_all)
    AreaFilter.General -> stringResource(R.string.task_board_filter_general)
    is AreaFilter.Area -> filter.name
}

/**
 * The phone's tabs, one per column with its count. As on the iPhone, a card dropped on a tab moves to that column:
 * the board shows one column at a time, so the tabs are where the others are.
 */
@Composable
private fun ColumnTabs(board: TaskBoard, onSelect: (TaskColumn) -> Unit, onDrop: (String, TaskColumn) -> Unit) {
    PrimaryTabRow(selectedTabIndex = board.column.ordinal) {
        TaskColumn.entries.forEach { column ->
            val color = columnColor(column)
            val target = rememberTaskDropTarget { onDrop(it, column) }
            Tab(
                selected = column == board.column,
                onClick = { onSelect(column) },
                selectedContentColor = color,
                unselectedContentColor = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier
                    .testTag(TasksTestTags.column(column))
                    .taskDropTarget(target, board.canEdit)
                    .dropHighlight(target.targeted, TAB_SHAPE),
                text = {
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        Text(text = board.counts[column]?.toString() ?: "0", style = MaterialTheme.typography.labelLarge)
                        Text(text = stringResource(columnTitle(column)), style = MaterialTheme.typography.labelSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                },
            )
        }
    }
}

/** What a card does: open its detail, its menu's actions, and a card dropped on it. */
private class CardActions(
    val onOpen: (Task) -> Unit,
    val onMove: (Task, TaskColumn) -> Unit,
    val onPriority: (Task, TaskPriority) -> Unit,
    val onArea: (Task, String?) -> Unit,
    val onNewArea: (Task) -> Unit,
    val onDelete: (Task) -> Unit,
    /** A card (its task id) dropped on a column or, with the last argument, above a pending card. */
    val onDrop: (String, TaskColumn, String?) -> Unit,
    /** «Ver más», in «Finalizado»; null while they load. */
    val onMore: (() -> Unit)?,
)

/** The end of «Finalizado» while the engine has more finished tasks than the board: «Ver más» brings them. */
private fun LazyListScope.moreFinished(column: TaskColumn, board: TaskBoard, actions: CardActions) {
    if (column != TaskColumn.Done || board.moreFinished == 0) return
    item(key = "more") {
        Box(modifier = Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
            if (actions.onMore == null) {
                CircularProgressIndicator(modifier = Modifier.size(24.dp))
            } else {
                TextButton(onClick = actions.onMore, enabled = board.canEdit, modifier = Modifier.testTag(TasksTestTags.SHOW_MORE)) {
                    Text(text = stringResource(R.string.task_board_show_more))
                }
            }
        }
    }
}

/** The phone's board: the column on screen, with the swipes on its cards. */
@Composable
private fun OneColumn(board: TaskBoard, actions: CardActions) {
    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        items(board.tasks, key = { it.id }) { task ->
            PendingDropTarget(task, board, actions) {
                TaskRow(task, board, actions)
            }
        }
        moreFinished(board.column, board, actions)
    }
}

/**
 * A wide screen's board (the iPad's): the three columns side by side, each with its header, its count and its
 * cards. A card dropped on a column moves there. Each column is at least
 * [MIN_COLUMN_WIDTH] wide; below three of those the board scrolls sideways.
 */
@Composable
private fun ColumnsBoard(board: TaskBoard, actions: CardActions) {
    BoxWithConstraints(modifier = Modifier.fillMaxSize().padding(10.dp)) {
        val count = TaskColumn.entries.size
        val available = maxWidth - COLUMN_SPACING * (count - 1)
        val width = maxOf(MIN_COLUMN_WIDTH, available / count)
        Row(
            modifier = Modifier.fillMaxSize().horizontalScroll(rememberScrollState(), enabled = width * count > available),
            horizontalArrangement = Arrangement.spacedBy(COLUMN_SPACING),
        ) {
            TaskColumn.entries.forEach { column ->
                BoardColumn(column, board, actions, Modifier.width(width).fillMaxHeight())
            }
        }
    }
}

@Composable
private fun BoardColumn(column: TaskColumn, board: TaskBoard, actions: CardActions, modifier: Modifier) {
    val tasks = board.columns.getValue(column)
    val target = rememberTaskDropTarget { actions.onDrop(it, column, null) }
    val shape = RoundedCornerShape(10.dp)
    Column(
        modifier = modifier
            .testTag(TasksTestTags.column(column))
            .background(MaterialTheme.colorScheme.onSurface.copy(alpha = if (target.targeted) 0.08f else 0.04f), shape)
            .taskDropTarget(target, board.canEdit)
            .dropHighlight(target.targeted, shape),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().height(HEADER_HEIGHT).padding(start = 12.dp, end = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(columnIcon(column), contentDescription = null, tint = columnColor(column), modifier = Modifier.size(14.dp))
            Row(modifier = Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = stringResource(columnTitle(column)),
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Text(text = board.counts.getValue(column).toString(), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items(tasks, key = { it.id }) { task ->
                PendingDropTarget(task, board, actions) {
                    TaskCard(task, board, actions)
                }
            }
            moreFinished(column, board, actions)
        }
    }
}

/**
 * A pending card takes a card dropped on it, which goes right above it (the line on top shows where): the manual
 * order exists only in that column. Other cards are only themselves.
 */
@Composable
private fun PendingDropTarget(task: Task, board: TaskBoard, actions: CardActions, card: @Composable () -> Unit) {
    if (TaskColumn.of(task.status) != TaskColumn.Pending) {
        card()
        return
    }
    val target = rememberTaskDropTarget { actions.onDrop(it, TaskColumn.Pending, task.id) }
    Box(modifier = Modifier.taskDropTarget(target, board.canEdit)) {
        card()
        if (target.targeted) {
            Box(
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .offset(y = (-6).dp)
                    .fillMaxWidth()
                    .height(3.dp)
                    .background(MaterialTheme.colorScheme.primary, CircleShape),
            )
        }
    }
}

/** The outline of a place while a card is held over it. */
@Composable
private fun Modifier.dropHighlight(targeted: Boolean, shape: Shape): Modifier =
    border(1.5.dp, MaterialTheme.colorScheme.primary.copy(alpha = if (targeted) 0.6f else 0f), shape)

/** From this width the board shows its three columns side by side (Material's «medium» width). */
private val WIDE_BOARD_MIN_WIDTH = 600.dp
private val MIN_COLUMN_WIDTH = 180.dp
private val COLUMN_SPACING = 10.dp
private val HEADER_HEIGHT = 48.dp
private val TAB_SHAPE = RoundedCornerShape(7.dp)

/**
 * A card's swipe state, settled whenever the card is composed. Not saved, as
 * `rememberSwipeToDismissBoxState` is: the engine's event takes the card out of its column before its
 * swipe settles, and the list gave the swiped state back with the card in its next column, where it moved
 * the task again, or crashed the app on the last column, which has no anchor for that swipe (seen against the
 * real engine).
 */
@Composable
internal fun rememberTaskSwipeState(): SwipeToDismissBoxState {
    val threshold = SwipeToDismissBoxDefaults.positionalThreshold
    return remember { SwipeToDismissBoxState(SwipeToDismissBoxValue.Settled, threshold) }
}

/** A phone's card, with its swipes: towards the end, to the next column; towards the start, deleted. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TaskRow(task: Task, board: TaskBoard, actions: CardActions) {
    val next = TaskColumn.of(task.status).next
    val state = rememberTaskSwipeState()
    val scope = rememberCoroutineScope()
    SwipeToDismissBox(
        state = state,
        enableDismissFromStartToEnd = board.canEdit && next != null,
        enableDismissFromEndToStart = board.canEdit,
        onDismiss = { value ->
            when (value) {
                SwipeToDismissBoxValue.StartToEnd -> next?.let { actions.onMove(task, it) }
                SwipeToDismissBoxValue.EndToStart -> actions.onDelete(task)
                SwipeToDismissBoxValue.Settled -> Unit
            }
            // The card stays until the engine's event moves or removes it.
            scope.launch { state.reset() }
        },
        backgroundContent = { SwipeBackground(state.dismissDirection, next) },
    ) {
        TaskCard(task, board, actions)
    }
}

@Composable
private fun SwipeBackground(direction: SwipeToDismissBoxValue, next: TaskColumn?) {
    val (color, label, alignment) = when (direction) {
        SwipeToDismissBoxValue.StartToEnd -> Triple(next?.let { columnColor(it) } ?: Color.Transparent, next?.let { stringResource(columnTitle(it)) }.orEmpty(), Alignment.CenterStart)
        SwipeToDismissBoxValue.EndToStart -> Triple(MaterialTheme.colorScheme.error, stringResource(R.string.tasks_delete_task), Alignment.CenterEnd)
        SwipeToDismissBoxValue.Settled -> Triple(Color.Transparent, "", Alignment.Center)
    }
    Box(
        modifier = Modifier.fillMaxSize().background(color.copy(alpha = 0.85f), RoundedCornerShape(12.dp)).padding(horizontal = 20.dp),
        contentAlignment = alignment,
    ) {
        Text(text = label, color = Color.White, style = MaterialTheme.typography.labelLarge)
    }
}

/** A card: tap opens its detail, a long press picks it up to drag it, ⋮ opens its menu. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun TaskCard(task: Task, board: TaskBoard, actions: CardActions) {
    val menu = rememberMenuState()
    val drag = rememberTaskDragSource()
    val column = TaskColumn.of(task.status)
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .testTag(TasksTestTags.card(task.id))
            .taskDragSource(drag, task)
            .combinedClickable(onClick = { actions.onOpen(task) }, onLongClick = if (board.canEdit) drag::start else null),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surfaceContainer),
    ) {
        Row(modifier = Modifier.height(IntrinsicSize.Min)) {
            if (column == TaskColumn.InProgress) {
                Box(modifier = Modifier.width(3.dp).fillMaxHeight().background(KcColors.Purple))
            }
            Column(modifier = Modifier.weight(1f).padding(start = 12.dp, top = 10.dp, bottom = 10.dp)) {
                Row(verticalAlignment = Alignment.Top) {
                    priorityColor(task.priority)?.let { color ->
                        Text(
                            text = stringResource(priorityLabel(task.priority)),
                            color = color,
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = FontWeight.Bold,
                            modifier = Modifier.padding(end = 6.dp),
                        )
                    }
                    Text(
                        text = task.title,
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurface,
                    )
                }
                val resolution = task.resolution ?: task.resolutionExcerpt
                if (column == TaskColumn.Done && !resolution.isNullOrBlank()) {
                    Text(
                        text = resolution.unescapedNewlines(),
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 3,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .padding(top = 6.dp)
                            .fillMaxWidth()
                            .background(KcColors.StatusOnline.copy(alpha = 0.12f), RoundedCornerShape(8.dp))
                            .padding(8.dp),
                    )
                }
                val area = task.area?.takeUnless { board.filter is AreaFilter.Area && it.equals((board.filter as AreaFilter.Area).name, ignoreCase = true) }
                val hasNotes = task.hasSomeNotes
                if (area != null || hasNotes) {
                    Row(modifier = Modifier.padding(top = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        area?.let { AreaChip(it) }
                        if (hasNotes) {
                            val description = stringResource(R.string.task_board_has_notes)
                            Icon(
                                painter = painterResource(R.drawable.ic_notes),
                                contentDescription = description,
                                modifier = Modifier.size(16.dp),
                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
            if (board.canEdit) {
                MenuButton(rememberVectorPainter(Icons.Filled.MoreVert), stringResource(R.string.project_more), Modifier.testTag(TasksTestTags.menu(task.id)), menu) {
                    taskMenu(task, board.areas, actions)
                }
            }
        }
    }
}

@Composable
private fun AreaChip(area: String) {
    val color = areaColor(area).current
    Text(
        text = area,
        color = color,
        style = MaterialTheme.typography.labelSmall,
        fontWeight = FontWeight.Medium,
        maxLines = 1,
        modifier = Modifier.background(color.copy(alpha = 0.15f), CircleShape).padding(horizontal = 6.dp, vertical = 2.dp),
    )
}

/** The card's menu: «Mover a…», «Prioridad», «Área», «Eliminar tarea». */
@Composable
private fun MenuScope.taskMenu(task: Task, areas: List<String>, actions: CardActions) {
    section(stringResource(R.string.task_board_move_to))
    TaskColumn.entries.filter { it != TaskColumn.of(task.status) }.forEach { column ->
        item(stringResource(columnTitle(column)), Modifier.testTag(TasksTestTags.moveTo(column))) { actions.onMove(task, column) }
    }
    divider()
    section(stringResource(R.string.tasks_priority))
    PRIORITIES.forEach { priority ->
        item(stringResource(priorityLabel(priority)), checked = task.priority == priority) { actions.onPriority(task, priority) }
    }
    divider()
    section(stringResource(R.string.task_board_area))
    item(stringResource(R.string.task_board_no_area), checked = task.area == null) { actions.onArea(task, null) }
    areas.forEach { area -> item(area, checked = area.equals(task.area, ignoreCase = true)) { actions.onArea(task, area) } }
    item(stringResource(R.string.task_board_new_area)) { actions.onNewArea(task) }
    divider()
    item(stringResource(R.string.tasks_delete_task), icon = rememberVectorPainter(Icons.Filled.Delete), destructive = true) { actions.onDelete(task) }
}

/** «Nueva tarea...» and its button; Return adds and keeps the keyboard for the next one. */
@Composable
private fun NewTaskField(enabled: Boolean, onAdd: (String) -> Boolean) {
    var text by rememberSaveable { mutableStateOf("") }
    val add = { if (onAdd(text)) text = "" }
    Surface(tonalElevation = 3.dp, modifier = Modifier.imePadding()) {
        Row(
            modifier = Modifier.fillMaxWidth().navigationBarsPadding().padding(horizontal = 8.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TextField(
                value = text,
                onValueChange = { text = it },
                enabled = enabled,
                placeholder = { Text(text = stringResource(R.string.tasks_new_placeholder)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { add() }),
                colors = TextFieldDefaults.colors(
                    focusedIndicatorColor = Color.Transparent,
                    unfocusedIndicatorColor = Color.Transparent,
                    disabledIndicatorColor = Color.Transparent,
                ),
                modifier = Modifier.weight(1f).testTag(TasksTestTags.NEW_TASK),
            )
            IconButton(onClick = add, enabled = enabled && text.isNotBlank()) {
                Icon(Icons.Filled.Add, contentDescription = stringResource(R.string.tasks_add))
            }
        }
    }
}

/** «Nueva área»: a name, matched to the spelling an existing area already has. */
@Composable
private fun NewAreaDialog(existing: List<String>, onCreate: (String) -> Unit, onDismiss: () -> Unit) {
    var name by rememberSaveable { mutableStateOf("") }
    val create = {
        val trimmed = name.trim()
        if (trimmed.isNotEmpty()) onCreate(existing.firstOrNull { it.equals(trimmed, ignoreCase = true) } ?: trimmed)
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(text = stringResource(R.string.task_board_new_area_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(text = stringResource(R.string.task_board_new_area_message))
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    singleLine = true,
                    placeholder = { Text(text = stringResource(R.string.task_board_new_area_placeholder)) },
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { create() }),
                )
            }
        },
        confirmButton = { TextButton(onClick = create, enabled = name.isNotBlank()) { Text(text = stringResource(R.string.create)) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(text = stringResource(R.string.cancel)) } },
    )
}

/** The engine's escaped line breaks (`\n` written as two characters by some agents) as real ones (the iPhone does the same). */
internal fun String.unescapedNewlines(): String = replace("\\n", "\n")
