// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

/**
 * [SettingsStack], which the NavHost's operations come from, against every row of the common table of navigation cases
 * (`assets/navigation/cases.json`, read where it is) but those of `up`: that is the breadcrumbs' operation, and Android
 * has none, so the rule does not carry one that nobody calls. They are counted, so one added or removed fails here.
 */
class NavigationCasesTest {

    @Test
    fun theRuleGivesEveryRowOfTheTable() {
        val path = System.getProperty("koecode.navigationCases")
        assertNotNull("koecode.navigationCases is not set", path)
        val cases = Json.parseToJsonElement(File(path!!).readText()).jsonObject.getValue("cases").jsonArray.map { it.jsonObject }
        assertEquals(ROWS, cases.groupingBy { it.text("layout") }.eachCount())
        val (up, checked) = cases.partition { it.text("op") == "up" }
        assertEquals(UP_ROWS, up.groupingBy { it.text("layout") }.eachCount())
        checked.forEach(::check)
    }

    private fun check(case: JsonObject) {
        val name = case.text("name")
        val layout = if (case.text("layout") == "wide") PaneLayout.Two else PaneLayout.Single
        val before = entries(case.getValue("before"))
        val last = case.text("lastSection")?.let(::section) ?: SettingsSection.Connection
        val stack = SettingsStack(before, layout)
        val change = when (val op = case.text("op")) {
            "open" -> stack.open(last)
            "section" -> stack.section(section(case.getValue("arg").jsonObject.text("id")!!))
            "push" -> stack.push(entry(case.getValue("arg")).single())
            "back" -> stack.back()
            "select" -> stack.select(entry(case.getValue("arg")).last())
            else -> error("$name: op $op")
        }
        val after = change.applyTo(before)
        assertEquals(name, entries(case.getValue("after")), after)
        assertEquals(name, case.text("lastSectionAfter")?.let(::section) ?: last, SettingsStack(after, layout).seen(last))
    }

    private fun entries(value: JsonElement): List<Any> = value.jsonArray.flatMap(::entry)

    /** An entry of the table as Android's: the base is the session list, alone or with a session (Koe's is one) on it. */
    private fun entry(value: JsonElement): List<Any> {
        val id = value.jsonObject.text("id")
        return when (val kind = value.jsonObject.text("kind")) {
            "home" -> listOf(SessionsRoute)
            "koe" -> listOf(SessionsRoute, ChatRoute("e", "koe"))
            "session" -> listOf(SessionsRoute, ChatRoute("e", id!!))
            "root" -> listOf(SettingsRoute)
            "section" -> listOf(section(id!!).route)
            "engine" -> listOf(EngineDetailRoute(id!!))
            "license" -> listOf(LicenseTextRoute(id!!))
            else -> error("kind $kind")
        }
    }

    /** The table's sections as Android's, each label another one: `general` is the one Settings opens on the first time. */
    private fun section(id: String): SettingsSection = when (id) {
        "general" -> SettingsSection.Connection
        "engines" -> SettingsSection.Notifications
        "agents" -> SettingsSection.Agents
        "account" -> SettingsSection.Account
        "help" -> SettingsSection.About
        else -> error("section $id")
    }

    private fun JsonObject.text(key: String): String? = this[key]?.jsonPrimitive?.contentOrNull

    private companion object {
        /** The table's rows, and those of `up`: adding or removing one fails here too. */
        val ROWS = mapOf<String?, Int>("wide" to 23, "phone" to 13)
        val UP_ROWS = mapOf<String?, Int>("wide" to 3, "phone" to 2)
    }
}
