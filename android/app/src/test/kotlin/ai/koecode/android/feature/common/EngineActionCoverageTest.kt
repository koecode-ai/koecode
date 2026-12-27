// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.EngineAction
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Every engine method the app's screens name goes through [ai.koecode.state.ClientDispatcher], which looks up its
 * [EngineAction] and throws when there is none: a method named here without one would crash the app the moment it
 * is called, and a fake [EngineCalls] in a JVM test would never notice.
 */
class EngineActionCoverageTest {

    @Test
    fun everyMethodTheAppNamesHasAnEngineAction() {
        val sources = File("src/main/kotlin").walkTopDown().filter { it.extension == "kt" }.toList()
        assertTrue("the app's sources are where the test expects them", sources.isNotEmpty())
        val named = sources
            .flatMap { file -> METHOD.findAll(file.readText()).map { it.groupValues[1] }.toList() }
            .toSortedSet()
        assertTrue("the app names engine methods", named.size > 20)
        // Each method is an object nested in RpcMethods (`RpcMethods.AlertTest`), named on the wire by its `name`.
        val byName = RpcMethods::class.java.declaredClasses.associate { nested ->
            nested.simpleName to (nested.getField("INSTANCE").get(null) as RpcMethod<*, *>).name
        }
        val missing = named.filter { name ->
            val wire = byName[name] ?: return@filter true
            runCatching { EngineAction.of(wire) }.isFailure
        }
        assertEquals("methods the app calls with no EngineAction", emptyList<String>(), missing)
    }

    private companion object {
        val METHOD = Regex("""RpcMethods\.([A-Z]\w+)""")
    }
}
