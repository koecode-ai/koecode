// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.testing

import ai.koecode.connection.engine.DirectRoutes
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.engine.RemoteRoute

/** A paired engine for the tests of every module. */
fun pairedEngine(
    id: String = "engine-1",
    name: String = "dev-box",
    pin: String = "ab".repeat(32),
    localHost: String? = "192.168.1.10",
    remoteHost: String? = null,
    port: Int = 8765,
    deviceId: String? = "device-1",
    addedAt: Long = 1_000,
    remote: RemoteRoute? = null,
) = PairedEngine(
    id = id,
    name = name,
    routes = DirectRoutes.link(listOfNotNull(localHost, remoteHost), port),
    port = port,
    spkiPin = pin,
    deviceId = deviceId,
    addedAt = addedAt,
    remote = remote,
)
