// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.R
import ai.koecode.android.feature.common.phaseText
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.notifications.NotificationChannels
import ai.koecode.android.notifications.notifyIfAllowed
import ai.koecode.android.notifications.ongoingNotification
import ai.koecode.android.notifications.openApp
import ai.koecode.android.notifications.openLink
import ai.koecode.connection.ConnectionLogger
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.isBackgroundTurn
import ai.koecode.state.phase
import ai.koecode.voice.fsm.VoiceState
import android.app.Notification
import android.app.PendingIntent
import android.content.Context
import androidx.annotation.StringRes
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged

/**
 * A button of the voice notification. [needsUnlock]: whether it asks to unlock the phone first on the lock screen.
 * None does, as none of the iPhone's Live Activity: these only drive voice on this phone. In an alert's notification a
 * permission's Permitir and Denegar do not ask either; the other buttons that answer do.
 */
enum class VoiceNotificationAction(val needsUnlock: Boolean) {
    /** «Silenciar micrófono»: the mic is on. */
    Mute(needsUnlock = false),

    /** «Activar micrófono»: the mic is muted. */
    Unmute(needsUnlock = false),

    /** «Saltar»: only while a reply is read. */
    Skip(needsUnlock = false),

    /** «Finalizar» (the iPhone bar's word): voice off, and with it the service. */
    Finish(needsUnlock = false),
}

/** What the voice notification shows (pure, so the JVM tests check it). */
data class VoiceNotificationContent(
    /** The session voice follows; its chat opens on a tap. */
    val session: SessionRef?,
    /** Its name, the title; null for the app's name. */
    val sessionName: String?,
    /**
     * The state, the text («Escuchando», «Pensando», «Hablando»…). With the mic muted, listening is the session's own
     * phase («Listo», «Procesando…»), since a muted mic listens to no one.
     */
    @StringRes val stateText: Int,
    val actions: List<VoiceNotificationAction>,
    /** The mic is muted: the text says it before the state, «Micrófono silenciado · Procesando…» (the iPhone's Live Activity). */
    val micMuted: Boolean = false,
) {
    companion object {
        /** The content for [ui], the session's name and phase looked up in [client]. */
        fun of(ui: VoiceUiState, client: ClientState): VoiceNotificationContent {
            val session = ui.session?.let { ref -> client.engine(ref.engineId)?.state?.sessions?.get(ref.sessionId) }
            val phase = session?.let { phaseText(it.phase, it.isBackgroundTurn) }
            return of(ui, session?.name, phase)
        }

        /** [sessionPhase]: the session's phase in words ([phaseText]), what muted listening says. */
        fun of(ui: VoiceUiState, sessionName: String?, @StringRes sessionPhase: Int? = null): VoiceNotificationContent {
            // Asked for and waiting for the other devices, or carried to a session not on yet: starting.
            val state = if (ui.state == VoiceState.Inactive) VoiceState.Initializing else ui.state
            val actions = buildList {
                if (state.isActive) add(if (ui.micMuted) VoiceNotificationAction.Unmute else VoiceNotificationAction.Mute)
                if (state == VoiceState.Speaking) add(VoiceNotificationAction.Skip)
                add(VoiceNotificationAction.Finish)
            }
            val text = if (ui.micMuted && state == VoiceState.ListeningReady) sessionPhase ?: R.string.ready else state.labelRes()
            return VoiceNotificationContent(ui.session, sessionName?.takeIf { it.isNotBlank() }, text, actions, ui.micMuted)
        }
    }
}

/** The notification's text, in the words [string] gives (a context's `getString`). */
fun VoiceNotificationContent.text(string: (Int) -> String): String =
    if (micMuted) voiceMicMutedState(string(stateText), string) else string(stateText)

/** «Micrófono silenciado · [state]»: the mute, with the state apart. */
fun voiceMicMutedState(state: String, string: (Int) -> String): String =
    string(R.string.voice_mic_muted_state).format(state)

/** The id of the voice notification (the session notifications use other ids). */
const val VOICE_NOTIFICATION_ID = 1

/** What the voice notification shows, each time it changes: null once voice is off. */
fun voiceNotificationContent(voice: Flow<VoiceUiState>, client: Flow<ClientState>): Flow<VoiceNotificationContent?> =
    combine(client, voice) { client, ui -> if (ui.running) VoiceNotificationContent.of(ui, client) else null }
        .distinctUntilChanged()

/**
 * The ongoing notification while voice is on (channel [NotificationChannels.VOICE]): the session and the
 * state, the buttons (intents to [VoiceService]), and a tap that opens the session's chat. Posted as
 * [VOICE_NOTIFICATION_ID].
 */
fun voiceNotification(context: Context, content: VoiceNotificationContent): Notification {
    val builder = ongoingNotification(context, NotificationChannels.VOICE, open(context, content.session))
        .setContentTitle(content.sessionName ?: context.getString(R.string.voice_mode))
        .setContentText(content.text(context::getString))
    for (action in content.actions) {
        builder.addAction(
            NotificationCompat.Action.Builder(0, context.getString(action.label), VoiceService.actionIntent(context, action))
                .setAuthenticationRequired(action.needsUnlock)
                .build(),
        )
    }
    return builder.build()
}

/** Posts [content] in place of what the voice notification showed. */
fun postVoiceNotification(context: Context, content: VoiceNotificationContent, logger: ConnectionLogger) {
    NotificationManagerCompat.from(context)
        .notifyIfAllowed(null, VOICE_NOTIFICATION_ID, voiceNotification(context, content), logger, "voice")
}

/** The button's text. */
@get:StringRes
internal val VoiceNotificationAction.label: Int
    get() = when (this) {
        VoiceNotificationAction.Mute -> R.string.mute_microphone
        VoiceNotificationAction.Unmute -> R.string.voice_unmute_microphone
        VoiceNotificationAction.Skip -> R.string.skip
        VoiceNotificationAction.Finish -> R.string.finish
    }

/** The session's chat, or the app when voice follows none. */
private fun open(context: Context, session: SessionRef?): PendingIntent =
    if (session != null) openLink(context, AppLink.Session(session.engineId, session.sessionId)) else openApp(context)
