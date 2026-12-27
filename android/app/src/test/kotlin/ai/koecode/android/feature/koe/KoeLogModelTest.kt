// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.koe

import ai.koecode.android.R
import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.text.AppStrings
import ai.koecode.koewire.AutonomyLogItem
import ai.koecode.koewire.AutonomyLogKind
import ai.koecode.koewire.AutonomyLogOutcome
import ai.koecode.koewire.DecisionStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalDate
import java.time.ZoneOffset

/** «What Koe did» in words: each kind of entry, and the days and pages. */
class KoeLogModelTest {
    private val es = AppStrings.spanishString
    private val en = AppStrings.englishString

    private fun item(
        id: String = "entry-1",
        at: Long = 0,
        kind: AutonomyLogKind,
        outcome: AutonomyLogOutcome? = null,
        sessionName: String? = null,
        projectName: String? = null,
        text: String? = null,
        reason: String? = null,
        answer: String? = null,
        status: DecisionStatus? = null,
    ) = AutonomyLogItem(
        id = id, at = at, kind = kind, outcome = outcome, sessionId = sessionName?.let { "s-$it" },
        sessionName = sessionName, projectName = projectName, text = text, reason = reason, answer = answer,
        decisionStatus = status, needsLook = false,
    )

    @Test
    fun `a message Koe sent on its own says to whom, the message and why`() {
        val sent = item(kind = AutonomyLogKind.Delegation, sessionName = "web", projectName = "KoeCode", text = "Run the tests", reason = "They were red", outcome = AutonomyLogOutcome.Verified)
        assertEquals("Koe wrote to web", logTitle(sent, en))
        assertEquals("Run the tests", logText(sent))
        assertEquals("the session is in the title, not again in the places", listOf("KoeCode"), logPlaces(sent))
        assertEquals(R.string.autonomy_log_outcome_verified, logOutcome(sent))
        assertEquals("Por qué: They were red", es(R.string.autonomy_log_reason).format(sent.reason))
    }

    @Test
    fun `a plain message of Koe keeps its delegation entry`() {
        val sent = item(kind = AutonomyLogKind.Delegation, sessionName = "web", text = "Run the tests", outcome = AutonomyLogOutcome.Verified)
        assertEquals("Koe wrote to web", logTitle(sent, en))
        assertEquals("Run the tests", logText(sent))
    }

    @Test
    fun `a context changed by a project's main session says who and where, and its change line by line`() {
        val changed = item(kind = AutonomyLogKind.ProjectContext, sessionName = "KoeCode", projectName = "Puerta")
            .copy(contextBefore = "Go engine.\nTests with go test.", contextAfter = "Go engine.\nTests with scripts/ci.sh.\nNo CGO.")
        assertEquals("KoeCode changed the context of Puerta", logTitle(changed, en))
        assertEquals("KoeCode cambió el contexto de Puerta", logTitle(changed, es))
        assertEquals("the title names both", emptyList<String>(), logPlaces(changed))
        assertEquals(
            listOf(
                ContextLine("Go engine.", ContextLine.Change.Kept),
                ContextLine("Tests with go test.", ContextLine.Change.Removed),
                ContextLine("Tests with scripts/ci.sh.", ContextLine.Change.Added),
                ContextLine("No CGO.", ContextLine.Change.Added),
            ),
            contextChange(changed),
        )
        val first = changed.copy(contextBefore = "", contextAfter = "Go engine.")
        assertEquals("a context set for the first time is all put in", listOf(ContextLine("Go engine.", ContextLine.Change.Added)), contextChange(first))
        assertEquals(listOf(ContextLine("Go engine.", ContextLine.Change.Removed)), contextChange(first.copy(contextBefore = "Go engine.", contextAfter = "")))
        assertEquals("a final newline adds no line", listOf(ContextLine("Go engine.", ContextLine.Change.Kept)), contextChange(first.copy(contextBefore = "Go engine.\n", contextAfter = "Go engine.")))
        assertNull("other kinds have no change", contextChange(item(kind = AutonomyLogKind.Wake)))
        assertEquals("a project the engine does not name", "KoeCode changed the context of a project", logTitle(changed.copy(projectName = null), en))
    }

    @Test
    fun `a change shows two kept lines around each line changed and folds the rest`() {
        val kept = { n: Int -> ContextLine("k$n", ContextLine.Change.Kept) }
        val lines = (1..6).map(kept) + ContextLine("old", ContextLine.Change.Removed) + ContextLine("new", ContextLine.Change.Added) + (7..9).map(kept)
        assertEquals(
            listOf(ContextRow.Folded(4), ContextRow.Line(kept(5)), ContextRow.Line(kept(6))) +
                listOf(ContextRow.Line(lines[6]), ContextRow.Line(lines[7]), ContextRow.Line(kept(7)), ContextRow.Line(kept(8)), ContextRow.Folded(1)),
            foldContext(lines),
        )
        assertEquals("nothing changed: all folded", listOf(ContextRow.Folded(3)), foldContext((1..3).map(kept)))
    }

    @Test
    fun `a decision the user answered shows the question as its title, and the answer`() {
        val answered = item(kind = AutonomyLogKind.Decision, text = "¿Integro el plan de la web?", answer = "Sí", status = DecisionStatus.Answered, projectName = "KoeCode", sessionName = "KoeCode")
        assertEquals("Contestaste: ¿Integro el plan de la web?", logTitle(answered, es))
        assertNull("a decision's text is its title", logText(answered))
        assertEquals("a project and a session of the same name, once", listOf("KoeCode"), logPlaces(answered))
        assertNull(logOutcome(answered))
    }

    @Test
    fun `actions, delegations and pauses read with their text and outcome`() {
        val integrated = item(kind = AutonomyLogKind.Action, outcome = AutonomyLogOutcome.Done, text = "Web")
        assertEquals("Integrated plan Web", logTitle(integrated, en))
        val started = item(kind = AutonomyLogKind.Action, outcome = AutonomyLogOutcome.Refused, text = "API")
        assertEquals("Tried to integrate plan API", logTitle(started, en))
        assertEquals(R.string.autonomy_log_outcome_refused, logOutcome(started))
        val delegation = item(kind = AutonomyLogKind.Delegation, sessionName = "api", outcome = AutonomyLogOutcome.Sent)
        assertEquals("Koe wrote to api", logTitle(delegation, en))
        assertEquals("You paused Koe", logTitle(item(kind = AutonomyLogKind.Pause).copy(paused = true), en))
        assertEquals("a kind this app does not know: its text", "something", logTitle(item(kind = AutonomyLogKind.Unknown("future"), text = "something"), en))
    }

    @Test
    fun `items group by local day, newest first, and pages join without repeats`() {
        val day1 = LocalDate.of(2026, 11, 18)
        val day2 = LocalDate.of(2026, 11, 19)
        fun at(day: LocalDate, hour: Int) = day.atTime(hour, 0).toInstant(ZoneOffset.UTC).toEpochMilli()
        val first = listOf(item("a", at(day2, 10), AutonomyLogKind.Wake), item("b", at(day2, 9), AutonomyLogKind.Wake))
        val second = listOf(item("b", at(day2, 9), AutonomyLogKind.Pause), item("c", at(day1, 23), AutonomyLogKind.Wake))
        val merged = mergeLogPages(first, second)
        assertEquals(listOf("a", "b", "c"), merged.map { it.id })
        assertEquals("the later copy wins", AutonomyLogKind.Pause, merged[1].kind)
        assertEquals(at(day1, 23), nextLogBefore(merged))
        assertNull(nextLogBefore(emptyList()))
        val days = logDays(merged, ZoneOffset.UTC)
        assertEquals(listOf(day2, day1), days.map { it.day })
        assertEquals(listOf("a", "b"), days[0].items.map { it.id })
        assertEquals("another zone moves the late item to the next day", 1, logDays(merged, ZoneOffset.ofHours(2)).size)
    }

    @Test
    fun `Koe's chat offers «What Koe did» in its menu`() {
        val koe = TestFixtures.koeSession()
        val other = TestFixtures.session("web")
        assertTrue(ProjectPlace.KoeLog.isOffered(koe))
        assertFalse("only Koe's chat", ProjectPlace.KoeLog.isOffered(other))
    }
}
