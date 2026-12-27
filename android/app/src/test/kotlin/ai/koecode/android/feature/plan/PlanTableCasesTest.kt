// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.feature.agents.modelName
import ai.koecode.koewire.AgentLogin
import ai.koecode.koewire.AgentOrigin
import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanModelOption
import ai.koecode.koewire.PlanOwnerKind
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepStatus
import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * The rule of the plan's table of steps ([StepTree], [StepFolding], [PlanElapsed], [StepAgent], [modelName]) against every
 * case of the common table (`assets/plan-table/cases.json`, read where it is). They are counted, so one added or removed
 * fails here.
 */
class PlanTableCasesTest {
    private val table: JsonObject by lazy {
        val path = System.getProperty("koecode.planTableCases")
        assertNotNull("koecode.planTableCases is not set", path)
        Json.parseToJsonElement(File(path!!).readText()).jsonObject
    }

    @Test
    fun theTableHasEveryCaseItHad() {
        assertEquals(1, table.getValue("version").jsonPrimitive.int)
        assertEquals(COUNTS, COUNTS.mapValues { (group, _) -> cases(group).size })
        for (group in COUNTS.keys) {
            val names = cases(group).map { it.text(if (group == "models") "model" else "name") }
            assertEquals("a case of $group named twice", names.distinct(), names)
        }
    }

    @Test
    fun rows() = cases("rows").forEach { case ->
        val name = case.text("name")
        val listed = listed(case.text("plan")!!)
        val plan = plan(case.text("status") ?: listed.status.rawValue, case.text("owner"), listed.steps!!)
        val tree = StepTree.of(plan)
        val rows = case.getValue("rows").jsonArray.map { row ->
            Row(
                number = row.jsonObject.number("number")!!, rowClass = row.jsonObject.text("class")!!, type = row.jsonObject.text("type")!!,
                depth = row.jsonObject.number("depth")!!.toInt(), state = row.jsonObject.text("state")!!,
                progress = row.jsonObject.number("total")?.let { StepProgress(row.jsonObject.number("done")!!.toInt(), it.toInt()) },
                waits = row.jsonObject.text("waits"),
            )
        }
        assertEquals(name, rows, tree.nodes.map(::row))
        assertEquals("$name: no step is lost", listed.steps!!.size, tree.nodes.size)
        assertEquals(name, PlanSize(case.number("steps")!!.toInt(), case.number("blocks")!!.toInt()), tree.size)
        assertEquals(name, case.number("waiting")!!.toInt(), tree.pulse.waiting)
        assertEquals(name, case.number("working")!!.toInt(), tree.pulse.working)
    }

    @Test
    fun folding() = cases("folding").forEach { case ->
        val name = case.text("name")
        var tree = StepTree.of(listed(case.text("plan")!!))
        var folding = StepFolding()
        for (act in case.getValue("do").jsonArray.map { it.jsonObject }) {
            val node = tree.nodes.firstOrNull { it.step.number == act.number("number") }
            when (val op = act.text("op")) {
                "reveal" -> folding = folding.reveal(node!!.id, tree)
                "toggle" -> folding = folding.toggle(node!!)
                "unfold_all" -> folding = folding.unfoldAll(tree)
                "fold_all" -> folding = folding.foldAll(tree)
                "change" -> tree = StepTree.of(listed(act.text("plan")!!))
                else -> error("$name: op $op")
            }
        }
        assertEquals(name, case.getValue("visible").jsonArray.map { it.jsonPrimitive.long }, folding.rows(tree).map { it.step.number })
        assertEquals(name, case.getValue("all_unfolded").jsonPrimitive.boolean, folding.isAllUnfolded(tree))
    }

    @Test
    fun times() = cases("times").forEach { case ->
        val name = case.text("name")
        val now = case.number("now")!!
        val steps = case["steps"]?.let(::steps)
        val plan = plan(case.text("status")!!, case.text("owner"), steps.orEmpty())
            .copy(startedAt = case.number("started_at"), finishedAt = case.number("finished_at"))
        val elapsed = if (steps == null) {
            plan.elapsed(now)
        } else {
            val node = StepTree.of(plan).nodes.single { it.step.number == case.number("number") }
            assertEquals(name, case.text("took"), node.took?.let(TestPlanTexts.spanish::duration))
            node.elapsed(now)
        }
        val says = when (elapsed) {
            is PlanElapsed.Took -> "took"
            is PlanElapsed.Going -> "going"
            is PlanElapsed.Waiting -> "waiting"
            null -> null
        }
        assertEquals(name, case.text("says"), says)
        assertEquals(name, case.text("duration"), elapsed?.let { TestPlanTexts.spanish.duration(it.millis) })
        assertEquals(name, case.text("duration"), elapsed?.let { TestPlanTexts.english.duration(it.millis) })
    }

    @Test
    fun waits() = cases("waits").forEach { case ->
        assertEquals(case.text("name"), case.text("waits"), plan(case.text("status")!!, case.text("owner"), emptyList()).stopsWaitFor?.let(::waiter))
    }

    @Test
    fun agents() = cases("agents").forEach { case ->
        val name = case.text("name")
        val tree = StepTree.of(plan("running", null, steps(case.getValue("steps"))))
        val agent = StepAgent.of(tree.nodes.single { it.step.number == case.number("number") }, catalog)
        if (case.number("launched") == null && case.text("agent") == null && case.text("model") == null) {
            assertNull(name, agent)
        } else {
            val said = StepAgent(
                id = case.text("agent"),
                launched = case.number("launched")?.toInt() ?: 0,
                model = case.text("model"),
                isPlanned = case.flag("planned_agent"),
                modelIsPlanned = case.flag("planned_model"),
            )
            assertEquals(name, said, agent)
        }
    }

    private val catalog by lazy {
        val options = cases("models").filter { it.text("model") != it.text("name") }
            .map { PlanModelOption(value = it.text("model")!!, displayName = it.text("name")!!) }
        listOf(CatalogAgent("claude_code", "Claude Code", AgentProvider.ClaudeCode, AgentOrigin.Included,
            installed = true, login = AgentLogin.Ok,
            models = options + PlanModelOption(value = "opus", displayName = "Latest")))
    }

    @Test
    fun models() {
        val recorded = cases("agents").flatMap { steps(it.getValue("steps")) }.first { it.launch?.model == "opus" }
        val pending = recorded.copy(usage = null, metrics = null, startedAt = null, finishedAt = null, status = PlanStepStatus.Pending)
        val tree = StepTree.of(plan("running", null, listOf(pending)))
        assertEquals("Latest", StepAgent.of(tree.nodes.single(), catalog)?.model)
        assertEquals("Latest", catalog.modelName("claude_code", "opus"))
        assertEquals("opus", catalog.modelName("other", "opus"))
        cases("models").forEach { case ->
            val raw = case.text("model")!!
            assertEquals(raw, emptyList<CatalogAgent>().modelName("claude_code", raw))
        }
    }

    private data class Row(
        val number: Long,
        val rowClass: String,
        val type: String,
        val depth: Int,
        val state: String,
        val progress: StepProgress?,
        val waits: String?,
    )

    private fun row(node: StepTree.Node) = Row(
        number = node.step.number,
        rowClass = node.rowClass.name.lowercase(),
        type = (node.type as? StepType.Other)?.name ?: node.type.toString().lowercase(),
        depth = node.depth,
        state = (node.state as? StepState.Other)?.name ?: node.state.toString().lowercase(),
        progress = node.progress,
        waits = node.waitsFor?.let(::waiter),
    )

    private fun waiter(waiter: StopWaiter): String = waiter.name.lowercase()

    private fun cases(group: String): List<JsonObject> = (table.getValue(group) as JsonArray).map { it.jsonObject }

    /** A plan of the table's `plans`. */
    private fun listed(name: String): Plan = table.getValue("plans").jsonObject.getValue(name).jsonObject.let { plan(it.text("status")!!, null, steps(it.getValue("steps"))) }

    /** The steps as KoeWire's own reader gives them. */
    private fun steps(value: JsonElement): List<PlanStep> = value.jsonArray.map { PlanStep.fromValue(KoeJson.read(it.toString())) }

    private fun plan(status: String, owner: String?, steps: List<PlanStep>) = Plan(
        id = "p", projectId = "p", number = 1, title = "", goal = "", status = PlanStatus.of(status), createdAt = 0, steps = steps, run = PlanRunInfo(branch = "plan/a", worktrees = emptyList(), owner = owner?.let(PlanOwnerKind::of)),
    )

    private fun JsonObject.text(key: String): String? = this[key]?.jsonPrimitive?.contentOrNull

    private fun JsonObject.flag(key: String): Boolean = this[key]?.jsonPrimitive?.boolean ?: false

    private fun JsonObject.number(key: String): Long? = this[key]?.jsonPrimitive?.long

    private companion object {
        /** How many cases each group has: adding or removing one is a change every app's test takes in the same commit. */
        val COUNTS = mapOf("rows" to 13, "folding" to 13, "times" to 30, "waits" to 9, "agents" to 15, "models" to 10)
    }
}
