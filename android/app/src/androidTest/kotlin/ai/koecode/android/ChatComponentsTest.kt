// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import android.content.res.Configuration
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import java.util.Locale
import ai.koecode.android.navigation.FilesRoute
import ai.koecode.koewire.Diff
import ai.koecode.koewire.DiffHunk
import ai.koecode.koewire.ToolLocation
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.test.assertIsFocused
import androidx.compose.ui.test.assertWidthIsAtLeast
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.click
import androidx.compose.ui.test.performKeyInput
import androidx.compose.ui.test.pressKey
import androidx.compose.ui.test.requestFocus
import androidx.compose.ui.test.assertWidthIsEqualTo
import ai.koecode.android.feature.chat.AgentMarkdown
import ai.koecode.android.feature.chat.columnAlignments
import ai.koecode.android.feature.chat.promptText
import androidx.compose.ui.text.style.TextAlign
import ai.koecode.android.feature.chat.ChatBar
import ai.koecode.android.feature.chat.ChatBarField
import ai.koecode.android.feature.chat.ChatEntryItem
import ai.koecode.android.feature.chat.rememberBottomFollower
import ai.koecode.android.feature.chat.PermissionCard
import ai.koecode.android.feature.chat.PlanBar
import ai.koecode.android.feature.chat.ThreadPlanBar
import ai.koecode.android.feature.chat.ThreadActions
import ai.koecode.android.feature.chat.ThreadIcon
import ai.koecode.android.feature.chat.ThreadStepState
import ai.koecode.android.feature.chat.StepIcon
import ai.koecode.ui.theme.KoeCodeTheme
import ai.koecode.android.feature.chat.ThreadFileOpener
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.android.feature.files.TextViewer
import ai.koecode.android.feature.chat.ThreadList
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.assert
import ai.koecode.android.feature.chat.ThreadBlockItem
import ai.koecode.android.feature.chat.ThreadPermissionButton
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatPlan
import ai.koecode.koewire.ChatPlanEntry
import ai.koecode.koewire.ChatPlanEntryStatus
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolKind
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PermissionOption
import ai.koecode.koewire.PermissionOptionKind
import ai.koecode.koewire.Text
import ai.koecode.state.PermissionDecision
import ai.koecode.state.chat.ChatThreadBlock
import ai.koecode.state.chat.ChatThread
import ai.koecode.koewire.ToolOutput
import ai.koecode.koewire.ChatFiles
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performClick
import ai.koecode.android.feature.voice.VoiceViewModel
import ai.koecode.android.voice.VoiceUiState
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.VoiceBarTestTags
import ai.koecode.voice.fsm.VoiceState
import androidx.compose.foundation.layout.Box
import ai.koecode.android.feature.chat.ChatColumn
import ai.koecode.android.feature.chat.ChatHistoryColumn
import ai.koecode.android.feature.chat.LocalChatDisclosure
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.Text
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertContentDescriptionEquals
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertHeightIsEqualTo
import androidx.compose.ui.test.assertIsNotDisplayed
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.flowOf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * Pieces of the chat that need no host: the agent's markdown, the user's bubbles, the chat bar's button and the list
 * that follows its bottom.
 */
@RunWith(AndroidJUnit4::class)
class ChatComponentsTest {

    @get:Rule
    val compose = createComposeRule()
    private val ui = UiWaits(compose, TIMEOUT_MS)

    @Test
    fun markdownColumnsAndPromptCode() {
        val expected = listOf(TextAlign.Left, TextAlign.Center, TextAlign.Right)
        assertEquals(expected, columnAlignments("| :- | :-: | --: |"))
        assertEquals(expected, columnAlignments("--- | :-: | --:"))
        val prompt = promptText("**Run** `npm test`")
        assertEquals("**Run** npm test", prompt.text)
        assertEquals(8, prompt.spanStyles.single().start)
        assertEquals(prompt.length, prompt.spanStyles.single().end)
    }

    @Test
    fun inlineCodeKeepsOnlyTheWrittenSpaces() {
        compose.setContent { AgentMarkdown("Run `npm test`, then ``a`b``.") }
        ui.waitFor(hasText("Run npm test, then a`b."))
    }

    @Test
    fun aSingleLineBreakIsKept() {
        // Plain Markdown would join lines written «one per line» into one paragraph.
        compose.setContent { AgentMarkdown("Uno por línea:\nuno\ndos\n\nOtro **párrafo**.") }
        // The renderer parses off the main thread.
        ui.waitFor(hasText("Otro párrafo."))
        compose.onNodeWithText("Uno por línea:\nuno\ndos").assertIsDisplayed()
        compose.onNodeWithText("Otro párrafo.").assertIsDisplayed()
    }

    @Test
    fun aPromptCancelledBeforeTheAgentSawItIsGreyWithCancelado() {
        // What the user checked on the Pixel: stopping a turn from the chat bar (in voice mode or not) before the
        // agent answered leaves the prompt grey, with «Cancelado» in place of its tick.
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val cancelled = prompt("m-cancelled", ChatEntry.Delivery.Discarded)
        val delivered = prompt("m-delivered", ChatEntry.Delivery.Delivered)
        compose.setContent {
            Column {
                ChatEntryItem(cancelled, online = true, onRetry = {})
                ChatEntryItem(delivered, online = true, onRetry = {})
            }
        }

        compose.onNodeWithTag(ChatTestTags.delivery(cancelled.id), useUnmergedTree = true)
            .assertTextEquals(context.getString(R.string.message_cancelled))
        compose.onAllNodesWithTag(ChatTestTags.retry(cancelled.id), useUnmergedTree = true).assertCountEquals(0)
        assertFalse("the cancelled prompt is not blue", compose.onNodeWithTag(ChatTestTags.entry(cancelled.id)).captureToImage().hasBlue())
        // The check means something: a delivered prompt's bubble is blue.
        assertTrue("a delivered prompt is blue", compose.onNodeWithTag(ChatTestTags.entry(delivered.id)).captureToImage().hasBlue())
    }

    private fun command(id: String, state: ChatToolState = ChatToolState.Succeeded) = ChatEntry.Tool(
        id, "s", 1, 1,
        ChatTool(toolUseId = id, name = "Bash", input = mapOf("command" to KoeValue.Str(id)), state = state,
            kind = ChatToolKind.Execute, output = ToolOutput("output-$id", truncated = false)),
    )

    @Test
    fun stepIconsShowTheirStateInBothThemes() {
        val dark = mutableStateOf(false)
        val state = mutableStateOf(ThreadStepState.Running)
        compose.setContent {
            KoeCodeTheme(darkTheme = dark.value) {
                androidx.compose.material3.Surface(Modifier.testTag("icon")) {
                    StepIcon(ThreadIcon.Terminal, state.value)
                }
            }
        }
        for (night in listOf(false, true)) {
            for (step in listOf(ThreadStepState.Running, ThreadStepState.Succeeded, ThreadStepState.Failed)) {
                compose.runOnIdle {
                    dark.value = night
                    state.value = step
                }
                val pixels = compose.onNodeWithTag("icon").captureToImage().toPixelMap()
                val visible = (0 until pixels.width).any { x ->
                    (0 until pixels.height).any { y ->
                        val c = pixels[x, y]
                        when (step) {
                            ThreadStepState.Running -> c.blue > maxOf(c.red, c.green) + 0.15f
                            ThreadStepState.Succeeded -> c.green > maxOf(c.red, c.blue) + 0.15f
                            ThreadStepState.Failed -> c.red > maxOf(c.green, c.blue) + 0.15f
                        }
                    }
                }
                assertTrue("$step icon in dark mode = $night", visible)
            }
        }
    }

    @Test
    fun onlyRunningIconsPulseAndRespectTheSystemAnimatorScale() {
        val state = mutableStateOf(ThreadStepState.Running)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            androidx.compose.foundation.layout.Box(Modifier.testTag("icon")) { StepIcon(ThreadIcon.Terminal, state.value) }
        }
        fun frame(): List<Long> {
            val image = compose.onNodeWithTag("icon").captureToImage()
            val pixels = image.toPixelMap()
            return List(image.height * image.width) { pixels[it % image.width, it / image.width].value.toLong() }
        }
        fun sample(value: ThreadStepState): List<Long> {
            compose.runOnIdle { state.value = value }
            compose.mainClock.advanceTimeBy(96)
            val before = frame()
            compose.mainClock.advanceTimeBy(640)
            val after = frame()
            assertEquals(value == ThreadStepState.Running && android.animation.ValueAnimator.areAnimatorsEnabled(), before != after)
            return after
        }
        val running = sample(ThreadStepState.Running)
        val done = sample(ThreadStepState.Succeeded)
        val failed = sample(ThreadStepState.Failed)
        assertEquals(3, setOf(running, done, failed).size)
        compose.mainClock.autoAdvance = true
    }

    @Test
    fun failureStaysVisibleAfterClosingOutputAndRecomposing() {
        val source = command("build", ChatToolState.Failed)
        val call = mutableStateOf(source.copy(tool = source.tool.copy(state = ChatToolState.Running, output = null)))
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        compose.setContent {
            ThreadBlockItem(ChatThread.blocks(listOf(call.value), working = false).first(), null, threadActions)
        }
        compose.runOnIdle { call.value = source.copy(tool = source.tool.copy(output = ToolOutput("broken", false, exitCode = 2))) }
        compose.onNodeWithText("broken").assertExists()
        val reason = context.getString(R.string.thread_exit_code, 2)
        compose.onNodeWithText(reason).performClick()
        compose.runOnIdle { call.value = call.value.copy(tool = call.value.tool.copy(durationMs = 1000)) }
        compose.onNodeWithText(reason).assertExists()
        compose.onNodeWithText("broken").assertDoesNotExist()
    }

    @Test
    fun historyShowsTheFailureReasonInBothLanguagesEvenWithoutOutput() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val language = mutableStateOf("es")
        val outputs = listOf(ToolOutput("", false, exitCode = 7), ToolOutput("", false, signal = "SIGTERM"),
            ToolOutput("", false, exitCode = 0), null)
        val calls = outputs.mapIndexed { index, output ->
            val source = command("command-$index", ChatToolState.Failed)
            source.copy(tool = source.tool.copy(output = output))
        } + command("success")
        val block = ChatThread.blocks(calls, working = false).filterIsInstance<ChatThreadBlock.Steps>().single()
        compose.setContent {
            val config = Configuration(context.resources.configuration).apply { setLocale(Locale.forLanguageTag(language.value)) }
            CompositionLocalProvider(LocalResources provides context.createConfigurationContext(config).resources) {
                ThreadBlockItem(block, null, threadActions)
            }
        }
        for (lang in listOf("es", "en")) {
            compose.runOnIdle { language.value = lang }
            val exit = if (lang == "es") "Salió con" else "Exited with"
            compose.onNodeWithText("$exit 7").assertIsDisplayed()
            compose.onNodeWithText("$exit 0").assertDoesNotExist()
            compose.onNodeWithText(if (lang == "es") "Terminó por SIGTERM" else "Ended by SIGTERM").assertIsDisplayed()
            compose.onAllNodesWithText(if (lang == "es") "Falló" else "Failed").assertCountEquals(2)
            compose.onNodeWithText("output-success").assertDoesNotExist()
        }
    }

    @Test
    fun theFilesViewerStartsAtTheRequestedOneBasedLine() {
        val file = ReadFile.Text((1..500).map { "source-$it" }, 10)
        val route = ThreadFileOpener.route(SessionRef("engine", "session"), "/repo", "./src/a", 310)!!
        compose.setContent { TextViewer(file, androidx.compose.ui.Modifier, route.line) }
        compose.onNodeWithText("source-310").assertIsDisplayed()
        compose.onNodeWithText("source-1").assertDoesNotExist()
    }

    @Test
    fun fileAndDisclosureHaveIndependentTouchBoundsAndKeyboardFocus() {
        val paths = listOf("a", "src/" + "long".repeat(30) + ".ts")
        val routes = mutableListOf<FilesRoute>()
        val ref = SessionRef("engine", "session")
        val actions = ThreadActions(true, {}, { file ->
            ThreadFileOpener.route(ref, "/project", file.path, file.line)?.let { { routes.add(it); Unit } }
        }, null, {})
        val current = mutableStateOf(paths.first())
        lateinit var input: androidx.compose.ui.input.InputModeManager
        val state = mutableStateOf<ChatToolState>(ChatToolState.Succeeded)
        compose.setContent {
            val path = current.value
            input = androidx.compose.ui.platform.LocalInputModeManager.current
            val edit = command("edit").copy(tool = ChatTool(
                toolUseId = "edit", name = "edit", kind = ChatToolKind.Edit, state = state.value,
                diff = Diff(filePath = path, isNewFile = false, hunks = listOf(DiffHunk(1, 1, 1, 1, listOf("-a", "+b")))),
                locations = listOf(ToolLocation("other", 5), ToolLocation("./$path", 42)),
            ))
            ThreadBlockItem(ChatThread.blocks(listOf(edit), working = false).first(), null, actions)
        }
        for (path in paths) {
            compose.runOnIdle { current.value = path }
            val name = compose.onNodeWithTag(ChatTestTags.openInFiles(path))
            // The accessible label already includes the path. TalkBack otherwise repeats the visible basename.
            val label = InstrumentationRegistry.getInstrumentation().targetContext.getString(R.string.thread_open_in_files)
            assertEquals(listOf("$label $path"), name.fetchSemanticsNode().config[SemanticsProperties.ContentDescription])
            assertFalse(name.fetchSemanticsNode().config.contains(SemanticsProperties.Text))
            val detail = compose.onNodeWithTag("step-detail-edit")
            for (node in listOf(name, detail)) node.assertWidthIsAtLeast(48.dp).assertHeightIsAtLeast(48.dp)
            assertTrue(name.fetchSemanticsNode().boundsInRoot.right <= detail.fetchSemanticsNode().boundsInRoot.left)
            name.performTouchInput { click(center); click(center.copy(x = width - 1f)) }
            assertEquals(2, routes.size)
            detail.performTouchInput { click(center.copy(x = 1f)) }
            compose.onAllNodesWithTag(ChatTestTags.openInFiles(path)).assertCountEquals(2)[1].performClick()
            detail.performTouchInput { click(center) }
            compose.runOnIdle { input.requestInputMode(androidx.compose.ui.input.InputMode.Keyboard) }
            name.requestFocus().assertIsFocused().performKeyInput { pressKey(Key.Enter); pressKey(Key.Tab) }
            detail.assertIsFocused().performKeyInput { pressKey(Key.Spacebar) }
            compose.onAllNodesWithTag(ChatTestTags.openInFiles(path)).assertCountEquals(2)
            detail.performKeyInput { pressKey(Key.Enter) }
            name.requestFocus().performKeyInput { pressKey(Key.Spacebar) }
            assertEquals(List(5) { FilesRoute("engine", "session", "/project/$path", true, 42) }, routes)
            routes.clear()
        }
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        for ((value, label) in listOf(ChatToolState.Running to R.string.tool_running,
            ChatToolState.Succeeded to R.string.tool_succeeded, ChatToolState.Failed to R.string.tool_failed)) {
            compose.runOnIdle { state.value = value }
            val status = context.getString(label)
            compose.onNodeWithTag(ChatTestTags.openInFiles(current.value)).assertExists()
            compose.onNodeWithTag("step-detail-edit").assertExists()
            // Traverse the whole merged row, including any independently exposed icon.
            // Count occurrences, since one control can repeat a state across attributes.
            val announcements = compose.onAllNodes(SemanticsMatcher("all nodes") { true })
                .fetchSemanticsNodes().flatMap { node ->
                    val config = node.config
                    buildList {
                        config.getOrElseNullable(SemanticsProperties.StateDescription) { null }?.let { add(it) }
                        addAll(config.getOrElseNullable(SemanticsProperties.ContentDescription) { null }.orEmpty())
                        config.getOrElseNullable(SemanticsProperties.Text) { null }?.forEach { add(it.text) }
                    }
                }
            assertEquals("$value: $announcements", 1, announcements.sumOf { Regex.escape(status).toRegex().findAll(it).count() })
        }
    }

    @Test
    fun acpTitleReplacesTheCommandObject() {
        val call = command("npm test")
        val item = call.copy(tool = call.tool.copy(name = "Run tests"))
        val block = ChatThread.blocks(listOf(item), working = false).first()
        val acp = mutableStateOf(false)
        compose.setContent {
            val actions = ThreadActions(true, {}, { null }, null, {}, usesACPToolTitles = acp.value)
            ThreadBlockItem(block, null, actions)
        }
        compose.onNodeWithText("npm test").assertExists()
        compose.runOnIdle { acp.value = true }
        compose.onNodeWithText("npm test").assertDoesNotExist()
    }

    @Test
    fun groupedReadsOpenTheirOwnFilesAndLines() {
        val routes = mutableListOf<FilesRoute>()
        val ref = SessionRef("engine", "session")
        val actions = ThreadActions(true, {}, { file ->
            ThreadFileOpener.route(ref, "C:/project", file.path, file.line)?.let { { routes.add(it); Unit } }
        }, null, {})
        val calls = listOf("src/a", "src/b", "../outside").mapIndexed { index, path ->
            command("read$index").copy(tool = ChatTool(toolUseId = "r$index", name = "read", kind = ChatToolKind.Read,
                state = ChatToolState.Succeeded, locations = listOf(ToolLocation(path, if (index == 0) 15 else null))))
        }
        val block = ChatThread.blocks(calls, working = false).filterIsInstance<ChatThreadBlock.Steps>().single()
        compose.setContent { ThreadBlockItem(block, null, actions) }
        val resources = InstrumentationRegistry.getInstrumentation().targetContext.resources
        compose.onNodeWithContentDescription(resources.getQuantityString(R.plurals.thread_group_read, 3, 3)).performClick()
        for (path in listOf("src/a", "src/b")) compose.onNodeWithTag(ChatTestTags.openInFiles(path)).performClick()
        compose.onNodeWithTag(ChatTestTags.openInFiles("../outside")).assertDoesNotExist()
        assertEquals(listOf(FilesRoute("engine", "session", "C:\\project\\src\\a", true, 15),
            FilesRoute("engine", "session", "C:\\project\\src\\b", true)), routes)
    }

    private fun card(prefix: String, count: Int) = ChatThread.blocks(
        (1..count).map { command("$prefix$it") }, working = false,
    ).filterIsInstance<ChatThreadBlock.Steps>().single()

    private val threadActions = ThreadActions(true, {}, { null }, null, {})

    @Test
    fun rowsKeepIndependentChoicesAcrossGrowthAndListRecycling() {
        val first = mutableStateOf(card("first", 2))
        val others = (1..50).map { card("other-$it-", if (it == 1) 3 else 1) }
        compose.setContent {
            val blocks = listOf(first.value) + others
            LazyColumn(Modifier.testTag("cards")) {
                items(blocks, key = { it.id }) { ThreadBlockItem(it, null, threadActions) }
            }
        }
        compose.onNodeWithText("first1").performClick()
        compose.onNodeWithTag(ChatTestTags.toolDetail("first1")).assertExists()
        compose.onNodeWithText("other-1-1").assertExists()
        compose.runOnIdle { first.value = card("first", 4) }
        compose.onNodeWithTag("cards").performScrollToIndex(45)
        compose.onNodeWithTag("cards").performScrollToIndex(0)
        compose.onNodeWithTag(ChatTestTags.toolDetail("first1")).assertExists()
    }

    @Test
    fun workingLineFollowsTheActiveCardAsItGrows() {
        val start = System.currentTimeMillis() - 10_000
        val files = ChatEntry.Files("files", "s", 1, start + 2, ChatFiles(emptyList()))
        val calls = listOf(command("one").copy(ts = start), files, command("two").copy(ts = start + 3))
        val blocks = mutableStateOf(ChatThread.blocks(calls.take(1), working = true))
        val line = ChatTestTags.turnLine("meta-one")
        val inCard = hasAnyAncestor(hasTestTag(ChatTestTags.entry("steps-one")))
        compose.setContent {
            val thread = ThreadList(blocks.value)
            LazyColumn {
                items(thread.entries, key = { it.id }) { ThreadBlockItem(it, thread.footerFor(it), threadActions) }
            }
        }
        compose.onNodeWithTag(line).assert(inCard)
        compose.runOnIdle { blocks.value = ChatThread.blocks(calls, working = true) }
        compose.onNodeWithText("one").assertExists()
        compose.onNodeWithTag(line).assert(inCard)
        fun clockText() = compose.onNode(hasAnyAncestor(hasTestTag(line)) and
            SemanticsMatcher.keyIsDefined(SemanticsProperties.Text))
            .fetchSemanticsNode().config[SemanticsProperties.Text].single().text
        val before = clockText()
        compose.waitUntil(5_000) { clockText() != before }
        compose.onNodeWithText("one").assertExists()
        val pending = ChatEntry.Permission("permission", "s", 1, start + 4,
            ChatPermission(requestId = "r-three", tool = "Bash", message = Text(code = "permission", text = "three"), toolUseId = "three", options = emptyList()))
        compose.runOnIdle { blocks.value = ChatThread.blocks(calls + pending, working = true) }
        compose.onNodeWithTag(line).assertDoesNotExist()
        val final = calls + ChatEntry.Assistant("answer", "s", 1, start + 5, "Finished") + files.copy(id = "last", ts = start + 6)
        compose.runOnIdle { blocks.value = ChatThread.blocks(final, working = true) }
        compose.onNodeWithTag(line).assert(!inCard)
        compose.runOnIdle { blocks.value = ChatThread.blocks(final, working = false) }
        compose.onNodeWithTag(line).assert(!inCard)
        compose.onNodeWithText("one").assertExists()
    }

    /**
     * The permission card in the work thread: one button per option, with the agent's names; a tap answers that very
     * option, with its kind's decision.
     */
    @Test
    fun aPermissionCardsButtonAnswersItsOption() {
        val options = listOf(
            PermissionOption("allow-once", PermissionOptionKind.AllowOnce, "Permitir una vez"),
            PermissionOption("allow-npm", PermissionOptionKind.AllowAlways, "Permitir siempre npm"),
            PermissionOption("reject", PermissionOptionKind.RejectOnce, "Rechazar"),
        )
        val call = ChatEntry.Tool(
            "x1", "s", 1, 1,
            ChatTool(toolUseId = "x1", name = "npm install", input = mapOf("command" to KoeValue.Str("npm install")), state = ChatToolState.Running, kind = ChatToolKind.Execute),
        )
        val message = Text(code = "permission", text = "npm install")
        val pending = ChatEntry.Permission("perm-x1", "s", 1, 2, ChatPermission(requestId = "r-x1", tool = "Bash", message = message, toolUseId = "x1", options = options))
        val card = PermissionCard(requestId = "r-x1", tool = "Bash", message = message, allowAlways = true, canAnswer = true, options = options)
        val block = ChatThreadBlock.Permission(pending, call)
        val answered = mutableListOf<ThreadPermissionButton>()
        compose.setContent {
            ThreadBlockItem(
                block,
                null,
                ThreadActions(online = true, onRetry = {}, openFile = { null }, permission = card, onAnswer = { answered += it }),
            )
        }

        compose.onNodeWithTag(ChatTestTags.PERMISSION_CARD).assertIsDisplayed()
        compose.onNodeWithText("$ npm install").assertIsDisplayed()
        compose.onNodeWithText("Permitir siempre npm").performClick()
        compose.onNodeWithTag(ChatTestTags.ALLOW).performClick()
        compose.onNodeWithText("Rechazar").performClick()
        // In the order tapped: «always», the first allow, the reject.
        assertEquals(listOf(options[1], options[0], options[2]), answered.map { it.option })
        assertEquals(listOf(PermissionDecision.AllowAlways, PermissionDecision.Allow, PermissionDecision.Deny), answered.map { it.decision })
    }

    /** A clipped command is asked for whole once its permission card shows it; a failure is said, with its retry. */
    @Test
    fun aClippedCommandIsLoadedWholeAndRetried() {
        val clipped = command("cat <<EOF…").let { it.copy(tool = it.tool.copy(kind = ChatToolKind.Execute, inputTruncated = true)) }
        val message = Text(code = "permission", text = "cat")
        val pending = ChatEntry.Permission("perm-x1", "s", 1, 2, ChatPermission(requestId = "r-x1", tool = "Bash", message = message, toolUseId = clipped.id))
        val card = PermissionCard(requestId = "r-x1", tool = "Bash", message = message, allowAlways = true, canAnswer = true, options = emptyList())
        val call = mutableStateOf(clipped)
        val asked = mutableListOf<String>()
        compose.setContent {
            ThreadBlockItem(ChatThreadBlock.Permission(pending, call.value), null, ThreadActions(true, {}, { null }, card, {}, loadWholeItem = { id ->
                asked += id
                if (asked.size > 1) call.value = command("cat <<EOF todo").copy(id = id)
                asked.size > 1
            }))
        }
        val resources = InstrumentationRegistry.getInstrumentation().targetContext.resources
        compose.onNodeWithText(resources.getString(R.string.chat_history_failed)).assertIsDisplayed()
        compose.onNodeWithText(resources.getString(R.string.retry)).performClick()
        compose.onNodeWithText("$ cat <<EOF todo").assertIsDisplayed()
        compose.onNodeWithText(resources.getString(R.string.chat_history_failed)).assertDoesNotExist()
        assertEquals(listOf(clipped.id, clipped.id), asked)
    }

    /** The plan bar's line: «Plan», its progress and the step in course, as on the Apple apps and the desktop. */
    @Test
    fun thePlanBarSaysPlanBeforeItsProgress() {
        val plan = ChatEntry.Plan(
            "plan-1", "s", 1, 1,
            ChatPlan(listOf(ChatPlanEntry("Localizar", ChatPlanEntryStatus.Completed), ChatPlanEntry("Paginar", ChatPlanEntryStatus.InProgress))),
        )
        val bar = ThreadPlanBar.of(listOf(prompt("u1", ChatEntry.Delivery.Delivered), plan), working = true)!!
        compose.setContent { PlanBar(bar) }

        compose.onNodeWithText("Plan").assertIsDisplayed()
        compose.onNodeWithText("Paginar").assertIsDisplayed()
    }

    @Test
    fun aPromptWrittenOfflineSaysEnCola() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val queued = prompt("m-queued", ChatEntry.Delivery.Sending)
        compose.setContent { ChatEntryItem(queued, online = false, onRetry = {}) }
        compose.onNodeWithText(context.getString(R.string.message_queued), useUnmergedTree = true).assertIsDisplayed()
    }

    /**
     * The chat bar out of voice mode: the wave on the right while the field is
     * empty; once it holds text, send in the wave's place, as in WhatsApp, drawn at 40 and answering to a touch of 48
     * without the bar growing; ■ at the left during a turn.
     */
    @Test
    fun sendTakesTheWavesPlaceWithTextAndStopIsOnTheLeft() {
        val text = mutableStateOf("")
        val turn = mutableStateOf(false)
        val voice = VoiceViewModel(
            voiceUi = MutableStateFlow(VoiceUiState()),
            controls = { error("voice mode is not built by drawing the bar") },
            micAsked = flowOf(true),
            setMicAsked = {},
        )
        compose.setContent {
            ChatBar(
                ref = SessionRef("e-1", "s-1"),
                voice = voice,
                canCancel = turn.value,
                onStop = {},
                field = ChatBarField(text = text.value, onText = { text.value = it }, online = true, onSend = {}),
            )
        }
        compose.onNodeWithTag(VoiceBarTestTags.WAVE).assertIsDisplayed()
        compose.onAllNodesWithTag(ChatTestTags.SEND).assertCountEquals(0)

        val emptyHeight = compose.onNodeWithTag(ChatTestTags.INPUT).fetchSemanticsNode().size.height
        compose.onNodeWithTag(ChatTestTags.INPUT).performTextInput("Hola")
        compose.onNodeWithTag(ChatTestTags.SEND).assertIsDisplayed()
            .assertWidthIsEqualTo(48.dp)
            .assertHeightIsEqualTo(48.dp)
        // Send replaces the wave without making the field taller, even with large text.
        assertEquals(emptyHeight, compose.onNodeWithTag(ChatTestTags.INPUT).fetchSemanticsNode().size.height)
        compose.onAllNodesWithTag(VoiceBarTestTags.WAVE).assertCountEquals(0)
        val send = compose.onNodeWithTag(ChatTestTags.SEND).fetchSemanticsNode().boundsInRoot
        val typed = compose.onNodeWithTag(ChatTestTags.INPUT).fetchSemanticsNode().boundsInRoot
        assertTrue("send is outside the field, on its right", send.left >= typed.right)

        compose.runOnIdle { turn.value = true }
        compose.onNodeWithTag(ChatTestTags.STOP).assertIsDisplayed().assertWidthIsEqualTo(48.dp).assertHeightIsEqualTo(48.dp)
        compose.onNodeWithTag(ChatTestTags.SEND).assertIsDisplayed()
        val stop = compose.onNodeWithTag(ChatTestTags.STOP).fetchSemanticsNode().boundsInRoot
        val input = compose.onNodeWithTag(ChatTestTags.INPUT).fetchSemanticsNode().boundsInRoot
        assertTrue("■ is left of the field", stop.right <= input.left)

        compose.runOnIdle { text.value = "" }
        compose.onNodeWithTag(ChatTestTags.STOP).assertIsDisplayed()
        compose.onNodeWithTag(VoiceBarTestTags.WAVE).assertIsDisplayed()
        compose.onAllNodesWithTag(ChatTestTags.SEND).assertCountEquals(0)
    }

    /**
     * The engine away is said inside the field: the offline glyph, whose
     * spoken name is the whole sentence, and the offline hint; the field stays editable and nothing shows above it.
     */
    @Test
    fun theEngineAwayIsSaidInsideTheFieldWhichStaysEditable() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val text = mutableStateOf("")
        compose.setContent {
            ChatBar(
                ref = SessionRef("e-1", "s-1"),
                voice = null,
                canCancel = false,
                onStop = {},
                field = ChatBarField(text = text.value, onText = { text.value = it }, online = false, onSend = {}),
            )
        }
        compose.onNodeWithTag(ChatTestTags.OFFLINE, useUnmergedTree = true)
            .assertContentDescriptionEquals(context.getString(R.string.chat_composer_offline))
        compose.onNodeWithText(context.getString(R.string.chat_bar_offline_hint), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag(ChatTestTags.INPUT).performTextInput("En el tren")
        compose.runOnIdle { assertEquals("En el tren", text.value) }
    }

    @Test
    fun voiceKeepsTheChatAndTerminalBarHeightAndFullTouchTargets() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val ref = SessionRef("e-1", "s-1")
        val state = MutableStateFlow(VoiceUiState(session = ref))
        val field = mutableStateOf<String?>("")
        val fontScale = mutableStateOf(1f)
        val voice = VoiceViewModel(state, { error("unexpected voice action") }, flowOf(true), {})
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, fontScale.value)) {
                ChatBar(
                    ref = ref,
                    voice = voice,
                    canCancel = false,
                    onStop = {},
                    modifier = Modifier.width(360.dp).testTag("bar"),
                    field = field.value?.let { ChatBarField(it, {}, true, {}) },
                )
            }
        }

        fun height() = compose.onNodeWithTag("bar").fetchSemanticsNode().size.height
        val minimum = with(compose.density) { 48.dp.roundToPx() }
        for ((text, scale) in listOf("" to 1f, "" to 1.5f, "a\nb" to 1f, null to 1f, null to 1.5f)) {
            compose.runOnIdle {
                field.value = text
                fontScale.value = scale
            }
            if (text == "" && scale == 1f) compose.onNodeWithTag(ChatTestTags.INPUT).assertHeightIsEqualTo(48.dp)
            if (!text.isNullOrEmpty()) {
                assertTrue(compose.onNodeWithTag(ChatTestTags.INPUT).fetchSemanticsNode().size.height > minimum)
            }
            val action = if (text.isNullOrEmpty()) VoiceBarTestTags.WAVE else ChatTestTags.SEND
            compose.onNodeWithTag(action).assertWidthIsEqualTo(48.dp).assertHeightIsEqualTo(48.dp)
            val idle = height()
            compose.runOnIdle { state.value = state.value.copy(state = VoiceState.ListeningReady) }
            assertEquals("field=$text scale=$scale", idle, height())
            for (button in listOf(
                compose.onNodeWithContentDescription(context.getString(R.string.mute_microphone)),
                compose.onNodeWithContentDescription(context.getString(R.string.speaker)),
                compose.onNodeWithTag(VoiceBarTestTags.FINISH),
            )) {
                val touch = button.fetchSemanticsNode().touchBoundsInRoot
                assertTrue("touch=$touch minimum=$minimum", touch.height >= minimum && touch.width >= minimum)
            }
            compose.runOnIdle { state.value = VoiceUiState(session = ref) }
            assertEquals("field=$text scale=$scale", idle, height())
        }
    }

    /**
     * Voice mode's row: no field, also in the chat with a draft; the pill
     * with the mic, the speaker and ■ during a turn on the left; «Finalizar» whole on the right,
     * even on a narrow phone.
     */
    @Test
    fun theVoiceRowHasNoFieldAndAWholeFinishEvenOnANarrowPhone() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val ref = SessionRef("e-1", "s-1")
        val width = mutableStateOf(600.dp)
        val voice = VoiceViewModel(
            voiceUi = MutableStateFlow(VoiceUiState(session = ref, state = VoiceState.WaitingForAgent)),
            controls = { error("voice mode is not built by drawing the bar") },
            micAsked = flowOf(true),
            setMicAsked = {},
        )
        compose.setContent {
            Box(modifier = Modifier.width(width.value)) {
                ChatBar(
                    ref = ref,
                    voice = voice,
                    canCancel = true,
                    onStop = {},
                    field = ChatBarField(text = "Un borrador", onText = {}, online = true, onSend = {}),
                )
            }
        }
        val finish = context.getString(R.string.finish)
        fun placed(text: String) = compose.onAllNodesWithText(text, useUnmergedTree = true).fetchSemanticsNodes().any { it.layoutInfo.isPlaced }

        compose.onAllNodesWithTag(ChatTestTags.INPUT).assertCountEquals(0)
        compose.onAllNodesWithTag(VoiceBarTestTags.WAVE).assertCountEquals(0)
        compose.onNodeWithTag(ChatTestTags.STOP).assertIsDisplayed()
        compose.onNodeWithTag(VoiceBarTestTags.FINISH).assertIsDisplayed().assertHeightIsEqualTo(48.dp)
        assertTrue(placed(finish))
        val stop = compose.onNodeWithTag(ChatTestTags.STOP).fetchSemanticsNode().boundsInRoot
        val end = compose.onNodeWithTag(VoiceBarTestTags.FINISH).fetchSemanticsNode().boundsInRoot
        assertTrue("■ is in the pill on the left, «Finalizar» on the right", stop.right < end.left)

        // A narrow phone (360 wide): nothing gives way.
        compose.runOnIdle { width.value = 360.dp }
        compose.waitForIdle()
        assertTrue(placed(finish))
        compose.onNodeWithTag(ChatTestTags.STOP).assertIsDisplayed()
    }

    /** With the mic muted the slashed red mic says it alone: no text, «Finalizar» whole beside it. */
    @Test
    fun aMutedMicIsTheSlashedMicAlone() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val ref = SessionRef("e-1", "s-1")
        val voice = VoiceViewModel(
            voiceUi = MutableStateFlow(VoiceUiState(session = ref, state = VoiceState.ListeningReady, micMuted = true)),
            controls = { error("voice mode is not built by drawing the bar") },
            micAsked = flowOf(true),
            setMicAsked = {},
        )
        compose.setContent {
            Box(modifier = Modifier.width(360.dp)) {
                ChatBar(ref = ref, voice = voice, canCancel = false, onStop = {})
            }
        }
        compose.onNodeWithContentDescription(context.getString(R.string.voice_unmute_microphone)).assertIsDisplayed()
        assertTrue(compose.onAllNodesWithText(context.getString(R.string.finish), useUnmergedTree = true).fetchSemanticsNodes().any { it.layoutInfo.isPlaced })
    }

    private fun prompt(id: String, delivery: ChatEntry.Delivery) = ChatEntry.User(
        id = id,
        sessionId = "s-1",
        rev = 1,
        ts = 1_763_300_000_000,
        text = "Revisa los tests",
        voice = true,
        delivery = delivery,
        deviceName = null,
    )

    /** Whether some pixel is the bubbles' blue (the iPhone's system blue, light or dark). */
    private fun ImageBitmap.hasBlue(): Boolean {
        val pixels = toPixelMap()
        for (x in 0 until width) {
            for (y in 0 until height) {
                val c = pixels[x, y]
                if (c.alpha > 0.9f && c.blue > 0.85f && c.red < 0.3f && c.green < 0.65f) return true
            }
        }
        return false
    }

    @Test
    fun historyAtStartKeepsTheFirstMessage() = checkHistoryAtStart(button = false)

    @Test
    fun historyButtonKeepsTheFirstMessage() = checkHistoryAtStart(button = true)

    private fun checkHistoryAtStart(button: Boolean) {
        fun page(ids: IntRange) = ids.map { ChatThreadBlock.Meta("row $it", 10, 40, 2, false) }
        val rows = mutableStateOf(page(21..60))
        var requests = 0
        lateinit var state: LazyListState
        compose.setContent {
            val entries = rows.value
            state = rememberLazyListState(initialFirstVisibleItemIndex = entries.size + 1)
            val follower = rememberBottomFollower(state)
            ChatHistoryColumn(
                state, follower, Modifier.height(300.dp).testTag(LIST), entries, loaded = true, hasMoreBefore = true,
                loadOlder = { requests++ },
                row = { Text(it.id, Modifier.height(40.dp)) },
            )
        }
        compose.onNodeWithText("row 60").assertIsDisplayed()
        val list = compose.onNodeWithTag(LIST)
        list.performTouchInput { swipeDown() }
        list.performScrollToIndex(0)
        val message = compose.onNodeWithText("row 21")
        val before = message.fetchSemanticsNode().positionInRoot.y
        compose.runOnIdle {
            assertEquals("start", state.layoutInfo.visibleItemsInfo.first().key)
            assertEquals(1, requests)
        }
        if (button) {
            // The automatic request returned no page. Retry explicitly from the same position.
            compose.runOnIdle { requests = 0 }
            val context = InstrumentationRegistry.getInstrumentation().targetContext
            compose.onNodeWithText(context.getString(R.string.chat_load_older)).performClick()
        }
        compose.runOnIdle {
            assertEquals(1, requests)
            rows.value = page(if (button) 1..20 else 18..20) + rows.value
        }
        assertEquals(before, message.fetchSemanticsNode().positionInRoot.y)
        compose.runOnIdle { assertEquals(1, requests) }
        // Leaving and re-entering the loading area permits one more page, even across 1 -> 0.
        list.performScrollToIndex(1)
        list.performScrollToIndex(0)
        compose.runOnIdle { assertEquals(2, requests) }
    }

    @Test
    fun disclosureKeepsItsHeaderAtTheEndAndMidConversation() = checkDisclosure(1)

    @Test
    fun disclosureKeepsItsHeaderInAShortConversation() = checkDisclosure(38)

    private fun checkDisclosure(first: Int) {
        val open = mutableStateOf(false)
        val rows = mutableStateListOf<Int>().apply { addAll(first..40) }
        compose.setContent {
            val state = rememberLazyListState()
            val follower = rememberBottomFollower(state)
            ChatColumn(state, follower, Modifier.height(300.dp).testTag(LIST)) {
                items(rows, key = { it }) { id ->
                    Column {
                        val disclose = LocalChatDisclosure.current
                        Text("header $id", Modifier.height(40.dp).clickable {
                            disclose()
                            open.value = !open.value
                        })
                        if (open.value && id == 39) Text("detail", Modifier.height(900.dp))
                    }
                }
            }
        }
        val header = compose.onNodeWithText("header 39")
        fun top() = header.fetchSemanticsNode().positionInRoot.y
        for (middle in if (first == 1) listOf(false, true) else listOf(false)) {
            if (middle) {
                compose.runOnIdle { rows.addAll(42..80) }
                compose.onNodeWithTag(LIST).performScrollToIndex(36)
            }
            header.assertIsDisplayed()
            val before = top()
            header.performClick()
            assertEquals(before, top())
            compose.runOnIdle { rows.add(rows.last() + 1) }
            assertEquals(before, top())
            header.performClick()
            assertEquals(before, top())
            if (middle) {
                compose.runOnIdle { rows.addAll(0, (-20..0).toList()) }
                assertEquals(before, top())
            }
        }
    }

    /** A chat of 40 items, newest at the bottom, as the chat page lays it out. */
    private fun chat(): MutableList<Int> {
        val items = mutableStateListOf<Int>().apply { addAll(1..40) }
        compose.setContent {
            val listState = rememberLazyListState()
            val follower = rememberBottomFollower(listState)
            ChatColumn(listState, follower, Modifier.height(300.dp).testTag(LIST)) {
                items(items, key = { it }) { Text("item $it", Modifier.height(40.dp)) }
            }
        }
        compose.onNodeWithText("item 40").assertIsDisplayed()
        return items
    }

    @Test
    fun severalItemsArrivingAtOnceAreFollowed() {
        // The prompt sent and the agent at work arrive together and move the bottom item up by two.
        val items = chat()
        compose.runOnIdle { items.addAll(41..43) }
        compose.onNodeWithText("item 43").assertIsDisplayed()
    }

    @Test
    fun aChatScrolledUpStaysWhereTheUserLeftIt() {
        val items = chat()
        compose.onNodeWithTag(LIST).performTouchInput { swipeDown() }
        compose.runOnIdle { items.add(41) }
        compose.onNodeWithText("item 40").assertIsNotDisplayed()
    }

    @Test
    fun anItemArrivingDuringTheUsersFlingDoesNotPullTheListBack() {
        // If following were decided only when a scroll ends, an item arriving while the
        // user's fling still runs would pull the list back to the bottom.
        val items = chat()
        compose.mainClock.autoAdvance = false
        compose.onNodeWithTag(LIST).performTouchInput { swipeDown(durationMillis = 100) }
        compose.mainClock.advanceTimeBy(FRAME_MS * 3)
        items.add(41)
        compose.mainClock.autoAdvance = true
        compose.waitForIdle()
        compose.onNodeWithText("item 40").assertIsNotDisplayed()
    }

    private companion object {
        const val LIST = "list"
        const val TIMEOUT_MS = 5_000L
        const val FRAME_MS = 16L
    }
}
