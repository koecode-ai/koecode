// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.feature.agents.enabledForNewSession
import ai.koecode.android.feature.agents.newSessionAgents
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.Text
import ai.koecode.state.EngineView
import androidx.annotation.DrawableRes

/** Where an agent of the catalogue stands: only an [Available] one can start a session. */
enum class AgentStatus {
    Available,

    /** Its CLI is not on the engine's computer. */
    NotInstalled,

    /** Installed, but the engine cannot run it now (too old…): the engine says why. */
    Unavailable,

    /** Installed, but not signed in: the user signs in with its own command on the engine's computer. */
    SignedOut,
}

/**
 * The icon of an agent ([AgentIconView]), by its catalogue id: the icon of the common source (assets/agents) generated
 * for that id ([AgentIconResources]), else the generic one, which an agent without an icon of its own (a user's ACP
 * agent, one the app does not know) draws.
 */
data class AgentIcon(val id: String) {
    /** The drawable that shows it: its own, or the generic one. Its dark variant is in drawable-night. */
    @get:DrawableRes
    val drawable: Int get() = AgentIconResources.of(id)

    companion object {
        /** The icon of the catalogue id (or provider) [id]. */
        fun of(id: String): AgentIcon = AgentIcon(id)
    }
}

/** An agent of the engine's catalogue, as «Nueva sesión» lists it: its id is sent untouched in `session.create`. */
data class AgentChoice(
    val id: String,
    /** The engine's name for it, never translated. */
    val name: String,
    val icon: AgentIcon,
    val status: AgentStatus,
    /** Why the engine cannot run it ([AgentStatus.Unavailable]), in the engine's words. */
    val reason: Text? = null,
) {
    val canCreate: Boolean get() = status == AgentStatus.Available

    companion object {
        fun of(agent: CatalogAgent) = AgentChoice(
            id = agent.id,
            name = agent.name,
            icon = AgentIcon.of(agent.id),
            status = when {
                !agent.installed -> AgentStatus.NotInstalled
                agent.unavailable != null -> AgentStatus.Unavailable
                // Unknown sign-in state (`unchecked`): it can be chosen, with no mark.
                agent.login == AgentLogin.Required -> AgentStatus.SignedOut
                else -> AgentStatus.Available
            },
            reason = agent.unavailable,
        )
    }
}

/** The agent a new session starts on when the user chooses none: the engine's to say (`agents.starting`), never worked out here. */
sealed interface StartingAgent {
    /** Its catalogue id; null when there is none to name. */
    val id: String? get() = null

    data class Agent(override val id: String) : StartingAgent

    /** None can run: the engine refuses a session that names none. */
    data object None : StartingAgent

    companion object {
        /** What the engine said: [agent], or none. */
        fun of(agent: String?): StartingAgent = agent?.let(::Agent) ?: None
    }
}

/** The agents «Nueva sesión» offers on one engine. */
sealed interface AgentOptions {
    /** The catalogue is being asked for: nothing can be created until it comes. */
    data object Loading : AgentOptions

    /**
     * The agents of the engine's catalogue «Nueva sesión» lists ([newSessionAgents]: installed, and not hidden from it),
     * in its order. [starting] is the one the engine says a session starts on. [picker] false: one agent enabled (or
     * none), so the form has no agent picker. [hidden]: the installed ones hidden from «Nueva sesión», which only a
     * session that starts on one of them brings back ([startingOn]).
     */
    data class Catalog(
        val agents: List<AgentChoice>,
        val starting: StartingAgent,
        val picker: Boolean = true,
        val hidden: List<AgentChoice> = emptyList(),
    ) : AgentOptions {
        /**
         * These options for a session that starts on [starting]. A hidden one is listed after the rest, and so is
         * [picked], one that the user already took by hand.
         */
        fun startingOn(starting: StartingAgent, picked: String? = null): Catalog {
            val back = hidden.filter { it.id == starting.id || it.id == picked }
            return copy(
                agents = agents + back,
                starting = starting,
                // The only one there is, when the engine would not start on it by itself, is something to choose.
                picker = picker || back.isNotEmpty() || (starting == StartingAgent.None && agents.isNotEmpty()),
                hidden = hidden - back.toSet(),
            )
        }

        /**
         * The agent to show when the user had chosen [chosen] (null: none yet): the same one while the catalogue still
         * lists it, even if it can no longer run (the dialog says why and does not create); else the one the engine
         * starts on; null when it starts on none.
         */
        fun kept(chosen: String?): AgentChoice? = agents.firstOrNull { it.id == chosen } ?: agents.firstOrNull { it.id == starting.id }
    }

    companion object {
        /**
         * What [engine] offers, once its catalogue, its agent settings and the agent it starts a session on are loaded.
         */
        fun of(engine: EngineView): AgentOptions {
            val catalog = engine.state.agentCatalog ?: return Loading
            val starting = engine.state.startingAgents ?: return Loading
            val settings = engine.state.agentSettings ?: return Loading
            return of(catalog, settings, StartingAgent.of(starting.said.agent))
        }

        /** The options of [catalog] with [settings] (the rule Settings › Agentes shares: [newSessionAgents]). */
        fun of(catalog: List<CatalogAgent>, settings: AgentSettings, starting: StartingAgent): Catalog {
            val shown = newSessionAgents(catalog, settings)
            val enabled = shown.filter { it.enabledForNewSession }
            val listed = shown.map { it.choice }
            val hidden = newSessionAgents(catalog, null).map { it.choice }.filter { agent -> listed.none { it.id == agent.id } }
            return Catalog(listed, starting, picker = enabled.size > 1, hidden = hidden)
        }
    }
}

/**
 * What creating a session with [chosen] among [options] sends as `agent`: the catalogue's id of the one the user chose,
 * or null, which leaves it to the engine: the agent it starts on is the one the form shows. [Blocked] when nothing can
 * be created: the catalogue is loading, the agent cannot run, or the engine has none to start on.
 */
sealed interface AgentPick {
    data class Ready(val agent: String?) : AgentPick

    data object Blocked : AgentPick

    companion object {
        fun of(options: AgentOptions, chosen: String?): AgentPick = when (options) {
            AgentOptions.Loading -> Blocked
            is AgentOptions.Catalog -> {
                val kept = options.kept(chosen)
                when {
                    kept == null || !kept.canCreate -> Blocked
                    else -> Ready(kept.id.takeIf { it == chosen })
                }
            }
        }
    }
}
