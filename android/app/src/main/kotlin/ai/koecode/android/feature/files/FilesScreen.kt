// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.EditorErrorLine
import ai.koecode.android.feature.common.EditorTopBar
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.android.feature.common.rememberLeaveEditor
import ai.koecode.koewire.GitFileStatus
import ai.koecode.testtags.FilesTestTags
import ai.koecode.ui.EmptyIcon
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.MenuBox
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.KcScaffold
import android.content.ClipData
import android.text.format.Formatter
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.max
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch

/**
 * A folder or a file of the session's folder: the folder's entries, a tap opens
 * one ([onOpen]: a folder, or a file in the viewer) and a long press copies its path or its name; or the
 * file in the viewer, with «Editar» for a text file.
 */
@Composable
fun FilesScreen(viewModel: FilesViewModel, initialLine: Int? = null, onOpen: (FileItem) -> Unit, onBack: () -> Unit) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    val context = LocalContext.current
    // «Abrir con…»: each ready copy goes to the system's chooser; the viewer says when no app opens its type.
    LaunchedEffect(viewModel) {
        viewModel.opens.collect { copy -> if (!ViewerFileProvider.open(context, copy)) viewModel.noAppOpens() }
    }
    var formatted by rememberSaveable(page.path) { mutableStateOf(false) }
    val focus = LocalFocusManager.current
    val toggle = {
        focus.clearFocus()
        formatted = !formatted
    }
    val editor = page.editor
    if (editor != null) {
        FileEditorScreen(page.title, editor, viewModel, formatted, toggle)
        return
    }
    KcScaffold(
        topBar = {
            BackTopBar(
                title = page.title,
                onBack = onBack,
                actions = {
                    if (page.title.isMarkdownFile() && (page.content.loaded as? FilesContent.File)?.file is ReadFile.Text) {
                        MarkdownButton(formatted, toggle)
                    }
                    if (page.canEdit) {
                        TextButton(onClick = {
                            formatted = false
                            viewModel.edit()
                        }, modifier = Modifier.testTag(FilesTestTags.EDIT)) {
                            Text(text = stringResource(R.string.edit))
                        }
                    }
                    IconButton(onClick = viewModel::rescan) {
                        Icon(Icons.Filled.Refresh, contentDescription = stringResource(R.string.files_rescan))
                    }
                },
            )
        },
    ) { padding ->
        val modifier = Modifier.padding(padding)
        when (val content = page.content) {
            Loadable.Loading -> LoadingState(stringResource(R.string.loading), modifier)
            Loadable.Failed -> FailedState(
                message = stringResource(R.string.files_unavailable),
                onRetry = viewModel::rescan,
                modifier = modifier,
                retryLabel = stringResource(R.string.files_rescan),
            )
            is Loadable.Loaded -> when (val shown = content.value) {
                is FilesContent.Folder -> if (shown.items.isEmpty()) {
                    EmptyState(
                        message = stringResource(R.string.files_empty_folder),
                        image = { EmptyIcon(painterResource(R.drawable.ic_folder)) },
                        modifier = modifier,
                    )
                } else {
                    FolderList(shown.items, onOpen, modifier)
                }
                is FilesContent.File -> {
                    val preview = page.preview
                    val image = shown.file as? ReadFile.Image
                    when {
                        shown.file is ReadFile.Text && page.title.isMarkdownFile() -> {
                            val source = if (formatted) remember(shown) { shown.text ?: shown.file.lines.joinToString("\n") } else null
                            MarkdownLayers(viewModel.ref, source, modifier) { FileViewer(shown.file, it, initialLine) }
                        }
                        preview == null -> FileViewer(shown.file, modifier, initialLine)
                        // An image `files.read` gave whole is shown from its bytes; its copy is only for «Abrir con…».
                        image != null && (preview.state is CopyState.NotDownloaded || preview.state is CopyState.Ready) ->
                            ImageViewer(ImageSource.Bytes(image.data), image.bytes, viewModel::openWith, modifier, preview.noApp)
                        else -> FileCopyViewer(
                            name = page.title,
                            file = shown.file,
                            preview = preview,
                            onCancel = viewModel::cancelDownload,
                            onRetry = viewModel::retry,
                            onOpenWith = viewModel::openWith,
                            modifier = modifier,
                        )
                    }
                }
            }
        }
    }
}

/**
 * A text file in the editor (the iPhone's): plain and monospaced, with ✕ and «Guardar». ✕ and back ask
 * «Descartar cambios / Seguir editando» when something changed; a failed save says why above the text and
 * keeps it; a file that changed on the engine asks «Sobrescribir» first.
 */
@Composable
private fun FileEditorScreen(title: String, editor: FileEditor, viewModel: FilesViewModel, formatted: Boolean, toggle: () -> Unit) {
    val leave = rememberLeaveEditor(hasChanges = editor.hasChanges, leave = viewModel::stopEditing)
    // Without changes, back leaves the editor (not the file).
    BackHandler(enabled = !editor.hasChanges, onBack = viewModel::stopEditing)
    KcScaffold(
        topBar = {
            EditorTopBar(title, editor.canSave, onCancel = leave, onSave = viewModel::save, cancelTag = FilesTestTags.CANCEL, saveTag = FilesTestTags.SAVE) {
                if (title.isMarkdownFile()) MarkdownButton(formatted, toggle)
            }
        },
    ) { padding ->
        Column(modifier = Modifier.padding(padding).fillMaxSize()) {
            editor.error?.let { error ->
                EditorErrorLine(
                    error = error,
                    refused = stringResource(R.string.files_error_outside),
                    gone = stringResource(R.string.files_error_gone),
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp).testTag(FilesTestTags.ERROR),
                )
            }
            MarkdownLayers(viewModel.ref, editor.draft.text.takeIf { formatted }, Modifier.fillMaxSize()) { layer ->
                BasicTextField(
                    value = editor.draft.text,
                    onValueChange = viewModel::type,
                    readOnly = editor.saving,
                    enabled = !formatted,
                    textStyle = MaterialTheme.typography.bodySmall.monospaced.copy(color = MaterialTheme.colorScheme.onSurface),
                    cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
                    modifier = layer
                        .verticalScroll(rememberScrollState())
                        .padding(horizontal = 12.dp, vertical = 8.dp)
                        .testTag(FilesTestTags.EDITOR),
                )
            }
        }
    }
    if (editor.confirmOverwrite) {
        AlertDialog(
            onDismissRequest = viewModel::keepEditing,
            title = { Text(text = stringResource(R.string.files_overwrite_title)) },
            text = { Text(text = stringResource(R.string.files_overwrite_message)) },
            confirmButton = {
                TextButton(onClick = viewModel::overwrite, modifier = Modifier.testTag(FilesTestTags.OVERWRITE)) {
                    Text(text = stringResource(R.string.files_overwrite), color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = {
                TextButton(onClick = viewModel::keepEditing, modifier = Modifier.testTag(FilesTestTags.OVERWRITE_KEEP_EDITING)) {
                    Text(text = stringResource(R.string.project_context_keep_editing))
                }
            },
        )
    }
}

@Composable
private fun FileViewer(file: ReadFile, modifier: Modifier, initialLine: Int?) {
    when (file) {
        is ReadFile.Text -> TextViewer(file, modifier, initialLine)
        is ReadFile.Image -> ImageViewer(ImageSource.Bytes(file.data), file.bytes, onOpenWith = null, modifier = modifier)
        is ReadFile.Binary -> Placeholder(rememberVectorPainter(Icons.Filled.Info), stringResource(R.string.files_binary_file, fileSize(file.bytes)), modifier)
        is ReadFile.TooLarge -> Placeholder(rememberVectorPainter(Icons.Filled.Warning), stringResource(R.string.files_too_large, fileSize(file.bytes ?: 0)), modifier)
        ReadFile.Unreadable -> Placeholder(rememberVectorPainter(Icons.Filled.Warning), stringResource(R.string.files_unreadable), modifier)
    }
}

@Composable
private fun FolderList(items: List<FileItem>, onOpen: (FileItem) -> Unit, modifier: Modifier) {
    LazyColumn(modifier = modifier.fillMaxSize().testTag(FilesTestTags.LIST)) {
        items(items, key = { it.path }) { item -> EntryRow(item, onOpen = { onOpen(item) }) }
    }
}

/** An entry: its icon and its name in its git colour (struck through when deleted); a long press offers to copy. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun EntryRow(item: FileItem, onOpen: () -> Unit) {
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    fun copy(text: String) {
        scope.launch { clipboard.setClipEntry(ClipEntry(ClipData.newPlainText(item.name, text))) }
    }
    MenuBox(anchor = { open ->
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .combinedClickable(onClick = onOpen, onLongClick = open)
                .padding(horizontal = 16.dp, vertical = 12.dp)
                .testTag(FilesTestTags.row(item.name)),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(
                painter = painterResource(if (item.isDir) R.drawable.ic_folder else R.drawable.ic_file),
                contentDescription = null,
                tint = if (item.isDir) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.size(20.dp),
            )
            val color = statusColor(item.status)
            Text(
                text = item.name,
                style = MaterialTheme.typography.bodyMedium,
                color = color ?: Color.Unspecified,
                textDecoration = if (item.status == GitFileStatus.Deleted) TextDecoration.LineThrough else null,
                maxLines = 1,
                overflow = TextOverflow.MiddleEllipsis,
            )
        }
    }) {
        item(stringResource(R.string.files_copy_full_path), Modifier.testTag(FilesTestTags.COPY_PATH)) { copy(item.path) }
        item(stringResource(R.string.files_copy_name)) { copy(item.name) }
    }
}

/**
 * The iPad's colours of a file's git state: untracked and added green, modified orange, deleted and
 * conflicted red, renamed blue; none for the rest.
 */
fun statusColor(status: GitFileStatus?): Color? = when (status) {
    GitFileStatus.Untracked, GitFileStatus.Added -> KcColors.StatusOnline
    GitFileStatus.Modified -> KcColors.StatusPending
    GitFileStatus.Deleted, GitFileStatus.Conflicted -> KcColors.StatusError
    GitFileStatus.Renamed -> KcColors.Blue
    else -> null
}

/**
 * A text file: monospaced and selectable, by lines in a lazy list (a file of megabytes stays fluid), with
 * its line numbers, no wrapping and a sideways scroll as wide as its longest line.
 */
@Composable
internal fun TextViewer(text: ReadFile.Text, modifier: Modifier, initialLine: Int?) {
    val first = initialLine?.takeIf { it in 1..text.lines.size } ?: 1
    val list = rememberLazyListState(initialFirstVisibleItemIndex = first - 1)
    val style = MaterialTheme.typography.bodySmall.monospaced
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    val digits = text.lines.size.toString().length
    val (charWidth, gutterWidth) = remember(style, digits) {
        val char = measurer.measure("0", style).size.width
        with(density) { char.toDp() to (char * (digits + 2)).toDp() }
    }
    val sideways = rememberScrollState()
    BoxWithConstraints(modifier = modifier.fillMaxSize().testTag(FilesTestTags.TEXT)) {
        val width = max(maxWidth, gutterWidth + charWidth * (text.longest + 2))
        Box(modifier = Modifier.fillMaxSize().horizontalScroll(sideways)) {
            SelectionContainer {
                LazyColumn(state = list, modifier = Modifier.width(width).fillMaxHeight().padding(vertical = 8.dp)) {
                    itemsIndexed(text.lines) { index, line ->
                        Row {
                            DisableSelection {
                                Text(
                                    text = (index + 1).toString().padStart(digits),
                                    style = style,
                                    color = MaterialTheme.colorScheme.outline,
                                    modifier = Modifier.width(gutterWidth).padding(start = 4.dp),
                                )
                            }
                            Text(text = line, style = style, softWrap = false, maxLines = 1, overflow = TextOverflow.Clip)
                        }
                    }
                }
            }
        }
    }
}

/** What the viewer says instead of a file it does not show. */
@Composable
private fun Placeholder(icon: Painter, message: String, modifier: Modifier) {
    EmptyState(message = message, image = { EmptyIcon(icon) }, modifier = modifier.testTag(FilesTestTags.PLACEHOLDER))
}

/** [bytes] as the system writes a file's size («1,2 MB»). */
@Composable
private fun fileSize(bytes: Long): String = Formatter.formatShortFileSize(LocalContext.current, bytes)
