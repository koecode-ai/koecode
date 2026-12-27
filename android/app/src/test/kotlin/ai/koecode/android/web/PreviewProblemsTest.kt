// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import ai.koecode.connection.tunnel.TunnelException
import ai.koecode.koewire.LoopbackPort
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The preview's own pages, from structured signals: the engine's capability, its ports and the tunnel's failure. */
class PreviewProblemsTest {
    private val problems = PreviewProblems()
    private val starting = PreviewRoute.Starting

    @Test
    fun aPageThatIsNotLoopbackLoadsAtOnce() {
        for (route in listOf(PreviewRoute.Starting, PreviewRoute.Stopped, PreviewRoute.Unavailable)) {
            assertEquals(PreviewLoad.Now, problems.beforeLoad("https://koecode.ai/", tunnelSupported = false, route))
        }
    }

    @Test
    fun aLoopbackPageWaitsForTheProxyAndNeverLoadsWithoutIt() {
        assertEquals(PreviewLoad.Later, problems.beforeLoad("http://localhost:5173/", true, starting))
        assertEquals(PreviewLoad.Later, problems.beforeLoad("http://[::1]:5173/", null, PreviewRoute.Stopped))
        assertEquals(PreviewLoad.Blocked(PreviewProblem.Unavailable), problems.beforeLoad("http://127.0.0.1:5173/", true, PreviewRoute.Unavailable))
    }

    @Test
    fun theEnginesPortListDropsOnlyWhatCanNeverBeAPort() {
        val listed = listOf(0L, 80L, 1023L, 5173L, 65535L, 65536L, 4_294_967_376L, -1L).map { LoopbackPort(port = it) }
        // 4294967376 would wrap to 80 as an Int: it is dropped, never read as port 80. Below 1024 is the engine's rule.
        assertEquals(setOf(80, 1023, 5173, 65535), portsOf(listed))
    }

    @Test
    fun anEngineWithoutTheTunnelIsToldToUpdate() {
        assertEquals(PreviewLoad.Blocked(PreviewProblem.UpdateEngine), problems.beforeLoad("http://localhost:5173/", false, starting))
        // Not connected: nothing known yet, it waits.
        assertEquals(PreviewLoad.Later, problems.beforeLoad("http://localhost:5173/", null, starting))
    }

    @Test
    fun onlyAFailedTunnelOfTheMainFramesPortCounts() {
        assertFalse(problems.failedByTunnel("http://localhost:5173/"))
        problems.tunnelFailed(5174, TunnelException.Refused(403))
        assertFalse(problems.failedByTunnel("http://localhost:5173/"))
        problems.tunnelFailed(5173, TunnelException.Refused(403))
        assertTrue(problems.failedByTunnel("http://localhost:5173/"))
        assertFalse(problems.failedByTunnel("https://koecode.ai:5173/"))
        // A new main frame: those failures were not its own.
        problems.started()
        assertFalse(problems.failedByTunnel("http://localhost:5173/"))
    }

    @Test
    fun aPortTheEngineDoesNotListIsNotServedAndReloadsOnceWhenListed() {
        problems.tunnelFailed(5173, TunnelException.Refused(403))
        assertEquals(PreviewProblem.PortNotServed(5173), problems.afterFailure("http://localhost:5173/", setOf(3000)))
        assertFalse(problems.portsChanged(setOf(3000, 8080)))
        assertTrue(problems.portsChanged(setOf(3000, 5173)))
        assertFalse(problems.portsChanged(setOf(3000, 5173)))
    }

    @Test
    fun theDefaultPortOfTheSchemeIsTheOneChecked() {
        problems.tunnelFailed(80, TunnelException.Refused(403))
        assertEquals(PreviewProblem.PortNotServed(80), problems.afterFailure("http://localhost/", emptySet()))
    }

    @Test
    fun aListedPortOrNoListIsTheEngineOffline() {
        problems.tunnelFailed(5173, TunnelException.Timeout())
        assertEquals(PreviewProblem.EngineOffline, problems.afterFailure("http://localhost:5173/", setOf(5173)))
        assertEquals(PreviewProblem.EngineOffline, problems.afterFailure("http://localhost:5173/", null))
        assertFalse(problems.portsChanged(setOf(5173)))
    }

    /**
     * The engine's answer picks the page as on the Mac and the desktop: `403` and `502` a port not served (also for a
     * port the engine lists, which may have just stopped), `429` and `503` too many connections, anything else
     * (another status, no answer, no KoeWire) the engine offline. Never the text of the failure.
     */
    @Test
    fun theEnginesAnswerPicksThePageAsInEveryApp() {
        val cases = listOf(
            TunnelException.Refused(403) to PreviewProblem.PortNotServed(5173),
            TunnelException.Refused(502) to PreviewProblem.PortNotServed(5173),
            TunnelException.Refused(429) to PreviewProblem.TooManyConnections,
            TunnelException.Refused(503) to PreviewProblem.TooManyConnections,
            TunnelException.Refused(400) to PreviewProblem.EngineOffline,
            TunnelException.ClosedWithoutAnswer() to PreviewProblem.EngineOffline,
            TunnelException.NotConnected() to PreviewProblem.EngineOffline,
        )
        for ((failure, page) in cases) {
            val problems = PreviewProblems()
            problems.tunnelFailed(5173, failure)
            assertEquals(failure.reason, page, problems.afterFailure("http://localhost:5173/", setOf(5173)))
        }
    }

    @Test
    fun anEngineThatRefusesForBeingOlderIsToldToUpdate() {
        problems.tunnelFailed(5173, TunnelException.Unsupported())
        assertEquals(PreviewProblem.UpdateEngine, problems.afterFailure("http://localhost:5173/", null))
    }

    @Test
    fun aNewLoadStopsWaitingForThePort() {
        problems.tunnelFailed(5173, TunnelException.Refused(403))
        problems.afterFailure("http://localhost:5173/", emptySet())
        problems.started()
        assertFalse(problems.portsChanged(setOf(5173)))
    }
}
