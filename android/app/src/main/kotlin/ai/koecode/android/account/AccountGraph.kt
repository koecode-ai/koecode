// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.account

import ai.koecode.account.Account
import ai.koecode.account.AccountConfig
import ai.koecode.account.AccountDeviceInfo
import ai.koecode.account.AccountLog
import ai.koecode.account.ProServices
import ai.koecode.account.RelayConfig
import ai.koecode.android.BuildConfig
import ai.koecode.android.connection.KeystoreSecretCipher
import ai.koecode.connection.ConnectionLogger
import android.content.Context
import android.os.Build
import java.io.File
import java.util.Locale
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient

/**
 * The KoeCode account of the app: which service it talks to, its installation key in the
 * Keystore, its record sealed in `noBackupFilesDir/account`, and the one [account] every Pro lock reads.
 *
 * A release build talks only to the services of `assets/pro/services.json` (written into the assets at build) and
 * trusts only the service's published keys. A debug build also trusts the test-only key and, on the emulator, may
 * be pointed at `appsim`: the connection details, put in `noBackupFilesDir/account` as
 * [DEBUG_SERVICE] and [DEBUG_RELAY] (`adb shell run-as`).
 */
class AccountGraph(
    context: Context,
    scope: CoroutineScope,
    io: CoroutineDispatcher,
    logger: ConnectionLogger,
) {
    private val folder = File(context.noBackupFilesDir, SealedAccountStore.FOLDER)

    val services: ProServices = context.assets.open(SERVICES_ASSET).use { stream ->
        checkNotNull(ProServices.parse(stream.readBytes().decodeToString())) { "$SERVICES_ASSET is unreadable: the build writes it" }
    }

    private val config: AccountConfig = debugReady(DEBUG_SERVICE)?.let { ready ->
        ready.baseUrl()?.let { AccountConfig.local(it, ready.audience(), ready.keys(), BuildConfig.DEBUG) }
    } ?: AccountConfig.release(services, BuildConfig.DEBUG)

    /** The push relay this build registers with (account mode). */
    val relay: RelayConfig = debugReady(DEBUG_RELAY)?.let { ready ->
        ready.baseUrl()?.let { RelayConfig.local(services, it, ready.audience(), BuildConfig.DEBUG) }
    } ?: services.releasePushRelay

    private val http = OkHttpClient.Builder().callTimeout(15, TimeUnit.SECONDS).build()

    val account: Account = Account(
        config = config,
        store = SealedAccountStore(File(folder, SealedAccountStore.FILE_NAME), KeystoreSecretCipher(SealedAccountStore.CIPHER_ALIAS), logger),
        key = { KeystoreInstallationKey.load() },
        http = http,
        device = AccountDeviceInfo(PLATFORM, Build.MODEL?.takeIf { it.isNotBlank() }, { Locale.getDefault().language }),
        scope = scope,
        io = io,
        log = accountLog(logger),
    )

    init {
        // The Keystore and the file are read off the main thread; the free engine never waits for any of it.
        scope.launch(io) {
            account.load()
            account.start()
        }
    }

    /** A ready file of appsim, only in a debug build. */
    private fun debugReady(name: String): JsonObject? {
        if (!BuildConfig.DEBUG) return null
        val file = File(folder, name).takeIf { it.isFile } ?: return null
        return runCatching { Json.parseToJsonElement(file.readText()) as? JsonObject }.getOrNull()
    }

    private fun JsonObject.baseUrl() = (get("base_url") as? JsonPrimitive)?.content?.toHttpUrlOrNull()

    private fun JsonObject.audience() = (get("audience") as? JsonPrimitive)?.content.orEmpty()

    /** `keys` as appsim writes them (`{"kid", "public_key"}`) or as published (`ed25519:<base64>`). */
    private fun JsonObject.keys(): List<String> = runCatching {
        get("keys")?.jsonArray?.map { item -> (item as? JsonObject)?.get("public_key")?.jsonPrimitive?.content ?: item.jsonPrimitive.content }
    }.getOrNull().orEmpty()

    companion object {
        /** What the account logs goes to the app's logger: its events and state names, never the address, a code or a proof. */
        fun accountLog(logger: ConnectionLogger): AccountLog = AccountLog { event, fields -> logger.log(event, fields) }

        const val PLATFORM: String = "android"
        const val SERVICES_ASSET: String = "pro/services.json"
        const val DEBUG_SERVICE: String = "debug-service.json"
        const val DEBUG_RELAY: String = "debug-relay.json"
    }
}
