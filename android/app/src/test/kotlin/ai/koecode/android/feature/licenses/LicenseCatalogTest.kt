// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.licenses

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.File

/**
 * The licenses of Settings › Licencias against the release: every library and
 * project the release ships is named in `assets/licenses/catalog.json`, so a new dependency cannot reach Play
 * without its license. The release's list comes from the Gradle task `:app:writeReleaseComponents`, which the
 * unit tests depend on (app/build.gradle.kts).
 */
class LicenseCatalogTest {

    private val assets = File("src/main/assets")
    private val catalog = LicenseCatalog.parse(File(assets, LicenseCatalog.CATALOG).readText())

    private val releaseComponents: List<String> by lazy {
        val path = System.getProperty(RELEASE_COMPONENTS)
            ?: error("-D$RELEASE_COMPONENTS is not set: run the tests through Gradle (app/build.gradle.kts sets it)")
        File(path).readLines().map { it.trim() }.filter { it.isNotEmpty() }
    }

    @Test
    fun everyComponentOfTheReleaseIsInTheCatalog() {
        assertTrue("the release lists no components: the list is read from the wrong place", releaseComponents.size > 20)
        val listed = catalog.components.flatMap { it.artifacts }.toSet()
        val missing = releaseComponents.filter { it !in listed }
        if (missing.isNotEmpty()) {
            fail(
                "The release ships components without a license in app/src/main/assets/licenses/catalog.json. Add each " +
                    "to its component's artifacts (or a new component, with its license and notice):\n" +
                    missing.joinToString("\n") { "  $it" },
            )
        }
    }

    @Test
    fun everyArtifactOfTheCatalogIsInTheRelease() {
        val stale = catalog.components.flatMap { it.artifacts }.filter { it !in releaseComponents }
        assertEquals("artifacts in catalog.json that the release no longer ships: remove them", emptyList<String>(), stale)
    }

    @Test
    fun idsAndArtifactsAreUnique() {
        val ids = catalog.components.map { it.id }
        assertEquals("duplicate ids", ids.distinct(), ids)
        val artifacts = catalog.components.flatMap { it.artifacts }
        assertEquals("an artifact in two components", artifacts.distinct(), artifacts)
    }

    @Test
    fun everyComponentHasItsLicenseText() {
        for (component in catalog.components) {
            val text = File(assets, component.licenseTextAsset)
            assertTrue("${component.id}: no ${text.path}", text.isFile && text.length() > 500)
            assertTrue("${component.id}: no notice", component.notice.isNotBlank())
            assertTrue("${component.id}: url ${component.url}", component.url.startsWith("https://"))
        }
    }

    @Test
    fun theRequiredNoticesAreThere() {
        assertEquals("GPL-3.0-or-later", catalog.koecode.license)
        // The app shows the folder's own LICENSE: the GPL with its additional permission.
        val ownLicense = File(assets, catalog.koecode.licenseTextAsset).readText()
        assertEquals(File("../LICENSE").readText(), ownLicense)
        assertTrue("GNU GENERAL PUBLIC LICENSE" in ownLicense && "ADDITIONAL PERMISSION" in ownLicense)
        val expected = mapOf(
            "koewire" to "MIT",
            "termux" to "Apache-2.0",
            "swifty-diff" to "MIT",
            "sherpa-onnx" to "Apache-2.0",
            "onnxruntime" to "MIT",
            "silero-vad" to "MIT",
            "parakeet" to "CC-BY-4.0",
            "okhttp" to "Apache-2.0",
            "androidx" to "Apache-2.0",
            "kotlin" to "Apache-2.0",
            "camerax" to "Apache-2.0",
            "zxing-cpp" to "Apache-2.0",
            "tailcat" to "BSD-3-Clause",
            "telemetrydeck" to "MIT",
            "ktor" to "Apache-2.0",
            "slf4j" to "MIT",
            "firebase" to "Apache-2.0",
            "play-services" to "Android-SDK-License",
        )
        for ((id, license) in expected) {
            val component = catalog.component(id)
            assertNotNull("no $id", component)
            assertEquals(id, license, component!!.license)
        }
        // The protocol client is MIT, not GPL: it has its own entry, and the app's entry does not claim it.
        assertEquals(listOf(":koewire"), catalog.component("koewire")!!.artifacts)
        assertTrue(":koewire" !in catalog.koecode.artifacts)
        // The vendored Tailcat client: its own BSD text, with both copyright holders.
        assertEquals(listOf(":tailcat-kotlin"), catalog.component("tailcat")!!.artifacts)
        val tailcatLicense = File(assets, catalog.component("tailcat")!!.licenseTextAsset).readText()
        assertTrue("Tailscale" in tailcatLicense && "slopus" in tailcatLicense)
        // CC-BY-4.0 asks for the creator, the license and what was changed.
        val parakeet = catalog.component("parakeet")!!.notice
        for (part in listOf("NVIDIA", "CC BY 4.0", "creativecommons.org/licenses/by/4.0", "int8")) {
            assertTrue("Parakeet's attribution lacks «$part»: $parakeet", part in parakeet)
        }
        assertTrue(File(assets, "licenses/CC-BY-4.0.txt").readText().startsWith("Attribution 4.0 International"))
        // Google Play services are not free software: their own terms, and the notice says so.
        val sdkLicense = File(assets, catalog.component("play-services")!!.licenseTextAsset).readText()
        assertTrue("This is the Android Software Development Kit License Agreement" in sdkLicense)
        assertTrue("not a free software license" in catalog.component("play-services")!!.notice)
    }

    @Test
    fun paragraphsReflowTheLinesKeepBulletsAndDropSeparators() {
        val text = "First line\nof one paragraph.\n\n=======\n\n  Second\n   paragraph.\n\n* one\ncontinued\n* two\n\n\n"
        assertEquals(
            listOf("First line of one paragraph.", "Second paragraph.", "* one continued\n* two"),
            LicenseCatalog.paragraphs(text),
        )
    }

    private companion object {
        const val RELEASE_COMPONENTS = "koecode.releaseComponents"
    }
}
