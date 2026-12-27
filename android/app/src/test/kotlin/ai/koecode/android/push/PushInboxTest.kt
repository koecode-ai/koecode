// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.android.notifications.AlertFixtures
import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.PushPayload
import ai.koecode.koewire.PushResolved
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * The phone's side of a push: what is read and dropped. What is left goes as it is to the one piece that shows and
 * withdraws ([ai.koecode.android.notifications.EngineAlerts]): no kind, setting or connection decides here.
 */
class PushInboxTest {
    private val keys = SoftwarePushKeys.random("e1", "e2")
    private var keysFail = false

    private fun inbox(paired: Set<String> = setOf("e1", "e2")) = PushInbox(
        keys = { if (keysFail) throw java.security.ProviderException("KEY_NOT_FOUND") else keys },
        paired = { paired },
    )

    private fun payload(engineId: String = "e1") = PushPayload(v = PushMessage.VERSION, engineId = engineId, alert = AlertFixtures.permission())

    /** [json] as [from] writes it to [to]: encrypted with that engine's secret. */
    private fun data(kind: String, json: String, to: PushKeys = keys, from: String = "e1") =
        mapOf("k" to kind, "p" to b64(WebPushTestEncrypter.encrypt(json.toByteArray(), to, from)))

    private fun alert(plain: PushPayload, to: PushKeys = keys, from: String = plain.engineId) =
        data("alert", KoeJson.json.encodeToString(PushPayload.serializer(), plain), to, from)

    private fun resolved(id: String, engineId: String = "e1", from: String = engineId) =
        data("resolved", KoeJson.json.encodeToString(PushResolved.serializer(), PushResolved(v = PushMessage.VERSION, id = id, engineId = engineId)), from = from)

    @Test
    fun `an alert and its resolved of a paired engine go on as they are, whatever their kind`() {
        assertEquals(PushOutcome.Upsert("e1", AlertFixtures.permission()), inbox().receive(alert(payload())))
        assertEquals(PushOutcome.Upsert("e2", AlertFixtures.permission()), inbox().receive(alert(payload("e2"))))
        assertEquals(PushOutcome.Resolved("e1", "a1"), inbox().receive(resolved("a1")))
    }

    @Test
    fun `what is not for this phone is dropped`() {
        val inbox = inbox()
        fun dropped(data: Map<String, String>) = (inbox.receive(data) as PushOutcome.Drop).reason
        assertEquals("UnknownKind", dropped(data("silent", KoeJson.json.encodeToString(PushPayload.serializer(), payload()))))
        assertEquals("UnknownKind", dropped(mapOf("p" to "x")))
        assertEquals("NotBase64", dropped(mapOf("k" to "alert", "p" to "not base64!")))
        assertEquals("Undecryptable", dropped(alert(payload(), to = SoftwarePushKeys.random("e1"))))
        assertEquals("NotJson", dropped(data("alert", "not json")))
        assertEquals("NotJson", dropped(data("alert", "{\"v\":2}")))
        assertEquals("UnknownVersion", dropped(data("alert", "{\"v\":1,\"id\":\"a\",\"engine_id\":\"e1\"}")))
        assertEquals("NoId", dropped(alert(payload().copy(alert = AlertFixtures.permission(id = " ")))))
        keys.authFor("e9")
        assertEquals("NotPaired", dropped(alert(payload("e9"))))
        assertEquals("one engine writing as another", "WrongEngine", dropped(alert(payload(), from = "e2")))
        assertEquals("WrongEngine", dropped(resolved("a1", from = "e2")))
        keysFail = true
        assertEquals("the Keystore failing", "NoKeys", dropped(alert(payload())))
    }
}
