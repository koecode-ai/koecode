// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.transport

import io.tailcat.TailcatClosedException
import io.tailcat.TailcatRejectedException
import io.tailcat.TailcatTimeoutException
import io.tailcat.stack.TailcatTransportException
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import kotlin.test.Test
import kotlin.test.assertIs
import kotlin.test.assertSame

/**
 * How a stream that did not open through a real Tailcat client reaches the socket layer: only a closed client
 * is [TunnelClosedException], which makes its owner start the tunnel again; every other failure leaves the tunnel
 * as it is.
 */
class TailcatStreamFailureTest {
    @Test
    fun aClosedClientSaysTheTunnelIsClosed() {
        assertIs<TunnelClosedException>(streamFailure(TailcatClosedException(), 8443))
        assertIs<TunnelClosedException>(streamFailure(TailcatTransportException(TailcatTransportException.Reason.CLOSED), 8443))
    }

    @Test
    fun anyOtherFailureKeepsTheTunnel() {
        val refused = streamFailure(TailcatTransportException(TailcatTransportException.Reason.CONNECTION_REFUSED), 8443)
        assertIs<ConnectException>(refused)
        assert(refused !is TunnelClosedException)
        assertIs<SocketTimeoutException>(streamFailure(TailcatTimeoutException(), 8443))
        val rejected = streamFailure(TailcatRejectedException(), 8443)
        assert(rejected !is TunnelClosedException) { "a rejected peer is not a closed client" }
        val io = IOException("reset")
        assertSame(io, streamFailure(io, 8443))
    }
}
