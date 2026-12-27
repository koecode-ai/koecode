// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import java.net.URI
import java.net.URISyntaxException
import java.net.URLDecoder
import java.net.URLEncoder

/**
 * The links the app opens (AndroidManifest.xml):
 * - `koecode://pair?…`: pairing, with the whole link kept for the pairing screen to read;
 * - `koecode://session/<engineId>/<sessionId>`: a session's chat (ids percent-encoded if needed);
 * - `koecode://web/<engineId>/<sessionId>`: a session's web view (what `webview.open` opens);
 * - `koecode://files/<engineId>/<sessionId>?path=<path>`: a file of a session in its Files (what `editor.open_file`
 *   opens);
 * - `koecode://plan/<engineId>/<projectId>/<planId>`: a project's plan (what a plan's alert opens);
 * - `koecode://escalation/<engineId>/<decisionId>`: one of Koe's escalations, in its sheet over the list (what an
 *   escalation's alert opens);
 * - `koecode://waiting`: the waiting list (the summary of the alerts);
 * - `koecode://sessions`: the list of sessions (what an alert opens when it names nothing the app can open).
 *
 * Parsed here, not with Navigation's deep links, because pairing needs the full link with whatever query it carries.
 */
sealed interface AppLink {
    /** Where the link leads, as a navigation route. */
    val route: Any

    /** The link itself, as [parse] reads it. */
    val uri: String

    data class Pair(override val uri: String) : AppLink {
        override val route: Any get() = PairingRoute(link = uri)
    }

    data class Session(val engineId: String, val sessionId: String) : AppLink {
        override val route: Any get() = ChatRoute(engineId = engineId, sessionId = sessionId)

        /** The link itself, `koecode://session/<engineId>/<sessionId>` (what a notification's «Abrir» opens). */
        override val uri: String get() = sessionUri("session", engineId, sessionId)
    }

    data class Web(val engineId: String, val sessionId: String) : AppLink {
        override val route: Any get() = WebViewRoute(engineId = engineId, sessionId = sessionId)

        /** The link itself, `koecode://web/<engineId>/<sessionId>`. */
        override val uri: String get() = sessionUri("web", engineId, sessionId)
    }

    /** A file of a session, [path] absolute on the engine's computer, in the session's Files viewer. */
    data class Files(val engineId: String, val sessionId: String, val path: String) : AppLink {
        override val route: Any get() = FilesRoute(engineId = engineId, sessionId = sessionId, path = path, file = true)

        override val uri: String get() = sessionUri("files", engineId, sessionId) + "?path=" + encode(path)
    }

    data class Plan(val engineId: String, val projectId: String, val planId: String) : AppLink {
        override val route: Any get() = PlanRoute(engineId = engineId, projectId = projectId, planId = planId)

        override val uri: String get() = "$SCHEME://plan/${encode(engineId)}/${encode(projectId)}/${encode(planId)}"
    }

    /** An escalation of Koe: the list, with the escalation's sheet open over it once the engine's list has it. */
    data class Escalation(val engineId: String, val decisionId: String) : AppLink {
        override val route: Any get() = SessionsRoute

        override val uri: String get() = sessionUri("escalation", engineId, decisionId)
    }

    data object Waiting : AppLink {
        override val route: Any get() = SessionsRoute
        override val uri: String get() = "$SCHEME://waiting"
    }

    data object Sessions : AppLink {
        override val route: Any get() = SessionsRoute

        override val uri: String get() = "$SCHEME://sessions"
    }

    companion object {
        const val SCHEME = "koecode"

        /** The link [uri] stands for, or null when it is not one of the app's links. */
        fun parse(uri: String): AppLink? {
            val parsed = try {
                URI(uri)
            } catch (_: URISyntaxException) {
                return null
            }
            if (!parsed.scheme.equals(SCHEME, ignoreCase = true)) return null
            return when (parsed.host?.lowercase()) {
                "pair" -> Pair(uri)
                "session" -> parsed.sessionIds()?.let { (engineId, sessionId) -> Session(engineId, sessionId) }
                "web" -> parsed.sessionIds()?.let { (engineId, sessionId) -> Web(engineId, sessionId) }
                "files" -> parsed.sessionIds()?.let { (engineId, sessionId) ->
                    parsed.query("path")?.let { path -> Files(engineId, sessionId, path) }
                }
                "escalation" -> parsed.sessionIds()?.let { (engineId, decisionId) -> Escalation(engineId, decisionId) }
                "plan" -> parsed.segments().takeIf { it.size == 3 && it.none(String::isBlank) }?.let { Plan(it[0], it[1], it[2]) }
                "waiting" -> Waiting
                "sessions" -> Sessions
                else -> null
            }
        }

        /** `koecode://<host>/<engineId>/<id>`, each id percent-encoded. */
        private fun sessionUri(host: String, engineId: String, sessionId: String): String =
            "$SCHEME://$host/${encode(engineId)}/${encode(sessionId)}"

        /** The decoded value of the query's [name], null when it has none or an empty one. */
        private fun URI.query(name: String): String? = (rawQuery ?: "").split('&')
            .firstOrNull { it.substringBefore('=') == name }
            ?.substringAfter('=', "")?.let(::decode)?.takeIf(String::isNotEmpty)

        /** The decoded segments of the link's path. */
        private fun URI.segments(): List<String> = (rawPath ?: "").split('/').filter { it.isNotEmpty() }.map(::decode)

        /** The two ids of a `<host>/<engineId>/<id>` link; null when it has not exactly two. */
        private fun URI.sessionIds(): kotlin.Pair<String, String>? {
            val segments = segments()
            return if (segments.size == 2 && segments.none { it.isBlank() }) segments[0] to segments[1] else null
        }

        // Percent-encoding of a path segment: a space is %20, never '+'.
        private fun encode(segment: String): String = URLEncoder.encode(segment, "UTF-8").replace("+", "%20")

        // Percent-decoding of a path segment: a '+' is a plus here, not a space.
        private fun decode(segment: String): String =
            URLDecoder.decode(segment.replace("+", "%2B"), "UTF-8")
    }
}

/**
 * Opens this link: the list is under every screen, so [AppLink.Sessions] and [AppLink.Escalation] go back to it
 * ([backToList], false when it is not in the stack) rather than [open] another copy on top; an escalation then opens
 * its sheet over the list ([openEscalation]), as a tap on it in «Lo que te espera» does.
 */
fun AppLink.follow(backToList: () -> Boolean, open: (Any) -> Unit, openEscalation: (engineId: String, decisionId: String) -> Unit, openWaiting: () -> Unit = {}) {
    val toList = this is AppLink.Waiting || this is AppLink.Sessions || this is AppLink.Escalation
    if (!toList || !backToList()) open(route)
    if (this is AppLink.Waiting) openWaiting()
    if (this is AppLink.Escalation) openEscalation(engineId, decisionId)
}
