// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import ai.koecode.gradle.GoGenerator
import com.android.build.api.artifact.ScopedArtifact
import com.android.build.api.artifact.SingleArtifact
import com.android.build.api.variant.ScopedArtifacts
import java.util.Properties
import java.util.zip.ZipFile

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    // Type-safe Navigation Compose routes (@Serializable destinations).
    alias(libs.plugins.kotlin.serialization)
}

// The app's version, generated in gradle.properties (docs/release/signing.md, «Versions»).
data class ReleaseVersion(val code: Int, val name: String)

val releaseVersion: ReleaseVersion = run {
    val code = providers.gradleProperty("koecode.versionCode").orNull
        ?: throw GradleException("gradle.properties has no koecode.versionCode")
    val name = providers.gradleProperty("koecode.versionName").orNull
        ?: throw GradleException("gradle.properties has no koecode.versionName")
    val parsed = code.toIntOrNull()?.takeIf { it in 1..2_100_000_000 }
        ?: throw GradleException("koecode.versionCode must be a whole number from 1 to 2100000000, not '$code'")
    if (!Regex("""\d+\.\d+\.\d+""").matches(name)) {
        throw GradleException("koecode.versionName must be MAJOR.MINOR.PATCH, not '$name'")
    }
    ReleaseVersion(parsed, name)
}

// The publisher's TelemetryDeck app (docs/android.md, «Telemetry»), as the Apple apps' KOECODE_TELEMETRYDECK_APP_ID_*.
// Each value is a property of local.properties (git-ignored) or else an environment variable (CI). Empty, the default
// of every checkout: the app never starts TelemetryDeck.
val localProperties: Properties = Properties().apply {
    providers.fileContents(rootProject.layout.projectDirectory.file("local.properties")).asText.orNull?.let { load(it.reader()) }
}

fun localOrEnv(property: String, env: String, pattern: Regex, what: String): String {
    val value = (localProperties.getProperty(property)?.takeIf { it.isNotBlank() } ?: providers.environmentVariable(env).orNull)
        ?.trim().orEmpty()
    if (value.isNotEmpty() && !pattern.matches(value)) throw GradleException("$property / $env must be $what")
    return value
}

val telemetryDeckAppId = localOrEnv(
    "koecode.telemetryDeckAppId", "KOECODE_TELEMETRYDECK_APP_ID",
    Regex("[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}"), "a TelemetryDeck app id (a UUID)",
)
// An official release (scripts/release.sh) stops here, before compiling anything, rather than go out without telemetry.
if (providers.gradleProperty("koecode.requireTelemetry").orNull == "true" && telemetryDeckAppId.isEmpty()) {
    throw GradleException(
        "No TelemetryDeck app id: set koecode.telemetryDeckAppId in local.properties or KOECODE_TELEMETRYDECK_APP_ID",
    )
}
val telemetryDeckNamespace = localOrEnv(
    "koecode.telemetryDeckNamespace", "KOECODE_TELEMETRYDECK_NAMESPACE",
    Regex("[A-Za-z0-9._-]+"), "a TelemetryDeck namespace (letters, digits, '.', '_' or '-')",
)

// The publisher's Firebase app, for push through FCM: four values from local.properties
// or the environment, all four or none. None, the default of every checkout: the app never starts Firebase, asks for
// no token and registers no push channel.
data class FirebaseApp(val applicationId: String, val apiKey: String, val projectId: String, val senderId: String)

val firebaseValues: Map<String, String> = mapOf(
    "applicationId" to localOrEnv(
        "koecode.firebase.applicationId", "KOECODE_FIREBASE_APPLICATION_ID",
        Regex("1:[0-9]+:android:[0-9a-f]+"), "a Firebase Android app id (1:<number>:android:<hex>)",
    ),
    "apiKey" to localOrEnv(
        "koecode.firebase.apiKey", "KOECODE_FIREBASE_API_KEY",
        Regex("AIza[0-9A-Za-z_-]{35}"), "a Firebase API key (AIza…)",
    ),
    "projectId" to localOrEnv(
        "koecode.firebase.projectId", "KOECODE_FIREBASE_PROJECT_ID",
        Regex("[a-z][a-z0-9-]{4,28}[a-z0-9]"), "a Firebase project id",
    ),
    "senderId" to localOrEnv(
        "koecode.firebase.senderId", "KOECODE_FIREBASE_SENDER_ID",
        Regex("[0-9]+"), "a Firebase project number",
    ),
)
val firebaseApp: FirebaseApp? = run {
    val set = firebaseValues.filterValues { it.isNotEmpty() }
    when (set.size) {
        0 -> null
        firebaseValues.size -> FirebaseApp(set.getValue("applicationId"), set.getValue("apiKey"), set.getValue("projectId"), set.getValue("senderId"))
        else -> throw GradleException(
            "Firebase needs all four of koecode.firebase.{applicationId,apiKey,projectId,senderId} or none; missing: " +
                (firebaseValues.keys - set.keys).joinToString(),
        )
    }
}

// The upload key's four values: each a Gradle property (koecode.upload.*, best in ~/.gradle/gradle.properties)
// or else an environment variable (KOECODE_UPLOAD_*). uploadKey is null unless all four are set, and
// uploadKeyMissing names the ones that are not.
data class UploadKey(val storeFile: String, val storePassword: String, val keyAlias: String, val keyPassword: String)

// koecode.signedApart: scripts/release.sh signs the bundle afterwards, where no dependency's code runs, so the key is
// not read here even if there is one.
val signedApart = providers.gradleProperty("koecode.signedApart").orNull == "true"
val uploadKeyValues: Map<String, String?> = listOf("storeFile", "storePassword", "keyAlias", "keyPassword").associate { field ->
    val env = "KOECODE_UPLOAD_" + field.replace(Regex("([A-Z])"), "_$1").uppercase()
    "koecode.upload.$field / $env" to
        (providers.gradleProperty("koecode.upload.$field").orNull ?: providers.environmentVariable(env).orNull)
            ?.takeIf { it.isNotBlank() && !signedApart }
}
val uploadKeyMissing: List<String> = uploadKeyValues.filterValues { it == null }.keys.toList()
val uploadKey: UploadKey? = if (uploadKeyMissing.isEmpty()) {
    val v = uploadKeyValues.values.map { it!! }
    UploadKey(storeFile = v[0], storePassword = v[1], keyAlias = v[2], keyPassword = v[3])
} else {
    null
}

android {
    namespace = "ai.koecode.android"
    compileSdk = 37

    defaultConfig {
        applicationId = "ai.koecode.android"
        minSdk = 31
        targetSdk = 36
        // Generated from release.json in gradle.properties (koecode.versionCode, koecode.versionName). The rule is in
        // docs/release/signing.md, «Versions».
        versionCode = releaseVersion.code
        versionName = releaseVersion.name
        // The publisher's TelemetryDeck app id and namespace; no id: no telemetry ([PublisherConfig]).
        buildConfigField("String", "TELEMETRYDECK_APP_ID", "\"$telemetryDeckAppId\"")
        buildConfigField("String", "TELEMETRYDECK_NAMESPACE", "\"$telemetryDeckNamespace\"")
        buildConfigField("String", "FIREBASE_APPLICATION_ID", "\"${firebaseApp?.applicationId.orEmpty()}\"")
        buildConfigField("String", "FIREBASE_API_KEY", "\"${firebaseApp?.apiKey.orEmpty()}\"")
        buildConfigField("String", "FIREBASE_PROJECT_ID", "\"${firebaseApp?.projectId.orEmpty()}\"")
        buildConfigField("String", "FIREBASE_SENDER_ID", "\"${firebaseApp?.senderId.orEmpty()}\"")

        // The instrumented smoke test (src/androidTest): the app starts on the empty session list.
        testInstrumentationRunner = "androidx.test.runner.AndroidJUnitRunner"

        // 64-bit only: sherpa-onnx (voice) brings ~30 MB of native libraries per ABI, and Parakeet needs ~1 GB
        // of RAM a 32-bit process cannot give it. arm64-v8a for the phones and Apple-silicon emulators, x86_64
        // for x86 emulators.
        ndk { abiFilters += listOf("arm64-v8a", "x86_64") }
    }

    // The upload key is the user's and never lives in the repository: its keystore, alias and passwords come
    // from ~/.gradle/gradle.properties or the environment (docs/release/signing.md). Without them the release
    // is built unsigned and reportReleaseSigning says so; nothing is invented.
    uploadKey?.let { key ->
        signingConfigs.create("upload") {
            storeFile = file(key.storeFile)
            storePassword = key.storePassword
            keyAlias = key.keyAlias
            keyPassword = key.keyPassword
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.findByName("upload")
        }
        // Local only: the release (R8, the same rules) signed with AGP's debug key, to install and test the
        // minified app on an emulator. Never distributed (docs/release/signing.md, «The minified build»): its own
        // application id and a version suffix keep it apart from the debug build and from any release.
        create("minified") {
            initWith(getByName("release"))
            signingConfig = signingConfigs.getByName("debug")
            applicationIdSuffix = ".minified"
            versionNameSuffix = "-minified"
            // No push: the Firebase app is registered for ai.koecode.android only, so this id would get no token.
            listOf("FIREBASE_APPLICATION_ID", "FIREBASE_API_KEY", "FIREBASE_PROJECT_ID", "FIREBASE_SENDER_ID")
                .forEach { buildConfigField("String", it, "\"\"") }
            matchingFallbacks += listOf("release")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        // BuildConfig.DEBUG: the logcat loggers write only in a debug build (LogcatConnectionLogger, LogcatVoiceLogger).
        buildConfig = true
    }

    androidResources {
        // Only the app's languages (values/ is English, values-es/ Spanish): drops the libraries' other translations.
        localeFilters += listOf("en", "es")
        // The models in assets (silero_vad.onnx) are read by sherpa-onnx's native code: stored, not deflated.
        noCompress += "onnx"
    }

    // Visible text comes from the generated values{,-es}/strings.xml (the catalog, ../assets/texts), never from code
    //. Lint sees the XML side; scripts/check.sh looks for Text("…") literals in Kotlin. A resource
    // nothing uses (UnusedResources) is an error too, so a retired text goes with the code that showed it; lint does not
    // look at generated resources for it, so it covers only the hand-written ones (drawables, layouts…). The
    // catalog's keys are checked apart from lint, by the catalog's own rule for every app (`texts check`, which
    // scripts/check.sh's texts step runs): a key with x-platforms naming android that no code here names fails.
    lint {
        error += listOf("HardcodedText", "MissingTranslation", "ExtraTranslation", "UnusedResources")
        abortOnError = true
        checkDependencies = true
    }
}

kotlin {
    jvmToolchain(17)
}

dependencies {
    implementation(project(":core:account"))
    implementation(project(":core:connection"))
    implementation(project(":core:state"))
    implementation(project(":core:testtags"))
    implementation(project(":core:ui"))
    // Voice: the state machines and the pure audio pieces; :app adds the Android services.
    implementation(project(":core:text"))
    implementation(project(":core:voice"))
    // The process terminal's renderer: Termux's view and emulator, copied (third_party/termux-terminal/README.md).
    implementation(project(":termux-terminal-view"))

    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.navigation.compose)
    implementation(libs.androidx.datastore.preferences)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.process)
    implementation(libs.androidx.webkit)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.camera.camera2)
    implementation(libs.androidx.camera.lifecycle)
    implementation(libs.androidx.camera.view)
    implementation(libs.zxing.cpp)
    implementation(libs.markdown.renderer.m3)
    implementation(libs.compose.material.icons.core)
    implementation(libs.compose.material.icons.extended)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.kotlinx.serialization.json)
    // Silero VAD (and Parakeet, the alternative recognizer) through sherpa-onnx, Apache-2.0, as an AAR. Its POM lists no dependencies.
    implementation(libs.sherpa.onnx) { artifact { type = "aar" } }
    // Parakeet's model comes as a .tar.bz2 (ParakeetModelStore); Apache-2.0.
    implementation(libs.commons.compress)
    // TelemetryDeck (MIT), started only when the build has the publisher's app id (KoeCodeApplication).
    implementation(libs.telemetrydeck)
    // FCM's data messages; started by the app only with the build's Firebase app.
    implementation(libs.firebase.messaging)
    // Whether the phone has Google Play services (GoogleApiAvailability), which FCM needs.
    implementation(libs.play.services.base)
    implementation(libs.play.update)
    debugImplementation(libs.compose.ui.tooling)

    testImplementation(libs.junit)
    testImplementation(testFixtures(project(":core:account")))
    testImplementation(testFixtures(project(":core:connection")))
    testImplementation(testFixtures(project(":core:voice")))
    // The long invented plan the fake engine serves, which the plan view's tests read too.
    testImplementation(project(":testing:fake-engine"))
    testImplementation(libs.kotlinx.coroutines.test)

    androidTestImplementation(project(":testing:host-control"))
    androidTestImplementation(platform(libs.compose.bom))
    androidTestImplementation(libs.compose.ui.test.junit4)
    androidTestImplementation(libs.androidx.test.ext.junit)
    androidTestImplementation(libs.androidx.test.runner)
    debugImplementation(libs.compose.ui.test.manifest)
}

// The voice debug commands over adb (src/debug) must never reach a release, since they drive the voice from
// outside the app: neither the merged release manifest may declare their receiver nor the release's own classes
// contain their package. scripts/check.sh runs it (verifyReleaseWithoutVoiceDebug).
abstract class VerifyWithoutVoiceDebug : DefaultTask() {
    @get:InputFile
    @get:PathSensitive(PathSensitivity.NONE)
    abstract val manifest: RegularFileProperty

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val classJars: ListProperty<RegularFile>

    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val classDirs: ListProperty<Directory>

    @TaskAction
    fun verify() {
        val problems = mutableListOf<String>()
        val manifestText = manifest.get().asFile.readText()
        if (RECEIVER in manifestText) problems += "the manifest declares $RECEIVER"
        val dirClasses = classDirs.get().flatMap { dir ->
            dir.asFile.walk().filter { it.isFile }.map { it.relativeTo(dir.asFile).invariantSeparatorsPath }.toList()
        }
        val jarClasses = classJars.get().flatMap { jar ->
            ZipFile(jar.asFile).use { zip -> zip.entries().asSequence().map { it.name }.toList() }
        }
        val classes = dirClasses + jarClasses
        if (classes.none { it.startsWith("ai/koecode/android/") }) problems += "found none of the app's classes (the check reads the wrong place)"
        problems += classes.filter { it.startsWith(DEBUG_PACKAGE) }.map { "the classes contain $it" }
        if (problems.isNotEmpty()) throw GradleException("voice debug commands in release: $problems")
        logger.lifecycle("Release without voice debug commands: ${classes.size} class files and the manifest checked.")
    }

    private companion object {
        const val RECEIVER = "VoiceDebugReceiver"
        const val DEBUG_PACKAGE = "ai/koecode/android/voice/debug/"
    }
}

// The guide (Settings › Help and About › User Guide) is generated from its one source, ../assets/guide/source, by the guide's generator
// (`guide generate -target android`, assets/guide/README.md): the pages Android gets, without the other platforms'
// blocks nor the purchase text, and guide-index.json with the titles, sections and symbols. Nothing of it is
// tracked in android/: each build writes it as generated assets, under guide/ (docs/android.md, «The guide»).
@CacheableTask
abstract class GenerateGuide : GoGenerator() {
    /** The generator and its source: the Go module in ../assets/guide. */
    @get:InputDirectory
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val generator: DirectoryProperty

    /** The assets' root the variant adds; the pages go in its guide/ folder, as GuidePage reads them. */
    @get:OutputDirectory
    abstract val output: DirectoryProperty

    @TaskAction
    fun generate() {
        val out = output.get().asFile
        out.deleteRecursively()
        run("guide", generator.get().asFile, "run", "./cmd/guide", "generate", "-target", "android", "-out", File(out, GUIDE_FOLDER).path)
    }

    companion object {
        /** The assets folder of the guide (GuidePage.FOLDER). */
        const val GUIDE_FOLDER = "guide"
    }
}

// The texts are generated from the common catalog, ../assets/texts, by its generator (assets/texts/README.md); nothing
// of them is tracked in android/: each build writes them as generated resources (docs/android.md, «Texts of the engine»).
// - The interface's (`texts generate -target android`): every key of source/ that reaches Android, in
//   values/strings.xml (English) and values-es/strings.xml (Spanish), with <string> and <plurals>.
// - The engine's (engine_text_<code>, what EngineTextTemplates.kt names; `texts engine -target android`): the English
//   of ../protocol/schema/koewire/texts.yaml in values/engine_texts.xml and the Spanish of source/engine.es.arb in
//   values-es/engine_texts.xml.
// What the voice says and understands, in the voice's languages, is not an Android resource: :core:voice generates
// it (`texts spoken -target android`, spoken.json) into its own Java resources, and the app packages it from there.
// A broken catalog (a key without its Spanish, a wrong argument) fails the build with the generator's lines, each
// naming assets/texts, the file and the key.
@CacheableTask
abstract class GenerateTexts : GoGenerator() {
    /** The generator's module, ../assets/texts, where it runs. Its files that count are [sources]. */
    @get:Internal
    abstract val generator: DirectoryProperty

    /**
     * What the table comes from: the catalog (source/), the generator's Go code, texts.yaml and the guide's index
     * (the platforms the catalog checks against).
     */
    @get:InputFiles
    @get:PathSensitive(PathSensitivity.RELATIVE)
    abstract val sources: ConfigurableFileCollection

    /** The generator's command: `generate` (the interface's texts) or `engine` (the engine's). */
    @get:Input
    abstract val command: Property<String>

    /** The resources' root the variant adds: values/ and values-es/. */
    @get:OutputDirectory
    abstract val output: DirectoryProperty

    @TaskAction
    fun generate() {
        val out = output.get().asFile
        out.deleteRecursively()
        run("assets/texts", generator.get().asFile, "run", "./cmd/texts", command.get(), "-target", "android", "-out", out.path)
    }
}

// The facts about KoeCode's services every app shares (../assets/pro/services.json: the accounts service's and the
// push relay's release URL and audience, the service's published keys) go into the assets as they are, under pro/,
// where ProServicesAsset reads them; android/ keeps no copy. A release signed with the
// upload key fails while the published keys are empty: it would trust no proof and never have Pro. The unsigned
// release of the checks and the debug builds, which also trust the test-only key, build without them.
@CacheableTask
abstract class WriteProServices : DefaultTask() {
    @get:InputFile
    @get:PathSensitive(PathSensitivity.NONE)
    abstract val source: RegularFileProperty

    /** A release signed with the upload key, here or later: it must carry the published keys. */
    @get:Input
    abstract val requireReleaseKeys: Property<Boolean>

    @get:OutputDirectory
    abstract val output: DirectoryProperty

    @TaskAction
    fun write() {
        val text = source.get().asFile.readText()
        if (requireReleaseKeys.get() && Regex(""""keys"\s*:\s*\[\s*]""").containsMatchIn(text)) {
            throw GradleException(
                "pro services: the accounts service's published keys are empty (ReleaseAccountsKeys in " +
                    "assets/signed/services.go, then go test -run TestProCases -update there): a signed release would never have Pro"
            )
        }
        val out = output.get().asFile
        out.deleteRecursively()
        File(out, "pro").mkdirs()
        File(out, "pro/services.json").writeText(text)
    }
}

val guideGenerator: Directory = rootProject.layout.projectDirectory.dir("../assets/guide")
val textsGenerator: Directory = rootProject.layout.projectDirectory.dir("../assets/texts")
val textsSources: FileCollection = files(
    fileTree(textsGenerator) {
        include("go.mod", "**/*.go", "source/**")
        exclude("**/*_test.go")
    },
    rootProject.layout.projectDirectory.file("../protocol/schema/koewire/texts.yaml"),
    rootProject.layout.projectDirectory.file("../assets/guide/source/index.json"),
)

androidComponents {
    // Every variant packages the guide in its assets.
    onVariants { variant ->
        val generate = tasks.register<GenerateGuide>("generate${variant.name.replaceFirstChar(Char::uppercase)}Guide") {
            group = "build"
            description = "Generates the guide's pages for the ${variant.name} build from ../assets/guide."
            generator.set(guideGenerator)
        }
        variant.sources.assets?.addGeneratedSourceDirectory(generate, GenerateGuide::output)
        // And the texts in its resources: the interface's and the engine's.
        for ((what, command) in listOf("Texts" to "generate", "EngineTexts" to "engine")) {
            val texts = tasks.register<GenerateTexts>("generate${variant.name.replaceFirstChar(Char::uppercase)}$what") {
                group = "build"
                description = "Generates the ${if (command == "engine") "engine's" else "interface's"} texts for the ${variant.name} build from ../assets/texts."
                generator.set(textsGenerator)
                sources.from(textsSources)
                this.command.set(command)
            }
            variant.sources.res?.addGeneratedSourceDirectory(texts, GenerateTexts::output)
        }
        val services = tasks.register<WriteProServices>("write${variant.name.replaceFirstChar(Char::uppercase)}ProServices") {
            group = "build"
            description = "Writes ../assets/pro/services.json into the ${variant.name} build's assets."
            source.set(rootProject.layout.projectDirectory.file("../assets/pro/services.json"))
            requireReleaseKeys.set(variant.buildType == "release" && (uploadKey != null || signedApart))
        }
        variant.sources.assets?.addGeneratedSourceDirectory(services, WriteProServices::output)
    }
    onVariants(selector().withBuildType("release")) { variant ->
        val name = "verify${variant.name.replaceFirstChar(Char::uppercase)}WithoutVoiceDebug"
        val task = tasks.register<VerifyWithoutVoiceDebug>(name) {
            group = "verification"
            description = "Checks that the ${variant.name} build has no voice debug commands (manifest and classes)."
            manifest.set(variant.artifacts.get(SingleArtifact.MERGED_MANIFEST))
        }
        variant.artifacts.forScope(ScopedArtifacts.Scope.PROJECT)
            .use(task)
            .toGet(ScopedArtifact.CLASSES, VerifyWithoutVoiceDebug::classJars, VerifyWithoutVoiceDebug::classDirs)
    }
}

// The release's dependencies, one per line, for the licenses' coverage test (LicenseCatalogTest):
// every library the release ships must be named in assets/licenses/catalog.json, or the JVM tests fail. A
// library is `group:name`; a project of this build or of an included one is its path (`:core:ui`,
// `:koewire`). BOMs (platforms) ship no code and are left out.
abstract class WriteReleaseComponents : DefaultTask() {
    @get:Input
    abstract val components: ListProperty<String>

    @get:OutputFile
    abstract val output: RegularFileProperty

    @TaskAction
    fun write() {
        output.get().asFile.writeText(components.get().joinToString(separator = "\n", postfix = "\n"))
    }
}

fun releaseComponentNames(root: ResolvedComponentResult): List<String> {
    val seen = mutableSetOf<ComponentIdentifier>(root.id)
    val queue = ArrayDeque(listOf(root))
    val names = sortedSetOf<String>()
    while (queue.isNotEmpty()) {
        for (dependency in queue.removeFirst().dependencies) {
            val component = (dependency as? ResolvedDependencyResult)?.selected ?: continue
            if (!seen.add(component.id)) continue
            queue += component
            // Resolved attributes come back as strings, so the category is compared by name.
            val platform = component.variants.isNotEmpty() && component.variants.all { variant ->
                variant.attributes.keySet().any { key ->
                    key.name == Category.CATEGORY_ATTRIBUTE.name &&
                        variant.attributes.getAttribute(key).toString() in setOf(Category.REGULAR_PLATFORM, Category.ENFORCED_PLATFORM)
                }
            }
            if (platform) continue
            names += when (val id = component.id) {
                is ModuleComponentIdentifier -> "${id.group}:${id.module}"
                is ProjectComponentIdentifier -> id.buildTreePath
                else -> id.displayName
            }
        }
    }
    return names.toList()
}

val releaseRuntimeClasspath = provider { configurations.getByName("releaseRuntimeClasspath") }
val writeReleaseComponents = tasks.register<WriteReleaseComponents>("writeReleaseComponents") {
    group = "verification"
    description = "Lists the release's dependencies for the licenses' coverage test."
    components.set(releaseRuntimeClasspath.flatMap { it.incoming.resolutionResult.rootComponent }.map(::releaseComponentNames))
    output.set(layout.buildDirectory.file("licenses/release-components.txt"))
}
tasks.withType<Test>().configureEach {
    val components = writeReleaseComponents.flatMap { it.output }
    inputs.file(components).withPropertyName("releaseComponents").withPathSensitivity(PathSensitivity.NONE)
    // The test reads the catalog and the license texts from the sources, not from the classpath.
    inputs.dir("src/main/assets/licenses").withPropertyName("licenses").withPathSensitivity(PathSensitivity.RELATIVE)
    // NewSessionAgentsTest and SessionAgentTest read the ids of the common agent icons from their source.
    inputs.dir(rootProject.file("../assets/agents/icons"))
        .withPropertyName("agentIcons").withPathSensitivity(PathSensitivity.RELATIVE)
    // PreviewUrlCasesTest reads the common table of loopback URL cases where it is.
    val loopbackUrlCases = rootProject.file("../assets/loopback/url-cases.json")
    inputs.file(loopbackUrlCases).withPropertyName("loopbackUrlCases").withPathSensitivity(PathSensitivity.NONE)
    // NavigationCasesTest reads the common table of navigation cases where it is.
    val navigationCases = rootProject.file("../assets/navigation/cases.json")
    inputs.file(navigationCases).withPropertyName("navigationCases").withPathSensitivity(PathSensitivity.NONE)
    // PlanTableCasesTest reads the common table of a plan's steps where it is.
    val notices = rootProject.file("../assets/connection-notice/cases.json")
    inputs.file(notices).withPropertyName("connectionNotices").withPathSensitivity(PathSensitivity.NONE)
    val planTableCases = rootProject.file("../assets/plan-table/cases.json")
    inputs.file(planTableCases).withPropertyName("planTableCases").withPathSensitivity(PathSensitivity.NONE)
    // GuideAssetsTest reads the guide this variant packages, as the generator wrote it (testDebugUnitTest reads
    // generateDebugGuide's output).
    val variant = name.removePrefix("test").removeSuffix("UnitTest")
    val guide = tasks.named<GenerateGuide>("generate${variant}Guide").flatMap { it.output }
    inputs.dir(guide).withPropertyName("guide").withPathSensitivity(PathSensitivity.RELATIVE)
    // Every test that resolves a text (AppStrings, AppTexts: NoPurchaseTextsTest, EngineTextsCatalogTest…) reads the
    // texts this variant packages, as the generator wrote them (generateDebugTexts's and generateDebugEngineTexts's
    // output), never a copy.
    val appTexts = tasks.named<GenerateTexts>("generate${variant}Texts").flatMap { it.output }
    inputs.dir(appTexts).withPropertyName("appTexts").withPathSensitivity(PathSensitivity.RELATIVE)
    val engineTexts = tasks.named<GenerateTexts>("generate${variant}EngineTexts").flatMap { it.output }
    inputs.dir(engineTexts).withPropertyName("engineTexts").withPathSensitivity(PathSensitivity.RELATIVE)
    inputs.files(listOf("engine/tools/appsim", "engine/internal/pushrelay/pushrelaytest", "assets/signed").map { rootProject.file("../$it") })
        .withPropertyName("appsim").withPathSensitivity(PathSensitivity.RELATIVE)
    jvmArgumentProviders += CommandLineArgumentProvider {
        listOf(
            "-Dkoecode.releaseComponents=${components.get().asFile.absolutePath}",
            "-Dkoecode.guide=${guide.get().dir(GenerateGuide.GUIDE_FOLDER).asFile.absolutePath}",
            "-Dkoecode.appTexts=${appTexts.get().asFile.absolutePath}",
            "-Dkoecode.engineTexts=${engineTexts.get().asFile.absolutePath}",
            "-Dkoecode.loopbackUrlCases=${loopbackUrlCases.absolutePath}",
            "-Dkoecode.navigationCases=${navigationCases.absolutePath}",
            "-Dkoecode.connectionNotices=${notices.absolutePath}",
            "-Dkoecode.planTableCases=${planTableCases.absolutePath}",
            // AccountPrivacyTest signs in against appsim, built from its sources (core:account's fixtures).
            "-Dkoecode.daemonDir=${rootProject.file("../engine").absolutePath}",
            "-Dkoecode.serviceBuildDir=${layout.buildDirectory.dir("account-services").get().asFile.absolutePath}",
        )
    }
}

// Says, after every release build, whether it was signed with the upload key, and if not, that Play will not take
// it and how to sign it (docs/release/signing.md). Never fails: an unsigned release is what builds without the key.
abstract class ReportReleaseSigning : DefaultTask() {
    @get:Input
    abstract val missing: ListProperty<String>

    @get:Input
    abstract val releaseOutputs: ListProperty<String>

    @TaskAction
    fun report() {
        val where = releaseOutputs.get().joinToString("\n") { "  $it" }
        if (missing.get().isEmpty()) {
            logger.lifecycle("Release signed with the upload key:\n$where")
            return
        }
        logger.warn(
            """
            |
            |WARNING: the release is UNSIGNED. Play will not accept it as it is:
            |$where
            |Missing (Gradle property in ~/.gradle/gradle.properties / environment variable):
            |${missing.get().joinToString("\n") { "  $it" }}
            |How to create the upload key and sign: docs/release/signing.md.
            |""".trimMargin()
        )
    }
}

val buildDirectory = layout.buildDirectory
val reportReleaseSigning = tasks.register<ReportReleaseSigning>("reportReleaseSigning") {
    group = "build"
    description = "Says whether the release bundle and APK are signed with the upload key."
    enabled = !signedApart
    missing.set(uploadKeyMissing)
    releaseOutputs.set(
        listOf("bundle/release/app-release.aab", "apk/release/").map { buildDirectory.get().dir("outputs").file(it).asFile.path }
    )
}
tasks.matching { it.name == "bundleRelease" || it.name == "assembleRelease" }.configureEach {
    finalizedBy(reportReleaseSigning)
}

val chatThreadPaths = rootProject.file("../assets/chat-thread/paths.json")
tasks.withType<Test>().configureEach {
    inputs.file(chatThreadPaths.resolveSibling("notices.json")).withPathSensitivity(PathSensitivity.NONE)
    inputs.file(chatThreadPaths.resolveSibling("scroll.json")).withPathSensitivity(PathSensitivity.NONE)
    inputs.file(chatThreadPaths).withPropertyName("chatThreadPaths").withPathSensitivity(PathSensitivity.NONE)
    systemProperty("koecode.chatThreadPaths", chatThreadPaths.absolutePath)
}
