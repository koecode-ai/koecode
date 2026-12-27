// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
        // sherpa-onnx (Silero VAD, Parakeet; Apache-2.0): JitPack serves the same AAR as its GitHub release.
        // Only that group is resolved there, so nothing else can come from JitPack.
        maven("https://jitpack.io") {
            content { includeGroup("com.github.k2-fsa.sherpa-onnx") }
        }
    }
}

rootProject.name = "koecode-android"

// koewire, the KoeWire protocol library (ai.koecode:koewire) that koegen generates in the engine's folder
// of this repository: an included build, so a change in protocol/schema/koewire reaches Android by regenerating it.
includeBuild("../protocol/clients/kotlin/koewire")

include(":app")
include(":core:account") // The KoeCode account and the rule for «has Pro»: pure Kotlin/JVM.
include(":core:connection")
include(":core:state")
include(":core:text") // The agent's markdown as plain text, for the app and the voice: pure Kotlin/JVM.
include(":core:testtags") // The app's test tags, shared with the minified build's smoke test.
include(":core:ui")
include(":core:voice") // The voice and audio-route state machines: pure Kotlin/JVM.
// Termux's terminal emulator and view (Apache-2.0), copied and adapted: third_party/termux-terminal/README.md.
include(":termux-terminal-emulator", ":termux-terminal-view")
project(":termux-terminal-emulator").projectDir = file("third_party/termux-terminal/terminal-emulator")
project(":termux-terminal-view").projectDir = file("third_party/termux-terminal/terminal-view")
// tailcat-kotlin (BSD-3), the Tailcat client: a pinned fork, third_party/tailcat-kotlin/VENDORED.md.
include(":tailcat-kotlin")
project(":tailcat-kotlin").projectDir = file("third_party/tailcat-kotlin")
include(":testing:fake-engine") // The fake KoeWire engine of the tests and the emulator (scripts/fake-hosts.sh); never in the app.
include(":testing:fixtures") // The KoeWire builders and the mTLS test server shared by the tests and the fake engine; never in the app.
include(":testing:host-control") // The fake hosts' control port and polling, for the emulator's tests; never in the app.
include(":testing:minified-smoke") // The smoke test of the minified build, from its own APK (scripts/minified-smoke.sh).
