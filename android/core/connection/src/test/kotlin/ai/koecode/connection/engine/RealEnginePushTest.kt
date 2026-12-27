// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.CallException
import ai.koecode.connection.ConnectionInfo
import ai.koecode.connection.ProtocolOpener
import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.call
import ai.koecode.connection.testing.CLIENT
import ai.koecode.connection.testing.InMemoryIdentityStore
import ai.koecode.connection.transport.WebSocketTransport
import ai.koecode.koewire.Capability
import ai.koecode.koewire.DeviceRegisterPushParams
import ai.koecode.koewire.DeviceUnregisterPushParams
import ai.koecode.koewire.PushKeys
import ai.koecode.koewire.PushProvider
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethods
import java.io.File
import java.nio.file.Files
import java.security.KeyPairGenerator
import java.security.SecureRandom
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.util.Base64
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue
import kotlin.test.fail
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

/**
 * End to end with the real Go engine (built from ../engine with a push relay stamped in, [RealEngine]): it announces
 * `push_relay`, and takes this phone's FCM registration as the app sends it (`device.register_push` with `fcm`, the
 * install's P-256 key, an auth secret and the alert groups). Nothing answers at the relay's address, so
 * nothing is sent anywhere. Skipped without Go ([RealEngine]).
 */
class RealEnginePushTest {
    @Test
    fun theEngineKeepsThePhonesFcmRegistrationAndForgetsIt() {
        val (daemon, go) = RealEngine.require()
        val root = Files.createTempDirectory("kc-e2e-push").toFile()
        // Short: the socket's path must fit 104 bytes on macOS.
        val socket = File("/tmp/kce2u-${ProcessHandle.current().pid()}-${Random.nextInt(1 shl 20)}.sock")
        val engineLog = File(root, "engine.log")
        var engine: Process? = null
        try {
            val bin = File(root, "bin").apply { mkdirs() }
            RealEngine.buildEngineWithPushRelay(daemon, go, File(bin, "koecode"), unreachable = "http://127.0.0.1:9")
            val data = File(root, "data")
            val env = mapOf(
                "HOME" to File(root, "home").apply { mkdirs() }.path,
                "KOECODE_APP_DIR" to File(root, "app").apply { mkdirs() }.path,
                "KOECODE_APP_PREFS" to File(root, "app/prefs.plist").path,
                "KOECODE_UPDATE_BASE" to "http://127.0.0.1:9/",
            )
            RealEngine.turnOnLocalNetwork(data)
            engine = ProcessBuilder(
                File(bin, "koecode").path, "serve", "--embedded", "--data-dir", data.path, "--socket", socket.path,
                // Loopback only, on a port the system picks (the link names it; a port chosen here could be taken before
                // the engine binds it), and remote access through a relay that does not exist: nothing leaves this machine.
                "--listen", "127.0.0.1:0", "--tailcat-derp", "127.0.0.1:9", "--name", "e2e-push",
            ).apply { RealEngine.isolate(environment(), env) }.redirectErrorStream(true).redirectOutput(engineLog).start()
            val link = RealEngine.pairingLink(File(bin, "koecode"), data, socket, env, engineLog) { true }
                .let { PairingLink(listOf("127.0.0.1"), it.port, it.spkiSha256, it.token, it.name) }
            runBlocking { withTimeout(90_000) { connected(link) { session, info -> registerAndForget(session, info) } } }
        } catch (e: Throwable) {
            val log = File(root, "data/logs/engine.log").takeIf { it.isFile } ?: engineLog
            System.err.println("engine log:\n" + log.takeIf { it.isFile }?.readText().orEmpty().takeLast(8_000))
            throw e
        } finally {
            engine?.let(RealEngine::stop)
            socket.delete()
            root.deleteRecursively()
        }
    }

    private suspend fun registerAndForget(session: ProtocolSession, info: ConnectionInfo) {
        assertTrue(Capability.PushRelay in info.capabilities, "the engine does not announce push_relay: ${info.capabilities}")
        // An FCM token's alphabet: letters, digits, `_`, `-` and the `:` between its parts.
        val token = "dGVzdC1pbnN0YWxs:APA91b" + "Hq_x-Z9".repeat(20)
        // Taken: the engine keeps it, and asks the relay for its permit. Who holds which registration is the desktop
        // apps' and the CLI's to list (device.list), not a device's.
        val keys = keys()
        // The registration names only the channel: which alerts sound is the engine's own setting (`alert.settings`).
        session.call(RpcMethods.DeviceRegisterPush, DeviceRegisterPushParams(provider = PushProvider.Fcm, token = token, keys = keys))
        // The same token again: taken.
        session.call(RpcMethods.DeviceRegisterPush, DeviceRegisterPushParams(provider = PushProvider.Fcm, token = token, keys = keys))

        val badToken = assertFailsWith<CallException.Remote> {
            session.call(RpcMethods.DeviceRegisterPush, DeviceRegisterPushParams(provider = PushProvider.Fcm, token = "not a token", keys = keys()))
        }
        assertEquals(RpcErrorCode.InvalidParams, badToken.code)
        assertEquals("push_relay_bad_token", badToken.error.detail?.code)
        val badKeys = assertFailsWith<CallException.Remote> {
            session.call(RpcMethods.DeviceRegisterPush, DeviceRegisterPushParams(provider = PushProvider.Fcm, token = token, keys = PushKeys("AAAA", "AAAA")))
        }
        assertEquals("push_relay_bad_keys", badKeys.error.detail?.code)

        val noKeys = assertFailsWith<CallException.Remote> {
            session.call(RpcMethods.DeviceRegisterPush, DeviceRegisterPushParams(provider = PushProvider.Fcm, token = token))
        }
        assertEquals(RpcErrorCode.InvalidParams, noKeys.code, "fcm without keys")

        session.call(RpcMethods.DeviceUnregisterPush, DeviceUnregisterPushParams(provider = PushProvider.Fcm))
        // Again, with nothing registered: still answered.
        session.call(RpcMethods.DeviceUnregisterPush, DeviceUnregisterPushParams(provider = PushProvider.Fcm))
    }

    /** A P-256 public key and an auth secret as the app sends them: base64url, without padding. */
    private fun keys(): PushKeys {
        val pair = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
        val point = (pair.public as ECPublicKey).w
        val uncompressed = byteArrayOf(4) + point.affineX.fixed() + point.affineY.fixed()
        val auth = ByteArray(16).also(SecureRandom()::nextBytes)
        val b64 = Base64.getUrlEncoder().withoutPadding()
        return PushKeys(p256dh = b64.encodeToString(uncompressed), auth = b64.encodeToString(auth))
    }

    private fun java.math.BigInteger.fixed(): ByteArray = toByteArray().takeLast(32).toByteArray().let { ByteArray(32 - it.size) + it }

    private suspend fun connected(link: PairingLink, block: suspend (ProtocolSession, ConnectionInfo) -> Unit) {
        val identity = InMemoryIdentityStore("Android E2E").also { it.getOrCreate() }
        val registry = EngineRegistry(InMemoryPairedEngineStore(emptyList()), identity)
        val dialer = TransportDialer(WebSocketTransport(), identity)
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
        val paired = PairingCoordinator(registry, dialer, ProtocolOpener(), client = { CLIENT }).pair(link)
        val connection = EngineConnection(
            engineId = paired.id,
            registry = registry,
            dialer = dialer,
            opener = ProtocolOpener(),
            client = { CLIENT },
            network = MutableStateFlow(NetworkKind.Wifi),
            parentScope = scope,
        )
        try {
            connection.connect()
            val state = connection.state.first { it is ConnectionState.Connected || it is ConnectionState.Incompatible }
            val info = (state as? ConnectionState.Connected ?: fail("not connected: $state")).info
            block(connection.session.filterNotNull().first(), info)
        } finally {
            connection.disconnect()
            scope.cancel()
        }
    }
}
