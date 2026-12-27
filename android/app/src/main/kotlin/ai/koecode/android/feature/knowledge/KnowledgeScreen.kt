// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.R
import ai.koecode.android.feature.common.ProjectScreen
import ai.koecode.android.feature.common.ProjectScreenTopBar
import ai.koecode.android.feature.guide.GuidePage
import ai.koecode.android.feature.common.FailedState
import ai.koecode.android.feature.common.Loadable
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testtags.KnowledgeTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Clear
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/** The knowledge base's [tab]. */
fun KnowledgeTestTags.tab(tab: KnowledgeTab) = this.tab(tab.name.lowercase())

/**
 * The knowledge base (the iPhone's `KnowledgeBrowserView`): a search
 * field; without a query, the selector «Proyecto» / «Global» and that scope's entries; with one, the
 * hits, best first. Tapping an entry opens it ([onOpen]); «Nueva entrada» (+) asks procedure or note and
 * opens the editor in the selected scope ([onNew]).
 */
@Composable
fun KnowledgeScreen(
    viewModel: KnowledgeViewModel,
    onOpen: (KnowledgeItem) -> Unit,
    onNew: (KnowledgeScopeRef, KnowledgeKind) -> Unit,
    onBack: () -> Unit,
    onHelp: (GuidePage) -> Unit = {},
) {
    val page by viewModel.page.collectAsStateWithLifecycle()
    KcScaffold(
        topBar = {
            ProjectScreenTopBar(ProjectScreen.Knowledge, stringResource(R.string.knowledge_tab), onHelp, onBack) {
                NewEntryButton { kind -> onNew(page.scope, kind) }
            }
        },
    ) { padding ->
        Column(modifier = Modifier.padding(padding).fillMaxSize()) {
            // The field keeps its own text (typing never waits for the page); the model searches it.
            var query by rememberSaveable { mutableStateOf(page.query) }
            SearchField(query) {
                query = it
                viewModel.search(it)
            }
            when (val search = page.search) {
                null -> {
                    if (page.tabs.size > 1) ScopeTabs(page, viewModel::select)
                    ScopeList(page, onOpen, viewModel::retry)
                }
                Loadable.Loading -> LoadingState(stringResource(R.string.loading))
                Loadable.Failed -> FailedState(stringResource(R.string.knowledge_search_failed), viewModel::retrySearch)
                is Loadable.Loaded -> if (search.value.isEmpty()) {
                    EmptyState(message = stringResource(R.string.knowledge_search_empty))
                } else {
                    Entries(search.value, onOpen)
                }
            }
        }
    }
}

/** «Nueva entrada»: a menu with «Nuevo procedimiento» and «Nueva nota». */
@Composable
private fun NewEntryButton(onNew: (KnowledgeKind) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }, modifier = Modifier.testTag(KnowledgeTestTags.NEW)) {
            Icon(Icons.Filled.Add, contentDescription = stringResource(R.string.knowledge_new))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            listOf(KnowledgeKind.Procedure, KnowledgeKind.Note).forEach { kind ->
                val procedure = kind == KnowledgeKind.Procedure
                DropdownMenuItem(
                    text = { Text(text = stringResource(if (procedure) R.string.knowledge_new_procedure else R.string.knowledge_new_note)) },
                    leadingIcon = { KindIcon(kind) },
                    onClick = {
                        open = false
                        onNew(kind)
                    },
                    modifier = Modifier.testTag(if (procedure) KnowledgeTestTags.NEW_PROCEDURE else KnowledgeTestTags.NEW_NOTE),
                )
            }
        }
    }
}

@Composable
private fun SearchField(query: String, onChange: (String) -> Unit) {
    OutlinedTextField(
        value = query,
        onValueChange = onChange,
        placeholder = { Text(text = stringResource(R.string.knowledge_search)) },
        leadingIcon = { Icon(Icons.Filled.Search, contentDescription = null) },
        trailingIcon = {
            if (query.isNotEmpty()) {
                IconButton(onClick = { onChange("") }, modifier = Modifier.testTag(KnowledgeTestTags.CLEAR)) {
                    Icon(Icons.Filled.Clear, contentDescription = stringResource(R.string.knowledge_search_clear))
                }
            }
        },
        singleLine = true,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp).testTag(KnowledgeTestTags.SEARCH),
    )
}

@Composable
private fun ScopeTabs(page: KnowledgePage, onSelect: (KnowledgeTab) -> Unit) {
    PrimaryTabRow(selectedTabIndex = page.tabs.indexOf(page.tab)) {
        page.tabs.forEach { tab ->
            Tab(
                selected = tab == page.tab,
                onClick = { onSelect(tab) },
                modifier = Modifier.testTag(KnowledgeTestTags.tab(tab)),
                text = { Text(text = stringResource(if (tab == KnowledgeTab.Project) R.string.project else R.string.knowledge_scope_global)) },
            )
        }
    }
}

/** The selected scope's list: loading, failed with «Reintentar», empty, or its entries. What each scope is, the «?». */
@Composable
private fun ScopeList(page: KnowledgePage, onOpen: (KnowledgeItem) -> Unit, onRetry: () -> Unit) {
    when (val list = page.list) {
        Loadable.Loading -> LoadingState(stringResource(R.string.knowledge_loading))
        Loadable.Failed -> FailedState(stringResource(R.string.knowledge_load_failed), onRetry)
        is Loadable.Loaded -> if (list.value.isEmpty()) {
            EmptyState(message = stringResource(R.string.knowledge_list_none))
        } else {
            Entries(list.value, onOpen)
        }
    }
}

@Composable
private fun Entries(items: List<KnowledgeItem>, onOpen: (KnowledgeItem) -> Unit) {
    LazyColumn(modifier = Modifier.fillMaxSize()) {
        items(items, key = { "${it.scope.scope}/${it.entry.id}" }) { item ->
            KnowledgeEntryRow(
                entry = item.entry,
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable { onOpen(item) }
                    .padding(horizontal = 16.dp, vertical = 10.dp)
                    .testTag(KnowledgeTestTags.row(item.entry.title)),
            )
            HorizontalDivider(modifier = Modifier.padding(start = 48.dp))
        }
    }
}
