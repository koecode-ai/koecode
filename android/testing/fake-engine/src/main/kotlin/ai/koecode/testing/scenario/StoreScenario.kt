// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.AgentUsage
import ai.koecode.koewire.ChatAssistant
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.ChatUser
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanFindingCounts
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanSpend
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepLaunch
import ai.koecode.koewire.PlanStepMetrics
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.Project
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.Question
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.QuestionRoute
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionKoeFootprint
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.Task
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskStatus
import ai.koecode.koewire.ToolDetail
import ai.koecode.koewire.WaitSignal
import ai.koecode.testing.engine.domain.FakeGit
import ai.koecode.testing.engine.domain.FakePlans
import ai.koecode.testing.fixtures.KoeWireFixtures
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/** The ids of «store» and «store-en» ([Scenarios.STORE]), the same in both. */
object StoreDemo {
    const val RECIPES = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b70"
    const val PHOTOS = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b71"
    const val API = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b72"
    const val SHOP = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b73"
    const val BLOG = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b74"
    const val PORTFOLIO = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b75"
    const val GARDEN = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b76"
    const val CARDS = "3d8f5b21-6c4e-4a7f-8b9c-2d3e4f5a6b77"

    private const val PLAN = "3d8f5b21-7000-4a7f-8b9c-2d3e4f5a6b70"
    private const val MINUTE = 60_000L

    /** The recipes' tasks, in every column. */
    fun tasks(english: Boolean): List<Task> {
        fun text(es: String, en: String) = if (english) en else es
        fun task(number: Int, title: String, status: TaskStatus = TaskStatus.Pending, priority: TaskPriority = TaskPriority.None) =
            KoeWireFixtures.task("3d8f5b21-800$number-4a7f-8b9c-2d3e4f5a6b70", title, status = status, priority = priority)
        return listOf(
            task(1, text("Probar la lista de recetas con 3G", "Test the recipe list on 3G"), priority = TaskPriority.High),
            task(2, text("Miniaturas en la vista de detalle", "Thumbnails in the detail view"), priority = TaskPriority.Medium),
            task(3, text("Compartir una receta con un enlace", "Share a recipe with a link")),
            task(4, text("Paginar las búsquedas", "Paginate the searches"), TaskStatus.InProgress),
            task(5, text("Lista de recetas: paginación y miniaturas", "Recipe list: pagination and thumbnails"), TaskStatus.Done),
            task(6, text("Modo oscuro", "Dark mode"), TaskStatus.Done),
        )
    }

    /** The recipes' repository: two files changed and one new. */
    fun files(english: Boolean): Map<String, FakeGit.FakeFile> {
        val list = if (english) "RecipeList" else "ListaRecetas"
        val fetch = if (english) "fetchRecipes" else "fetchRecetas"
        val before = "export function $list() {\n  const { data } = useQuery($fetch)\n  return <Grid items={data} />\n}\n"
        val after = "export function $list() {\n  const { data, next } = usePages($fetch, 20)\n  return <Grid items={data} onEnd={next} />\n}\n"
        val api = "export const $fetch = () => get('/recipes')\n"
        val paged = "export const $fetch = (page: number, size: number) =>\n  get('/recipes', { page, size })\n"
        return mapOf(
            "src/components/$list.tsx" to FakeGit.FakeFile(head = before, index = after, working = after),
            "src/api/${if (english) "recipes" else "recetas"}.ts" to FakeGit.FakeFile(head = api, index = api, working = paged),
            "src/components/Thumbnail.tsx" to FakeGit.FakeFile(head = null, index = null, working = "export const Thumbnail = ({ src }: Props) => <img src={src} loading=\"lazy\" />\n"),
            "package.json" to FakeGit.FakeFile(head = "{}\n", index = "{}\n", working = "{}\n"),
        )
    }

    /** A plan at work: its contract done, two of its three parallel steps running, and the review to come. */
    fun plan(projectId: String, now: Long, english: Boolean): Plan {
        fun text(es: String, en: String) = if (english) en else es
        fun id(number: Int) = "3d8f5b21-700$number-4a7f-8b9c-2d3e4f5a6b70"
        return Plan(
            id = PLAN, projectId = projectId, number = 1, title = text("Modo sin conexión", "Offline mode"),
            goal = text(
                "Las recetas guardadas se abren sin conexión, y los cambios se sincronizan al volver.",
                "Saved recipes open without a connection, and changes sync when it is back.",
            ),
            status = PlanStatus.Running, createdAt = now - 95 * MINUTE, startedAt = now - 80 * MINUTE,
            run = PlanRunInfo(branch = text("plan/1-modo-sin-conexion", "plan/1-offline-mode"), worktrees = emptyList()),
            spend = PlanSpend(agents = 4, usage = AgentUsage(wallClockMs = 74 * MINUTE, turns = 96, inputTokens = 0, outputTokens = 0)),
            steps = listOf(
                FakePlans.step(id(1), 1, text("Construir", "Build"), PlanStepStatus.Done, mode = PlanStepMode.Parallel),
                FakePlans.step(id(2), 2, text("Recetas sin conexión", "Recipes without a connection"), PlanStepStatus.Done, parent = id(1))
                    .by(CLAUDE, now, from = 80, to = 46),
                FakePlans.step(id(3), 3, text("Sincronizar al volver", "Sync when back online"), PlanStepStatus.Done, parent = id(1))
                    .by(CODEX, now, from = 80, to = 38),
                FakePlans.step(id(4), 4, text("Revisión del código", "Code review"), PlanStepStatus.Done, kind = PlanStepKind.Review)
                    .by(CODEX, now, from = 38, to = 26, findings = PlanFindingCounts(blocking = 1, notes = 0, preexisting = 0)),
                // The two steps the engine adds after a review that did not pass.
                FakePlans.step(id(5), 5, "Correct what review #4 found", PlanStepStatus.Running)
                    .by(CLAUDE, now, from = 26)
                    .copy(titleText = catalogText("plan_step_correction_title", "review" to 4), auto = true, reviewId = id(4)),
                FakePlans.step(id(6), 6, "Review the correction of #4", PlanStepStatus.Pending, kind = PlanStepKind.Review)
                    .by(CODEX, now)
                    .copy(titleText = catalogText("plan_step_correction_review_title", "review" to 4), auto = true, reviewId = id(4)),
            ),
        )
    }

    /** An agent of the plan by its catalogue id, with its model as a person reads it. */
    private data class Worker(val agent: String, val model: String)

    private val CLAUDE = Worker("claude_code", "Opus 5.6")
    private val CODEX = Worker("codex", "GPT-6.3 Astra")

    /** The step in [worker]'s hands, [from] and [to] minutes ago: with no [to] it is at work, and with neither it is to come. */
    private fun PlanStep.by(worker: Worker, now: Long, from: Long? = null, to: Long? = null, findings: PlanFindingCounts? = null) = copy(
        launch = PlanStepLaunch(agent = worker.agent, model = worker.model),
        startedAt = from?.let { now - it * MINUTE },
        finishedAt = to?.let { now - it * MINUTE },
        metrics = from?.let { PlanStepMetrics(agents = 1, agent = worker.agent, findings = findings) },
        usage = if (from != null && to != null) {
            AgentUsage(wallClockMs = (from - to) * MINUTE, turns = 24, inputTokens = 0, outputTokens = 0, models = listOf(worker.model))
        } else {
            null
        },
    )
}

/**
 * «store» and «store-en»: the store listing's demo, a recipes app and five other projects, all made up. The recipes
 * session has just finished a turn, its photos ask a question with Koe's note, its API is at work, the shop waits for a
 * permission and the blog carries Koe's footprint. The chats are this morning's, before the captures' 09:41,
 * except the photos', which is minutes old.
 */
internal fun Scenarios.store(fixtures: Map<String, Frame>, english: Boolean): Scenario {
    fun text(es: String, en: String) = if (english) en else es
    val minute = 60_000L
    val now = System.currentTimeMillis()
    val zone = ZoneId.systemDefault()
    val today = LocalDate.now(zone).atTime(LocalTime.of(9, 33)).atZone(zone)
    val morning = (if (today.toInstant().toEpochMilli() + 5 * minute < now) today else today.minusDays(1)).toInstant().toEpochMilli()
    val base = fixtures.message<SessionUpsert>("session.upsert").session.live()
    val folders = text("Proyectos", "Projects")
    fun project(number: Int, name: String, color: String, icon: String, folder: String, main: String) =
        fixtures.message<ProjectUpsert>("project.upsert@minimal").project.copy(
            id = "3d8f5b21-900$number-4a7f-8b9c-2d3e4f5a6b70", rev = 1, name = name, color = color, icon = icon, customIcon = null,
            rootDirectory = "/home/dev/$folders/$folder", contextUpdatedBy = null, contextUpdatedBySession = null, mainSessionId = main,
        )
    val recipes = project(1, text("Recetas", "Recipes"), "orange", "heart.fill", text("recetas", "recipes"), StoreDemo.RECIPES)
    val shop = project(2, text("Tienda online", "Online shop"), "blue", "cube.fill", text("tienda", "shop"), StoreDemo.SHOP)
    val blog = project(3, text("Blog de viajes", "Travel blog"), "green", "globe", "blog", StoreDemo.BLOG)
    val portfolio = project(4, "Portfolio", "purple", "photo.fill", "portfolio", StoreDemo.PORTFOLIO)
    val garden = project(5, text("Diario del huerto", "Garden diary"), "green", "leaf.fill", text("huerto", "garden"), StoreDemo.GARDEN)
    val cards = project(6, text("Juego de cartas", "Card game"), "red", "gamecontroller.fill", text("cartas", "cards"), StoreDemo.CARDS)

    fun session(id: String, name: String, order: Long, project: Project, change: Session.() -> Session = { this }) = base.copy(
        id = id, name = name, projectId = project.id, sortOrder = order, taskArea = null, isOrchestrator = false, agentSessionId = null,
        path = project.rootDirectory!!.replace("/home/dev", "~"), fullPath = project.rootDirectory!!, state = SessionState.Idle,
    ).change()

    val photosQuestion = Question(
        questions = listOf(
            QuestionItem(
                question = text("Hay 37 recetas sin foto. ¿Qué hago con sus miniaturas?", "37 recipes have no photo. What should I do with their thumbnails?"),
                header = text("Miniaturas", "Thumbnails"),
                options = listOf(
                    QuestionOption(text("Usar una imagen genérica", "Use a placeholder image"), text("La misma para todas las recetas sin foto.", "The same one for every recipe without a photo.")),
                    QuestionOption(text("Dejar el hueco vacío", "Leave the space empty"), text("La tarjeta se queda sin imagen.", "The card shows no image.")),
                    QuestionOption(text("Ocultar esas recetas", "Hide those recipes"), text("No salen en la lista hasta que tengan foto.", "They stay off the list until they have a photo.")),
                ),
            ),
        ),
        currentIndex = 0, answers = emptyList(),
    )
    val deploy = "npm run deploy:staging"
    val deployMessage = catalogText("permission_message", "message" to deploy)
    val deployOptions = KoeWireFixtures.permissionOptions(allowAlways = true)

    val sessions = listOf(
        session(StoreDemo.RECIPES, text("Recetas", "Recipes"), 0, recipes),
        session(StoreDemo.PHOTOS, text("Fotos", "Photos"), 1, recipes) {
            copy(
                state = SessionState.WaitingForUser, waitingFor = SessionWait(kind = SessionWaitKind.Question, signal = WaitSignal.Hook),
                waitingSince = now - 2 * minute, activity = SessionActivity.WaitingPermission,
                pendingPermission = PendingPermission(
                    requestId = "r-photos", toolUseId = "toolu_photos", tool = "AskUserQuestion",
                    message = catalogText("permission_message", "message" to ""), allowAlways = false, question = photosQuestion,
                    route = QuestionRoute.User, routedAt = now - minute,
                    koeNote = text(
                        "Yo usaría la imagen genérica: el diseño ya tiene una para las tarjetas vacías.",
                        "I'd use the placeholder: the design already has one for empty cards.",
                    ),
                ),
            )
        },
        session(StoreDemo.API, "API", 2, recipes) { copy(state = SessionState.Working, activity = SessionActivity.Working, currentTool = "Edit") },
        session(StoreDemo.SHOP, text("Tienda online", "Online shop"), 3, shop) {
            copy(
                state = SessionState.WaitingForUser, waitingFor = SessionWait(kind = SessionWaitKind.Permission, signal = WaitSignal.Hook),
                waitingSince = now - minute, activity = SessionActivity.WaitingPermission, currentTool = "Bash",
                pendingPermission = PendingPermission(
                    requestId = "r-shop", toolUseId = "toolu_shop", tool = "Bash", message = deployMessage, allowAlways = true, options = deployOptions,
                ),
            )
        },
        session(StoreDemo.BLOG, text("Blog de viajes", "Travel blog"), 4, blog) {
            copy(
                provider = AgentProvider.Codex, model = null, state = SessionState.Working, activity = SessionActivity.Working, currentTool = null,
                koeFootprint = SessionKoeFootprint.Koe, koeFootprintAt = now - 12 * minute,
            )
        },
        session(StoreDemo.PORTFOLIO, "Portfolio", 5, portfolio) { copy(provider = AgentProvider.Acp, agent = "gemini", model = null) },
        session(StoreDemo.GARDEN, text("Diario del huerto", "Garden diary"), 6, garden),
        session(StoreDemo.CARDS, text("Juego de cartas", "Card game"), 7, cards) {
            copy(state = SessionState.Working, activity = SessionActivity.Working, currentTool = "Bash")
        },
    )

    // The photos' turn is still open, and the chat counts its time from here.
    fun start(session: String) = if (session == StoreDemo.PHOTOS) now - 4 * minute else morning
    fun item(session: String, number: Int, seconds: Long, kind: ChatItemKind) =
        ChatItem(id = "$session-$number", sessionId = session, rev = 1, ts = start(session) + seconds * 1_000, kind = kind)
    fun user(session: String, number: Int, seconds: Long, words: String, voice: Boolean = true) = item(session, number, seconds, ChatItemKind.User)
        .copy(user = ChatUser(text = words, voice = voice, delivery = ChatUserDelivery.Delivered))
    fun assistant(session: String, number: Int, seconds: Long, words: String) =
        item(session, number, seconds, ChatItemKind.Assistant).copy(assistant = ChatAssistant(text = words))
    fun tool(session: String, number: Int, seconds: Long, name: String, about: String, input: String) =
        item(session, number, seconds, ChatItemKind.Tool).copy(
            tool = ChatTool(
                toolUseId = "$session-$number", name = name, input = mapOf(input to KoeValue.Str(about)), state = ChatToolState.Succeeded,
                detail = ToolDetail(primaryInfo = about.substringAfterLast('/')),
            ),
        )
    val list = text("ListaRecetas.tsx", "RecipeList.tsx")
    val calls = text("recetas.ts", "recipes.ts")

    val chats = mapOf(
        StoreDemo.RECIPES to listOf(
            user(StoreDemo.RECIPES, 1, 0, text("En el móvil la lista de recetas tarda mucho en cargar. ¿Puedes mirar por qué y arreglarlo?", "On the phone the recipe list takes ages to load. Can you find out why and fix it?")),
            tool(StoreDemo.RECIPES, 2, 6, "Read", "src/components/$list", "file_path"),
            tool(StoreDemo.RECIPES, 3, 9, "Read", "src/api/$calls", "file_path"),
            assistant(
                StoreDemo.RECIPES, 4, 24,
                text(
                    "La lista pide las 400 recetas de golpe y descarga cada foto a tamaño completo. Voy a paginarla de 20 en 20 y a usar miniaturas.",
                    "The list asks for all 400 recipes at once and downloads every photo at full size. I'll page it 20 at a time and use thumbnails.",
                ),
            ),
            tool(StoreDemo.RECIPES, 5, 60, "Edit", "src/components/$list", "file_path"),
            tool(StoreDemo.RECIPES, 6, 82, "Edit", "src/api/$calls", "file_path"),
            tool(StoreDemo.RECIPES, 7, 110, "Bash", "npm test", "command"),
            assistant(
                StoreDemo.RECIPES, 8, 131,
                text(
                    "Listo: ahora carga en menos de un segundo y los 42 tests pasan. ¿Lo pruebo también con una conexión lenta?",
                    "Done: it now loads in under a second and the 42 tests pass. Shall I try it on a slow connection too?",
                ),
            ),
            user(StoreDemo.RECIPES, 9, 180, text("Sí, pruébalo con 3G y, si va bien, haz el commit.", "Yes, try it on 3G and, if it's fine, commit it.")),
            tool(StoreDemo.RECIPES, 10, 196, "Bash", "npm run test:slow-3g", "command"),
            assistant(
                StoreDemo.RECIPES, 11, 240,
                text(
                    "Con 3G simulado carga en 1,4 segundos. He hecho el commit «Lista de recetas: paginación y miniaturas» en `main`.",
                    "On simulated 3G it loads in 1.4 seconds. I committed “Recipe list: pagination and thumbnails” to `main`.",
                ),
            ),
        ),
        StoreDemo.PHOTOS to listOf(
            user(StoreDemo.PHOTOS, 1, 0, text("Genera las miniaturas de todas las fotos.", "Generate the thumbnails for every photo.")),
            assistant(StoreDemo.PHOTOS, 2, 100, text("Ya tengo 363 de 400. Antes de seguir, una duda.", "363 of 400 are ready. One question before I go on.")),
        ),
        StoreDemo.API to listOf(
            user(StoreDemo.API, 1, 210, text("Pagina también las búsquedas.", "Paginate the searches too.")),
            assistant(StoreDemo.API, 2, 230, text("Voy con ello: uso el mismo cursor que en la lista.", "On it: I'll use the same cursor as the list.")),
        ),
        StoreDemo.SHOP to listOf(
            user(StoreDemo.SHOP, 1, 220, text("Sube el carrito nuevo a pruebas.", "Put the new cart on staging.")),
            assistant(StoreDemo.SHOP, 2, 260, text("Los tests pasan. Lo despliego en pruebas.", "The tests pass. Deploying it to staging.")),
            item(StoreDemo.SHOP, 3, 262, ChatItemKind.Permission).copy(
                permission = ChatPermission(requestId = "r-shop", tool = "Bash", message = deployMessage, toolUseId = "toolu_shop", options = deployOptions),
            ),
        ),
        StoreDemo.BLOG to listOf(
            user(StoreDemo.BLOG, 1, 100, text("Traduce al inglés las entradas de Japón.", "Translate the posts about Japan into Spanish."), voice = false),
        ),
        StoreDemo.GARDEN to listOf(
            user(StoreDemo.GARDEN, 1, 30, text("Avísame de cuándo toca regar.", "Remind me when it is time to water.")),
            assistant(StoreDemo.GARDEN, 2, 95, text("Hecho: la portada dice qué toca regar hoy.", "Done: the home page says what to water today.")),
        ),
        StoreDemo.CARDS to listOf(
            user(StoreDemo.CARDS, 1, 240, text("Añade una partida contra el ordenador.", "Add a game against the computer.")),
        ),
        StoreDemo.PORTFOLIO to listOf(
            user(StoreDemo.PORTFOLIO, 1, 20, text("Añade las fotos nuevas.", "Add the new photos."), voice = false),
            assistant(StoreDemo.PORTFOLIO, 2, 90, text("Hecho: hay 12 fotos nuevas en la portada.", "Done: 12 new photos on the home page.")),
        ),
    )
    return Scenario(
        name = if (english) Scenarios.STORE_EN else Scenarios.STORE,
        hostName = text("Estudio", "Studio"),
        projects = listOf(recipes, shop, blog, portfolio, garden, cards),
        sessions = sessions,
        chats = chats,
        language = if (english) Scenarios.ENGLISH else Scenarios.SPANISH,
    )
}
