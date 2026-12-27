// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// The app's test tags (ai.koecode.testtags): the app's screens set them, its instrumented tests and the minified
// build's smoke test (testing/minified-smoke, which cannot see the app's classes) look for them. Pure Kotlin/JVM,
// constants only.
plugins {
    alias(libs.plugins.kotlin.jvm)
}

kotlin {
    jvmToolchain(17)
}
