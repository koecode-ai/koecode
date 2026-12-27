// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.koewire.FilesReadParams
import ai.koecode.koewire.FilesWriteParams
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.testtags.EditorTestTags
import ai.koecode.testtags.FilesTestTags
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performTextReplacement
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * Editing a text file of the session's folder on the emulator, against the fake KoeWire engine playing «demo»:
 * «Descartar cambios / Seguir editando», a save the viewer shows, another client's change that shows by itself, one
 * that comes while it is edited
 * that is only overwritten after confirming, and no «Editar» for an image or a binary file.
 */
@RunWith(Parameterized::class)
class FileEditorUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val graph = InstrumentationRegistry.getInstrumentation().targetContext.appGraph

    private fun type(text: String) = compose.onNode(hasTestTag(FilesTestTags.EDITOR)).performTextReplacement(text)

    @Test
    fun aTextFileIsEditedSavedAndNotOverwrittenUnasked() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        val path = graph.client.state.value.session(koecode)!!.fullPath + "/notas.txt"
        ui.openPlace(ProjectPlace.Files)
        ui.tap(FilesTestTags.row("notas.txt"))
        ui.waitFor(hasTestTag(FilesTestTags.TEXT))
        ui.waitFor(hasText("Ideas para la demo"))

        // A change and ✕: «Seguir editando» keeps it; «Guardar» writes it and the viewer shows it.
        ui.tap(FilesTestTags.EDIT)
        type("Primera línea\nSegunda línea")
        ui.tap(FilesTestTags.CANCEL)
        ui.tap(EditorTestTags.KEEP_EDITING)
        ui.waitFor(hasTestTag(FilesTestTags.EDITOR) and hasText("Segunda línea", substring = true))
        ui.tap(FilesTestTags.SAVE)
        ui.waitFor(hasText("Segunda línea"))
        ui.waitForTag(FilesTestTags.EDIT)
        assertEquals("Primera línea\nSegunda línea", engineCopy(path))

        // Another client changes it: the viewer shows it by itself.
        writeOnEngine(path, "Escrito por otro")
        ui.waitFor(hasText("Escrito por otro"))

        // Another client changes it while it is edited: saving asks, and nothing is written until confirmed.
        ui.tap(FilesTestTags.EDIT)
        type("Mi versión")
        writeOnEngine(path, "Del agente")
        ui.tap(FilesTestTags.SAVE)
        ui.tap(FilesTestTags.OVERWRITE_KEEP_EDITING)
        ui.waitFor(hasTestTag(FilesTestTags.EDITOR) and hasText("Mi versión", substring = true))
        assertEquals("Del agente", engineCopy(path))
        ui.tap(FilesTestTags.SAVE)
        ui.tap(FilesTestTags.OVERWRITE)
        ui.waitFor(hasText("Mi versión"))
        assertEquals("Mi versión", engineCopy(path))

        // «Descartar cambios» leaves the editor without saving.
        ui.tap(FilesTestTags.EDIT)
        type("Tirada")
        ui.tap(FilesTestTags.CANCEL)
        ui.tap(EditorTestTags.DISCARD)
        ui.waitForTag(FilesTestTags.EDIT)
        ui.waitFor(hasText("Mi versión"))
        assertEquals("Mi versión", engineCopy(path))
        app.back()

        // An image and a binary file are only viewed.
        ui.tap(FilesTestTags.row("assets"))
        ui.tap(FilesTestTags.row("logo.png"))
        ui.waitForTag(FilesTestTags.IMAGE)
        compose.onNode(hasTestTag(FilesTestTags.EDIT)).assertDoesNotExist()
        app.back()
        ui.tap(FilesTestTags.row("voz.bin"))
        ui.waitForTag(FilesTestTags.PLACEHOLDER)
        compose.onNode(hasTestTag(FilesTestTags.EDIT)).assertDoesNotExist()
    }

    /** What the engine has at [path] now. */
    private fun engineCopy(path: String): String? = runBlocking {
        val sessionId = FakeHosts.ref(graph, app.hosts.first.id, "koecode").sessionId
        (graph.engineCalls.request(app.hosts.first.id, RpcMethods.FilesRead, FilesReadParams(sessionId = sessionId, path = path)) as ActionResult.Done).value.content
    }

    /** [text] written at [path] by another client (an agent, say). */
    private fun writeOnEngine(path: String, text: String) = runBlocking {
        val sessionId = FakeHosts.ref(graph, app.hosts.first.id, "koecode").sessionId
        val result = graph.engineCalls.request(app.hosts.first.id, RpcMethods.FilesWrite, FilesWriteParams(sessionId = sessionId, path = path, content = text))
        check(result is ActionResult.Done) { "files.write answered $result" }
    }

    private companion object {
        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
