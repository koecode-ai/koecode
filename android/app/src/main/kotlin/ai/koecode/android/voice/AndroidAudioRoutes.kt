// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.common.hasMicPermission
import ai.koecode.connection.log
import ai.koecode.voice.adapter.AudioRoutePlatform
import ai.koecode.voice.audio.AudioFeed
import ai.koecode.voice.audio.AudioFrameSource
import ai.koecode.voice.audio.PlaybackGate
import ai.koecode.voice.route.AudioInputSelection
import ai.koecode.voice.route.AudioInterruptionCause
import ai.koecode.voice.route.AudioRouteEvent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.media.AudioDeviceCallback
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.os.Handler
import androidx.annotation.VisibleForTesting
import androidx.core.content.ContextCompat
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executor
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch

/**
 * The platform half of the audio routes (the route delegate of the iPhone's `SharedAudioCapture`):
 *
 * - **Events** for the `AudioRouteController`, sent to [events]:
 *   - devices that come and go (`AudioDeviceCallback`, and «becoming noisy», which often comes first) →
 *     `RouteNewDeviceAvailable` / `RouteDeviceLost`, diffed against the last snapshot, so each change
 *     produces one event whichever callback sees it first;
 *   - a call (`OnModeChangedListener`: ringing, in call, another app's communication) →
 *     `InterruptionBegan(Call)`, and its end → `InterruptionEnded`;
 *   - another app with priority silencing our recorder ([MicAudioSource.Listener.onSilenced]) →
 *     `InterruptionBegan(Call)`, and that app letting go ([MicAudioSource.Listener.onUnsilenced]) →
 *     `InterruptionEnded`, in the background too ([MicSilencing]);
 *   - our communication device taken away while still connected → `InterruptionBegan(RouteDisconnected)`;
 *   - the app back in the foreground → `AppBecameActive`.
 * - **Effects** ([AudioRoutePlatform]): the input of each capture, "the last one wins" (Bluetooth HFP or
 *   LE Audio, a cable or USB headset, else the built-in mic), with `setCommunicationDevice` /
 *   `clearCommunicationDevice` (and `MODE_IN_COMMUNICATION` for Bluetooth).
 * - Keeps [PlaybackGate.onBluetooth] current, for the margin after our own playback.
 *
 * **Threads.** The system callbacks run on [voiceHandler] / [voiceExecutor] (the `koe-voice` thread), and
 * so do the [AudioRoutePlatform] methods except [beginCapture], which runs on the capture thread: what both
 * touch is volatile, concurrent or under [routeLock].
 *
 * Bluetooth inputs are identified by [AudioDevices.inputId] (type and address, stable across reconnections).
 */
class AndroidAudioRoutes(
    context: Context,
    private val gate: PlaybackGate,
    private val voiceHandler: Handler,
    private val voiceExecutor: Executor,
    private val scope: CoroutineScope,
    private val isForeground: StateFlow<Boolean>,
    private val logger: VoiceLogger,
    /** The recorder's source: VOICE_RECOGNITION, VOICE_COMMUNICATION only to compare on the Pixel. */
    private val micSource: () -> MicSource = { MicSource.DEFAULT },
    /** Where the route events go (`VoiceAudioAdapter.postRouteEvent`). Called on the voice thread. */
    private val events: (AudioRouteEvent) -> Unit,
) : AudioRoutePlatform {
    private val appContext = context.applicationContext
    private val am: AudioManager = appContext.getSystemService(AudioManager::class.java)

    // Shared with the capture thread.

    private val routeLock = Any()

    /** Which input the next capture prefers (`SetPreferredInput`). */
    @Volatile
    private var preferred: AudioInputSelection = AudioInputSelection.None

    /** When each headset input arrived ("the last one wins"); the ones present at [start] arrive at 0. */
    private val arrivals = ConcurrentHashMap<String, Long>()
    private val arrivalCounter = AtomicLong()

    /** The input chosen for the capture in progress, and the one its recorder reads from now. */
    @Volatile
    private var chosenInput: AudioDeviceInfo? = null

    @Volatile
    private var routedInput: AudioDeviceInfo? = null

    /** The communication device we set, so its change by the system is told apart from ours. */
    @Volatile
    private var ourCommunicationDevice: AudioDeviceInfo? = null

    /** We put the audio mode in `MODE_IN_COMMUNICATION` (for Bluetooth): it is not another app's call. */
    @Volatile
    private var ownsCommunicationMode = false

    /**
     * Audio dictated in place of the microphone's (the instrumented voice tests: an emulator's mic cannot be
     * fed): when set, each capture's frames are replaced by the ones queued in it. Null in the app.
     */
    @VisibleForTesting
    @Volatile
    var feed: AudioFeed? = null

    // Voice thread only.

    /** The external devices (not built in) seen last, by [deviceKey]: what [reconcile] diffs against. */
    private var known: Map<String, AudioDeviceInfo> = emptyMap()

    /** A call interruption is in progress (`InterruptionBegan(Call)` sent for the audio mode). */
    private var inCall = false

    /** Another app silencing our recorder, and letting go. */
    private val silencing = MicSilencing { events(it) }

    private var started = false
    private var foregroundJob: Job? = null

    private val deviceCallback = object : AudioDeviceCallback() {
        override fun onAudioDevicesAdded(addedDevices: Array<out AudioDeviceInfo>) = reconcile("devices_added")

        override fun onAudioDevicesRemoved(removedDevices: Array<out AudioDeviceInfo>) = reconcile("devices_removed")
    }

    private val noisyReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY) reconcile("becoming_noisy")
        }
    }

    private val modeListener = AudioManager.OnModeChangedListener(::modeChanged)

    private val communicationDeviceListener = AudioManager.OnCommunicationDeviceChangedListener(::communicationDeviceChanged)

    /** Registers the system callbacks. Voice thread. */
    fun start() {
        if (started) return
        started = true
        known = externalDevices()
        known.values.filter(AudioDevices::isHeadsetInput).forEach { arrivals.putIfAbsent(AudioDevices.inputId(it), 0L) }
        // The callback reports the devices already present at once: reconcile finds no change for them.
        am.registerAudioDeviceCallback(deviceCallback, voiceHandler)
        ContextCompat.registerReceiver(
            appContext,
            noisyReceiver,
            IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY),
            null,
            voiceHandler,
            ContextCompat.RECEIVER_NOT_EXPORTED,
        )
        am.addOnModeChangedListener(voiceExecutor, modeListener)
        am.addOnCommunicationDeviceChangedListener(voiceExecutor, communicationDeviceListener)
        foregroundJob = scope.launch {
            isForeground.drop(1).filter { it }.collect { events(AudioRouteEvent.AppBecameActive) }
        }
        refreshGate()
        logger.log("routes_started", dump())
    }

    /** Unregisters the callbacks and gives the route back. Voice thread. */
    fun stop() {
        if (!started) return
        started = false
        foregroundJob?.cancel()
        am.unregisterAudioDeviceCallback(deviceCallback)
        appContext.unregisterReceiver(noisyReceiver)
        am.removeOnModeChangedListener(modeListener)
        am.removeOnCommunicationDeviceChangedListener(communicationDeviceListener)
        deactivateSession()
    }

    // ============================================================
    // AudioRoutePlatform
    // ============================================================

    override fun beginCapture(): AudioFrameSource {
        val input = chooseInput()
        synchronized(routeLock) { useInput(input) }
        chosenInput = input
        routedInput = null
        logger.log(
            "capture_route",
            "preferred" to preferred.toString(),
            "input" to input?.let(AudioDevices::describe),
            "communication_device" to am.communicationDevice?.let(AudioDevices::describe),
            "mode" to AudioDevices.modeName(am.mode),
        )
        val mic = MicAudioSource(micSource(), input, voiceExecutor, MicEvents())
        return feed?.wrap(mic) ?: mic
    }

    override fun deactivateSession() {
        synchronized(routeLock) { useInput(null) }
        chosenInput = null
        routedInput = null
        refreshGate()
    }

    override fun setPreferredInput(selection: AudioInputSelection) {
        preferred = selection
    }

    override fun bluetoothInputIds(): Set<String> = bluetoothInputIds(am.getDevices(AudioManager.GET_DEVICES_INPUTS).asList())

    override fun routeHasBluetooth(): Boolean = (routedInput ?: chosenInput)?.let(AudioDevices::isBluetoothInput) == true

    override fun hasMicPermission(): Boolean = appContext.hasMicPermission()

    /** Whether our communication device is Bluetooth: the TTS's attributes follow it (block «Síntesis»). */
    val communicationIsBluetooth: Boolean
        get() = ourCommunicationDevice?.type?.let { it in AudioDevices.BLUETOOTH_OUTPUT_TYPES } == true

    /** Every device, the communication devices and the mode, for the logs and the `routes` debug command. */
    fun dump(): Map<String, Any?> = linkedMapOf(
        "mode" to AudioDevices.modeName(am.mode),
        "preferred" to preferred.toString(),
        "chosen_input" to chosenInput?.let(AudioDevices::describe),
        "routed_input" to routedInput?.let(AudioDevices::describe),
        "communication_device" to am.communicationDevice?.let(AudioDevices::describe),
        "available_communication_devices" to am.availableCommunicationDevices.map(AudioDevices::describe),
        "bluetooth_input_ids" to bluetoothInputIds().sorted(),
        "outputs" to am.getDevices(AudioManager.GET_DEVICES_OUTPUTS).map(AudioDevices::describe),
        "inputs" to am.getDevices(AudioManager.GET_DEVICES_INPUTS).map(AudioDevices::describe),
        "gate_bluetooth" to gate.onBluetooth,
    )

    // ============================================================
    // Choosing and applying the input (capture thread, or voice thread for the release)
    // ============================================================

    /**
     * The input of the next capture. [AudioInputSelection.Port] pins that input when it is still there;
     * otherwise the headset that arrived last wins, a Bluetooth one first for
     * [AudioInputSelection.FirstAvailableBluetooth]. None clears the preference, which on the iPhone lets the
     * system take the last route connected: the same rule. No headset: the built-in mic (null).
     */
    private fun chooseInput(): AudioDeviceInfo? {
        val headsets = am.getDevices(AudioManager.GET_DEVICES_INPUTS).filter(AudioDevices::isHeadsetInput)
        fun latest(devices: List<AudioDeviceInfo>) = devices.maxByOrNull { arrivals[AudioDevices.inputId(it)] ?: 0L }
        return when (val selection = preferred) {
            is AudioInputSelection.Port -> headsets.firstOrNull { AudioDevices.inputId(it) == selection.id } ?: latest(headsets)
            AudioInputSelection.FirstAvailableBluetooth -> latest(headsets.filter(AudioDevices::isBluetoothInput)) ?: latest(headsets)
            AudioInputSelection.None -> latest(headsets)
        }
    }

    /** Points the communication device at [input] (or clears it), with the mode Bluetooth needs. Under [routeLock]. */
    private fun useInput(input: AudioDeviceInfo?) {
        val target = input?.let { AudioDevices.communicationDeviceFor(it, am.availableCommunicationDevices) }
        if (target == null) {
            if (ourCommunicationDevice != null) {
                ourCommunicationDevice = null
                am.clearCommunicationDevice()
            }
            releaseMode()
            return
        }
        val bluetooth = AudioDevices.isBluetoothInput(input)
        if (bluetooth && am.mode != AudioManager.MODE_IN_COMMUNICATION) {
            ownsCommunicationMode = true
            am.mode = AudioManager.MODE_IN_COMMUNICATION
        } else if (!bluetooth) {
            releaseMode()
        }
        ourCommunicationDevice = target
        if (!am.setCommunicationDevice(target)) {
            ourCommunicationDevice = null
            releaseMode()
            logger.log("route_error", "error" to "setCommunicationDevice refused", "device" to AudioDevices.describe(target))
        }
    }

    private fun releaseMode() {
        if (!ownsCommunicationMode) return
        ownsCommunicationMode = false
        if (am.mode == AudioManager.MODE_IN_COMMUNICATION) am.mode = AudioManager.MODE_NORMAL
    }

    // ============================================================
    // System events (voice thread)
    // ============================================================

    /**
     * Diffs the external devices against [known] and sends what changed, the way the iPhone's route change
     * does: `RouteNewDeviceAvailable` with the Bluetooth input not in the snapshot ("the last one wins"),
     * `RouteDeviceLost` with the Bluetooth devices that left. The snapshot is updated here, synchronously,
     * so the next callback of the same cascade compares against it.
     */
    private fun reconcile(reason: String) {
        val now = externalDevices()
        val added = now.keys - known.keys
        val removed = known.keys - now.keys
        val previousBluetoothInputs = bluetoothInputIds(known.values)
        val removedDevices = removed.mapNotNull(known::get)
        known = now
        if (added.isEmpty() && removed.isEmpty()) return
        val snapshot = bluetoothInputIds(now.values)
        for (key in added) {
            val device = now.getValue(key)
            if (AudioDevices.isHeadsetInput(device)) arrivals[AudioDevices.inputId(device)] = arrivalCounter.incrementAndGet()
        }
        logger.log(
            "audio_devices",
            "reason" to reason,
            "added" to added.map { AudioDevices.describe(now.getValue(it)) },
            "removed" to removedDevices.map(AudioDevices::describe),
        )
        refreshGate()
        if (removed.isNotEmpty()) {
            removedDevices.filter(AudioDevices::isHeadsetInput).forEach { arrivals.remove(AudioDevices.inputId(it)) }
            val leavers = removedDevices.filter { it.type in AudioDevices.BLUETOOTH_OUTPUT_TYPES }.mapTo(HashSet(), ::leaverId)
            events(AudioRouteEvent.RouteDeviceLost(leavers, snapshot))
        }
        if (added.isNotEmpty()) {
            val justArrived = added.map(now::getValue)
                .filter(AudioDevices::isBluetoothInput)
                .map(AudioDevices::inputId)
                .lastOrNull { it !in previousBluetoothInputs }
            events(AudioRouteEvent.RouteNewDeviceAvailable(justArrived, snapshot))
        }
    }

    private fun modeChanged(mode: Int) {
        // A stale callback (the mode moved again since): the newer one comes next and decides.
        if (mode != am.mode) return
        val call = mode in CALL_MODES || (mode == AudioManager.MODE_IN_COMMUNICATION && !ownsCommunicationMode)
        logger.log("audio_mode", "mode" to AudioDevices.modeName(mode), "call" to call)
        if (call && !inCall) {
            inCall = true
            silencing.callBegan()
            events(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call))
        } else if (!call && inCall) {
            inCall = false
            events(AudioRouteEvent.InterruptionEnded(shouldResume = true, appActive = isForeground.value))
        }
    }

    /** Our communication device replaced by the system with it still connected: the route was taken away. */
    private fun communicationDeviceChanged(device: AudioDeviceInfo?) {
        val ours = ourCommunicationDevice
        logger.log("communication_device", "device" to device?.let(AudioDevices::describe), "ours" to ours?.id)
        refreshGate()
        if (ours == null || device?.id == ours.id) return
        val stillConnected = am.getDevices(AudioManager.GET_DEVICES_OUTPUTS).any { it.id == ours.id }
        if (!stillConnected) return // Its removal is a RouteDeviceLost, from reconcile.
        ourCommunicationDevice = null
        events(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.RouteDisconnected))
    }

    private inner class MicEvents : MicAudioSource.Listener {
        override fun onRouted(device: AudioDeviceInfo?) {
            routedInput = device
            logger.log("capture_routed", "device" to device?.let(AudioDevices::describe))
        }

        override fun onSilenced() {
            logger.log("capture_silenced", "in_call" to inCall)
            silencing.silenced(inCall)
        }

        override fun onUnsilenced() {
            logger.log("capture_unsilenced", "in_call" to inCall)
            silencing.unsilenced()
        }
    }

    // ============================================================
    // Helpers
    // ============================================================

    /** The margin after our playback: Bluetooth when our communication device or a media output is. */
    private fun refreshGate() {
        gate.onBluetooth = communicationIsBluetooth ||
            am.getDevices(AudioManager.GET_DEVICES_OUTPUTS).any { it.type in AudioDevices.BLUETOOTH_OUTPUT_TYPES }
    }

    /** Every device that can come and go (Bluetooth, cable, USB, hearing aids…), by [deviceKey]. */
    private fun externalDevices(): Map<String, AudioDeviceInfo> =
        am.getDevices(AudioManager.GET_DEVICES_INPUTS or AudioManager.GET_DEVICES_OUTPUTS)
            .filter { it.type !in BUILT_IN_TYPES }
            .associateBy(::deviceKey)

    private fun bluetoothInputIds(devices: Collection<AudioDeviceInfo>): Set<String> =
        devices.filter(AudioDevices::isBluetoothInput).mapTo(HashSet(), AudioDevices::inputId)

    /** A device in [known]: inputs and outputs of the same headset are separate entries. */
    private fun deviceKey(device: AudioDeviceInfo): String = (if (device.isSource) "in:" else "out:") + AudioDevices.inputId(device)

    /** A Bluetooth device that left: an input by its input id (what the settle compares), an output by its key. */
    private fun leaverId(device: AudioDeviceInfo): String =
        if (AudioDevices.isBluetoothInput(device)) AudioDevices.inputId(device) else deviceKey(device)

    private companion object {
        /** Modes that mean a call: ringing, in a call, screening or redirecting one. */
        val CALL_MODES = setOf(
            AudioManager.MODE_RINGTONE,
            AudioManager.MODE_IN_CALL,
            AudioManager.MODE_CALL_SCREENING,
            AudioManager.MODE_CALL_REDIRECT,
            AudioManager.MODE_COMMUNICATION_REDIRECT,
        )

        /** Devices that never come and go. */
        val BUILT_IN_TYPES = setOf(
            AudioDeviceInfo.TYPE_BUILTIN_MIC,
            AudioDeviceInfo.TYPE_BUILTIN_SPEAKER,
            AudioDeviceInfo.TYPE_BUILTIN_EARPIECE,
            AudioDeviceInfo.TYPE_BUILTIN_SPEAKER_SAFE,
            AudioDeviceInfo.TYPE_TELEPHONY,
            AudioDeviceInfo.TYPE_REMOTE_SUBMIX,
            AudioDeviceInfo.TYPE_FM_TUNER,
        )
    }
}
