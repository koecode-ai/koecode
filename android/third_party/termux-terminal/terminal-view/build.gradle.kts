// Termux's terminal View (rendering, selection, scrolling, gestures, keyboard input), copied from termux-app
// (third_party/termux-terminal/README.md). It shows a RemoteTerminalSession of terminal-emulator.
plugins {
    alias(libs.plugins.android.library)
}

android {
    namespace = "com.termux.view"
    compileSdk = 37

    defaultConfig {
        minSdk = 31
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    api(project(":termux-terminal-emulator"))
    implementation(libs.androidx.annotation)
}
