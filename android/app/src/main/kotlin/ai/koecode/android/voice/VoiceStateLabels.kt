// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.R
import ai.koecode.voice.fsm.VoiceState
import androidx.annotation.StringRes

/**
 * The name of a voice state for the service's notification: the iPhone's names of the
 * Watch (`voice_phase_*`, `WatchBridge.phase(for:)`), with «Thinking» while the agent works on what was said.
 * The mic's mute is not a state: the notification says it apart (`VoiceNotificationContent.text`).
 */
@StringRes
fun VoiceState.labelRes(): Int = when (this) {
    VoiceState.Inactive -> R.string.voice_phase_inactive
    VoiceState.Initializing -> R.string.voice_phase_starting
    VoiceState.ListeningReady -> R.string.voice_phase_listening
    VoiceState.Capturing -> R.string.voice_phase_listening
    VoiceState.Transcribing -> R.string.voice_phase_processing
    VoiceState.WaitingForAgent -> R.string.voice_phase_thinking
    VoiceState.Speaking -> R.string.voice_phase_speaking
    VoiceState.AwaitingPermission -> R.string.voice_phase_permission
    VoiceState.Error -> R.string.voice_error
}
