// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.common

import ai.koecode.android.R
import ai.koecode.android.text.EngineTextRenderer
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.Text
import ai.koecode.state.ActionResult

/**
 * What the engine said when it refused a call, for the person: the specific reason (`RpcError.detail`, a text of
 * the catalog, shown in the app's language) or, without one, the refusal's `message`, shown as it came.
 */
sealed interface EngineRefusal {
    /** `RpcError.detail`. */
    data class Detail(val text: Text) : EngineRefusal

    /** `RpcError.message`, when there is no `detail`. */
    data class Message(val text: String) : EngineRefusal
}

/**
 * What the person reads: a [EngineRefusal.Detail] in the language of [texts], a [EngineRefusal.Message] as it came.
 * A detail of an unknown code with an empty fallback says «The host did not do it» rather than nothing.
 */
internal fun EngineRefusal.shown(texts: EngineTextRenderer): String = when (this) {
    is EngineRefusal.Detail -> texts.render(text, R.string.session_action_failed)
    is EngineRefusal.Message -> text
}

/** [RpcError.detail] when there is one, otherwise [RpcError.message] (possibly blank). */
val RpcError.reason: EngineRefusal
    get() = detail?.let(EngineRefusal::Detail) ?: EngineRefusal.Message(message)

/**
 * What the engine said when it refused the call; null when it was done, did not reach it, or said nothing (no
 * `detail` and a blank `message`).
 */
val ActionResult<*>.engineRefusal: EngineRefusal?
    get() = refusal?.reason?.takeUnless { it is EngineRefusal.Message && it.text.isBlank() }
