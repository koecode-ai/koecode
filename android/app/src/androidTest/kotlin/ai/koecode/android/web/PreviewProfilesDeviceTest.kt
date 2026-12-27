// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.web

import android.webkit.WebView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.webkit.ProfileStore
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import java.util.UUID
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Each engine's previews keep their own cookies ([PreviewProfiles]): every engine's pages are `localhost`, so a
 * cookie of `localhost:5173` set in one engine's profile must not show in another's, must stay in its own when the
 * preview closes and opens again, and goes when that engine is forgotten (at once, or at the app's next start when
 * this process loaded it). Two engine ids of its own and its own [PreviewProfiles]; its sweeps also delete the
 * profiles of the app's engines that are not loaded, which their next preview creates again. Skipped on a WebView
 * without profiles (`MULTI_PROFILE`), where the default profile is shared, a documented limitation.
 */
@RunWith(AndroidJUnit4::class)
class PreviewProfilesDeviceTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    private val log = java.util.concurrent.CopyOnWriteArrayList<String>()
    private val profiles = PreviewProfiles { event, fields -> log += "$event ${fields["engine_id"] ?: ""}".trim() }
    private val engineA = "test-a-${UUID.randomUUID()}"
    private val engineB = "test-b-${UUID.randomUUID()}"
    private val views = mutableListOf<WebView>()

    @Before
    fun profilesAvailable() {
        assumeTrue("This WebView has no profiles", WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE))
    }

    @After
    fun forgetBoth() {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)) return
        main {
            views.forEach(WebView::destroy)
            profiles.keepEngines(setOf(engineA, engineB))
            profiles.keepEngines(emptySet())
        }
    }

    @Test
    fun oneEnginesLocalhostCookieIsNotAnothersAndStaysUntilItsEngineIsForgotten() {
        // A cookie of the page on engine A's localhost:5173, in the preview of engine A.
        main {
            val a = view(engineA)
            cookies(a).setCookie(PAGE, "session=a; Max-Age=3600")
            cookies(a).flush()
            assertTrue(cookies(a).getCookie(PAGE).orEmpty().contains("session=a"))
        }
        // Engine B's preview of its own localhost:5173 does not have it.
        main {
            val b = view(engineB)
            assertNull(cookies(b).getCookie(PAGE))
            cookies(b).setCookie(PAGE, "session=b; Max-Age=3600")
        }
        // Engine A's preview closed and opened again: its cookie is still there, and only its.
        main {
            views.removeAt(0).destroy()
            val again = view(engineA)
            assertEquals("session=a", cookies(again).getCookie(PAGE))
        }
        // Engine A forgotten, its preview closed: its profile goes, engine B's stays. WebView deletes only a profile
        // this process has not loaded (it keeps every profile it loaded until it ends), so the one used in this run
        // is deleted at the app's next start, when its first preview sweeps the profiles of engines not paired.
        main {
            views.filter { WebViewCompat.getProfile(it).name == PreviewProfiles.nameOf(engineA) }.forEach {
                views.remove(it)
                it.destroy()
            }
            profiles.keepEngines(setOf(engineA, engineB))
            profiles.keepEngines(setOf(engineB))
            val store = ProfileStore.getInstance()
            assertNotNull(store.getProfile(PreviewProfiles.nameOf(engineB)))
            val forgotten = store.getProfile(PreviewProfiles.nameOf(engineA))
            if (forgotten == null) {
                assertTrue("$log", "web_profile_deleted $engineA" in log)
            } else {
                // Tried, and kept for the next start's sweep.
                assertTrue("$log", "web_profile_in_use $engineA" in log)
            }
            assertTrue("$log", log.none { it.endsWith(engineB) })
        }
    }

    /** A preview's WebView with [engineId]'s profile, as the preview makes it. */
    private fun view(engineId: String): WebView = WebView(context).also {
        profiles.apply(it, engineId)
        views += it
    }

    private fun cookies(view: WebView) = WebViewCompat.getProfile(view).cookieManager

    private fun main(block: () -> Unit) {
        var failure: Throwable? = null
        instrumentation.runOnMainSync { failure = runCatching(block).exceptionOrNull() }
        failure?.let { throw it }
    }

    private companion object {
        /** The same page on both engines' computers. */
        const val PAGE = "http://localhost:5173/"
    }
}
