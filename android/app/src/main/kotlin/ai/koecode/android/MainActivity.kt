// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.common.LocalWebLinks
import ai.koecode.android.navigation.AppLink
import ai.koecode.android.navigation.KoeCodeNavHost
import ai.koecode.ui.theme.KoeCodeTheme
import android.content.Intent
import androidx.activity.viewModels
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.launch
import android.graphics.Color
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.receiveAsFlow

/** The only activity: the theme, the navigation, and the koecode:// links that open it (see [AppLink]). */
class MainActivity : ComponentActivity() {

    private val deadline by viewModels<ScreenDeadline>()
    private val screen by lazy {
        ScreenAwake(deadline, lifecycleScope) { window.decorView.keepScreenOn = it }
    }

    override fun onUserInteraction() {
        super.onUserInteraction()
        screen.input()
    }

    override fun onPause() {
        screen.foreground(false)
        super.onPause()
    }

    // Links waiting for the navigation to take them, from the launch intent or from onNewIntent.
    private val links = Channel<AppLink>(Channel.UNLIMITED)
    private val linkFlow = links.receiveAsFlow()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // After a configuration change the back stack already holds where the link led.
        if (savedInstanceState == null) offerLink(intent)

        val graph = appGraph
        lifecycleScope.launch { graph.settings.screenDuration.collect(screen::select) }
        setContent {
            // The configuration's night mode, which AppGraph sets from the app's theme (Appearance.nightMode): the
            // one decision, for Compose and the -night resources alike. A change recreates the activity, once.
            val dark = isSystemInDarkTheme()
            LaunchedEffect(dark) {
                val style = if (dark) {
                    SystemBarStyle.dark(Color.TRANSPARENT)
                } else {
                    SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
                }
                enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
            }
            KoeCodeTheme(darkTheme = dark) {
                // The test tags double as resource ids, for what drives the app from outside its process
                // (testing/minified-smoke's UiAutomator); in-process Compose tests read them either way.
                Box(modifier = Modifier.fillMaxSize().semantics { testTagsAsResourceId = true }) {
                    // Where an engine's links open, for every screen that has them (processes, terminals, chat).
                    CompositionLocalProvider(LocalWebLinks provides graph.webLinks) {
                        ScreenKeyboard(screen) {
                            KoeCodeNavHost(graph = graph, links = linkFlow)
                        }
                    }
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        screen.foreground(true)
        appGraph.storeUpdate.check()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        offerLink(intent)
    }

    private fun offerLink(intent: Intent?) {
        val uri = intent?.takeIf { it.action == Intent.ACTION_VIEW }?.dataString ?: return
        AppLink.parse(uri)?.let { links.trySend(it) }
    }
}
