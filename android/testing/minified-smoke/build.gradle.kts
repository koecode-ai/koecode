// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// testing:minified-smoke: the smoke test of the minified build, from its own APK.
//
// The app's `minified` build type is the release as R8 leaves it, signed with the debug key. Instrumented tests
// in the app's own process (app/src/androidTest) need classes of their libraries that R8 removes from it, so this
// APK instruments only itself and drives the app from outside, through UiAutomator and the shell, as Macrobenchmark
// does: the app under test is exactly the release's code. scripts/minified-smoke.sh runs it (and check.sh, that).
plugins {
    alias(libs.plugins.android.test)
}

android {
    namespace = "ai.koecode.smoke"
    compileSdk = 37

    defaultConfig {
        minSdk = 31
        targetSdk = 36
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"
    }

    // Built against the app's minified variant only, and signed like it (the debug key).
    targetProjectPath = ":app"
    buildTypes {
        create("minified") {
            isDebuggable = true
            signingConfig = signingConfigs.getByName("debug")
            matchingFallbacks += listOf("release")
        }
    }
    experimentalProperties["android.experimental.self-instrumenting"] = true

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

kotlin {
    jvmToolchain(17)
}

androidComponents {
    beforeVariants(selector().all()) { it.enable = it.buildType == "minified" }
}

dependencies {
    // The app's test tags, the same constants its screens set.
    implementation(project(":core:testtags"))
    // The fake hosts' control port and polling, as the app's instrumented tests.
    implementation(project(":testing:host-control"))
    implementation(libs.junit)
    implementation(libs.androidx.test.ext.junit)
    implementation(libs.androidx.test.runner)
    implementation(libs.androidx.test.uiautomator)
}
