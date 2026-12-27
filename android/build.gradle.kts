// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.android.library) apply false
    alias(libs.plugins.android.test) apply false
    // Also pins the Kotlin Gradle plugin that AGP's built-in Kotlin uses to the catalog's version.
    alias(libs.plugins.kotlin.jvm) apply false
    alias(libs.plugins.kotlin.multiplatform) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
}

// Build outputs can live outside the repository: KOECODE_BUILD_DIR=/some/dir ./gradlew …
// (koewire, an included build, takes -Pkoewire.buildDir=<dir> instead: scripts/check.sh passes both).
System.getenv("KOECODE_BUILD_DIR")?.takeIf { it.isNotBlank() }?.let { outDir ->
    allprojects {
        val dirName = if (path == ":") "root" else path.removePrefix(":").replace(':', '-')
        layout.buildDirectory.set(file("$outDir/$dirName"))
    }
}

// koewire's own tests (its fixture test over protocol/schema/koewire/fixtures included), run from this project.
tasks.register("koewireTest") {
    group = "verification"
    description = "Runs the tests of the included koewire build."
    dependsOn(gradle.includedBuild("koewire").task(":test"))
}
