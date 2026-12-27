// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import kotlinx.serialization.Serializable

/** The screens, as type-safe Navigation Compose routes. */
@Serializable
data object SessionsRoute

/** The first run's welcome, before pairing ([ai.koecode.android.settings.OnboardingStep]). */
@Serializable
data object WelcomeRoute

@Serializable
data object OnboardingAlertsRoute

/** The first run's last page, after the voice test: the engine paired and the voice test's state. */
@Serializable
data object OnboardingDoneRoute

/** Pairing, by QR or PIN. [link] is the koecode://pair?… link that opened it, if any (see [AppLink]). */
@Serializable
data class PairingRoute(val link: String? = null, val repairId: String? = null)

/** Settings: its list of sections on a phone, and its first section, Connection, on a wide window ([SettingsSection]). */
@Serializable
data object SettingsRoute

@Serializable
data object EnginesRoute

/** Settings › General. */
@Serializable
data object GeneralRoute

/**
 * Settings › Agentes: the agents of an engine and their settings, kept in the engine. [engineId]: the engine it opens
 * on («Más agentes…» of «Nueva sesión»); null, the page's own choice.
 */
@Serializable
data class AgentsSettingsRoute(val engineId: String? = null)

@Serializable
data object McpSettingsRoute

/** «What Koe did» of engine [engineId]: from Koe's band, Koe's chat and «Te necesitan». */
@Serializable
data class KoeLogRoute(val engineId: String)

/** Settings › Conversation: the voice settings. */
@Serializable
data object VoiceSettingsRoute

/**
 * The voice test: from Settings › Conversation, or in the onboarding, after the first
 * pairing ([onboarding]: «Saltar» and «Siguiente» take the user on to the first run's last page).
 */
@Serializable
data class VoiceTestRoute(val onboarding: Boolean = false)

/** Settings › Notificaciones: when to notify, the sound and a test. */
@Serializable
data object NotificationSettingsRoute

/**
 * Settings › Account: the KoeCode account and its Pro. [settings]: opened as a section of Settings, and not on the way
 * of another screen (pairing a second engine, an engine that needs Pro).
 */
@Serializable
data class AccountRoute(val settings: Boolean = false)

/** Settings › Acerca de: the version and build, and Licencias. */
@Serializable
data object AboutRoute

/** The guide: its pages. [settings]: opened as a section of Settings, and not from the empty home. */
@Serializable
data class GuideRoute(val settings: Boolean = false)

/** One page of the guide, by its id ([ai.koecode.android.feature.guide.GuidePage]). */
@Serializable
data class GuidePageRoute(val pageId: String)

/**
 * What's new: after an update, the [versions] not seen yet (comma-separated, newest first) with «Continue»;
 * from Settings ([settings]) or the guide (empty [versions]), the current version's notes.
 */
@Serializable
data class WhatsNewRoute(val versions: String = "", val settings: Boolean = false)

/** Settings › Acerca de › Licencias: KoeCode's license and the third-party software. */
@Serializable
data object LicensesRoute

/** One license in full, by its component's id in the catalog (`assets/licenses/catalog.json`). */
@Serializable
data class LicenseTextRoute(val componentId: String)

/** A paired engine's detail (Settings › Connection), by its id in the registry. */
@Serializable
data class EngineDetailRoute(val engineId: String, val requestUnpair: Boolean = false)

/**
 * A session's chat, by the engine it lives on and its id there; opened from the list, also the project open in
 * it ([projectId]) or «Te necesitan» ([fromInbox]): the sessions its pager swipes through ([ai.koecode.android.feature.chat.ChatScope]).
 */
@Serializable
data class ChatRoute(
    val engineId: String,
    val sessionId: String,
    val projectId: String? = null,
    val fromInbox: Boolean = false,
)

/** The project's tasks, as the session [sessionId] of engine [engineId] sees them. */
@Serializable
data class TasksRoute(val engineId: String, val sessionId: String)

/** The repository of the session [sessionId]'s folder on engine [engineId]. */
@Serializable
data class GitRoute(val engineId: String, val sessionId: String)

/**
 * A folder or a file of the session [sessionId]'s folder on engine [engineId]: one
 * route per folder opened, so Back goes up through them. [path] is absolute; null is the session's folder.
 * [file]: tapped as a file, it opens in the viewer (and as a folder if the engine says it is one).
 */
@Serializable
data class FilesRoute(val engineId: String, val sessionId: String, val path: String? = null, val file: Boolean = false, val line: Int? = null)

/**
 * The knowledge base on engine [engineId]: the project [projectId]'s entries and
 * the global ones (only the global ones without a project), and the search.
 */
@Serializable
data class KnowledgeRoute(val engineId: String, val projectId: String? = null)

/**
 * A knowledge entry, read: [entryId] in its scope ([scope], the wire's `global` or `project`, and
 * [projectId] for a project's).
 */
@Serializable
data class KnowledgeEntryRoute(val engineId: String, val scope: String, val projectId: String?, val entryId: String)

/**
 * The editor of a knowledge entry in its scope (as [KnowledgeEntryRoute]): entry [entryId], or a new one of
 * [kind] (the wire's `procedure` or `note`) when it is null.
 */
@Serializable
data class KnowledgeEditorRoute(val engineId: String, val scope: String, val projectId: String?, val entryId: String? = null, val kind: String = "procedure")

/** The processes of project [projectId] on engine [engineId]. */
@Serializable
data class ProcessesRoute(val engineId: String, val projectId: String)

/** The process [processId] of project [projectId] on engine [engineId], with its terminal. */
@Serializable
data class ProcessRoute(val engineId: String, val projectId: String, val processId: String)

/**
 * The web view of the session [sessionId] on engine [engineId]: the page its agent
 * opened with `webview.open`, kept in [ai.koecode.android.web.WebPages].
 */
@Serializable
data class WebViewRoute(val engineId: String, val sessionId: String)

/** A project's plan, to read and decide. */
@Serializable
data class PlanRoute(val engineId: String, val projectId: String, val planId: String)
