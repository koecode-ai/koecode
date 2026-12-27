// SPDX-License-Identifier: BSD-3-Clause
// Copyright © 2026 Think Big Labs S.L.

// Local change: the regression corpus (every `test` run) and the timed fuzzing campaign (the `fuzz` Gradle task,
// scripts/check.sh's `fuzz` step). VENDORED.md, "Fuzzing".
package io.tailcat

import java.io.File
import java.security.MessageDigest
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertTrue
import kotlin.test.fail

class FuzzTest {
    /** The seeds and every file of `src/jvmTest/resources/fuzz/<target>/` go through their target once. */
    @Test
    fun regressionCorpus() {
        for (name in FuzzTargets.names) {
            val corpus = corpus(name)
            assertTrue(corpus.isNotEmpty(), "No corpus for $name")
            for ((label, input) in FuzzTargets.seeds(name).mapIndexed { i, it -> "seed $i" to it } + corpus) {
                try { FuzzTargets.run(name, input) } catch (failure: Throwable) { fail("$name, $label: $failure", failure) }
            }
        }
    }

    /**
     * Mutations of the seeds and the corpus for `tailcat.fuzz.seconds` seconds per target (the targets in
     * `tailcat.fuzz.targets`, all by default). Without the property, as in the `test` step, it does nothing.
     * A crashing input is written to `tailcat.fuzz.findings`; an input that runs past `tailcat.fuzz.hangSeconds`
     * counts as a hang.
     */
    @Test
    fun campaign() {
        val seconds = System.getProperty("tailcat.fuzz.seconds")?.toLongOrNull() ?: return
        val targets = System.getProperty("tailcat.fuzz.targets")?.split(',')?.filter { it.isNotBlank() } ?: FuzzTargets.names
        val hangMillis = (System.getProperty("tailcat.fuzz.hangSeconds")?.toLongOrNull() ?: 10) * 1000
        val findings = File(System.getProperty("tailcat.fuzz.findings") ?: "build/fuzz-findings")
        val seed = System.getProperty("tailcat.fuzz.seed")?.toLongOrNull() ?: System.nanoTime()
        for (name in targets) {
            require(name in FuzzTargets.names) { "Unknown fuzz target $name" }
            val pool = (FuzzTargets.seeds(name) + corpus(name).map { it.second }).toMutableList()
            val random = Random(seed xor name.hashCode().toLong())
            val current = AtomicReference<ByteArray>(ByteArray(0)); val startedAt = AtomicLong(System.currentTimeMillis())
            val failure = AtomicReference<Throwable?>(null); var runs = 0L
            val until = System.currentTimeMillis() + seconds * 1000
            val worker = Thread {
                try {
                    while (System.currentTimeMillis() < until) {
                        val input = mutate(pool[random.nextInt(pool.size)], pool, random)
                        current.set(input); startedAt.set(System.currentTimeMillis())
                        FuzzTargets.run(name, input); runs++
                        // Keep a few inputs as new starting points, so mutations go deeper than one step.
                        if (pool.size < 512 && random.nextInt(64) == 0) pool.add(input)
                    }
                } catch (thrown: Throwable) { failure.set(thrown) }
            }.apply { isDaemon = true; start() }
            while (worker.isAlive) {
                worker.join(250)
                if (worker.isAlive && System.currentTimeMillis() - startedAt.get() > hangMillis) {
                    failure.compareAndSet(null, IllegalStateException("Hang: one input ran past ${hangMillis / 1000} s"))
                    break
                }
            }
            failure.get()?.let { thrown ->
                val file = save(findings, name, current.get())
                fail("Fuzz target $name failed after $runs inputs (seed $seed), input saved to $file: $thrown", thrown)
            }
            println("fuzz $name: $runs inputs in $seconds s, no findings (seed $seed)")
        }
    }

    private fun save(folder: File, name: String, input: ByteArray): File {
        val digest = MessageDigest.getInstance("SHA-256").digest(input).joinToString("") { "%02x".format(it) }.take(16)
        return File(folder, "$name/crash-$digest.bin").also { it.parentFile.mkdirs(); it.writeBytes(input) }
    }

    private fun corpus(name: String): List<Pair<String, ByteArray>> {
        val folder = FuzzTest::class.java.getResource("/fuzz/$name")
        val files = folder?.let { File(it.toURI()).listFiles().orEmpty().filter { f -> f.isFile }.sortedBy { f -> f.name }.map { f -> f.name to f.readBytes() } }
        return files.orEmpty() + if (name == "address") sharedAddresses() else emptyList()
    }

    /**
     * Local change: the `tc` texts of KoeCode's common address corpus (`tailcat.fuzz.sharedAddresses`, a JSON file
     * whose texts are plain base64url, ASCII and a few non-ASCII letters, never a quote or a backslash).
     */
    private fun sharedAddresses(): List<Pair<String, ByteArray>> {
        val path = System.getProperty("tailcat.fuzz.sharedAddresses") ?: return emptyList()
        return Regex("\"name\": \"([^\"]*)\",\\s*\"tc\": \"([^\"\\\\]*)\"").findAll(File(path).readText())
            .map { "shared: ${it.groupValues[1]}" to it.groupValues[2].encodeToByteArray() }.toList()
            .also { check(it.isNotEmpty()) { "No address in $path" } }
    }

    private companion object {
        /** Lengths and values that tend to find bugs in parsers. */
        val interesting = listOf(0L, 1L, 23L, 24L, 31L, 32L, 127L, 128L, 255L, 256L, 1024L, 65535L, 65536L, 65568L,
            (1L shl 20) + 64, (1L shl 20) + 65, 0x7fffffffL, 0x80000000L, 0xffffffffL)

        fun mutate(base: ByteArray, pool: List<ByteArray>, random: Random): ByteArray {
            var data = base.copyOf()
            repeat(1 + random.nextInt(4)) {
                data = when (random.nextInt(9)) {
                    0 -> data.also { if (it.isNotEmpty()) { val i = random.nextInt(it.size); it[i] = (it[i].toInt() xor (1 shl random.nextInt(8))).toByte() } }
                    1 -> data.also { if (it.isNotEmpty()) it[random.nextInt(it.size)] = random.nextInt(256).toByte() }
                    2 -> data.also { if (it.isNotEmpty()) it[random.nextInt(it.size)] = listOf(0, 0xff, 0x7f, 0x80, 0x18, 0x19, 0x1a, 0x1b, 0x1f)[random.nextInt(9)].toByte() }
                    3 -> if (data.isEmpty()) data else { val at = random.nextInt(data.size); val n = random.nextInt(minOf(64, data.size - at) + 1); data.copyOfRange(0, at) + data.copyOfRange(at + n, data.size) }
                    4 -> { val at = random.nextInt(data.size + 1); data.copyOfRange(0, at) + random.nextBytes(1 + random.nextInt(32)) + data.copyOfRange(at, data.size) }
                    5 -> if (data.size < 4) data else data.also {
                        // A big-endian 32-bit or 16-bit length, as in DERP, STUN and CBOR heads.
                        val value = interesting[random.nextInt(interesting.size)]; val width = if (random.nextBoolean()) 4 else 2
                        val at = random.nextInt(it.size - width + 1); for (i in 0 until width) it[at + i] = (value ushr ((width - 1 - i) * 8)).toByte()
                    }
                    6 -> if (data.isEmpty()) data else { val at = random.nextInt(data.size); val n = 1 + random.nextInt(minOf(256, data.size - at)); data.copyOfRange(0, at + n) + data.copyOfRange(at, data.size) }
                    7 -> { val other = pool[random.nextInt(pool.size)]; val cut = random.nextInt(data.size + 1); data.copyOfRange(0, cut) + other.copyOfRange(random.nextInt(other.size + 1), other.size) }
                    else -> data.copyOf(random.nextInt(data.size + 1))
                }
            }
            return if (data.size > 70_000) data.copyOf(70_000) else data
        }
    }
}
