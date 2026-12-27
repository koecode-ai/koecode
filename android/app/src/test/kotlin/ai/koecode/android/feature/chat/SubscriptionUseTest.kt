// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.sessions.AgentIcon
import ai.koecode.android.feature.sessions.SessionAgent
import ai.koecode.android.text.AppStrings
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Session
import ai.koecode.koewire.SubscriptionAccount
import ai.koecode.koewire.SubscriptionUsage
import ai.koecode.koewire.SubscriptionWarning
import ai.koecode.koewire.Text
import ai.koecode.koewire.UsageWindow
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.agents.SubscriptionMeter
import java.time.Instant
import java.time.ZoneOffset
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class SubscriptionUseTest {

    private val now = Instant.parse("2026-11-20T10:00:00Z") // a Friday
    private val tonight = Instant.parse("2026-11-20T18:00:00Z").toEpochMilli()
    private val monday = Instant.parse("2026-11-23T18:00:00Z").toEpochMilli()

    private val english = SubscriptionTexts(Locale.ENGLISH, ZoneOffset.UTC, now, AppStrings.englishString) { AppStrings.english.render(it) }
    private val spanish =
        SubscriptionTexts(Locale.forLanguageTag("es-ES"), ZoneOffset.UTC, now, AppStrings.spanishString) { AppStrings.spanish.render(it) }

    private fun text(code: String, fallback: String, args: Map<String, KoeValue> = emptyMap()) = Text(code = code, args = args, text = fallback)

    private fun fiveHour(percent: Long?, resetsAt: Long? = tonight) =
        UsageWindow("primary", text("usage_window_five_hour", "5 h"), durationMins = 300, usedPercent = percent, resetsAt = resetsAt, reportedAt = 1)

    private fun weekly(percent: Long?, resetsAt: Long? = monday) =
        UsageWindow("secondary", text("usage_window_weekly", "weekly"), durationMins = 10_080, usedPercent = percent, resetsAt = resetsAt, reportedAt = 1)

    private fun warning(window: UsageWindow) = SubscriptionWarning(
        agentId = "codex",
        window = window,
        message = text("subscription_usage_warning_future", "Codex is close to its 5 h limit"),
    )

    /** Spaces as they read: the JDK's CLDR puts no-break and narrow spaces in times and percentages. */
    private fun String.plain() = replace(' ', ' ').replace(' ', ' ')

    private val codex: Session = TestFixtures.session("s").copy(provider = AgentProvider.Codex)

    private fun page(
        session: Session = codex,
        meter: SubscriptionMeter? = SubscriptionMeter().loaded(listOf(SubscriptionUsage("codex", listOf(fiveHour(45)), bindingWindow = "primary"))),
    ): ChatPageModel {
        val engine = TestFixtures.engine("e1", sessions = listOf(session))
        return ChatPageModel.of(ClientState(listOf(engine.copy(state = engine.state.copy(subscription = meter)))), SessionRef("e1", "s"))!!
    }

    private val codexAgent = SessionAgent("codex", name = "Codex", icon = AgentIcon.of("codex"))

    private fun status(windows: List<UsageWindow>, binding: String? = null, warning: SubscriptionWarning? = null) =
        SubscriptionUse.status(codexAgent, SubscriptionUsage("codex", windows, bindingWindow = binding), warning)

    @Test
    fun copilotMonthlyLimit() {
        val reset = Instant.parse("2026-12-01T00:00:00Z").toEpochMilli()
        val window = UsageWindow("monthly", text("usage_window_monthly", "monthly"), usedPercent = 37, resetsAt = reset, reportedAt = 1)
        val usage = SubscriptionUsage("copilot", listOf(window), bindingWindow = window.id)
        val session = codex.copy(provider = AgentProvider.Acp, agent = "copilot")
        val row = page(session, SubscriptionMeter().loaded(listOf(usage))).subscription!!.binding!!
        assertEquals("Monthly limit", english.label(row))
        assertEquals("Límite mensual", spanish.label(row))
        assertEquals(37L, row.usedPercent)
        assertEquals(reset, row.resetsAt)
    }

    // When it shows

    @Test
    fun `the chat shows its agent's windows`() {
        assertEquals(fiveHour(45), page().subscription?.binding)
        assertNull("nothing loaded", page(meter = null).subscription)
        assertNull("another agent's windows", page(session = codex.copy(provider = AgentProvider.ClaudeCode)).subscription)
        assertNull(
            "the agent's windows reset: none left",
            page(meter = SubscriptionMeter().loaded(listOf(SubscriptionUsage("codex", emptyList())))).subscription,
        )
    }

    @Test
    fun `the sheet lists every agent's windows, the session's agent first`() {
        val meter = SubscriptionMeter().loaded(
            listOf(
                SubscriptionUsage("opencode", listOf(weekly(12))),
                SubscriptionUsage("claude_code", listOf(fiveHour(30))),
                SubscriptionUsage("codex", listOf(fiveHour(45))),
            ),
        )
        val shown = page(meter = meter)
        assertEquals(listOf("codex", "claude_code", "opencode"), shown.subscriptions.map { it.agent.id })
        assertEquals("codex", shown.subscription?.agent?.id)
        val claude = page(session = codex.copy(provider = AgentProvider.ClaudeCode), meter = meter)
        assertEquals("claude_code", claude.subscription?.agent?.id)
        assertEquals("the others stay in the sheet", 3, claude.subscriptions.size)
    }

    @Test
    fun `an agent of the sheet is named by the engine's catalogue`() {
        val meter = SubscriptionMeter().loaded(listOf(SubscriptionUsage("my-acp", listOf(fiveHour(10)))))
        val engine = TestFixtures.engine("e1", sessions = listOf(codex))
        val catalog = listOf(CatalogAgent("my-acp", "My agent", AgentProvider.Acp, AgentOrigin.Included, installed = true, login = AgentLogin.Ok))
        val state = engine.state.copy(subscription = meter, agentCatalog = catalog)
        val page = ChatPageModel.of(ClientState(listOf(engine.copy(state = state))), SessionRef("e1", "s"))!!
        assertEquals("My agent", page.subscriptions.single().agent.name)
    }

    @Test
    fun `the indicator shows the window the engine marks as limiting, never one the app picks`() {
        val both = listOf(fiveHour(45), weekly(62))
        assertEquals("primary", status(both, binding = "primary")!!.binding?.id)
        assertNull("no mark: no window", status(both)!!.binding)
        assertNull("a mark on a window without a percentage", status(listOf(fiveHour(null), weekly(3)), binding = "primary")!!.binding)
        assertEquals(2, status(both)!!.windows.size)
        assertNull("no window", status(emptyList()))
        assertNull("no percentage and no warning: nothing true to show", status(listOf(fiveHour(null))))
        assertNotNull("a warning without percentages still shows", status(listOf(fiveHour(null)), warning = warning(fiveHour(null)))?.alert)
    }

    @Test
    fun `the indicator is amber near a limit and red when the limiting window is used up`() {
        assertEquals(SubscriptionLevel.Normal, status(listOf(fiveHour(45), weekly(62)), binding = "secondary")!!.level)
        assertEquals("any window near its limit", SubscriptionLevel.Warning, status(listOf(fiveHour(45), weekly(91)), binding = "primary")!!.level)
        assertEquals("the engine's warning", SubscriptionLevel.Warning, status(listOf(fiveHour(80)), binding = "primary", warning = warning(fiveHour(80)))!!.level)
        assertEquals(SubscriptionLevel.Exhausted, status(listOf(fiveHour(100), weekly(30)), binding = "primary")!!.level)
        assertEquals("used up but not the limiting one", SubscriptionLevel.Warning, status(listOf(fiveHour(30), weekly(100)), binding = "primary")!!.level)
    }

    // The compact format

    @Test
    fun `the indicator is the percentage and the time left until it resets`() {
        val weekly = status(listOf(weekly(36)), binding = "secondary")!!
        assertEquals("36% 3d 8h", english.compact(weekly)!!.plain())
        assertEquals("36 % 3 d 8 h", spanish.compact(weekly)!!.plain())
        val tonight = status(listOf(fiveHour(45)), binding = "primary")!!
        assertEquals("45% 8h", english.compact(tonight)!!.plain())
        assertEquals("Subscription usage: 45% 8h", english.compactDescription(tonight).plain())
        assertEquals("no reset: the percentage alone", "45%", english.compact(status(listOf(fiveHour(45, resetsAt = null)), binding = "primary")!!)!!.plain())
        assertEquals("a reset already past", "45%", english.compact(status(listOf(fiveHour(45, resetsAt = 1)), binding = "primary")!!)!!.plain())
        assertNull("no limiting window", english.compact(status(listOf(fiveHour(45)))!!))
    }

    @Test
    fun `the time left shows its two largest units, at least a minute`() {
        val at = now.toEpochMilli()
        assertEquals("3h 20m", english.timeLeft(at + (3 * 60 + 20) * 60_000L + 59_000))
        assertEquals("3 h 20 min", spanish.timeLeft(at + (3 * 60 + 20) * 60_000L))
        assertEquals("6d 7h", english.timeLeft(at + ((6 * 24 + 7) * 60 + 45) * 60_000L))
        assertEquals("no zero units", "2d", english.timeLeft(at + (2 * 24 * 60 + 5) * 60_000L))
        assertEquals("1m", english.timeLeft(at + 10_000))
        assertNull(english.timeLeft(at))
    }

    // The sheet's format

    @Test
    fun `a window in the sheet is named, with its reset and the time left`() {
        assertEquals("5 h limit", english.label(fiveHour(45)))
        assertEquals("Límite semanal", spanish.label(weekly(45)))
        assertEquals("Weekly limit", english.label(weekly(45)))
        assertEquals("Resets in 8h · 6:00 PM", english.reset(fiveHour(45))!!.plain())
        assertEquals("Se renueva en 3 d 8 h · lun, 23 nov, 18:00", spanish.reset(weekly(45))!!.plain())
        assertEquals("Resets in 3d 8h · Mon, 23 Nov, 6:00 PM", english.reset(weekly(45))!!.plain())
        assertEquals("a reset already past", "resets at 9:00 AM", english.reset(fiveHour(45, resetsAt = Instant.parse("2026-11-20T09:00:00Z").toEpochMilli()))!!.plain())
        assertNull(english.reset(fiveHour(45, resetsAt = null)))
        val far = Instant.parse("2026-12-02T18:00:00Z").toEpochMilli()
        assertEquals("resets Dec 2, 2026 at 6:00 PM", english.resets(far).plain())
    }

    // The warning rule

    @Test
    fun `the app warns by itself from 90 percent`() {
        assertNull(SubscriptionUse.alert(listOf(fiveHour(89), weekly(12)), null))
        assertEquals(SubscriptionAlert.Own(fiveHour(90)), SubscriptionUse.alert(listOf(fiveHour(90), weekly(12)), null))
        assertEquals("the most used", SubscriptionAlert.Own(weekly(97)), SubscriptionUse.alert(listOf(fiveHour(92), weekly(97)), null))
        assertNull("no percentage, no warning of its own", SubscriptionUse.alert(listOf(fiveHour(null)), null))
    }

    @Test
    fun `the engine's warning wins, also below 90 percent`() {
        val near = fiveHour(80)
        val alert = SubscriptionUse.alert(listOf(near), warning(near))
        assertEquals(SubscriptionAlert.Engine(warning(near).message), alert)
        assertEquals("the engine's text, as the engine wrote it for a code the app does not know", "Codex is close to its 5 h limit", english.alert(alert!!))
    }

    @Test
    fun `the chat's warning follows the engine's while its window's period is published`() {
        val near = fiveHour(91)
        val meter = SubscriptionMeter().warned(warning(near)).loaded(listOf(SubscriptionUsage("codex", listOf(near))))
        assertEquals(SubscriptionAlert.Engine(warning(near).message), page(meter = meter).subscription?.alert)
        val reset = meter.changed(SubscriptionUsage("codex", listOf(fiveHour(3, resetsAt = monday))))
        assertNull("a new period: the old warning is gone", page(meter = reset).subscription?.alert)
    }

    @Test
    fun `the app's own warning names the window, the percentage and the reset`() {
        assertEquals("Close to the 5 h limit: 92% used · resets at 6:00 PM", english.alert(SubscriptionAlert.Own(fiveHour(92))).plain())
        assertEquals("Cerca del límite 5 h: 92 % usado · se reinicia a las 18:00", spanish.alert(SubscriptionAlert.Own(fiveHour(92))).plain())
        assertEquals("5 h limit reached · resets at 6:00 PM", english.alert(SubscriptionAlert.Own(fiveHour(100))).plain())
        assertEquals("Límite semanal agotado · se reinicia el lunes a las 18:00", spanish.alert(SubscriptionAlert.Own(weekly(103))).plain())
    }

    @Test
    fun `the detail names the account and when the engine last asked, when it tells them`() {
        val told = SubscriptionMeter().loaded(
            listOf(SubscriptionUsage("codex", listOf(fiveHour(45)), account = SubscriptionAccount("acc-1", "Acme"), checkedAt = 1)),
        )
        assertEquals("Acme", page(meter = told).subscription?.account)
        assertEquals(1L, page(meter = told).subscription?.checkedAt)
        assertNull("not told", page().subscription?.account)
        assertNull("never asked", page().subscription?.checkedAt)
        val noLabel = SubscriptionMeter().loaded(listOf(SubscriptionUsage("codex", listOf(fiveHour(45)), account = SubscriptionAccount("acc-1"))))
        assertNull("an account without a label has nothing to show", page(meter = noLabel).subscription?.account)
    }

    @Test
    fun `checked says how long ago, and the moment after a day`() {
        val at = now.toEpochMilli()
        assertEquals("Checked just now", english.checked(at - 20_000))
        assertEquals("Checked 45 min ago", english.checked(Instant.parse("2026-11-20T09:15:00Z").toEpochMilli()))
        assertEquals("Comprobado hace 45 min", spanish.checked(Instant.parse("2026-11-20T09:15:00Z").toEpochMilli()))
        assertEquals("Checked 12 h ago", english.checked(Instant.parse("2026-11-19T21:40:00Z").toEpochMilli()))
        val older = Instant.parse("2026-11-18T09:00:00Z").toEpochMilli()
        assertEquals("Checked Wed, 18 Nov, 9:00 AM", english.checked(older).plain())
        assertEquals("Comprobado mié, 18 nov, 9:00", spanish.checked(older).plain())
    }
}
