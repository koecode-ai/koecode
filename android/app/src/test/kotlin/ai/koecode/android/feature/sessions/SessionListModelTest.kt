// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import ai.koecode.android.TestFixtures
import ai.koecode.android.common.messageOneLine
import ai.koecode.android.feature.common.*
import ai.koecode.android.feature.common.blockReasonText
import ai.koecode.android.feature.processes.ProcessIconTint
import ai.koecode.android.feature.processes.ProcessSummary
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.koewire.EngineColor
import ai.koecode.koewire.PlanListResult
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanSummary
import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.ProjectImage
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionKoeFootprint
import ai.koecode.koewire.SessionRole
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import ai.koecode.state.Attention
import ai.koecode.state.ClientState
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.state.SessionBlock
import ai.koecode.state.SessionPhase
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.SessionChat
import ai.koecode.state.plans.PlanList
import ai.koecode.state.plans.PlanScopeRef
import ai.koecode.state.processes.ProcessList
import ai.koecode.state.processes.ProcessScopeRef
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SessionListModelTest {
    private fun model(vararg engines: EngineView) = SessionListModel.of(ClientState(engines.toList()))

    private fun filtered(engineId: String, vararg engines: EngineView) = SessionListModel.of(ClientState(engines.toList()), engineId)

    @Test
    fun `no engine paired is the empty state`() {
        val model = SessionListModel.of(ClientState())
        assertTrue(model.noEngines)
        assertTrue(model.engines.isEmpty())
    }

    @Test
    fun `an engine's projects in the host's order, each with its sessions, the main one first`() {
        val koecode = TestFixtures.project(TestFixtures.P1, "KoeCode").copy(mainSessionId = "main")
        val model = filtered("e1",
            TestFixtures.engine(
                "e1",
                name = "Studio",
                projects = listOf(koecode, TestFixtures.project(TestFixtures.P2, "Web")),
                sessions = listOf(
                    TestFixtures.session("b", projectId = TestFixtures.P1, sortOrder = 2),
                    TestFixtures.session("a", projectId = TestFixtures.P1, sortOrder = 1),
                    TestFixtures.session("main", projectId = TestFixtures.P1, sortOrder = 3),
                    TestFixtures.session("loose", projectId = null),
                    TestFixtures.session("koe", projectId = null).copy(role = SessionRole.Orchestrator),
                ),
            ),
            TestFixtures.engine("e2", name = "Mac", status = EngineStatus.Reconnecting, sessions = listOf(TestFixtures.session("m"))),
        )
        assertFalse(model.noEngines)
        assertEquals(listOf("Studio", "Mac"), model.engines.map { it.name })
        assertEquals("e1", model.engineId)
        assertEquals(listOf("KoeCode", "Web"), model.projects.map { it.name })
        assertEquals(listOf("main", "a", "b"), model.projects[0].sessions.map { it.name })
        assertTrue(model.projects[0].sessions[0].isMain)
        assertEquals("a project without sessions is still listed", emptyList<SessionRow>(), model.projects[1].sessions)
        assertEquals(listOf("loose"), model.loose.map { it.name })
        assertEquals(SessionRef("e1", "koe"), model.koe.single().koe.ref)
        assertEquals(5 - 1, model.visible.size)
    }

    @Test
    fun `every engine's together in the registry's order, each row named by its engine, with the strip`() {
        val state = ClientState(
            listOf(
                TestFixtures.engine("e1", name = "Studio", sessions = listOf(TestFixtures.session("s"), TestFixtures.session("l", projectId = null))),
                TestFixtures.engine("e2", name = "Mac", sessions = listOf(TestFixtures.session("s"), TestFixtures.session("l", projectId = null))),
            ),
        )
        val all = SessionListModel.of(state)
        assertTrue(all.showsEngineStrip)
        assertNull(all.engineFilter)
        assertTrue(all.labelsRows)
        assertEquals("the same project id on both is two cards", listOf("e1" to "p1", "e2" to "p1"), all.projects.map { it.engineId to it.projectId })
        assertEquals(listOf("Studio", "Mac"), all.projects.map { it.engineName })
        assertEquals(listOf(SessionRef("e1", "s"), SessionRef("e2", "s")), all.projects.flatMap { it.sessions }.map { it.ref })
        assertEquals(listOf("Studio", "Mac"), all.projects.flatMap { it.sessions }.map { it.engineName })
        assertEquals(listOf("Studio", "Mac"), all.loose.map { it.engineName })
        assertEquals(all.projects[1], all.project(ProjectKey("e2", "p1")))
    }

    @Test
    fun `the strip's engines carry their colour, also offline, and one without colour has none`() {
        val model = model(
            TestFixtures.engine("e1", name = "Studio", color = EngineColor.Teal, sessions = listOf(TestFixtures.session("s"))),
            TestFixtures.engine("e2", name = "Mac", color = EngineColor.Orange, status = EngineStatus.Disconnected, sessions = listOf(TestFixtures.session("m"))),
            TestFixtures.engine("e3", name = "Old", sessions = listOf(TestFixtures.session("o"))),
        )
        assertTrue(model.showsEngineStrip)
        assertEquals(listOf(EngineColor.Teal, EngineColor.Orange, null), model.engines.map { it.color })
    }

    @Test
    fun `every engine's colour names its system colour, and an unknown one none`() {
        assertEquals(
            listOf("Blue", "Purple", "Teal", "Orange", "Pink", "Indigo", "Mint", "Brown"),
            EngineColor.knownCases.map { it.systemColor()?.name },
        )
        assertNull(EngineColor.Unknown("crimson").systemColor())
    }

    @Test
    fun `an engine chosen in the strip leaves only its rows, unnamed, and a filter of an engine gone filters nothing`() {
        val state = ClientState(
            listOf(
                TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
                TestFixtures.engine("e2", name = "Mac", sessions = listOf(TestFixtures.session("m"))),
            ),
        )
        val e2 = SessionListModel.of(state, "e2")
        assertEquals("e2", e2.engineFilter)
        assertTrue("the strip still shows, with e2 chosen", e2.showsEngineStrip)
        assertFalse(e2.labelsRows)
        assertEquals(listOf(SessionRef("e2", "m")), e2.projects.flatMap { it.sessions }.map { it.ref })
        assertEquals(listOf<String?>(null), e2.projects.flatMap { it.sessions }.map { it.engineName })
        assertEquals("the focus is the filter's, for its card", "e2", e2.engineId)

        val gone = SessionListModel.of(state, "gone")
        assertNull(gone.engineFilter)
        assertEquals(2, gone.visible.size)
        // Unpaired, or the list left with one engine's things: no strip and no filter.
        val alone = SessionListModel.of(ClientState(listOf(state.engines[0])), "e2")
        assertFalse(alone.showsEngineStrip)
        assertNull(alone.engineFilter)
    }

    @Test
    fun `one engine listed has no strip and no labels, as an engine that never connected does not count`() {
        val one = model(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))))
        assertFalse(one.showsEngineStrip)
        assertEquals(listOf<String?>(null), one.projects.map { it.engineName })

        val never = TestFixtures.engine("e2", status = EngineStatus.Disconnected, projects = emptyList())
        val withNever = SessionListModel.of(ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))), never)), "e2")
        assertFalse(withNever.showsEngineStrip)
        assertNull("a filter without the strip filters nothing", withNever.engineFilter)
        assertEquals(listOf(SessionRef("e1", "s")), withNever.visible.toList())

        // One offline that keeps its sessions does count: its rows show, disabled.
        val offline = TestFixtures.engine("e2", status = EngineStatus.Unreachable, sessions = listOf(TestFixtures.session("o")))
        val withOffline = model(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))), offline)
        assertTrue(withOffline.showsEngineStrip)
        assertEquals(listOf(true, false), withOffline.projects.flatMap { it.sessions }.map { it.online })
    }

    @Test
    fun `koe's bands are every engine's whatever the filter, named while the strip shows`() {
        fun koe(engineId: String, name: String) = TestFixtures.engine(
            engineId,
            name = name,
            sessions = listOf(TestFixtures.session("koe", projectId = null).copy(role = SessionRole.Orchestrator), TestFixtures.session("s")),
        )
        val state = ClientState(listOf(koe("e1", "Studio"), koe("e2", "Mac")))
        val bands = listOf(null, "e1", "e2").map { filter -> SessionListModel.of(state, filter).koe }
        assertEquals(listOf(SessionRef("e1", "koe"), SessionRef("e2", "koe")), bands[0].map { it.koe.ref })
        assertEquals(listOf("Studio", "Mac"), bands[0].map { it.koe.engineName })
        assertEquals("the same with All and each engine", listOf(bands[0], bands[0]), bands.drop(1))

        val single = SessionListModel.of(ClientState(listOf(koe("e1", "Studio"))))
        assertEquals("one engine: its band without a label", listOf<String?>(null), single.koe.map { it.koe.engineName })
    }

    @Test
    fun `the dots are the iPhone's colours, and a project's is the most urgent of its running sessions`() {
        val sessions = listOf(
            TestFixtures.session("perm", activity = SessionActivity.WaitingPermission, pending = TestFixtures.permission()),
            TestFixtures.session("blocked").copy(
                state = SessionState.WaitingForUser,
                waitingFor = SessionWait(SessionWaitKind.Blocked, WaitSignal.Engine, reason = SessionBlockReason.UsageLimit),
            ),
            TestFixtures.session("compact", activity = SessionActivity.Compacting),
            TestFixtures.session("work", activity = SessionActivity.Working),
            TestFixtures.session("subagents").copy(activeSubagentIds = listOf("x")),
            TestFixtures.session("ready"),
            TestFixtures.session("read", awaitingSince = 5),
            TestFixtures.session("starting", status = SessionStatus.Starting),
            TestFixtures.session("off", status = SessionStatus.Stopped, awaitingSince = 5),
        )
        val tones = model(TestFixtures.engine("e1", sessions = sessions)).projects[0].sessions.associate { it.name to it.tone }
        assertEquals(
            mapOf(
                "perm" to StatusTone.Attention, "blocked" to StatusTone.Attention, "compact" to StatusTone.Compacting,
                "work" to StatusTone.Working, "subagents" to StatusTone.Working, "ready" to StatusTone.Ready,
                "read" to StatusTone.Ready, "starting" to StatusTone.Working, "off" to StatusTone.Off,
            ),
            tones,
        )
        assertEquals(StatusTone.Working, StatusTone.aggregate(listOf(StatusTone.Ready, StatusTone.Working, StatusTone.Off)))
        assertEquals(StatusTone.Off, StatusTone.aggregate(listOf(StatusTone.Off)))
        assertNull(StatusTone.aggregate(emptyList()))

        val idle = model(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s", status = SessionStatus.Stopped))))
        assertNull("no session runs: no dot", idle.projects[0].tone)
        assertTrue(idle.noneRunning)
    }

    @Test
    fun `a block shows in its row with its reason and when it can be used again, and an orange dot`() {
        fun waiting(id: String, kind: SessionWaitKind, signal: WaitSignal, reason: SessionBlockReason? = null, activity: SessionActivity = SessionActivity.Idle) =
            TestFixtures.session(id, activity = activity).copy(
                state = SessionState.WaitingForUser,
                waitingFor = SessionWait(kind, signal, reason = reason, retryAt = 9_000L.takeIf { reason == SessionBlockReason.UsageLimit }, since = 100),
            )
        val sessions = listOf(
            waiting("limit", SessionWaitKind.Blocked, WaitSignal.Engine, SessionBlockReason.UsageLimit),
            waiting("trust", SessionWaitKind.Blocked, WaitSignal.Protocol, SessionBlockReason.StartupDialog, SessionActivity.WaitingFolderTrust),
            waiting("unknown", SessionWaitKind.Blocked, WaitSignal.Engine, SessionBlockReason.of("new_reason")),
            waiting("dialog", SessionWaitKind.Blocked, WaitSignal.Protocol, SessionBlockReason.AgentDialog, activity = SessionActivity.WaitingDialog),
            waiting("screen", SessionWaitKind.Blocked, WaitSignal.Terminal, SessionBlockReason.Service),
            TestFixtures.session("busy").copy(state = SessionState.Working),
        )
        val rows = model(TestFixtures.engine("e1", sessions = sessions)).projects[0].sessions.associateBy { it.name }
        assertEquals(SessionBlock(SessionBlockReason.UsageLimit, retryAt = 9_000, since = 100), rows.getValue("limit").block)
        assertEquals(SessionBlockReason.StartupDialog, rows.getValue("trust").block?.reason)
        assertNull("a reason this app does not know: a block without reason", rows.getValue("unknown").block!!.reason)
        assertEquals(SessionBlockReason.AgentDialog, rows.getValue("dialog").block?.reason)
        for (name in listOf("limit", "trust", "unknown", "dialog")) {
            assertEquals(name, SessionPhase.Blocked, rows.getValue(name).phase)
            assertEquals(name, Attention.Blocked, rows.getValue(name).attention)
            assertEquals(name, StatusTone.Attention, rows.getValue(name).tone)
        }
        assertEquals("read from the screen: never firm", SessionPhase.SeemsWaiting, rows.getValue("screen").phase)
        assertNull(rows.getValue("screen").block)
        assertEquals(StatusTone.Attention, rows.getValue("screen").tone)
        assertEquals(StatusTone.Working, rows.getValue("busy").tone)
        assertNull(rows.getValue("busy").block)
    }

    @Test
    fun `every known block reason has its words in the app's language, an unknown one none`() {
        val known = listOf(
            SessionBlockReason.StartupDialog, SessionBlockReason.AgentDialog, SessionBlockReason.UsageLimit,
            SessionBlockReason.Credentials, SessionBlockReason.Service, SessionBlockReason.AgentExited,
            SessionBlockReason.MessageNotDelivered, SessionBlockReason.AutoModeDenied, SessionBlockReason.PlanNeedsAttention,
        )
        val texts = known.map { blockReasonText(it) }
        assertTrue(texts.none { it == null })
        assertEquals("one text each", known.size, texts.toSet().size)
        assertNull(blockReasonText(SessionBlockReason.of("new_reason")))
        assertNull(blockReasonText(null))
    }

    @Test
    fun `active keeps the running sessions of each project and outside them`() {
        val model = model(
            TestFixtures.engine(
                "e1",
                projects = listOf(TestFixtures.project(TestFixtures.P1, "KoeCode"), TestFixtures.project(TestFixtures.P2, "Web")),
                sessions = listOf(
                    TestFixtures.session("on", projectId = TestFixtures.P1),
                    TestFixtures.session("off", projectId = TestFixtures.P1, status = SessionStatus.Stopped),
                    TestFixtures.session("web", projectId = TestFixtures.P2, status = SessionStatus.Stopped),
                    TestFixtures.session("loose", projectId = null),
                ),
            ),
        )
        assertEquals(listOf("on"), model.projects[0].running.map { it.name })
        assertEquals(emptyList<SessionRow>(), model.projects[1].running)
        assertEquals(listOf("loose"), model.looseRunning.map { it.name })
        assertFalse(model.noneRunning)
    }

    @Test
    fun `a project's open plans are its cards, the one needing the user first`() {
        val scope = PlanScopeRef(TestFixtures.P1)
        val plans = PlanList.of(
            scope,
            PlanListResult(
                listOf(
                    plan("a", 1, PlanStatus.Running, done = 2, total = 5),
                    plan("b", 2, PlanStatus.Merged),
                    plan("c", 3, PlanStatus.NeedsAttention),
                ),
            ),
            asOfSeq = 1,
        )
        val engine = TestFixtures.engine("e1")
        val withPlans = engine.copy(state = engine.state.copy(planLists = mapOf(scope to plans)))
        val model = model(withPlans)
        assertEquals(listOf(3L, 1L), model.projects[0].openPlans.map { it.number })
        assertEquals("its steps done of all", PlanCard(1, "Plan a", PlanStatus.Running, 2, 5, "a"), model.projects[0].openPlans[1])
        assertEquals("a plan with no steps yet counts none", PlanCard(3, "Plan c", PlanStatus.NeedsAttention, 0, 0, "c"), model.projects[0].openPlans[0])
        assertTrue(model.projects[0].openPlans[0].needsAttention)
        assertEquals("held already", emptyList<PlanScopeRef>(), model.plansToLoad["e1"])

        assertEquals("to load", listOf(scope), model(engine).plansToLoad["e1"])
    }

    @Test
    fun `a project's picture is its badge's`() {
        val project = TestFixtures.project(TestFixtures.P1, "KoeCode").copy(image = ProjectImage(hash = "f".repeat(64), bytes = 10))
        val model = SessionListModel.of(
            ClientState(listOf(TestFixtures.engine("e1", projects = listOf(project), sessions = listOf(TestFixtures.session("s"))))),
        )
        assertEquals("f".repeat(64), model.projects.single().badge.imageHash)
        assertEquals(listOf(Triple("e1", TestFixtures.P1, "f".repeat(64))), model.images)
    }

    @Test
    fun `the monogram is the iPhone's`() {
        assertEquals("KA", ProjectMonogram.of("koecode app"))
        assertEquals("KC", ProjectMonogram.of("KoeCode"))
        assertEquals("OD", ProjectMonogram.of("orbit-docs"))
        assertEquals("W", ProjectMonogram.of("web"))
        assertEquals("T", ProjectMonogram.of("  _tools"))
        assertEquals("", ProjectMonogram.of("--- !!"))
    }

    private fun plan(id: String, number: Long, status: PlanStatus, done: Long? = null, total: Long? = null) = PlanSummary(
        id = id, projectId = TestFixtures.P1, number = number, title = "Plan $id", status = status, createdAt = 0,
        stepCount = total, doneStepCount = done,
    )

    @Test
    fun `each row says what its session is doing`() {
        val model = model(
            TestFixtures.engine(
                "e1",
                sessions = listOf(
                    TestFixtures.session("work", activity = SessionActivity.Working),
                    TestFixtures.session("perm", activity = SessionActivity.WaitingPermission, pending = TestFixtures.permission()),
                    TestFixtures.session("ask", activity = SessionActivity.WaitingPermission, pending = TestFixtures.question()),
                    TestFixtures.session("done", awaitingSince = 1_000),
                    TestFixtures.session("off", status = SessionStatus.Stopped),
                ),
            ),
        )
        val rows = model.projects[0].sessions.associateBy { it.name }
        assertEquals(SessionPhase.Working, rows.getValue("work").phase)
        assertEquals(Attention.Permission, rows.getValue("perm").attention)
        assertEquals(Attention.Question, rows.getValue("ask").attention)
        assertEquals(Attention.Reply, rows.getValue("done").attention)
        assertEquals(SessionPhase.Stopped, rows.getValue("off").phase)
        assertNull(rows.getValue("off").attention)
    }

    @Test
    fun `the last message comes from the chat held, on one line`() {
        val chat = SessionChat().upsertAll(
            listOf(
                ChatEntry.User("u1", "s", 1, 1, "hello", false, ChatEntry.Delivery.Delivered, null),
                ChatEntry.Assistant("a1", "s", 1, 2, "## Done\n\nAll **good**"),
            ),
        )
        val model = model(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"), TestFixtures.session("t")), chats = mapOf("s" to chat)))
        val rows = model.projects[0].sessions.associateBy { it.name }
        assertEquals("Done All good", rows.getValue("s").lastMessage)
        assertNull(rows.getValue("t").lastMessage)
    }

    @Test
    fun `list updates only render changed previews and forget removed sessions`() {
        val formatted = mutableListOf<String>()
        val projection = SessionListProjection { text ->
            formatted.add(text)
            messageOneLine(text)
        }
        fun engine(id: String, text: String): EngineView {
            val chat = SessionChat().upsertAll(listOf(ChatEntry.Assistant("a", "s", 1, 2, text)))
            return TestFixtures.engine(id, sessions = listOf(TestFixtures.session("s")), chats = mapOf("s" to chat))
        }
        val first = engine("e1", "  ")
        val second = engine("e2", "**Old**")
        projection.project(ClientState(listOf(first, second)), null, emptySet())
        formatted.clear()
        val updated = projection.project(ClientState(listOf(first, engine("e2", "**New**"))), "e2", emptySet())
        assertEquals(listOf("**New**"), formatted)
        assertEquals("New", updated.projects.single().sessions.single().lastMessage)
        projection.project(ClientState(), null, emptySet())
        formatted.clear()
        projection.project(ClientState(listOf(first)), null, emptySet())
        assertEquals(listOf("  "), formatted)
    }

    @Test
    fun `the preview drops markdown marks`() {
        assertEquals(
            "Listo: el test pasa. a() devuelve 2 func a() int Fin",
            messageOneLine("Listo: el test pasa.\n- `a()` devuelve **2**\n```go\nfunc a() int\n```\n> Fin"),
        )
        assertNull(messageOneLine("```\n```"))
    }

    @Test
    fun `koe waiting on a permission says so in its band, and the list counts only what the engine lists`() {
        val koe = TestFixtures.session("koe", projectId = null, activity = SessionActivity.WaitingPermission, pending = TestFixtures.permission())
            .copy(role = SessionRole.Orchestrator)
        val engine = TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("late", awaitingSince = 9), koe))
        val model = model(engine)
        assertEquals(Attention.Permission, model.koe.single().koe.attention)
        assertEquals("no local deduction: nothing waits until the engine lists it", 0, model.waiting.count)
        assertTrue(model.waiting.offered)
    }

    @Test
    fun `actions follow the session's state `() {
        val sessions = listOf(
            TestFixtures.session("run"),
            TestFixtures.session("off", status = SessionStatus.Stopped),
            TestFixtures.session("done", awaitingSince = 5),
        )
        val koewire = model(TestFixtures.engine("e1", sessions = sessions)).projects[0].sessions.associateBy { it.name }
        assertEquals(listOf(SessionAction.Close, SessionAction.Clear, SessionAction.GiveToKoe, SessionAction.Delete), koewire.getValue("run").actions)
        assertEquals(listOf(SessionAction.Start, SessionAction.Delete), koewire.getValue("off").actions)
        assertEquals(listOf(SessionAction.Close, SessionAction.Clear, SessionAction.Dismiss, SessionAction.GiveToKoe, SessionAction.Delete), koewire.getValue("done").actions)
    }

    @Test
    fun `Koe is closed and cleared but never deleted, on any engine`() {
        val sessions = listOf(TestFixtures.session("run"), TestFixtures.koeSession())
        val list = model(TestFixtures.engine("e1", sessions = sessions), TestFixtures.engine("e2", sessions = sessions))
        assertEquals(2, list.koe.size)
        for (koe in list.koe) assertEquals(listOf(SessionAction.Close, SessionAction.Clear), koe.koe.actions)
        assertTrue("any other session is", SessionAction.Delete in list.projects[0].sessions.single().actions)
    }

    @Test
    fun `a session Koe looks after wears the fox, one without it or taken by the user does not`() {
        val sessions = listOf(
            TestFixtures.session("koe's").copy(koeFootprint = SessionKoeFootprint.Koe),
            TestFixtures.session("taken").copy(koeFootprint = SessionKoeFootprint.TakenByUser),
            TestFixtures.session("plain"),
            TestFixtures.koeSession().copy(koeFootprint = SessionKoeFootprint.Koe),
        )
        val list = model(TestFixtures.engine("e1", sessions = sessions))
        val rows = list.projects[0].sessions.associateBy { it.name }
        assertTrue(rows.getValue("koe's").hasKoeFootprint)
        assertFalse(rows.getValue("taken").hasKoeFootprint)
        assertFalse(rows.getValue("plain").hasKoeFootprint)
        assertFalse("Koe's own band wears its fox already, not a footprint", list.koe.single().koe.hasKoeFootprint)
    }

    @Test
    fun `the menu offers to give a running session to Koe or take it, never for Koe`() {
        val sessions = listOf(
            TestFixtures.session("mine"),
            TestFixtures.session("koe's").copy(koeFootprint = SessionKoeFootprint.Koe),
            TestFixtures.session("taken").copy(koeFootprint = SessionKoeFootprint.TakenByUser),
            TestFixtures.session("off", status = SessionStatus.Stopped),
            TestFixtures.session("starting", status = SessionStatus.Starting),
            TestFixtures.koeSession(),
        )
        val list = model(TestFixtures.engine("e1", sessions = sessions))
        val rows = list.projects[0].sessions.associateBy { it.name }
        assertEquals(listOf(SessionAction.Close, SessionAction.Clear, SessionAction.GiveToKoe, SessionAction.Delete), rows.getValue("mine").actions)
        assertEquals(listOf(SessionAction.Close, SessionAction.Clear, SessionAction.TakeFromKoe, SessionAction.Delete), rows.getValue("koe's").actions)
        assertTrue("taken by the user: Koe can have it back", SessionAction.GiveToKoe in rows.getValue("taken").actions)
        val neither = setOf(SessionAction.GiveToKoe, SessionAction.TakeFromKoe)
        assertTrue("a stopped session", rows.getValue("off").actions.none { it in neither })
        assertTrue("a session still starting", rows.getValue("starting").actions.none { it in neither })
        assertTrue("Koe itself", list.koe.single().koe.actions.none { it in neither })
    }

    @Test
    fun `an engine not connected keeps its sessions, without actions`() {
        val error = ConnectionError.Unreachable()
        val model = model(
            TestFixtures.engine(
                "e1",
                status = EngineStatus.Unreachable,
                host = ConnectionState.Unreachable(error, 2_000),
                sessions = listOf(TestFixtures.session("s")),
            ),
            TestFixtures.engine("e2", sessions = listOf(TestFixtures.session("t"))),
        )
        val down = model.projects[0].sessions[0]
        assertFalse(down.online)
        assertTrue(down.actions.isEmpty())
        assertEquals(EngineStatus.Unreachable, model.status)
        assertTrue(SessionListModel.of(ClientState(listOf(TestFixtures.engine("e2", sessions = listOf(TestFixtures.session("t")))))).projects[0].sessions[0].online)
        assertEquals("«Nueva sesión» keeps the one down, explained", listOf("e1", "e2"), model.createTargets.map { it.engineId })
        assertEquals(listOf(true, false), model.createTargets.map { it.offline })
    }

    @Test
    fun `new session lists every engine not connected, with its state and nothing to choose`() {
        val error = ConnectionError.PinRejected(null)
        val model = model(
            TestFixtures.engine("e1", name = "Studio"),
            TestFixtures.engine("down", name = "Down", status = EngineStatus.Unreachable, host = ConnectionState.Unreachable(error, 2_000)),
            TestFixtures.engine("mac", status = EngineStatus.Disconnected),
        )
        assertEquals(listOf("e1", "down", "mac"), model.createTargets.map { it.engineId })
        val down = model.createTargets[1]
        assertTrue(down.offline)
        assertTrue(down.projects.isEmpty())
        assertEquals(EngineStatus.Unreachable, down.status)
        // The card's explanation: the certificate changed, so pair it again.
        val explanation = checkNotNull(down.explanation)
        assertEquals(R.string.host_status_certificate_rejected, explanation.detail)
        assertEquals(NoticeAction.PairAgain, explanation.primary)
        assertEquals(R.string.engine_remedy_repair, explanation.advice)
    }

    @Test
    fun `new session starts on the filter's engine, else the first connected`() {
        val engines = arrayOf(
            TestFixtures.engine("down", status = EngineStatus.Unreachable, sessions = listOf(TestFixtures.session("d"))),
            TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s"))),
            TestFixtures.engine("e2", sessions = listOf(TestFixtures.session("t"))),
        )
        assertEquals("the registry's order, past the one down", "e1", model(*engines).newSessionEngine)
        assertEquals("e2", filtered("e2", *engines).newSessionEngine)
        assertEquals("also on the filter's engine down", "down", filtered("down", *engines).newSessionEngine)
        val allDown = model(TestFixtures.engine("a", status = EngineStatus.Unreachable), TestFixtures.engine("b", status = EngineStatus.Disconnected))
        assertEquals("none connected: the first", "a", allDown.newSessionEngine)
    }

    @Test
    fun `plus needs a connected engine`() {
        assertFalse(SessionListModel.of(ClientState()).showsNewSession)
        assertFalse("no connected engine", model(TestFixtures.engine("e1", status = EngineStatus.Unreachable)).showsNewSession)
        assertTrue("one up, one down", model(TestFixtures.engine("e1"), TestFixtures.engine("e2", status = EngineStatus.Unreachable)).showsNewSession)
    }

    @Test
    fun `a failure preserves both loaded lists and the loaded home with only Koe`() {
        val failed = TestFixtures.engine("a", status = EngineStatus.Unreachable,
            host = ConnectionState.Unreachable(ConnectionError.Unreachable(), 2000),
            sessions = listOf(TestFixtures.session("a")))
        val other = TestFixtures.engine("b", sessions = listOf(TestFixtures.session("b")))
        val list = model(failed, other)
        assertEquals(listOf(EngineLists.Loaded, EngineLists.Loaded), list.lists)
        assertEquals(NoSessionPlaceholder.PickSession, list.placeholder)
        assertEquals(listOf("a", "b"), list.projects.map { it.sessions.single().ref.engineId })
        assertFalse(list.showsInlineNotice)

        val koe = TestFixtures.engine("k", projects = emptyList(), sessions = listOf(TestFixtures.koeSession()))
            .copy(status = failed.status, host = failed.host, notice = failed.notice)
        assertTrue(model(koe).showsHome)
        assertFalse(model(koe).showsInlineNotice)
    }

    @Test
    fun `a first failure shows its reason and action even with a separate Koe band`() {
        val down = TestFixtures.engine("a", projects = emptyList(), loaded = false, status = EngineStatus.Unreachable,
            host = ConnectionState.Unreachable(ConnectionError.Unreachable(), 2000))
        val koe = TestFixtures.engine("k", projects = emptyList(), sessions = listOf(TestFixtures.koeSession()))
        for (list in listOf(model(down), model(koe, down))) {
            assertTrue(list.showsInlineNotice)
            assertEquals(R.string.host_status_unreachable, list.offlineHeaders.single().title)
            assertEquals(NoticeAction.Retry, list.offlineHeaders.single().primary)
        }
    }

    @Test
    fun `manual disconnect gives the list and picker the same label and connect action and turns dots off`() {
        val stopped = TestFixtures.engine("a", sessions = listOf(TestFixtures.session("a")),
            status = EngineStatus.Disconnected, host = ConnectionState.Disconnected())
            .copy(notice = ConnectionNotice.Disconnected)
        val list = model(stopped, TestFixtures.engine("b"))
        val header = list.offlineHeaders.single()
        assertEquals(R.string.disconnected, header.title)
        assertEquals(NoticeAction.Connect, header.primary)
        assertEquals(header, list.createTargets.first().explanation)
        assertEquals(StatusTone.Off, list.projects.first().sessions.single().tone)
        assertEquals(StatusTone.Off, StatusTone.Working.withConnection(stopped.notice))
    }

    @Test
    fun `two failures preserve work and override every session tone until recovery`() {
        val engines = listOf("a", "b").map { id ->
            TestFixtures.engine(id, status = EngineStatus.Unreachable, sessions = listOf(TestFixtures.session(id)))
                .copy(notice = ConnectionNotice.Failed(ai.koecode.connection.ConnectionReason.Unreachable))
        }
        val list = SessionListModel.of(ClientState(engines))
        assertEquals(listOf("a", "b"), list.offlineHeaders.map { it.engineId })
        assertEquals(listOf(StatusTone.Failure, StatusTone.Failure), list.projects.map { it.sessions.single().tone })
        val back = SessionListModel.of(ClientState(engines.map { it.copy(status = EngineStatus.Connected, notice = ConnectionNotice.Connected) }))
        assertTrue(back.offlineHeaders.isEmpty())
        assertEquals(list.projects.map { it.key }, back.projects.map { it.key })
        assertTrue(back.projects.none { it.tone == StatusTone.Failure })
    }

    @Test
    fun `new session is offered by every connected engine, also with no project yet`() {
        val model = model(
            TestFixtures.engine("e1", name = "Studio"),
            TestFixtures.engine("fresh", name = "Fresh", projects = emptyList()),
        )
        assertEquals(
            listOf(
                CreateTarget("e1", "Studio", listOf(ProjectChoice(TestFixtures.P1, "KoeCode"))),
                // No project yet: «Nuevo proyecto…» makes one with the session's folder.
                CreateTarget("fresh", "Fresh", emptyList()),
            ),
            model.createTargets,
        )
    }

    @Test
    fun `a project's processes icon follows the list its engine holds, the processes screen's same one`() {
        val scope = ProcessScopeRef(TestFixtures.P1)
        fun card(list: ProcessList?): ProjectCard {
            val engine = TestFixtures.engine(
                "e1",
                processLists = list?.let { mapOf(scope to it) }.orEmpty(),
            )
            return SessionListModel.of(ClientState(listOf(engine))).project(ProjectKey("e1", TestFixtures.P1))!!
        }
        assertEquals("not held yet: as always", ProcessSummary.None, card(null).processes)
        val web = TestFixtures.process("web", ProjectProcessState.Running)
        val tests = TestFixtures.process("tests", ProjectProcessState.Running)
        val held = ProcessList.of(scope, ProcessListResult(listOf(web, tests)))
        assertEquals(ProcessSummary(running = 2, failed = false), card(held).processes)
        assertEquals(ProcessIconTint.Running, card(held).processes.tint)

        // process.upsert: «tests» failed; red, the badge keeps «web».
        val failed = held.upsert(tests.copy(state = ProjectProcessState.Failed, rev = tests.rev + 1))
        assertEquals(ProcessIconTint.Failed, card(failed).processes.tint)
        assertEquals(1, card(failed).processes.badge)

        // Started again: the red goes as soon as the engine says so; process.removed takes «web» off the count.
        val again = failed.upsert(tests.copy(state = ProjectProcessState.Running, rev = tests.rev + 2)).remove("web")
        assertEquals(ProcessSummary(running = 1, failed = false), card(again).processes)
        assertTrue(card(again).online)
    }

    @Test
    fun `the home shows with nothing but Koe, once every engine sent both its lists, and never filtered`() {
        val koeOnly = TestFixtures.engine("e1", projects = emptyList(), sessions = listOf(TestFixtures.koeSession()))
        assertTrue("only Koe", model(koeOnly).showsHome)
        assertTrue("not even Koe", model(TestFixtures.engine("e1", projects = emptyList())).showsHome)
        assertEquals(
            "its lists not sent yet: the spinner",
            NoSessionPlaceholder.Loading,
            model(TestFixtures.engine("e1", projects = emptyList(), loaded = false)).placeholder,
        )
        assertEquals(
            "its sessions sent, its projects not yet: the spinner",
            NoSessionPlaceholder.Loading,
            model(TestFixtures.engine("e1", projects = emptyList(), projectsLoaded = false)).placeholder,
        )
        assertFalse("a project", model(TestFixtures.engine("e1")).showsHome)
        assertFalse(
            "a session outside any project",
            model(TestFixtures.engine("e1", projects = emptyList(), sessions = listOf(TestFixtures.session("s", projectId = null)))).showsHome,
        )
        // Another engine's project: the home is for nothing at all, and an engine filtered to is never the home.
        assertFalse(model(koeOnly, TestFixtures.engine("e2")).showsHome)
        assertFalse(filtered("e1", koeOnly, TestFixtures.engine("e2", sessions = listOf(TestFixtures.session("s")))).showsHome)
    }

    @Test
    fun `an empty engine with another still connecting is the spinner, not the home`() {
        val empty = TestFixtures.engine("e1", projects = emptyList(), sessions = listOf(TestFixtures.koeSession()))
        for (status in listOf(EngineStatus.Connecting, EngineStatus.Reconnecting)) {
            val other = TestFixtures.engine("e2", projects = emptyList(), status = status, loaded = false)
            assertEquals(status.name, NoSessionPlaceholder.Loading, model(empty, other).placeholder)
        }
        // Connected, with its session list sent and its project list on the way: still the spinner.
        val halfway = TestFixtures.engine("e2", projects = emptyList(), projectsLoaded = false)
        assertEquals(NoSessionPlaceholder.Loading, model(empty, halfway).placeholder)
        // Reconnecting with both lists known from before: what it holds stays known.
        val known = TestFixtures.engine("e2", projects = emptyList(), status = EngineStatus.Reconnecting)
        assertEquals(NoSessionPlaceholder.Home, model(empty, known).placeholder)
    }

    @Test
    fun `an empty engine with another unreachable shows that one's state, not the home`() {
        val empty = TestFixtures.engine("e1", projects = emptyList())
        val down = TestFixtures.engine(
            "e2",
            name = "Down",
            projects = emptyList(),
            status = EngineStatus.Unreachable,
            host = ConnectionState.Unreachable(ConnectionError.Unreachable(), 2_000),
            loaded = false,
        )
        val list = model(empty, down)
        assertEquals(NoSessionPlaceholder.Unreachable, list.placeholder)
        assertEquals("e2", list.offlineHeaders.single().engineId)
        assertEquals("Down", list.offlineHeaders.single().name)
        // Incompatible, or stopped by an error (the host forgot this device), counts the same.
        val incompatible = down.copy(status = EngineStatus.Incompatible, host = ConnectionState.Incompatible(ConnectionError.Unreachable()))
        assertEquals(NoSessionPlaceholder.Unreachable, model(empty, incompatible).placeholder)
        val stopped = down.copy(status = EngineStatus.Disconnected, host = ConnectionState.Disconnected(ConnectionError.Unreachable()))
        assertEquals(NoSessionPlaceholder.Unreachable, model(empty, stopped).placeholder)
        // Not connecting yet, with no failed attempt (at launch): on its way, the spinner.
        val notYet = down.copy(notice = null, status = EngineStatus.Disconnected, host = ConnectionState.Disconnected())
        assertEquals(NoSessionPlaceholder.Loading, model(empty, notYet).placeholder)
        // Something to pick on the other: the list, whatever the unreachable one.
        assertEquals(NoSessionPlaceholder.PickSession, model(TestFixtures.engine("e1"), down).placeholder)
    }

    @Test
    fun `an engine with a project and no session is the list, not the home`() {
        val project = TestFixtures.engine("e1", sessions = listOf(TestFixtures.koeSession()))
        assertEquals(NoSessionPlaceholder.PickSession, model(project).placeholder)
        assertEquals(NoSessionPlaceholder.PickSession, model(project, TestFixtures.engine("e2", projects = emptyList())).placeholder)
    }

    @Test
    fun `the placeholder resolves as the iPhone's`() {
        val (waiting, loaded, unreachable) = listOf(EngineLists.Waiting, EngineLists.Loaded, EngineLists.Unreachable)
        assertEquals(NoSessionPlaceholder.PickSession, NoSessionPlaceholder.resolve(listOf(waiting, unreachable), hasSomethingToPick = true))
        assertEquals(NoSessionPlaceholder.Loading, NoSessionPlaceholder.resolve(listOf(unreachable, waiting, loaded), hasSomethingToPick = false))
        assertEquals(NoSessionPlaceholder.Unreachable, NoSessionPlaceholder.resolve(listOf(loaded, unreachable), hasSomethingToPick = false))
        assertEquals(NoSessionPlaceholder.Home, NoSessionPlaceholder.resolve(listOf(loaded, loaded), hasSomethingToPick = false))
        assertEquals("no engine yet", NoSessionPlaceholder.Loading, NoSessionPlaceholder.resolve(emptyList(), hasSomethingToPick = false))
    }
}
