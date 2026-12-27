// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
@testable import KoeCode

/// A long plan made of steps, as the engine sends it: more than forty steps in five blocks, one of
/// them a construction its agent split, two blocks at once and a review that needed corrections,
/// with titles and texts as long as the real ones. For what only a long plan shows: the folding,
/// the widths and the header's figures. `PlanStepFixture` is the short one, with every stop.
enum PlanLongFixture {
    enum Moment: CaseIterable {
        /// Two agents at work, and a contract that waits to be approved.
        case running
        /// Every step done, its branch still to integrate.
        case completed
    }

    static let planID = "00000000-0000-1000-8000-00000000a002"
    /// The contract that waits in `running`, and the review that did not pass.
    static let contractNumber: Int64 = 36
    static let failedReviewNumber: Int64 = 13

    static func id(_ number: Int64) -> String { "00000000-0000-1000-8000-0000000001" + String(format: "%02d", number) }

    static func plan(_ moment: Moment, now: Date = Date()) -> KoeWire.Plan {
        let steps = steps(moment, now: now)
        let done = moment == .completed
        var plan = KoeWire.Plan(
            id: planID, projectID: PlanStepFixture.projectID, number: 21, title: "La biblioteca, en todos los dispositivos",
            goal: "Que la biblioteca de recetas se lea igual en el teléfono, la tableta y la web: las mismas colecciones, la misma "
                + "búsqueda y las mismas fotos, también sin conexión. Cada plataforma conserva sus gestos y su aspecto, y nada de "
                + "lo que hoy guarda una persona se pierde al pasar de una versión a otra.",
            status: done ? .completed : .needsAttention, createdAt: ms(now, 700))
        plan.startedAt = ms(now, start)
        if done { plan.finishedAt = ms(now, 20) }
        plan.steps = steps
        plan.run = KoeWire.PlanRunInfo(
            branch: "plan/21-biblioteca-en-todos-los-dispositivos",
            worktrees: [KoeWire.PlanWorktree(repoRoot: "/Proyectos/recetas", path: "/Planes/21/recetas")])
        plan.run?.owner = .user
        plan.run?.lanes = [tabletBlock, webBlock].map {
            KoeWire.PlanLane(componentID: id($0), repoRoot: "/Proyectos/recetas", path: "/Planes/21/recetas-\($0)",
                               branch: "plan/21-biblioteca-\($0)", integrationPath: "/Planes/21/recetas")
        }
        let agents = steps.reduce(Int64(0)) { $0 + ($1.metrics?.agents ?? 0) }
        plan.spend = PlanSpend(
            agents: agents,
            usage: KoeWire.AgentUsage(wallClockMs: agents * 23 * 60_000, turns: agents * 58, inputTokens: 0, outputTokens: 0,
                                        costMicroUsd: agents * 2_140_000, models: ["claude-opus-5-5"]),
            tokens: PlanTokens(agents: agents, input: agents * 310_000, output: agents * 61_000, cacheRead: agents * 2_400_000,
                               cacheWrite: agents * 140_000))
        return plan
    }

    /// A step in full, as `plan.step` gives it.
    static func fullStep(_ number: Int64, at moment: Moment, now: Date = Date()) -> PlanStep? {
        guard var step = steps(moment, now: now).first(where: { $0.number == number }) else { return nil }
        step.brief = "Haz lo que pide «\(step.title)» contra el contrato de su bloque. Lee antes el traspaso del paso anterior, no "
            + "toques lo que es de otro bloque y deja cada pieza en su commit, con su prueba."
        if step.hasContract == true || step.kind == .contract { step.contract = contract }
        switch step.kind {
        case .review where step.metrics?.findings != nil:
            step.verdict = number == failedReviewNumber ? failedVerdict : passedVerdict
        case .work where step.status == .done && step.hasContract != true:
            step.deliverable = "Los commits de la pieza, con la comprobación rápida en verde."
            step.handoff = PlanHandoff(
                done: "La pieza está hecha, con sus pruebas, en dos commits.",
                deviations: "Las fotos grandes se piden al abrirlas y no al listar: el contrato no lo decía.",
                doubts: "La primera carga con más de mil recetas solo se ha medido en un teléfono.",
                next: "La caché se vacía al cerrar la sesión.")
        default:
            break
        }
        return step
    }

    static let contract = PlanContract(criteria: [
        PlanCriterion(text: "Las colecciones salen en el mismo orden en los tres dispositivos", check: "La prueba «orden de las colecciones»"),
        PlanCriterion(text: "La búsqueda da los mismos resultados con y sin conexión", check: "La tabla común de búsquedas"),
        PlanCriterion(text: "Una foto ya vista se enseña sin conexión", check: "Abrir diez recetas, quitar la red y volver a abrirlas"),
        PlanCriterion(text: "Nada de lo guardado se pierde al actualizar desde la versión anterior", check: "La prueba de migración, con datos de las tres últimas versiones"),
    ])

    private static let failedVerdict = PlanStepVerdict(
        criteria: [
            PlanCriterionVerdict(met: true, evidence: "«orden de las colecciones» pasa en las dos plataformas."),
            PlanCriterionVerdict(met: false, evidence: "La tabla común da 41 de 43: «ñoquis» y «crème» no encuentran nada sin conexión."),
            PlanCriterionVerdict(met: true, evidence: "Diez recetas abiertas y vueltas a abrir sin red."),
            PlanCriterionVerdict(met: false, evidence: "Desde la versión 3.1 se pierden las notas de las recetas compartidas."),
        ],
        findings: [
            PlanFinding(kind: .blocking, text: "La búsqueda sin conexión distingue las tildes: «ñoquis» no encuentra nada."),
            PlanFinding(kind: .blocking, text: "La migración desde la 3.1 no copia las notas de las recetas compartidas."),
            PlanFinding(kind: .note, text: "La lista vuelve arriba al girar la tableta."),
        ])

    private static let passedVerdict = PlanStepVerdict(
        criteria: contract.criteria.map { _ in PlanCriterionVerdict(met: true, evidence: "La prueba pasa en las dos plataformas.") },
        findings: [PlanFinding(kind: .note, text: "El índice ocupa 3 MB con mil recetas: vale, convendría medirlo con diez mil."),
                   PlanFinding(kind: .note, text: "La lista vuelve arriba al girar la tableta.")])

    // MARK: The steps

    private static let start = 620.0
    private static let tabletBlock: Int64 = 28
    private static let webBlock: Int64 = 35

    private static func ms(_ now: Date, _ minutesAgo: Double) -> Int64 {
        Int64((now.timeIntervalSince1970 - minutesAgo * 60) * 1000)
    }

    private static func steps(_ moment: Moment, now: Date) -> [PlanStep] {
        let completed = moment == .completed
        var steps: [PlanStep] = []

        /// `from` and `to`: minutes ago. A step with neither has not started; with no `to` it is at work.
        func add(_ number: Int64, _ title: String, _ kind: PlanStepKind = .work, in parent: Int64? = nil,
                 from: Double? = nil, to: Double? = nil, agents: Int64 = 1, with change: (inout PlanStep) -> Void = { _ in }) {
            var step = PlanStep(id: id(number), number: number, title: title, kind: kind, mode: .serial, dependsOn: [],
                                checkpoint: kind == .contract, planner: false, workspace: false, auto: false)
            step.parentID = parent.map(id)
            // What has not finished at work finishes one after another in the completed plan.
            let began = from ?? (completed ? max(160 - Double(number) * 2, 40) : nil)
            let ended = to ?? (completed ? began.map { $0 - 12 } : nil)
            step.status = ended != nil ? .done : began != nil ? .running : .pending
            step.startedAt = began.map { ms(now, $0) }
            step.finishedAt = ended.map { ms(now, $0) }
            // Nobody chose its agent or its model: a block has none to launch.
            if agents > 0 { step.launch = PlanStepLaunch(agent: "claude_code") }
            change(&step)
            if began != nil, agents > 0 {
                var metrics = PlanStepMetrics(agents: agents)
                metrics.agent = "claude_code"
                metrics.tokens = PlanTokens(agents: agents, input: 310_000, output: 61_000, cacheRead: 2_400_000, cacheWrite: 140_000)
                metrics.round = step.metrics?.round
                metrics.findings = step.metrics?.findings
                step.metrics = metrics
                if let began, let ended {
                    step.usage = KoeWire.AgentUsage(wallClockMs: Int64((began - ended) * 60_000), turns: 58, inputTokens: 0, outputTokens: 0,
                                                      costMicroUsd: 2_140_000, models: ["claude-opus-5-5"])
                }
            }
            steps.append(step)
        }
        func block(_ number: Int64, _ title: String, in parent: Int64? = nil, from: Double? = nil, to: Double? = nil,
                   with change: (inout PlanStep) -> Void = { _ in }) {
            add(number, title, in: parent, from: from, to: to, agents: 0) { $0.hasContract = true; change(&$0) }
        }
        func review(_ number: Int64, _ title: String = "Revisión", in parent: Int64, from: Double? = nil, to: Double? = nil,
                    round: Int64 = 1, of first: Int64? = nil, blocking: Int64 = 0, notes: Int64 = 2) {
            add(number, title, .review, in: parent, from: from, to: to) { step in
                if let first { step.auto = true; step.reviewID = id(first) }
                guard step.finishedAt != nil else { return }
                step.metrics = PlanStepMetrics(agents: 1)
                step.metrics?.round = round
                step.metrics?.findings = PlanFindingCounts(blocking: blocking, notes: notes, preexisting: 0)
            }
        }
        func pieces(_ titles: [(Int64, String)], of parent: Int64, from: Double?, each minutes: Double, done: Int) {
            for (index, (number, title)) in titles.enumerated() {
                let began = from.map { $0 - Double(index) * minutes }
                add(number, title, in: parent, from: index <= done ? began : nil, to: index < done ? began.map { $0 - minutes } : nil) {
                    $0.addedBy = id(parent)
                }
            }
        }

        block(1, "Bloque 1 · El servidor guarda la biblioteca y sus cambios", from: start, to: 395)
        add(2, "Análisis y contrato", .contract, in: 1, from: start, to: 606)
        add(3, "Construcción", in: 1, from: 604, to: 455, agents: 2)
        pieces([(4, "Servidor: colecciones compartidas y su orden"), (5, "Servidor: la sincronización por partes, con lo que cambió en cada dispositivo"),
                (6, "Servidor: índice de búsqueda que no distingue tildes"), (7, "Servidor: las fotos en tres tamaños"),
                (8, "Servidor: documentación y datos de prueba")], of: 3, from: 600, each: 28, done: 5)
        review(9, in: 1, from: 453, to: 395)
        block(10, "Bloque 2 · El teléfono lee la biblioteca sin conexión", from: 394, to: 175)
        add(11, "Análisis y contrato", .contract, in: 10, from: 394, to: 381)
        add(12, "Construcción", in: 10, from: 380, to: 270)
        pieces([(14, "Teléfono: la base local y la migración desde la versión anterior"), (15, "Teléfono: colecciones y favoritos"),
                (16, "Teléfono: la búsqueda sin conexión"), (17, "Teléfono: las fotos ya vistas"),
                (21, "Teléfono: compartir una colección"), (22, "Teléfono: lo que cambió en dos sitios a la vez"),
                (23, "Teléfono: la primera carga, con su avance"), (24, "Teléfono: accesibilidad y letra grande"),
                (25, "Teléfono: textos en los dos idiomas")], of: 12, from: 378, each: 11, done: 9)
        review(failedReviewNumber, in: 10, from: 269, to: 248, blocking: 2, notes: 1)
        add(18, "Corregir lo que encontró la revisión #13", in: 10, from: 247, to: 214) { $0.auto = true; $0.reviewID = id(13) }
        review(19, "Revisar la corrección de lo que encontró #13", in: 10, from: 213, to: 175, round: 2, of: 13)
        block(20, "La tableta y la web a la vez", from: 174, to: completed ? 70 : nil) { $0.mode = .parallel; $0.hasContract = false }
        block(tabletBlock, "Bloque 3 · La tableta, con la lista y la receta a la vez", in: 20, from: 174, to: completed ? 80 : nil) { $0.workspace = true }
        add(29, "Análisis y contrato", .contract, in: tabletBlock, from: 174, to: 160)
        add(30, "Construcción", in: tabletBlock, from: 158, to: completed ? 80 : nil)
        pieces([(31, "Tableta: la lista y la receta en dos columnas"), (32, "Tableta: arrastrar una receta a una colección"),
                (33, "Tableta: atajos de teclado y puntero")], of: 30, from: 155, each: completed ? 25 : 62, done: completed ? 3 : 2)
        review(34, in: tabletBlock)
        block(webBlock, "Bloque 4 · La web, con la misma búsqueda y las mismas colecciones", in: 20, from: 174, to: completed ? 70 : nil) { $0.workspace = true }
        add(contractNumber, "Análisis y contrato", .contract, in: webBlock, from: 174, to: completed ? 160 : nil) { step in
            guard !completed else { return }
            step.status = .stopped
            step.stop = PlanStop(reason: .approval, text: TextType(
                code: "plan_stop_contract_written",
                args: ["number": .int(webBlock), "title": .string("Bloque 4 · La web, con la misma búsqueda y las mismas colecciones"), "criteria": .int(4)],
                text: "It wrote the contract of step #\(webBlock), which waits for approval. Criteria: 4."),
                at: ms(now, 152), approval: .contract, answers: [.asIs, .text])
        }
        add(37, "Construcción", in: webBlock)
        review(38, in: webBlock)
        block(39, "Bloque 5 · Coherencia entre plataformas, guía y capturas", from: completed ? 82 : nil, to: completed ? 60 : nil)
        add(40, "Análisis y contrato", .contract, in: 39)
        add(41, "Planificar los retoques de cada plataforma", in: 39) { $0.planner = true }
        add(42, "Capturas de los tres dispositivos, en claro y oscuro", in: 39)
        review(43, in: 39)
        add(44, "Notas de la versión", from: completed ? 40 : nil)

        if !completed {
            // The engine's status of what holds the stopped contract.
            for index in steps.indices where [20, webBlock].contains(steps[index].number) { steps[index].status = .stopped }
        }
        return steps
    }
}
