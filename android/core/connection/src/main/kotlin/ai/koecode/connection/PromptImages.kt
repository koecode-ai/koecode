// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.SessionStartParams
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.TerminalPasteImagesParams
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withTimeoutOrNull

fun SessionSendParams.frameBytes(): Int = frameBytes(RpcMethods.SessionSend.name, toFields())

fun TerminalPasteImagesParams.frameBytes(): Int = frameBytes(RpcMethods.TerminalPasteImages.name, toFields())

private fun frameBytes(method: String, params: Map<String, KoeValue>): Int =
    Frame(Rpc(id = "a9223372036854775807", method = method, params = params)).encode().size

class ImageRejected(val code: String) : Exception(code)

internal suspend fun ProtocolSession.imageProblem(
    params: SessionSendParams,
    sessions: StateFlow<Pair<ProtocolSession, Map<String, Session>>?>,
): String? {
    val unavailable = "session_image_channel_unsupported"
    if (params.frameBytes() > host.maxFrameBytes) return "session_image_refused"
    var started = false
    val ready = withTimeoutOrNull(30_000) {
        combine(sessions, state) { snapshot, connection ->
            if (connection != SessionState.Open) throw CallException.Disconnected("session.send", null)
            snapshot
        }.first { snapshot ->
            if (snapshot?.first !== this@imageProblem) return@first false
            val target = snapshot.second[params.sessionId] ?: return@first true
            if (!started && target.status == SessionStatus.Stopped) {
                started = true
                call(RpcMethods.SessionStart, SessionStartParams(params.sessionId))
            }
            target.status == SessionStatus.Running && target.imageInput != null
        }
    }
    return if (ready?.second?.get(params.sessionId)?.imageInput == true) null else unavailable
}
