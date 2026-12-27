// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.device

import ai.koecode.android.feature.files.ShownFiles
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.web.WebLinks
import ai.koecode.android.web.WebPages
import ai.koecode.connection.DeviceAnswer
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.WebView
import ai.koecode.state.SessionRef
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow

/**
 * [DeviceRpcs] over doubles of the system, recording what each call asked of it (the tests of
 * the device calls). Engine [ENGINE]'s session [OTHER] is «api».
 */
class DeviceDoubles {
    val copied = mutableListOf<String>()
    val sessionsAsked = mutableListOf<Pair<AppLink.Session, String?>>()
    val urlsAsked = mutableListOf<String>()
    val pagesOpened = mutableListOf<Pair<AppLink.Web, String>>()
    val opened = mutableListOf<AppLink>()
    val browsed = mutableListOf<String>()
    var browserCanOpen = true

    /** The sessions whose voice the engine asked to turn off, and whether this device's voice is on there. */
    val voiceEnded = mutableListOf<SessionRef>()
    var voiceOn = true

    /** Whether the engine has the loopback tunnel (null: not connected). */
    var tunnel: Boolean? = true
    val foreground = MutableStateFlow(true)
    var now = 1_000L

    /** The sessions' folders on the engine's computer: [SESSION]'s is [FOLDER]. */
    val folders = mutableMapOf(SessionRef(ENGINE, SESSION) to FOLDER)
    val shownFiles = ShownFiles()

    /** Each `session.set_web_view` the pages asked for, in order (null: none). */
    val published = mutableListOf<Pair<SessionRef, WebView?>>()
    val webPages = WebPages(publisher = { ref, webView -> published += ref to webView }, clock = { now })

    private val notices = object : DeviceNotices {
        override fun sessionAsked(link: AppLink.Session, sessionName: String?) {
            sessionsAsked += link to sessionName
        }

        override fun urlAsked(url: String) {
            urlsAsked += url
        }

        override fun pageOpened(link: AppLink.Web, pageName: String) {
            pagesOpened += link to pageName
        }
    }

    val rpcs = DeviceRpcs(
        clipboard = { copied += it },
        notices = notices,
        links = { opened += it },
        webLinks = WebLinks(webPages, screens = { opened += it }, browser = { url -> browsed += url; browserCanOpen }),
        webPages = webPages,
        foreground = foreground,
        tunnelSupported = { tunnel },
        sessionName = { ref -> if (ref == SessionRef(ENGINE, OTHER)) "api" else null },
        sessionFolder = { ref -> folders[ref] },
        shownFiles = shownFiles,
        endVoice = { ref -> voiceEnded += ref; voiceOn },
        main = Dispatchers.Unconfined,
    )

    suspend fun call(method: String, vararg params: Pair<String, Any?>, engineId: String = ENGINE): DeviceAnswer =
        rpcs.answer(engineId, method, params.associate { (key, value) -> key to KoeValue.of(value) })

    companion object {
        const val ENGINE = "engine-1"
        const val SESSION = "6f9619ff-8b86-d011-b42d-00c04fc964ff"
        const val OTHER = "3f2504e0-4f89-11d3-9a0c-0305e82c3301"
        const val FOLDER = "/home/dev/proyectos/web"
    }
}

/** A call's result with these fields. */
fun result(vararg fields: Pair<String, Any?>): DeviceAnswer =
    DeviceAnswer.Result(fields.associate { (key, value) -> key to KoeValue.of(value) })

fun invalid(message: String): DeviceAnswer = DeviceAnswer.Error(RpcErrorCode.InvalidParams, message)

fun unavailable(message: String): DeviceAnswer = DeviceAnswer.Error(RpcErrorCode.Unavailable, message)
