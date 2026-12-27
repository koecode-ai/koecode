// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionReason
import ai.koecode.connection.PairingFailure
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow

/** Semantic identity for all work surfaces and announcements. No endpoint, timing or diagnostic text. */
sealed interface ConnectionNotice {
    data object Connecting : ConnectionNotice
    data object Reconnecting : ConnectionNotice
    data object Disconnected : ConnectionNotice
    data object Connected : ConnectionNotice
    data class Failed(val reason: ConnectionReason, val detail: PairingFailure? = null) : ConnectionNotice
}

/** One writer, under the connection's generation lock, before either StateFlow can conflate updates. */
class ConnectionPresentation {
    val history = PathHistory()
    val settings = ConnectionSettings()
    private val current = MutableStateFlow<ConnectionNotice?>(null)
    val notice = current.asStateFlow()
    private val events = MutableSharedFlow<ConnectionNotice>(extraBufferCapacity = Int.MAX_VALUE)
    val changes = events.asSharedFlow()
    private var everConnected = false

    internal fun restore(previous: ConnectionPresentation) {
        history.restore(previous.history)
        settings.restore(previous.settings)
        everConnected = previous.everConnected
        current.value = previous.notice.value
    }

    /** A manual stop cancels automatic retries, unlike a background suspension. */
    internal fun stopped() = publish(ConnectionNotice.Disconnected)

    fun accept(state: ConnectionState, abandoned: Boolean = false) {
        val error = when (state) {
            is ConnectionState.Disconnected -> state.error
            is ConnectionState.Incompatible -> state.error
            is ConnectionState.Unreachable -> state.error.takeIf { state.exhausted }
            else -> null
        }
        val previous = current.value
        val next = when {
            state is ConnectionState.Connected -> {
                everConnected = true
                ConnectionNotice.Connected
            }
            // Only a terminal rejection of every pin reaches this boundary.
            error is ConnectionError.PinRejected -> ConnectionNotice.Failed(ConnectionReason.PairAgain, PairingFailure.CertificateRejected)
            error?.reason != null -> ConnectionNotice.Failed(checkNotNull(error.reason), (error as? ConnectionError.Unpaired)?.signal)
            previous is ConnectionNotice.Failed -> previous
            abandoned -> ConnectionNotice.Failed(ConnectionReason.Unreachable)
            state is ConnectionState.Disconnected -> return // suspension or explicit stop
            everConnected -> ConnectionNotice.Reconnecting
            else -> ConnectionNotice.Connecting
        }
        publish(next)
    }

    private fun publish(next: ConnectionNotice) {
        if (next != current.value) {
            current.value = next
            events.tryEmit(next)
        }
    }
}
