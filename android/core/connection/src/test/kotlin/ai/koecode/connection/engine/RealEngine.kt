// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection.engine

import java.io.File
import java.util.concurrent.TimeUnit
import kotlin.test.fail
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assumptions.assumeTrue

/**
 * What the tests against the real Go engine share: the daemon module (../engine) and Go to build from it, and
 * `koecode pair --json` for a pairing link. Without `go` on the PATH, or with KOECODE_E2E_ENGINE=0, they are skipped.
 */
internal object RealEngine {
    /** The daemon module and the Go to build it with; skips the test when either is missing. */
    fun require(): Pair<File, String> {
        assumeTrue(System.getenv("KOECODE_E2E_ENGINE") != "0", "KOECODE_E2E_ENGINE=0")
        val daemon = File(System.getProperty("koecode.daemonDir") ?: "../../../engine")
        assumeTrue(File(daemon, "go.mod").isFile, "no daemon module at $daemon")
        val go = findGo()
        assumeTrue(go != null, "no go on the PATH")
        return daemon to go!!
    }

    /** `go build -o [output] [pkg]` in [daemon]. */
    fun build(daemon: File, go: String, output: File, pkg: String) = run(daemon, go, "build", "-o", output.path, pkg)

    /** The engine under test, `koecode`, built with the koecode_testkey tag (the updater's test key and the test faults), with no push relay. */
    fun buildEngine(daemon: File, go: String, output: File) =
        run(daemon, go, "build", "-tags", "koecode_testkey", "-o", output.path, "./cmd/koecode")

    /**
     * The engine under test, whose Tailcat sets a device with no connection aside after 20 s instead of 15 minutes
     * (the engine module's `internal/testutil/shortidle`, which writes its files to the empty folder [work]).
     */
    fun buildEngineWithShortIdle(daemon: File, go: String, output: File, work: File) {
        val tool = File(work, "shortidle")
        build(daemon, go, tool, "./internal/testutil/shortidle")
        val path = mapOf("PATH" to File(go).parent + File.pathSeparator + System.getenv("PATH").orEmpty())
        run(daemon, tool.path, work.path, env = path)
        run(daemon, go, "build", "-modfile", File(work, "go.mod").path, "-tags", "koecode_testkey", "-o", output.path, "./cmd/koecode")
    }

    /**
     * The engine under test with a push relay stamped in (a koecode_testkey build) at [unreachable]: it announces
     * `push_relay` and keeps registrations, and since nothing answers there it gets no permit and sends nothing.
     */
    fun buildEngineWithPushRelay(daemon: File, go: String, output: File, unreachable: String) = run(
        daemon, go, "build", "-tags", "koecode_testkey", "-ldflags",
        listOf(
            "-X koecode.ai/engine/internal/pushrelay.testRelayURL=$unreachable",
            "-X koecode.ai/engine/internal/pushrelay.testRelayAudience=push.test",
        ).joinToString(" "),
        "-o", output.path, "./cmd/koecode",
    )

    /** Runs [command] in [dir] ([env] over this process's environment, [isolate]d when given), failing with its output when it fails. */
    fun run(dir: File, vararg command: String, env: Map<String, String> = emptyMap()) {
        val p = ProcessBuilder(*command).directory(dir).redirectErrorStream(true)
            .apply { if (env.isNotEmpty()) isolate(environment(), env) }.start()
        val out = p.inputStream.bufferedReader().readText()
        check(p.waitFor(10, TimeUnit.MINUTES) && p.exitValue() == 0) { "${command.joinToString(" ")} failed:\n$out" }
    }

    /**
     * [environment] (a child's, a copy of this process's) without what would reach the developer's setup — git's
     * repository variables and the agents' credentials — and with [env] over it.
     */
    fun isolate(environment: MutableMap<String, String>, env: Map<String, String>) {
        environment.keys.removeAll { key -> key.startsWith("GIT_") || CREDENTIALS.any { key.contains(it) } }
        environment.putAll(env)
    }

    /**
     * Connections from the local network on in the engine's data folder [data] (`local-network.json`), as the user
     * turns them on: they are off by default, and an engine started with `--listen` opens its port only with them on.
     */
    fun turnOnLocalNetwork(data: File) {
        data.mkdirs()
        File(data, "local-network.json").writeText("{\"enabled\": true}\n")
    }

    /** Stops [process] and what it started: politely, then by force after 10 s. */
    fun stop(process: Process) {
        val children = process.descendants().toList()
        process.destroy()
        if (!process.waitFor(10, TimeUnit.SECONDS)) process.destroyForcibly()
        children.forEach { it.destroyForcibly() }
    }

    /** `koecode pair --json` until the engine answers with a link [accept] takes. */
    fun pairingLink(koecode: File, data: File, socket: File, env: Map<String, String>, log: File, accept: (PairingLink) -> Boolean): PairingLink {
        val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(40)
        var last = ""
        while (System.nanoTime() < deadline) {
            if (socket.exists()) {
                val p = ProcessBuilder(koecode.path, "pair", "--json", "--data-dir", data.path, "--socket", socket.path)
                    .apply { isolate(environment(), env) }.redirectError(ProcessBuilder.Redirect.DISCARD).start()
                last = p.inputStream.bufferedReader().readText()
                val exited = p.waitFor(10, TimeUnit.SECONDS)
                val line = last.trim()
                if (exited && p.exitValue() == 0 && line.isNotEmpty()) {
                    val text = Json.parseToJsonElement(line).jsonObject["link"]!!.jsonPrimitive.content
                    val link = PairingLink.parse(text)
                    if (accept(link)) return link
                }
            }
            Thread.sleep(250)
        }
        fail("no pairing link within 40 s (last: ${last.take(200)}); log ${log.path}")
    }

    /**
     * Starts the daemon's test DERP relay ([binary], `internal/testutil/testrelay`) on 127.0.0.1, its errors to
     * [log]; its stdin stays open while it should run. Returns it and its address (`127.0.0.1:<port>`).
     */
    fun startRelay(binary: File, log: File): Pair<Process, String> {
        val relay = ProcessBuilder(binary.path, "-quiet").redirectError(log).start()
        // Its first line is «relay 127.0.0.1:<port>».
        val address = relay.inputStream.bufferedReader().readLine()?.removePrefix("relay ")
        if (address == null) {
            stop(relay)
            fail("the relay printed no address; log ${log.path}")
        }
        return relay to address
    }

    /**
     * The fork's trust of a test relay ([io.tailcat.InsecureRelayTrust], internal to the fork so that no release
     * code can reach it): the local relay's certificate is a test one.
     */
    fun trustTestRelay(enabled: Boolean) {
        val type = Class.forName("io.tailcat.InsecureRelayTrust")
        val instance = type.getField("INSTANCE").get(null)
        type.getMethod("setEnabledForTests", Boolean::class.javaPrimitiveType).invoke(instance, enabled)
    }

    /** Parts of the names of the variables that carry an agent's credentials. */
    private val CREDENTIALS = listOf("API_KEY", "OAUTH_TOKEN", "AUTH_TOKEN")

    private fun findGo(): String? {
        val dirs = System.getenv("PATH").orEmpty().split(File.pathSeparator) + listOf("/opt/homebrew/bin", "/usr/local/go/bin", "/usr/local/bin")
        return dirs.map { File(it, "go") }.firstOrNull { it.canExecute() }?.path
    }
}
