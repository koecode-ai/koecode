// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import android.media.AudioDeviceInfo
import android.media.AudioManager

/** How voice classifies and names the platform's audio devices. */
object AudioDevices {
    /** Bluetooth inputs: classic HFP (SCO) and LE Audio. */
    val BLUETOOTH_INPUT_TYPES: Set<Int> = setOf(AudioDeviceInfo.TYPE_BLUETOOTH_SCO, AudioDeviceInfo.TYPE_BLE_HEADSET)

    /** Bluetooth outputs, for the playback gate's margin (A2DP and hearing aids included). */
    val BLUETOOTH_OUTPUT_TYPES: Set<Int> = setOf(
        AudioDeviceInfo.TYPE_BLUETOOTH_SCO,
        AudioDeviceInfo.TYPE_BLUETOOTH_A2DP,
        AudioDeviceInfo.TYPE_BLE_HEADSET,
        AudioDeviceInfo.TYPE_BLE_SPEAKER,
        AudioDeviceInfo.TYPE_BLE_BROADCAST,
        AudioDeviceInfo.TYPE_HEARING_AID,
    )

    /** Headset inputs that are not Bluetooth: a cable or USB. */
    val WIRED_INPUT_TYPES: Set<Int> = setOf(
        AudioDeviceInfo.TYPE_WIRED_HEADSET,
        AudioDeviceInfo.TYPE_USB_HEADSET,
        AudioDeviceInfo.TYPE_USB_DEVICE,
        AudioDeviceInfo.TYPE_USB_ACCESSORY,
    )

    fun isBluetoothInput(device: AudioDeviceInfo): Boolean = device.isSource && device.type in BLUETOOTH_INPUT_TYPES

    fun isHeadsetInput(device: AudioDeviceInfo): Boolean =
        device.isSource && (device.type in BLUETOOTH_INPUT_TYPES || device.type in WIRED_INPUT_TYPES)

    /**
     * The id voice gives an input (Swift's port UID): its type and address, the same every time the same
     * headset connects; the platform id when it has no address. The address of a Bluetooth device may be
     * anonymized without `BLUETOOTH_CONNECT`, but it stays the same for the same device.
     */
    fun inputId(device: AudioDeviceInfo): String {
        val address = device.address
        return if (address.isNullOrEmpty()) "${typeName(device.type)}#${device.id}" else "${typeName(device.type)}@$address"
    }

    /**
     * The communication device (`AudioManager.availableCommunicationDevices`, outputs) that carries [input]:
     * same family (SCO, LE Audio, wired, USB) and, when it has one, the same address.
     */
    fun communicationDeviceFor(input: AudioDeviceInfo, available: List<AudioDeviceInfo>): AudioDeviceInfo? {
        val family = family(input.type) ?: return null
        val sameFamily = available.filter { family(it.type) == family }
        return sameFamily.firstOrNull { it.address.isNotEmpty() && it.address == input.address } ?: sameFamily.firstOrNull()
    }

    private fun family(type: Int): String? = when (type) {
        AudioDeviceInfo.TYPE_BLUETOOTH_SCO -> "sco"
        AudioDeviceInfo.TYPE_BLE_HEADSET, AudioDeviceInfo.TYPE_BLE_SPEAKER -> "ble"
        AudioDeviceInfo.TYPE_WIRED_HEADSET, AudioDeviceInfo.TYPE_WIRED_HEADPHONES -> "wired"
        AudioDeviceInfo.TYPE_USB_HEADSET, AudioDeviceInfo.TYPE_USB_DEVICE, AudioDeviceInfo.TYPE_USB_ACCESSORY -> "usb"
        else -> null
    }

    fun describe(d: AudioDeviceInfo): Map<String, Any?> = linkedMapOf(
        "id" to d.id,
        "type" to typeName(d.type),
        "name" to d.productName?.toString(),
        "address" to d.address.takeIf { it.isNotEmpty() },
        "dir" to when {
            d.isSink && d.isSource -> "inout"
            d.isSink -> "out"
            else -> "in"
        },
    )

    fun typeName(type: Int): String = when (type) {
        AudioDeviceInfo.TYPE_BUILTIN_SPEAKER -> "builtin_speaker"
        AudioDeviceInfo.TYPE_BUILTIN_EARPIECE -> "builtin_earpiece"
        AudioDeviceInfo.TYPE_BUILTIN_MIC -> "builtin_mic"
        AudioDeviceInfo.TYPE_BLUETOOTH_SCO -> "bluetooth_sco"
        AudioDeviceInfo.TYPE_BLUETOOTH_A2DP -> "bluetooth_a2dp"
        AudioDeviceInfo.TYPE_BLE_HEADSET -> "ble_headset"
        AudioDeviceInfo.TYPE_BLE_SPEAKER -> "ble_speaker"
        AudioDeviceInfo.TYPE_BLE_BROADCAST -> "ble_broadcast"
        AudioDeviceInfo.TYPE_HEARING_AID -> "hearing_aid"
        AudioDeviceInfo.TYPE_WIRED_HEADSET -> "wired_headset"
        AudioDeviceInfo.TYPE_WIRED_HEADPHONES -> "wired_headphones"
        AudioDeviceInfo.TYPE_USB_HEADSET -> "usb_headset"
        AudioDeviceInfo.TYPE_USB_DEVICE -> "usb_device"
        AudioDeviceInfo.TYPE_USB_ACCESSORY -> "usb_accessory"
        AudioDeviceInfo.TYPE_TELEPHONY -> "telephony"
        AudioDeviceInfo.TYPE_REMOTE_SUBMIX -> "remote_submix"
        AudioDeviceInfo.TYPE_FM_TUNER -> "fm_tuner"
        AudioDeviceInfo.TYPE_BUILTIN_SPEAKER_SAFE -> "builtin_speaker_safe"
        else -> "type_$type"
    }

    fun modeName(mode: Int): String = when (mode) {
        AudioManager.MODE_NORMAL -> "normal"
        AudioManager.MODE_RINGTONE -> "ringtone"
        AudioManager.MODE_IN_CALL -> "in_call"
        AudioManager.MODE_IN_COMMUNICATION -> "in_communication"
        AudioManager.MODE_CALL_SCREENING -> "call_screening"
        AudioManager.MODE_CALL_REDIRECT -> "call_redirect"
        AudioManager.MODE_COMMUNICATION_REDIRECT -> "communication_redirect"
        else -> "mode_$mode"
    }
}
