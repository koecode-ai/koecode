// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.android.FakeEngineCalls
import ai.koecode.koewire.DeviceRegisterPushParams
import ai.koecode.koewire.DeviceRegisterPushResult
import ai.koecode.koewire.DeviceUnregisterPushParams
import ai.koecode.koewire.DeviceUnregisterPushResult
import ai.koecode.koewire.PushKeys
import ai.koecode.koewire.PushProvider
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

/** What the phone sends the engine to have its alerts pushed (`device.register_push` with `fcm`). */
class EnginePushCallsTest {
    private val engine = FakeEngineCalls()
    private val calls = EnginePushCalls(engine)

    @Test
    fun `register sends fcm with the token and the keys, without alert groups`() = runTest {
        engine.answer(RpcMethods.DeviceRegisterPush, DeviceRegisterPushResult())
        assertEquals(ActionResult.Done(Unit), calls.register("e1", "tok:en", "p256", "auth", permit = null))
        // Which alerts sound is the engine's (`alert.settings`): the registration carries none.
        assertEquals(
            RpcMethods.DeviceRegisterPush.name to DeviceRegisterPushParams(
                provider = PushProvider.Fcm, token = "tok:en", keys = PushKeys("p256", "auth"),
            ),
            engine.calls.single(),
        )
    }

    @Test
    fun `register hands the engine the relay's permit, unchanged`() = runTest {
        engine.answer(RpcMethods.DeviceRegisterPush, DeviceRegisterPushResult())
        calls.register("e1", "tok:en", "p256", "auth", permit = "{\"kid\":\"k\"}")
        assertEquals(
            RpcMethods.DeviceRegisterPush.name to DeviceRegisterPushParams(
                provider = PushProvider.Fcm, token = "tok:en", keys = PushKeys("p256", "auth"), relayPermit = "{\"kid\":\"k\"}",
            ),
            engine.calls.single(),
        )
    }

    @Test
    fun `unregister names fcm`() = runTest {
        engine.answer(RpcMethods.DeviceUnregisterPush, DeviceUnregisterPushResult())
        assertEquals(ActionResult.Done(Unit), calls.unregister("e1"))
        assertEquals(RpcMethods.DeviceUnregisterPush.name to DeviceUnregisterPushParams(provider = PushProvider.Fcm), engine.calls.single())
    }

    @Test
    fun `an engine not connected says so`() = runTest {
        assertEquals(ActionResult.NotConnected, calls.register("e1", "t", "p", "a", permit = null))
    }
}
