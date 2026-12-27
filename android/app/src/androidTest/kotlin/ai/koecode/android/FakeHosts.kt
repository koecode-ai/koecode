// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.settings.AppVersion
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.testing.control.FakeEngineAddress
import ai.koecode.testing.control.FakeEngineArguments
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout

/**
 * The fake hosts the emulator's UI tests run against: scripts/fake-hosts.sh started on the
 * computer with `--scenario demo --second --keep-window-open`, reached at 10.0.2.2. A [HostPair]: the
 * fake engine playing «demo» and the second fake engine playing «demo-2» (instrumentation arguments
 * [FakeEngineArguments.ENGINE] and [FakeEngineArguments.ENGINE_2]).
 *
 * Every engine is paired by its PIN ([FakeEngineArguments.PIN]) and driven through its control port
 * ([FakeEngineAddress.control], testing:host-control).
 */
object FakeHosts {
    /** The scenarios' host names (testing/fake-engine, `Scenarios`: «demo» is estudio, «demo-2» servidor). */
    const val DEMO_HOST = "estudio"
    const val DEMO_2_HOST = "servidor"

    const val READY_TIMEOUT_MS = 60_000L

    /** The name of the [HostPair] of the fake engines. */
    const val KoeWire = "KoeWire"

    /** The two engines: [first] plays «demo», [second] «demo-2». */
    data class HostPair(val name: String, val first: FakeEngineAddress, val second: FakeEngineAddress) {
        override fun toString() = name
    }

    /** The hosts given to this run. */
    fun pairs(): List<HostPair> {
        val arguments = InstrumentationRegistry.getArguments()
        val pairs = mutableListOf<HostPair>()
        val engine = FakeEngineAddress.parse(arguments.getString(FakeEngineArguments.ENGINE))
        val engine2 = FakeEngineAddress.parse(arguments.getString(FakeEngineArguments.ENGINE_2))
        if (engine != null && engine2 != null) pairs += HostPair(KoeWire, engine, engine2)
        return pairs
    }

    /**
     * The passes of a parameterized test: one per pair given ([kind] only, when named); with none given,
     * one null pass, which the test skips (JUnit fails a parameterized class with no parameters).
     */
    fun parameters(kind: String? = null): List<HostPair?> =
        pairs().filter { kind == null || it.name == kind }.ifEmpty { listOf(null) }

    private val pin: String get() = InstrumentationRegistry.getArguments().getString(FakeEngineArguments.PIN) ?: FakeEngineArguments.DEFAULT_PIN

    /** Brings both of [pair]'s engines up (after a test that took one down). */
    fun up(pair: HostPair) {
        pair.first.control.up()
        pair.second.control.up()
    }

    /** The engines the app holds for a [HostPair], once both are connected with their sessions. */
    data class Paired(val first: PairedEngine, val second: PairedEngine)

    /**
     * Leaves the app with exactly [pair]'s two hosts, fresh: both scenarios start over, every host the app
     * had is unpaired (its state goes with it), and the two are paired again by PIN; returns once both
     * are connected and their sessions loaded.
     */
    fun prepare(graph: AppGraph, pair: HostPair): Paired = runBlocking {
        up(pair)
        pair.first.control.reset()
        pair.second.control.reset()
        unpairAll(graph)
        // Both engines at once, as an account with Pro shows them (the account itself is AccountBillingLocalTest's
        // and AccountPrivacyTest's, against appsim): these tests are about two engines, not about Pro.
        graph.registry.allowSeveral(true)
        // Without showing the fingerprint: the fake engines are the test's own.
        val first = graph.pairing.startPin(pair.first.host, pair.first.port).use { it.claim(pin) }
        val second = graph.pairing.startPin(pair.second.host, pair.second.port).use { it.claim(pin) }
        // The list as after pairing them: both engines, in the Projects view, with What's new seen.
        graph.settings.setOnboardingStep(ai.koecode.android.settings.OnboardingStep.Done)
        markWhatsNewSeen(graph)
        graph.settings.setSessionListFilter(SessionListFilter.Projects)
        withTimeout(READY_TIMEOUT_MS) {
            while (!loaded(graph, first.id) || !loaded(graph, second.id)) {
                // With the app in the background (tests that do not launch it), its 30 s grace may close a host
                // just paired (ConnectionLifecycle): connected again, as coming back to the app would.
                listOf(first.id, second.id).forEach { id -> graph.connections[id]?.takeIf { !it.isRunning }?.connect() }
                delay(100)
            }
        }
        Paired(first, second)
    }

    /**
     * Has both of [pair]'s engines ([hosts], paired) serve the agents Settings › Agents shows,
     * until the next [prepare]; returns once the app is connected to them again.
     */
    fun serveAgents(graph: AppGraph, pair: HostPair, hosts: Paired) = runBlocking {
        pair.first.control.serveAgents()
        pair.second.control.serveAgents()
        withTimeout(READY_TIMEOUT_MS) {
            while (listOf(hosts.first.id, hosts.second.id).any { !loaded(graph, it) || !servesAgents(graph, it) }) {
                listOf(hosts.first.id, hosts.second.id).forEach { id -> graph.connections[id]?.takeIf { !it.isRunning }?.connect() }
                delay(100)
            }
        }
    }

    /**
     * The agent settings read hold more than the Claude Code an engine has before [serveAgents]. They load on every
     * connection; the catalogue only once a screen asks for it.
     */
    private fun servesAgents(graph: AppGraph, engineId: String): Boolean =
        graph.client.state.value.engine(engineId)?.state?.agentSettings?.agents.orEmpty().size > 1

    /** Stores this version's What's new as seen, so it does not cover the first screen. */
    fun markWhatsNewSeen(graph: AppGraph) = runBlocking {
        graph.settings.setWhatsNewLastSeen(AppVersion.parse(BuildConfig.VERSION_NAME)!!)
    }

    /** Unpairs every host (the app back to its empty list). */
    fun unpairAll(graph: AppGraph) = runBlocking {
        graph.registry.engines.value.forEach { graph.connections.unpair(it.id) }
    }

    private fun loaded(graph: AppGraph, engineId: String): Boolean {
        val engine = graph.client.state.value.engines.firstOrNull { it.engineId == engineId } ?: return false
        return engine.status == EngineStatus.Connected && engine.state.sessionsSeq != null
    }

    /** The session named [name] of [engineId] (its id read from the state, never guessed). */
    fun ref(graph: AppGraph, engineId: String, name: String): SessionRef {
        val engine = graph.client.state.value.engines.first { it.engineId == engineId }
        val session = engine.state.sessions.values.first { it.name == name }
        return SessionRef(engineId, session.id)
    }

    /** [engineId]'s status as the app sees it. */
    fun status(graph: AppGraph, engineId: String): EngineStatus? =
        graph.client.state.value.engines.firstOrNull { it.engineId == engineId }?.status
}
