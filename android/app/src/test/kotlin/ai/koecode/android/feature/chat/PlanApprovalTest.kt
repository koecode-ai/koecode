// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.agents.AgentFixtures
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.PermissionMode
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionKind
import ai.koecode.koewire.SessionStatus
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PlanApprovalTest {

    /** A Codex session in `plan` that can switch modes, idle: the card's case. */
    private fun codex(
        mode: PermissionMode? = PermissionMode.Plan,
        capabilities: List<ProviderCapability>? = listOf(ProviderCapability.PermissionModeSwitch, ProviderCapability.AskUserQuestion),
        activity: SessionActivity = SessionActivity.Idle,
        status: SessionStatus = SessionStatus.Running,
        awaitingSince: Long? = 20,
    ): Session = TestFixtures.session("s", status = status, activity = activity, awaitingSince = awaitingSince)
        .copy(provider = AgentProvider.Codex, permissionMode = mode, providerCapabilities = capabilities)

    private val prompt = ChatEntry.User("u1", "s", 1, 10, "Plan the refactor", voice = false, delivery = ChatEntry.Delivery.Delivered, deviceName = null)
    private val answer = ChatEntry.Assistant("m1", "s", 2, 11, "Here is the plan: …")

    /** The prompt, then the agent's plan. */
    private val answered = SessionChat().upsert(prompt).upsert(answer).copy(loaded = true)

    private fun engine(
        session: Session = codex(),
        chat: SessionChat = answered,
        status: EngineStatus = EngineStatus.Connected,
    ) = TestFixtures.engine("e1", status = status, sessions = listOf(session), chats = mapOf("s" to chat))

    @Test
    fun `an idle session in plan that answered and can switch shows the card`() {
        val card = PlanApproval.card(engine(), codex(), answered)
        assertEquals(PlanCard(mode = PermissionMode.Default, canApprove = true), card)
        // Its answer read (no longer awaiting a reply): still idle, still shown.
        assertNotNull(PlanApproval.card(engine(), codex(awaitingSince = null), answered))
    }

    @Test
    fun `each condition hides the card`() {
        val e = engine()
        // Not in plan, or no mode published.
        assertNull(PlanApproval.card(e, codex(mode = PermissionMode.AutoMode), answered))
        assertNull(PlanApproval.card(e, codex(mode = null), answered))
        // The agent cannot switch with the session open, or publishes no capabilities.
        assertNull(PlanApproval.card(e, codex(capabilities = listOf(ProviderCapability.AskUserQuestion)), answered))
        assertNull(PlanApproval.card(e, codex(capabilities = null), answered))
        // Not idle: working, compacting, waiting on a permission, starting, stopped.
        assertNull(PlanApproval.card(e, codex(activity = SessionActivity.Working), answered))
        assertNull(PlanApproval.card(e, codex(activity = SessionActivity.Compacting), answered))
        assertNull(PlanApproval.card(e, codex(activity = SessionActivity.WaitingPermission).copy(pendingPermission = TestFixtures.permission()), answered))
        assertNull(PlanApproval.card(e, codex(status = SessionStatus.Starting), answered))
        assertNull(PlanApproval.card(e, codex(status = SessionStatus.Stopped, awaitingSince = null), answered))
        // Not answered yet: an empty chat, or a newer prompt after the plan.
        assertNull(PlanApproval.card(e, codex(), SessionChat(loaded = true)))
        assertNull(PlanApproval.card(e, codex(), SessionChat().upsert(prompt).copy(loaded = true)))
        val again = prompt.copy(id = "u2", rev = 3, ts = 12, text = "One more thing")
        assertNull(PlanApproval.card(e, codex(), answered.upsert(again)))
        // A shell, or Koe's session.
        assertNull(PlanApproval.card(e, codex().copy(kind = SessionKind.Shell), answered))
        assertNull(PlanApproval.card(e, TestFixtures.koeSession("s").copy(provider = AgentProvider.Codex, permissionMode = PermissionMode.Plan, providerCapabilities = listOf(ProviderCapability.PermissionModeSwitch)), answered))
    }

    @Test
    fun `Claude Code keeps its own approval, also when it says it can switch`() {
        val claude = codex().copy(provider = AgentProvider.ClaudeCode)
        assertNull(PlanApproval.card(engine(claude), claude, answered))
    }

    @Test
    fun `with the engine away the card stays, its button disabled`() {
        val card = PlanApproval.card(engine(status = EngineStatus.Reconnecting), codex(), answered)
        assertEquals(false, card?.canApprove)
    }

    @Test
    fun `the target mode is the agent's default unless it is plan, then default`() {
        assertEquals(PermissionMode.AutoMode, PlanApproval.targetMode(PermissionMode.AutoMode))
        assertEquals(PermissionMode.AcceptEdits, PlanApproval.targetMode(PermissionMode.AcceptEdits))
        assertEquals(PermissionMode.Default, PlanApproval.targetMode(PermissionMode.Plan))
        assertEquals(PermissionMode.Default, PlanApproval.targetMode(null))
        // By the session's agent in the catalogue: Codex's default is Auto; an agent not in it, or no catalogue, default.
        val catalog = listOf(AgentFixtures.claude, AgentFixtures.codex, AgentFixtures.opencode)
        assertEquals(PermissionMode.AutoMode, PlanApproval.targetMode(codex(), catalog))
        assertEquals(PermissionMode.Default, PlanApproval.targetMode(codex(), null))
        val acp = codex().copy(provider = AgentProvider.Acp, agent = "gemini")
        assertEquals(PermissionMode.Default, PlanApproval.targetMode(acp, catalog))
        val planner = AgentFixtures.agent("gemini", "Gemini CLI", defaultMode = PermissionMode.Plan)
        assertEquals(PermissionMode.Default, PlanApproval.targetMode(acp, listOf(planner)))
    }

    @Test
    fun `the chat page carries the card, and not while its approval is on its way`() {
        val client = ClientState(listOf(engine()))
        val ref = SessionRef("e1", "s")
        assertTrue(ChatPageModel.of(client, ref)?.plan != null)
        assertNull(ChatPageModel.of(client, ref, approving = true)?.plan)
    }
}
