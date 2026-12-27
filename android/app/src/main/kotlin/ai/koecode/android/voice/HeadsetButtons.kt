// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import android.content.Context
import android.content.Intent
import android.media.session.MediaSession
import android.media.session.PlaybackState
import android.view.KeyEvent
import androidx.core.content.IntentCompat

/** What a headset button does in voice mode. */
enum class HeadsetAction {
    /** Mutes or unmutes the mic. */
    ToggleMute,

    /** Skips the reply being read. */
    Skip,
}

/**
 * The action of a headset button: play/pause (and the single button of wired headsets) mutes or unmutes the
 * mic, «next» skips the reply. Play only unmutes and pause only mutes, so a button that sends them apart
 * never does the opposite. Only the press counts: not its release, nor the repeats of a long press.
 */
fun headsetAction(keyCode: Int, action: Int, repeatCount: Int, micMuted: Boolean): HeadsetAction? {
    if (action != KeyEvent.ACTION_DOWN || repeatCount > 0) return null
    return when (keyCode) {
        KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, KeyEvent.KEYCODE_HEADSETHOOK -> HeadsetAction.ToggleMute
        KeyEvent.KEYCODE_MEDIA_PLAY -> HeadsetAction.ToggleMute.takeIf { micMuted }
        KeyEvent.KEYCODE_MEDIA_PAUSE -> HeadsetAction.ToggleMute.takeIf { !micMuted }
        KeyEvent.KEYCODE_MEDIA_NEXT -> HeadsetAction.Skip
        else -> null
    }
}

/**
 * The headset buttons while voice is on (as Swift's `HeadphoneControlService`): a platform [MediaSession]
 * (no media3, no Play Services), active from [VoiceService]'s start to its end,
 * so the buttons go back to the music app once voice is off. It says it is playing (paused while the mic is
 * muted) so Android sends it the buttons while voice is on. Main thread.
 */
class HeadsetButtons(
    context: Context,
    private val onAction: (HeadsetAction) -> Unit,
) : AutoCloseable {
    private var micMuted = false

    private val session = MediaSession(context, TAG).apply {
        setCallback(object : MediaSession.Callback() {
            override fun onMediaButtonEvent(mediaButtonIntent: Intent): Boolean {
                val event = IntentCompat.getParcelableExtra(mediaButtonIntent, Intent.EXTRA_KEY_EVENT, KeyEvent::class.java)
                    ?: return false
                val action = headsetAction(event.keyCode, event.action, event.repeatCount, micMuted)
                if (action != null) onAction(action)
                // Every media key is ours while voice is on (a release or a repeat too): none reaches the player.
                return event.keyCode in HANDLED_KEYS
            }
        })
        isActive = true
    }

    init {
        update(micMuted = false)
    }

    /** Follows the mic's mute, for play and pause. */
    fun update(micMuted: Boolean) {
        this.micMuted = micMuted
        session.setPlaybackState(
            PlaybackState.Builder()
                .setActions(PlaybackState.ACTION_PLAY_PAUSE or PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or PlaybackState.ACTION_SKIP_TO_NEXT)
                .setState(if (micMuted) PlaybackState.STATE_PAUSED else PlaybackState.STATE_PLAYING, PlaybackState.PLAYBACK_POSITION_UNKNOWN, 1f)
                .build(),
        )
    }

    override fun close() {
        session.isActive = false
        session.release()
    }

    private companion object {
        const val TAG = "KoeCodeVoice"

        val HANDLED_KEYS = setOf(
            KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE,
            KeyEvent.KEYCODE_HEADSETHOOK,
            KeyEvent.KEYCODE_MEDIA_PLAY,
            KeyEvent.KEYCODE_MEDIA_PAUSE,
            KeyEvent.KEYCODE_MEDIA_NEXT,
        )
    }
}
