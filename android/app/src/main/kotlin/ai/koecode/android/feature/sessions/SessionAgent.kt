// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionKind
import androidx.annotation.StringRes

/*
 * The agent of an existing session, as the app names and treats it. What is Claude Code's alone is decided by the
 * session's `provider_capabilities` or by an explicit `claude_code`, never by «it is not OpenCode»: an agent the app
 * does not know is never taken as Claude Code.
 */

/** Whether this session runs Claude Code: its provider says so. Any other provider, known or not, is not. */
val Session.isClaudeCode: Boolean
    get() = kind == SessionKind.Agent && provider == AgentProvider.ClaudeCode

/** Whether this session's agent has a terminal of its own (`agent_terminal`). */
val Session.hasAgentTerminal: Boolean
    get() = kind == SessionKind.Agent && ProviderCapability.AgentTerminal in providerCapabilities.orEmpty()

/** The id of this session's agent: the catalogue's (`Session.agent`) for an ACP agent, else its provider; null for a shell. */
val Session.agentId: String?
    get() = when {
        kind != SessionKind.Agent -> null
        isClaudeCode -> AgentProvider.ClaudeCode.rawValue
        else -> agent ?: provider?.rawValue
    }

/**
 * How a session's agent is shown: by the engine's [name] (the catalogue's, or the raw id when the engine no longer
 * announces it; never translated), or by the app's own name [nameRes] of a native agent the catalogue does not name.
 */
data class SessionAgent(
    val id: String,
    val name: String? = null,
    @StringRes val nameRes: Int? = null,
    val icon: AgentIcon,
) {
    companion object {
        /** [session]'s agent, named by [catalog]'s entry when it has one; null for a shell. */
        fun of(session: Session, catalog: List<CatalogAgent>?): SessionAgent? {
            val id = session.agentId ?: return null
            return named(id, catalog, native = session.provider != AgentProvider.Acp)
        }

        /**
         * The agent of catalogue id [id], named by [catalog]'s entry when it has one, else by the app's own name of a
         * [native] agent, else by its id.
         */
        fun named(id: String, catalog: List<CatalogAgent>?, native: Boolean = true): SessionAgent {
            val icon = AgentIcon.of(id)
            catalog?.firstOrNull { it.id == id }?.name?.takeIf { it.isNotBlank() }?.let { return SessionAgent(id, name = it, icon = icon) }
            val own = if (native) nativeName(id) else null
            return if (own != null) SessionAgent(id, nameRes = own, icon = icon) else SessionAgent(id, name = id, icon = icon)
        }

        /**
         * The agent a list row or a chat header names: any but Claude Code, the default, which they leave unnamed
         * as before. Null for Claude Code and for a shell.
         */
        fun shown(session: Session, catalog: List<CatalogAgent>?): SessionAgent? =
            if (session.isClaudeCode) null else of(session, catalog)

        @StringRes
        private fun nativeName(id: String): Int? = when (id) {
            AgentProvider.ClaudeCode.rawValue -> R.string.claude_code
            AgentProvider.Codex.rawValue -> R.string.provider_codex
            AgentProvider.Opencode.rawValue -> R.string.provider_opencode
            else -> null
        }
    }
}
