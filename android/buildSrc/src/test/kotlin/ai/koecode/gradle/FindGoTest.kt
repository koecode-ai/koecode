// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.gradle

import java.io.File
import kotlin.io.path.createTempDirectory
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContains
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import org.gradle.api.GradleException

/** Which go binary the generators run. */
class FindGoTest {
    private val root = createTempDirectory("find-go").toFile()

    @AfterTest
    fun clean() {
        root.deleteRecursively()
    }

    private fun binary(path: String, executable: Boolean = true) = File(root, path).apply {
        parentFile.mkdirs()
        writeText("")
        setExecutable(executable)
    }

    @Test
    fun `KOE_GO goes before the PATH, and blank counts as not set`() {
        val own = binary("own/go")
        val onPath = binary("bin/go")
        assertEquals(own, findGo("guide", own.path, onPath.parent))
        assertEquals(onPath, findGo("guide", " ", onPath.parent))
        assertEquals(onPath, findGo("guide", null, listOf("", root.path, onPath.parent).joinToString(File.pathSeparator)))
    }

    @Test
    fun `a KOE_GO that is no binary fails naming it, never falling back to the PATH`() {
        val onPath = binary("bin/go")
        for (wrong in listOf(File(root, "missing"), binary("plain/go", executable = false), root)) {
            val error = assertFailsWith<GradleException> { findGo("guide", wrong.path, onPath.parent) }
            assertContains(error.message.orEmpty(), "guide: KOE_GO is ${wrong.path}")
        }
    }

    @Test
    fun `without Go the failure says how to get it`() {
        val error = assertFailsWith<GradleException> { findGo("assets/texts", null, root.path) }
        assertContains(error.message.orEmpty(), "assets/texts: Go not found")
        assertContains(error.message.orEmpty(), "KOE_GO")
    }
}
