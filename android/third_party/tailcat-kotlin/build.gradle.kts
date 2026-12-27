// SPDX-License-Identifier: BSD-3-Clause
// Copyright (c) 2026 slopus & contributors; local changes Copyright © 2026 Think Big Labs S.L.

// tailcat-kotlin, the Tailcat client (VENDORED.md). The upstream multiplatform layout is kept so the fork
// stays easy to compare with its origin, but only the JVM target is built: Android consumes it as a plain
// JVM library, the same as :core:connection.
plugins {
    alias(libs.plugins.kotlin.multiplatform)
}

kotlin {
    jvmToolchain(17)
    jvm()
    applyDefaultHierarchyTemplate()
    sourceSets {
        // Local change: the cryptography is BouncyCastle's light-weight API (VENDORED.md). Only the JVM target is
        // built, so the JVM library can sit in commonMain.
        commonMain.dependencies { implementation(libs.bouncycastle.bcprov) }
        commonTest.dependencies { implementation(kotlin("test")) }
        val jvmAndAndroidMain by creating { dependsOn(commonMain.get()) }
        jvmMain.get().dependsOn(jvmAndAndroidMain)
    }
}

tasks.withType<Test>().configureEach {
    useJUnitPlatform()
    // Local change: the address target also starts from KoeCode's common corpus of malformed addresses.
    val sharedAddresses = rootProject.file("../protocol/schema/koewire/vectors/tailcat-address.json")
    inputs.file(sharedAddresses).withPropertyName("sharedAddresses").withPathSensitivity(PathSensitivity.RELATIVE)
    systemProperty("tailcat.fuzz.sharedAddresses", sharedAddresses.absolutePath)
    // Live tests (TLS, a local relay) only run when their variables are set; a change in them must
    // invalidate the results even with unchanged code.
    listOf("TAILCAT_LOCAL_RELAY_PORT", "TAILCAT_PLATFORM_TLS_HOST", "TAILCAT_PLATFORM_TLS_PORT",
        "TAILCAT_PLATFORM_SELF_TLS_HOST", "TAILCAT_PLATFORM_SELF_TLS_PORT").forEach { name ->
        inputs.property(name, providers.environmentVariable(name).orElse(""))
    }
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}

// The project's `test` step (scripts/check.sh) runs every module's `test` task: this one is the JVM target's.
tasks.register("test") {
    group = "verification"
    description = "Runs the JVM tests of tailcat-kotlin."
    dependsOn("jvmTest")
}

// Local change: the fuzzing campaign (VENDORED.md, "Fuzzing"; scripts/check.sh's `fuzz` step). The regression corpus
// runs in `test` (FuzzTest.regressionCorpus); this task runs FuzzTest.campaign with a time budget per target:
//   ./gradlew :tailcat-kotlin:fuzz -Ptailcat.fuzz.seconds=300 [-Ptailcat.fuzz.targets=address,derp]
// The heap is kept small, so a parser that allocates what a peer declares fails with OutOfMemoryError.
tasks.register<Test>("fuzz") {
    group = "verification"
    description = "Fuzzes the address, DERP, disco and WireGuard parsers for a time per target."
    val jvmTest = tasks.named<Test>("jvmTest").get()
    testClassesDirs = jvmTest.testClassesDirs
    classpath = jvmTest.classpath
    filter { includeTestsMatching("io.tailcat.FuzzTest.campaign") }
    maxHeapSize = "256m"
    outputs.upToDateWhen { false }
    systemProperty("tailcat.fuzz.seconds", providers.gradleProperty("tailcat.fuzz.seconds").getOrElse("60"))
    providers.gradleProperty("tailcat.fuzz.targets").orNull?.let { systemProperty("tailcat.fuzz.targets", it) }
    providers.gradleProperty("tailcat.fuzz.seed").orNull?.let { systemProperty("tailcat.fuzz.seed", it) }
    systemProperty("tailcat.fuzz.findings", layout.buildDirectory.dir("fuzz-findings").get().asFile.absolutePath)
    testLogging { events("passed", "failed"); showStandardStreams = true }
}
