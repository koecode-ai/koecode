// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.control

import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.KoeValue
import java.net.URLEncoder

/**
 * What the emulator's tests and scripts/fake-hosts.sh agree on: the instrumentation arguments that say where
 * the fake engines listen (`host:port`, seen from the emulator: 10.0.2.2) and the PIN they take. The app's
 * instrumented tests and the minified build's smoke test read the same ones.
 */
object FakeEngineArguments {
    /** The engine playing «demo». */
    const val ENGINE = "koecodeFakeEngine"

    /** The second engine, playing «demo-2». */
    const val ENGINE_2 = "koecodeFakeEngine2"

    /** The PIN both engines take, [DEFAULT_PIN] when not given. */
    const val PIN = "koecodeFakePin"
    const val DEFAULT_PIN = "123456"
}

/** A fake engine given to a run: where it listens, and its [control] port (its port + 100, as scripts/fake-hosts.sh starts it). */
data class FakeEngineAddress(val host: String, val port: Int) {
    val controlPort: Int get() = port + CONTROL_OFFSET

    /** The client of its control port. */
    val control: FakeEngineControl get() = FakeEngineControl(host, controlPort)

    override fun toString() = "$host:$port"

    companion object {
        private const val CONTROL_OFFSET = 100

        /** An instrumentation argument's `host:port`; null when it is missing or blank. */
        fun parse(value: String?): FakeEngineAddress? = value?.takeIf { it.isNotBlank() }?.let {
            FakeEngineAddress(it.substringBeforeLast(':'), it.substringAfterLast(':').toInt())
        }
    }
}

/**
 * A typed client of a fake engine's control port (testing/fake-engine `ControlServer` and
 * `startControl`), over [HostControl.request]. Each call fails unless the control answers 200.
 */
class FakeEngineControl(private val host: String, private val port: Int) {
    /** Starts its scenario over. */
    fun reset() = command("reset")

    /** Unreachable until [up], its connections dropped. */
    fun down() = command("down")

    /** Takes connections again. */
    fun up() = command("up")

    /**
     * Has the engine call the app's device with the KoeWire [method] and [params] (`device_rpc`, as the engine does
     * when an agent uses one of its MCP tools), and returns the answer as the engine got it: `{result: {…}}`,
     * or `{error: {code, message}}`. Blocks until it comes (the engine waits up to 30 s).
     */
    fun callDevice(method: String, params: Map<String, Any?>): KoeValue {
        val body = KoeJson.write(KoeValue.of(params)).toByteArray()
        return KoeJson.read(request("POST", "/device_rpc?method=${encode(method)}", body, DEVICE_CALL_TIMEOUT_MS))
    }

    /** The prompts the engine received, oldest first: each one's `session_id`, `text`, `voice` (dictated) and `language`. */
    fun prompts(): List<Map<String, KoeValue>> =
        KoeJson.read(request("GET", "/prompts")).asList.orEmpty().mapNotNull { it.asMap }

    /**
     * Another device wants voice mode (`voice_request`): the engine sends `voice.handoff {handoff: request}` and
     * waits for a client's `response`. Returns the control's answer, `response`; fails when no client answered.
     */
    fun requestVoice(): String = request("GET", "/voice_request", timeoutMs = VOICE_REQUEST_TIMEOUT_MS).trim()

    /**
     * Another device ([OTHER_DEVICE]) subscribes to the agent terminal of [sessionId] and drives it
     * (`agent_terminal_drive`): the engine tells its subscribers `terminal.driver`. Fails when the session has none.
     */
    fun driveAgentTerminal(sessionId: String) {
        request("GET", "/agent_terminal_drive?session_id=${encode(sessionId)}")
    }

    /** The agent terminal of [sessionId] now (`agent_terminal`). */
    fun agentTerminal(sessionId: String): AgentTerminal {
        val value = KoeJson.read(request("GET", "/agent_terminal?session_id=${encode(sessionId)}")).asMap.orEmpty()
        return AgentTerminal(
            subscribers = value["subscribers"]?.asList.orEmpty().mapNotNull { it.asString },
            driverClientId = value["driver_client_id"]?.asString,
            typed = value["typed"]?.asString.orEmpty(),
        )
    }

    /** The agent of [sessionId] prints [text] into its terminal (`agent_terminal_print`). Fails when the session has none. */
    fun printAgentTerminal(sessionId: String, text: String) {
        request("POST", "/agent_terminal_print?session_id=${encode(sessionId)}", text.toByteArray())
    }

    /**
     * The running process [processId] ends by itself with [exitCode] (`process_finish`): `exited` with 0, `failed`
     * with any other, as when a dev server crashes. Fails when the engine has no such process.
     */
    fun finishProcess(processId: String, exitCode: Int) {
        request("GET", "/process_finish?process_id=${encode(processId)}&exit_code=$exitCode")
    }

    fun reply(sessionId: String, id: String, text: String) {
        request("POST", "/reply?session_id=${encode(sessionId)}&id=${encode(id)}", text.toByteArray())
    }

    /** Hands [sessionId] the next message waiting for it (`queue_deliver`, scenario «koe-sessions»). Fails when none waits. */
    fun deliverQueued(sessionId: String) {
        request("GET", "/queue_deliver?session_id=${encode(sessionId)}")
    }

    /** The engine serves several agents and their settings, not Claude Code alone, until the next [reset] (`agents`); the app reconnects and loads them. */
    fun serveAgents() = command("agents")

    /** The user's agent [id] is removed by another client (`agents_remove`): `agents.changed` without it. */
    fun removeAgent(id: String) {
        request("GET", "/agents_remove?id=${encode(id)}")
    }

    /** An agent terminal as the fake engine shows it: its subscribers' ids, who drives it and what was typed into it. */
    data class AgentTerminal(val subscribers: List<String>, val driverClientId: String?, val typed: String)

    private fun command(name: String) {
        request("GET", "/$name")
    }

    private fun request(method: String, path: String, body: ByteArray? = null, timeoutMs: Int = HostControl.ANSWER_TIMEOUT_MS): String =
        HostControl.request(host, port, method, path, body, timeoutMs)

    private fun encode(value: String): String = URLEncoder.encode(value, "UTF-8")

    companion object {
        /** The `driver_client_id` of the engine's other device ([driveAgentTerminal]; testing/fake-engine `OtherDevice`). */
        const val OTHER_DEVICE = "other-device"

        /** Above the engine's own wait for a device (30 s). */
        private const val DEVICE_CALL_TIMEOUT_MS = 40_000

        /** Above the engine's own wait for the answer (5 s). */
        private const val VOICE_REQUEST_TIMEOUT_MS = 10_000
    }
}
