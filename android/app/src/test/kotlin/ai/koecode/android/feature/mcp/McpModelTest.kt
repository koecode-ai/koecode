// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.mcp

import ai.koecode.android.FakeEngineCalls
import ai.koecode.android.TestFixtures
import ai.koecode.koewire.*
import ai.koecode.state.ClientState
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test

class McpModelTest {
    private val http = McpServerDefinition(McpTransport.Http, url = "https://docs.example/mcp",
        headers = mapOf("Authorization" to MASK, "Token" to MASK))
    private val server = McpServer("docs", McpServerOrigin.User, http, true, disabled = false, overrides = false)
    private val calls = FakeEngineCalls()
    private val state = MutableStateFlow(ClientState(listOf(TestFixtures.engine("e1"))))
    private val page = McpPage("e1", calls, state)

    @Test fun renameKeepsEveryMaskedKeyAndOnlyWritesToSelectedEngine() = runTest {
        calls.answer(RpcMethods.McpConfigSave, McpConfigSaveResult())
        calls.answer(RpcMethods.McpConfigUserServers, McpConfigUserServersResult(servers = listOf(server)))
        assertNull(page.save(McpDraft(server, true, name = "new")))
        val saved = calls.calls.first().second as McpConfigSaveParams
        assertEquals(McpServerOrigin.User, saved.scope)
        assertNull(saved.projectId)
        assertEquals("docs", saved.originalName)
        assertEquals(http.headers, saved.definition.headers)
        assertEquals(listOf("e1", "e1"), calls.callEngines)
    }

    @Test fun changingHostClearsBothKeysButChangingPathPreservesThem() {
        val draft = McpDraft(server, true)
        val same = draft.change(http.copy(url = "https://docs.example/v2"))
        assertEquals(http.headers, same.params().definition.headers)
        val changed = same.change(http.copy(url = "https://elsewhere.example/v2"))
        assertTrue(changed.replace)
        assertTrue(changed.keys.all { it.value.isEmpty() })
        assertFalse(changed.copy(keys = changed.keys.map { it.copy(value = "new") }).replace)
    }

    @Test fun quotedArgumentsAndSseArePreserved() {
        val command = McpServerDefinition(McpTransport.Stdio, command = "npx", args = listOf("two words", "", "a'b"))
        assertEquals("npx 'two words' '' 'a'\\''b'", command.line())
        val sse = server.copy(definition = http.copy(type = McpTransport.Sse))
        assertEquals(McpTransport.Sse, McpDraft(sse, true).change(http).endpoint.type)
    }

    @Test fun previewDoesNotSaveAndToggleReloads() = runTest {
        calls.answer(RpcMethods.McpConfigParse, McpConfigParseResult(listOf(server)))
        page.parse("docs")
        assertEquals(listOf(RpcMethods.McpConfigParse.name), calls.names())
        calls.answer(RpcMethods.McpConfigSetUserEnabled, McpConfigSetUserEnabledResult())
        calls.answer(RpcMethods.McpConfigUserServers, McpConfigUserServersResult(servers = listOf(server.copy(enabled = false))))
        page.toggle(server)
        assertEquals(McpConfigSetUserEnabledParams("docs", false), calls.calls[1].second)
        assertFalse(page.data!!.servers.single().enabled)
    }

    @Test fun deleteOnlyAffectsUserScopeAndReloadsEvenAfterRefusal() = runTest {
        calls.answer(RpcMethods.McpConfigUserServers, McpConfigUserServersResult(servers = listOf(server)))
        assertNotNull(page.remove("docs"))
        val params = calls.calls.first().second as McpConfigRemoveParams
        assertEquals(McpServerOrigin.User, params.scope)
        assertNull(params.projectId)
        assertEquals("docs", params.name)
        assertEquals(listOf(server), page.data?.servers)
        assertNotNull(page.problem)
    }

    @Test fun restartRechecksBothActivityAndThePendingSet() = runTest {
        val sessions = listOf(TestFixtures.session("free"), TestFixtures.session("busy", activity = SessionActivity.Working),
            TestFixtures.session("updated"))
        state.value = ClientState(listOf(TestFixtures.engine("e1", sessions = sessions)))
        calls.answer(RpcMethods.McpConfigUserServers, McpConfigUserServersResult(listOf("free", "busy"), listOf(server)))
        calls.answer(RpcMethods.SessionClose, SessionCloseResult())
        calls.answer(RpcMethods.SessionStart, SessionStartResult())
        page.restart(setOf("free", "busy", "updated"))
        assertEquals(listOf(SessionCloseParams("free")), calls.calls.map { it.second }.filterIsInstance<SessionCloseParams>())
        assertEquals(listOf(SessionStartParams("free")), calls.calls.map { it.second }.filterIsInstance<SessionStartParams>())
    }
}
