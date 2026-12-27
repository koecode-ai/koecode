// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.connection.DiscoveredHost
import ai.koecode.android.feature.connection.*
import ai.koecode.android.feature.onboarding.*
import ai.koecode.android.feature.pairing.*
import ai.koecode.android.feature.voice.*
import ai.koecode.ui.theme.KoeCodeTheme
import android.app.LocaleManager
import android.os.LocaleList
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.SystemBarStyle
import androidx.compose.runtime.*
import androidx.compose.ui.test.junit4.v2.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test

/** Optional visual review of the production screens with deterministic input states. */
class WelcomeCaptureTest {
    @get:Rule val compose = createEmptyComposeRule()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private var page by mutableStateOf("welcome")
    private val settings = InstrumentationRegistry.getArguments().getString("addEngine") == "true"
    private val name = "Estudio"
    private val fingerprint = "ABAB ABAB ABAB ABAB"
    private val pin = PairingStep.EnterPin("studio.local", 8765, name)
    private val link = PairingStep.ConfirmLink(name, "studio.local", fingerprint, true)
    private val failures = mapOf(
        "invalid" to ErrorText(R.string.pairing_error_invalid_link, ErrorAction.StartOver),
        "expired" to ErrorText(R.string.pairing_error_invalid_token, ErrorAction.ScanAgain),
        "failed" to ErrorText(R.string.error_unreachable, ErrorAction.Retry),
    )
    private val voice = mapOf(
        "loading" to VoiceTestPhase.Loading, "mic" to VoiceTestPhase.MicDenied, "ready" to VoiceTestPhase.Ready,
        "listening" to VoiceTestPhase.Listening("Hola"), "completed" to VoiceTestPhase.Completed("Hola"),
    )

    @Test fun capture() {
        val folder = InstrumentationRegistry.getArguments().getString("koecodeScreenshots").orEmpty()
        assumeTrue(folder.isNotEmpty())
        val locales = context.getSystemService(LocaleManager::class.java)
        val before = locales.applicationLocales
        val night = shell("cmd uimode night").substringAfter(":").trim()
        val pages = if (settings) listOf("choose", "empty", "manual", "pin", "wrong", "link", "again", "camera", "paired") + failures.keys
        else listOf("welcome", "choose", "empty", "manual", "pin", "wrong", "link", "again", "camera", "paired",
            "alerts", "done", "pending", "local") + failures.keys + voice.keys
        try {
            locales.applicationLocales = LocaleList.forLanguageTags("es")
            shell("mkdir -p $folder")
            for (theme in listOf("light", "dark")) {
                shell("cmd uimode night ${if (theme == "dark") "yes" else "no"}")
                Thread.sleep(800)
                ActivityScenario.launch(ComponentActivity::class.java).use { scenario ->
                    scenario.onActivity { activity ->
                        val dark = theme == "dark"
                        val bars = if (dark) SystemBarStyle.dark(android.graphics.Color.TRANSPARENT)
                            else SystemBarStyle.light(android.graphics.Color.TRANSPARENT, android.graphics.Color.TRANSPARENT)
                        activity.enableEdgeToEdge(bars, bars)
                        activity.setContent {
                            KoeCodeTheme(darkTheme = dark) {
                                key(page) {
                                    if (settings) ai.koecode.android.navigation.FormWidth { Scene() } else Scene()
                                }
                            }
                        }
                    }
                    for (id in pages) {
                        instrumentation.runOnMainSync { page = id }
                        compose.waitForIdle()
                        Thread.sleep(550)
                        shell("screencap -p $folder/$id-$theme.png")
                    }
                }
            }
        } finally {
            locales.applicationLocales = before
            shell("cmd uimode night $night")
        }
    }

    @Composable private fun Scene() {
        when (page) {
            "welcome" -> WelcomeScreen {}
            "alerts" -> AlertsScreen(true, {}, {})
            "done", "pending", "local" -> OnboardingDoneScreen(WelcomeSummary(name, page != "local", page != "pending", page == "done"), {}, {})
            in voice -> {
                val services = context.appGraph.voice
                val model = androidx.lifecycle.viewmodel.compose.viewModel { VoiceTestViewModel(services.trial(), services.recognizerSetup) }
                VoiceTestContent(model, voice.getValue(page), {}, {})
            }
            else -> {
                val step = when (page) {
                    "again", "camera" -> PairingStep.Scanning
                    "pin", "wrong" -> pin.copy(wrongPin = page == "wrong")
                    "link" -> link
                    "paired" -> PairingStep.Paired(name)
                    in failures -> PairingStep.Failed(failures.getValue(page))
                    else -> PairingStep.Choose
                }
                PairingPage(step, page == "manual", {}, settings = settings) {
                    when (step) {
                        is PairingStep.EnterPin -> EnterPin(step) {}
                        is PairingStep.ConfirmLink -> ConfirmLink(step, {}, {})
                        is PairingStep.Failed -> Failed(step, {}, {})
                        is PairingStep.Paired -> Paired(step) {}
                        PairingStep.Scanning -> CameraDenied(page == "again", {}, {})
                        else -> if (page == "manual") ManualHost { _, _ -> } else {
                            val hosts = listOf(name, "Portátil").map { DiscoveredHost(it, "studio.local", 8765) }
                            ChooseWay(if (page == "empty") emptyList() else hosts, {}, {}, {}) { _, _ -> }
                        }
                    }
                }
            }
        }
    }
}
