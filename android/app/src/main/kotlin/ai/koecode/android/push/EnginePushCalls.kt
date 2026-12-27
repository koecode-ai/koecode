// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.koewire.DeviceRegisterPushParams
import ai.koecode.koewire.DeviceUnregisterPushParams
import ai.koecode.koewire.PushProvider
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.map
import ai.koecode.koewire.PushKeys as WirePushKeys

/** [PushChannelCalls] over KoeWire: `device.register_push` and `device.unregister_push` with `fcm`, through [engine]. */
class EnginePushCalls(private val engine: EngineCalls) : PushChannelCalls {
    override suspend fun register(engineId: String, token: String, p256dh: String, auth: String, permit: String?): ActionResult<Unit> =
        engine.request(
            engineId,
            RpcMethods.DeviceRegisterPush,
            DeviceRegisterPushParams(provider = PushProvider.Fcm, token = token, keys = WirePushKeys(p256dh, auth), relayPermit = permit),
        ).map { }

    override suspend fun unregister(engineId: String): ActionResult<Unit> =
        engine.request(engineId, RpcMethods.DeviceUnregisterPush, DeviceUnregisterPushParams(provider = PushProvider.Fcm)).map { }
}
