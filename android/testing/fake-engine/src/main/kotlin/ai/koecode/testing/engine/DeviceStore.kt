// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.KoeValue
import java.io.File

/** A device paired with the fake engine, known by the SHA-256 of its certificate's SPKI (hex). */
data class PairedDevice(val deviceId: String, val name: String, val spkiSha256: String)

/** The devices the fake engine trusts. */
interface DeviceStore {
    fun all(): List<PairedDevice>

    fun find(spkiSha256: String): PairedDevice? = all().firstOrNull { it.spkiSha256 == spkiSha256 }

    /** Adds [device], replacing the one with the same SPKI (pairing again updates, never duplicates). */
    fun add(device: PairedDevice)

    fun remove(deviceId: String)
}

class InMemoryDeviceStore : DeviceStore {
    private val devices = mutableListOf<PairedDevice>()

    @Synchronized override fun all(): List<PairedDevice> = devices.toList()

    @Synchronized override fun add(device: PairedDevice) {
        devices.removeAll { it.spkiSha256 == device.spkiSha256 }
        devices += device
    }

    @Synchronized override fun remove(deviceId: String) {
        devices.removeAll { it.deviceId == deviceId }
    }
}

/** The devices in a JSON file (`[{"device_id","name","spki_sha256"}]`), kept between runs of [main]. */
class FileDeviceStore(private val file: File) : DeviceStore {
    @Synchronized override fun all(): List<PairedDevice> {
        if (!file.exists()) return emptyList()
        return KoeJson.read(file.readText()).asList.orEmpty().mapNotNull { value ->
            val id = value["device_id"]?.asString ?: return@mapNotNull null
            val spki = value["spki_sha256"]?.asString ?: return@mapNotNull null
            PairedDevice(id, value["name"]?.asString ?: "", spki)
        }
    }

    @Synchronized override fun add(device: PairedDevice) = write(all().filter { it.spkiSha256 != device.spkiSha256 } + device)

    @Synchronized override fun remove(deviceId: String) = write(all().filter { it.deviceId != deviceId })

    private fun write(devices: List<PairedDevice>) {
        val value = KoeValue.Arr(
            devices.map {
                KoeValue.Obj(mapOf("device_id" to KoeValue.Str(it.deviceId), "name" to KoeValue.Str(it.name), "spki_sha256" to KoeValue.Str(it.spkiSha256)))
            },
        )
        file.writeText(KoeJson.write(value))
    }
}
