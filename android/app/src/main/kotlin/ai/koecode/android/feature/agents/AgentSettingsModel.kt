// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.agents

import ai.koecode.android.feature.sessions.AgentChoice
import ai.koecode.android.feature.sessions.AgentStatus
import ai.koecode.koewire.AgentConfig
import ai.koecode.koewire.AgentConfigUpdate
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentSettingsField
import ai.koecode.koewire.AgentsAddParams
import ai.koecode.koewire.AgentsUpdateSettingsParams
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.PlanModelOption

/*
 * Settings › Agentes, as pure functions of the engine's catalogue (`agents.list`) and settings (`agents.settings`):
 * what the page shows and what each control sends. Nothing here is kept on the device: every value is the engine's.
 */

// --- The page ------------------------------------------------------------------------------------------

/** One agent as the page shows it: its catalogue entry and its configuration. */
data class AgentEntry(
    val agent: CatalogAgent,
    /** Its configuration; null while the engine has not given the settings, or for an agent it has none of. */
    val config: AgentConfig?,
    /** Its icon and status, as «Nueva sesión» shows them. */
    val choice: AgentChoice,
    /** The default agent of new sessions. */
    val sessionDefault: Boolean,
    /** The default agent of plans. */
    val planDefault: Boolean,
) {
    val id: String get() = agent.id

    /** Added by the user (`origin: user`): its page shows its command and «Quitar agente». */
    val userAdded: Boolean get() = agent.origin == AgentOrigin.User

    /** Shown in «Nueva sesión» (the default when the engine has no configuration for it). */
    val shownInNewSession: Boolean get() = config?.newSession != false

    companion object {
        fun of(agent: CatalogAgent, settings: AgentSettings?) = AgentEntry(
            agent = agent,
            config = settings?.agents?.firstOrNull { it.id == agent.id },
            choice = AgentChoice.of(agent),
            sessionDefault = settings?.sessionAgent == agent.id,
            planDefault = settings?.planAgent == agent.id,
        )

        /** The entry of agent [id], or null when the catalogue no longer has it. */
        fun of(catalog: List<CatalogAgent>?, settings: AgentSettings?, id: String): AgentEntry? =
            catalog?.firstOrNull { it.id == id }?.let { of(it, settings) }
    }
}

/** Keep catalogue order within each group, regardless of which agent is the default. */
data class AgentsPage(
    val detected: List<AgentEntry>,
    val more: List<AgentEntry>,
) {
    companion object {
        fun of(catalog: List<CatalogAgent>?, settings: AgentSettings?): AgentsPage {
            val entries = catalog.orEmpty().map { AgentEntry.of(it, settings) }
            val (available, other) = entries.partition { it.choice.canCreate }
            return AgentsPage(available, other)
        }
    }
}

// --- Modes and models ----------------------------------------------------------------------------------

/** One mode of the mode field. [offered] false: saved, but the agent no longer offers it («No disponible»). */
data class ModeChoice(val mode: PermissionMode, val offered: Boolean = true)

/** The mode the field shows: the saved one (even when no longer offered), else the one in force. */
fun AgentEntry.chosenMode(): PermissionMode? = config?.permissionMode ?: config?.effectivePermissionMode ?: agent.defaultPermissionMode

/**
 * The modes of the mode field: the catalogue's, in its order, with none of the app's own; the saved one at the end when
 * the agent no longer offers it. Empty: the agent takes no mode, and the field is not shown.
 */
fun AgentEntry.modeChoices(): List<ModeChoice> {
    val offered = agent.permissionModes.orEmpty()
    if (offered.isEmpty()) return emptyList()
    val saved = config?.permissionMode
    return offered.map { ModeChoice(it) } + listOfNotNull(saved?.takeIf { it !in offered }?.let { ModeChoice(it, offered = false) })
}

/**
 * One choice of the model or effort field: [value] null is the agent's own default. [offered] false: saved, no longer
 * offered.
 */
data class ModelChoice(val value: String?, val option: PlanModelOption? = null, val offered: Boolean = true)

/** The model the field shows: the saved one, or null («El del agente»). */
fun AgentEntry.chosenModel(): String? = config?.model

/**
 * The models of the model field: «El del agente» and the models the engine announces, with the saved one at the end
 * when no longer offered. Empty when the agent announces none (and none is saved): no field.
 */
fun AgentEntry.modelChoices(): List<ModelChoice> {
    val models = agent.models.orEmpty()
    val saved = config?.model
    if (models.isEmpty() && saved == null) return emptyList()
    val stale = saved?.takeIf { value -> models.none { it.value == value } }?.let { ModelChoice(it, offered = false) }
    return listOf(ModelChoice(null)) + models.map { ModelChoice(it.value, it) } + listOfNotNull(stale)
}

// --- Effort --------------------------------------------------------------------------------------------

/**
 * The effort the field shows: the saved one while the agent offers it, else null («Agent's default»), as the engine
 * runs it. Without the agent's configuration, the catalogue's effort in force.
 */
fun AgentEntry.chosenEffort(): String? {
    val offered = agent.efforts.orEmpty()
    val saved = if (config != null) config.effort else agent.defaultEffort
    return saved?.takeIf { value -> offered.any { it.value == value } }
}

/**
 * The effort field lists the agent's default and the catalogue's `efforts`, in order. Empty, and no field, when the
 * agent lists none.
 */
fun AgentEntry.effortChoices(): List<ModelChoice> {
    val efforts = agent.efforts.orEmpty()
    if (efforts.isEmpty()) return emptyList()
    return listOf(ModelChoice(null)) + efforts.map { ModelChoice(it.value, it) }
}

// --- Switches ------------------------------------------------------------------------------------------

/** Why a switch of the agent page cannot be changed. */
enum class SwitchLock {
    /** The default agent of sessions stays in «Nueva sesión»: choose another first. */
    SessionDefault,

    /** The default agent of plans stays in plans: choose another first. */
    PlanDefault,

    /** The agent cannot run unattended: plans never run it. */
    NoPlans,
}

/** «Mostrar en Nueva sesión» of the default agent of sessions cannot be turned off; null when it can. */
fun AgentEntry.newSessionLock(): SwitchLock? = SwitchLock.SessionDefault.takeIf { sessionDefault && config?.newSession != false }

/**
 * «Usar en planes»: an agent that cannot run unattended has it always off, without the user choosing it (the engine
 * gives no other sign of it); the default agent of plans cannot leave them. Null when it can change.
 */
fun AgentEntry.plansLock(): SwitchLock? {
    val config = config
    if (config != null && !config.plans && config.plansSaved != true) return SwitchLock.NoPlans
    return SwitchLock.PlanDefault.takeIf { planDefault && config?.plans != false }
}

// --- Common values -------------------------------------------------------------------------------------

/** Installed, but the engine cannot run it (its CLI is too old): nothing starts on it, so it is not offered as a default. */
private val AgentEntry.blocked: Boolean get() = choice.status == AgentStatus.Unavailable

/** The agents «Agente por defecto de sesiones» offers: those that run and show in «Nueva sesión»; the current one always. */
fun sessionAgentChoices(catalog: List<CatalogAgent>?, settings: AgentSettings?): List<AgentEntry> =
    catalog.orEmpty().map { AgentEntry.of(it, settings) }.filter { it.sessionDefault || (it.enabledForNewSession && !it.blocked) }

/** The agents «Agente por defecto de planes» offers: those plans may run (`plans`); the current one always. */
fun planAgentChoices(catalog: List<CatalogAgent>?, settings: AgentSettings?): List<AgentEntry> =
    catalog.orEmpty().map { AgentEntry.of(it, settings) }.filter { it.planDefault || (it.config?.plans == true && !it.blocked) }

// --- «Nueva sesión» ------------------------------------------------------------------------------------

/** Enabled for «Nueva sesión»: installed and shown in it. With one, the form has no agent picker (the owner's rule). */
val AgentEntry.enabledForNewSession: Boolean get() = agent.installed && shownInNewSession

/**
 * The agents «Nueva sesión» lists: the installed ones, without those hidden from it (`AgentConfig.new_session`; without
 * settings, none is hidden). The rest are in Settings › Agentes, with how to
 * install them, which the form's «Más agentes…» opens.
 */
fun newSessionAgents(catalog: List<CatalogAgent>, settings: AgentSettings?): List<AgentEntry> =
    catalog.map { AgentEntry.of(it, settings) }.filter { it.agent.installed && (settings == null || it.shownInNewSession) }

// --- «Añadir agente» -----------------------------------------------------------------------------------

/** A command line split into the executable and its arguments. */
data class SplitCommand(val command: String, val args: List<String>)

/**
 * [line] split by spaces, with single and double quotes keeping an argument whole and dropped; nothing is expanded
 * (variables, `~`, wildcards): the engine gets what was written. Null for an empty line.
 */
fun splitCommand(line: String): SplitCommand? {
    val words = mutableListOf<String>()
    val word = StringBuilder()
    var inWord = false
    var quote: Char? = null
    for (char in line) {
        when {
            quote != null -> if (char == quote) quote = null else word.append(char)
            char == '"' || char == '\'' -> {
                quote = char
                inWord = true
            }
            char.isWhitespace() -> {
                if (inWord) words += word.toString()
                word.clear()
                inWord = false
            }
            else -> {
                word.append(char)
                inWord = true
            }
        }
    }
    if (inWord) words += word.toString()
    val command = words.firstOrNull()?.takeIf { it.isNotEmpty() } ?: return null
    return SplitCommand(command, words.drop(1))
}

/** The `agents.add` params of the form, or null while the name or the command is empty (nothing is sent). */
fun addAgentParams(name: String, line: String): AgentsAddParams? {
    val trimmed = name.trim()
    val split = splitCommand(line) ?: return null
    if (trimmed.isEmpty()) return null
    return AgentsAddParams(name = trimmed, command = split.command, args = split.args.ifEmpty { null })
}

// --- The writes ----------------------------------------------------------------------------------------

/** A change of one agent's value. */
sealed interface AgentChange {
    /** The control it belongs to, for its value in flight. */
    val field: AgentSettingsField

    data class Mode(val mode: PermissionMode) : AgentChange {
        override val field get() = AgentSettingsField.PermissionMode
    }

    /** [model] null: «El del agente» (back to the default). */
    data class Model(val model: String?) : AgentChange {
        override val field get() = AgentSettingsField.Model
    }

    /** [effort] null: «Agent's default» (back to the default). */
    data class Effort(val effort: String?) : AgentChange {
        override val field get() = AgentSettingsField.Effort
    }

    data class NewSession(val shown: Boolean) : AgentChange {
        override val field get() = AgentSettingsField.NewSession
    }

    data class Plans(val allowed: Boolean) : AgentChange {
        override val field get() = AgentSettingsField.Plans
    }

    /**
     * The `agents.update_settings` of this change for agent [id]: a null model or effort goes back to the default
     * (`reset`).
     */
    fun params(id: String): AgentsUpdateSettingsParams {
        val update = when (this) {
            is Mode -> AgentConfigUpdate(id = id, permissionMode = mode)
            is Model -> model?.let { AgentConfigUpdate(id = id, model = it) } ?: AgentConfigUpdate(id = id, reset = listOf(field))
            is Effort -> effort?.let { AgentConfigUpdate(id = id, effort = it) } ?: AgentConfigUpdate(id = id, reset = listOf(field))
            is NewSession -> AgentConfigUpdate(id = id, newSession = shown)
            is Plans -> AgentConfigUpdate(id = id, plans = allowed)
        }
        return AgentsUpdateSettingsParams(agents = listOf(update))
    }
}

/** A change of a common value. */
sealed interface CommonChange {
    val field: AgentSettingsField

    data class SessionAgent(val id: String) : CommonChange {
        override val field get() = AgentSettingsField.SessionAgent
    }

    data class PlanAgent(val id: String) : CommonChange {
        override val field get() = AgentSettingsField.PlanAgent
    }

    data class RestoreSessions(val on: Boolean) : CommonChange {
        override val field get() = AgentSettingsField.RestoreSessions
    }

    data class StartOnUse(val on: Boolean) : CommonChange {
        override val field get() = AgentSettingsField.StartOnUse
    }

    data class CoAuthorship(val kept: Boolean) : CommonChange {
        override val field get() = AgentSettingsField.CoAuthorship
    }

    fun params(): AgentsUpdateSettingsParams = when (this) {
        is SessionAgent -> AgentsUpdateSettingsParams(sessionAgent = id)
        is PlanAgent -> AgentsUpdateSettingsParams(planAgent = id)
        is RestoreSessions -> AgentsUpdateSettingsParams(restoreSessions = on)
        is StartOnUse -> AgentsUpdateSettingsParams(startOnUse = on)
        is CoAuthorship -> AgentsUpdateSettingsParams(coAuthorship = kept)
    }
}

/** The control a write belongs to: a common value ([agentId] null), or one value of an agent. */
data class SettingKey(val field: AgentSettingsField, val agentId: String? = null)

internal fun List<PlanModelOption>.modelName(value: String): String =
    firstOrNull { it.value == value }?.displayName ?: value

internal fun List<CatalogAgent>?.modelName(id: String?, value: String): String =
    this?.firstOrNull { it.id == id }?.models.orEmpty().modelName(value)
