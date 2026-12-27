// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

plugins {
    kotlin("jvm") version "2.2.21"
    kotlin("plugin.serialization") version "2.2.21"
    `java-library`
}

group = "ai.koecode"
version = "0.4.0"

// Build outputs can go outside the source tree: -Pkoewire.buildDir=<dir>.
providers.gradleProperty("koewire.buildDir").orNull?.let { layout.buildDirectory.set(file(it)) }

kotlin {
    jvmToolchain(17)
}

sourceSets {
    main {
        // Written by `go run ./cmd/koegen` from the module root; do not edit.
        kotlin.srcDir("src/generated/kotlin")
    }
}

dependencies {
    api("org.jetbrains.kotlinx:kotlinx-serialization-json:1.8.1")
    api("org.msgpack:msgpack-core:0.9.8")

    testImplementation(kotlin("test"))
    testRuntimeOnly("org.junit.platform:junit-platform-launcher")
}

tasks.test {
    useJUnitPlatform()
    // FixtureTest reads the contract fixtures of the KoeWire schema: a change there
    // must rerun the tests. A file tree, not inputs.dir, so the build works
    // while the folder does not exist yet.
    val fixtures = file("../../../schema/koewire/fixtures")
    inputs.files(fileTree(fixtures)).withPropertyName("fixtures").withPathSensitivity(PathSensitivity.RELATIVE)
    systemProperty("koewire.fixturesDir", fixtures.absolutePath)
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}
