// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// What the build files of more than one module share.
plugins {
    `kotlin-dsl`
}

// Outside the repository with KOECODE_BUILD_DIR, as every module (../build.gradle.kts).
System.getenv("KOECODE_BUILD_DIR")?.takeIf { it.isNotBlank() }?.let { layout.buildDirectory.set(file("$it/buildSrc")) }

dependencies {
    testImplementation(kotlin("test"))
}

tasks.test {
    useJUnitPlatform()
}
