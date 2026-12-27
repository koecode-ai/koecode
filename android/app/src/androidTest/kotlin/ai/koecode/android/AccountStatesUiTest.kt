// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.account.AccountDevice
import ai.koecode.account.AccountFailure
import ai.koecode.account.AccountView
import ai.koecode.account.ProState
import ai.koecode.account.SignInStep
import ai.koecode.android.feature.account.AccountPage
import ai.koecode.android.feature.account.AccountViewModel
import ai.koecode.android.feature.connection.EngineDirectory
import ai.koecode.android.feature.connection.EnginesViewModel
import ai.koecode.android.feature.settings.SettingsScreen
import ai.koecode.android.feature.settings.SettingsSideBar
import ai.koecode.android.navigation.SettingsSection
import ai.koecode.android.navigation.FormWidth
import ai.koecode.testtags.AccountTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import android.content.res.Configuration
import android.os.ParcelFileDescriptor
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.unit.dp
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Rule
import org.junit.Test

/** Only display data is simulated. Never submit the code or confirm a sign-out from these scenes. */
class AccountStatesUiTest {
    @get:Rule(order = 0) val locale: org.junit.rules.TestRule = ConnectionCaptureLocale()
    @get:Rule(order = 1) val compose = createComposeRule()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val resources = context.createConfigurationContext(Configuration(context.resources.configuration).apply {
        setLocale(Locale.forLanguageTag("es"))
    }).resources
    private val now = System.currentTimeMillis() / 1000
    private val email = "ana@example.com"
    private val devices = listOf(
        AccountDevice("1", "android", "Pixel", now, true),
        AccountDevice("2", "linux", "Estudio", now - 7200, false),
        AccountDevice("3", "ipados", null, now - 259200, false),
    )
    private val active = AccountView(state = ProState.Pro, email = email, hasPush = true, subscription = "active", devices = devices)
    private var dark by mutableStateOf(false)
    private var index by mutableStateOf(0)
    private var menu by mutableStateOf(false)
    private val model = MutableStateFlow(AccountView())
    private val wide = resources.configuration.screenWidthDp >= 700

    private fun show() {
        val graph = context.appGraph
        val actions = AccountViewModel(graph.account.account)
        val hosts = EnginesViewModel(EngineDirectory.of(graph.registry, graph.connections, graph.client.state))
        compose.setContent {
            ConnectionCaptureBars(dark)
            CompositionLocalProvider(LocalResources provides resources) {
                KoeCodeTheme(darkTheme = dark) {
                    val view by model.collectAsState()
                    Row {
                        if (wide) Box(Modifier.width(320.dp)) {
                            SettingsSideBar(SettingsSection.Account, model) {}
                        }
                        key(index) {
                            if (menu && !wide) SettingsScreen(hosts, model, {}, {})
                            else FormWidth { AccountPage(view, actions, listOf("Estudio", "Portátil"), {}) {} }
                        }
                    }
                }
            }
        }
    }

    private fun capture(name: String) {
        if (!connectionShots) return
        for (theme in listOf("claro", "oscuro")) {
            dark = theme == "oscuro"
            compose.waitForIdle()
            Thread.sleep(400)
            val file = "/sdcard/Download/cuenta-$name-$theme.png"
            instrumentation.uiAutomation.executeShellCommand("screencap -p $file").use {
                ParcelFileDescriptor.AutoCloseInputStream(it).readBytes()
            }
        }
    }

    private fun scene(view: AccountView) {
        compose.runOnIdle {
            index++
            model.value = view
        }
        compose.waitForIdle()
    }

    @Test fun statesAndConfirmations() {
        show()
        capture("gratis")
        scene(AccountView(step = SignInStep.Code(email)))
        capture("codigo")
        val full = devices.map { it.copy(isThis = false) } + listOf(
            AccountDevice("4", "windows", "Portátil", now - 864000, false),
            AccountDevice("5", "macos", "Mini", now - 8640000, false),
        )
        scene(AccountView(step = SignInStep.Code(email), failure = AccountFailure.InstallationLimit, replacementOptions = full.sortedBy { it.lastActive }))
        compose.onNodeWithText(resources.getString(R.string.pro_desktop_replace)).assertExists()
        capture("sexto")
        scene(active.copy(subscription = null))
        compose.onAllNodesWithText(resources.getString(R.string.pro_desktop_leave)).assertCountEquals(1)
        capture("anterior")
        scene(active)
        compose.onNodeWithTag(AccountTestTags.STATE, useUnmergedTree = true).assertIsDisplayed()
        compose.onAllNodesWithText(resources.getString(R.string.pro_desktop_leave)).assertCountEquals(3)
        capture("activo")
        if (!wide) {
            menu = true
            capture("menu")
            menu = false
        }
        for (target in listOf("aqui", "otro", "todos")) {
            scene(active)
            when (target) {
                "aqui" -> compose.onNodeWithTag(AccountTestTags.SIGN_OUT)
                "otro" -> compose.onAllNodesWithText(resources.getString(R.string.pro_desktop_leave))[1]
                else -> compose.onNodeWithText(resources.getString(R.string.pro_desktop_all))
            }.performScrollTo().performClick()
            compose.onNodeWithText(resources.getString(R.string.account_sign_out)).assertExists()
            capture(target)
            compose.onNodeWithText(resources.getString(R.string.cancel)).performClick()
        }
        scene(active.copy(subscription = "trialing", trialEndsAt = now + 11 * 86400))
        capture("prueba")
        scene(active.copy(subscription = "canceling", endsAt = now + 15 * 86400))
        capture("cancelado")
        val free = active.copy(state = ProState.NoPro, hasPush = false, subscription = "never")
        scene(free)
        compose.onNodeWithTag(AccountTestTags.STATE).assertIsDisplayed()
        capture("nunca")
        scene(free.copy(subscription = "ended", endedAt = now - 86400))
        capture("terminado")
        scene(active.copy(state = ProState.Unreachable, hasPush = false))
        compose.onNodeWithTag(AccountTestTags.SIGN_OUT).assertDoesNotExist()
        capture("sin-red")
        scene(active.copy(state = ProState.ClockWrong, hasPush = false))
        compose.onNodeWithTag(AccountTestTags.SIGN_OUT).assertDoesNotExist()
        capture("fecha")
    }
}
