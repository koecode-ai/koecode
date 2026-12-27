// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.git

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.engineRefusalText
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.koewire.GitRepo
import ai.koecode.state.git.GitChangeKind
import ai.koecode.testtags.GitTestTags
import ai.koecode.ui.ConfirmationDialog
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.MenuBox
import ai.koecode.ui.MenuButton
import ai.koecode.ui.SectionHeader
import ai.koecode.ui.scaffoldContent
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.KcScaffold
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/** What a discard asks before going. */
private sealed interface Discarding {
    data class One(val file: GitFile) : Discarding

    data object All : Discarding
}

/**
 * The session's repository: «Preparados» with the commit box, «Cambios», and
 * a file's diff in place of the list when one is open (back returns to the list).
 */
@Composable
fun GitScreen(viewModel: GitViewModel, onBack: () -> Unit) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    val open by viewModel.open.collectAsStateWithLifecycle()
    val snackbar = rememberProblemSnackbar(viewModel)
    var discarding by remember { mutableStateOf<Discarding?>(null) }

    BackHandler(enabled = open != null) { viewModel.closeFile() }

    KcScaffold(
        topBar = {
            BackTopBar(
                title = branchTitle(page),
                onBack = { if (open != null) viewModel.closeFile() else onBack() },
                actions = {
                    page.scope?.let { scope -> ScopeChip(scope, page.wholeRepo, viewModel::setWholeRepo) }
                    if (page.repos.size > 1) RepoPicker(page.repos, viewModel::select)
                    IconButton(onClick = viewModel::retry) {
                        Icon(Icons.Filled.Refresh, contentDescription = stringResource(R.string.git_reload))
                    }
                },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        // The keyboard does not pan the window (adjustResize): the list makes room for it under the commit box.
        val modifier = Modifier.scaffoldContent(padding)
        val file = open
        val tree = page.tree
        val shown = page.shown
        when {
            tree == Loadable.Loading -> LoadingState(stringResource(R.string.loading), modifier)
            tree !is Loadable.Loaded || shown == null -> FailedState(stringResource(R.string.git_no_repository), viewModel::retry, modifier)
            file != null -> GitDiffView(file, modifier)
            shown.clean && page.stagedOutside == 0 -> {
                // The folder is clean, but other folders of the repository are not.
                val elsewhere = !tree.value.clean
                EmptyState(
                    title = stringResource(if (elsewhere) R.string.git_scope_no_changes_in_folder else R.string.git_no_changes),
                    message = stringResource(if (elsewhere) R.string.git_scope_hint_check_repo else R.string.git_directory_clean),
                    image = { Icon(Icons.Filled.CheckCircle, contentDescription = null, tint = KcColors.StatusOnline, modifier = Modifier.size(48.dp)) },
                    modifier = modifier.testTag(GitTestTags.CLEAN),
                )
            }
            else -> GitChangesList(page, shown, viewModel, onDiscard = { discarding = it }, modifier = modifier)
        }
    }

    discarding?.let { what ->
        val (title, message) = when (what) {
            Discarding.All -> stringResource(R.string.git_discard_all_title) to stringResource(R.string.git_discard_message)
            is Discarding.One -> if (what.file.untracked) {
                stringResource(R.string.git_delete_title, what.file.name) to stringResource(R.string.git_delete_message)
            } else {
                stringResource(R.string.git_discard_confirm_title, what.file.name) to stringResource(R.string.git_discard_message)
            }
        }
        val confirm = if (what is Discarding.One && what.file.untracked) R.string.git_delete_file else R.string.git_discard_changes
        ConfirmationDialog(
            title = title,
            message = message,
            confirm = stringResource(confirm),
            dismiss = stringResource(R.string.cancel),
            onConfirm = {
                discarding = null
                when (what) {
                    Discarding.All -> viewModel.discardAll()
                    is Discarding.One -> viewModel.discard(what.file)
                }
            },
            onDismiss = { discarding = null },
            modifier = Modifier.testTag(GitTestTags.CONFIRM),
        )
    }
}

/** The branch, or «repository · branch» when the folder has several. */
@Composable
private fun branchTitle(page: GitPage): String {
    val branch = page.tree.loaded?.branch ?: stringResource(R.string.git_unknown_branch)
    val repo = page.repo
    return if (page.repos.size > 1 && repo != null) stringResource(R.string.dot_joined, repo.name, branch) else branch
}

/** The folder filter's chip: the session's folder ([scope]) or the whole repo, with a menu to switch. */
@Composable
private fun ScopeChip(scope: String, wholeRepo: Boolean, onWholeRepo: (Boolean) -> Unit) {
    val all = stringResource(R.string.git_scope_all_repo)
    MenuBox(anchor = { open ->
        FilterChip(
            selected = !wholeRepo,
            onClick = open,
            label = { Text(text = if (wholeRepo) all else scope, maxLines = 1, overflow = TextOverflow.MiddleEllipsis, modifier = Modifier.widthIn(max = 120.dp)) },
            leadingIcon = { Icon(painterResource(R.drawable.ic_folder), contentDescription = null, modifier = Modifier.size(16.dp)) },
            modifier = Modifier.testTag(GitTestTags.SCOPE),
        )
    }) {
        section(stringResource(R.string.git_scope_menu_header))
        item(scope, modifier = Modifier.testTag(GitTestTags.SCOPE_FOLDER), checked = !wholeRepo) { onWholeRepo(false) }
        item(all, modifier = Modifier.testTag(GitTestTags.SCOPE_ALL), checked = wholeRepo) { onWholeRepo(true) }
    }
}

/** Staged changes outside the folder: the index is the repository's, so the commit takes them too. */
@Composable
private fun StagedOutsideBanner(count: Int, onShowAll: () -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, top = 4.dp, bottom = 4.dp).testTag(GitTestTags.STAGED_OUTSIDE),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Filled.Warning, contentDescription = null, tint = KcColors.StatusPending, modifier = Modifier.size(16.dp))
        Text(
            text = pluralStringResource(R.plurals.git_scope_staged_outside, count, count),
            style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.weight(1f).padding(horizontal = 8.dp),
        )
        TextButton(onClick = onShowAll) { Text(text = stringResource(R.string.git_scope_show_all)) }
    }
}

@Composable
private fun RepoPicker(repos: List<GitRepo>, onSelect: (GitRepo) -> Unit) {
    MenuButton(painterResource(R.drawable.ic_swap), stringResource(R.string.git_switch_repository)) {
        repos.forEach { repo -> item(repo.name) { onSelect(repo) } }
    }
}

@Composable
private fun GitChangesList(page: GitPage, tree: GitTree, viewModel: GitViewModel, onDiscard: (Discarding) -> Unit, modifier: Modifier) {
    val message by viewModel.message.collectAsStateWithLifecycle()
    val commitError by viewModel.commitError.collectAsStateWithLifecycle()
    val enabled = page.canEdit
    val outside = page.stagedOutside
    LazyColumn(modifier = modifier.fillMaxSize().testTag(GitTestTags.LIST)) {
        // Over the commit box when the folder has staged changes; at the top when it has none.
        if (outside > 0 && tree.staged.isEmpty()) {
            item(key = "outside") { StagedOutsideBanner(outside) { viewModel.setWholeRepo(true) } }
        }
        if (tree.truncated) {
            item(key = "truncated") {
                Text(
                    text = stringResource(R.string.git_truncated),
                    style = MaterialTheme.typography.bodySmall,
                    color = KcColors.StatusPending,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                )
            }
        }
        if (tree.staged.isNotEmpty()) {
            item(key = "staged") {
                Section(R.string.git_staged_changes, tree.staged.size, KcColors.StatusOnline) {
                    ActionIcon(painterResource(R.drawable.ic_remove), R.string.git_unstage_all, enabled, onClick = viewModel::unstageAll)
                }
            }
            items(tree.staged, key = { it.key }) { file ->
                FileRow(file, onOpen = { viewModel.openFile(file) }) {
                    ActionIcon(painterResource(R.drawable.ic_remove), R.string.git_unstage, enabled) { viewModel.unstage(file) }
                }
            }
            if (outside > 0) {
                item(key = "outside") { StagedOutsideBanner(outside) { viewModel.setWholeRepo(true) } }
            }
            item(key = "commit") {
                CommitBox(
                    message = message,
                    error = commitError?.let { engineRefusalText(it) },
                    enabled = enabled,
                    canCommit = viewModel.canCommit(page, message),
                    onMessage = viewModel::setMessage,
                    onCommit = viewModel::commit,
                )
            }
        }
        if (tree.changes.isNotEmpty()) {
            item(key = "changes") {
                Section(R.string.git_changes, tree.changes.size, KcColors.StatusPending) {
                    ActionIcon(painterResource(R.drawable.ic_undo), R.string.git_discard_all_changes, enabled, tint = KcColors.StatusPending) {
                        onDiscard(Discarding.All)
                    }
                    ActionIcon(rememberVectorPainter(Icons.Filled.Add), R.string.git_stage_all, enabled, onClick = viewModel::stageAll)
                }
            }
            items(tree.changes, key = { it.key }) { file ->
                FileRow(file, onOpen = { viewModel.openFile(file) }) {
                    val discard = if (file.untracked) R.string.git_delete_file else R.string.git_discard_changes
                    ActionIcon(if (file.untracked) rememberVectorPainter(Icons.Filled.Delete) else painterResource(R.drawable.ic_undo), discard, enabled, Modifier.testTag(GitTestTags.discard(file.key)), tint = KcColors.StatusPending) {
                        onDiscard(Discarding.One(file))
                    }
                    ActionIcon(rememberVectorPainter(Icons.Filled.Add), R.string.git_add_to_stage, enabled, Modifier.testTag(GitTestTags.stage(file.key))) { viewModel.stage(file) }
                }
            }
        }
    }
}

/** A section's header, as the iPad's: its count in [color], its title, and its actions. */
@Composable
private fun Section(title: Int, count: Int, color: Color, actions: @Composable RowScope.() -> Unit) {
    SectionHeader(
        title = stringResource(title).uppercase(),
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        leading = { Text(text = count.toString(), color = color, fontWeight = FontWeight.SemiBold) },
        trailing = { Row(content = actions) },
    )
}

@Composable
private fun ActionIcon(
    icon: Painter,
    label: Int,
    enabled: Boolean,
    modifier: Modifier = Modifier,
    tint: Color = MaterialTheme.colorScheme.onSurfaceVariant,
    onClick: () -> Unit,
) {
    IconButton(onClick = onClick, enabled = enabled, modifier = modifier) {
        Icon(painter = icon, contentDescription = stringResource(label), tint = if (enabled) tint else MaterialTheme.colorScheme.outline)
    }
}

/** A file: its status letter, its name (struck through when deleted) over its folder, and [actions]. */
@Composable
private fun FileRow(file: GitFile, onOpen: () -> Unit, actions: @Composable RowScope.() -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth().clickable(onClick = onOpen).padding(start = 16.dp, end = 4.dp).testTag(GitTestTags.row(file.key)),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = file.kind.letter.toString(),
            fontFamily = FontFamily.Monospace,
            fontWeight = FontWeight.Bold,
            color = kindColor(file.kind),
            modifier = Modifier.width(20.dp),
        )
        Column(modifier = Modifier.weight(1f).padding(vertical = 8.dp)) {
            val deleted = file.kind == GitChangeKind.Deleted
            Text(
                text = file.name,
                style = MaterialTheme.typography.bodyMedium,
                fontWeight = FontWeight.Medium,
                textDecoration = if (deleted) TextDecoration.LineThrough else null,
                color = if (deleted) MaterialTheme.colorScheme.outline else Color.Unspecified,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = file.folder.ifEmpty { stringResource(R.string.git_root_folder) },
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.outline,
                maxLines = 1,
                overflow = TextOverflow.MiddleEllipsis,
            )
        }
        actions()
    }
}

/** The iPad's letters' colours: A green, M blue, D red, R orange, C purple, U yellow. */
private fun kindColor(kind: GitChangeKind): Color = when (kind) {
    GitChangeKind.Added -> KcColors.StatusOnline
    GitChangeKind.Modified -> KcColors.Blue
    GitChangeKind.Deleted -> KcColors.StatusError
    GitChangeKind.Renamed -> KcColors.StatusPending
    GitChangeKind.Copied -> KcColors.Purple
    GitChangeKind.Untracked -> KcColors.StatusUntracked
}

@Composable
private fun CommitBox(
    message: String,
    error: String?,
    enabled: Boolean,
    canCommit: Boolean,
    onMessage: (String) -> Unit,
    onCommit: () -> Unit,
) {
    Column(modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedTextField(
            value = message,
            onValueChange = onMessage,
            enabled = enabled,
            label = { Text(text = stringResource(R.string.git_commit_message_hint)) },
            minLines = 2,
            maxLines = 6,
            keyboardOptions = KeyboardOptions.Default,
            isError = error != null,
            supportingText = error?.let { { Text(text = it) } },
            modifier = Modifier.fillMaxWidth().testTag(GitTestTags.MESSAGE),
        )
        Button(onClick = onCommit, enabled = canCommit, modifier = Modifier.align(Alignment.End).testTag(GitTestTags.COMMIT)) {
            Text(text = stringResource(R.string.git_commit_action))
        }
        HorizontalDivider()
    }
}
