// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import ai.koecode.gradle.GoGenerator

// The voice state machines, translated from the iPhone: the VoiceFSM, the AudioRouteFSM
// and the clock and timers they share. Pure Kotlin/JVM, no Android imports: :app wires them to real audio.
plugins {
    alias(libs.plugins.kotlin.jvm)
    // testFixtures: the fake clock and timers, shared with the tests of :app's voice services.
    `java-test-fixtures`
}

kotlin {
    jvmToolchain(17)
}

dependencies {
    // The controllers' StateFlows.
    api(libs.kotlinx.coroutines.core)
    // MarkdownText: the agent's words are read without their markdown.
    implementation(project(":core:text"))
    // SpokenTable reads the generated spoken.json.
    implementation(libs.kotlinx.serialization.json)

    testImplementation(libs.kotlin.test)
}

// What the voice says and the words it understands come from the common catalog's area `spoken`
// (../assets/texts/source/spoken.<lang>.arb; assets/texts/README.md, «The voice: `spoken`»): each build writes
// `texts spoken -target android`'s spoken.json into this module's resources, where SpokenTable reads it, here, in the
// JVM tests and in the app, which packages it with this module. Nothing of it is tracked in android/, and it is not an
// Android resource: the voice's languages are not the interface's (values/ and values-es/ only). A broken catalog
// fails the build with the generator's lines, each naming assets/texts, the file and the key.
@CacheableTask
abstract class GenerateSpokenTable : GoGenerator() {
    /** The generator's module, ../assets/texts, where it runs. Its files that count are [sources]. */
    @get:Internal
    abstract val generator: DirectoryProperty

    /**
     * What the table comes from: the catalog (source/), the generator's Go code, and what it checks the catalog
     * against (texts.yaml and the guide's index), as for :app's texts.
     */
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val sources: ConfigurableFileCollection

    /** The resources' root: spoken.json goes in [FOLDER], SpokenTable's package. */
    @get:OutputDirectory
    abstract val output: DirectoryProperty

    @TaskAction
    fun generate() {
        val out = output.get().asFile
        out.deleteRecursively()
        run("assets/texts", generator.get().asFile, "run", "./cmd/texts", "spoken", "-target", "android", "-out", File(out, FOLDER).path)
    }

    companion object {
        /** The folder of SpokenTable.RESOURCE, its package's. */
        const val FOLDER = "ai/koecode/voice/spoken"
    }
}

val textsGenerator: Directory = rootProject.layout.projectDirectory.dir("../assets/texts")
val generateSpokenTable = tasks.register<GenerateSpokenTable>("generateSpokenTable") {
    group = "build"
    description = "Generates the voice's phrases and words, spoken.json, from ../assets/texts."
    generator.set(textsGenerator)
    sources.from(
        fileTree(textsGenerator) {
            include("go.mod", "**/*.go", "source/**")
            exclude("**/*_test.go")
        },
        rootProject.layout.projectDirectory.file("../protocol/schema/koewire/texts.yaml"),
        rootProject.layout.projectDirectory.file("../assets/guide/source/index.json"),
    )
    output.set(layout.buildDirectory.dir("generated/spoken"))
}
sourceSets.main {
    resources.srcDir(generateSpokenTable.flatMap { it.output })
}

tasks.test {
    useJUnitPlatform()
    // SpokenTextTest and SpokenAnswersTest compare the generated table with the catalog's sources, where they are.
    val spokenSources = textsGenerator.dir("source")
    inputs.dir(spokenSources).withPropertyName("spokenSources").withPathSensitivity(PathSensitivity.RELATIVE)
    jvmArgumentProviders += CommandLineArgumentProvider {
        listOf("-Dkoecode.spokenSources=${spokenSources.asFile.absolutePath}")
    }
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}
