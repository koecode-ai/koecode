// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.account

import ai.koecode.account.AccountView
import ai.koecode.account.HiddenEngines
import ai.koecode.android.R
import ai.koecode.connection.engine.EngineRegistry
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.testtags.AccountTestTags
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** What the notice keeps: the engines told of while they stay hidden, and a notice not yet dismissed. */
interface HiddenEnginesStore {
    suspend fun hiddenEnginesTold(): Set<String>

    suspend fun hiddenEnginesNotice(): Boolean

    suspend fun setHiddenEngines(told: Set<String>, notice: Boolean)
}

/**
 * The notice of engines out of view: whenever an engine is hidden that the app
 * has not told of, whatever hid it, one notice says so until «OK». When is [HiddenEngines.next]'s; which engines are
 * hidden is the registry's rule ([EngineRegistry.shownOf], [EngineRegistry.hiddenOf]) applied to the account's state, so
 * that a state and the engines it hides are always judged together. Only once the account has read its record: the
 * default state before is not the account's.
 */
class HiddenEnginesNotice(private val store: HiddenEnginesStore, private val scope: CoroutineScope) {
    private val lock = Mutex()
    private val _notice = MutableStateFlow(false)

    /** Whether the notice is shown. */
    val notice: StateFlow<Boolean> = _notice.asStateFlow()

    /** Follows the account and the paired engines from now on. */
    fun start(account: Flow<AccountView>, engines: Flow<List<PairedEngine>>) {
        scope.launch {
            lock.withLock { _notice.value = store.hiddenEnginesNotice() }
            combine(account.filter { it.loaded }.map { it.state }, engines) { state, paired ->
                val several = HiddenEngines.allowsSeveral(state)
                state to EngineRegistry.hiddenOf(paired, EngineRegistry.shownOf(paired, several)).map { it.id }
            }.collect { (state, hidden) ->
                lock.withLock {
                    val told = store.hiddenEnginesTold()
                    val next = HiddenEngines.next(told.toList(), hidden, state)
                    // With Pro every engine is back in view: nothing left to tell.
                    val shown = if (next.notice) true else _notice.value && !HiddenEngines.allowsSeveral(state)
                    if (next.told.toSet() != told || shown != _notice.value) store.setHiddenEngines(next.told.toSet(), shown)
                    _notice.value = shown
                }
            }
        }
    }

    /** «OK»: dismissed for good; the engines told of stay told of. */
    fun dismiss() {
        scope.launch {
            lock.withLock {
                store.setHiddenEngines(store.hiddenEnginesTold(), notice = false)
                _notice.value = false
            }
        }
    }
}

/** The notice, once, on top of any screen: the other engines stay paired and come back with Pro. */
@Composable
fun HiddenEnginesDialog(notice: StateFlow<Boolean>, onDismiss: () -> Unit) {
    val shown by notice.collectAsStateWithLifecycle()
    if (!shown) return
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextButton(onClick = onDismiss) { Text(text = stringResource(R.string.ok)) } },
        title = { Text(text = stringResource(R.string.engines_hidden_title)) },
        text = { Text(text = stringResource(R.string.engines_hidden_message)) },
        modifier = Modifier.testTag(AccountTestTags.HIDDEN_ENGINES),
    )
}
