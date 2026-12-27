// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import java.security.MessageDigest
import java.util.Base64
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.bouncycastle.crypto.params.Ed25519PublicKeyParameters
import org.bouncycastle.crypto.signers.Ed25519Signer

/**
 * The rule for «has Pro»: the verdict on a proof from the accounts service (the signed object
 * `koecode.entitlement.v1`, bound to this installation's key) for one Pro feature.
 *
 * The rule is not written here first: it is the shared table `assets/pro/proof-cases.json`, generated from the
 * service's Go reference, which this verifier must pass row by row (`ProProofCasesTest`), as the Apple apps' does.
 */
object ProProof {
    /** How far the device's clock may be from the service's, both ways (`skew_seconds`). */
    const val SKEW: Long = 300

    /** Several engines at once: the app's engine lock. */
    const val MULTI_ENGINE: String = "multi_engine"

    /** Alerts through the push relay: registering with it. */
    const val PUSH: String = "push"

    /** The only kind of proof that is Pro (`pro_kind`): an account's subscription, its first paid days included. */
    const val PRO_KIND: String = "paid"
    const val OBJECT_TYPE: String = "koecode.entitlement.v1"

    /** The kid of the test-only signing key, whose seed is public: trusted only when the build allows it. */
    const val TEST_ONLY_KEY_ID: String = "135547a67a1c85f0"

    enum class Reason(val code: String) {
        UnknownKey("unknown_key"),
        BadSignature("bad_signature"),
        Malformed("malformed"),
        WrongType("wrong_type"),
        NotBound("not_bound"),
        NoFeature("no_feature"),
        NotYetValid("not_yet_valid"),
        NotPro("not_pro"),
    }

    sealed interface Verdict {
        /** The table's name of the verdict. */
        val name: String

        data object Valid : Verdict {
            override val name = "valid"
        }

        data object Expired : Verdict {
            override val name = "expired"
        }

        data class Invalid(val reason: Reason) : Verdict {
            override val name = "invalid"
        }
    }

    /** The verdict, with when the proof stops counting (its `exp`, Unix seconds) once its signature and fields are good. */
    data class Checked(val verdict: Verdict, val expiresAt: Long?) {
        companion object {
            fun refused(reason: Reason) = Checked(Verdict.Invalid(reason), null)
        }
    }

    /**
     * An Ed25519 key of the service, from its published form `ed25519:<base64>`, with its kid (lower-case hex of the
     * first 8 bytes of the SHA-256 of the raw key). Null for anything else.
     */
    class PinnedKey private constructor(val kid: String, internal val raw: ByteArray) {
        companion object {
            fun parse(published: String): PinnedKey? {
                val text = published.trim()
                if (!text.startsWith(PREFIX)) return null
                val raw = runCatching { Base64.getDecoder().decode(text.removePrefix(PREFIX)) }.getOrNull() ?: return null
                if (raw.size != Ed25519PublicKeyParameters.KEY_SIZE) return null
                return PinnedKey(sha256(raw).copyOf(8).toHex(), raw)
            }

            private const val PREFIX = "ed25519:"
        }
    }

    /**
     * The verdict on [envelope] (its JSON; the signature covers the payload inside it) for the installation whose key
     * fingerprint is [installation] (64 lower-case hex digits), with the service's [keys], at the device's [now]
     * (Unix seconds), for one Pro [feature] ([MULTI_ENGINE] or [PUSH]).
     */
    fun check(envelope: String, installation: String, keys: List<PinnedKey>, allowTestKey: Boolean, now: Long, feature: String): Checked {
        val env = Json.parseObject(envelope) ?: return Checked.refused(Reason.Malformed)
        val kid = env.string("kid")?.takeIf { it.isNotEmpty() } ?: return Checked.refused(Reason.Malformed)
        val payload = env.string("payload")?.let(::base64)?.takeIf { it.isNotEmpty() } ?: return Checked.refused(Reason.Malformed)
        val sig = env.string("sig")?.let(::base64)?.takeIf { it.size == 64 } ?: return Checked.refused(Reason.Malformed)

        val key = keys.filter { allowTestKey || it.kid != TEST_ONLY_KEY_ID }.firstOrNull { it.kid == kid }
            ?: return Checked.refused(Reason.UnknownKey)
        val verifier = Ed25519Signer().apply {
            init(false, Ed25519PublicKeyParameters(key.raw, 0))
            val bytes = signedBytes(OBJECT_TYPE, kid, payload)
            update(bytes, 0, bytes.size)
        }
        if (!verifier.verifySignature(sig)) return Checked.refused(Reason.BadSignature)

        val fields = Json.parseObject(String(payload, Charsets.UTF_8)) ?: return Checked.refused(Reason.Malformed)
        if (integer(fields["v"]) != 1L) return Checked.refused(Reason.Malformed)
        if (fields.string("typ") != OBJECT_TYPE) return Checked.refused(Reason.WrongType)
        val iat = integer(fields["iat"])
        val exp = integer(fields["exp"])
        if (iat == null || exp == null || exp <= iat) return Checked.refused(Reason.Malformed)
        if (iat > now + SKEW) return Checked.refused(Reason.NotYetValid)

        val identity = fields.string("identity")
        val kind = fields.string("kind")
        if (identity == null || !isFingerprint(identity) ||
            !fields.string("engine_id").equals(derivedEngineId(identity), ignoreCase = true) ||
            (kind != "trial" && kind != PRO_KIND)
        ) {
            return Checked.refused(Reason.Malformed)
        }
        val features = (fields["features"] as? JsonArray)?.let { list ->
            list.map { (it as? JsonPrimitive)?.takeIf { p -> p.isString }?.content ?: return@let emptyList() }
        }.orEmpty()

        if (identity != installation) return Checked.refused(Reason.NotBound)
        if (kind != PRO_KIND) return Checked.refused(Reason.NotPro)
        if (feature !in features) return Checked.refused(Reason.NoFeature)
        return Checked(if (now >= exp + SKEW) Verdict.Expired else Verdict.Valid, exp)
    }

    /** What an Ed25519 signature of a signed object covers: `"KoeCode signed object v1\0" + typ + "\0" + kid + "\0" + payload`. */
    fun signedBytes(type: String, kid: String, payload: ByteArray): ByteArray =
        "KoeCode signed object v1\u0000$type\u0000$kid\u0000".toByteArray(Charsets.UTF_8) + payload

    /** The engine_id the service derives from a fingerprint: a version 8 UUID from its first 16 bytes, upper case. */
    fun derivedEngineId(fingerprint: String): String {
        val bytes = fingerprint.hexBytes().take(16).toMutableList()
        if (bytes.size != 16) return ""
        bytes[6] = ((bytes[6].toInt() and 0x0f) or 0x80).toByte()
        bytes[8] = ((bytes[8].toInt() and 0x3f) or 0x80).toByte()
        val hex = bytes.toByteArray().toHex().uppercase()
        return listOf(hex.substring(0, 8), hex.substring(8, 12), hex.substring(12, 16), hex.substring(16, 20), hex.substring(20)).joinToString("-")
    }

    /** 64 lower-case hex digits. */
    fun isFingerprint(text: String): Boolean = text.length == 64 && text.all { it in '0'..'9' || it in 'a'..'f' }

    private fun base64(text: String): ByteArray? = runCatching { Base64.getDecoder().decode(text) }.getOrNull()

    /** A JSON integer, as the service's decoder takes it: a whole number, never a string or a fraction. */
    private fun integer(value: JsonElement?): Long? {
        val primitive = value as? JsonPrimitive ?: return null
        if (primitive.isString) return null
        primitive.content.toLongOrNull()?.let { return it }
        val double = primitive.content.toDoubleOrNull() ?: return null
        return if (double == Math.rint(double) && Math.abs(double) < 9.0e15) double.toLong() else null
    }
}

/** The app's Pro, one of the five states of the shared table. Every lock reads only `== Pro`. */
enum class ProState(val code: String) {
    SignedOut("signed_out"),
    Pro("pro"),
    NoPro("no_pro"),
    Unreachable("unreachable"),
    ClockWrong("clock_wrong"),
    ;

    /** What the app knows when it decides its state. */
    data class Inputs(
        /** The installation is signed in to an account. */
        val signedIn: Boolean,
        /** The verdict on the stored proof; null when there is none. */
        val proof: ProProof.Verdict?,
        /** The last call to the service got an answer from it. */
        val reached: Boolean,
        /** The `server_time` of that answer (Unix seconds); read only when it was reached. */
        val serverTime: Long,
        /** The device's clock, Unix seconds. */
        val now: Long,
    )

    companion object {
        /**
         * The rule of the table's `states`: signed out; pro with a valid proof; when the service was reached,
         * clock_wrong if the proof it sent is expired by a device clock more than the skew ahead of the service's,
         * else no_pro; and unreachable when it was not reached.
         */
        fun of(inputs: Inputs): ProState = when {
            !inputs.signedIn -> SignedOut
            inputs.proof == ProProof.Verdict.Valid -> Pro
            !inputs.reached -> Unreachable
            inputs.proof == ProProof.Verdict.Expired && inputs.now > inputs.serverTime + ProProof.SKEW -> ClockWrong
            else -> NoPro
        }
    }
}

internal fun sha256(bytes: ByteArray): ByteArray = MessageDigest.getInstance("SHA-256").digest(bytes)

internal fun ByteArray.toHex(): String = joinToString("") { "%02x".format(it) }

internal fun String.hexBytes(): ByteArray {
    val out = ArrayList<Byte>()
    var i = 0
    while (i + 2 <= length) {
        out += (substring(i, i + 2).toIntOrNull(16) ?: break).toByte()
        i += 2
    }
    return out.toByteArray()
}

/** The few JSON reads the account needs, never throwing. */
internal object Json {
    val format = kotlinx.serialization.json.Json { ignoreUnknownKeys = true }

    fun parse(text: String): JsonElement? = runCatching { format.parseToJsonElement(text) }.getOrNull()

    fun parseObject(text: String): JsonObject? = parse(text) as? JsonObject
}

internal fun JsonObject.string(name: String): String? = (this[name] as? JsonPrimitive)?.takeIf { it.isString }?.content

internal fun JsonObject.long(name: String): Long? = (this[name] as? JsonPrimitive)?.takeIf { !it.isString }?.content?.toLongOrNull()

internal fun JsonObject.boolean(name: String): Boolean? = (this[name] as? JsonPrimitive)?.takeIf { !it.isString }?.content?.toBooleanStrictOrNull()
