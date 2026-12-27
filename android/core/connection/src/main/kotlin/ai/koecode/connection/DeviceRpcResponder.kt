// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.RpcErrorCode
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Answers the engine's calls to this device (device RPC): `clipboard.copy`,
 * `app.select_session`, `browser.open_url` and `webview.*`. Defined here,
 * implemented by the app; the protocol session hands it every `rpc` of the engine.
 *
 * Each call runs in its own coroutine of the session, never on its reader, and has
 * [DeviceRpcResponder.TIMEOUT_MS] to answer: past it, or when it throws, the host gets `internal`.
 */
fun interface DeviceRpcResponder {
    /** [method] in KoeWire dotted form, from engine [engineId]; [params] as they came (UUIDs lower case). */
    suspend fun answer(engineId: String, method: String, params: Map<String, KoeValue>?): DeviceAnswer

    companion object {
        /** Serves nothing: every call is `unknown_method` (pairing sessions, tests). */
        val NONE = DeviceRpcResponder { _, _, _ -> DeviceAnswer.Unknown }

        /** How long a device call may take before the host gets `internal`. */
        const val TIMEOUT_MS: Long = 10_000

        /** The answer's text when [TIMEOUT_MS] passes. */
        const val TIMEOUT_MESSAGE = "device did not answer in time"
    }
}

/** What a device call answers. */
sealed interface DeviceAnswer {
    data class Result(val value: Map<String, KoeValue>) : DeviceAnswer

    /** [message]: the iPhone's protocol text (English, never shown). */
    data class Error(val code: RpcErrorCode, val message: String) : DeviceAnswer

    /** Not served: `unknown_method`. */
    data object Unknown : DeviceAnswer
}

/**
 * Asks this responder within [DeviceRpcResponder.TIMEOUT_MS], turning a timeout or a failure into
 * `internal` (logged), before the session writes its answer.
 */
suspend fun DeviceRpcResponder.answerSafely(
    engineId: String,
    method: String,
    params: Map<String, KoeValue>?,
    logger: ConnectionLogger,
): DeviceAnswer = try {
    withTimeoutOrNull(DeviceRpcResponder.TIMEOUT_MS) { answer(engineId, method, params) }
        ?: DeviceAnswer.Error(RpcErrorCode.Internal, DeviceRpcResponder.TIMEOUT_MESSAGE).also {
            logger.log("p4_device_rpc_timeout", "method" to method)
        }
} catch (e: TimeoutCancellationException) {
    // The responder's own time limit, not this call being cancelled: it still gets an answer.
    logger.log("p4_device_rpc_failed", "method" to method, "error" to e.toString())
    DeviceAnswer.Error(RpcErrorCode.Internal, DeviceRpcResponder.TIMEOUT_MESSAGE)
} catch (e: CancellationException) {
    throw e
} catch (e: Exception) {
    logger.log("p4_device_rpc_failed", "method" to method, "error" to e.toString())
    DeviceAnswer.Error(RpcErrorCode.Internal, e.message ?: e::class.java.simpleName)
}
