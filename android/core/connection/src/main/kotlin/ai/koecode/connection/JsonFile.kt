// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import java.io.File
import java.io.IOException
import java.nio.file.AtomicMoveNotSupportedException
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json

/**
 * A value kept in a JSON file of the app's private storage. Every [save] replaces the file atomically
 * (written to `<name>.tmp`, then moved over it). A file that cannot be read is moved aside
 * (`<name>.corrupt`, logged as [unreadableEvent]) and [load] gives null, rather than letting the next
 * save overwrite it. Blocking: call it off the main thread.
 */
class JsonFile<T>(
    private val file: File,
    private val serializer: KSerializer<T>,
    private val unreadableEvent: String,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) {
    /** The value in the file; null when there is none, or it could not be read. */
    fun load(): T? {
        if (!file.exists()) return null
        return try {
            json.decodeFromString(serializer, file.readText())
        } catch (e: Exception) {
            if (e !is SerializationException && e !is IllegalArgumentException && e !is IOException) throw e
            val aside = File(file.parentFile, "${file.name}.corrupt")
            logger.log(unreadableEvent, "file" to file.name, "error" to e.message, "moved_to" to aside.name)
            file.renameTo(aside)
            null
        }
    }

    /** Replaces the file with [value]. Throws [IOException]. */
    fun save(value: T) {
        file.parentFile?.mkdirs()
        val temp = File(file.parentFile, "${file.name}.tmp")
        temp.writeText(json.encodeToString(serializer, value))
        try {
            Files.move(temp.toPath(), file.toPath(), StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE)
        } catch (_: AtomicMoveNotSupportedException) {
            Files.move(temp.toPath(), file.toPath(), StandardCopyOption.REPLACE_EXISTING)
        }
    }

    private companion object {
        val json = Json {
            ignoreUnknownKeys = true
            prettyPrint = true
            encodeDefaults = true
        }
    }
}
