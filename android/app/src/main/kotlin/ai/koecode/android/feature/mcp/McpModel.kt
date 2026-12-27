// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.mcp

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.koewire.*
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineView
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import java.net.URI
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.withContext
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

internal const val MASK = "••••"

internal fun McpServerDefinition.line(): String = url ?: (listOfNotNull(command) + args.orEmpty()).joinToString(" ") { word ->
    if (word.isEmpty() || word.any { !it.isLetterOrDigit() && it !in "-_./:@=" }) {
        "'" + word.replace("'", "'\\''") + "'"
    } else word
}

private fun McpServerDefinition.sameDestination(other: McpServerDefinition): Boolean {
    if (type != other.type) return false
    if (type == McpTransport.Stdio) return command == other.command
    if (url == other.url) return true
    val before = runCatching { URI(url.orEmpty()) }.getOrNull() ?: return false
    val after = runCatching { URI(other.url.orEmpty()) }.getOrNull() ?: return false
    return before.host != null && before.host.equals(after.host, true) &&
        before.port == after.port && before.scheme.equals(after.scheme, true)
}

internal data class McpKey(val key: String, val value: String)

internal data class McpDraft(
    val server: McpServer,
    val editing: Boolean,
    val name: String = server.name,
    val endpoint: McpServerDefinition = server.definition,
    val keys: List<McpKey> = (endpoint.env ?: endpoint.headers).orEmpty().map { McpKey(it.key, it.value) },
) {
    val replace: Boolean get() = !endpoint.sameDestination(server.definition) &&
        keys.any { it.value.isEmpty() || it.value == MASK }

    fun change(parsed: McpServerDefinition): McpDraft {
        val next = if (endpoint.type == McpTransport.Sse && parsed.type == McpTransport.Http) {
            parsed.copy(type = McpTransport.Sse)
        } else parsed
        return if (endpoint.sameDestination(next)) copy(endpoint = next.copy(extra = endpoint.extra))
        else copy(endpoint = next, keys = keys.map { it.copy(value = "") })
    }

    fun params(): McpConfigSaveParams {
        val values = keys.filter { it.key.isNotBlank() }.associate { it.key.trim() to it.value }.ifEmpty { null }
        val stdio = endpoint.type == McpTransport.Stdio
        return McpConfigSaveParams(
            scope = McpServerOrigin.User,
            name = name.trim(),
            originalName = server.name.takeIf { editing },
            definition = endpoint.copy(env = values.takeIf { stdio }, headers = values.takeUnless { stdio }),
        )
    }
}

internal fun EngineView.idle(id: String): Boolean {
    val session = state.sessions[id] ?: return false
    return session.status == SessionStatus.Running && session.activity == SessionActivity.Idle &&
        session.activeSubagentIds.isEmpty() && session.pendingPermission == null && session.awaitingReplySince == null
}

/** Each operation keeps the engine it started on, including the read following a write. */
internal class McpModel(
    val client: StateFlow<ClientState>,
    private val calls: EngineCalls,
    saved: suspend () -> String?,
    private val remember: suspend (String) -> Unit,
) : ViewModel() {
    var selected by mutableStateOf<String?>(null)
        private set
    var loadedSelection by mutableStateOf(false)
        private set

    init {
        viewModelScope.launch {
            selected = saved()
            loadedSelection = true
        }
    }

    fun select(id: String) {
        selected = id
        viewModelScope.launch { remember(id) }
    }

    fun page(id: String) = McpPage(id, calls, client)
}

internal class McpPage(
    private val id: String,
    private val calls: EngineCalls,
    private val client: StateFlow<ClientState>,
) {
    var data by mutableStateOf<McpConfigUserServersResult?>(null)
        private set
    var problem by mutableStateOf<ActionProblem?>(null)
        private set
    var working by mutableStateOf(false)
        private set

    suspend fun load() {
        if (working) return
        working = true
        try { refresh() } finally { working = false }
    }

    private suspend fun refresh() {
        val reply = calls.request(id, RpcMethods.McpConfigUserServers, McpConfigUserServersParams())
        if (reply is ActionResult.Done) data = reply.value
        problem = reply.problem
    }

    suspend fun parse(text: String) = calls.request(id, RpcMethods.McpConfigParse, McpConfigParseParams(text))

    private suspend fun write(action: suspend () -> ActionProblem?): ActionProblem? {
        if (working) return ActionProblem.Unavailable
        working = true
        return try {
            val failure = action()
            refresh()
            if (failure != null) problem = failure
            failure
        } finally { working = false }
    }

    suspend fun save(draft: McpDraft) = write { calls.request(id, RpcMethods.McpConfigSave, draft.params()).problem }

    suspend fun remove(name: String) = write {
        calls.request(id, RpcMethods.McpConfigRemove, McpConfigRemoveParams(scope = McpServerOrigin.User, name = name)).problem
    }

    suspend fun toggle(server: McpServer) = write {
        calls.request(id, RpcMethods.McpConfigSetUserEnabled, McpConfigSetUserEnabledParams(server.name, !server.enabled)).problem
    }

    suspend fun restart(candidates: Set<String>) = write {
        val fresh = calls.request(id, RpcMethods.McpConfigUserServers, McpConfigUserServersParams())
        if (fresh !is ActionResult.Done) return@write fresh.problem
        for (session in fresh.value.pendingSessionIds.orEmpty()) {
            val engine = client.value.engine(id) ?: return@write ActionProblem.NotConnected
            if (session !in candidates || !engine.idle(session)) continue
            if (!engine.isConnected) return@write ActionProblem.NotConnected
            // Leaving Settings during close must not cancel the matching start.
            val failure = withContext(NonCancellable) {
                calls.request(id, RpcMethods.SessionClose, SessionCloseParams(session)).problem
                    ?: calls.request(id, RpcMethods.SessionStart, SessionStartParams(session)).problem
            }
            if (failure != null) return@write failure
        }
        null
    }
}
