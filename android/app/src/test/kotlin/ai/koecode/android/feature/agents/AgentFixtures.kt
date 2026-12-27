// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.agents

import ai.koecode.koewire.AgentConfig
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.PlanModelOption

/**
 * The test engine's agents: Claude Code, Codex (with models), OpenCode, «Fake ACP» (an agent this
 * app does not know, with a mode it does not know either), Gemini CLI not installed and a user's agent signed out.
 */
object AgentFixtures {
    fun agent(
        id: String,
        name: String,
        provider: AgentProvider = AgentProvider.Acp,
        installed: Boolean = true,
        login: AgentLogin = AgentLogin.Ok,
        origin: AgentOrigin = AgentOrigin.Included,
        modes: List<PermissionMode>? = null,
        defaultMode: PermissionMode? = null,
        models: List<PlanModelOption>? = null,
        efforts: List<PlanModelOption>? = null,
        defaultEffort: String? = null,
        preview: Boolean? = null,
        command: String? = null,
        args: List<String>? = null,
    ) = CatalogAgent(
        id = id,
        name = name,
        provider = provider,
        origin = origin,
        installed = installed,
        login = login,
        preview = preview,
        command = command,
        args = args,
        permissionModes = modes,
        defaultPermissionMode = defaultMode,
        models = models,
        efforts = efforts,
        defaultEffort = defaultEffort,
    )

    val claude = agent(
        "claude_code", "Claude Code", AgentProvider.ClaudeCode,
        modes = listOf(PermissionMode.Default, PermissionMode.AcceptEdits, PermissionMode.Plan, PermissionMode.BypassPermissions),
    )
    val codex = agent(
        "codex", "Codex", AgentProvider.Codex,
        modes = listOf(PermissionMode.Plan, PermissionMode.AutoMode, PermissionMode.BypassPermissions),
        defaultMode = PermissionMode.AutoMode,
        models = listOf(PlanModelOption("gpt-5", "GPT-5"), PlanModelOption("gpt-5-mini", "GPT-5 mini")),
        efforts = listOf(PlanModelOption("low", "Low"), PlanModelOption("medium", "Medium"), PlanModelOption("high", "High")),
    )
    val opencode = agent("opencode", "OpenCode", AgentProvider.Opencode, modes = listOf(PermissionMode.Default, PermissionMode.AutoMode))
    val fakeAcp = agent("fake-acp", "Fake ACP", modes = listOf(PermissionMode.Default, PermissionMode.Unknown("yolo")), preview = true)
    val gemini = agent("gemini", "Gemini CLI", installed = false)
    val grok = agent("user-grok", "Grok", login = AgentLogin.Required, origin = AgentOrigin.User, command = "grok", args = listOf("--acp"))

    val catalog = listOf(claude, codex, opencode, fakeAcp, gemini, grok)

    fun config(
        id: String,
        newSession: Boolean = true,
        plans: Boolean = true,
        plansSaved: Boolean? = null,
        mode: PermissionMode? = null,
        model: String? = null,
        effort: String? = null,
    ) = AgentConfig(id = id, permissionMode = mode, model = model, effort = effort, effectiveEffort = effort, newSession = newSession, plans = plans, plansSaved = plansSaved)

    /** Claude Code the default of sessions and plans; Gemini never in plans. */
    val settings = AgentSettings(
        sessionAgent = "claude_code",
        planAgent = "claude_code",
        coAuthorship = true,
        agents = listOf(
            config("claude_code"),
            config("codex"),
            config("opencode"),
            config("fake-acp"),
            config("gemini", plans = false),
            config("user-grok"),
        ),
    )
}
