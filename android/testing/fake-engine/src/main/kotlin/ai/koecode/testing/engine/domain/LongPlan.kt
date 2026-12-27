// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.AgentUsage
import ai.koecode.koewire.Plan
import ai.koecode.koewire.PlanApproval
import ai.koecode.koewire.PlanContract
import ai.koecode.koewire.PlanCriterion
import ai.koecode.koewire.PlanCriterionVerdict
import ai.koecode.koewire.PlanFinding
import ai.koecode.koewire.PlanFindingCounts
import ai.koecode.koewire.PlanFindingKind
import ai.koecode.koewire.PlanHandoff
import ai.koecode.koewire.PlanLane
import ai.koecode.koewire.PlanOwnerKind
import ai.koecode.koewire.PlanRunInfo
import ai.koecode.koewire.PlanSpend
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepKind
import ai.koecode.koewire.PlanStepLaunch
import ai.koecode.koewire.PlanStepMetrics
import ai.koecode.koewire.PlanStepMode
import ai.koecode.koewire.PlanStepStatus
import ai.koecode.koewire.PlanStepVerdict
import ai.koecode.koewire.PlanStop
import ai.koecode.koewire.PlanStopAnswer
import ai.koecode.koewire.PlanStopReason
import ai.koecode.koewire.PlanTokens
import ai.koecode.koewire.PlanWorktree
import ai.koecode.testing.scenario.catalogText

/**
 * A long invented plan made of steps, as the engine sends it: more than forty steps in five blocks, one of them a
 * construction its agent split, two blocks at once and a review that needed corrections, with titles and texts as long
 * as the real ones. For what only a long plan shows: the folding, the widths, the header's figures and the captures.
 * [demoPlan][FakeDomain.demoPlan] is the short one.
 */
object LongPlan {
    enum class Moment {
        /** Two agents at work, and a contract that waits to be approved. */
        Running,

        /** Every step done, its branch still to integrate. */
        Completed,
    }

    /** The plan of [Moment.Running], and that of [Moment.Completed]: a project may have both. */
    const val ID = "00000000-0000-1000-8000-00000000a002"
    const val COMPLETED_ID = "00000000-0000-1000-8000-00000000a001"

    /** The contract that waits in [Moment.Running]. */
    const val CONTRACT = 36L

    /** The review that did not pass. */
    const val FAILED_REVIEW = 13L

    /** The id of the step [number]. */
    fun id(number: Long): String = "00000000-0000-1000-8000-0000000001" + number.toString().padStart(2, '0')

    /** The plan of [projectId] at [moment], as of [now]. */
    fun plan(projectId: String, moment: Moment, now: Long): Plan {
        val steps = Steps(moment, now).all
        val done = moment == Moment.Completed
        val agents = steps.sumOf { it.metrics?.agents ?: 0 }
        return Plan(
            id = if (done) COMPLETED_ID else ID, projectId = projectId, number = if (done) 20 else 21,
            title = if (done) "La biblioteca, también sin conexión" else "La biblioteca, en todos los dispositivos",
            goal = "Que la biblioteca de recetas se lea igual en el teléfono, la tableta y la web: las mismas colecciones, la misma " +
                "búsqueda y las mismas fotos, también sin conexión. Cada plataforma conserva sus gestos y su aspecto, y nada de " +
                "lo que hoy guarda una persona se pierde al pasar de una versión a otra.",
            status = if (done) PlanStatus.Completed else PlanStatus.NeedsAttention,
            createdAt = now - 700 * MINUTE,
            startedAt = now - START * MINUTE, finishedAt = if (done) now - 20 * MINUTE else null,
            steps = steps,
            run = PlanRunInfo(
                branch = if (done) "plan/20-biblioteca-sin-conexion" else "plan/21-biblioteca-en-todos-los-dispositivos",
                worktrees = listOf(PlanWorktree(repoRoot = "/Proyectos/recetas", path = "/Planes/21/recetas")),
                owner = PlanOwnerKind.User,
                lanes = listOf(TABLET, WEB).map {
                    PlanLane(
                        componentId = id(it), repoRoot = "/Proyectos/recetas", path = "/Planes/21/recetas-$it",
                        branch = "plan/21-biblioteca-$it", integrationPath = "/Planes/21/recetas",
                    )
                },
            ),
            spend = PlanSpend(
                agents = agents,
                usage = AgentUsage(
                    wallClockMs = agents * 23 * MINUTE, turns = agents * 58, inputTokens = 0, outputTokens = 0,
                    costMicroUsd = agents * 2_140_000, models = listOf(MODEL),
                ),
                tokens = tokens(agents),
            ),
        )
    }

    /** [step] of the plan in full, as `plan.step` gives it: its brief, contract, handoff and verdict. */
    fun full(step: PlanStep): PlanStep {
        val contracted = step.hasContract == true
        val judged = step.kind == PlanStepKind.Review && step.metrics?.findings != null
        val worked = step.kind == PlanStepKind.Work && step.status == PlanStepStatus.Done && !contracted
        return step.copy(
            brief = "Haz lo que pide «${step.title}» contra el contrato de su bloque. Lee antes el traspaso del paso anterior, no " +
                "toques lo que es de otro bloque y deja cada pieza en su commit, con su prueba.",
            contract = if (contracted || step.kind == PlanStepKind.Contract) CONTRACT_WRITTEN else null,
            verdict = if (!judged) null else if (step.number == FAILED_REVIEW) FAILED_VERDICT else PASSED_VERDICT,
            deliverable = if (worked) "Los commits de la pieza, con la comprobación rápida en verde." else null,
            handoff = if (!worked) {
                null
            } else {
                PlanHandoff(
                    done = "La pieza está hecha, con sus pruebas, en dos commits.",
                    deviations = "Las fotos grandes se piden al abrirlas y no al listar: el contrato no lo decía.",
                    doubts = "La primera carga con más de mil recetas solo se ha medido en un teléfono.",
                    next = "La caché se vacía al cerrar la sesión.",
                )
            },
        )
    }

    private val CONTRACT_WRITTEN = PlanContract(
        criteria = listOf(
            PlanCriterion(text = "Las colecciones salen en el mismo orden en los tres dispositivos", check = "La prueba «orden de las colecciones»"),
            PlanCriterion(text = "La búsqueda da los mismos resultados con y sin conexión", check = "La tabla común de búsquedas"),
            PlanCriterion(text = "Una foto ya vista se enseña sin conexión", check = "Abrir diez recetas, quitar la red y volver a abrirlas"),
            PlanCriterion(
                text = "Nada de lo guardado se pierde al actualizar desde la versión anterior",
                check = "La prueba de migración, con datos de las tres últimas versiones",
            ),
        ),
    )

    private val LOST_PLACE = PlanFinding(kind = PlanFindingKind.Note, text = "La lista vuelve arriba al girar la tableta.")

    private val FAILED_VERDICT = PlanStepVerdict(
        criteria = listOf(
            PlanCriterionVerdict(met = true, evidence = "«orden de las colecciones» pasa en las dos plataformas."),
            PlanCriterionVerdict(met = false, evidence = "La tabla común da 41 de 43: «ñoquis» y «crème» no encuentran nada sin conexión."),
            PlanCriterionVerdict(met = true, evidence = "Diez recetas abiertas y vueltas a abrir sin red."),
            PlanCriterionVerdict(met = false, evidence = "Desde la versión 3.1 se pierden las notas de las recetas compartidas."),
        ),
        findings = listOf(
            PlanFinding(kind = PlanFindingKind.Blocking, text = "La búsqueda sin conexión distingue las tildes: «ñoquis» no encuentra nada."),
            PlanFinding(kind = PlanFindingKind.Blocking, text = "La migración desde la 3.1 no copia las notas de las recetas compartidas."),
            LOST_PLACE,
        ),
    )

    private val PASSED_VERDICT = PlanStepVerdict(
        criteria = CONTRACT_WRITTEN.criteria.map { PlanCriterionVerdict(met = true, evidence = "La prueba pasa en las dos plataformas.") },
        findings = listOf(
            PlanFinding(kind = PlanFindingKind.Note, text = "El índice ocupa 3 MB con mil recetas: vale, convendría medirlo con diez mil."),
            LOST_PLACE,
        ),
    )

    private const val MODEL = "claude-opus-5-5"
    private const val MINUTE = 60_000L

    /** When the plan and its first steps started, in minutes ago. */
    private const val START = 620L
    private const val BOTH = 20L
    private const val TABLET = 28L
    private const val WEB = 35L

    private fun tokens(agents: Long) = PlanTokens(
        agents = agents, input = agents * 310_000, output = agents * 61_000, cacheRead = agents * 2_400_000, cacheWrite = agents * 140_000,
    )

    private class Steps(moment: Moment, private val now: Long) {
        private val completed = moment == Moment.Completed
        private val steps = mutableListOf<PlanStep>()
        val all: List<PlanStep> get() = steps

        /** [from] and [to]: minutes ago. A step with neither has not started; with no [to] it is at work. */
        private fun add(
            number: Long,
            title: String,
            kind: PlanStepKind = PlanStepKind.Work,
            parent: Long? = null,
            from: Long? = null,
            to: Long? = null,
            agents: Long = 1,
            change: (PlanStep) -> PlanStep = { it },
        ) {
            // What has not finished at work finishes one after another in the completed plan.
            val began = from ?: if (completed) maxOf(160 - number * 2, 40) else null
            val ended = to ?: if (completed) began?.minus(12) else null
            val worked = began != null && agents > 0
            steps += change(
                PlanStep(
                    id = id(number), number = number, parentId = parent?.let(::id), title = title, kind = kind, mode = PlanStepMode.Serial,
                    dependsOn = emptyList(), checkpoint = kind == PlanStepKind.Contract, planner = false, workspace = false, auto = false,
                    status = when {
                        ended != null -> PlanStepStatus.Done
                        began != null -> PlanStepStatus.Running
                        else -> PlanStepStatus.Pending
                    },
                    startedAt = began?.let { now - it * MINUTE },
                    finishedAt = ended?.let { now - it * MINUTE },
                    // Nobody chose its agent or its model: a block has none to launch.
                    launch = if (agents > 0) PlanStepLaunch(agent = "claude_code") else null,
                    metrics = if (worked) PlanStepMetrics(agents = agents, agent = "claude_code", tokens = tokens(agents)) else null,
                    usage = if (worked && began != null && ended != null) {
                        AgentUsage(
                            wallClockMs = (began - ended) * MINUTE, turns = 58, inputTokens = 0, outputTokens = 0,
                            costMicroUsd = 2_140_000, models = listOf(MODEL),
                        )
                    } else {
                        null
                    },
                ),
            )
        }

        private fun block(number: Long, title: String, parent: Long? = null, from: Long? = null, to: Long? = null, change: (PlanStep) -> PlanStep = { it }) =
            add(number, title, parent = parent, from = from, to = to, agents = 0) { change(it.copy(hasContract = true)) }

        private fun contract(number: Long, parent: Long, from: Long? = null, to: Long? = null, change: (PlanStep) -> PlanStep = { it }) =
            add(number, "Análisis y contrato", PlanStepKind.Contract, parent, from, to, change = change)

        private fun review(
            number: Long,
            parent: Long,
            title: String = "Revisión",
            from: Long? = null,
            to: Long? = null,
            round: Long = 1,
            of: Long? = null,
            blocking: Long = 0,
            notes: Long = 2,
        ) = add(number, title, PlanStepKind.Review, parent, from, to) { step ->
            val placed = if (of != null) step.copy(auto = true, reviewId = id(of)) else step
            if (step.finishedAt == null) return@add placed
            placed.copy(metrics = step.metrics?.copy(round = round, findings = PlanFindingCounts(blocking = blocking, notes = notes, preexisting = 0)))
        }

        /** The steps the agent of [parent] split it into, one after another of [each] minutes, the first [done] finished. */
        private fun pieces(parent: Long, from: Long, each: Long, done: Int, vararg titles: Pair<Long, String>) =
            titles.forEachIndexed { index, (number, title) ->
                val began = from - index * each
                add(
                    number, title, parent = parent,
                    from = began.takeIf { index <= done }, to = (began - each).takeIf { index < done },
                ) { it.copy(addedBy = id(parent)) }
            }

        init {
            server()
            phone()
            tabletAndWeb()
            block(39, "Bloque 5 · Coherencia entre plataformas, guía y capturas", from = if (completed) 82 else null, to = if (completed) 60 else null)
            contract(40, 39)
            add(41, "Planificar los retoques de cada plataforma", parent = 39) { it.copy(planner = true) }
            add(42, "Capturas de los tres dispositivos, en claro y oscuro", parent = 39)
            review(43, 39)
            add(44, "Notas de la versión", from = if (completed) 40 else null)
            if (!completed) {
                // The engine's status of what holds the stopped contract.
                val holders = setOf(id(BOTH), id(WEB))
                steps.replaceAll { if (it.id in holders) it.copy(status = PlanStepStatus.Stopped) else it }
            }
        }

        private fun server() {
            block(1, "Bloque 1 · El servidor guarda la biblioteca y sus cambios", from = START, to = 395)
            contract(2, 1, from = START, to = 606)
            add(3, "Construcción", parent = 1, from = 604, to = 455, agents = 2)
            pieces(
                3, from = 600, each = 28, done = 5,
                4L to "Servidor: colecciones compartidas y su orden",
                5L to "Servidor: la sincronización por partes, con lo que cambió en cada dispositivo",
                6L to "Servidor: índice de búsqueda que no distingue tildes",
                7L to "Servidor: las fotos en tres tamaños",
                8L to "Servidor: documentación y datos de prueba",
            )
            review(9, 1, from = 453, to = 395)
        }

        private fun phone() {
            block(10, "Bloque 2 · El teléfono lee la biblioteca sin conexión", from = 394, to = 175)
            contract(11, 10, from = 394, to = 381)
            add(12, "Construcción", parent = 10, from = 380, to = 270)
            pieces(
                12, from = 378, each = 11, done = 9,
                14L to "Teléfono: la base local y la migración desde la versión anterior",
                15L to "Teléfono: colecciones y favoritos",
                16L to "Teléfono: la búsqueda sin conexión",
                17L to "Teléfono: las fotos ya vistas",
                21L to "Teléfono: compartir una colección",
                22L to "Teléfono: lo que cambió en dos sitios a la vez",
                23L to "Teléfono: la primera carga, con su avance",
                24L to "Teléfono: accesibilidad y letra grande",
                25L to "Teléfono: textos en los dos idiomas",
            )
            review(FAILED_REVIEW, 10, from = 269, to = 248, blocking = 2, notes = 1)
            add(18, "Corregir lo que encontró la revisión #13", parent = 10, from = 247, to = 214) {
                it.copy(auto = true, reviewId = id(FAILED_REVIEW))
            }
            review(19, 10, "Revisar la corrección de lo que encontró #13", from = 213, to = 175, round = 2, of = FAILED_REVIEW)
        }

        private fun tabletAndWeb() {
            block(BOTH, "La tableta y la web a la vez", from = 174, to = if (completed) 70 else null) {
                it.copy(mode = PlanStepMode.Parallel, hasContract = false)
            }
            block(TABLET, "Bloque 3 · La tableta, con la lista y la receta a la vez", BOTH, from = 174, to = if (completed) 80 else null) {
                it.copy(workspace = true)
            }
            contract(29, TABLET, from = 174, to = 160)
            add(30, "Construcción", parent = TABLET, from = 158, to = if (completed) 80 else null)
            pieces(
                30, from = 155, each = if (completed) 25 else 62, done = if (completed) 3 else 2,
                31L to "Tableta: la lista y la receta en dos columnas",
                32L to "Tableta: arrastrar una receta a una colección",
                33L to "Tableta: atajos de teclado y puntero",
            )
            review(34, TABLET)
            block(WEB, WEB_TITLE, BOTH, from = 174, to = if (completed) 70 else null) { it.copy(workspace = true) }
            contract(CONTRACT, WEB, from = 174, to = if (completed) 160 else null) { if (completed) it else it.copy(status = PlanStepStatus.Stopped, stop = written()) }
            add(37, "Construcción", parent = WEB)
            review(38, WEB)
        }

        private fun written() = PlanStop(
            reason = PlanStopReason.Approval,
            text = catalogText("plan_stop_contract_written", "number" to WEB, "title" to WEB_TITLE, "criteria" to CONTRACT_WRITTEN.criteria.size),
            at = now - 152 * MINUTE,
            approval = PlanApproval.Contract,
            answers = listOf(PlanStopAnswer.AsIs, PlanStopAnswer.Text),
        )

        private companion object {
            const val WEB_TITLE = "Bloque 4 · La web, con la misma búsqueda y las mismas colecciones"
        }
    }
}
