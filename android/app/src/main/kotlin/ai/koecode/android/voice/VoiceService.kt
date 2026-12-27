// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.appGraph
import ai.koecode.android.common.hasMicPermission
import ai.koecode.android.notifications.PENDING_INTENT_FLAGS
import ai.koecode.connection.log
import android.app.Notification
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.IBinder
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/** Starts the voice service when voice goes on ([VoiceCoordinator]); the service stops itself once it is off. */
fun interface VoiceServiceStarter {
    fun start()

    companion object {
        val NONE = VoiceServiceStarter {}
    }
}

/**
 * The voice mode's foreground service: type `microphone`,
 * so the capture goes on with the screen locked or the app in the background, from the moment voice is turned
 * on to «Finalizar». [VoiceCoordinator] starts it ([AndroidVoiceServiceStarter]) when voice goes on, which
 * only the user does, with the app in front: Android starts no mic service from the background. It stops
 * itself when [VoiceUiState.running] is false (never stopped from outside: stopping a service before its
 * `startForeground` crashes the app).
 *
 * While it runs:
 * - the notification ([voiceNotification]) shows the session and the state, with «Silenciar micrófono» or
 *   «Activar micrófono», «Saltar» while a reply is read, and «Finalizar»; a tap opens the session's chat;
 * - the headset buttons drive voice ([HeadsetButtons]);
 * - the connections stay open in the background ([ai.koecode.android.connection.ConnectionLifecycle]).
 */
class VoiceService : Service() {
    private val logger: VoiceLogger = LogcatVoiceLogger
    private var scope: CoroutineScope? = null
    private var headset: HeadsetButtons? = null
    private var inForeground = false

    /** The last start: a stop only ends the service if no start came after it. */
    private var lastStartId = 0

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        lastStartId = startId
        val graph = appGraph
        val coordinator = graph.voice.modeIfBuilt
        when (intent?.action) {
            ACTION_TOGGLE_MUTE -> coordinator?.toggleMicMute()
            ACTION_SKIP -> coordinator?.skip()
            ACTION_FINISH -> coordinator?.deactivate()
        }
        if (!inForeground) {
            val ui = coordinator?.ui?.value ?: VoiceUiState()
            val notification = voiceNotification(this, VoiceNotificationContent.of(ui, graph.client.state.value))
            if (!startForegroundOrLog(notification)) {
                stopSelf(startId)
                return START_NOT_STICKY
            }
            logger.log("voice_service_started")
            inForeground = true
            // Built only by voice mode: the process restarted with no voice at all has nothing to show.
            if (coordinator == null) {
                stop()
                return START_NOT_STICKY
            }
            follow(coordinator)
        }
        // Voice dies with the process: a restarted service would hold the mic for nothing.
        return START_NOT_STICKY
    }

    private fun follow(coordinator: VoiceCoordinator) {
        if (scope != null) return
        headset = HeadsetButtons(this) { action ->
            when (action) {
                HeadsetAction.ToggleMute -> coordinator.toggleMicMute()
                HeadsetAction.Skip -> coordinator.skip()
            }
        }
        scope = MainScope().also { scope ->
            scope.launch {
                voiceNotificationContent(coordinator.ui, appGraph.client.state).collect { content ->
                    if (content == null) {
                        stop()
                        return@collect
                    }
                    headset?.update(micMuted = content.actions.contains(VoiceNotificationAction.Unmute))
                    postVoiceNotification(this@VoiceService, content, appGraph.connectionLogger)
                }
            }
        }
    }

    /** Voice is off: the headset buttons go back to the player, and the notification goes. */
    private fun stop() {
        logger.log("voice_service_stopped")
        release()
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        inForeground = false
        stopSelf(lastStartId)
    }

    /**
     * Brings the service to the foreground with [notification] as [VOICE_NOTIFICATION_ID], of type `microphone`.
     * False when Android refuses it, logged as `voice_service_refused`: not allowed from the background now
     * (Android 12+), or the type without `RECORD_AUDIO` granted (Android 14+).
     */
    private fun startForegroundOrLog(notification: Notification): Boolean =
        try {
            ServiceCompat.startForeground(this, VOICE_NOTIFICATION_ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE)
            true
        } catch (e: IllegalStateException) {
            // ForegroundServiceStartNotAllowedException.
            logger.log("voice_service_refused", "error" to e.javaClass.simpleName)
            false
        } catch (e: SecurityException) {
            logger.log("voice_service_refused", "error" to e.javaClass.simpleName)
            false
        }

    private fun release() {
        scope?.cancel()
        scope = null
        headset?.close()
        headset = null
    }

    override fun onDestroy() {
        release()
        super.onDestroy()
    }

    companion object {
        const val ACTION_TOGGLE_MUTE = "ai.koecode.android.voice.TOGGLE_MUTE"
        const val ACTION_SKIP = "ai.koecode.android.voice.SKIP"
        const val ACTION_FINISH = "ai.koecode.android.voice.FINISH"

        /** A button of the notification: an intent to the running service (never a new start). */
        fun actionIntent(context: Context, action: VoiceNotificationAction): PendingIntent {
            val name = when (action) {
                VoiceNotificationAction.Mute, VoiceNotificationAction.Unmute -> ACTION_TOGGLE_MUTE
                VoiceNotificationAction.Skip -> ACTION_SKIP
                VoiceNotificationAction.Finish -> ACTION_FINISH
            }
            val intent = Intent(context, VoiceService::class.java).setAction(name)
            return PendingIntent.getService(context, name.hashCode(), intent, PENDING_INTENT_FLAGS)
        }
    }
}

/** [VoiceServiceStarter] as Android's [VoiceService]. */
class AndroidVoiceServiceStarter(
    private val context: Context,
    private val logger: VoiceLogger,
) : VoiceServiceStarter {
    override fun start() {
        // Without the mic Android refuses the type (Android 14+), and voice has nothing to capture anyway.
        if (!context.hasMicPermission()) {
            logger.log("voice_service_skipped", "reason" to "no_mic_permission")
            return
        }
        try {
            ContextCompat.startForegroundService(context, Intent(context, VoiceService::class.java))
        } catch (e: IllegalStateException) {
            // ForegroundServiceStartNotAllowedException: the app is not in front.
            logger.log("voice_service_refused", "error" to e.javaClass.simpleName)
        }
    }
}
