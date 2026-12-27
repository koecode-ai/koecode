// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.connection

import ai.koecode.connection.engine.JsonFilePairedEngineStore
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Test
import org.w3c.dom.Element

/** The paired engines never go into Auto Backup or a device transfer; the key is in the Keystore. */
class BackupRulesTest {
    private val pairingFiles = setOf(
        JsonFilePairedEngineStore.FILE_NAME,
        "${JsonFilePairedEngineStore.FILE_NAME}.tmp",
        "${JsonFilePairedEngineStore.FILE_NAME}.corrupt",
    )

    private fun excludedFiles(xml: String, section: String?): Set<String> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/xml/$xml"))
        val root = if (section == null) document.documentElement else document.getElementsByTagName(section).item(0) as Element
        val excludes = root.getElementsByTagName("exclude")
        return (0 until excludes.length).map { excludes.item(it) as Element }
            .filter { it.getAttribute("domain") == "file" }
            .map { it.getAttribute("path") }
            .toSet()
    }

    @Test
    fun dataExtractionRulesExcludeThePairingFiles() {
        assertEquals(pairingFiles, excludedFiles("data_extraction_rules.xml", "cloud-backup"))
        assertEquals(pairingFiles, excludedFiles("data_extraction_rules.xml", "device-transfer"))
    }

    @Test
    fun fullBackupContentExcludesThePairingFiles() {
        assertEquals(pairingFiles, excludedFiles("full_backup_content.xml", null))
    }

    /**
     * The account's sealed record is in `noBackupFilesDir` (AccountGraph) and its keys in the Keystore, which Android
     * never backs up; the rules include nothing, so no rule can bring that folder into a backup or a transfer.
     */
    @Test
    fun theRulesIncludeNothingThatCouldCarryTheAccount() {
        for (xml in listOf("data_extraction_rules.xml", "full_backup_content.xml")) {
            val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/xml/$xml"))
            assertEquals("$xml includes", 0, document.getElementsByTagName("include").length)
        }
    }

    @Test
    fun theManifestPointsAtBothRules() {
        val manifest = File("src/main/AndroidManifest.xml").readText()
        check("android:dataExtractionRules=\"@xml/data_extraction_rules\"" in manifest)
        check("android:fullBackupContent=\"@xml/full_backup_content\"" in manifest)
    }
}
