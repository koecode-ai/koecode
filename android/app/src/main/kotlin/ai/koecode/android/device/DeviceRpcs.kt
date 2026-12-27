// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.device

import ai.koecode.android.common.isWebUrl
import ai.koecode.android.feature.files.ShownFiles
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.web.LinkDestination
import ai.koecode.android.web.WebConsole
import ai.koecode.android.web.WebLinks
import ai.koecode.android.web.WebPages
import ai.koecode.android.web.linkDestination
import ai.koecode.android.web.previewUrl
import ai.koecode.connection.DeviceAnswer
import ai.koecode.connection.DeviceRpcResponder
import ai.koecode.connection.tunnel.Loopback
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.SessionRef
import kotlin.coroutines.CoroutineContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.withContext

/**
 * The app's answers to the engine's calls to this device, with
 * the iPhone's behaviour and protocol texts (its `EngineDeviceRPCHandler`). Each
 * method goes to a small handler; what is not served here is [DeviceAnswer.Unknown] (`unknown_method`).
 *
 * - `clipboard.copy {text}`: the clipboard (Android 10+ lets an app write it in the background too).
 * - `app.select_session {target_session_id}`: the session's chat through its link, as a tap on a
 *   notification; in the background Android does not let the app open itself, so a notification
 *   with that link instead.
 * - `browser.open_url {url, session_id?}`: an http(s) URL where [linkDestination] sends it: a loopback one is the
 *   engine computer's, so it opens in the preview (the session's page, published, or the engine's own without a
 *   session; an engine without the tunnel gets `unavailable`, as `webview.open`), anything else in the system
 *   browser, as it is; in the background, a notification that opens it there. Other schemes (`tel:`, `mailto:`,
 *   `koecode://`) are refused: an agent must not dial, write or pair through this call.
 * - `webview.*`: the session's page in [webPages] and its live view; the page each call leaves is
 *   published as the session's `web_view` ([WebPages]), which the engine cleared before the call:
 *   - `open {url, title?, presentation?}` keeps the page and shows it (its screen in the foreground, a
 *     notification «Página abierta» in the background); `{url}` is the agent's as it is ([previewUrl]: only a
 *     wildcard host becomes `localhost`), and its `localhost` is reached through the engine's tunnel. An engine
 *     without the tunnel gets `unavailable` for a loopback URL, and the page says to update it;
 *   - `navigate {url | nav_action}`: a URL loads in the live view, or becomes the page and is shown as
 *     `open` does, the same URL and refusal as `open`; `back`/`forward`/`reload` need the live view;
 *   - `screenshot`: what the live view shows, only with the app in the foreground;
 *   - `console_logs {level?, pattern?, limit?, clear?}`: the session's console, with or without the view.
 * - `editor.open_file {path, line?…}`: the file in the session's Files viewer, as «Abrir en Archivos» of the chat
 *   opens it, only in the foreground (in the background Android does not let the app open itself). The engine checked
 *   the file can be read on its computer and serves it to the session, also from outside its folder; a session
 *   whose folder is not known yet is refused rather than opening nothing. The viewer has no lines: the file opens
 *   at its top;
 * - `editor.state`: the file the session's Files viewer shows ([ShownFiles]), without a cursor;
 * - `voice.end {session_id}`: the session's agent turned voice mode off ([endVoice]: the closing tone, then voice
 *   off); `ended` says whether this device's voice was on in that session.
 *
 * The system calls run on [main] (a handler suspends only to encode the screenshot's PNG); [foreground]
 * is [ai.koecode.android.connection.AppForeground]'s.
 */
class DeviceRpcs(
    private val clipboard: Clipboard,
    private val notices: DeviceNotices,
    private val links: LinkOpener,
    /** Where `browser.open_url` opens its URL: the preview or the system browser. */
    private val webLinks: WebLinks,
    private val webPages: WebPages,
    private val foreground: StateFlow<Boolean>,
    /** Whether [engineId] has the loopback tunnel; null while it is not connected ([ai.koecode.android.web.PreviewEngine]). */
    private val tunnelSupported: (engineId: String) -> Boolean?,
    /** The name of a session, when the app has it. */
    private val sessionName: (SessionRef) -> String?,
    /** The session's folder on the engine's computer, when the app has it. */
    private val sessionFolder: (SessionRef) -> String? = { null },
    /** The file each session's Files viewer shows. */
    private val shownFiles: ShownFiles = ShownFiles(),
    /** Turns voice mode off for the agent of a session; false when it is not on there ([ai.koecode.android.voice.VoiceCoordinator.endByAgent]). */
    private val endVoice: suspend (SessionRef) -> Boolean,
    private val main: CoroutineContext,
    /** Where the console is filtered: an engine's pattern may take long, never on [main]. */
    private val work: CoroutineContext = Dispatchers.Default,
) : DeviceRpcResponder {

    private val handlers: Map<String, suspend (Call) -> DeviceAnswer> = mapOf(
        "clipboard.copy" to ::copy,
        "app.select_session" to ::selectSession,
        "browser.open_url" to ::openUrl,
        "webview.open" to ::openPage,
        "webview.navigate" to ::navigatePage,
        "webview.screenshot" to ::capturePage,
        "webview.console_logs" to ::readConsole,
        "voice.end" to ::endVoiceMode,
        "editor.open_file" to ::openFile,
        "editor.state" to ::editorState,
    )

    override suspend fun answer(engineId: String, method: String, params: Map<String, KoeValue>?): DeviceAnswer {
        val handler = handlers[method] ?: return DeviceAnswer.Unknown
        val call = Call(engineId, params.orEmpty())
        return withContext(main) { handler(call) }
    }

    private suspend fun copy(call: Call): DeviceAnswer {
        val text = call.text("text") ?: return invalid(MISSING_TEXT)
        clipboard.copy(text)
        return ok("copied" to true)
    }

    private suspend fun endVoiceMode(call: Call): DeviceAnswer {
        val ref = call.ref() ?: return invalid(MISSING_SESSION)
        return ok("ended" to endVoice(ref))
    }

    private suspend fun selectSession(call: Call): DeviceAnswer {
        val link = call.session("target_session_id") ?: return invalid(MISSING_TARGET_SESSION)
        if (foreground.value) {
            links.open(link)
        } else {
            notices.sessionAsked(link, sessionName(SessionRef(link.engineId, link.sessionId)))
        }
        return ok("selected" to true)
    }

    private suspend fun openUrl(call: Call): DeviceAnswer {
        val url = call.url("url") ?: return invalid(INVALID_URL)
        when (val destination = linkDestination(url, call.engineId, call.ref())) {
            is LinkDestination.Preview -> {
                if (foreground.value) {
                    webLinks.open(destination)
                } else {
                    val link = webLinks.place(destination)
                    notices.pageOpened(link, webPages.page(destination.ref)?.shownTitle ?: destination.url)
                }
                return noTunnel(call, destination.url) ?: ok()
            }
            is LinkDestination.Browser -> if (!foreground.value) {
                notices.urlAsked(url)
            } else if (!webLinks.open(destination)) {
                return unavailable(NO_BROWSER)
            }
        }
        return ok()
    }

    private suspend fun openPage(call: Call): DeviceAnswer {
        val ref = call.ref() ?: return invalid(MISSING_SESSION)
        val url = call.url("url")?.let(::previewUrl) ?: return invalid(INVALID_URL)
        webPages.open(ref, url, call.text("title"), call.text("presentation")?.takeIf { it in PRESENTATIONS })
        showPage(ref)
        return noTunnel(call, url) ?: ok("url" to url)
    }

    private suspend fun navigatePage(call: Call): DeviceAnswer {
        val ref = call.ref() ?: return invalid(MISSING_SESSION)
        call.text("url")?.let { url ->
            if (!isWebUrl(url)) return invalid("invalid url: $url")
            val shown = previewUrl(url)
            // Without a live view the page opens, as the protocol says and the iPhone does.
            if (!webPages.navigate(ref, shown)) showPage(ref)
            return noTunnel(call, shown) ?: ok("url" to shown)
        }
        val action = call.text("nav_action") ?: return invalid(URL_OR_NAV_ACTION)
        val view = webPages.view(ref) ?: return unavailable(NOT_OPEN)
        when (action) {
            "back" -> if (view.canGoBack()) view.goBack() else return DeviceAnswer.Error(RpcErrorCode.Conflict, NO_PREVIOUS_PAGE)
            "forward" -> if (view.canGoForward()) view.goForward() else return DeviceAnswer.Error(RpcErrorCode.Conflict, NO_NEXT_PAGE)
            "reload" -> view.reload()
            else -> return invalid("unknown nav_action: $action")
        }
        // The engine cleared the session's page before the call: it is the page there is.
        webPages.republish(ref)
        return ok("nav_action" to action)
    }

    private suspend fun capturePage(call: Call): DeviceAnswer {
        val ref = call.ref() ?: return invalid(MISSING_SESSION)
        // In the background nothing shows: Android does not draw the screen of a stopped app.
        val view = webPages.view(ref)?.takeIf { foreground.value } ?: return unavailable(NOT_OPEN_OR_VISIBLE)
        val png = view.capture() ?: return unavailable(NOT_READY)
        return ok("image" to png, "mime_type" to PNG)
    }

    private suspend fun readConsole(call: Call): DeviceAnswer {
        val ref = call.ref() ?: return invalid(MISSING_SESSION)
        if (webPages.page(ref) == null) return unavailable(NOT_OPEN_OR_VISIBLE)
        // As they come: an empty level matches nothing, an empty pattern everything (the iPhone's).
        val pattern = call.params["pattern"]?.asString
        val logs = try {
            withContext(work) {
                webPages.console(ref).read(
                    level = call.params["level"]?.asString,
                    pattern = pattern,
                    limit = (call.params["limit"] as? KoeValue.Int)?.value?.coerceIn(0, Int.MAX_VALUE.toLong())?.toInt() ?: WebConsole.DEFAULT_LIMIT,
                    clear = (call.params["clear"] as? KoeValue.Bool)?.value == true,
                )
            }
        } catch (e: WebConsole.PatternTooSlow) {
            return invalid("$PATTERN_TOO_SLOW: $pattern")
        }
        return ok("logs" to logs.map { mapOf("level" to it.level, "message" to it.message, "timestamp" to it.timestamp) })
    }

    private suspend fun openFile(call: Call): DeviceAnswer {
        val ref = call.ref() ?: return invalid(MISSING_SESSION)
        val path = call.text("path") ?: return invalid(MISSING_PATH)
        val folder = sessionFolder(ref)?.takeIf(String::isNotBlank) ?: return unavailable(FOLDER_UNKNOWN)
        val file = SessionFolder.file(folder, path)
        if (!foreground.value) return unavailable(IN_BACKGROUND)
        links.open(AppLink.Files(ref.engineId, ref.sessionId, file))
        return ok("resolved_path" to file)
    }

    private suspend fun editorState(call: Call): DeviceAnswer {
        val ref = call.ref() ?: return invalid(MISSING_SESSION)
        val path = shownFiles.current(ref) ?: return ok("open" to false)
        val relative = sessionFolder(ref)?.let { SessionFolder.relative(it, path) } ?: SessionFolder.nameOf(path)
        return ok("open" to true, "path" to path, "relative_path" to relative)
    }

    /**
     * `unavailable` for a loopback [url] of an engine without the tunnel: the page shows «Update the engine»
     * instead, and never this device's own loopback.
     */
    private fun noTunnel(call: Call, url: String): DeviceAnswer? =
        if (Loopback.isLoopbackUrl(url) && tunnelSupported(call.engineId) == false) unavailable(UPDATE_ENGINE) else null

    /** Shows the session's page: its screen in the foreground; in the background, a notification that opens it. */
    private fun showPage(ref: SessionRef) {
        val link = AppLink.Web(ref.engineId, ref.sessionId)
        if (foreground.value) {
            links.open(link)
        } else {
            val page = webPages.page(ref)
            notices.pageOpened(link, page?.shownTitle ?: page?.url.orEmpty())
        }
    }

    /** One call: who sends it and its params. */
    private class Call(val engineId: String, val params: Map<String, KoeValue>) {
        /** A string param, null when missing or empty (the iPhone takes an empty one as missing). */
        fun text(key: String): String? = params[key]?.asString?.takeIf { it.isNotEmpty() }

        /** The link to a session of this engine given by [key]; null when missing or not a UUID. */
        fun session(key: String): AppLink.Session? =
            text(key)?.takeIf { UUID.matches(it) }?.let { AppLink.Session(engineId, it.lowercase()) }

        /** The session the call is for (`session_id`); null when missing or not a UUID. */
        fun ref(): SessionRef? = session("session_id")?.let { SessionRef(it.engineId, it.sessionId) }

        /** An http(s) URL param ([isWebUrl]): null when missing or of another scheme. */
        fun url(key: String): String? = text(key)?.takeIf(::isWebUrl)
    }

    companion object {
        // The iPhone's protocol texts (English, never on screen).
        const val MISSING_TEXT = "missing text"
        const val MISSING_TARGET_SESSION = "missing or invalid target_session_id"
        const val INVALID_URL = "invalid or missing url"
        const val MISSING_SESSION = "missing session_id"
        const val URL_OR_NAV_ACTION = "provide either 'url' or 'nav_action'"
        const val NOT_OPEN = "web view not open for session"
        const val NOT_OPEN_OR_VISIBLE = "web view not open or not visible for this session"
        const val NOT_READY = "web view not ready yet"
        const val NO_PREVIOUS_PAGE = "no previous page in history"
        const val NO_NEXT_PAGE = "no next page in history"
        const val UPDATE_ENGINE = "the engine must be updated to preview its localhost on this device"
        const val MISSING_PATH = "missing path"
        const val FOLDER_UNKNOWN = "the session's folder is not known on this device yet"
        const val IN_BACKGROUND = "the app is in the background on this device: it cannot show the file"

        /** The screenshot's type. */
        const val PNG = "image/png"

        /** The `presentation`s of `webview.open` the iPhone keeps (the phone shows every page full screen). */
        private val PRESENTATIONS = setOf("fullscreen", "split")

        /** `browser.open_url` with no app able to open it (the iPhone has no such call). */
        const val NO_BROWSER = "no app can open url"

        private val UUID = Regex("[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}")

        const val PATTERN_TOO_SLOW = "pattern too slow"

        private fun ok(vararg fields: Pair<String, Any?>): DeviceAnswer =
            DeviceAnswer.Result(fields.associate { (key, value) -> key to KoeValue.of(value) })

        private fun invalid(message: String): DeviceAnswer = DeviceAnswer.Error(RpcErrorCode.InvalidParams, message)

        private fun unavailable(message: String): DeviceAnswer = DeviceAnswer.Error(RpcErrorCode.Unavailable, message)
    }
}
