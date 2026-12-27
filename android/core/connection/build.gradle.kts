// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Connection to engines: pure Kotlin/JVM, no Android imports, so its tests run on the JVM.
// Whatever needs Android (Keystore, NsdManager, network) comes in through interfaces that :app implements.
plugins {
    alias(libs.plugins.kotlin.jvm)
    // The paired engines' JSON file (engine.JsonFilePairedEngineStore).
    alias(libs.plugins.kotlin.serialization)
    // testFixtures: SoftwareIdentity, the client harness and the paired-engine builder, shared with the tests
    // of other modules without shipping them in the app.
    `java-test-fixtures`
}

kotlin {
    jvmToolchain(17)
}

dependencies {
    api(libs.koewire)
    api(libs.kotlinx.coroutines.core)
    // WebSocket over our own SSLSocketFactory (mTLS with the Keystore identity, the server pinned by SPKI).
    api(libs.okhttp)
    implementation(libs.kotlinx.serialization.json)
    // CPace's X25519 on any point and the field arithmetic of Elligator2 (pairing.PinExchange).
    implementation(libs.bouncycastle.bcprov)
    // The Tailcat client (third_party/tailcat-kotlin): the remote route through NAT, under our own TLS.
    api(project(":tailcat-kotlin"))

    // A software P-256 identity (exportable key: JVM tests only), and what every module's tests share with
    // the fake engine: the KoeWire builders and the TLS WebSocket server (testing:fixtures).
    testFixturesApi(project(":testing:fixtures"))
    testFixturesApi(libs.okhttp.tls)
    testFixturesApi(libs.kotlinx.coroutines.core)

    testImplementation(libs.kotlin.test)
    testImplementation(libs.kotlinx.coroutines.test)
}

// The PIN exchange's shared vectors, from the KoeWire schema (protocol/schema/koewire).
val pinVectors = rootProject.file("../protocol/schema/koewire/vectors/pairing-pin.json")
// The common table of loopback URL cases every client reads (LoopbackUrlCasesTest).
val loopbackUrlCases = rootProject.file("../assets/loopback/url-cases.json")
// The pairing links and Tailcat addresses every client reads the same way.
val sharedVectors = rootProject.file("../protocol/schema/koewire/vectors")

tasks.test {
    useJUnitPlatform()
    val cases = rootProject.file("../assets/connections/cases.json")
    inputs.file(cases).withPropertyName("connections").withPathSensitivity(PathSensitivity.NONE)
    systemProperty("koecode.connections", cases.absolutePath)
    val notices = rootProject.file("../assets/connection-notice/cases.json")
    inputs.file(notices).withPropertyName("connectionNotices").withPathSensitivity(PathSensitivity.NONE)
    systemProperty("koecode.connectionNotices", notices.absolutePath)
    inputs.file(pinVectors).withPropertyName("pinVectors").withPathSensitivity(PathSensitivity.RELATIVE)
    systemProperty("koecode.pinVectors", pinVectors.absolutePath)
    inputs.files(sharedVectors.resolve("pairing-link.json"), sharedVectors.resolve("tailcat-address.json"))
        .withPropertyName("sharedVectors").withPathSensitivity(PathSensitivity.RELATIVE)
    inputs.dir(sharedVectors.resolve("deflate")).withPropertyName("deflateVectors").withPathSensitivity(PathSensitivity.RELATIVE)
    systemProperty("koecode.vectorsDir", sharedVectors.absolutePath)
    inputs.file(loopbackUrlCases).withPropertyName("loopbackUrlCases").withPathSensitivity(PathSensitivity.NONE)
    systemProperty("koecode.loopbackUrlCases", loopbackUrlCases.absolutePath)
    // The real-engine tests (RealEngine*Test) build the engine and its test tools from here (skipped without Go).
    systemProperty("koecode.daemonDir", rootProject.file("../engine").absolutePath)
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}
