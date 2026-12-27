// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.CallException
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.call
import ai.koecode.koewire.*
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

/** Deliberately excludes node keys, tunnel addresses and registration data. */
data class TunnelSettings(
    val enabled: Boolean,
    val state: RemoteState,
    val relay: Relay?,
    val fixed: Boolean = false,
    val reason: Text? = null,
)

sealed interface ConnectionEdit {
    data class Direct(val enabled: Boolean) : ConnectionEdit
    data class Address(val address: String) : ConnectionEdit
    data class Remote(val enabled: Boolean) : ConnectionEdit
    data class Select(val relay: Relay) : ConnectionEdit
    data object Rotate : ConnectionEdit
}

enum class SettingsResult { Denied, Lost, ReadFailed, InvalidAddress, InvalidUrl, RelayFailed, DirectFailed, RemoteFailed, RotateFailed, Rotated }

data class ConnectionSnapshot(
    val direct: LocalNetworkStatus? = null,
    val tunnel: TunnelSettings? = null,
    val online: Boolean = false,
    val pending: Boolean = false,
    val result: SettingsResult? = null,
    val generation: Long = 0,
) {
    val editable get() = online && !pending && result != SettingsResult.Denied && result != SettingsResult.Lost &&
        direct != null && tunnel?.relay != null

    fun allows(edit: ConnectionEdit) = editable && (edit !is ConnectionEdit.Select || tunnel?.fixed == false)

    fun localOnly(edit: ConnectionEdit? = null): Boolean {
        val directOn = (edit as? ConnectionEdit.Direct)?.enabled ?: direct?.enabled ?: return false
        val remoteOn = (edit as? ConnectionEdit.Remote)?.enabled ?: tunnel?.enabled ?: return false
        val relay = (edit as? ConnectionEdit.Select)?.relay ?: tunnel?.relay ?: return false
        return !directOn && (!remoteOn || relay.kind == RelayKind.None)
    }
}

/** One per pairing. The authenticated device session owns the writes and its reader commits the results. */
class ConnectionSettings {
    private val current = MutableStateFlow(ConnectionSnapshot())
    val state = current.asStateFlow()
    private var owner: ProtocolSession? = null

    @Synchronized internal fun restore(previous: ConnectionSettings) {
        current.value = previous.state.value.copy(online = false, pending = false)
    }

    @Synchronized internal fun attach(session: ProtocolSession) {
        owner = session
        current.value = ConnectionSnapshot(online = true, generation = current.value.generation + 1)
    }

    @Synchronized internal fun detach(session: ProtocolSession) {
        if (owner !== session) return
        owner = null
        val old = current.value
        current.value = old.copy(online = false, pending = false, result = if (old.pending) SettingsResult.Lost else old.result)
    }

    @Synchronized internal fun update(session: ProtocolSession, change: (ConnectionSnapshot) -> ConnectionSnapshot) {
        if (owner === session) current.value = change(current.value)
    }

    @Synchronized private fun begin(expected: ConnectionSnapshot, edit: ConnectionEdit): ProtocolSession? {
        val session = owner ?: return null
        if (current.value != expected || !expected.allows(edit)) return null
        current.value = expected.copy(pending = true, result = null)
        return session
    }

    suspend fun apply(expected: ConnectionSnapshot, edit: ConnectionEdit) {
        val session = begin(expected, edit) ?: return
        try {
            when (edit) {
                is ConnectionEdit.Direct -> session.call(RpcMethods.LocalNetworkSet, LocalNetworkSetParams(enabled = edit.enabled))
                is ConnectionEdit.Address -> session.call(RpcMethods.LocalNetworkSet, LocalNetworkSetParams(additionalAddress = edit.address))
                is ConnectionEdit.Remote -> session.call(RpcMethods.RemoteSet, RemoteSetParams(enabled = edit.enabled))
                is ConnectionEdit.Select -> session.call(RpcMethods.RemoteSet, RemoteSetParams(relay = edit.relay))
                ConnectionEdit.Rotate -> session.call(RpcMethods.RemoteRotate, RemoteRotateParams())
            }
        } catch (e: CallException) {
            val result = when {
                e !is CallException.Remote -> SettingsResult.Lost
                e.code == RpcErrorCode.Unauthorized -> SettingsResult.Denied
                edit is ConnectionEdit.Address && e.code == RpcErrorCode.InvalidParams -> SettingsResult.InvalidAddress
                edit is ConnectionEdit.Select && e.code == RpcErrorCode.InvalidParams -> SettingsResult.InvalidUrl
                edit is ConnectionEdit.Select -> SettingsResult.RelayFailed
                edit is ConnectionEdit.Rotate -> SettingsResult.RotateFailed
                edit is ConnectionEdit.Remote -> SettingsResult.RemoteFailed
                else -> SettingsResult.DirectFailed
            }
            update(session) { it.copy(pending = false, result = result) }
            if (e is CallException.Timeout) {
                try {
                    session.call(RpcMethods.LocalNetworkStatus, LocalNetworkStatusParams())
                    session.call(RpcMethods.RemoteStatus, RemoteStatusParams())
                    update(session) { it.copy(result = null) }
                } catch (_: CallException) {
                    // The next authenticated winner reads both again.
                }
            }
        }
    }
}
