// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.state.ClientStore
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.*
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.Flow

/** Outside the navigation stack, including the two-pane layout. Never replay a previous event on navigation. */
@Composable
internal fun ConnectionAnnouncements(client: ClientStore) {
    val stores by client.engineStores.collectAsStateWithLifecycle()
    // Give each virtual accessibility node its own bounds above the full-screen content.
    Column(Modifier.zIndex(1f)) {
        stores.forEach { store ->
            key(store) {
                ConnectionRegion(store.engineId, store.noticeChanges) {
                    client.state.value.engine(store.engineId)?.name
                }
            }
        }
    }
}

@Composable
internal fun ConnectionRegion(engineId: String, changes: Flow<ConnectionNotice>, name: () -> String?) {
    var event by remember(changes) { mutableStateOf<Pair<String, ConnectionNotice>?>(null) }
    val currentName by rememberUpdatedState(name)
    LaunchedEffect(changes) {
        changes.collect { notice ->
            event = currentName()?.let { it to notice }
            // Give each distinct transition its own semantics update even when the handshake is immediate.
            withFrameNanos { }
        }
    }
    val message = event?.let { (engine, notice) ->
        notice.explain(engineId, engine)?.label() ?: stringResource(R.string.engine_status_label, engine, stringResource(R.string.connected))
    }
    Box(Modifier.size(1.dp).semantics {
        liveRegion = LiveRegionMode.Polite
        if (message != null) contentDescription = message
    })
}
