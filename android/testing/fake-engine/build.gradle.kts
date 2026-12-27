// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// testing:fake-engine: a fake KoeWire engine, JVM only, never in the app.
// The JVM tests of the KoeWire connection run against it (src/test), and scripts/fake-hosts.sh starts it on
// the Mac for the emulator, which reaches it at 10.0.2.2.
plugins {
    alias(libs.plugins.kotlin.jvm)
    application
}

kotlin {
    jvmToolchain(17)
}

application {
    mainClass.set("ai.koecode.testing.engine.FakeEngineMainKt")
    applicationName = "fake-engine"
}

// The contract fixtures of the KoeWire schema, replayed by the engine (FakeEngine.replayFixtures).
val fixtures = rootProject.file("../protocol/schema/koewire/fixtures")

dependencies {
    implementation(libs.koewire)
    implementation(libs.kotlinx.coroutines.core)
    // The app's own pieces it answers with: the PIN exchange's responder, SPKI pins, session diffs, the logger.
    implementation(project(":core:connection"))
    // MtlsWebSocketServer (mockwebserver3, a mandatory client certificate, a self-signed server certificate)
    // and the KoeWire builders of the scenarios.
    implementation(project(":testing:fixtures"))

    // The client side: core:connection's transport, protocol sessions and pairing.
    testImplementation(project(":core:connection"))
    // SoftwareIdentity and the client harness.
    testImplementation(testFixtures(project(":core:connection")))
    // The app's git diff parser reads back what FakeGit writes.
    testImplementation(project(":core:state"))
    testImplementation(libs.kotlin.test)
    testImplementation(libs.kotlinx.coroutines.test)
}

tasks.test {
    useJUnitPlatform()
    inputs.files(fileTree(fixtures)).withPropertyName("fixtures").withPathSensitivity(PathSensitivity.RELATIVE)
    systemProperty("koecode.koewire.fixturesDir", fixtures.absolutePath)
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}

tasks.named<JavaExec>("run") {
    systemProperty("koecode.koewire.fixturesDir", fixtures.absolutePath)
}
