// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Per-engine state and reducers over KoeWire events: pure Kotlin/JVM, no Android imports.
plugins {
    alias(libs.plugins.kotlin.jvm)
}

kotlin {
    jvmToolchain(17)
}

// The contract fixtures of the KoeWire schema: every one that touches the state is reduced by the tests.
val fixtures = rootProject.file("../protocol/schema/koewire/fixtures")
// The common table of the chat's work thread every app's rule reads (ChatThreadCasesTest).
val chatThreadCases = rootProject.file("../assets/chat-thread/cases.json")

dependencies {
    api(project(":core:connection"))
    api(libs.koewire)
    api(libs.kotlinx.coroutines.core)

    testImplementation(libs.kotlin.test)
    testImplementation(testFixtures(project(":core:connection")))
    testImplementation(libs.kotlinx.coroutines.test)
}

tasks.test {
    useJUnitPlatform()
    inputs.files(fileTree(fixtures)).withPropertyName("fixtures").withPathSensitivity(PathSensitivity.RELATIVE)
    systemProperty("koecode.koewire.fixturesDir", fixtures.absolutePath)
    inputs.file(chatThreadCases).withPropertyName("chatThreadCases").withPathSensitivity(PathSensitivity.NONE)
    systemProperty("koecode.chatThreadCases", chatThreadCases.absolutePath)
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}
