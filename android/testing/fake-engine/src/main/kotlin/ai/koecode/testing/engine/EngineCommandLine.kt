// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.log
import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.KoeValue
import ai.koecode.testing.engine.domain.FakeAgents
import ai.koecode.testing.engine.domain.FakeProcesses
import ai.koecode.testing.scenario.ControlCommand
import ai.koecode.testing.scenario.ControlServer
import ai.koecode.testing.scenario.Scenario
import ai.koecode.testing.scenario.Scenarios
import java.io.Closeable
import java.io.File
import java.net.InetAddress
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.system.exitProcess
import okhttp3.tls.HeldCertificate

/**
 * The fake engine's command line ([main]): `--option value` pairs. Besides its own (FakeEngineMain.kt):
 *
 * - `--address` (default 127.0.0.1);
 * - `--state-dir`: kept between runs (the server certificate, the engine id and the paired devices);
 * - `--keep-window-open true`: a successful pairing leaves the pairing window open;
 * - `--scenario <name>` ([Scenarios]), its fixtures from `--fixtures-dir` (default the
 *   `koecode.koewire.fixturesDir` property), and `--beat-ms` (default 300) between the beats of an answer;
 * - `--control-port N`: the remote control ([startControl]);
 * - `--duration-seconds`: exits by itself ([runUntilStopped]).
 */
class EngineOptions(args: Array<String>) {
    private val values: Map<String, String> = buildMap {
        var i = 0
        while (i < args.size) {
            val key = args[i]
            require(key.startsWith("--") && i + 1 < args.size) { "Usage: --option value … (got '$key')" }
            put(key.removePrefix("--"), args[i + 1])
            i += 2
        }
    }

    operator fun get(name: String): String? = values[name]

    val address: InetAddress = InetAddress.getByName(this["address"] ?: "127.0.0.1")

    /** `--state-dir`, created when given. */
    val stateDir: File? = this["state-dir"]?.let(::File)?.also { it.mkdirs() }

    val keepWindowOpen: Boolean = this["keep-window-open"]?.toBooleanStrict() ?: false

    val scenario: Scenario? = this["scenario"]?.let { name ->
        Scenarios.named(name, this["fixtures-dir"]?.let(::File) ?: ContractFixtures.defaultDir())
    }

    val beatMs: Long = this["beat-ms"]?.toLong() ?: 300

    /**
     * The server certificate: the one kept in `--state-dir` (`server.pem`, written by [create] the
     * first time, so the engine's pin survives a restart), or a new one from [create] without it.
     */
    fun certificate(create: () -> HeldCertificate): HeldCertificate {
        val file = stateDir?.let { File(it, "server.pem") } ?: return create()
        if (file.exists()) return HeldCertificate.decode(file.readText())
        return create().also { file.writeText(it.certificatePem() + it.privateKeyPkcs8Pem()) }
    }
}

/**
 * Each event as one JSON line on stdout: `{"event", "ts", fields…}`, the null fields left out. The
 * scripts read them (scripts/fake-hosts.sh, scripts/check.sh wait for `control_listening`).
 */
val STDOUT_LOGGER = ConnectionLogger { event, fields -> println(jsonLine(event, fields)) }

private fun jsonLine(event: String, fields: Map<String, Any?>): String {
    val map = linkedMapOf<String, KoeValue>("event" to KoeValue.Str(event), "ts" to KoeValue.Int(System.currentTimeMillis()))
    for ((key, value) in fields) {
        map[key] = when (value) {
            null -> continue
            is Boolean -> KoeValue.Bool(value)
            is Int -> KoeValue.Int(value.toLong())
            is Long -> KoeValue.Int(value)
            else -> KoeValue.Str(value.toString())
        }
    }
    return KoeJson.write(KoeValue.Obj(map))
}

/**
 * Starts the remote control of [engine] on `--control-port`, when given ([ControlServer]): `reset`
 * ([reset], the scenario starting over; without a scenario, a drop), `drop`, `down` (unreachable and
 * dropped), `up`, and `device_rpc?method=<KoeWire method>` with the params as a JSON object in the body
 * (none: `{}`), which calls the app's device ([FakeEngine.callDevice]) and answers its answer as JSON;
 * `voice_request[?timeout_ms=N]` (another device wants voice: [FakeEngine.requestVoice], `response` or a
 * `500` when no client answered), `voice_active` (the handoff's safety net: [FakeEngine.announceVoiceActive]),
 * `prompts` (every prompt received, with its `voice`: [FakeEngine.prompts], a JSON array),
 * `agent_terminal_drive?session_id=<id>` (another device drives that session's agent terminal:
 * [FakeEngine.driveAgentTerminal]), `agent_terminal?session_id=<id>` (that terminal now, as JSON:
 * [FakeEngine.agentTerminal]) and `agent_terminal_print?session_id=<id>` with the text in the body (its agent
 * prints it: [FakeEngine.printAgentTerminal]); the three fail with a `500` when the session has no agent terminal.
 * `queue_deliver?session_id=<id>` hands that session the next message waiting for it ([EngineScenario.deliverNext]);
 * it fails with a `500` without a scenario or when none waits.
 * `agents` fills the engine's agent catalogue and settings until the next `reset` ([FakeAgents.serve]; the
 * clients are dropped and load it), and `agents_remove?id=<agent>` removes the user's agent, as another client does.
 * Returns the control, null without `--control-port`.
 */
fun startControl(
    options: EngineOptions,
    engine: FakeEngine,
    reset: (() -> Unit)?,
    logger: ConnectionLogger,
    processes: FakeProcesses? = null,
    agents: FakeAgents? = null,
    scenario: EngineScenario? = null,
): ControlServer? {
    val port = options["control-port"]?.toInt() ?: return null
    val control = ControlServer(
        mapOf(
            "reset" to ControlCommand.of(reset ?: engine::dropConnections),
            "drop" to ControlCommand.of(engine::dropConnections),
            "down" to ControlCommand.of {
                engine.reachable = false
                engine.dropConnections()
            },
            "up" to ControlCommand.of { engine.reachable = true },
            "device_rpc" to ControlCommand { query, body -> deviceRpc(engine, query, body) },
            "voice_request" to ControlCommand { query, _ -> voiceRequest(engine, query) },
            "voice_active" to ControlCommand.of(engine::announceVoiceActive),
            "prompts" to ControlCommand { _, _ -> KoeJson.write(KoeValue.Arr(engine.prompts().map { it.toValue() })) + "\n" },
            "agent_terminal_drive" to ControlCommand { query, _ ->
                val sessionId = sessionIdOf(query)
                check(engine.driveAgentTerminal(sessionId)) { "session $sessionId has no agent terminal" }
                "driving\n"
            },
            "agent_terminal" to ControlCommand { query, _ ->
                val sessionId = sessionIdOf(query)
                val terminal = checkNotNull(engine.agentTerminal(sessionId)) { "session $sessionId has no agent terminal" }
                KoeJson.write(terminal.toValue()) + "\n"
            },
            "process_finish" to ControlCommand { query, _ ->
                val held = checkNotNull(processes) { "this engine has no processes" }
                val processId = requireNotNull(query["process_id"]) { "process_finish needs ?process_id=" }
                val exitCode = requireNotNull(query["exit_code"]?.toIntOrNull()) { "process_finish needs ?exit_code=<int>" }
                checkNotNull(held.process(processId)) { "no process $processId" }
                held.finish(processId, exitCode)
                "finished\n"
            },
            "agents" to ControlCommand.of { checkNotNull(agents) { "this engine has no agents" }.serve() },
            "agents_remove" to ControlCommand { query, _ ->
                checkNotNull(agents) { "this engine has no agents" }.remove(requireNotNull(query["id"]) { "agents_remove needs ?id=" })
                "removed\n"
            },
            "queue_deliver" to ControlCommand { query, _ ->
                val sessionId = sessionIdOf(query)
                val deliver = checkNotNull(scenario) { "this engine plays no scenario" }::deliverNext
                check(deliver(sessionId)) { "no message waits for session $sessionId" }
                "delivered\n"
            },
            "reply" to ControlCommand { query, text ->
                checkNotNull(scenario).reply(sessionIdOf(query), requireNotNull(query["id"]), text)
                "ok\n"
            },
            "agent_terminal_print" to ControlCommand { query, body ->
                val sessionId = sessionIdOf(query)
                check(engine.printAgentTerminal(sessionId, body)) { "session $sessionId has no agent terminal" }
                "printed\n"
            },
        ),
    ) { command, status -> logger.log("control", "command" to command, "status" to status) }
    control.start(port, options.address)
    logger.log("control_listening", "port" to control.port)
    return control
}

/** The `session_id` a control command names (`?session_id=`). */
private fun sessionIdOf(query: Map<String, String>): String = requireNotNull(query["session_id"]) { "the command needs ?session_id=" }

/** The control's `device_rpc`: [FakeEngine.callDevice] with the query's `method` and the body's params. */
private fun deviceRpc(engine: FakeEngine, query: Map<String, String>, body: String): String {
    val method = requireNotNull(query["method"]) { "device_rpc needs ?method=" }
    val params = body.takeIf { it.isNotBlank() }?.let { KoeJson.read(it).asMap } ?: emptyMap()
    val answer = checkNotNull(engine.callDevice(method, params)) { "no client answered $method" }
    return KoeJson.write(answer) + "\n"
}

/** The control's `voice_request`: [FakeEngine.requestVoice] (`?timeout_ms=`); answers `response` or fails. */
private fun voiceRequest(engine: FakeEngine, query: Map<String, String>): String {
    val timeoutMs = query["timeout_ms"]?.toLong() ?: FakeEngine.VOICE_RESPONSE_TIMEOUT_MS
    check(engine.requestVoice(timeoutMs)) { "no client answered the voice handoff request" }
    return "response\n"
}

/** Waits until the process is killed, or for `--duration-seconds` (unattended runs); then closes [engine] and exits. */
fun runUntilStopped(options: EngineOptions, engine: Closeable): Nothing {
    val stop = CountDownLatch(1)
    Runtime.getRuntime().addShutdownHook(Thread { engine.close() })
    val duration = options["duration-seconds"]?.toLong()
    if (duration != null) stop.await(duration, TimeUnit.SECONDS) else stop.await()
    engine.close()
    exitProcess(0)
}
