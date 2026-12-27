// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// The KC theme and the composables shared by the screens.
plugins {
    alias(libs.plugins.android.library)
    alias(libs.plugins.kotlin.compose)
}

android {
    namespace = "ai.koecode.ui"
    compileSdk = 37

    defaultConfig {
        minSdk = 31
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
    }

    lint {
        error += listOf("HardcodedText", "MissingTranslation", "ExtraTranslation")
        abortOnError = true
    }
}

kotlin {
    jvmToolchain(17)
}

dependencies {
    api(platform(libs.compose.bom))
    api(libs.compose.ui)
    api(libs.compose.material3)
    api(libs.compose.ui.tooling.preview)
    implementation(libs.compose.material.icons.core)
    debugImplementation(libs.compose.ui.tooling)

    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
}

// KoePixelArtTest reads Koe's art and the home's wave from the Mac's source, the one every app draws.
tasks.withType<Test>().configureEach {
    val koePixelView = rootProject.file("../apple/Shared/Views/KoePixelView.swift")
    inputs.file(koePixelView).withPropertyName("koePixelView").withPathSensitivity(PathSensitivity.NONE)
    jvmArgumentProviders += CommandLineArgumentProvider { listOf("-Dkoecode.koePixelView=${koePixelView.absolutePath}") }
}
