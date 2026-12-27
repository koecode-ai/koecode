// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import java.io.IOException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.HttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

/** One app installation of the account, as the service lists it. */
data class AccountDevice(val id: String, val platform: String, val label: String?, val lastActive: Long?, val isThis: Boolean) {
    companion object {
        /** The installations of a JSON list (the account answer's `devices`, `installation_limit`'s), skipping any it cannot read. */
        fun list(value: JsonElement?): List<AccountDevice> = (value as? JsonArray).orEmpty().mapNotNull { item ->
            val o = item as? JsonObject ?: return@mapNotNull null
            AccountDevice(o.string("id") ?: return@mapNotNull null, o.string("platform").orEmpty(), o.string("label"), o.long("last_active"), o.boolean("this") == true)
        }
    }
}

/** The service's account answer. [pro] and the dates are for showing; the app's Pro comes only from verifying [proof]. */
data class AccountAnswer(
    val email: String,
    val pro: Boolean,
    val renewsAt: Long?,
    val endsAt: Long?,
    /** The proof's envelope as JSON text: its signature covers the payload inside it, which goes unchanged. */
    val proof: String?,
    val devices: List<AccountDevice>,
    val serverTime: Long,
    val subscription: String? = null,
    val trialEndsAt: Long? = null,
    val endedAt: Long? = null,
) {
    /** The answer as the app keeps it, sealed. */
    fun toJson(): JsonObject = buildJsonObject {
        put("email", email)
        put("pro", pro)
        renewsAt?.let { put("renews_at", it) }
        endsAt?.let { put("ends_at", it) }
        proof?.let { put("proof", Json.parse(it) ?: JsonNull) }
        put("server_time", serverTime)
        subscription?.let { put("subscription_state", it) }
        trialEndsAt?.let { put("trial_ends_at", it) }
        endedAt?.let { put("ended_at", it) }
    }

    companion object {
        /** From the service's JSON (or the stored one, which has no devices). */
        fun parse(o: JsonObject): AccountAnswer? {
            val serverTime = o.long("server_time") ?: return null
            return AccountAnswer(
                email = o.string("email").orEmpty(),
                pro = o.boolean("pro") == true,
                renewsAt = o.long("renews_at"),
                endsAt = o.long("ends_at"),
                proof = o["proof"]?.takeIf { it is JsonObject }?.toString(),
                devices = AccountDevice.list(o["devices"]),
                serverTime = serverTime,
                subscription = o.string("subscription_state"),
                trialEndsAt = o.long("trial_ends_at"),
                endedAt = o.long("ended_at"),
            )
        }
    }
}

/** What a call to the accounts service gave when it did not succeed. */
sealed class ServiceError : Exception() {
    /** No answer from the service (network, timeout, not an answer of the service). */
    data object Unreachable : ServiceError()

    /** The code is wrong or expired: the single error for both. */
    data object WrongCode : ServiceError()

    /** The account has no free slot. */
    data class InstallationLimit(val limit: Int, val devices: List<AccountDevice>) : ServiceError()

    /** The installation is on no account (signed out, removed or freed). */
    data object NotSignedIn : ServiceError()

    /** The device's clock is too far from the service's. */
    data object ClockSkew : ServiceError()

    /** Over a rate limit; [retryAfter] in seconds. */
    data class RateLimited(val retryAfter: Int?) : ServiceError()

    /** Any other refusal, by its code. */
    data class Refused(val code: String) : ServiceError()

    internal companion object {
        fun of(refusal: Refusal): ServiceError = when (refusal.code) {
            "code_wrong_or_expired" -> WrongCode
            "not_signed_in" -> NotSignedIn
            "rate_limited" -> RateLimited(refusal.retryAfter)
            "clock_skew" -> ClockSkew
            "installation_limit" -> AccountDevice.list(refusal.body["devices"]).let { devices ->
                InstallationLimit(refusal.body.long("limit")?.toInt() ?: devices.size, devices)
            }
            else -> Refused(refusal.code)
        }
    }
}

/**
 * What a registration with the push relay gave when it did not succeed, read as its contract says («Request errors»):
 * by the HTTP status, never by the accounts service's codes.
 */
sealed class RelayError : Exception() {
    /** Not reached, or the relay busy or failing (429, 5xx): asked again at a later occasion, not before [retryAfter] seconds. */
    data class Transient(val retryAfter: Int?) : RelayError()

    /** Refused (`not_entitled`, a bad request…): not asked again until the request changes. */
    data class Refused(val code: String) : RelayError()
}

/** One permit of the relay for one engine: its envelope as JSON text, and when it expires (the relay's clock, Unix seconds). */
data class RelayPermit(val permit: String, val expiresAt: Long)

/** A service's answer that is not a success, in the error shape both services share (`{"error":{"code":…}}`). */
internal class Refusal(val status: Int, val code: String, val body: JsonObject, val retryAfter: Int?) : Exception()

/**
 * The signed-request client of the app routes (`/v1/app/…`), and of the push relay's registration. Every call is signed by the
 * installation [key]; no bearer token exists. Only the routes a phone may use are here: buying and managing a subscription
 * are available only on computers.
 */
class AccountClient(
    val config: AccountConfig,
    val key: InstallationKey,
    private val http: OkHttpClient,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    /** The device's clock, Unix seconds. */
    private val now: () -> Long,
) {
    /** Asks for a code to [email]. The answer is the same for every address. */
    suspend fun startSignIn(email: String, platform: String, label: String?, locale: String?) {
        call("/v1/app/login/start", buildJsonObject {
            put("email", email)
            put("platform", platform)
            label?.takeIf { it.isNotEmpty() }?.let { put("label", it.take(LABEL_LIMIT)) }
            locale?.let { put("locale", it) }
        })
    }

    /** Finishes the sign-in with the mailed code: the account answer. A phone never names the address: it opens no account. */
    suspend fun finishSignIn(code: String, replacement: String? = null): AccountAnswer {
        val answer = call("/v1/app/login/finish", buildJsonObject {
            put("code", code)
            replacement?.let { put("replace_device_id", it) }
        })
        return (answer["account"] as? JsonObject)?.let(AccountAnswer::parse) ?: throw ServiceError.Refused("bad_answer")
    }

    suspend fun account(): AccountAnswer = AccountAnswer.parse(call("/v1/app/account", null)) ?: throw ServiceError.Refused("bad_answer")

    suspend fun removeDevice(id: String) {
        call("/v1/app/devices/remove", buildJsonObject { put("device_id", id) })
    }

    suspend fun signOut() {
        call("/v1/app/logout", null)
    }

    suspend fun signOutEverywhere() {
        call("/v1/app/logout/all", null)
    }

    /**
     * Registers this device's FCM destination with the relay in account mode, with the account's [proof], for the
     * [engines] (SPKI fingerprints, lower-case hex): each engine's permit, by fingerprint. Signed by the same
     * installation key, for the relay's audience. More engines than the relay takes in one request go in several,
     * with the same proof and destination. Its failures are [RelayError]s.
     */
    suspend fun registerPush(relay: RelayConfig, proof: String, token: String, engines: List<String>): Map<String, RelayPermit> {
        val entitlement = Json.parse(proof) as? JsonObject ?: throw RelayError.Refused("bad_proof")
        val permits = HashMap<String, RelayPermit>()
        for (chunk in engines.chunked(relay.maxEngines.coerceAtLeast(1))) {
            val body = buildJsonObject {
                put("entitlement", entitlement)
                put("platform", "fcm")
                put("token", token)
                put("engines", JsonArray(chunk.map(::JsonPrimitive)))
            }
            val answer = try {
                send("/v1/register", body, relay.baseUrl, relay.audience)
            } catch (refusal: Refusal) {
                throw if (refusal.status == 429 || refusal.status >= 500) RelayError.Transient(refusal.retryAfter) else RelayError.Refused(refusal.code)
            } catch (_: ServiceError) {
                throw RelayError.Transient(null)
            }
            for (item in (answer["permits"] as? JsonArray).orEmpty()) {
                val o = item as? JsonObject ?: continue
                val engine = o.string("engine")?.takeIf { it in chunk } ?: continue
                val permit = (o["permit"] as? JsonObject)?.toString() ?: continue
                permits[engine] = RelayPermit(permit, o.long("expires_at") ?: continue)
            }
        }
        return permits
    }

    /** One signed POST to the accounts service; its refusals are [ServiceError]s. */
    private suspend fun call(path: String, body: JsonObject?): JsonObject = try {
        send(path, body, config.baseUrl, config.audience)
    } catch (refusal: Refusal) {
        throw ServiceError.of(refusal)
    }

    /**
     * One signed POST to [base], for [audience]. As both services' contracts say, it is sent once more on
     * `clock_skew` with the service's time and on `replayed` with a fresh nonce. Throws [ServiceError.Unreachable]
     * when no answer of the service came, else a [Refusal].
     */
    private suspend fun send(path: String, body: JsonObject?, base: HttpUrl, audience: String, offset: Long = 0, again: Boolean = true): JsonObject {
        val bytes = body?.toString()?.toByteArray(Charsets.UTF_8) ?: ByteArray(0)
        val url = base.newBuilder().encodedPath(path).build()
        val request = Request.Builder().url(url)
            .post(bytes.toRequestBody(if (body != null) JSON else null))
            .apply { SignedRequest.headers(key, audience, "POST", path, bytes, now() + offset).forEach { (k, v) -> header(k, v) } }
            .build()
        val (status, text, retryHeader) = withContext(io) {
            try {
                http.newCall(request).execute().use { Triple(it.code, it.body.string(), it.header("Retry-After")) }
            } catch (_: IOException) {
                throw ServiceError.Unreachable
            }
        }
        val answer = Json.parseObject(text) ?: JsonObject(emptyMap())
        if (status in 200..299) return answer
        // Anything but the error shape is not the service's answer.
        val error = answer["error"] as? JsonObject
        val code = error?.string("code") ?: throw ServiceError.Unreachable
        if (again && code == "clock_skew") {
            error.long("server_time")?.let { serverTime -> return send(path, body, base, audience, serverTime - now(), again = false) }
        }
        if (again && code == "replayed") return send(path, body, base, audience, offset, again = false)
        throw Refusal(status, code, error, error.long("retry_after")?.toInt() ?: retryHeader?.toIntOrNull())
    }

    private companion object {
        val JSON = "application/json".toMediaType()
        const val LABEL_LIMIT = 64
    }
}
