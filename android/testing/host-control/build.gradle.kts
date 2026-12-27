// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// What the emulator's tests use to drive the fake engines (scripts/fake-hosts.sh) from outside the app: the
// instrumentation arguments they agree on, a typed client of their control port, and polling for what the app
// does off the UI. Shared by the app's instrumented tests and the minified build's smoke test
// (testing/minified-smoke). Pure Kotlin/JVM; never in the app.
plugins {
    alias(libs.plugins.kotlin.jvm)
}

kotlin {
    jvmToolchain(17)
}

dependencies {
    // KoeJson, for the JSON the controls answer (FakeEngineControl).
    implementation(libs.koewire)
}
