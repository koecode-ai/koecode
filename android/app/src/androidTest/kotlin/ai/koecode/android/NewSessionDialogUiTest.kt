// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.feature.sessions.AgentChoice
import ai.koecode.android.feature.sessions.AgentIcon
import ai.koecode.android.feature.sessions.AgentOptions
import ai.koecode.android.feature.sessions.AgentStatus
import ai.koecode.android.feature.sessions.CreateSessionDialog
import ai.koecode.android.feature.sessions.CreateTarget
import ai.koecode.android.feature.sessions.NewProjectDraft
import ai.koecode.android.feature.sessions.ProjectChoice
import ai.koecode.android.feature.sessions.StartingAgent
import ai.koecode.connection.CallException
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.state.ActionResult
import ai.koecode.state.EngineStatus
import ai.koecode.state.SessionRef
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.ui.theme.KoeCodeTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * «Nueva sesión» with an engine's catalogue, on an emulator or a device: the agent in a drop-down that starts on the
 * engine's default agent of sessions, its menu with the installed agents and their icons (the logos of Claude Code and
 * OpenCode), «Más agentes…» to Settings › Agentes of that engine, and the folder that decides
 * the project (the innermost one, named under it); a folder in no project goes to «Nuevo proyecto…» with it and comes
 * back with everything as it was, in that project, pending: «Crear» makes the project with the session as its main one.
 */
@RunWith(AndroidJUnit4::class)
class NewSessionDialogUiTest {

    @get:Rule
    val compose = createComposeRule()

    private fun text(id: Int, vararg args: Any) = InstrumentationRegistry.getInstrumentation().targetContext.getString(id, *args)

    private val agents = AgentOptions.Catalog(
        listOf(
            AgentChoice("claude_code", "Claude Code", AgentIcon("claude_code"), AgentStatus.Available),
            AgentChoice("opencode", "OpenCode", AgentIcon("opencode"), AgentStatus.Available),
            AgentChoice("fake-acp", "Fake ACP", AgentIcon("fake-acp"), AgentStatus.Available),
        ),
        starting = StartingAgent.Agent("claude_code"),
    )

    private val koecode = ProjectChoice("p1", "koecode", "/home/me/koecode")
    private val app = ProjectChoice("p2", "App", "/home/me/koecode/App")

    private data class Created(val engineId: String, val projectId: String, val name: String, val agent: String?, val subfolder: String)

    /** A project made with its main session: the draft and the form's session. */
    private data class Made(val engineId: String, val project: NewProjectDraft, val name: String, val agent: String?, val subfolder: String)

    private class Engine(projects: List<ProjectChoice>, agents: AgentOptions) {
        var target by mutableStateOf(CreateTarget("e1", "Studio", projects, agents))
        val created = mutableListOf<Created>()
        val projectsMade = mutableListOf<Made>()
        val more = mutableListOf<String>()

        /** What the next `project.create` answers; null: done, as the engine does. */
        var refusal: ActionResult<SessionRef>? = null

        /**
         * `project.create` with its main session, as the engine does: both made together and in the state once it
         * answers, the main session's address answered. Refused, nothing is made.
         */
        fun createProject(engineId: String, project: NewProjectDraft, name: String, agent: String?, subfolder: String): ActionResult<SessionRef> {
            refusal?.let {
                refusal = null
                return it
            }
            projectsMade += Made(engineId, project, name, agent, subfolder)
            target = target.copy(projects = target.projects + ProjectChoice("p-new", project.name, project.folder))
            return ActionResult.Done(SessionRef(engineId, "s-main"))
        }
    }

    private fun show(engine: Engine, startFolder: String = "") {
        compose.setContent {
            KoeCodeTheme(darkTheme = true) {
                CreateSessionDialog(
                    targets = listOf(engine.target),
                    onAgents = {},
                    onCreate = { engineId, projectId, name, agent, subfolder ->
                        engine.created += Created(engineId, projectId, name, agent, subfolder)
                    },
                    onCreateInNewProject = { engineId, project, name, agent, subfolder -> engine.createProject(engineId, project, name, agent, subfolder) },
                    onMoreAgents = { engine.more += it },
                    onDismiss = {},
                    startFolder = { startFolder },
                )
            }
        }
    }

    @Test
    fun theInstalledAgentsAreChosenAndMoreAgentsOpensTheEngineSettings() {
        val engine = Engine(listOf(koecode), agents)
        show(engine, startFolder = "/home/me/koecode")
        // Closed, the field shows the engine's default agent; the menu lists the others.
        compose.onNodeWithTag(SessionsTestTags.AGENT).assertTextContains("Claude Code")
        compose.onNodeWithTag(SessionsTestTags.agent("fake-acp")).assertDoesNotExist()
        compose.onNodeWithTag(SessionsTestTags.FOLDER_PLACE).performScrollTo().assertTextEquals(text(R.string.new_session_in_project, "koecode"))

        compose.onNodeWithTag(SessionsTestTags.AGENT).performScrollTo().performClick()
        compose.onNodeWithTag(SessionsTestTags.agent("claude_code")).assertIsSelected()
        compose.onNodeWithTag(SessionsTestTags.agent("fake-acp")).assertIsDisplayed()
        compose.onNodeWithTag(SessionsTestTags.agent("opencode")).performClick()
        compose.onNodeWithTag(SessionsTestTags.agent("opencode")).assertDoesNotExist()
        compose.onNodeWithTag(SessionsTestTags.AGENT).assertTextContains("OpenCode")
        compose.onNodeWithTag(SessionsTestTags.CREATE).performClick()
        assertEquals(listOf(Created("e1", "p1", "", "opencode", "")), engine.created)

        compose.onNodeWithTag(SessionsTestTags.MORE_AGENTS).performScrollTo().performClick()
        assertEquals(listOf("e1"), engine.more)
    }

    @Test
    fun itStartsOnTheEnginesDefaultAgentWhateverItsPlaceInTheCatalogue() {
        val engine = Engine(listOf(koecode), agents.copy(starting = StartingAgent.Agent("fake-acp")))
        show(engine, startFolder = "/home/me/koecode")
        compose.onNodeWithTag(SessionsTestTags.AGENT).assertTextContains("Fake ACP")
        compose.onNodeWithTag(SessionsTestTags.CREATE).performClick()
        // Shown, not chosen: the engine is left to start on it.
        assertEquals(listOf(Created("e1", "p1", "", null, "")), engine.created)
    }

    @Test
    fun itStartsOnTheFoldersProjectsAgentUntilOneIsChosenByHand() {
        val hidden = agents.copy(hidden = listOf(AgentChoice("codex", "Codex", AgentIcon("codex"), AgentStatus.Available)))
        val engine = Engine(listOf(koecode.copy(starting = StartingAgent.Agent("codex")), app.copy(starting = StartingAgent.Agent("opencode"))), hidden)
        show(engine, startFolder = "/home/me/koecode")
        compose.onNodeWithTag(SessionsTestTags.AGENT).assertTextContains("Codex")
        compose.onNodeWithTag(SessionsTestTags.CREATE).performClick()
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performScrollTo().performTextReplacement("/home/me/koecode/App")
        compose.onNodeWithTag(SessionsTestTags.AGENT).performScrollTo().assertTextContains("OpenCode")
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performScrollTo().performTextReplacement("/home/me")
        compose.onNodeWithTag(SessionsTestTags.AGENT).performScrollTo().assertTextContains("Claude Code")

        compose.onNodeWithTag(SessionsTestTags.AGENT).performClick()
        compose.onNodeWithTag(SessionsTestTags.agent("fake-acp")).performClick()
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performScrollTo().performTextReplacement("/home/me/koecode")
        compose.onNodeWithTag(SessionsTestTags.AGENT).performScrollTo().assertTextContains("Fake ACP")
        compose.onNodeWithTag(SessionsTestTags.CREATE).performClick()
        assertEquals(listOf(Created("e1", "p1", "", null, ""), Created("e1", "p1", "", "fake-acp", "")), engine.created)
    }

    @Test
    fun theFolderDecidesTheProjectTheInnermostOne() {
        val engine = Engine(listOf(koecode, app), agents)
        show(engine)
        compose.onNodeWithTag(SessionsTestTags.CREATE).assertIsNotEnabled()
        // The roots complete what is typed.
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performScrollTo().performTextInput("/home/me/k")
        compose.onNodeWithTag(SessionsTestTags.folderSuggestion("p2")).performScrollTo().performClick()
        compose.onNodeWithTag(SessionsTestTags.FOLDER_PLACE).performScrollTo().assertTextEquals(text(R.string.new_session_in_project, "App"))
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performTextReplacement("/home/me/koecode/App/macOS")
        compose.onNodeWithTag(SessionsTestTags.FOLDER_PLACE).assertTextEquals(text(R.string.new_session_in_project, "App"))
        compose.onNodeWithTag(SessionsTestTags.CREATE).assertIsEnabled().performClick()
        assertEquals(listOf(Created("e1", "p2", "", null, "macOS")), engine.created)
    }

    @Test
    fun aFolderInNoProjectMakesOneAndComesBackAsItWas() {
        val engine = Engine(listOf(koecode), agents)
        show(engine)
        compose.onNodeWithText(text(R.string.session_name)).performTextInput("api")
        compose.onNodeWithTag(SessionsTestTags.AGENT).performScrollTo().performClick()
        compose.onNodeWithTag(SessionsTestTags.agent("fake-acp")).performClick()
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performScrollTo().performTextInput("/srv/site/")
        compose.onNodeWithTag(SessionsTestTags.FOLDER_PLACE).performScrollTo().assertTextEquals(text(R.string.new_session_folder_no_project))
        compose.onNodeWithTag(SessionsTestTags.CREATE).assertIsNotEnabled()

        compose.onNodeWithTag(SessionsTestTags.NEW_PROJECT).performScrollTo().performClick()
        compose.onNodeWithTag(SessionsTestTags.PROJECT_NAME).assertTextContains("site")
        compose.onNodeWithTag(SessionsTestTags.PROJECT_FOLDER).assertTextContains("/srv/site/")
        compose.onNodeWithTag(SessionsTestTags.CREATE_PROJECT).performClick()
        compose.waitForIdle()
        // Only drafted: nothing on the engine yet.
        assertEquals(emptyList<Made>(), engine.projectsMade)

        // Back in «Nueva sesión»: its name, agent and folder as they were, now in the new project, pending.
        compose.onNodeWithTag(SessionsTestTags.AGENT).performScrollTo().assertTextContains("Fake ACP")
        compose.onNodeWithTag(SessionsTestTags.FOLDER_PLACE).performScrollTo().assertTextEquals(text(R.string.new_session_in_new_project, "site"))
        compose.onNodeWithTag(SessionsTestTags.CREATE).performClick()
        compose.waitForIdle()
        // One `project.create` carrying the session: no `session.create`.
        assertEquals(listOf(Made("e1", NewProjectDraft("site", "/srv/site"), "api", "fake-acp", "")), engine.projectsMade)
        assertEquals(emptyList<Created>(), engine.created)
    }

    @Test
    fun aProjectTheEngineRefusesWithTheSessionKeepsTheFormAndSaysWhy() {
        val engine = Engine(listOf(koecode), agents)
        show(engine, startFolder = "/srv/site")
        compose.onNodeWithTag(SessionsTestTags.NEW_PROJECT).performScrollTo().performClick()
        compose.onNodeWithTag(SessionsTestTags.CREATE_PROJECT).performClick()
        compose.waitForIdle()

        engine.refusal = ActionResult.Failed(CallException.Remote("project.create", RpcError(RpcErrorCode.InvalidParams, "bad folder")))
        compose.onNodeWithTag(SessionsTestTags.CREATE).performClick()
        compose.waitForIdle()
        // The form stays, in the pending project, and says why; nothing was made.
        compose.onNodeWithTag(SessionsTestTags.PROJECT_PROBLEM).performScrollTo().assertTextEquals(text(R.string.new_session_invalid_folder))
        compose.onNodeWithTag(SessionsTestTags.FOLDER_PLACE).assertTextEquals(text(R.string.new_session_in_new_project, "site"))
        assertEquals(emptyList<Made>(), engine.projectsMade)

        // Again: made, with the project's name for the session (none typed).
        compose.onNodeWithTag(SessionsTestTags.CREATE).performClick()
        compose.waitForIdle()
        assertEquals(listOf(Made("e1", NewProjectDraft("site", "/srv/site"), "", null, "")), engine.projectsMade)
        assertEquals(emptyList<Created>(), engine.created)
    }

    @Test
    fun anEngineDownOffersNothingToChooseExplainsItAndNeverSwitchesAlone() {
        val studio = CreateTarget("e1", "Studio", listOf(koecode), agents)
        val down = CreateTarget(
            "e2",
            "Down",
            emptyList(),
            status = EngineStatus.Unreachable,
            notice = ai.koecode.connection.engine.ConnectionNotice.Failed(ai.koecode.connection.ConnectionReason.Unreachable),
        )
        var targets by mutableStateOf(listOf(studio, down))
        val retried = mutableListOf<String>()
        compose.setContent {
            KoeCodeTheme(darkTheme = true) {
                CreateSessionDialog(
                    targets = targets,
                    onAgents = {},
                    onCreate = { _, _, _, _, _ -> },
                    onCreateInNewProject = { _, _, _, _, _ -> ActionResult.NotConnected },
                    onMoreAgents = {},
                    onDismiss = {},
                    initialEngine = "e2",
                    onRetry = { retried += it },
                )
            }
        }
        // «Motor» first, both engines with their state's dot; it starts on the one down.
        compose.onNodeWithTag(SessionsTestTags.createEngine("e1"), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag(SessionsTestTags.createEngine("e2"), useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag(SessionsTestTags.CREATE_OFFLINE).assertIsDisplayed()
        compose.onNodeWithTag(SessionsTestTags.FOLDER).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.session_name)).assertDoesNotExist()
        compose.onNodeWithTag(SessionsTestTags.AGENT).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.host_status_unreachable)).assertIsDisplayed()
        compose.onNodeWithTag(SessionsTestTags.CREATE_OFFLINE_NOTE).assertTextEquals(text(R.string.new_session_engine_offline_other))
        compose.onNodeWithTag(SessionsTestTags.CREATE).assertIsNotEnabled()
        compose.onNodeWithTag(SessionsTestTags.CREATE_OFFLINE_ACTION).performScrollTo().performClick()
        assertEquals(listOf("e2"), retried)

        // Another engine chosen: its projects and agents, and it can create there.
        compose.onNodeWithText("Studio").performClick()
        compose.onNodeWithTag(SessionsTestTags.CREATE_OFFLINE).assertDoesNotExist()
        compose.onNodeWithTag(SessionsTestTags.AGENT).assertTextContains("Claude Code")
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performScrollTo().performTextInput("/home/me/koecode")
        compose.onNodeWithTag(SessionsTestTags.CREATE).assertIsEnabled()

        // Studio drops with the dialog open: still on Studio, explained; back up, its fields again, as they were.
        targets = listOf(studio.copy(projects = emptyList(), status = EngineStatus.Reconnecting, notice = ai.koecode.connection.engine.ConnectionNotice.Reconnecting), down)
        compose.onNodeWithTag(SessionsTestTags.CREATE_OFFLINE).assertIsDisplayed()
        compose.onNodeWithTag(SessionsTestTags.CREATE).assertIsNotEnabled()
        targets = listOf(studio, down)
        compose.onNodeWithTag(SessionsTestTags.CREATE_OFFLINE).assertDoesNotExist()
        compose.onNodeWithTag(SessionsTestTags.FOLDER).performScrollTo().assertTextContains("/home/me/koecode")
        compose.onNodeWithTag(SessionsTestTags.CREATE).assertIsEnabled()
    }
}
