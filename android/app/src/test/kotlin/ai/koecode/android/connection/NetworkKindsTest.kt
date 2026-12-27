// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.engine.NetworkKind
import org.junit.Assert.assertEquals
import org.junit.Test

class NetworkKindsTest {
    @Test
    fun wifiWinsOverCellular() {
        assertEquals(NetworkKind.Wifi, NetworkKinds.classify(wifi = true, cellular = true, internet = true))
        assertEquals(NetworkKind.Wifi, NetworkKinds.classify(wifi = true, cellular = false, internet = true))
    }

    @Test
    fun cellularAlone() {
        assertEquals(NetworkKind.Cellular, NetworkKinds.classify(wifi = false, cellular = true, internet = true))
    }

    @Test
    fun ethernetOrVpnAloneIsOther() {
        assertEquals(NetworkKind.Other, NetworkKinds.classify(wifi = false, cellular = false, internet = true))
    }

    @Test
    fun withoutInternetThereIsNoNetwork() {
        assertEquals(NetworkKind.None, NetworkKinds.classify(wifi = true, cellular = false, internet = false))
    }
}
