// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// testing:fixtures: what the tests of every module and the fake engine share, never in the app: the builders of
// KoeWire objects (KoeWireFixtures) and the TLS WebSocket server with a mandatory client certificate (MtlsWebSocketServer).
// A plain library, so the fake engine's own code takes it without another module's testFixtures; core:connection's
// testFixtures pass it on to the tests that use them.
plugins {
    alias(libs.plugins.kotlin.jvm)
}

kotlin {
    jvmToolchain(17)
}

dependencies {
    api(libs.koewire)
    // MtlsWebSocketServer reads a client certificate's SPKI pin with core:connection's Spki.
    implementation(project(":core:connection"))
    api(libs.mockwebserver3)
    api(libs.okhttp.tls)
}
