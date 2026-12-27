// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.ChatAssistant
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatUpsert
import ai.koecode.koewire.ChatUser
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.Frame
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.Project
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.ProviderCapability
import ai.koecode.koewire.Question
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionKind
import ai.koecode.koewire.SessionPatch
import ai.koecode.koewire.SessionRole
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.SessionUpsert
import ai.koecode.testing.engine.ContractFixtures
import ai.koecode.testing.engine.domain.FakeAlerts
import ai.koecode.testing.fixtures.KoeWireFixtures
import java.io.File

/**
 * What the fake engine starts with: its projects, its sessions and their chats, in KoeWire terms, served by
 * [ai.koecode.testing.engine.EngineScenario] and played by a [ScenarioScript].
 *
 * A plain demo: no `model`, `turn_origin` nor `web_view`, prompts typed (not voice), tools of the
 * history without their input, so the screens and their tests see the same lists every run. Ids are
 * lower case.
 */
data class Scenario(
    val name: String,
    /** The engine's `engine_name`. */
    val hostName: String,
    val projects: List<Project>,
    val sessions: List<Session>,
    /** Each session's chat, oldest first. */
    val chats: Map<String, List<ChatItem>>,
    /**
     * The language of its texts (BCP 47: `es`, `en`): the chats, the names, and the data the fake engine's
     * project areas seed ([ai.koecode.testing.engine.domain.FakeDomain.seed]).
     */
    val language: String = Scenarios.SPANISH,
    /**
     * The messages waiting for each session (`session.queue`), in delivery order; each session's `queued_messages`
     * counts them. The control's `queue_deliver` hands a session its next one.
     */
    val queues: Map<String, List<QueuedMessage>> = emptyMap(),
    /**
     * Koe's open escalations (`decision.list`), each an alert of family `escalation` in force
     * ([ai.koecode.testing.engine.domain.FakeAlerts]).
     */
    val escalations: List<ai.koecode.koewire.Decision> = emptyList(),
    /** The [escalations]' topics by id (the title of their alerts), which the engine keeps outside KoeWire. */
    val escalationTopics: Map<String, String> = emptyMap(),
    /** The session the first koe.ensure creates on an empty engine. */
    val initialKoe: Session? = null,
)

/**
 * The scenarios of the fake engine, built from the contract fixtures of `protocol/schema/koewire/fixtures`:
 *
 * - [DEMO] («demo»): two projects and five sessions. `koecode` idle with a finished turn (prompt, a tool
 *   with its diff, markdown with code, a list and a link); `api` waiting for a Bash permission; `web`
 *   waiting on a question with two parts (AskUserQuestion); `docs`, a Codex session (no terminal of its
 *   own) finished with an unread answer (`awaiting_reply_since`); `zsh`, a stopped shell.
 * - [DEMO_2] («demo-2»): a second engine, for the session list with two engines: one
 *   project, a session working with a tool and one (`infra`) asking one question with two options; and one
 *   escalation of Koe's with two options. Both answer from their notification. Its project has the plans of [PLANS].
 * - [DEMO_EN] and [DEMO_2_EN] («demo-en», «demo-2-en»): the same two in English, with the same ids. The tests
 *   play the Spanish ones.
 * - [STORE] and [STORE_EN] («store», «store-en»): a recipes app and five other made-up projects, for the Play
 *   listing's screenshots in each language ([store], docs/release/screenshots.md).
 * - [KOE_SESSIONS] («koe-sessions»): the engine's state of each session, its waiting messages, the blocks
 *   with their reason, Koe's footprint and escalations ([koeSessions]).
 * - [HOME] («home»): an engine with no sessions yet, no project and no other session: the app's empty home.
 * - [CHAT_THREAD] («chat-thread»): the chat's work thread, an ACP agent's and Claude Code's turn at three moments each
 *   ([chatThread]).
 * - [PLANS] («plans»): one project, «recetas», with one idle session and two long plans of steps: one running whose contract
 *   waits to be approved, and one completed and still to integrate (`FakeDomain.seed` gives them, from `LongPlan`).
 */
object Scenarios {
    const val DEMO = "demo"
    const val DEMO_2 = "demo-2"
    const val DEMO_EN = "demo-en"
    const val DEMO_2_EN = "demo-2-en"
    const val KOE_SESSIONS = "koe-sessions"
    const val HOME = "home"
    const val CHAT_THREAD = "chat-thread"
    const val PLANS = "plans"
    const val STORE = "store"
    const val STORE_EN = "store-en"

    val names: List<String> = listOf(DEMO, DEMO_2, DEMO_EN, DEMO_2_EN, KOE_SESSIONS, HOME, CHAT_THREAD, PLANS, STORE, STORE_EN)

    /** The languages of the scenarios' texts. */
    const val SPANISH = "es"
    const val ENGLISH = "en"

    // The sessions of «demo»: koecode and zsh are the fixtures' own ids.
    const val KOECODE = "6f9619ff-8b86-d011-b42d-00c04fc964ff"
    const val API = "3f2504e0-4f89-11d3-9a0c-0305e82c3301"
    const val WEB = "9b2c4d6e-1a3b-4c5d-8e9f-0a1b2c3d4e5f"
    const val DOCS = "c9bf9e57-1685-4c89-bafb-ff5af830be8a"
    const val ZSH = "1b4e28ba-2fa1-11d2-883f-0016d3cca427"
    const val PROJECT_KOECODE = "c56a4180-65aa-42ec-a945-5fd21dec0538"
    const val PROJECT_WEB = "0b1c2d3e-4f50-6172-8394-a5b6c7d8e9f0"

    /** The pending permission of `api` and the question of `web`. */
    const val PERMISSION_TOOL_USE_ID = "toolu_01ABC"
    const val QUESTION_TOOL_USE_ID = "toolu_01ASK"

    /** The requests of that permission and that question (`request_id`). */
    const val PERMISSION_REQUEST_ID = "r-api-1"
    const val QUESTION_REQUEST_ID = "r-web-1"

    // The sessions of «demo-2».
    const val BACKEND = "5a1e7c3b-2d4f-4e6a-8b9c-0d1e2f3a4b5c"
    const val INFRA = "7d8e9f0a-1b2c-4d3e-8f4a-5b6c7d8e9f0a"

    /** infra's question (its pending permission's `tool_use_id` and `request_id`), and «demo-2»'s escalation. */
    const val INFRA_QUESTION_TOOL_USE_ID = "toolu_infra_question"
    const val INFRA_REQUEST_ID = "r-infra-1"
    const val DEMO_2_ESCALATION = "d-demo2-restart"
    const val PROJECT_SERVER = "e4d3c2b1-a098-4765-b432-10fedcba9876"

    /** Koe's session in «home», its only one. */
    const val HOME_KOE = "8e5b1f2a-3c4d-4e6f-9a0b-1c2d3e4f5a70"

    /** The project of «plans». */
    const val PLANS_PROJECT = "7c9e6679-7425-40de-944b-e07fc1f90ae7"

    /** [name] built from the fixtures of [fixturesDir]. */
    fun named(name: String, fixturesDir: File = ContractFixtures.defaultDir()): Scenario {
        val fixtures = ContractFixtures.load(fixturesDir).associate { it.name to it.frame }
        return when (name) {
            DEMO -> demo(fixtures, DEMO, DemoTexts.SPANISH)
            DEMO_2 -> demo2(fixtures, DEMO_2, DemoTexts.SPANISH)
            DEMO_EN -> demo(fixtures, DEMO_EN, DemoTexts.ENGLISH)
            DEMO_2_EN -> demo2(fixtures, DEMO_2_EN, DemoTexts.ENGLISH)
            KOE_SESSIONS -> koeSessions(fixtures)
            HOME -> home(fixtures)
            CHAT_THREAD -> chatThread(fixtures)
            PLANS -> plans(fixtures)
            STORE -> store(fixtures, english = false)
            STORE_EN -> store(fixtures, english = true)
            else -> throw IllegalArgumentException("Unknown scenario '$name' (known: ${names.joinToString()})")
        }
    }

    private fun demo(fixtures: Map<String, Frame>, name: String, texts: DemoTexts): Scenario {
        val base = fixtures.message<SessionUpsert>("session.upsert").session.live().inFolders(texts)
        val shell = fixtures.message<SessionUpsert>("session.upsert@shell").session.copy(rev = 1).inFolders(texts)
        val fixtureProject = fixtures.message<ProjectUpsert>("project.upsert").project
        // Without the fixture's picture: the list shows the project's initial, as most projects have no picture.
        val koecodeProject = fixtureProject.copy(
            rev = 1, context = texts.projectContext ?: fixtureProject.context, rootDirectory = fixtureProject.rootDirectory?.let(texts::folder),
            image = null,
        )
        val webProject = fixtures.message<ProjectUpsert>("project.upsert@minimal").project.copy(rev = 1)
        val fixtureQuestion = fixtures.message<SessionPatch>("session.patch@question").changes.pendingPermission!!.question!!
        val question = texts.firstQuestion?.let { fixtureQuestion.copy(questions = listOf(it)) } ?: fixtureQuestion

        // The words of api's permission, the same in its pending permission and in its chat item.
        val apiPermission = catalogText("permission_message", "message" to "rm -rf build/")
        val apiOptions = KoeWireFixtures.permissionOptions(allowAlways = true)
        val koecode = base.copy(id = KOECODE, name = "koecode", projectId = PROJECT_KOECODE)
        val api = base.copy(
            id = API, name = "api", projectId = PROJECT_KOECODE, sortOrder = 1, taskArea = null, isOrchestrator = false,
            agentSessionId = null, activity = SessionActivity.WaitingPermission, currentTool = "Bash",
            pendingPermission = PendingPermission(
                requestId = PERMISSION_REQUEST_ID, toolUseId = PERMISSION_TOOL_USE_ID, tool = "Bash", message = apiPermission, allowAlways = true, options = apiOptions,
            ),
        )
        val web = base.copy(
            id = WEB, name = "web", projectId = PROJECT_WEB, path = texts.folder("~/Desarrollos/web"), fullPath = texts.folder("/home/dev/Desarrollos/web"),
            sortOrder = 2, taskArea = null, isOrchestrator = false, agentSessionId = null, activity = SessionActivity.WaitingPermission,
            pendingPermission = PendingPermission(
                requestId = QUESTION_REQUEST_ID,
                toolUseId = QUESTION_TOOL_USE_ID,
                tool = "AskUserQuestion",
                message = catalogText("permission_message", "message" to ""),
                allowAlways = false,
                question = Question(
                    questions = question.questions + texts.secondQuestion,
                    currentIndex = 0,
                    answers = emptyList(),
                ),
            ),
        )
        val docs = base.copy(
            id = DOCS, name = "docs", projectId = PROJECT_WEB, path = texts.folder("~/Desarrollos/web/docs"), fullPath = texts.folder("/home/dev/Desarrollos/web/docs"),
            sortOrder = 4, taskArea = null, isOrchestrator = false, agentSessionId = null, awaitingReplySince = T0 + 100_000,
            // A Codex session: no terminal of its own, so the app shows it as «Chat only».
            provider = AgentProvider.Codex, model = null,
            providerCapabilities = listOf(ProviderCapability.ToolDeny, ProviderCapability.AskUserQuestion, ProviderCapability.Resume),
        )

        val userFixture = fixtures.message<ChatUpsert>("chat.upsert@user_delivered").item
        val toolFixture = fixtures.message<ChatUpsert>("chat.upsert@tool_diff").item
        val permissionFixture = fixtures.message<ChatUpsert>("chat.upsert@permission").item
        fun user(session: String, id: String, ts: Long, text: String) = userFixture.copy(
            id = id, sessionId = session, rev = 1, ts = ts,
            user = ChatUser(text = text, voice = false, delivery = ChatUserDelivery.Delivered),
        )
        fun assistant(session: String, id: String, ts: Long, text: String) =
            ChatItem(id = id, sessionId = session, rev = 1, ts = ts, kind = ChatItemKind.Assistant, assistant = ChatAssistant(text = text))

        val chats = mapOf(
            KOECODE to listOf(
                user(KOECODE, "u-koecode-1", T0, texts.koecodePrompt),
                toolFixture.copy(sessionId = KOECODE, rev = 1, ts = T0 + 2_000, tool = toolFixture.tool!!.copy(agentId = null, input = null)),
                assistant(KOECODE, "a-koecode-1", T0 + 3_000, texts.koecodeAnswer),
            ),
            API to listOf(
                user(API, "u-api-1", T0 + 10_000, texts.apiPrompt),
                assistant(API, "a-api-1", T0 + 11_000, texts.apiAnswer),
                permissionFixture.copy(
                    sessionId = API, rev = 1, ts = T0 + 12_000,
                    permission = ChatPermission(
                        requestId = PERMISSION_REQUEST_ID,
                        tool = "Bash",
                        message = apiPermission,
                        toolUseId = PERMISSION_TOOL_USE_ID,
                        outcome = null,
                        options = apiOptions,
                    ),
                ),
            ),
            WEB to listOf(
                user(WEB, "u-web-1", T0 + 20_000, texts.webPrompt),
                assistant(WEB, "a-web-1", T0 + 21_000, texts.webAnswer),
            ),
            DOCS to listOf(
                user(DOCS, "u-docs-1", T0 + 90_000, texts.docsPrompt),
                assistant(DOCS, "a-docs-1", T0 + 99_000, texts.docsAnswer),
            ),
        )
        return Scenario(
            name = name,
            hostName = texts.hostName,
            projects = listOf(koecodeProject.copy(mainSessionId = KOECODE), webProject),
            sessions = listOf(koecode, api, web, shell, docs),
            chats = chats,
            language = texts.language,
        )
    }

    private fun demo2(fixtures: Map<String, Frame>, name: String, texts: DemoTexts): Scenario {
        val base = fixtures.message<SessionUpsert>("session.upsert").session.live()
        val project = fixtures.message<ProjectUpsert>("project.upsert@minimal").project.copy(
            id = PROJECT_SERVER, rev = 1, name = texts.serverProject, color = "green", icon = "server.rack", customIcon = null,
            rootDirectory = "/srv/app", contextUpdatedBy = null, contextUpdatedBySession = null,
        )
        val backend = base.copy(
            id = BACKEND, name = "backend", projectId = PROJECT_SERVER, path = "/srv/app", fullPath = "/srv/app", taskArea = null,
            isOrchestrator = false, agentSessionId = null, activity = SessionActivity.Working, currentTool = "Bash",
        )
        // infra asks one question with two options: its notification answers it with a button.
        val infra = backend.copy(
            id = INFRA, name = "infra", sortOrder = 1, activity = SessionActivity.WaitingPermission, currentTool = null,
            pendingPermission = PendingPermission(
                requestId = INFRA_REQUEST_ID,
                toolUseId = INFRA_QUESTION_TOOL_USE_ID,
                tool = "AskUserQuestion",
                message = catalogText("permission_message", "message" to ""),
                allowAlways = false,
                question = Question(questions = listOf(texts.secondQuestion), currentIndex = 0, answers = emptyList()),
            ),
        )
        return Scenario(
            name = name,
            hostName = texts.serverHostName,
            projects = listOf(project),
            sessions = listOf(backend, infra),
            chats = mapOf(
                BACKEND to listOf(
                    ChatItem(
                        id = "u-backend-1", sessionId = BACKEND, rev = 1, ts = T0, kind = ChatItemKind.User,
                        user = ChatUser(text = texts.backendPrompt, voice = false, delivery = ChatUserDelivery.Delivered),
                    ),
                ),
            ),
            language = texts.language,
            // One escalation of Koe's with two options, answered from its notification or from «Lo que te espera».
            escalations = listOf(
                FakeAlerts.escalation(
                    DEMO_2_ESCALATION, texts.escalationTitle, texts.escalationContext, createdAt = T0 + 200_000,
                    options = texts.escalationOptions, sessionId = BACKEND, projectId = PROJECT_SERVER,
                ),
            ),
        )
    }

    /** «home»: no sessions until the first tap, outside every project, its chat empty. */
    private fun home(fixtures: Map<String, Frame>): Scenario {
        val koe = fixtures.message<SessionUpsert>("session.upsert").session.live().copy(
            id = HOME_KOE, name = "Koe", projectId = null, path = "~/KoeCode/Koe", fullPath = "/home/dev/KoeCode/Koe",
            taskArea = null, isOrchestrator = true, role = SessionRole.Orchestrator, agentSessionId = null,
        )
        return Scenario(name = HOME, hostName = "MacBook-Pro", projects = emptyList(), sessions = emptyList(), chats = emptyMap(), initialKoe = koe)
    }

    /** «plans»: the project of the long plans, with the session that gives it its folder. */
    private fun plans(fixtures: Map<String, Frame>): Scenario {
        val project = fixtures.message<ProjectUpsert>("project.upsert@minimal").project.copy(
            id = PLANS_PROJECT, rev = 1, name = "recetas", color = "orange", icon = "fork.knife", customIcon = null,
            rootDirectory = "/home/dev/Desarrollos/recetas", contextUpdatedBy = null, contextUpdatedBySession = null,
            mainSessionId = KOECODE,
        )
        val session = fixtures.message<SessionUpsert>("session.upsert").session.live().copy(
            name = "recetas", projectId = project.id, path = "~/Desarrollos/recetas", fullPath = "/home/dev/Desarrollos/recetas",
            taskArea = null,
        )
        return Scenario(name = PLANS, hostName = "estudio", projects = listOf(project), sessions = listOf(session), chats = emptyMap())
    }

    /** The session in [texts]' folders (the fixtures' are Spanish: `~/Desarrollos/…`). */
    private fun Session.inFolders(texts: DemoTexts) = copy(path = texts.folder(path), fullPath = texts.folder(fullPath))

    /** The fixture's session as a running, idle one: no turn under way, nothing pending, none of the optional fields. */
    internal fun Session.live() = copy(
        rev = 1,
        kind = SessionKind.Agent,
        model = null,
        status = SessionStatus.Running,
        activity = SessionActivity.Idle,
        turnOrigin = null,
        currentTool = null,
        activeSubagentIds = emptyList(),
        pendingPermission = null,
        awaitingReplySince = null,
        holdingPeerMessage = false,
        webView = null,
        providerCapabilities = providerCapabilities.orEmpty() + ProviderCapability.AgentTerminal,
    )

    internal inline fun <reified M> Map<String, Frame>.message(name: String): M =
        (this[name] ?: error("No fixture $name")).message as? M ?: error("Fixture $name is not a ${M::class.simpleName}")

    /** The scenario's clock: its chats happened on 2025-11-10 (whole seconds). */
    const val T0 = 1_762_780_800_000L
}

/**
 * The texts of the demo scenarios in one language: what the chats say, the hosts' names and the folders.
 * The fixtures' own texts (the project's context, the question) are Spanish; null keeps them.
 */
private class DemoTexts(
    val language: String,
    val hostName: String,
    val serverHostName: String,
    val serverProject: String,
    /** `Desarrollos`, the developer's folder in the fixtures' paths, in this language. */
    val developerFolder: String,
    val projectContext: String?,
    val firstQuestion: QuestionItem?,
    val secondQuestion: QuestionItem,
    val koecodePrompt: String,
    val koecodeAnswer: String,
    val apiPrompt: String,
    val apiAnswer: String,
    val webPrompt: String,
    val webAnswer: String,
    val docsPrompt: String,
    val docsAnswer: String,
    val backendPrompt: String,
    /** «demo-2»'s escalation: its title, its context and its two options. */
    val escalationTitle: String,
    val escalationContext: String,
    val escalationOptions: List<String>,
) {
    /** [path] with the fixtures' `Desarrollos` folder in this language. */
    fun folder(path: String): String = path.replace("/$FIXTURES_FOLDER", "/$developerFolder")

    companion object {
        private const val FIXTURES_FOLDER = "Desarrollos"

        val SPANISH = DemoTexts(
            language = Scenarios.SPANISH,
            hostName = "estudio",
            serverHostName = "servidor",
            serverProject = "Servidor",
            developerFolder = FIXTURES_FOLDER,
            projectContext = null,
            firstQuestion = null,
            secondQuestion = QuestionItem(
                question = "¿Con migraciones?",
                header = "Migraciones",
                options = listOf(QuestionOption(label = "Sí", description = "Con un fichero por cambio"), QuestionOption(label = "No")),
            ),
            koecodePrompt = "Arregla el test de a.go",
            koecodeAnswer = """Listo: el test pasa.

- `a()` devuelve **2**
- He ejecutado `go test ./...`

```go
func a() int {
    return 2
}
```

Más en [la guía de tests](https://koecode.ai/docs/tests).""",
            apiPrompt = "Limpia la build y vuelve a compilar",
            apiAnswer = "Primero borro `build/`.",
            webPrompt = "Añade una base de datos",
            webAnswer = "Antes, un par de preguntas.",
            docsPrompt = "Resume el README",
            docsAnswer = """El README explica:

1. Cómo emparejar un motor
2. Cómo abrir una sesión
3. Cómo responder permisos""",
            backendPrompt = "Pasa los tests de integración",
            escalationTitle = "¿Reinicio el servidor esta noche?",
            escalationContext = "La actualización del sistema lo pide; de noche nadie lo usa.",
            escalationOptions = listOf("Esta noche", "Mañana"),
        )

        val ENGLISH = DemoTexts(
            language = Scenarios.ENGLISH,
            hostName = "studio",
            serverHostName = "server",
            serverProject = "Server",
            developerFolder = "Developer",
            projectContext = "Voice app for Claude Code.",
            firstQuestion = QuestionItem(
                question = "Which database?",
                header = "Database",
                options = listOf(QuestionOption(label = "Postgres", description = "Relational"), QuestionOption(label = "SQLite")),
            ),
            secondQuestion = QuestionItem(
                question = "With migrations?",
                header = "Migrations",
                options = listOf(QuestionOption(label = "Yes", description = "One file per change"), QuestionOption(label = "No")),
            ),
            koecodePrompt = "Fix the test in a.go",
            koecodeAnswer = """Done: the test passes.

- `a()` returns **2**
- I ran `go test ./...`

```go
func a() int {
    return 2
}
```

More in [the testing guide](https://koecode.ai/docs/tests).""",
            apiPrompt = "Clean the build and compile again",
            apiAnswer = "First I delete `build/`.",
            webPrompt = "Add a database",
            webAnswer = "First, a couple of questions.",
            docsPrompt = "Summarize the README",
            docsAnswer = """The README explains:

1. How to pair an engine
2. How to open a session
3. How to answer permissions""",
            backendPrompt = "Run the integration tests",
            escalationTitle = "Shall I restart the server tonight?",
            escalationContext = "The system update needs it; nobody uses it at night.",
            escalationOptions = listOf("Tonight", "Tomorrow"),
        )
    }
}
