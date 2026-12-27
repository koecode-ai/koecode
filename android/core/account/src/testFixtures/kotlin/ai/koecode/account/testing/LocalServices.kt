// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account.testing

import ai.koecode.account.InstallationKey
import java.io.File
import java.nio.file.Files
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

/** An installation key in memory (the tests'; the app's is in the Keystore): P-256, DER ECDSA signatures. */
class SoftwareInstallationKey(private val pair: KeyPair = generate()) : InstallationKey {
    override val spki: ByteArray = pair.public.encoded

    override fun sign(message: ByteArray): ByteArray =
        Signature.getInstance("SHA256withECDSA").run {
            initSign(pair.private)
            update(message)
            sign()
        }

    private companion object {
        fun generate(): KeyPair = KeyPairGenerator.getInstance("EC").run {
            initialize(ECGenParameterSpec("secp256r1"))
            generateKeyPair()
        }
    }
}

/** One loopback process per test for both account and notification requests. */
class LocalService private constructor(private val process: Process, private val folder: File, val ready: JsonObject) : AutoCloseable {
    val baseUrl: HttpUrl = ready.getValue("base_url").jsonPrimitive.content.toHttpUrl()
    val audience: String = ready["audience"]?.jsonPrimitive?.content.orEmpty()

    val pushAudience: String get() = ready.getValue("push_audience").jsonPrimitive.content

    /** A control call under `/_local/`: POST, JSON in and out. */
    fun control(path: String, body: Map<String, String>): JsonObject {
        val json = JsonObject(body.mapValues { (_, v) -> JsonPrimitive(v) }).toString()
        val request = Request.Builder().url(baseUrl.newBuilder().encodedPath(path).build())
            .post(json.toRequestBody("application/json".toMediaType())).build()
        return http.newCall(request).execute().use { response ->
            check(response.code == 200) { "$path: HTTP ${response.code}" }
            Json.parseToJsonElement(response.body.string()).jsonObject
        }
    }

    /** Stops the service: the app then cannot reach it. */
    override fun close() {
        process.destroy()
        process.waitFor(5, TimeUnit.SECONDS)
        folder.deleteRecursively()
    }

    companion object {
        val http = OkHttpClient()

        private val daemon = File(System.getProperty("koecode.daemonDir"))
        private val buildDir = File(System.getProperty("koecode.serviceBuildDir") ?: "build/account-services")

        private val go: String? by lazy {
            (System.getenv("PATH").orEmpty().split(File.pathSeparator) + listOf("/opt/homebrew/bin", "/usr/local/go/bin", "/usr/local/bin"))
                .map { File(it, "go") }.firstOrNull { it.canExecute() }?.path
        }

        private const val command = "appsim"
        private val binary by lazy {
            val out = File(buildDir, "$command/$command")
            val p = ProcessBuilder(checkNotNull(go) { "Go is required for appsim" }, "build", "-o", out.path, "./tools/$command").directory(daemon)
                .redirectErrorStream(true).start()
            val said = p.inputStream.bufferedReader().readText()
            check(p.waitFor() == 0) { "go build of $command failed: $said" }
            out
        }

        fun start(): LocalService {
            val folder = Files.createTempDirectory(command).toFile()
            val ready = File(folder, "ready.json")
            val log = File(folder, "$command.log")
            val process = ProcessBuilder(binary.path, "-ready", ready.path).directory(daemon)
                .redirectOutput(ProcessBuilder.Redirect.DISCARD).redirectError(log).start()
            val deadline = System.currentTimeMillis() + 20_000
            while (System.currentTimeMillis() < deadline) {
                val parsed = runCatching { Json.parseToJsonElement(ready.readText()).jsonObject }.getOrNull()
                if (parsed != null) return LocalService(process, folder, parsed)
                Thread.sleep(50)
            }
            process.destroy()
            error("$command did not get ready: ${log.readText()}")
        }
    }
}

class BillingLocal : AutoCloseable {
    val service: LocalService = LocalService.start()

    /** The service's public keys, `ed25519:<base64>`. */
    val keys: List<String> = service.ready["keys"]!!.jsonArray.map { it.jsonObject.getValue("public_key").jsonPrimitive.content }

    /** An account with a paid subscription for [email]; its id. */
    fun checkout(email: String): String =
        service.control("/_local/checkout", mapOf("plan" to "monthly", "email" to email)).getValue("account_id").jsonPrimitive.content

    /** Sets the account's subscription to a Stripe status. */
    fun setSubscription(accountId: String, status: String) {
        service.control("/_local/subscription", mapOf("account_id" to accountId, "status" to status))
    }

    fun code(email: String, previous: String? = null): String? =
        service.control("/_local/email/last", mapOf("email" to email)).getValue("code").jsonPrimitive.content
            .takeIf { it.isNotEmpty() && it != previous }

    /** How many registrations reached the relay, answered or refused. */
    fun registrations(): Int = service.control("/_local/calls", emptyMap()).getValue("register").jsonPrimitive.content.toInt()

    override fun close() = service.close()
}
