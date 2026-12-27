// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.notifications.AlertNotifications
import ai.koecode.android.notifications.EngineAlerts
import ai.koecode.android.notifications.SeenAlertsFile
import ai.koecode.android.push.KeystorePushKeys
import ai.koecode.android.push.PushAlertContentBuilder
import ai.koecode.android.push.PushAuthSecrets
import ai.koecode.android.push.WebPushDecrypter
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.connection.ConnectionLogger
import ai.koecode.koewire.Alert
import ai.koecode.koewire.AlertFamily
import ai.koecode.koewire.AlertReason
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text
import ai.koecode.testing.control.pollUntil
import android.app.NotificationManager
import android.content.pm.PackageManager
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.google.firebase.FirebaseApp
import java.io.File
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import javax.crypto.KeyAgreement
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Push's device-only parts: the Keystore key agrees on the secret a sender computes (decryption itself
 * is tested on the JVM), the keys outlive a reload, the engine's alerts are posted once and withdrawn by tag, and Firebase
 * never starts by itself.
 */
@RunWith(AndroidJUnit4::class)
class PushDeviceTest {
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val folder = File(context.cacheDir, "push-device-test")
    private val manager = context.getSystemService(NotificationManager::class.java)

    @Before
    fun setUp() {
        folder.deleteRecursively()
        allowNotifications()
    }

    @After
    fun tearDown() {
        folder.deleteRecursively()
        KeyStore.getInstance("AndroidKeyStore").apply { load(null) }.deleteEntry(ALIAS)
        manager.cancelAll()
    }

    private companion object {
        /** Never the app's own key. */
        const val ALIAS = "koecode_push_device_test"
        const val TIMEOUT_MS = 5_000L
    }

    @Test
    fun theKeystoreKeyAgreesWithTheSender() {
        val keys = KeystorePushKeys.load(PushAuthSecrets(File(folder, "auths.json")), ALIAS)
        assertEquals(65, keys.publicKey.size)
        assertEquals(16, keys.authFor("e1").size)
        val sender = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
        val theirs = KeyAgreement.getInstance("ECDH").run {
            init(sender.private)
            doPhase(WebPushDecrypter.publicKey(keys.publicKey), true)
            generateSecret()
        }
        assertArrayEquals(theirs, keys.agree(sender.public as ECPublicKey))
    }

    @Test
    fun theKeysAndEachEnginesSecretOutliveAReload() {
        val first = KeystorePushKeys.load(PushAuthSecrets(File(folder, "auths.json")), ALIAS)
        val e1 = first.authFor("e1")
        val e2 = first.authFor("e2")
        assertEquals("each engine its own secret", false, e1.contentEquals(e2))
        val again = KeystorePushKeys.load(PushAuthSecrets(File(folder, "auths.json")), ALIAS)
        assertArrayEquals(first.publicKey, again.publicKey)
        assertArrayEquals(e1, again.authFor("e1"))
        again.forget("e1")
        assertEquals(setOf("e2"), KeystorePushKeys.load(PushAuthSecrets(File(folder, "auths.json")), ALIAS).auths().keys)
    }

    private fun alerts(): EngineAlerts {
        val display = AlertNotifications(
            context = context,
            content = PushAlertContentBuilder(context.resources.engineTextRenderer(), "Test"),
            engineName = { "MacBook" },
            inForce = { _, _ -> null },
            logger = ConnectionLogger.NONE,
        )
        return EngineAlerts(display, SeenAlertsFile(File(folder, "seen.json")))
    }

    private fun alert(id: String, family: AlertFamily = AlertFamily.NeedsYou) = Alert(
        id = id,
        family = family,
        reason = AlertReason.PlanNeedsYou,
        title = Text("push_title", mapOf("title" to KoeValue.Str("Plan «Dark mode»")), "Plan «Dark mode»"),
        body = Text("later_code", text = "Blocked: which theme?"),
        since = System.currentTimeMillis(),
        sessionId = "s1",
    )

    private fun alertTags() = manager.activeNotifications.mapNotNull { it.tag }.filter { it.startsWith("alert/") }.toSet()

    @Test
    fun anAlertIsPostedOnceUnderItsTagAndWithdrawn() {
        val alerts = alerts()
        alerts.upsert("e1", alert("a1"), viaPush = true)
        alerts.upsert("e1", alert("a1"), viaPush = true)
        // The system posts and cancels asynchronously: wait for what it shows.
        pollUntil("the alert posted", TIMEOUT_MS, intervalMs = 50) { alertTags() == setOf("alert/e1/a1") }
        val posted = manager.activeNotifications.single { it.tag == "alert/e1/a1" }
        assertEquals("attention", posted.notification.channelId)
        assertEquals("Plan «Dark mode»", posted.notification.extras.getString("android.title"))
        alerts.remove("e1", "a1")
        pollUntil("the alert withdrawn", TIMEOUT_MS, intervalMs = 50) { alertTags().isEmpty() }
        alerts.upsert("e1", alert("a1"), viaPush = true)
        Thread.sleep(300)
        assertEquals("a late push does not bring it back", emptySet<String>(), alertTags())
    }

    @Test
    fun theSetInForceWithdrawsWhatIsNotInItAndUnpairingAllItsAlerts() {
        val alerts = alerts()
        alerts.upsert("e1", alert("a1"), viaPush = true)
        alerts.upsert("e1", alert("a2", AlertFamily.InformsYou), viaPush = true)
        alerts.upsert("e2", alert("a1"), viaPush = true)
        pollUntil("the alerts posted", TIMEOUT_MS, intervalMs = 50) { alertTags().size == 3 }
        assertEquals("turns", manager.activeNotifications.single { it.tag == "alert/e1/a2" }.notification.channelId)
        alerts.sync("e1", listOf(alert("a2", AlertFamily.InformsYou)))
        pollUntil("e1's a1 withdrawn", TIMEOUT_MS, intervalMs = 50) { alertTags() == setOf("alert/e1/a2", "alert/e2/a1") }
        alerts.forget("e1")
        pollUntil("e1's alerts withdrawn", TIMEOUT_MS, intervalMs = 50) { alertTags() == setOf("alert/e2/a1") }
    }

    @Test
    fun firebaseCannotStartItself() {
        val providers = context.packageManager
            .getPackageInfo(context.packageName, PackageManager.PackageInfoFlags.of(PackageManager.GET_PROVIDERS.toLong()))
            .providers.orEmpty().map { it.name }.filter { it.startsWith("com.google.firebase.") }
        assertEquals("Firebase's providers in the manifest", emptyList<String>(), providers)
    }

    @Test
    fun aBuildWithoutTheFirebaseAppNeverStartsFirebase() {
        assumeTrue("this build has a Firebase app", BuildConfig.FIREBASE_APPLICATION_ID.isBlank())
        assertEquals(emptyList<FirebaseApp>(), FirebaseApp.getApps(context))
    }
}
