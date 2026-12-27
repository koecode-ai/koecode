// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.log
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import ai.koecode.koewire.EngineNotice
import ai.koecode.koewire.EngineNoticeLevel
import ai.koecode.testing.engine.domain.FakeDomain
import ai.koecode.testing.scenario.Scenarios
import ai.koecode.testing.scenario.catalogText
import java.io.File
import java.util.UUID
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Runs a [FakeEngine] on the development machine for the emulator, which reaches its loopback at 10.0.2.2
 * (scripts/fake-hosts.sh starts it):
 *
 *     fake-engine --port 8767 --pin 123456 --token t0k3n --state-dir /tmp/koecode-fake-engine
 *
 * Options:
 * - `--address` (default 127.0.0.1) and `--port` (default 8767; a real engine uses 8765);
 * - `--pin`, `--token`: open a pairing window with them (random when only one is given; none when
 *   neither is); `--link-host` (default 10.0.2.2): the host written in the pairing link;
 * - `--keep-window-open true`: a successful claim does not close the window (the emulator's
 *   instrumented test pairs by link on every run);
 * - `--state-dir`: keeps the server certificate, the engine id and the paired devices between runs
 *   (pair in one run, reconnect in the next);
 * - `--name` (default fake-engine, or the scenario's host name);
 * - `--scenario <name>` ([Scenarios]: `demo`, `demo-2`, `koe-sessions`…): serves that scenario's sessions, projects and
 *   chats and plays its actions ([EngineScenario]); its fixtures come from `--fixtures-dir` (default
 *   the `koecode.koewire.fixturesDir` property); `--beat-ms` (default 300): the time between the beats of an
 *   answer, to see the session working;
 * - `--control-port N`: plain HTTP commands `reset`, `drop`, `down`, `up`, `device_rpc`, `voice_request`,
 *   `voice_active`, `prompts`, `agent_terminal_drive`, `agent_terminal`, `agents` ([startControl]);
 * - `--fixtures <dir>`: replays the KoeWire fixtures to every client that connects authenticated;
 * - `--notice-seconds N`: sends an `engine.notice` event every N seconds (seq and resync to watch);
 * - `--duration-seconds`: exits by itself (unattended runs).
 *
 * Prints one JSON line per event on stdout; the first is `listening`, with the port and the SPKI
 * SHA-256, and `pairing_link` follows when a window is open.
 */
fun main(args: Array<String>) {
    val options = EngineOptions(args)
    val engineId = options.stateDir?.let { loadOrCreateEngineId(File(it, "engine-id")) }
    val scenario = options.scenario
    val name = options["name"] ?: scenario?.hostName ?: "fake-engine"
    val info = engineId?.let { FakeEngine.defaultEngineInfo(name, it) } ?: FakeEngine.defaultEngineInfo(name)
    val log = STDOUT_LOGGER

    val engine = FakeEngine(
        engine = info,
        certificate = options.certificate { MtlsWebSocketServer.newServerCertificate("KoeCode-$name") },
        devices = options.stateDir?.let { FileDeviceStore(File(it, "devices.json")) } ?: InMemoryDeviceStore(),
        logger = log,
    )
    engine.keepWindowOpen = options.keepWindowOpen
    val domain = FakeDomain(engine)
    val playing = scenario?.let { EngineScenario(engine, it, delayMs = options.beatMs, domain = domain) }
    engine.start(options["port"]?.toInt() ?: 8767, options.address)
    scenario?.let { log.log("scenario", "name" to it.name, "sessions" to it.sessions.size) }
    startControl(options, engine, playing?.let { it::reset }, log, processes = domain.processes, agents = domain.agents, scenario = playing)

    if (options["pin"] != null || options["token"] != null) {
        val window = engine.openPairing(
            pin = options["pin"] ?: (100_000..999_999).random().toString(),
            token = options["token"] ?: UUID.randomUUID().toString().replace("-", ""),
        )
        log.log("pairing_link", "pin" to window.pin, "link" to engine.pairingLink(options["link-host"] ?: "10.0.2.2"))
    }

    val timers = Executors.newSingleThreadScheduledExecutor { r -> Thread(r, "fake-engine-timers").apply { isDaemon = true } }
    options["fixtures"]?.let { dir ->
        // Replayed once a client is connected and authenticated; checked every second.
        val fixtures = ContractFixtures.load(File(dir))
        val replayedTo = mutableSetOf<String>()
        timers.scheduleWithFixedDelay({
            val ready = engine.connections.filter { it.isOpen && it.welcomed && it.authenticated && it.clientId !in replayedTo }
            if (ready.isNotEmpty()) {
                ready.forEach { replayedTo += it.clientId }
                engine.replayFixtures(fixtures)
            }
        }, 1, 1, TimeUnit.SECONDS)
    }
    options["notice-seconds"]?.toLong()?.takeIf { it > 0 }?.let { every ->
        var n = 0
        timers.scheduleAtFixedRate({
            n++
            engine.emit(EngineNotice(level = EngineNoticeLevel.Info, message = catalogText("session_action_failed", "error" to "fake notice $n")))
        }, every, every, TimeUnit.SECONDS)
    }

    runUntilStopped(options, engine)
}

private fun loadOrCreateEngineId(file: File): String {
    if (file.exists()) return file.readText().trim()
    return UUID.randomUUID().toString().also { file.writeText(it) }
}
