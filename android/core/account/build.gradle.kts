// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// The KoeCode account of the app: the rule for «has Pro» over the shared tables of
// ../assets/pro, the signed client of the accounts service and of the push relay's registration, and the one
// holder of the account. Pure Kotlin/JVM, no Android imports: the app adds the Keystore key and the sealed store.
plugins {
    alias(libs.plugins.kotlin.jvm)
    alias(libs.plugins.kotlin.serialization)
    `java-test-fixtures`
}

kotlin {
    jvmToolchain(17)
}

dependencies {
    api(libs.kotlinx.coroutines.core)
    api(libs.okhttp)
    implementation(libs.kotlinx.serialization.json)
    // Ed25519 of the service's proofs: only the light-weight API (Ed25519Signer), never the JCA provider.
    implementation(libs.bouncycastle.bcprov)

    testFixturesApi(libs.kotlinx.coroutines.core)
    testFixturesImplementation(libs.kotlinx.serialization.json)
    testFixturesImplementation(libs.okhttp)

    testImplementation(libs.kotlin.test)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.kotlinx.serialization.json)
}

// The tests read the shared tables where they are, never a copy, and build the test services from their sources.
val proCases = rootProject.file("../assets/pro")
val daemon = rootProject.file("../engine")

tasks.test {
    inputs.files(listOf("engine/tools/appsim", "engine/internal/pushrelay/pushrelaytest", "assets/signed").map { rootProject.file("../$it") })
        .withPropertyName("appsim").withPathSensitivity(PathSensitivity.RELATIVE)
    useJUnitPlatform()
    inputs.files(proCases.resolve("proof-cases.json"), proCases.resolve("request-cases.json"), proCases.resolve("services.json"))
        .withPropertyName("proCases").withPathSensitivity(PathSensitivity.RELATIVE)
    systemProperty("koecode.proCases", proCases.absolutePath)
    systemProperty("koecode.daemonDir", daemon.absolutePath)
    // Where the tests build appsim: the plan's build folder when there is one.
    systemProperty(
        "koecode.serviceBuildDir",
        (System.getenv("KOECODE_BUILD_DIR") ?: System.getenv("KOE_BUILD_DIR"))?.let { "$it/account-services" }
            ?: layout.buildDirectory.dir("account-services").get().asFile.absolutePath,
    )
    testLogging {
        events("failed")
        exceptionFormat = org.gradle.api.tasks.testing.logging.TestExceptionFormat.FULL
    }
}
