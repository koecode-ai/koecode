// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice.debug

import ai.koecode.android.appGraph
import ai.koecode.connection.log
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

/**
 * The voice commands over adb, debug builds only (this file and its manifest entry live in `src/debug`):
 *
 *     adb shell am broadcast -n ai.koecode.android/.voice.debug.VoiceDebugReceiver --es cmd <name> [--es <key> <value> …]
 *
 * Works with the app in the background (the process starts if needed). Only the shell may send it (the
 * receiver requires `android.permission.DUMP`). The commands are in [VoiceDebugCommand]; their events, JSON,
 * in `adb logcat -s KoeVoice`.
 */
class VoiceDebugReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val commands = commands(context)
        VoiceDebugCommand.parse(intent.getStringExtra(VoiceDebugCommand.EXTRA_CMD)) { key -> intent.extras?.getString(key) }
            .onSuccess(commands::submit)
            .onFailure { e -> context.appGraph.voice.audio.logger.log("command_error", "error" to e.message) }
    }

    companion object {
        @Volatile private var instance: VoiceDebugCommands? = null

        /** The process's commands, on the app's own voice graph. */
        fun commands(context: Context): VoiceDebugCommands = instance ?: synchronized(this) {
            instance ?: VoiceDebugCommands(context.appGraph.voice.audio, context.applicationContext.getExternalFilesDir(null))
                .also { instance = it }
        }
    }
}
