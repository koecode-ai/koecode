// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import android.speech.RecognitionService
import android.speech.tts.TextToSpeech
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import javax.xml.xpath.XPathFactory
import org.junit.Assert.assertEquals
import org.junit.Test

class VoiceServiceVisibilityTest {
    @Test
    fun theAppDeclaresBothSpeechServicesForPackageVisibility() {
        val manifest = DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }
            .newDocumentBuilder().parse(File("src/main/AndroidManifest.xml"))
        val xpath = XPathFactory.newInstance().newXPath()
        for (action in listOf(RecognitionService.SERVICE_INTERFACE, TextToSpeech.Engine.INTENT_ACTION_TTS_SERVICE)) {
            val name = "@*[local-name()='name' and namespace-uri()='http://schemas.android.com/apk/res/android']"
            val query = "/manifest/queries/intent[not(data) and not(category)]/action[$name='$action']"
            assertEquals(action, "true", xpath.evaluate("boolean($query)", manifest))
        }
    }
}
