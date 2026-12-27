// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.android.appGraph
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage

/**
 * FCM's entry point. Every push of the relay is a data message (`{k, p}`, encrypted for this install), so FCM never
 * shows anything by itself: it wakes the app here, and [PushGraph] decides what to post or withdraw.
 */
class KoePushService : FirebaseMessagingService() {
    override fun onMessageReceived(message: RemoteMessage) {
        appGraph.push.receive(message.data)
    }

    override fun onNewToken(token: String) {
        appGraph.push.newToken(token)
    }
}
