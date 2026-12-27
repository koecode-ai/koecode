// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.KoeJson
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.AgentUsage
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanSpend
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.KnowledgeAuthor
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.koewire.ProjectProcessState
import ai.koecode.koewire.TaskPriority
import ai.koecode.koewire.TaskScope
import ai.koecode.koewire.TaskStatus
import ai.koecode.testing.engine.FakeEngine
import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.testing.scenario.Scenario
import ai.koecode.testing.scenario.Scenarios
import ai.koecode.testing.scenario.StoreDemo
import ai.koecode.testing.scenario.catalogText
import java.awt.image.BufferedImage
import java.io.ByteArrayOutputStream
import java.io.File
import javax.imageio.ImageIO

/**
 * The project areas a fake engine serves beyond the sessions: one backend per
 * area, each answering its RPCs and telling its events.
 */
class FakeDomain(engine: FakeEngine, private val wallClock: () -> Long = System::currentTimeMillis) {
    /** The sessions and projects every backend looks up. */
    val projects = FakeProjects()
    val tasks = FakeTasks(engine, wallClock)
    val git = FakeGit(engine, projects)
    val files = FakeFiles(engine, git, projects)
    val knowledge = FakeKnowledge(engine, projects, wallClock)
    val processes = FakeProcesses(engine, projects, wallClock)
    val plans = FakePlans(engine, wallClock)
    val alerts = FakeAlerts(engine, wallClock)
    val agents = FakeAgents(engine)
    private val mcp = if (System.getenv("KOECODE_FAKE_MCP") == "1") FakeMcp(engine) else null

    /**
     * Gives [scenario]'s first project the demo's data (the emulator's tests and screenshots), its tasks
     * and repository in the scenario's language. The knowledge stays in Spanish: no screenshot shows it.
     */
    fun seed(scenario: Scenario) {
        projects.follow(scenario)
        agents.reset()
        if (scenario.name == Scenarios.DEMO) mcp?.seed()
        val project = scenario.projects.firstOrNull() ?: return
        val scope = FakeTasks.Scope(TaskScope.Project, project.id)
        tasks.sessionAreas = { asked -> if (asked == scope) scenario.sessions.mapNotNull { it.taskArea } else emptyList() }
        val english = scenario.language == Scenarios.ENGLISH
        val store = scenario.name == Scenarios.STORE || scenario.name == Scenarios.STORE_EN
        tasks.seed(scope, if (store) StoreDemo.tasks(english) else if (english) DEMO_TASKS_EN else DEMO_TASKS)

        val folder = scenario.sessions.firstOrNull { it.projectId == project.id }?.fullPath
        if (folder != null) git.seed(folder, "main", if (store) StoreDemo.files(english) else if (english) DEMO_FILES_EN else DEMO_FILES)
        files.seed(
            folder?.let { root -> DEMO_OTHER_FILES.mapKeys { (path, _) -> "$root/$path" } }.orEmpty(),
            slowly = folder?.let { root -> DEMO_SLOW_FILES.map { "$root/$it" }.toSet() }.orEmpty(),
            outside = mapOf(DEMO_OUTSIDE_FILE to DEMO_OUTSIDE_TEXT.toByteArray()),
        )

        knowledge.seed(demoKnowledge(project.id, wallClock()))

        processes.seed(demoProcesses(project.id))

        if (scenario.name == Scenarios.PLANS || scenario.name == Scenarios.DEMO_2) {
            for (moment in LongPlan.Moment.entries) plans.seed(LongPlan.plan(project.id, moment, wallClock()))
            plans.full = LongPlan::full
        } else if (store) {
            plans.seed(StoreDemo.plan(project.id, wallClock(), english))
        } else if (!seedPlansFile(project.id, scenario)) {
            plans.seed(demoPlan(project.id, wallClock(), english))
            plans.seed(demoEmptyPlan(project.id, wallClock(), english))
        }

        alerts.seed(scenario.escalations, scenario.escalationTopics)
    }

    /** Captures with real plans: `KOECODE_FAKE_PLANS_FILE` (a JSON array of KoeWire plans) seeds them into the «demo» scenario's first project. */
    private fun seedPlansFile(projectId: String, scenario: Scenario): Boolean {
        val path = System.getenv("KOECODE_FAKE_PLANS_FILE") ?: return false
        if (scenario.name != "demo") return false
        val all = (KoeJson.read(File(path).readText()) as KoeValue.Arr).value
        all.forEach { plans.seed(Plan.fromValue(it).copy(projectId = projectId)) }
        return true
    }

    companion object {
        /** The demo project's tasks: every column, both priorities, two areas and a general one. */
        val DEMO_TASKS = listOf(
            KoeWireFixtures.task("0a7b3c1d-0001-4a5b-8c6d-7e8f9a0b1c2d", "Revisar el modo oscuro", priority = TaskPriority.High, area = "app"),
            KoeWireFixtures.task("0a7b3c1d-0002-4a5b-8c6d-7e8f9a0b1c2d", "Publicar la guía", priority = TaskPriority.Medium, area = "web", notes = "La versión en inglés también."),
            KoeWireFixtures.task("0a7b3c1d-0003-4a5b-8c6d-7e8f9a0b1c2d", "Ordenar el backlog"),
            KoeWireFixtures.task("0a7b3c1d-0004-4a5b-8c6d-7e8f9a0b1c2d", "Pantalla de tareas en Android", status = TaskStatus.InProgress, area = "app"),
            KoeWireFixtures.task("0a7b3c1d-0005-4a5b-8c6d-7e8f9a0b1c2d", "Arreglar el test de a.go", status = TaskStatus.Done, resolution = "El test pasa: faltaba cerrar el fichero."),
            KoeWireFixtures.task("0a7b3c1d-0006-4a5b-8c6d-7e8f9a0b1c2d", "Cambiar el icono", status = TaskStatus.Done, area = "web"),
        )

        /** [DEMO_TASKS] in English (the same ids), for the English screenshots. */
        val DEMO_TASKS_EN = listOf(
            KoeWireFixtures.task("0a7b3c1d-0001-4a5b-8c6d-7e8f9a0b1c2d", "Review dark mode", priority = TaskPriority.High, area = "app"),
            KoeWireFixtures.task("0a7b3c1d-0002-4a5b-8c6d-7e8f9a0b1c2d", "Publish the guide", priority = TaskPriority.Medium, area = "web", notes = "The Spanish version too."),
            KoeWireFixtures.task("0a7b3c1d-0003-4a5b-8c6d-7e8f9a0b1c2d", "Sort the backlog"),
            KoeWireFixtures.task("0a7b3c1d-0004-4a5b-8c6d-7e8f9a0b1c2d", "Tasks screen on Android", status = TaskStatus.InProgress, area = "app"),
            KoeWireFixtures.task("0a7b3c1d-0005-4a5b-8c6d-7e8f9a0b1c2d", "Fix the test in a.go", status = TaskStatus.Done, resolution = "The test passes: the file was not closed."),
            KoeWireFixtures.task("0a7b3c1d-0006-4a5b-8c6d-7e8f9a0b1c2d", "Change the icon", status = TaskStatus.Done, area = "web"),
        )

        /** The demo's plan, made of steps, which needs the user: two steps of a parallel branch stopped, one with a question and one that cannot go on. */
        const val DEMO_PLAN = "6a1b2c3d-0000-4a5b-8c6d-7e8f9a0b1c2d"
        const val DEMO_PLAN_QUESTION_STEP = "6a1b2c3d-0104-4a5b-8c6d-7e8f9a0b1c2d"
        const val DEMO_PLAN_CANNOT_STEP = "6a1b2c3d-0105-4a5b-8c6d-7e8f9a0b1c2d"
        private const val DEMO_PLAN_CONTRACT_STEP = "6a1b2c3d-0101-4a5b-8c6d-7e8f9a0b1c2d"
        private const val DEMO_PLAN_BUILD_STEP = "6a1b2c3d-0102-4a5b-8c6d-7e8f9a0b1c2d"
        private const val DEMO_PLAN_TOKENS_STEP = "6a1b2c3d-0103-4a5b-8c6d-7e8f9a0b1c2d"
        private const val DEMO_PLAN_REVIEW_STEP = "6a1b2c3d-0106-4a5b-8c6d-7e8f9a0b1c2d"
        private const val DEMO_PLAN_DOCS_STEP = "6a1b2c3d-0107-4a5b-8c6d-7e8f9a0b1c2d"

        /** The demo plan, in Spanish or in [english]: a contract, a parallel build of three steps, a review and the docs. */
        fun demoPlan(projectId: String, now: Long, english: Boolean = false): Plan {
            fun text(es: String, en: String) = if (english) en else es
            val minute = 60_000L
            return Plan(
                id = DEMO_PLAN, projectId = projectId, number = 1, title = text("Modo oscuro", "Dark mode"),
                goal = text(
                    "La app sigue la apariencia del sistema, y la web la del navegador. Ningún color queda sin su token.",
                    "The app follows the system's appearance, and the web page the browser's. No colour is left without its token.",
                ),
                status = PlanStatus.NeedsAttention, createdAt = now - 180 * minute, startedAt = now - 125 * minute,
                run = PlanRunInfo(branch = "plan/1-${text("modo-oscuro", "dark-mode")}", worktrees = emptyList()),
                spend = PlanSpend(agents = 4, usage = AgentUsage(wallClockMs = 47 * minute, turns = 86, inputTokens = 0, outputTokens = 0, costMicroUsd = 3_120_000)),
                steps = listOf(
                    FakePlans.step(DEMO_PLAN_CONTRACT_STEP, 1, text("Contrato del modo oscuro", "Dark mode contract"), PlanStepStatus.Done, kind = PlanStepKind.Contract),
                    FakePlans.step(DEMO_PLAN_BUILD_STEP, 2, text("Construir", "Build"), PlanStepStatus.Running, mode = PlanStepMode.Parallel),
                    FakePlans.step(DEMO_PLAN_TOKENS_STEP, 3, text("Tokens de color", "Colour tokens"), PlanStepStatus.Done, parent = DEMO_PLAN_BUILD_STEP),
                    FakePlans.step(
                        DEMO_PLAN_QUESTION_STEP, 4, text("Tema oscuro de la app", "The app's dark theme"), PlanStepStatus.Stopped, parent = DEMO_PLAN_BUILD_STEP,
                        stop = FakePlans.stop(
                            PlanStopReason.Question,
                            catalogText("plan_stop_question", "question" to text("¿El logo se queda claro en el tema oscuro?", "Does the logo stay light in the dark theme?")),
                            now - 20 * minute,
                        ),
                    ),
                    FakePlans.step(
                        DEMO_PLAN_CANNOT_STEP, 5, text("Página web oscura", "Dark web page"), PlanStepStatus.Stopped, parent = DEMO_PLAN_BUILD_STEP,
                        stop = FakePlans.stop(
                            PlanStopReason.Cannot,
                            catalogText("plan_stop_cannot", "reason" to text("La web no compila en esta copia: falta la carpeta node_modules.", "The web page does not build in this copy: node_modules is missing.")),
                            now - 12 * minute,
                        ),
                    ),
                    FakePlans.step(DEMO_PLAN_REVIEW_STEP, 6, text("Revisión del código", "Code review"), PlanStepStatus.Pending, kind = PlanStepKind.Review),
                    FakePlans.step(DEMO_PLAN_DOCS_STEP, 7, text("Documentación", "Docs"), PlanStepStatus.Pending),
                ),
            )
        }

        /** The demo's second plan, being defined and with no steps yet. */
        const val DEMO_EMPTY_PLAN = "6a1b2c3d-0200-4a5b-8c6d-7e8f9a0b1c2d"

        /** The demo's plan being defined with no steps yet, in Spanish or in [english]: it is not launched until it has some. */
        fun demoEmptyPlan(projectId: String, now: Long, english: Boolean = false) = Plan(
            id = DEMO_EMPTY_PLAN, projectId = projectId, number = 2, title = if (english) "Export to PDF" else "Exportar a PDF",
            goal = if (english) "Every report can be downloaded as a PDF." else "Cada informe se puede descargar en PDF.",
            status = PlanStatus.Drafting, createdAt = now - 1_800_000, steps = emptyList(),
        )

        /** The demo's stopped process, with a URL. */
        const val DEMO_WEB_PROCESS = "5e1f2a3b-0001-4a5b-8c6d-7e8f9a0b1c2d"

        /** The demo's running process. */
        const val DEMO_TESTS_PROCESS = "5e1f2a3b-0002-4a5b-8c6d-7e8f9a0b1c2d"

        /** The demo project's processes: a web server stopped (with its URL and last screen) and a watcher running. */
        fun demoProcesses(projectId: String) = listOf(
            FakeProcesses.process(
                DEMO_WEB_PROCESS, projectId, "web", "npm run dev",
                state = ProjectProcessState.Stopped, folder = "web", url = "http://localhost:4200",
            ),
            FakeProcesses.process(DEMO_TESTS_PROCESS, projectId, "tests", "./gradlew test --continuous", state = ProjectProcessState.Running),
        )

        /** The id of the demo project's procedure that a session wrote and nobody reviewed yet. */
        const val DEMO_UNREVIEWED_PROCEDURE = "7c1d2e3f-0003-4a5b-8c6d-7e8f9a0b1c2d"

        /**
         * The demo's knowledge, changed [now] minus a few hours or days: in the global scope a reviewed
         * procedure and a note the orchestrator wrote; in [projectId] a procedure a session wrote (not
         * reviewed, with an attached file) and a reviewed note.
         */
        fun demoKnowledge(projectId: String, now: Long): Map<FakeKnowledge.Scope, List<FakeKnowledge.Document>> {
            val hour = 3_600_000L
            return mapOf(
                FakeKnowledge.Scope.GLOBAL to listOf(
                    FakeKnowledge.Document(
                        FakeKnowledge.entry(
                            "7c1d2e3f-0001-4a5b-8c6d-7e8f9a0b1c2d", "Publicar una versión", KnowledgeKind.Procedure,
                            description = "Cuando haya que subir una versión a TestFlight.", tags = listOf("release", "testflight"),
                            at = now - 50 * hour,
                        ),
                        body = "1. Sube el número de build.\n2. Sube el archivo a TestFlight.\n3. Revisa la **versión** en TestFlight.\n",
                    ),
                    FakeKnowledge.Document(
                        FakeKnowledge.entry(
                            "7c1d2e3f-0002-4a5b-8c6d-7e8f9a0b1c2d", "Convenciones de commits",
                            description = "Antes de escribir un mensaje de commit.", tags = listOf("git"),
                            at = now - 3 * hour, author = KnowledgeAuthor.Orchestrator, reviewed = false,
                        ),
                        body = "## Mensajes\n\nLa primera línea en imperativo, sin punto final.\n\n- Sin atribución.\n- En inglés.\n",
                    ),
                ),
                FakeKnowledge.Scope.project(projectId) to listOf(
                    FakeKnowledge.Document(
                        FakeKnowledge.entry(
                            DEMO_UNREVIEWED_PROCEDURE, "Probar en el emulador", KnowledgeKind.Procedure,
                            description = "Antes de dar por buena una pantalla de Android.", tags = listOf("android", "tests"),
                            at = now - 2 * hour, author = KnowledgeAuthor.Session, authorSession = "koecode", reviewed = false,
                        ),
                        body = "Arranca el AVD `koecode` y ejecuta:\n\n```\nscripts/check.sh\n```\n\nNunca en el Pixel.\n",
                        files = listOf("scripts/emulador.sh"),
                    ),
                    FakeKnowledge.Document(
                        FakeKnowledge.entry(
                            "7c1d2e3f-0004-4a5b-8c6d-7e8f9a0b1c2d", "Por qué MessagePack",
                            description = "Antes de cambiar el códec del WebSocket.", tags = listOf("protocolo"),
                            at = now - 30 * 24 * hour,
                        ),
                        body = "Ocupa menos que JSON y el motor ya lo habla.\n",
                    ),
                ),
            )
        }

        private val MAIN_KT = (1..12).joinToString("") { "fun step$it() = $it\n" }

        /** The demo repository's files: one staged change, one unstaged, a deleted file, an untracked one, a clean one. */
        val DEMO_FILES = mapOf(
            "README.md" to FakeGit.FakeFile(head = "# KoeCode\n", index = "# KoeCode\nVoz para Claude Code.\n", working = "# KoeCode\nVoz para Claude Code.\n"),
            "app/src/Main.kt" to FakeGit.FakeFile(head = MAIN_KT, index = MAIN_KT, working = MAIN_KT.replace("fun step6() = 6", "fun step6() = 60")),
            "docs/old.md" to FakeGit.FakeFile(head = "Viejo\n", index = "Viejo\n", working = null),
            "notas.txt" to FakeGit.FakeFile(head = null, index = null, working = "Ideas para la demo\n"),
            "LICENSE" to FakeGit.FakeFile(head = "MIT\n", index = "MIT\n", working = "MIT\n"),
        )

        /** [DEMO_FILES] in English: the same changes, with English texts and `notes.txt` untracked. */
        val DEMO_FILES_EN = mapOf(
            "README.md" to FakeGit.FakeFile(head = "# KoeCode\n", index = "# KoeCode\nVoice for Claude Code.\n", working = "# KoeCode\nVoice for Claude Code.\n"),
            "app/src/Main.kt" to DEMO_FILES.getValue("app/src/Main.kt"),
            "docs/old.md" to FakeGit.FakeFile(head = "Old\n", index = "Old\n", working = null),
            "notes.txt" to FakeGit.FakeFile(head = null, index = null, working = "Ideas for the demo\n"),
            "LICENSE" to DEMO_FILES.getValue("LICENSE"),
        )

        /** The demo image: [DEMO_IMAGE_WIDTH] × [DEMO_IMAGE_HEIGHT] px. */
        const val DEMO_IMAGE_WIDTH = 48
        const val DEMO_IMAGE_HEIGHT = 32

        /**
         * The demo folder's files besides the repository's working tree (relative path → bytes): a PNG
         * image, a binary file, a hidden one the explorer never lists, and the files' viewer's own
         * ([DemoViewerFiles]): a PDF of [DEMO_PDF_PAGES] pages, an image too large for `files.read`, a video, an
         * audio, a Word document and a large PDF served slowly ([DEMO_SLOW_FILES]).
         */
        val DEMO_OTHER_FILES: Map<String, ByteArray> by lazy {
            mapOf(
                "assets/logo.png" to png(DEMO_IMAGE_WIDTH, DEMO_IMAGE_HEIGHT),
                "assets/voz.bin" to ByteArray(512) { (it * 7 + 0x80).toByte() },
                ".gitignore" to "build/\n".toByteArray(),
                DEMO_PDF to DemoViewerFiles.pdf(DEMO_PDF_PAGES),
                DEMO_LARGE_IMAGE to DemoViewerFiles.bmp(DEMO_LARGE_IMAGE_WIDTH, DEMO_LARGE_IMAGE_HEIGHT),
                DEMO_VIDEO to DemoViewerFiles.resource("demo.mp4"),
                DEMO_AUDIO to DemoViewerFiles.resource("voz.m4a"),
                DEMO_DOCUMENT to DemoViewerFiles.docx("Informe", listOf("Un documento de Word de prueba.", "Android lo abre con «Abrir con…».")),
                DEMO_SLOW_PDF to DemoViewerFiles.pdf(4, picture = 700),
            )
        }

        /** A file outside every session's folder that the agent opened. */
        const val DEMO_OUTSIDE_FILE = "/home/dev/documentos/plan-lanzamiento.md"
        private const val DEMO_OUTSIDE_TEXT =
            "# Plan de lanzamiento\n\n- Revisar los textos de la web\n- Preparar la nota de la versión\n- Avisar a quienes prueban la beta\n"

        /** The files' viewer's demo files (relative paths in the demo folder). */
        const val DEMO_PDF = "assets/manual.pdf"
        const val DEMO_PDF_PAGES = 3
        const val DEMO_LARGE_IMAGE = "assets/plano.bmp"
        const val DEMO_LARGE_IMAGE_WIDTH = 2400
        const val DEMO_LARGE_IMAGE_HEIGHT = 1600
        const val DEMO_VIDEO = "assets/demo.mp4"
        const val DEMO_AUDIO = "assets/voz.m4a"
        const val DEMO_DOCUMENT = "assets/informe.docx"
        const val DEMO_SLOW_PDF = "assets/catalogo.pdf"

        /** The demo files served a range every [FakeFiles.SLOW_RANGE_MS]: a download under way, to be seen. */
        val DEMO_SLOW_FILES = setOf(DEMO_SLOW_PDF)

        /** A PNG of [width] × [height] px: the brand's blue with a lighter band. */
        private fun png(width: Int, height: Int): ByteArray {
            val image = BufferedImage(width, height, BufferedImage.TYPE_INT_RGB)
            for (x in 0 until width) for (y in 0 until height) image.setRGB(x, y, if (y in height / 3 until 2 * height / 3) 0x4FA6FF else 0x0A84FF)
            return ByteArrayOutputStream().also { ImageIO.write(image, "png", it) }.toByteArray()
        }
    }
}
