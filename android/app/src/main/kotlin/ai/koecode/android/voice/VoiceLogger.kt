// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.BuildConfig
import ai.koecode.connection.ConnectionLogger
import android.os.SystemClock
import android.util.Log
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * The voice services' events: one JSON object per line in logcat,
 * under [LogcatVoiceLogger.TAG]. The same interface as the connection layer's, with its `NONE` and its
 * `log(event, vararg fields)` (`ai.koecode.connection.log`).
 */
typealias VoiceLogger = ConnectionLogger

/**
 * [VoiceLogger] on logcat, tag `KoeVoice`: the services' events and the debug commands' ([VoiceEventJson]).
 * Only in a debug build, as the connection's ([ai.koecode.android.connection.LogcatConnectionLogger]).
 */
object LogcatVoiceLogger : VoiceLogger {
    const val TAG: String = "KoeVoice"

    override fun log(event: String, fields: Map<String, Any?>) {
        if (!BuildConfig.DEBUG) return
        Log.i(TAG, VoiceEventJson.line(event, SystemClock.elapsedRealtime(), fields))
    }
}

/**
 * One voice event as a JSON line: `{"ev":"<event>","mono":<elapsed ms>,…fields}`, so
 * `adb logcat -s KoeVoice` can be filtered with jq. Field values are written as JSON when they are
 * numbers, booleans, strings, maps, collections, arrays or null; anything else as its `toString()`.
 */
object VoiceEventJson {
    const val EVENT = "ev"
    const val MONO = "mono"

    fun line(event: String, monoMs: Long, fields: Map<String, Any?>): String {
        val content = LinkedHashMap<String, JsonElement>(fields.size + 2)
        content[EVENT] = JsonPrimitive(event)
        content[MONO] = JsonPrimitive(monoMs)
        for ((key, value) in fields) if (key != EVENT && key != MONO) content[key] = element(value)
        return JsonObject(content).toString()
    }

    private fun element(value: Any?): JsonElement = when (value) {
        null -> JsonNull
        is JsonElement -> value
        is Boolean -> JsonPrimitive(value)
        // JSON has no NaN nor infinity.
        is Double -> if (value.isFinite()) JsonPrimitive(value) else JsonPrimitive(value.toString())
        is Float -> if (value.isFinite()) JsonPrimitive(value) else JsonPrimitive(value.toString())
        is Number -> JsonPrimitive(value)
        is String -> JsonPrimitive(value)
        is Enum<*> -> JsonPrimitive(value.name)
        is Map<*, *> -> JsonObject(value.entries.associate { (k, v) -> k.toString() to element(v) })
        is Iterable<*> -> JsonArray(value.map(::element))
        is Array<*> -> JsonArray(value.map(::element))
        is ShortArray -> JsonArray(value.map(::element))
        is IntArray -> JsonArray(value.map(::element))
        is LongArray -> JsonArray(value.map(::element))
        is FloatArray -> JsonArray(value.map(::element))
        else -> JsonPrimitive(value.toString())
    }
}
