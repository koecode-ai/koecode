// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.koewire.Alert
import java.security.GeneralSecurityException
import java.security.ProviderException

/** What one data message is, once read. */
sealed interface PushOutcome {
    /** `PushPayload`: [alert] is in force on [engineId]. */
    data class Upsert(val engineId: String, val alert: Alert) : PushOutcome

    /** `PushResolved`: [alertId] is no longer in force on [engineId]. */
    data class Resolved(val engineId: String, val alertId: String) : PushOutcome

    /** Nothing to do; [reason] is logged, never the content. */
    data class Drop(val reason: String) : PushOutcome
}

/**
 * The phone's side of a push: reads the data message with this install's keys and drops
 * what is not for it (unreadable, or from an engine not paired). What is left goes to the one piece that shows and
 * withdraws alerts ([ai.koecode.android.notifications.EngineAlerts]), the same the connection feeds: the app decides
 * nothing by the alert's kind, and a duplicate or a late alert is that piece's to tell. Blocking ([keys]).
 */
class PushInbox internal constructor(
    /** This install's keys; throws when the Keystore cannot give them. */
    private val keys: () -> PushKeys,
    /** The ids of the paired engines. */
    private val paired: () -> Set<String>,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) {
    /** [data], an FCM data message. */
    fun receive(data: Map<String, String>): PushOutcome {
        val keys = try {
            keys()
        } catch (e: GeneralSecurityException) {
            logger.log("push_keys_unavailable", "error" to e.javaClass.simpleName)
            return PushOutcome.Drop("NoKeys")
        } catch (e: ProviderException) {
            logger.log("push_keys_unavailable", "error" to e.javaClass.simpleName)
            return PushOutcome.Drop("NoKeys")
        }
        val message = when (val read = PushMessage.read(data, keys)) {
            is PushMessage.Read.Drop -> return PushOutcome.Drop(read.reason.name)
            is PushMessage.Read.Message -> read.message
        }
        if (message.engineId !in paired()) return PushOutcome.Drop("NotPaired")
        return when (message) {
            is PushMessage.Alert -> PushOutcome.Upsert(message.engineId, message.payload.alert)
            is PushMessage.Resolved -> PushOutcome.Resolved(message.engineId, message.id)
        }
    }
}
