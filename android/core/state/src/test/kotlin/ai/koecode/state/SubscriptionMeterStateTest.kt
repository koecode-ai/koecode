// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.AgentsSubscriptionUsageChanged
import ai.koecode.koewire.AgentsSubscriptionUsageParams
import ai.koecode.koewire.AgentsSubscriptionUsageResult
import ai.koecode.koewire.AgentsSubscriptionWarning
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.SubscriptionAccount
import ai.koecode.koewire.SubscriptionUsage
import ai.koecode.koewire.SubscriptionWarning
import ai.koecode.koewire.Text
import ai.koecode.koewire.UsageWindow
import ai.koecode.state.agents.SubscriptionUsageRef
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/**
 * The subscription meter in the state: loaded by `agents.subscription_usage`, kept by
 * `agents.subscription_usage_changed`, and the last `agents.subscription_warning` per agent.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class SubscriptionMeterStateTest {
    private fun window(id: String, percent: Long?, resetsAt: Long? = 1_000) = UsageWindow(
        id = id,
        label = Text(code = "usage_window_five_hour", args = emptyMap<String, KoeValue>(), text = "5 h"),
        usedPercent = percent,
        resetsAt = resetsAt,
        reportedAt = 1,
    )

    private fun warning(agent: String, window: UsageWindow) = SubscriptionWarning(
        agentId = agent,
        window = window,
        message = Text(code = "subscription_usage_warning", args = emptyMap<String, KoeValue>(), text = "Codex has used 91%"),
    )

    @Test
    fun `a load holds the agents with windows, replacing the ones held`() {
        val empty = EngineState("e1")
        assertNull(empty.subscription)
        val loaded = SubscriptionUsageRef.applyTo(
            empty,
            AgentsSubscriptionUsageResult(
                listOf(SubscriptionUsage("codex", listOf(window("primary", 45), window("secondary", 12))), SubscriptionUsage("acp", emptyList())),
            ),
            asOfSeq = 0,
        )
        assertEquals(listOf("primary", "secondary"), loaded.subscription?.windows("codex")?.map { it.id })
        assertFalse("acp" in loaded.subscription!!.agents, "an agent without windows is not held")

        val reloaded = SubscriptionUsageRef.applyTo(loaded, AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("claude_code", listOf(window("five_hour", 3))))), 0)
        assertEquals(setOf("claude_code"), reloaded.subscription?.agents?.keys)
        assertEquals(emptyList(), reloaded.subscription?.windows("codex"))
    }

    @Test
    fun `a change replaces its agent's windows and empty windows take the agent away`() {
        val loaded = SubscriptionUsageRef.applyTo(EngineState("e1"), AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("codex", listOf(window("primary", 45))))), 0)
        val changed = loaded.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("codex", listOf(window("primary", 60))))))
        assertEquals(60L, changed.subscription?.windows("codex")?.single()?.usedPercent)

        val other = changed.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("claude_code", listOf(window("five_hour", 5))))))
        assertEquals(setOf("codex", "claude_code"), other.subscription?.agents?.keys)

        val reset = other.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("codex", emptyList()))))
        assertEquals(setOf("claude_code"), reset.subscription?.agents?.keys)
    }

    @Test
    fun `the last warning per agent is kept, survives a load and applies while its window's period is published`() {
        val near = window("primary", 91, resetsAt = 5_000)
        val warned = EngineState("e1").reduce(KoeWire.event(AgentsSubscriptionWarning(warning("codex", near))))
        assertEquals(near, warned.subscription?.warnings?.get("codex")?.window)
        assertNull(warned.subscription?.warningFor("codex"), "no window published yet")

        val loaded = SubscriptionUsageRef.applyTo(warned, AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("codex", listOf(near.copy(usedPercent = 93))))), 0)
        assertEquals(near, loaded.subscription?.warningFor("codex")?.window, "same window and period: it still applies")

        val later = window("secondary", 95, resetsAt = 9_000)
        val replaced = loaded.reduce(KoeWire.event(AgentsSubscriptionWarning(warning("codex", later))))
        assertEquals("secondary", replaced.subscription?.warnings?.get("codex")?.window?.id, "only the last one per agent")

        val newPeriod = loaded.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("codex", listOf(near.copy(usedPercent = 2, resetsAt = 23_000))))))
        assertNull(newPeriod.subscription?.warningFor("codex"), "the window reset: its warning no longer applies")
    }

    @Test
    fun `an entry keeps the account and when it was checked, and another account replaces it whole`() {
        val work = SubscriptionAccount(id = "acc-1/org-1", label = "Acme")
        val loaded = SubscriptionUsageRef.applyTo(
            EngineState("e1"),
            AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("claude_code", listOf(window("five_hour", 40)), account = work, checkedAt = 7_000))),
            asOfSeq = 0,
        )
        assertEquals(work, loaded.subscription?.of("claude_code")?.account)
        assertEquals(7_000L, loaded.subscription?.of("claude_code")?.checkedAt)

        val personal = SubscriptionAccount(id = "acc-2", label = "someone@example.com")
        val switched = loaded.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("claude_code", listOf(window("seven_day", 3)), account = personal))))
        val entry = switched.subscription?.of("claude_code")
        assertEquals(personal, entry?.account)
        assertNull(entry?.checkedAt, "the new account was not asked yet")
        assertEquals(listOf("seven_day"), entry?.windows?.map { it.id }, "only the new account's windows")
    }

    @Test
    fun `the old account's warning never shows on the new account's window of the same period`() {
        val near = window("five_hour", 95, resetsAt = 5_000)
        val first = SubscriptionAccount(id = "acc-1")
        val second = SubscriptionAccount(id = "acc-2")
        val warned = SubscriptionUsageRef.applyTo(EngineState("e1"), AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("claude_code", listOf(near), account = first))), 0)
            .reduce(KoeWire.event(AgentsSubscriptionWarning(warning("claude_code", near))))
        assertEquals(near, warned.subscription?.warningFor("claude_code")?.window)

        // The engine on a /login with another account: the agent with no window, then the new account's.
        val cleared = warned.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("claude_code", emptyList()))))
        val next = cleared.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("claude_code", listOf(near.copy(usedPercent = 4)), account = second))))
        assertNull(next.subscription?.warningFor("claude_code"), "same window and reset, another account")

        // Only the new account's figures, with no empty publication seen in between (a reconnection's load).
        val reloaded = SubscriptionUsageRef.applyTo(warned, AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("claude_code", listOf(near.copy(usedPercent = 4)), account = second))), 0)
        assertNull(reloaded.subscription?.warningFor("claude_code"))
        val changed = warned.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("claude_code", listOf(near.copy(usedPercent = 4)), account = second))))
        assertNull(changed.subscription?.warningFor("claude_code"))

        val same = warned.reduce(KoeWire.event(AgentsSubscriptionUsageChanged(SubscriptionUsage("claude_code", listOf(near.copy(usedPercent = 97)), account = first))))
        assertEquals(near, same.subscription?.warningFor("claude_code")?.window, "the same account keeps it")
    }

    @Test
    fun `a connection loads the meter without asking the agents, and opening it asks them`() = runTest {
        val host = FakeHost("engine-1").apply {
            subscriptionUsage = AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("codex", listOf(window("primary", 45)), checkedAt = 1_000)))
        }
        val r = storeRig(host, connect = false)
        r.link.connect()
        runCurrent()
        val load = r.host.calls(RpcMethods.AgentsSubscriptionUsage.name).single().params(RpcMethods.AgentsSubscriptionUsage)
        assertEquals(AgentsSubscriptionUsageParams(), load, "a connection only reads the figures the engine has")

        r.host.calls.clear()
        r.host.subscriptionUsage = AgentsSubscriptionUsageResult(listOf(SubscriptionUsage("codex", listOf(window("primary", 50)), checkedAt = 2_000)))
        assertEquals(ActionResult.Done(Unit), r.dispatcher.refreshSubscriptionUsage("engine-1"))
        val refresh = r.host.calls(RpcMethods.AgentsSubscriptionUsage.name).single().params(RpcMethods.AgentsSubscriptionUsage)
        assertEquals(true, refresh.refresh)
        assertEquals(2_000L, r.store.state.value.subscription?.of("codex")?.checkedAt, "what the engine has now, at once")
    }
}
