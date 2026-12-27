// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.koewire.Capability
import ai.koecode.koewire.DeviceCapability
import ai.koecode.state.EngineAction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DeviceDescriptionTest {
    @Test
    fun helloAnnouncesSupportedCapabilities() {
        assertEquals(listOf(Capability.DeviceRpc, Capability.LocalhostTunnel, Capability.PushRelay, Capability.Deflate), DeviceDescription.CAPABILITIES)
        // `files_watch` is the engine's alone to announce.
        val required = EngineAction.entries.mapNotNull { it.capability }.toSet() - Capability.FilesWatch
        val missing = required - DeviceDescription.CAPABILITIES.toSet()
        assertTrue("Missing from hello: $missing", missing.isEmpty())
        assertFalse(DeviceDescription.DEVICE_CAPABILITIES.any { it.rawValue == Capability.LocalhostTunnel.rawValue })
        assertTrue(DeviceCapability.Editor in DeviceDescription.DEVICE_CAPABILITIES)
    }
}
