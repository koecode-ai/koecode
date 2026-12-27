// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.android.BuildConfig
import ai.koecode.connection.ConnectionLogger
import android.util.Log

/**
 * The connection layer's events in logcat, one line each: `event key=value …` under the tag `KoeConnection`.
 * Only in a debug build: the lines carry engine ids, addresses and fingerprints, and a release writes nothing.
 */
object LogcatConnectionLogger : ConnectionLogger {
    const val TAG: String = "KoeConnection"

    override fun log(event: String, fields: Map<String, Any?>) {
        if (!BuildConfig.DEBUG) return
        val line = buildString {
            append(event)
            fields.forEach { (key, value) -> append(' ').append(key).append('=').append(value) }
        }
        Log.i(TAG, line)
    }
}
