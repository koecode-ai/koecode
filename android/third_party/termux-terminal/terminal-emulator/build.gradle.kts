// Termux's terminal emulator (VT/xterm: ANSI, 256 colours and truecolour, alternate screen, scrollback), copied
// from termux-app without its JNI process code (third_party/termux-terminal/README.md). Pure Java.
plugins {
    alias(libs.plugins.android.library)
}

android {
    namespace = "com.termux.terminal"
    compileSdk = 37

    defaultConfig {
        minSdk = 31
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    testOptions {
        // Upstream's tests run on the JVM against android.jar's stubs (android.util.Base64, Log).
        unitTests.isReturnDefaultValues = true
    }
}

dependencies {
    testImplementation(libs.junit)
}
