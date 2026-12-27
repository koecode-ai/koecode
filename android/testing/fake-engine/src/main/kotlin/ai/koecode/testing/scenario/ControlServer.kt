// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import com.sun.net.httpserver.HttpServer
import java.io.Closeable
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.URLDecoder

/** A command of the remote control: the request's query parameters and body in, the text answered out. */
fun interface ControlCommand {
    fun run(query: Map<String, String>, body: String): String

    companion object {
        /** A command without input that answers `ok`. */
        fun of(action: () -> Unit) = ControlCommand { _, _ ->
            action()
            "ok\n"
        }
    }
}

/**
 * The fake engine's remote control for the emulator's tests (scripts/fake-hosts.sh `--control-port`): plain
 * HTTP on the development machine, reached from the emulator at 10.0.2.2. `GET` or `POST /<command>?<query>` runs it
 * with its query and body and answers `200` with its text; an unknown one, `404`; one that fails, `500`.
 *
 * Its commands: `reset` (the scenario starts over and the clients are dropped, so they load
 * it again), `drop` (connections cut without a word), `down` (cut, and new ones too: a host that fell),
 * `up` (back), `device_rpc` (a call to the app's device), `voice_request` and `voice_active` (the voice
 * handoff of another device), `prompts` (the prompts received, with their `voice`), `agent_terminal_drive`
 * and `agent_terminal` (another device drives a session's agent terminal; that terminal now), and `process_finish`
 * (a running process ends by itself, `failed` with a code other than 0) ([ai.koecode.testing.engine.startControl]).
 */
class ControlServer(
    private val commands: Map<String, ControlCommand>,
    private val log: (String, String) -> Unit = { _, _ -> },
) : Closeable {
    private var server: HttpServer? = null

    val port: Int get() = server?.address?.port ?: error("not started")

    fun start(port: Int, address: InetAddress = InetAddress.getLoopbackAddress()): ControlServer {
        val http = HttpServer.create(InetSocketAddress(address, port), 0)
        http.createContext("/") { exchange ->
            val command = exchange.requestURI.path.trim('/')
            val run = commands[command]
            val (status, body) = if (run == null) {
                404 to "unknown command '$command' (known: ${commands.keys.sorted().joinToString()})\n"
            } else {
                try {
                    val query = queryOf(exchange.requestURI.rawQuery)
                    val body = exchange.requestBody.use { it.readBytes().decodeToString() }
                    200 to run.run(query, body)
                } catch (e: Exception) {
                    500 to "${e::class.simpleName}: ${e.message}\n"
                }
            }
            log(command, status.toString())
            val bytes = body.toByteArray()
            exchange.sendResponseHeaders(status, bytes.size.toLong())
            exchange.responseBody.use { it.write(bytes) }
        }
        http.start()
        server = http
        return this
    }

    private fun queryOf(raw: String?): Map<String, String> = raw.orEmpty().split('&').filter { it.isNotEmpty() }.associate { pair ->
        val (key, value) = pair.split('=', limit = 2).let { it[0] to it.getOrElse(1) { "" } }
        URLDecoder.decode(key, Charsets.UTF_8) to URLDecoder.decode(value, Charsets.UTF_8)
    }

    override fun close() {
        server?.stop(0)
    }
}
