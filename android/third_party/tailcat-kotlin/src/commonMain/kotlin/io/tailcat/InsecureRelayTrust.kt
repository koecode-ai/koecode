// SPDX-License-Identifier: BSD-3-Clause
// Copyright © 2026 Think Big Labs S.L.
package io.tailcat

import kotlin.concurrent.Volatile

/**
 * Whether a relay node marked `insecureForTests` may skip certificate verification. Off unless a test
 * turns it on: an address or a DERP map that asks for it cannot weaken the relay's TLS on its own, and no
 * code of the app sets it (local change, VENDORED.md).
 */
internal object InsecureRelayTrust {
    @Volatile var enabledForTests: Boolean = false

    fun allows(requested: Boolean): Boolean = requested && enabledForTests
}
