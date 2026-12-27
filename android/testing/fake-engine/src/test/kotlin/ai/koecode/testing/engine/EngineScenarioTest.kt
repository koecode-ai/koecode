// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.ProtocolSession
import ai.koecode.connection.ask
import ai.koecode.connection.call
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ProjectListParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionListParams
import ai.koecode.testing.scenario.ChatThreadSessions
import ai.koecode.testing.scenario.Scenarios
import ai.koecode.testing.scenario.StoreDemo
import ai.koecode.testing.scenario.Scenarios.API
import ai.koecode.testing.scenario.Scenarios.KOECODE
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlinx.coroutines.runBlocking

class EngineScenarioTest {
    private val harnesses = mutableListOf<EngineHarness>()
    private val scenarios = mutableListOf<EngineScenario>()

    @AfterTest
    fun tearDown() {
        scenarios.forEach { it.close() }
        harnesses.forEach { it.close() }
    }

    private suspend fun playing(name: String = Scenarios.DEMO): Pair<EngineScenario, ProtocolSession> {
        val engine = FakeEngine().start()
        val scenario = EngineScenario(engine, Scenarios.named(name), pageSize = 2).also { scenarios += it }
        val harness = EngineHarness(engine).also { harnesses += it }
        harness.pairByPin()
        return scenario to harness.open()
    }

    @Test
    fun theEnglishScenariosAreTheSpanishOnesInEnglish() {
        for ((spanish, english) in listOf(Scenarios.DEMO to Scenarios.DEMO_EN, Scenarios.DEMO_2 to Scenarios.DEMO_2_EN)) {
            val es = Scenarios.named(spanish)
            val en = Scenarios.named(english)
            assertEquals(Scenarios.SPANISH, es.language)
            assertEquals(Scenarios.ENGLISH, en.language)
            // The same sessions, projects and chats: only their texts change.
            assertEquals(es.sessions.map { it.copy(path = "", fullPath = "", pendingPermission = null) }, en.sessions.map { it.copy(path = "", fullPath = "", pendingPermission = null) })
            assertEquals(es.projects.map { it.id }, en.projects.map { it.id })
            assertEquals(es.chats.mapValues { (_, items) -> items.map { it.id } }, en.chats.mapValues { (_, items) -> items.map { it.id } })
            assertTrue(en.sessions.none { "Desarrollos" in it.fullPath }, "English folders")
        }
        val koecode = Scenarios.named(Scenarios.DEMO_EN).chats.getValue(KOECODE)
        assertEquals("Fix the test in a.go", koecode.first().user?.text)
        assertEquals(API, Scenarios.named(Scenarios.DEMO_EN).sessions.first { it.pendingPermission?.tool == "Bash" }.id)
    }

    @Test
    fun theStoreScenarioIsTheSameInBothLanguages() {
        val es = Scenarios.named(Scenarios.STORE)
        val en = Scenarios.named(Scenarios.STORE_EN)
        assertEquals(Scenarios.SPANISH, es.language)
        assertEquals(Scenarios.ENGLISH, en.language)
        assertEquals(es.projects.map { it.id }, en.projects.map { it.id })
        assertEquals(es.sessions.map { it.id to it.state }, en.sessions.map { it.id to it.state })
        assertEquals(es.chats.mapValues { (_, items) -> items.map { it.id } }, en.chats.mapValues { (_, items) -> items.map { it.id } })
        assertEquals(StoreDemo.tasks(english = false).map { it.id to it.status }, StoreDemo.tasks(english = true).map { it.id to it.status })
        assertEquals(StoreDemo.files(english = false).size, StoreDemo.files(english = true).size)
    }

    @Test
    fun chatThreadPlaysEachTurnAtItsThreeMoments() = runBlocking {
        val (_, session) = playing(Scenarios.CHAT_THREAD)
        val sessions = session.call(RpcMethods.SessionList, SessionListParams()).sessions.associateBy { it.id }
        assertEquals(8, sessions.size)
        val waiting = sessions.getValue(ChatThreadSessions.ACP_PERMISSION)
        assertEquals(SessionActivity.WaitingPermission, waiting.activity)
        assertEquals(listOf("allow_once", "allow_always", "reject_once"), waiting.pendingPermission?.options?.map { it.optionId })
        assertEquals(null, sessions.getValue(ChatThreadSessions.ACP_DONE).pendingPermission)
        assertEquals(SessionActivity.Working, sessions.getValue(ChatThreadSessions.CLAUDE_WORKING).activity)

        val chats = Scenarios.named(Scenarios.CHAT_THREAD).chats
        val done = chats.getValue(ChatThreadSessions.ACP_DONE)
        val failure = chats.getValue(ChatThreadSessions.ACP_FAILURE)
        assertEquals(1L, failure.first { it.id == "x2" }.tool?.output?.exitCode?.toLong())
        val extended = chats.getValue(ChatThreadSessions.ACP_LONG)
        assertEquals(extended.sortedBy { it.ts }, extended)
        assertEquals(extended.size, extended.distinctBy { it.id }.size)
        assertEquals(2L, extended.first { it.id == "x3" }.tool?.output?.exitCode?.toLong())
        assertEquals(
            listOf(
                ChatItemKind.User, ChatItemKind.Thought, ChatItemKind.Plan, ChatItemKind.Tool, ChatItemKind.Tool, ChatItemKind.Tool,
                ChatItemKind.Tool, ChatItemKind.Assistant, ChatItemKind.Tool, ChatItemKind.Tool, ChatItemKind.Tool, ChatItemKind.Tool,
                ChatItemKind.Permission, ChatItemKind.Tool, ChatItemKind.Assistant, ChatItemKind.Files,
            ),
            done.map { it.kind },
        )
        assertEquals(done.sortedBy { it.ts }, done, "oldest first")
        assertEquals("allow_once", done.single { it.permission != null }.permission?.optionId)
        // Claude Code's options come without names, and its Bash without an exit code.
        val claude = chats.getValue(ChatThreadSessions.CLAUDE_PERMISSION)
        assertEquals(listOf(null, null, null), claude.single { it.permission != null }.permission?.options?.map { it.name })
        assertEquals(null, chats.getValue(ChatThreadSessions.CLAUDE_DONE).first { it.id == "x1" }.tool?.output?.exitCode)
        // Every hunk counts its lines: the old ones are its context and removals, the new ones its context and additions.
        for (chat in listOf(done, chats.getValue(ChatThreadSessions.CLAUDE_DONE))) {
            for (hunk in chat.mapNotNull { it.tool?.diff }.flatMap { it.hunks }) {
                fun count(marks: String) = hunk.lines.count { (it.firstOrNull() ?: ' ') in marks }.toLong()
                assertEquals(listOf(count(" -"), count(" +")), listOf(hunk.oldLines, hunk.newLines), "@${hunk.oldStart}")
            }
        }
    }

    @Test
    fun theListsAreTheScenarioAtTheEnginesSeq() = runBlocking {
        val (scenario, session) = playing()
        val (sessions, asOfSeq) = session.ask(RpcMethods.SessionList, SessionListParams())
        assertEquals(scenario.current.sessionList, sessions.sessions)
        assertEquals(listOf("koecode", "api", "web", "zsh", "docs"), sessions.sessions.map { it.name })
        assertEquals(scenario.engine.lastSeq, asOfSeq)
        assertEquals(2, session.call(RpcMethods.ProjectList, ProjectListParams()).projects.size)

        val (_, second) = playing(Scenarios.DEMO_2)
        assertEquals(listOf("backend", "infra"), second.call(RpcMethods.SessionList, SessionListParams()).sessions.map { it.name })
    }
}
