// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.AuthStatus
import ai.koecode.koewire.AuthStatusReason
import ai.koecode.koewire.KoeProtocol

/** Remote engine outcomes from assets/connection-notice. A route failure is reported only on exhaustion. */
enum class ConnectionReason(val key: String, val autoRetry: Boolean) {
    Unreachable("unreachable", true),
    PairAgain("pair_again", false),
    UpdateEngine("update_engine", false),
    UpdateApp("update_app", false),
}

enum class LossSignal { Transport, NetworkChanged, ClientStop }

enum class PairingFailure { NotPaired, Revoked, CertificateRejected }

/** A session process belongs to a local engine. A remote device cannot take that role. */
internal sealed interface AuthDecision {
    data object Authenticated : AuthDecision
    data object ContinuePairing : AuthDecision
    data object ContinueSession : AuthDecision
    class Refused(val error: ConnectionError) : AuthDecision
}

internal fun incompatibleVersion(max: Long, min: Long?): ConnectionError.ProtocolIncompatible? = when {
    max < KoeProtocol.MIN_VERSION -> ConnectionError.ProtocolIncompatible("Engine protocol too old", ProtocolSide.Engine)
    min != null && min > KoeProtocol.VERSION -> ConnectionError.ProtocolIncompatible("App protocol too old", ProtocolSide.App)
    else -> null
}

internal fun AuthStatus.decision(mode: SessionMode): AuthDecision {
    incompatibleVersion(protocolVersion, minProtocolVersion)?.let { return AuthDecision.Refused(it) }
    if (authenticated) return AuthDecision.Authenticated
    return when (reason) {
        AuthStatusReason.PairingRequired -> if (mode == SessionMode.Pairing) AuthDecision.ContinuePairing
            else AuthDecision.Refused(ConnectionError.Unpaired("Pairing required"))
        AuthStatusReason.NoCertificate -> AuthDecision.Refused(
            ConnectionError.Unpaired("No client certificate", PairingFailure.CertificateRejected),
        )
        AuthStatusReason.SessionProcess -> AuthDecision.ContinueSession
        null, is AuthStatusReason.Unknown -> AuthDecision.Refused(ConnectionError.ProtocolViolation("Unknown auth refusal"))
    }
}
