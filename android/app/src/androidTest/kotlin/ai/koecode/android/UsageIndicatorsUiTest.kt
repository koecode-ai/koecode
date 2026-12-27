// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.chat.SubscriptionStatus
import ai.koecode.android.feature.chat.SubscriptionUse
import ai.koecode.android.feature.chat.UsageIndicators
import ai.koecode.android.feature.sessions.AgentIcon
import ai.koecode.android.feature.sessions.SessionAgent
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.SessionUsage
import ai.koecode.koewire.SubscriptionAccount
import ai.koecode.koewire.SubscriptionUsage
import ai.koecode.koewire.Text
import ai.koecode.koewire.UsageWindow
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.text.NumberFormat
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The two usage indicators under the chat (the subscription and the context) and their sheet: nothing is cut at a
 * narrow phone's width (360 dp) nor at the Pixel's (412 dp), also with the system's largest text. With the
 * instrumentation argument `usageCaptures true`, it also writes each case as a PNG in the app's external files
 * (`usage-captures/`), for review.
 */
@RunWith(AndroidJUnit4::class)
class UsageIndicatorsUiTest {

    @get:Rule
    val compose = createComposeRule()
    private val ui = UiWaits(compose, TIMEOUT_MS)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext

    private fun text(code: String, fallback: String) = Text(code = code, args = emptyMap<String, KoeValue>(), text = fallback)

    private val inAWeek = System.currentTimeMillis() + ((6 * 24 + 23) * 60 + 30) * 60_000L
    private val tonight = System.currentTimeMillis() + (4 * 60 + 10) * 60_000L

    private fun subscription(fiveHour: Long, weekly: Long, agentId: String = "claude_code"): SubscriptionStatus {
        val windows = listOf(
            UsageWindow("five_hour", text("usage_window_five_hour", "5 h"), durationMins = 300, usedPercent = fiveHour, resetsAt = tonight, reportedAt = 1),
            UsageWindow("seven_day", text("usage_window_weekly", "weekly"), durationMins = 10_080, usedPercent = weekly, resetsAt = inAWeek, reportedAt = 1),
        )
        val name = if (agentId == "codex") R.string.provider_codex else R.string.claude_code
        val agent = SessionAgent(agentId, nameRes = name, icon = AgentIcon.of(agentId))
        val usage = SubscriptionUsage(
            agentId,
            windows,
            bindingWindow = "seven_day",
            account = SubscriptionAccount("acc-1", "someone@example.com"),
            checkedAt = System.currentTimeMillis(),
        )
        return SubscriptionUse.status(agent, usage, null)!!
    }

    /** A Claude Code session: its tokens, and how full its auto-compact window is, as it told it. */
    private val claudeUsage = SessionUsage(
        inputTokens = 10_200,
        outputTokens = 3_000,
        model = "claude-opus",
        contextTokens = 50_600,
        compactionWindowUsedPercent = 13,
    )

    /** A Codex session: its tokens and the context's count, no percentage, so no gauge. */
    private val codexUsage = SessionUsage(
        inputTokens = 10_200,
        outputTokens = 3_000,
        cacheReadTokens = 48_000,
        model = "gpt-5.1-codex",
        contextTokens = 45_200,
    )

    /** What the screen shows: its width, its text scale, the session's usage, the subscription and the theme. */
    private data class Case(
        val widthDp: Int,
        val fontScale: Float,
        val status: SubscriptionStatus?,
        val dark: Boolean = true,
        val usage: SessionUsage,
    )

    private var case by mutableStateOf<Case?>(null)

    /** Sets the content once; each [Case] after that only changes the state. */
    private fun show(next: Case) {
        if (case == null) {
            case = next
            compose.setContent {
                val shown = case ?: return@setContent
                val density = LocalDensity.current
                CompositionLocalProvider(LocalDensity provides Density(density.density, shown.fontScale)) {
                    KoeCodeTheme(darkTheme = shown.dark) {
                        Box(Modifier.width(shown.widthDp.dp).background(MaterialTheme.colorScheme.surface).testTag(ROOT)) {
                            // A new case starts with the sheet closed.
                            key(shown) { UsageIndicators(shown.usage, shown.status, listOfNotNull(shown.status), onOpenDetail = {}) }
                        }
                    }
                }
            }
        } else {
            case = next
        }
        compose.waitForIdle()
    }

    @Test
    fun nothingIsCutAtANarrowPhoneOrThePixelWithTheDefaultOrTheLargestText() {
        for (fontScale in listOf(1f, 2f)) {
            for (width in listOf(NARROW_DP, PIXEL_DP)) {
                val label = "$width dp ×$fontScale"
                show(Case(width, fontScale, subscription(fiveHour = 92, weekly = 100), usage = claudeUsage))
                capture("indicators-${width}dp-x$fontScale", compose.onNodeWithTag(ROOT))
                val root = compose.onNodeWithTag(ROOT).fetchSemanticsNode().boundsInRoot
                for (tag in listOf(ChatTestTags.SUBSCRIPTION, ChatTestTags.CONTEXT)) {
                    val chip = compose.onNodeWithTag(tag, useUnmergedTree = true).assertIsDisplayed().fetchSemanticsNode().boundsInRoot
                    assertTrue("$tag inside the width at $label: $chip in $root", chip.right <= root.right + 0.5f)
                }
                assertNoOverflow(compose.onNodeWithTag(ChatTestTags.USAGE, useUnmergedTree = true), label)
            }
        }
    }

    @Test
    fun aTapOpensTheSheetWithEveryWindow() {
        for ((dark, name) in listOf(true to "dark", false to "light")) {
            show(Case(PIXEL_DP, 1f, subscription(fiveHour = 45, weekly = 36), dark, usage = claudeUsage))
            compose.onNodeWithTag(ChatTestTags.USAGE).performClick()
            ui.waitFor(hasText("someone@example.com"))
            val format = NumberFormat.getPercentInstance(context.resources.configuration.locales[0])
            for (share in listOf(0.45, 0.36)) {
                compose.onNodeWithText(format.format(share)).assertIsDisplayed()
            }
            compose.onNodeWithText("someone@example.com").assertIsDisplayed()
            assertTrue(compose.onAllNodesWithText(context.getString(R.string.usage_compaction_window)).fetchSemanticsNodes().isNotEmpty())
            // The sheet slides up: the capture waits until it has.
            compose.mainClock.advanceTimeBy(SHEET_ANIMATION_MS)
            compose.waitForIdle()
            captureScreen("sheet-$name")
        }
    }

    @Test
    fun aClaudeCodeSessionShowsItsAutoCompactWindowAsTold() {
        for ((dark, name) in listOf(true to "dark", false to "light")) {
            show(Case(PIXEL_DP, 1f, subscription(fiveHour = 45, weekly = 36), dark, usage = claudeUsage))
            val chip = compose.onNodeWithTag(ChatTestTags.CONTEXT, useUnmergedTree = true).assertIsDisplayed()
            val described = chip.fetchSemanticsNode().config.getOrNull(SemanticsProperties.ContentDescription).orEmpty()
            val percent = NumberFormat.getPercentInstance(context.resources.configuration.locales[0]).format(0.13)
            assertEquals(listOf(context.getString(R.string.usage_compaction_window_help, percent)), described)
            capture("indicators-claude-$name", compose.onNodeWithTag(ROOT))
        }
    }

    @Test
    fun aCodexSessionHasNoGauge() {
        for ((dark, name) in listOf(true to "dark", false to "light")) {
            show(Case(PIXEL_DP, 1f, subscription(fiveHour = 20, weekly = 8, agentId = "codex"), dark, usage = codexUsage))
            compose.onNodeWithTag(ChatTestTags.SUBSCRIPTION, useUnmergedTree = true).assertIsDisplayed()
            compose.onNodeWithTag(ChatTestTags.CONTEXT, useUnmergedTree = true).assertDoesNotExist()
            capture("indicators-codex-$name", compose.onNodeWithTag(ROOT))
        }
    }

    @Test
    fun theSheetShowsTheContextAsACountAndTheAutoCompactWindowWithItsNote() {
        for ((dark, name) in listOf(true to "dark", false to "light")) {
            show(Case(PIXEL_DP, 1f, status = null, dark = dark, usage = claudeUsage))
            compose.onNodeWithTag(ChatTestTags.USAGE).performClick()
            val note = context.getString(R.string.usage_compaction_window_note)
            ui.waitFor(hasText(note))
            compose.onNodeWithText(context.getString(R.string.usage_compaction_window)).assertIsDisplayed()
            compose.onNodeWithText(note).assertIsDisplayed()
            compose.mainClock.advanceTimeBy(SHEET_ANIMATION_MS)
            compose.waitForIdle()
            captureScreen("sheet-compaction-$name")
        }
    }

    /** No text under [node] is cut or ellipsised. */
    private fun assertNoOverflow(node: SemanticsNodeInteraction, case: String) {
        fun visit(semantics: SemanticsNode) {
            val layouts = mutableListOf<TextLayoutResult>()
            semantics.config.getOrNull(SemanticsActions.GetTextLayoutResult)?.action?.invoke(layouts)
            layouts.forEach { layout ->
                // The layout the semantics hand out is laid out at the constraints' width, so its own overflow flags
                // say nothing: each line has to end within the text's size, and the last one above its bottom.
                val text = layout.layoutInput.text
                (0 until layout.lineCount).forEach { line ->
                    assertTrue("«$text» line $line cut at $case", layout.getLineRight(line) <= layout.size.width + SLACK_PX)
                }
                assertTrue("«$text» cut below at $case", layout.getLineBottom(layout.lineCount - 1) <= layout.size.height + SLACK_PX)
                assertFalse("«$text» ellipsised at $case", (0 until layout.lineCount).any { layout.isLineEllipsized(it) })
            }
            semantics.children.forEach(::visit)
        }
        visit(node.fetchSemanticsNode())
    }

    /**
     * Writes [node] as `usage-captures/[name].png` in the app's external files; run with `am instrument`, as Gradle's
     * connected tests uninstall the app, and its files, at the end.
     */
    private fun capture(name: String, node: SemanticsNodeInteraction) {
        if (InstrumentationRegistry.getArguments().getString(CAPTURES_ARGUMENT) != "true") return
        save(name, node.captureToImage().asAndroidBitmap())
    }

    /** Writes the whole screen as [name], as [capture] does: the sheet is a window of its own over the content. */
    private fun captureScreen(name: String) {
        if (InstrumentationRegistry.getArguments().getString(CAPTURES_ARGUMENT) != "true") return
        val screen = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot() ?: return
        save(name, screen)
    }

    private fun save(name: String, bitmap: Bitmap) {
        val dir = File(context.getExternalFilesDir(null), "usage-captures").apply { mkdirs() }
        File(dir, "$name.png").outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, PNG_QUALITY, it) }
    }

    private companion object {
        const val TIMEOUT_MS = 5_000L
        const val ROOT = "usage_root"
        const val NARROW_DP = 360
        const val PIXEL_DP = 412
        const val CAPTURES_ARGUMENT = "usageCaptures"
        const val PNG_QUALITY = 100
        const val SLACK_PX = 0.5f
        const val SHEET_ANIMATION_MS = 1_000L
    }
}
