// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.settings.VoicePreferences
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionStatus
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first

/** One decision per process. Leaving the opening destination cancels its coroutine. */
class LaunchVoice {
    var pending = true
        private set
    private val cancelled = MutableStateFlow(false)

    fun cancel() {
        pending = false
        cancelled.value = true
    }

    suspend fun start(
        ref: SessionRef?,
        preferences: Flow<VoicePreferences>,
        visible: StateFlow<SessionRef?>,
        client: StateFlow<ClientState>,
        voice: StateFlow<VoiceUiState>,
        allowed: () -> Boolean,
        activate: (SessionRef) -> Unit,
    ) {
        if (!pending) return
        pending = false
        if (ref == null || !allowed() || !preferences.first().autoActivate) return
        val start = combine(visible, client, voice, preferences, cancelled) { current, state, ui, prefs, stopped ->
            val session = state.session(ref)
            when {
                stopped || !prefs.autoActivate || current != ref || ui.running || ui.claiming -> false
                state.engine(ref.engineId)?.isConnected != true || session?.status != SessionStatus.Running -> null
                session.activity == SessionActivity.WaitingFolderTrust -> null
                else -> true
            }
        }.first { it != null }
        if (start == true && !cancelled.value && visible.value == ref && allowed()) activate(ref)
    }
}
