// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.*
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError
import ai.koecode.testing.scenario.Scenarios

/** Fixed replies for the MCP screenshots. */
internal class FakeMcp(private val engine: FakeEngine) {
    private fun server(name: String, def: McpServerDefinition) =
        McpServer(name, McpServerOrigin.User, def, true, disabled = false, overrides = false)

    private fun http(name: String) = server(name, McpServerDefinition(McpTransport.Http, url = "https://$name.example/mcp"))
    private val docs = server("docs", McpServerDefinition(McpTransport.Http, url = "https://docs.example/mcp",
        headers = mapOf("Authorization" to "••••")))
    private val reports = server("reports", McpServerDefinition(McpTransport.Stdio, command = "npx", args = listOf("-y", "reports-mcp"),
        env = mapOf("API_KEY" to ""))).copy(enabled = false, missingValues = listOf("API_KEY"))
    private val events = server("events", McpServerDefinition(McpTransport.Sse, url = "https://events.example/sse"))
        .copy(agentsSkipping = listOf(AgentProvider.Codex))
    private var rows = listOf<McpServer>()

    @Synchronized fun seed() {
        rows = listOf(docs, events, reports)
    }

    init {
        engine.handle(RpcMethods.McpConfigUserServers) {
            synchronized(this) {
                val pending = if (rows.contains(docs)) null else listOf(Scenarios.KOECODE, Scenarios.API)
                McpConfigUserServersResult(pending, rows)
            }
        }
        engine.handle(RpcMethods.McpConfigParse) { p ->
            when (p.text) {
                "https://other.example/mcp" -> McpConfigParseResult(listOf(http("other")))
                "npx -y maps-mcp" -> McpConfigParseResult(listOf(server("maps", McpServerDefinition(
                    McpTransport.Stdio, command = "npx", args = listOf("-y", "maps-mcp")))))
                else -> if (p.text.startsWith("{")) McpConfigParseResult(listOf(http("maps"), http("weather"))) else {
                    val detail = Text(code = "mcp_paste_invalid", text = "Invalid MCP configuration")
                    throw FakeRpcError(RpcErrorCode.InvalidParams, detail.text, detail)
                }
            }
        }
        engine.handle(RpcMethods.McpConfigSetUserEnabled) { p ->
            synchronized(this) { rows = rows.map { if (it.name == p.name) it.copy(enabled = p.enabled) else it } }
            McpConfigSetUserEnabledResult()
        }
        engine.handle(RpcMethods.McpConfigSave) { p ->
            synchronized(this) { rows = rows + server(p.name, p.definition) }
            McpConfigSaveResult()
        }
    }
}
