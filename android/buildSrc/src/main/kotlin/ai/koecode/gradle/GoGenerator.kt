// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.gradle

import java.io.ByteArrayOutputStream
import java.io.File
import javax.inject.Inject
import org.gradle.api.DefaultTask
import org.gradle.api.GradleException
import org.gradle.api.provider.Property
import org.gradle.api.provider.ProviderFactory
import org.gradle.api.tasks.Internal
import org.gradle.process.ExecOperations

/**
 * A task that runs a generator of ../assets (a Go module, standard library only) in its folder. Go is $KOE_GO, or
 * else `go` on the PATH; it runs with the local toolchain and never the network (GOTOOLCHAIN=local, GOPROXY=off).
 */
abstract class GoGenerator : DefaultTask() {
    /** $KOE_GO, when set: the go binary to use. Not an input: where Go is does not change what it generates. */
    @get:Internal
    abstract val koeGo: Property<String>

    /** $PATH, to look for `go` when $KOE_GO is not set. */
    @get:Internal
    abstract val searchPath: Property<String>

    @get:Inject
    abstract val exec: ExecOperations

    @get:Inject
    abstract val providers: ProviderFactory

    init {
        koeGo.convention(providers.environmentVariable("KOE_GO"))
        searchPath.convention(providers.environmentVariable("PATH"))
    }

    /**
     * Runs `go [args]` in [dir]. Its output goes to the info log when it succeeds; when it fails, the build fails with
     * every line it wrote, each after [what], so the message names the source and what is wrong in it.
     */
    protected fun run(what: String, dir: File, vararg args: String) {
        val go = findGo(what, koeGo.orNull, searchPath.orNull)
        val output = ByteArrayOutputStream()
        val result = exec.exec {
            workingDir = dir
            environment("GOTOOLCHAIN", "local")
            environment("GOPROXY", "off")
            commandLine(go.path, *args)
            standardOutput = output
            errorOutput = output
            isIgnoreExitValue = true
        }
        val lines = output.toString(Charsets.UTF_8).lines().filter { it.isNotBlank() }
        if (result.exitValue != 0) {
            throw GradleException(
                "$what: the generator failed (exit status ${result.exitValue}):\n" + lines.joinToString("\n") { "$what: $it" },
            )
        }
        lines.forEach { logger.info(it) }
    }
}

/**
 * The go binary: [koeGo] when set, which must be one, or else the first `go` of [searchPath]. A failure says how to get
 * one; [what] names in it what is generated.
 */
internal fun findGo(what: String, koeGo: String?, searchPath: String?): File {
    if (!koeGo.isNullOrBlank()) {
        return File(koeGo).takeIf { it.isFile && it.canExecute() }
            ?: throw GradleException("$what: KOE_GO is $koeGo, which is not an executable go binary")
    }
    return searchPath.orEmpty().split(File.pathSeparator).filter { it.isNotBlank() }
        .flatMap { dir -> listOf(File(dir, "go"), File(dir, "go.exe")) }
        .firstOrNull { it.isFile && it.canExecute() }
        ?: throw GradleException(
            "$what: Go not found, and it is generated with it: install Go (any release since 1.22) or set KOE_GO to the " +
                "go binary (docs/android.md)",
        )
}
