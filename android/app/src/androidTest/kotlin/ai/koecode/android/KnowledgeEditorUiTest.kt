// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.EditorTestTags
import ai.koecode.testtags.KnowledgeEditorTestTags
import ai.koecode.testtags.KnowledgeTestTags
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * Editing the knowledge base on the emulator, against the fake KoeWire engine playing «demo»: a new note in the
 * project, a slug conflict that keeps the text, an edit with «Descartar cambios / Seguir editando», a change
 * of kind and a confirmed delete.
 */
@RunWith(Parameterized::class)
class KnowledgeEditorUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val graph = InstrumentationRegistry.getInstrumentation().targetContext.appGraph

    private fun type(tag: String, text: String) = compose.onNode(hasTestTag(tag)).performTextInput(text)

    @Test
    fun anEntryIsCreatedEditedConvertedAndDeleted() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        val projectId = graph.client.state.value.session(koecode)!!.projectId!!
        ui.openPlace(ProjectPlace.Knowledge)
        ui.waitForTag(KnowledgeTestTags.row(PROCEDURE))

        // A slug another entry has: the engine's conflict, said in the editor, and the text stays.
        ui.tap(KnowledgeTestTags.NEW)
        ui.tap(KnowledgeTestTags.NEW_NOTE)
        type(KnowledgeEditorTestTags.TITLE, TITLE)
        type(KnowledgeEditorTestTags.DESCRIPTION, "Cuándo leerla")
        type(KnowledgeEditorTestTags.BODY, "Primera versión")
        type(KnowledgeEditorTestTags.SLUG, "probar-en-el-emulador")
        ui.tap(KnowledgeEditorTestTags.SAVE)
        ui.waitForTag(KnowledgeEditorTestTags.ERROR)
        ui.waitFor(hasTestTag(KnowledgeEditorTestTags.BODY) and hasText("Primera versión", substring = true))

        // Without the slug it is created, the user's and reviewed, and shows in the list.
        compose.onNode(hasTestTag(KnowledgeEditorTestTags.SLUG)).performTextReplacement("")
        ui.tap(KnowledgeEditorTestTags.SAVE)
        ui.waitForTag(KnowledgeTestTags.row(TITLE))
        val scope = KnowledgeScopeRef.project(projectId)
        fun entry() = graph.client.state.value.engine(app.hosts.first.id)?.state?.knowledgeLists?.get(scope)?.entries?.firstOrNull { it.title == TITLE }
        pollUntil("the note in the state", UI_TIMEOUT_MS, 200) { entry()?.let { it.kind == KnowledgeKind.Note && it.reviewed } == true }

        // Editing: back with a change asks; «Seguir editando» keeps it, and «Guardar» saves it.
        ui.tap(KnowledgeTestTags.row(TITLE))
        ui.waitFor(hasText("Primera versión", substring = true))
        ui.tap(KnowledgeTestTags.EDIT)
        compose.onNode(hasTestTag(KnowledgeEditorTestTags.BODY)).performTextReplacement("Segunda versión")
        ui.tap(KnowledgeEditorTestTags.CANCEL)
        ui.tap(EditorTestTags.KEEP_EDITING)
        ui.waitFor(hasTestTag(KnowledgeEditorTestTags.BODY) and hasText("Segunda versión", substring = true))
        ui.tap(KnowledgeEditorTestTags.SAVE)
        ui.waitFor(hasText("Segunda versión", substring = true))
        ui.waitUntilGone(hasTestTag(KnowledgeEditorTestTags.SAVE))

        // «Descartar cambios» leaves without saving.
        ui.tap(KnowledgeTestTags.EDIT)
        compose.onNode(hasTestTag(KnowledgeEditorTestTags.BODY)).performTextReplacement("Tirada")
        ui.tap(KnowledgeEditorTestTags.CANCEL)
        ui.tap(EditorTestTags.DISCARD)
        ui.waitForTag(KnowledgeTestTags.EDIT)
        ui.waitFor(hasText("Segunda versión", substring = true))

        // Converted to a procedure: its skill name shows.
        ui.tap(KnowledgeTestTags.MORE)
        ui.tap(KnowledgeTestTags.SET_KIND)
        ui.waitForTag(KnowledgeTestTags.SKILL)
        pollUntil("the procedure in the state", UI_TIMEOUT_MS, 200) { entry()?.kind == KnowledgeKind.Procedure }

        // Deleted after confirming: back to the list, without it.
        ui.tap(KnowledgeTestTags.MORE)
        ui.tap(KnowledgeTestTags.DELETE)
        ui.tap(KnowledgeTestTags.DELETE_CONFIRM)
        ui.waitForTag(KnowledgeTestTags.row(PROCEDURE))
        ui.waitUntilGone(hasTestTag(KnowledgeTestTags.row(TITLE)))
    }

    private companion object {
        const val PROCEDURE = "Probar en el emulador"
        const val TITLE = "Nota de prueba"

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
