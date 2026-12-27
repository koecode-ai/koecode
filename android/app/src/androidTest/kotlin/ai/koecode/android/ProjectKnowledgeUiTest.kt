// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.FakeHosts.HostPair
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.guide.GuideIndex
import ai.koecode.android.feature.guide.GuidePage
import ai.koecode.android.feature.knowledge.KnowledgeTab
import ai.koecode.android.feature.knowledge.tab
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.testing.control.pollUntil
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.GuideTestTags
import ai.koecode.testtags.KnowledgeTestTags
import ai.koecode.testtags.ProjectHeaderTestTags
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.performTextInput
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.junit.runners.Parameterized

/**
 * The knowledge base on the emulator, against the fake KoeWire engine playing «demo»
 * (its entries: testing/fake-engine FakeDomain.demoKnowledge, global and of `koecode`'s project).
 *
 * scripts/check.sh runs it with the other UI tests (see SessionsAndChatUiTest for running it by hand).
 */
@RunWith(Parameterized::class)
class ProjectKnowledgeUiTest(private val pair: HostPair?) {

    @get:Rule(order = 0)
    val compose = createEmptyComposeRule()

    @get:Rule(order = 1)
    val app = FakeHostsRule(pair)
    private val ui = UiWaits(compose)

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val graph = context.appGraph

    @Test
    fun theKnowledgeIsListedSearchedReadAndMarkedReviewed() {
        val koecode = FakeHosts.ref(graph, app.hosts.first.id, "koecode")
        ui.openSession(koecode)
        val projectId = graph.client.state.value.session(koecode)!!.projectId!!
        ui.openPlace(ProjectPlace.Knowledge)

        // The project screens' header, with «?» to the guide's page on the knowledge base, and back.
        ui.waitFor(hasTestTag(ProjectHeaderTestTags.TITLE) and hasText(context.getString(R.string.knowledge_tab)))
        ui.tap(ProjectHeaderTestTags.HELP)
        ui.waitForTag(GuideTestTags.PAGE)
        // The page's title, from the guide's generated index.
        val title = GuideIndex.bundled(context.assets)!!.page(GuidePage.Knowledge)!!.title(context.getString(R.string.content_language))
        ui.waitFor(hasText(title))
        app.back()
        ui.waitForTag(KnowledgeTestTags.SEARCH)

        // The project's entries, then the global ones.
        ui.waitForTag(KnowledgeTestTags.row(PROCEDURE))
        ui.waitForTag(KnowledgeTestTags.row("Por qué MessagePack"))
        ui.tap(KnowledgeTestTags.tab(KnowledgeTab.Global))
        ui.waitUntilGone(hasTestTag(KnowledgeTestTags.row(PROCEDURE)))
        ui.waitForTag(KnowledgeTestTags.row("Publicar una versión"))
        ui.waitForTag(KnowledgeTestTags.row("Convenciones de commits"))

        // A search finds the project's entries too, case and accents ignored; clearing it shows the list.
        compose.onNode(hasTestTag(KnowledgeTestTags.SEARCH)).performTextInput("EMULADOR")
        ui.waitForTag(KnowledgeTestTags.row(PROCEDURE))
        ui.waitUntilGone(hasTestTag(KnowledgeTestTags.row("Publicar una versión")))
        ui.tap(KnowledgeTestTags.CLEAR)
        ui.waitUntilGone(hasTestTag(KnowledgeTestTags.row(PROCEDURE)))
        ui.waitForTag(KnowledgeTestTags.row("Convenciones de commits"))
        compose.onNode(hasTestTag(KnowledgeTestTags.SEARCH)).performTextInput("publicar version")
        ui.waitUntilGone(hasTestTag(KnowledgeTestTags.row("Convenciones de commits")))
        ui.waitForTag(KnowledgeTestTags.row("Publicar una versión"))
        ui.tap(KnowledgeTestTags.CLEAR)

        // The project's procedure: its skill name, its body, its file, and the banner until it is reviewed.
        ui.tap(KnowledgeTestTags.tab(KnowledgeTab.Project))
        ui.tap(KnowledgeTestTags.row(PROCEDURE))
        ui.waitFor(hasTestTag(KnowledgeTestTags.SKILL) and hasText("/project:probar-en-el-emulador"))
        ui.waitFor(hasText("Nunca en el Pixel.", substring = true))
        ui.waitFor(hasText("scripts/emulador.sh"))
        ui.tap(KnowledgeTestTags.MARK_REVIEWED)
        ui.waitUntilGone(hasTestTag(KnowledgeTestTags.BANNER))

        // The change came with the event: the list held in the state has it too.
        pollUntil("the entry reviewed in the state", UI_TIMEOUT_MS, 200) {
            graph.client.state.value.engine(app.hosts.first.id)?.state?.knowledgeLists?.get(KnowledgeScopeRef.project(projectId))
                ?.entries?.firstOrNull { it.title == PROCEDURE }?.reviewed == true
        }
        app.back()
        ui.waitForTag(KnowledgeTestTags.row(PROCEDURE))
    }

    private companion object {
        const val PROCEDURE = "Probar en el emulador"

        @JvmStatic
        @Parameterized.Parameters(name = "{0}")
        fun hosts(): List<HostPair?> = FakeHosts.parameters()
    }
}
