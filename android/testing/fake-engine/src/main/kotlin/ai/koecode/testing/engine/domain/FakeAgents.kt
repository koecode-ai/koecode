// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.AgentConfig
import ai.koecode.koewire.AgentConfigUpdate
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentSettingsField
import ai.koecode.koewire.AgentsChanged
import ai.koecode.koewire.AgentsListResult
import ai.koecode.koewire.AgentsRemoveResult
import ai.koecode.koewire.AgentsSettingsChanged
import ai.koecode.koewire.AgentsSettingsResult
import ai.koecode.koewire.AgentsStartingResult
import ai.koecode.koewire.AgentsUpdateSettingsResult
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.KoeAgentOption
import ai.koecode.koewire.KoeAgentResult
import ai.koecode.koewire.KoeAgentState
import ai.koecode.koewire.KoeUpdateAgentResult
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.PlanModelOption
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.engine.FakeRpcError

/**
 * The agent catalogue and the agent settings of a [FakeEngine], kept in memory, with the semantics the schema gives
 * `agents.list`, `agents.settings`, `agents.starting`, `agents.update_settings` and `agents.remove`: each change is
 * also told as its event.
 *
 * Claude Code alone by default: the tests of Settings › Agents ask for more ([serve], the control's `agents`), until
 * the engine's `reset`.
 */
class FakeAgents(private val engine: FakeEngine) {
    private val lock = Any()
    private var catalog = CLAUDE_CODE_ALONE
    private var settings = settingsOf(catalog)
    private var koeAgent = settings.sessionAgent

    init {
        engine.handle(RpcMethods.AgentsList) { synchronized(lock) { AgentsListResult(catalog) } }
        engine.handle(RpcMethods.KoeAgent) {
            synchronized(lock) {
                val options = catalog.filter { it.installed }.map { KoeAgentOption(it.id, it.name, it.provider, KoeAgentState.Available) }
                KoeAgentResult(koeAgent, options.find { it.agent == koeAgent }?.state, options)
            }
        }
        engine.handle(RpcMethods.KoeUpdateAgent) { p ->
            synchronized(lock) {
                val changed = koeAgent != p.agent
                koeAgent = p.agent
                KoeUpdateAgentResult(p.agent, changed)
            }
        }
        engine.handle(RpcMethods.AgentsSettings) { synchronized(lock) { AgentsSettingsResult(settings) } }
        engine.handle(RpcMethods.AgentsStarting) { synchronized(lock) { AgentsStartingResult(agent = settings.sessionAgent, projects = emptyList()) } }
        engine.handle(RpcMethods.AgentsUpdateSettings) { p ->
            synchronized(lock) {
                val before = settings
                settings = settings.copy(
                    sessionAgent = p.sessionAgent ?: settings.sessionAgent,
                    planAgent = p.planAgent ?: settings.planAgent,
                    startOnUse = p.startOnUse ?: settings.startOnUse,
                    restoreSessions = p.restoreSessions ?: settings.restoreSessions,
                    coAuthorship = p.coAuthorship ?: settings.coAuthorship,
                    agents = settings.agents.map { config -> p.agents.orEmpty().firstOrNull { it.id == config.id }?.let { config.with(it) } ?: config },
                )
                if (settings != before) engine.emit(AgentsSettingsChanged(settings))
                AgentsUpdateSettingsResult(settings, changed = settings != before)
            }
        }
        // The simulator checks the refusal path without running any submitted command.
        engine.handle(RpcMethods.AgentsAdd) { p ->
            val detail = Text(code = "agent_not_acp", args = mapOf("agent" to KoeValue.Str(p.name)), text = "Not an ACP agent")
            throw FakeRpcError(RpcErrorCode.InvalidParams, detail.text, detail)
        }
        engine.handle(RpcMethods.AgentsRemove) { p ->
            remove(p.id)
            AgentsRemoveResult()
        }
    }

    /** The catalogue with [agents] in it; the clients are dropped so that they load it. */
    fun serve(agents: List<CatalogAgent> = DEMO) {
        synchronized(lock) {
            catalog = agents
            settings = settingsOf(agents)
            koeAgent = settings.sessionAgent
        }
        engine.dropConnections()
    }

    /** Claude Code alone again. */
    fun reset() = synchronized(lock) {
        catalog = CLAUDE_CODE_ALONE
        settings = settingsOf(catalog)
        koeAgent = settings.sessionAgent
    }

    /** The user's agent [id] removed, by the app or by another client. */
    fun remove(id: String) = synchronized(lock) {
        val agent = catalog.firstOrNull { it.id == id } ?: throw FakeRpcError(RpcErrorCode.NotFound, "no agent $id")
        if (agent.origin != AgentOrigin.User) throw FakeRpcError(RpcErrorCode.InvalidParams, "$id is not the user's")
        catalog = catalog - agent
        settings = settings.copy(agents = settings.agents.filter { it.id != id })
        engine.emit(AgentsChanged(catalog))
        engine.emit(AgentsSettingsChanged(settings))
    }

    private fun AgentConfig.with(update: AgentConfigUpdate): AgentConfig {
        val reset = update.reset.orEmpty()
        val effort = if (AgentSettingsField.Effort in reset) null else update.effort ?: effort
        return copy(
            permissionMode = if (AgentSettingsField.PermissionMode in reset) null else update.permissionMode ?: permissionMode,
            model = if (AgentSettingsField.Model in reset) null else update.model ?: model,
            effort = effort,
            effectiveEffort = effort,
            newSession = update.newSession ?: newSession,
            plans = update.plans ?: plans,
        )
    }

    companion object {
        private fun agent(
            id: String,
            name: String,
            provider: AgentProvider = AgentProvider.Acp,
            installed: Boolean = false,
            origin: AgentOrigin = AgentOrigin.Included,
            models: List<PlanModelOption>? = null,
            efforts: List<PlanModelOption>? = null,
            command: String? = null,
            version: String? = null,
        ) = CatalogAgent(
            id = id, name = name, provider = provider, origin = origin, installed = installed, login = AgentLogin.Ok,
            version = version, command = command, args = command?.let { listOf("--acp") },
            permissionModes = listOf(PermissionMode.Default, PermissionMode.Plan, PermissionMode.BypassPermissions),
            defaultPermissionMode = PermissionMode.Default, models = models, efforts = efforts,
        )

        private val CLAUDE_CODE = agent("claude_code", "Claude Code", AgentProvider.ClaudeCode, installed = true, version = "2.1.340")
        private val CLAUDE_CODE_ALONE = listOf(CLAUDE_CODE)

        /** The user's agent of [DEMO], which can be removed. */
        const val DEMO_USER_AGENT = "user-grok"

        /** Claude Code the default, two more installed and the user's own; seven not installed, behind «Mostrar 7 más». */
        val DEMO: List<CatalogAgent> = listOf(
            CLAUDE_CODE,
            agent(
                "codex", "Codex", AgentProvider.Codex, installed = true, version = "0.176.0",
                models = listOf(PlanModelOption("gpt-5", "GPT-5"), PlanModelOption("gpt-5-mini", "GPT-5 mini")),
                efforts = listOf(PlanModelOption("low", "Low"), PlanModelOption("medium", "Medium"), PlanModelOption("high", "High")),
            ),
            agent("opencode", "OpenCode", AgentProvider.Opencode, installed = true),
            agent(DEMO_USER_AGENT, "Grok", installed = true, origin = AgentOrigin.User, command = "grok"),
            agent("gemini", "Gemini CLI").copy(installUrl = "https://github.com/google-gemini/gemini-cli"),
            agent("goose", "Goose"),
            agent("kimi", "Kimi CLI"),
            agent("qwen", "Qwen Code"),
            agent("vibe", "Mistral Vibe"),
            agent("cline", "Cline"),
        )

        private fun settingsOf(agents: List<CatalogAgent>) = AgentSettings(
            sessionAgent = "claude_code",
            planAgent = "claude_code",
            coAuthorship = true,
            restoreSessions = true,
            startOnUse = true,
            agents = agents.map { AgentConfig(id = it.id, newSession = true, plans = it.installed) },
        )
    }
}
