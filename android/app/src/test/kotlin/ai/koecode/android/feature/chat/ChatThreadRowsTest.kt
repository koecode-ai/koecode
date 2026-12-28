// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatPermissionOutcome
import ai.koecode.koewire.ChatPlan
import ai.koecode.koewire.ChatPlanEntry
import ai.koecode.koewire.ChatPlanEntryPriority
import ai.koecode.koewire.ChatPlanEntryStatus
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolKind
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.Diff
import ai.koecode.koewire.DiffHunk
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PermissionAnswerParamsDecision
import ai.koecode.koewire.PermissionOption
import ai.koecode.koewire.PermissionOptionKind
import ai.koecode.koewire.Text
import ai.koecode.koewire.ToolDetail
import ai.koecode.koewire.ToolLocation
import ai.koecode.koewire.ToolOutput
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.ChatThreadBlock
import ai.koecode.state.chat.ChatThreadStep
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The work thread's row models: what each row says, whether it opens and whether it starts open. */
class ChatThreadRowsTest {
    private val session = "s1"

    private fun call(
        id: String,
        kind: ChatToolKind? = null,
        state: ChatToolState = ChatToolState.Succeeded,
        name: String = id,
        input: Map<String, KoeValue>? = null,
        diff: Diff? = null,
        output: ToolOutput? = null,
        locations: List<ToolLocation>? = null,
        durationMs: Long? = null,
        detail: ToolDetail? = null,
        ts: Long = 0,
    ) = ChatEntry.Tool(
        id, session, 1, ts,
        ChatTool(
            toolUseId = id, name = name, input = input, state = state, kind = kind, diff = diff, output = output,
            locations = locations, durationMs = durationMs, detail = detail,
        ),
    )

    private fun tool(call: ChatEntry.Tool, opens: Boolean = false, permission: ChatEntry.Permission? = null) =
        ChatThreadStep.Tool(call, permission, opens)

    private fun diff(path: String = "src/a.ts", new: Boolean = false, truncated: Boolean? = null) = Diff(
        filePath = path,
        isNewFile = new,
        hunks = listOf(DiffHunk(1, 2, 1, 3, listOf(" a", "-b", "+c", "+d"))),
        truncated = truncated,
    )

    private fun user(id: String, ts: Long = 0) =
        ChatEntry.User(id, session, 1, ts, "hola", voice = false, delivery = ChatEntry.Delivery.Delivered, deviceName = null)

    private fun permission(id: String, toolUseId: String?, outcome: ChatPermissionOutcome? = null, options: List<PermissionOption>? = null, optionId: String? = null) =
        ChatEntry.Permission(id, session, 1, 0, ChatPermission(requestId = "r-$id", tool = "Bash", message = Text(code = "permission", text = "msg"), toolUseId = toolUseId, outcome = outcome, options = options, optionId = optionId))

    private fun plan(id: String, vararg entries: ChatPlanEntry, rev: Long = 1) = ChatEntry.Plan(id, session, rev, 0, ChatPlan(entries.toList()))

    // --- The look of a step ---------------------------------------------------------------------------

    @Test
    fun webSearchQueryFromClaudeAndCodex() {
        for (name in listOf("WebSearch", "webSearch")) {
            val web = call(name, ChatToolKind.Fetch, input = mapOf("query" to KoeValue.Str("swift concurrency")))
            assertEquals("swift concurrency", ThreadFormat.subject(web))
            assertEquals(name, (ThreadStepRow.of(tool(web)) as ThreadToolRow).look.name)
        }
    }

    @Test
    fun namesFollowTheAgentAndGroupInFirstSeenOrder() {
        for (running in listOf(false, true)) {
            assertEquals("commandExecution", ThreadStepLook.of(ChatToolKind.Execute, running = running, toolName = "commandExecution").name)
            assertEquals("fileChange", ThreadStepLook.of(ChatToolKind.Edit, newFile = true, running = running, toolName = "fileChange").name)
        }
        assertEquals("koe · list_tasks", ThreadStepLook.displayName("mcp__koe__list_tasks"))
        val row = ThreadGroupRow.of(ChatThreadStep.Group(listOf(
            call("1", ChatToolKind.Read, name = "Read"),
            call("2", ChatToolKind.Search, name = "Grep", input = mapOf("pattern" to KoeValue.Str("X"))),
            call("3", ChatToolKind.Read, name = "Read"),
            call("4", ChatToolKind.Search, name = "Glob", input = mapOf("pattern" to KoeValue.Str("*.ts"))),
        )))
        val located = ThreadGroupRow.of(ChatThreadStep.Group(listOf(
            call("a", ChatToolKind.Read, name = "Viewing /project/a.ts", locations = listOf(ToolLocation("/project/a.ts"))),
            call("b", ChatToolKind.Search, name = "Search", locations = listOf(ToolLocation("/project/b.ts"))),
        )))
        assertEquals("a.ts · b.ts", located.acpTitle)
        assertEquals(listOf("Read", "Grep", "Glob"), row.parts.map { it.name })
        assertEquals(listOf(ThreadText.Plural(R.plurals.thread_group_files, 2), ThreadText.Plain("X"), ThreadText.Plain("*.ts")), row.parts.map { it.value })
    }

    @Test
    fun everyKindHasItsIconAndVerb() {
        val table = mapOf<ChatToolKind?, Pair<ThreadIcon, Int?>>(
            ChatToolKind.Read to (ThreadIcon.Description to R.string.thread_step_read),
            ChatToolKind.Search to (ThreadIcon.Search to R.string.thread_step_searched),
            ChatToolKind.Edit to (ThreadIcon.Edit to R.string.thread_step_edited),
            ChatToolKind.Execute to (ThreadIcon.Terminal to R.string.thread_step_ran),
            ChatToolKind.Delete to (ThreadIcon.Delete to R.string.thread_step_deleted),
            ChatToolKind.Move to (ThreadIcon.DriveFileMove to R.string.thread_step_moved),
            ChatToolKind.Fetch to (ThreadIcon.Language to R.string.thread_step_fetched),
            ChatToolKind.Think to (ThreadIcon.Tool to null),
            ChatToolKind.SwitchMode to (ThreadIcon.Tool to null),
            ChatToolKind.Other to (ThreadIcon.Tool to null),
            ChatToolKind.of("teleport") to (ThreadIcon.Tool to null),
            null to (ThreadIcon.Tool to null),
        )
        assertTrue(ChatToolKind.knownCases.all { it in table })
        for ((kind, expected) in table) {
            val look = ThreadStepLook.of(kind)
            assertEquals("$kind", expected, look.icon to look.verb)
        }
        assertEquals(ThreadStepLook(ThreadIcon.NoteAdd, R.string.thread_step_created), ThreadStepLook.of(ChatToolKind.Edit, newFile = true))
        assertEquals(ThreadStepLook(ThreadIcon.Edit, R.string.thread_step_editing), ThreadStepLook.of(ChatToolKind.Edit, running = true))
        assertEquals(ThreadStepLook(ThreadIcon.Terminal, R.string.thread_step_running), ThreadStepLook.of(ChatToolKind.Execute, running = true))
    }

    // --- Groups -----------------------------------------------------------------------------------------

    private fun read(id: String, line: Long? = null) =
        call(id, ChatToolKind.Read, locations = listOf(ToolLocation("src/$id.ts", line)))

    private fun search(id: String, pattern: String) =
        call(id, ChatToolKind.Search, input = mapOf("pattern" to KoeValue.Str(pattern)), detail = ToolDetail(primaryInfo = pattern, resultInfo = "6"))

    @Test
    fun oneReadIsAGroupOfOne() {
        val row = ThreadGroupRow.of(ChatThreadStep.Group(listOf(read("r1", 12))))
        assertEquals(ThreadText.Plural(R.plurals.thread_group_read, 1), row.title)
        assertNull(row.detail)
        assertEquals(ThreadIcon.Description, row.icon)
        assertEquals(listOf(ThreadGroupRow.Entry("r1", false, "src/r1.ts", ThreadText.Res(R.string.thread_line, listOf(12)), ThreadFile("src/r1.ts", 12))), row.entries)
        assertTrue(row.opens)
        assertFalse(row.opensByDefault)
    }

    @Test
    fun threeReadsAndOneSearch() {
        val row = ThreadGroupRow.of(ChatThreadStep.Group(listOf(read("r1"), search("s1", "buscarRecetas"), read("r2"), read("r3"))))
        assertEquals(ThreadText.Plural(R.plurals.thread_group_read, 3), row.title)
        assertEquals(ThreadText.Res(R.string.thread_group_and_searched_query, listOf("buscarRecetas")), row.detail)
        assertEquals(4, row.entries.size)
        assertEquals(ThreadGroupRow.Entry("s1", true, "buscarRecetas", ThreadText.Plain("6")), row.entries[1])
        assertNull(row.entries[0].detail)
    }

    @Test
    fun searchCountsAndQueriesInGroupHeadings() {
        val first = search("s1", "a")
        val both = listOf(first, search("s2", "b"))
        val cases = listOf(
            listOf(first) to ThreadText.Res(R.string.thread_group_searched_query, listOf("a")),
            both to ThreadText.Plural(R.plurals.thread_group_searched_times, 2),
        )
        for ((calls, title) in cases) {
            val row = ThreadGroupRow.of(ChatThreadStep.Group(calls))
            assertEquals(title, row.title)
            assertEquals(ThreadIcon.Search, row.icon)
            assertNull(row.detail)
        }
        val mixed = ThreadGroupRow.of(ChatThreadStep.Group(listOf(read("r1")) + both))
        assertEquals(ThreadText.Plural(R.plurals.thread_group_and_searched_times, 2), mixed.detail)
    }

    // --- Edits ------------------------------------------------------------------------------------------

    @Test
    fun anEditWithItsDiff() {
        val row = ThreadEditRow.of(tool(call("e1", ChatToolKind.Edit, diff = diff()), opens = true))
        assertEquals(ThreadStepLook(ThreadIcon.Edit, R.string.thread_step_edited, "e1"), row.look)
        assertEquals("a.ts", row.name)
        assertEquals(2, row.additions)
        assertEquals(1, row.deletions)
        assertEquals(ThreadFile("src/a.ts"), row.file)
        assertNull(row.truncatedNotice)
        assertTrue(row.opens)
        assertTrue(row.opensByDefault)
        assertEquals(ThreadStepState.Succeeded, row.state)
    }

    @Test
    fun anEditWithoutDiffHasNoCountsAndDoesNotOpen() {
        val row = ThreadEditRow.of(tool(call("e1", ChatToolKind.Edit, locations = listOf(ToolLocation("src/b.ts")))))
        assertEquals("b.ts", row.name)
        assertNull(row.additions)
        assertNull(row.deletions)
        assertFalse(row.opens)
        assertFalse(row.opensByDefault)
    }

    @Test
    fun aNewFileSaysCreated() {
        val row = ThreadEditRow.of(tool(call("e1", ChatToolKind.Edit, diff = diff(new = true))))
        assertEquals(ThreadStepLook(ThreadIcon.NoteAdd, R.string.thread_step_created, "e1"), row.look)
        assertFalse("an edit starts closed", row.opensByDefault)
        assertTrue(row.opens)
    }

    @Test
    fun anEditInCourseSaysEditingAndDoesNotOpen() {
        val row = ThreadEditRow.of(tool(call("e1", ChatToolKind.Edit, state = ChatToolState.Running, diff = diff()), opens = false))
        assertEquals(R.string.thread_step_editing, row.look.verb)
        assertEquals(ThreadStepState.Running, row.state)
        assertFalse(row.opens)
        assertNull("no counts while in course", row.additions)
        assertNull(row.deletions)
    }

    @Test
    fun countsAreWrittenAsApplesAre() {
        assertEquals(ThreadCounts(18, null), ThreadCounts.of(18, 0))
        assertEquals(ThreadCounts(9, 3), ThreadCounts.of(9, 3))
        assertEquals(ThreadCounts(null, 3), ThreadCounts.of(0, 3))
        assertEquals(ThreadCounts(0, null), ThreadCounts.of(0, 0))
    }

    @Test
    fun onlyACutDiffHasANotice() {
        for (cut in listOf(null, false, true)) {
            val row = ThreadEditRow.of(tool(call("e1", ChatToolKind.Edit, diff = diff(truncated = cut))))
            assertEquals(if (cut == true) ThreadText.Res(R.string.thread_diff_truncated) else null, row.truncatedNotice)
        }
    }

    @Test
    fun anAbsolutePathHasNoOpenInFiles() {
        for (path in listOf("/etc/hosts", "~/x", "C:\\x\\y.txt", "D:/a")) {
            val row = ThreadEditRow.of(tool(call("e1", ChatToolKind.Edit, diff = diff(path))))
            assertNull(path, row.file)
        }
    }

    // --- Commands ---------------------------------------------------------------------------------------

    private fun command(output: ToolOutput?, state: ChatToolState = ChatToolState.Succeeded, opens: Boolean = output != null && state == ChatToolState.Failed) =
        ThreadCommandRow.of(
            tool(call("x1", ChatToolKind.Execute, state = state, input = mapOf("command" to KoeValue.Str("npm test")), output = output, durationMs = 8000), opens),
        )

    @Test
    fun aCommandThatExitedWithZero() {
        val row = command(ToolOutput("ok\n", truncated = false, exitCode = 0))
        assertEquals(ThreadStepLook(ThreadIcon.Terminal, R.string.thread_step_ran, "x1"), row.look)
        assertEquals("npm test", row.command)
        assertEquals("$ npm test", row.prompt)
        assertNull(tool(call("done", durationMs = 8000)).runningSince())
        assertNull(row.failure)
        assertNull(row.lastLines)
        assertTrue(row.opens)
        assertFalse("a command that succeeded starts closed", row.opensByDefault)
    }

    @Test
    fun aCommandThatExitedWithTwoIsRedAndOpen() {
        val row = command(ToolOutput("fail", truncated = false, exitCode = 2), state = ChatToolState.Failed)
        assertEquals(ThreadText.Res(R.string.thread_exit_code, listOf(2)), row.failure)
        assertEquals(ThreadStepState.Failed, row.state)
        assertTrue(row.opensByDefault)
    }

    @Test
    fun failuresWithoutOutputStayClosedAndPreferTheSignal() {
        val generic = ThreadText.Res(R.string.tool_failed)
        val cases = listOf(
            ToolOutput("", truncated = false, exitCode = 137, signal = "SIGKILL") to ThreadText.Res(R.string.thread_exit_signal, listOf("SIGKILL")),
            ToolOutput("", truncated = false, exitCode = 0) to generic,
            ToolOutput(" ", truncated = false) to generic,
            null to generic,
        )
        for ((output, failure) in cases) {
            val row = command(output, ChatToolState.Failed)
            assertEquals(output.toString(), failure, row.failure)
            assertFalse(row.opens)
        }
    }

    @Test
    fun successfulCommandsOnlyOpenWithOutputAndMarkTruncation() {
        val cases = listOf(
            null to null,
            ToolOutput("done", truncated = false) to null,
            ToolOutput("a\nb\nc", truncated = true, exitCode = 0) to ThreadText.Plural(R.plurals.thread_output_last_lines, 3),
        )
        for ((output, notice) in cases) {
            val row = command(output)
            assertNull(row.failure)
            assertEquals(output != null, row.opens)
            assertFalse(row.opensByDefault)
            assertEquals(output.toString(), notice, row.lastLines)
        }
    }

    @Test
    fun commandDetailFollowsHeaderLayout() {
        val row = command(null)
        assertFalse(row.needsPrompt(clipped = false, titleOnly = false))
        assertTrue(row.needsPrompt(clipped = true, titleOnly = false))
        assertTrue(row.needsPrompt(clipped = false, titleOnly = true))
        assertTrue(row.copy(command = "pwd\nls").needsPrompt(clipped = false, titleOnly = false))
    }

    @Test
    fun aRunningCommandSaysRunningWithoutDuration() {
        val row = command(null, state = ChatToolState.Running)
        assertEquals(R.string.thread_step_running, row.look.verb)
        val start = requireNotNull(tool(call("x", state = ChatToolState.Running, ts = 100)).runningSince())
        assertNull(ThreadFormat.stepDuration(start, 10099))
        assertEquals("10 s", ThreadFormat.stepDuration(start, 10100))
        assertEquals("11 s", ThreadFormat.stepDuration(start, 11100))
        assertEquals(ThreadStepState.Running, row.state)
        assertFalse(row.opens)
    }

    // --- Other steps ------------------------------------------------------------------------------------

    @Test
    fun aCallWithoutKindKeepsTodaysIconAndText() {
        val bare = ThreadToolRow.of(tool(call("t1", name = "Bash")))
        assertEquals(ThreadStepLook(ThreadIcon.Tool, null, "Bash"), bare.look)
        assertEquals("Bash", bare.title)
        assertFalse("nothing to show, nothing to open", bare.opens)
        val withDetail = ThreadToolRow.of(tool(call("t2", name = "Bash", input = mapOf("command" to KoeValue.Str("ls")))))
        assertEquals("ls", withDetail.obj)
        assertTrue("today's detail", withDetail.opens)
        val other = ThreadToolRow.of(tool(call("t3", ChatToolKind.Other, name = "mcp__x")))
        assertEquals(ThreadIcon.Tool, other.look.icon)
        assertEquals("mcp__x", other.title)
    }

    @Test
    fun everyFailedToolKeepsItsSignalAndOpensOnItsOutput() {
        for (kind in listOf(ChatToolKind.Read, ChatToolKind.Edit, ChatToolKind.Execute, ChatToolKind.Other)) {
            val result = ToolOutput("error", false, exitCode = 137, signal = "SIGKILL")
            val row = ThreadStepRow.of(tool(call("x", kind, state = ChatToolState.Failed, output = result), opens = true))
            assertEquals(ThreadText.Res(R.string.thread_exit_signal, listOf("SIGKILL")), row.failure)
            assertEquals("error", row.output)
            assertTrue(row.opens && row.opensByDefault)
        }
    }

    @Test
    fun aFailedReadIsAStepOfItsOwnThatDoesNotOpen() {
        val row = ThreadStepRow.of(tool(call("r1", ChatToolKind.Read, state = ChatToolState.Failed, locations = listOf(ToolLocation("src/x.ts")))))
        row as ThreadToolRow
        assertEquals(R.string.thread_step_read, row.look.verb)
        assertEquals("x.ts", row.obj)
        assertEquals(ThreadStepState.Failed, row.state)
        assertFalse(row.opens)
    }

    @Test
    fun anAnsweredPermissionShowsTheChosenOption() {
        val options = listOf(PermissionOption("o1", PermissionOptionKind.AllowOnce, "Permitir una vez"), PermissionOption("o2", PermissionOptionKind.RejectOnce))
        val custom = listOf(PermissionOption("c", PermissionOptionKind.Unknown("custom"), "Review"))
        assertEquals(ThreadText.Plain("Review"), ThreadPermissionAnswer.text(permission("pc", null, ChatPermissionOutcome.Allowed, custom, optionId = "c")))
        val named = permission("p1", "x1", ChatPermissionOutcome.Allowed, options, optionId = "o1")
        assertEquals(ThreadText.Res(R.string.allow), ThreadCommandRow.of(tool(call("x1", ChatToolKind.Execute), permission = named)).answer)
        val unnamed = permission("p2", "x1", ChatPermissionOutcome.Denied, options, optionId = "o2")
        assertEquals(ThreadText.Res(R.string.deny), ThreadPermissionAnswer.text(unnamed))
        assertEquals(ThreadText.Res(R.string.always), ThreadPermissionAnswer.text(permission("p3", null, ChatPermissionOutcome.AllowedAlways)))
        val alone = ThreadToolRow.answered(permission("koewire", null, ChatPermissionOutcome.Denied))
        assertEquals(ThreadStepState.Failed, alone.state)
        assertEquals(ThreadText.Res(R.string.deny), alone.answer)
    }

    // --- The plan bar -----------------------------------------------------------------------------------

    private val entries = arrayOf(
        ChatPlanEntry("Localizar", ChatPlanEntryStatus.Completed),
        ChatPlanEntry("Paginar", ChatPlanEntryStatus.InProgress, ChatPlanEntryPriority.High),
        ChatPlanEntry("Probar", ChatPlanEntryStatus.Pending),
    )

    @Test
    fun thePlanBarShowsTheLastTurnsPlanWhileItWorks() {
        val bar = ThreadPlanBar.of(listOf(user("u1"), plan("plan-1", *entries)), working = true)!!
        assertEquals(1, bar.done)
        assertEquals(3, bar.total)
        assertEquals(ThreadText.Res(R.string.thread_plan_progress, listOf(1, 3)), bar.progress)
        assertEquals("Paginar", bar.current)
        assertEquals(ThreadText.Res(R.string.thread_plan_high_priority), bar.entries[1].priority)
        assertEquals(ThreadPlanBar.Entry.State.Done, bar.entries[0].state)
        assertEquals(ThreadText.Res(R.string.pending), bar.entries[2].stateLabel)
        assertEquals(1f / 3, bar.fraction, 0.001f)
    }

    @Test
    fun aNewRevisionChangesItInPlace() {
        val first = plan("plan-1", *entries)
        val second = plan("plan-1", ChatPlanEntry("Localizar", ChatPlanEntryStatus.Completed), ChatPlanEntry("Paginar", ChatPlanEntryStatus.Completed), rev = 2)
        // The chat keeps one entry per id: the newest revision replaces it.
        val bar = ThreadPlanBar.of(listOf(user("u1"), second), working = true)!!
        assertEquals("plan-1", bar.id)
        assertEquals(2, bar.done)
        assertNull(bar.current)
        assertEquals(first.id, bar.id)
    }

    @Test
    fun anotherTurnsPlanIsNotShown() {
        assertNull(ThreadPlanBar.of(listOf(user("u1"), plan("plan-1", *entries), user("u2")), working = true))
    }

    @Test
    fun anUnknownStatusIsPendingWithItsOwnLabel() {
        val bar = ThreadPlanBar.of(listOf(plan("p", ChatPlanEntry("x", ChatPlanEntryStatus.of("blocked")))), working = true)!!
        assertEquals(ThreadPlanBar.Entry.State.Pending, bar.entries.single().state)
        assertEquals(ThreadText.Plain("blocked"), bar.entries.single().stateLabel)
    }

    @Test
    fun anEmptyPlan() {
        val bar = ThreadPlanBar.of(listOf(plan("p")), working = true)!!
        assertEquals(0, bar.total)
        assertEquals(0f, bar.fraction)
    }

    @Test
    fun aFinishedTurnHasNoBar() {
        assertNull(ThreadPlanBar.of(listOf(user("u1"), plan("plan-1", *entries)), working = false))
    }

    @Test
    fun theBarStaysWhileAPermissionWaits() {
        val chat = listOf(user("u1"), plan("plan-1", *entries), call("x1", ChatToolKind.Execute, state = ChatToolState.Running), permission("perm-x1", "x1"))
        assertNotNull(ThreadPlanBar.of(chat, working = true))
    }

    // --- Turn ---------------------------------------------------------------------------

    @Test
    fun theLineOfAFinishedTurn() {
        val meta = ChatThreadBlock.Meta("meta-u1", start = 0, end = 241_000, steps = 9, working = false)
        val times = mapOf(0L to "9:33", 241_000L to "9:37")
        val line = ThreadTurnLine.of(meta, now = 999_999, time = { times.getValue(it) })
        assertFalse(line.working)
        assertEquals(ThreadText.Plural(R.plurals.thread_turn_meta, 9, listOf("9:33–9:37", "4 min", 9)), line.text)
        val short = ThreadTurnLine.of(meta.copy(end = 5_000, steps = 1), now = 0, time = { "9:33" })
        assertEquals(ThreadText.Plural(R.plurals.thread_turn_meta, 1, listOf("9:33", "5 s", 1)), short.text)
    }

    @Test
    fun theWorkingLineCountsFromTheTurnsStart() {
        val meta = ChatThreadBlock.Meta("meta-u1", start = 10_000, end = 10_000, steps = 0, working = true)
        assertEquals(ThreadTurnLine("meta-u1", true, ThreadText.Res(R.string.thread_working, listOf("1 min 4 s"))), ThreadTurnLine.of(meta, now = 74_000))
        assertEquals(ThreadText.Res(R.string.thread_thinking, listOf("1 min 4 s")), ThreadTurnLine.of(meta.copy(thinking = true), now = 74_000).text)
        assertEquals(ThreadText.Res(R.string.thread_working, listOf("1 s")), ThreadTurnLine.of(meta, now = 10_000).text)
    }

    @Test
    fun durationsAndRangesAreWrittenAsApplesAre() {
        // The same entries as the Apple apps' testDurations and the desktop's «the formats».
        val durations = listOf(
            Triple(400L, false, "<1 s"),
            Triple(6_000L, false, "6 s"),
            Triple(64_000L, false, "1 min 4 s"),
            Triple(120_000L, false, "2 min"),
            Triple(3_600_000L, false, "1 h"),
            Triple(3_720_000L, false, "1 h 2 min"),
            Triple(260_000L, true, "4 min"),
            Triple(45_000L, true, "45 s"),
            Triple(90_000L, true, "2 min"),
        )
        for ((milliseconds, rounded, shown) in durations) {
            assertEquals("$milliseconds ms", shown, ThreadFormat.duration(milliseconds, rounded))
        }
        assertEquals("9:33–9:37", ThreadFormat.range(1, 2) { if (it == 1L) "9:33" else "9:37" })
        assertEquals("9:33", ThreadFormat.range(1, 2) { "9:33" })
        assertEquals("notes.txt", ThreadFormat.fileName("D:\\proyectos\\notes.txt"))
        assertEquals(R.string.show_details, ThreadFormat.disclosureLabel(open = false))
        assertEquals(R.string.hide_details, ThreadFormat.disclosureLabel(open = true))
    }

    // --- The delivery mark ---------------------------------------------------------------------------

    @Test
    fun theMarkSaysSomethingOnlyWhenThereIsSomethingToSay() {
        val table = listOf(
            Triple(ChatEntry.Delivery.Sending, true, null),
            Triple(ChatEntry.Delivery.Sending, false, ThreadDeliveryMark.Queued),
            Triple(ChatEntry.Delivery.Received, true, null),
            Triple(ChatEntry.Delivery.Received, false, null),
            Triple(ChatEntry.Delivery.Delivered, true, null),
            Triple(ChatEntry.Delivery.Delivered, false, null),
            Triple(ChatEntry.Delivery.Failed, true, ThreadDeliveryMark.NotSent),
            Triple(ChatEntry.Delivery.Failed, false, ThreadDeliveryMark.NotSent),
            Triple(ChatEntry.Delivery.Discarded, true, ThreadDeliveryMark.Cancelled),
            Triple(ChatEntry.Delivery.Discarded, false, ThreadDeliveryMark.Cancelled),
        )
        assertEquals(ChatEntry.Delivery.entries.size * 2, table.size)
        for ((delivery, online, mark) in table) assertEquals("$delivery online=$online", mark, ThreadDeliveryMark.of(delivery, online))
        assertEquals(R.string.message_queued, ThreadDeliveryMark.Queued.text)
        assertEquals(R.string.retry, ThreadDeliveryMark.NotSent.retry)
        assertTrue(ThreadDeliveryMark.NotSent.failure)
        assertNull(ThreadDeliveryMark.Cancelled.retry)
    }

    // --- The permission card --------------------------------------------------------------------------

    @Test
    fun anACPAgentsNamedOptions() {
        val buttons = ThreadPermissionButton.of(
            listOf(
                PermissionOption("allow", PermissionOptionKind.AllowOnce, "Permitir una vez"),
                PermissionOption("always", PermissionOptionKind.AllowAlways, "Permitir siempre npm"),
                PermissionOption("reject", PermissionOptionKind.RejectOnce, "Rechazar"),
            ),
        )
        assertEquals(listOf("Permitir una vez", "Permitir siempre npm", "Rechazar"), buttons.map { (it.title as ThreadText.Plain).text })
        assertEquals(listOf(true, false, false), buttons.map { it.primary })
        assertEquals(listOf(false, false, true), buttons.map { it.reject })
        assertEquals(listOf("allow", "always", "reject"), buttons.map { it.option.optionId })
    }

    @Test
    fun unnamedOptionsAreNamedByKind() {
        val buttons = ThreadPermissionButton.of(
            listOf(
                PermissionOption("allow_once", PermissionOptionKind.AllowOnce),
                PermissionOption("allow_always", PermissionOptionKind.AllowAlways),
                PermissionOption("reject_once", PermissionOptionKind.RejectOnce),
                PermissionOption("mystery", PermissionOptionKind.of("mystery")),
            ),
        )
        assertEquals(
            listOf(ThreadText.Res(R.string.allow), ThreadText.Res(R.string.always), ThreadText.Res(R.string.deny)),
            buttons.map { it.title },
        )
    }

    @Test
    fun whatEachButtonSends() {
        val buttons = ThreadPermissionButton.of(
            listOf(
                PermissionOption("a", PermissionOptionKind.AllowOnce),
                PermissionOption("b", PermissionOptionKind.AllowAlways),
                PermissionOption("c", PermissionOptionKind.RejectOnce),
                PermissionOption("d", PermissionOptionKind.RejectAlways, "Nunca"),
            ),
        )
        assertEquals(
            listOf(PermissionAnswerParamsDecision.Allow, PermissionAnswerParamsDecision.AllowAlways, PermissionAnswerParamsDecision.Deny, PermissionAnswerParamsDecision.Deny),
            buttons.map { it.decision.wire },
        )
        assertEquals(listOf("a", "b", "c", "d"), buttons.map { it.option.optionId })
    }

    @Test
    fun thePromptsTitleByTheCallsKind() {
        val pending = permission("perm-x1", "x1")
        val run = ThreadPermissionPrompt.of(ChatThreadBlock.Permission(pending, call("x1", ChatToolKind.Execute, input = mapOf("command" to KoeValue.Str("npm install")))))
        assertEquals(ThreadText.Res(R.string.thread_permission_run_command), run.title)
        assertEquals("npm install", run.command)
        val edit = ThreadPermissionPrompt.of(ChatThreadBlock.Permission(pending, call("x1", ChatToolKind.Edit, diff = diff())))
        assertEquals(ThreadText.Res(R.string.thread_permission_edit_file), edit.title)
        assertNotNull(edit.diff)
        assertNull(edit.truncatedNotice)
        val cut = ThreadPermissionPrompt.of(ChatThreadBlock.Permission(pending, call("x1", ChatToolKind.Edit, diff = diff().copy(truncated = true))))
        assertEquals(ThreadText.Res(R.string.thread_diff_truncated), cut.truncatedNotice)
        val create = ThreadPermissionPrompt.of(ChatThreadBlock.Permission(pending, call("x1", ChatToolKind.Edit, diff = diff(new = true))))
        assertEquals(ThreadText.Res(R.string.thread_permission_create_file), create.title)
        val other = ThreadPermissionPrompt.of(ChatThreadBlock.Permission(pending, null))
        assertEquals(ThreadText.Res(R.string.permission_required), other.title)
        assertEquals("Bash", other.tool)
        assertEquals(Text(code = "permission", text = "msg"), other.message)
    }
}
