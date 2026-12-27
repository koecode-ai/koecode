// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.connection.tls.ServerTrustPolicy
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.hexToBytes
import ai.koecode.connection.transport.Endpoint
import ai.koecode.koewire.EngineColor
import java.io.File
import java.io.IOException
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import kotlinx.serialization.Contextual
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.modules.SerializersModule

/**
 * A paired engine (`PairedMac` on iOS), as stored in the app's private JSON file.
 *
 * - [id]: the engine's `engine_id`.
 * - [routes]: direct destinations. [port] remains the original service port.
 * - [spkiPin]: the SHA-256 of the host's SPKI, hex: the only check of the server on every connection.
 * - [deviceId]: this device's id on the host (null when the host gives none).
 * - [addedAt], [lastConnectedAt]: milliseconds since 1970-01-01 UTC.
 * - [remote]: the Tailcat address and this device's node key for the engine (secrets, written only
 *   sealed by the store's [SecretCipher]); null without them.
 * - [color]: the engine's colour (`EngineInfo.engine_color`) as it last said it, so the lists show it while the
 *   engine is offline; null until an engine with colours connects, and for a value this app does not know.
 */
@Serializable
data class PairedEngine(
    val id: String,
    val name: String,
    val routes: DirectRoutes,
    val port: Int,
    val spkiPin: String,
    val deviceId: String? = null,
    val addedAt: Long,
    val lastConnectedAt: Long? = null,
    @Contextual val remote: RemoteRoute? = null,
    val color: EngineColor? = null,
) {
    init {
        require(id.isNotBlank()) { "No id" }
        require(id.none { it.isWhitespace() || it.isISOControl() })
        require(deviceId == null || (deviceId.isNotBlank() && deviceId.none { it.isISOControl() }))
        Endpoint.requirePort(port)
        require(spkiPin.length == Spki.PIN_BYTES * 2 && spkiPin.all { it in "0123456789abcdefABCDEF" })
    }

    val localHost: String? get() = routes.rows.firstOrNull()?.host
    val remoteHost: String? get() = (routes.additional ?: routes.candidate)?.host

    val spkiSha256: ByteArray get() = spkiPin.hexToBytes()

    /** The engine's Tailcat address, a secret: null when it has no remote access (or it is not known yet). */
    val tailcat: String? get() = remote?.tailcat

    /** This engine with its secrets dropped (what leaves the registry when it is unpaired). */
    fun withoutRemote(): PairedEngine = copy(remote = null)

    val trust: ServerTrustPolicy.Pinned get() = ServerTrustPolicy.Pinned(spkiSha256)

    /** Learning destinations must not interrupt the session that reported them. */
    fun dialsDifferently(other: PairedEngine): Boolean =
        spkiPin != other.spkiPin || port != other.port || deviceId != other.deviceId ||
            (other.routes.source != RouteSource.Engine && routes != other.routes)
}

/** [this] when it is a colour this app knows; null for none, or for a value of a newer engine. */
internal fun EngineColor?.known(): EngineColor? = this?.takeIf { it.isKnown }

/** The network the device is on (`ConnectivityManager.NetworkCallback` in `app`). */
enum class NetworkKind {
    Wifi,
    Cellular,

    /** Ethernet, VPN only… treated as a LAN. */
    Other,
    None,
    ;

    /** There is a network with internet. */
    val isOnline: Boolean get() = this != None
}

/** Where the paired engines are kept. */
interface PairedEngineStore {
    /** A recoverable original can still depend on the device identity. */
    val hasRecovery: Boolean get() = false

    fun load(): List<PairedEngine>

    /** Replaces everything stored with [engines]. Throws [IOException]. */
    fun save(engines: List<PairedEngine>)
}

/** The paired engines in memory (tests; a device without storage). */
class InMemoryPairedEngineStore(initial: List<PairedEngine> = emptyList()) : PairedEngineStore {
    @Volatile private var engines: List<PairedEngine> = initial

    override fun load(): List<PairedEngine> = engines

    override fun save(engines: List<PairedEngine>) {
        this.engines = engines.toList()
    }
}

/**
 * Private, backup-excluded registry. Read each entry separately and migrate before the first
 * mutation. A newer schema is read-only. Recovery copies use the same exclusions as the file.
 */
class JsonFilePairedEngineStore(
    private val file: File,
    secrets: SecretCipher? = null,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) : PairedEngineStore {
    @Serializable
    private data class Contents(val version: Int, val engines: List<JsonElement>)

    private val backup = File(file.parentFile, "${file.name}.corrupt")
    override val hasRecovery: Boolean get() = backup.exists()
    private var loaded = false
    private var blocked = false
    private var needsBackup = false
    private val unavailable = mutableMapOf<Pair<String, String>, JsonElement>()

    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
        serializersModule = SerializersModule {
            contextual(RemoteRoute::class, SealedRemoteRouteSerializer(secrets) { what, e ->
                logger.log("engine_store_remote_unreadable", "step" to what, "error" to e::class.simpleName)
            })
        }
    }

    @Synchronized
    override fun load(): List<PairedEngine> {
        loaded = true
        blocked = false
        needsBackup = false
        unavailable.clear()
        if (Files.notExists(file.toPath())) return emptyList()
        val contents = try {
            val root = json.parseToJsonElement(file.readText()) as? JsonObject
            val version = (root?.get("version") as? JsonPrimitive)?.intOrNull
            if (version != null && version !in 1..VERSION) {
                blocked = true
                logger.log("engine_store_unsupported")
                return emptyList()
            }
            json.decodeFromJsonElement(Contents.serializer(), requireNotNull(root))
        } catch (_: IOException) {
            blocked = true
            logger.log("engine_store_unreadable")
            return emptyList()
        } catch (_: IllegalArgumentException) {
            // Keep the original in place until a successful write has secured a recovery copy.
            needsBackup = true
            logger.log("engine_store_unreadable")
            return emptyList()
        }
        val engines = contents.engines.mapNotNull { decode(it, contents.version) }.distinctBy { it.id }
        needsBackup = contents.engines.size != engines.size
        if (contents.version < VERSION && !blocked) {
            try {
                save(engines)
            } catch (_: IOException) {
                logger.log("engine_store_migration_deferred")
            }
        }
        return engines
    }

    @Synchronized
    override fun save(engines: List<PairedEngine>) {
        if (!loaded) load()
        if (blocked) throw IOException("Unreadable or unsupported engine registry")
        val encoded = engines.map { engine ->
            val entry = json.encodeToJsonElement(PairedEngine.serializer(), engine) as JsonObject
            val sealed = unavailable[engine.id to engine.spkiPin]
            if (sealed == null || engine.remote != null) entry else JsonObject(entry + ("remote" to sealed))
        }
        val bytes = json.encodeToString(Contents.serializer(), Contents(VERSION, encoded)).encodeToByteArray()
        file.parentFile?.mkdirs()
        val temp = File(file.parentFile, "${file.name}.tmp")
        if (needsBackup || engines.any { it.remote != null && (it.id to it.spkiPin) in unavailable }) {
            if (!backup.exists()) {
                temp.outputStream().use { out ->
                    file.inputStream().use { it.copyTo(out) }
                    out.fd.sync()
                }
                Files.move(temp.toPath(), backup.toPath(), StandardCopyOption.ATOMIC_MOVE)
            }
            if (!backup.readBytes().contentEquals(file.readBytes())) throw IOException("Recovery copy already in use")
        }
        temp.outputStream().use {
            it.write(bytes)
            it.fd.sync()
        }
        Files.move(temp.toPath(), file.toPath(), StandardCopyOption.ATOMIC_MOVE, StandardCopyOption.REPLACE_EXISTING)
        needsBackup = false
        unavailable.keys.retainAll(engines.filter { it.remote == null }.map { it.id to it.spkiPin }.toSet())
    }

    private fun decode(entry: JsonElement, version: Int): PairedEngine? {
        val fields = entry as? JsonObject
        val kind = (fields?.get("kind") as? JsonPrimitive)?.contentOrNull
        if (kind != null && kind != "engine") {
            logger.log("engine_store_entry_dropped", "reason" to "kind")
            return null
        }
        return try {
            requireNotNull(fields)
            val routes = fields["routes"] as? JsonObject
            val routeVersion = (routes?.get("version") as? JsonPrimitive)?.intOrNull
            if (routeVersion != null && routeVersion != 1) {
                blocked = true
                return null
            }
            if (version == VERSION) require(routeVersion == 1)
            val row = if (version == 1) migrate(fields) else fields
            val engine = json.decodeFromJsonElement(PairedEngine.serializer(), row)
            if (engine.remote === RemoteRoute.UNREADABLE) {
                unavailable[engine.id to engine.spkiPin] = fields.getValue("remote")
                engine.copy(remote = null, color = engine.color.known())
            } else engine.copy(color = engine.color.known())
        } catch (_: IllegalArgumentException) {
            logger.log("engine_store_entry_dropped", "reason" to "unreadable")
            null
        }
    }

    private fun migrate(fields: JsonObject): JsonObject {
        val port = requireNotNull((fields["port"] as? JsonPrimitive)?.intOrNull)
        fun route(key: String): DirectRoute? {
            val value = fields[key] ?: return null
            if (value == JsonNull) return null
            require(value is JsonPrimitive && value.isString)
            return value.content.takeIf { it.isNotBlank() }?.let { DirectRoute(it, port) }
        }
        val local = route("localHost")
        val remote = route("remoteHost")
        val routes = DirectRoutes(RouteSource.Legacy, listOfNotNull(local, remote), candidate = remote)
        return JsonObject(fields + ("routes" to json.encodeToJsonElement(DirectRoutes.serializer(), routes)))
    }

    companion object {
        const val FILE_NAME: String = "paired_engines.json"
        const val VERSION: Int = 2
    }
}
