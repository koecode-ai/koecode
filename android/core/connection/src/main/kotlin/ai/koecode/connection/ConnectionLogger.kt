// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

/**
 * Where the connection layer writes what happens (one event with its fields per line). Pure JVM:
 * `app` sends it to logcat, the tests keep it in memory or drop it.
 */
fun interface ConnectionLogger {
    fun log(event: String, fields: Map<String, Any?>)

    companion object {
        val NONE: ConnectionLogger = ConnectionLogger { _, _ -> }
    }
}

fun ConnectionLogger.log(event: String, vararg fields: Pair<String, Any?>) = log(event, linkedMapOf(*fields))
