// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
@testable import KoeCode

/// A sample plan made of steps, as the engine sends it, at the moments the Plan tab must
/// show: at work on parallel branches and paused there, stopped for each cause the engine
/// tells, completed and reviewed, with a verdict whose contract changed since, and completed
/// with changes no review covers. The tests and the view captures read the same plan.
enum PlanStepFixture {
    enum Moment: CaseIterable {
        case running, paused
        /// Stopped: one moment per code of a stop's text, each on the step it would stop.
        case question, cannot, contract, changedContract, checkpoint, rounds, ownership, cutOff, git, growth
        case reviewed, outdated, unreviewed

        /// The moments with a stopped step.
        static let stops: [Moment] = [.question, .cannot, .contract, .changedContract, .checkpoint, .rounds, .ownership,
                                      .cutOff, .git, .growth]
    }

    static let planID = "00000000-0000-1000-8000-00000000a001"
    static let projectID = "00000000-0000-1000-8000-00000000b001"
    static let number: Int64 = 12
    /// A while ago, so the times the tab shows read as those of a plan of today.
    static let launchedAt = Int64(Date().timeIntervalSince1970 * 1000) - 200 * 60_000

    /// The steps by number: a serial block with its contract, a parallel build one of whose
    /// branches a planner split, its review, and a step after the block.
    enum Number: Int64, CaseIterable {
        case block = 1, contract, build, checkout, receipt, pricing, pricingPage, review, docs
    }

    static func id(_ number: Number) -> String {
        "00000000-0000-1000-8000-0000000000" + String(format: "%02d", number.rawValue)
    }

    static let question = "¿El recibo se envía también cuando el cobro queda pendiente de la verificación del banco, o solo al "
        + "confirmarse? El contrato dice «cada cobro confirmado» y la pasarela avisa de los dos."

    static let cannotReason = "El entorno de pruebas no tiene credenciales del servidor de correo: no puedo comprobar que el "
        + "recibo llega."

    /// What `plan.integrate` answers for the unreviewed plan: its `message`, for the tools and
    /// the logs, and the `detail` a client shows.
    static let notIntegratedMessage = "plan \(number) was not integrated. Unreviewed: no review covers what #9 «Documentación» "
        + "changed in its repository. integrate_plan integrates nothing of it until whoever asks accepts that: tell the user "
        + "which changes no review covers, and call it with `accept_unreviewed` when they agree."

    static var notIntegrated: RPCError {
        let step = TextType(code: "plan_step_ref", args: ["number": .int(Number.docs.rawValue), "title": .string(title(.docs))],
                            text: "#9 “Documentación”")
        return RPCError(code: .conflict, message: notIntegratedMessage, detail: TextType(
            code: PlanUnreviewedRefusal.code, args: ["steps": .array([step.toValue()])],
            text: "The plan was not integrated: no review covers what these steps changed: #9 “Documentación”. "
                + "It is integrated once that is accepted."))
    }

    static let contract = PlanContract(criteria: [
        PlanCriterion(text: "Un cobro con tarjeta de prueba termina en pedido pagado", check: "scripts/check.sh checkout"),
        PlanCriterion(text: "Un cobro rechazado deja el pedido sin pagar y lo dice", check: "La prueba «tarjeta rechazada»"),
        PlanCriterion(text: "Cada cobro confirmado envía su recibo por correo", check: "El buzón de pruebas recibe un mensaje"),
    ])

    /// The contract of the receipt step once the plan's owner changed it.
    static let changedContract = PlanContract(criteria: [
        PlanCriterion(text: "Cada cobro confirmado envía su recibo por correo", check: "El buzón de pruebas recibe un mensaje"),
        PlanCriterion(text: "Un cobro pendiente del banco no envía recibo hasta confirmarse", check: "La prueba «cobro pendiente»"),
    ])

    static let verdict = PlanStepVerdict(
        criteria: [
            PlanCriterionVerdict(met: true, evidence: "scripts/check.sh checkout pasa: 14 pruebas."),
            PlanCriterionVerdict(met: true, evidence: "«tarjeta rechazada» deja el pedido en «sin pagar» con su aviso."),
            PlanCriterionVerdict(met: true, evidence: "El buzón de pruebas recibe el recibo a los 2 s del cobro."),
        ],
        findings: [
            PlanFinding(kind: .note, text: "El importe del recibo no lleva separador de miles."),
            PlanFinding(kind: .note, text: "La página de precios repite el texto del pie en móvil."),
            PlanFinding(kind: .preexisting, text: "El formulario de envío ya aceptaba códigos postales vacíos."),
        ])

    /// The verdict of the review stopped after its rounds, with blocking findings left.
    static let failedVerdict = PlanStepVerdict(
        criteria: [
            PlanCriterionVerdict(met: true, evidence: "scripts/check.sh checkout pasa: 14 pruebas."),
            PlanCriterionVerdict(met: false, evidence: "«tarjeta rechazada» deja el pedido en «pagado»."),
            PlanCriterionVerdict(met: false, evidence: "El buzón de pruebas no recibe nada tras el cobro."),
        ],
        findings: [
            PlanFinding(kind: .blocking, text: "Un cobro rechazado marca el pedido como pagado."),
            PlanFinding(kind: .blocking, text: "El recibo no se envía: la cola de correo no arranca en pruebas."),
            PlanFinding(kind: .note, text: "El importe del recibo no lleva separador de miles."),
        ])

    /// The plan as `plan.get` and `plan.upsert` list it: every step without its brief, its
    /// contract, its handoff and its verdict.
    static func plan(_ moment: Moment) -> KoeWire.Plan {
        var plan = KoeWire.Plan(id: planID, projectID: projectID, number: number, title: "Pagos",
                                  goal: "Cobrar con tarjeta desde la tienda.", status: status(moment),
                                  createdAt: launchedAt - 3_600_000)
        plan.startedAt = launchedAt
        plan.steps = numbers(at: moment).map { step($0, at: moment) }
        plan.run = KoeWire.PlanRunInfo(branch: "plan/pagos", worktrees: [])
        switch moment {
        case .contract:
            plan.spend = spend(agents: 1, minutes: 6, turns: 12, told: 1,
                               tokens: (input: 84_000, output: 9_200, cacheRead: 410_000, cacheWrite: 62_000))
        case .reviewed, .outdated, .unreviewed:
            plan.finishedAt = launchedAt + 192 * 60_000
            plan.spend = spend(agents: 8, minutes: 221, turns: 402, told: 8,
                               tokens: (input: 2_950_000, output: 742_000, cacheRead: 21_300_000, cacheWrite: 1_100_000),
                               costMicroUsd: 18_420_000)
            if moment == .unreviewed {
                plan.unreviewed = true
                plan.unreviewedSteps = [id(.docs)]
            }
            if moment == .outdated {
                // The review judged a contract that changed since: it covers nothing of the block.
                plan.unreviewed = true
                plan.unreviewedSteps = [id(.checkout), id(.receipt), id(.pricingPage)]
            }
        default:
            plan.spend = spend(agents: 5, minutes: 148, turns: 164, told: 4,
                               tokens: (input: 1_240_000, output: 318_000, cacheRead: 9_600_000, cacheWrite: nil))
        }
        return plan
    }

    /// The steps the plan has at `moment`: the planner adds its step once it runs.
    static func numbers(at moment: Moment) -> [Number] {
        Number.allCases.filter { ![.contract, .growth].contains(moment) || $0 != .pricingPage }
    }

    /// The step that waits for the plan's owner at `moment`; nil when none does.
    static func stopped(at moment: Moment) -> Number? {
        switch moment {
        case .running, .paused, .reviewed, .outdated, .unreviewed: nil
        case .contract: .contract
        case .rounds: .review
        case .growth: .pricing
        case .question, .cannot, .changedContract, .checkpoint, .ownership, .cutOff, .git: .receipt
        }
    }

    /// A step in full, as `plan.step` gives it.
    static func fullStep(_ number: Number, at moment: Moment) -> PlanStep {
        var step = step(number, at: moment)
        switch number {
        case .block:
            step.brief = "Cobrar con tarjeta desde la tienda, con su recibo y la página de precios al día."
            step.contract = contract
        case .contract:
            step.brief = "Escribe el contrato del bloque: qué debe cumplir el cobro con tarjeta y cómo se comprueba cada cosa."
        case .review:
            step.brief = "Juzga el bloque contra su contrato, criterio a criterio, y di qué encuentras."
            if step.finishedAt != nil {
                step.verdict = verdict
                if moment == .outdated { step.verdict?.outdated = true }
            }
            if moment == .rounds { step.verdict = failedVerdict }
        case .checkout:
            step.brief = "Implementa el cobro con tarjeta en la pantalla de pago, con sus pruebas."
            step.deliverable = "El cobro con tarjeta de prueba termina en pedido pagado."
            if step.finishedAt != nil {
                step.handoff = PlanHandoff(
                    done: "Cobro con tarjeta en la pantalla de pago, con la pasarela en modo de pruebas.",
                    deviations: "El reintento de un cobro fallido queda fuera: no estaba en el contrato.",
                    doubts: "", next: "El recibo puede leer el identificador del cobro en `Pedido.cobro`.")
            }
        case .receipt:
            step.brief = "Envía el recibo por correo al cliente cuando su cobro se confirma, con la plantilla de la tienda."
            step.deliverable = "Cada cobro confirmado envía su recibo."
            if moment == .changedContract { step.contract = changedContract }
            if moment == .checkpoint {
                step.handoff = PlanHandoff(
                    done: "El recibo sale por correo al confirmarse el cobro, con la plantilla de la tienda.",
                    deviations: "", doubts: "La plantilla no tiene versión en inglés.", next: "")
            }
        case .pricing:
            step.brief = "Reparte en pasos la puesta al día de la web: precios, pie y ayuda."
        default:
            break
        }
        return step
    }

    private static func status(_ moment: Moment) -> KoeWire.PlanStatus {
        switch moment {
        case .running: .running
        case .paused: .paused
        case .reviewed, .outdated, .unreviewed: .completed
        default: .needsAttention
        }
    }

    private static func spend(agents: Int64, minutes: Int64, turns: Int64, told: Int64,
                              tokens: (input: Int64?, output: Int64?, cacheRead: Int64?, cacheWrite: Int64?),
                              costMicroUsd: Int64? = nil) -> PlanSpend {
        PlanSpend(agents: agents,
                  usage: KoeWire.AgentUsage(wallClockMs: minutes * 60_000, turns: turns, inputTokens: 0, outputTokens: 0,
                                              costMicroUsd: costMicroUsd, models: ["claude-opus-5-5"]),
                  tokens: PlanTokens(agents: told, input: tokens.input, output: tokens.output,
                                     cacheRead: tokens.cacheRead, cacheWrite: tokens.cacheWrite))
    }

    private static func step(_ number: Number, at moment: Moment) -> PlanStep {
        var step = PlanStep(id: id(number), number: number.rawValue, title: title(number), kind: kind(number),
                            mode: number == .build ? .parallel : .serial, dependsOn: number == .docs ? [id(.block)] : [],
                            checkpoint: number == .contract, planner: number == .pricing, workspace: number == .block, auto: false)
        step.parentID = parent(number).map(id)
        if number == .block { step.hasContract = true }
        if number == .pricingPage { step.addedBy = id(.pricing) }
        if number == .receipt, moment == .changedContract || moment == .checkpoint {
            // A checkpoint whose contract its owner changed waits for the contract, as the engine tells.
            step.checkpoint = true
            step.hasContract = moment == .changedContract
        }
        step.status = stepStatus(number, at: moment)
        switch step.status {
        case .done:
            step.startedAt = launchedAt + number.rawValue * 240_000
            step.finishedAt = launchedAt + number.rawValue * 900_000
        case .running, .stopped:
            step.startedAt = launchedAt + number.rawValue * 240_000
        case .skipped:
            step.skippedAt = launchedAt + number.rawValue * 900_000
        default:
            break
        }
        if stopped(at: moment) == number { step.stop = stop(at: moment) }
        // Only a step an agent does has agents of its own.
        if ![.block, .build].contains(number), step.startedAt != nil {
            var metrics = PlanStepMetrics(agents: 1)
            metrics.agent = "claude_code"
            metrics.tokens = PlanTokens(agents: 1, input: 212_000, output: 48_000, cacheRead: 1_900_000, cacheWrite: nil)
            if number == .review, step.finishedAt != nil {
                metrics.round = 1
                metrics.findings = PlanFindingCounts(blocking: 0, notes: 2, preexisting: 1)
                if moment == .outdated { metrics.outdated = true }
            }
            if number == .review, moment == .rounds {
                metrics.round = 3
                metrics.findings = PlanFindingCounts(blocking: 2, notes: 1, preexisting: 0)
            }
            step.metrics = metrics
            if step.finishedAt != nil {
                step.usage = KoeWire.AgentUsage(wallClockMs: 11 * 60_000, turns: 38, inputTokens: 0, outputTokens: 0,
                                                  costMicroUsd: nil, models: ["claude-opus-5-5"])
            }
        }
        return step
    }

    /// The stop of `moment` as the engine sends it: why, its text as a code of the catalogue
    /// with its arguments and its English, what waits to be approved and the answers it takes.
    private static func stop(at moment: Moment) -> PlanStop? {
        let all: [PlanStopAnswer] = [.asIs, .text, .skip]
        let (reason, text, approval, answers): (PlanStopReason, TextType, KoeWire.PlanApproval?, [PlanStopAnswer])
        switch moment {
        case .question:
            (reason, text, approval, answers) = (.question, TextType(
                code: "plan_stop_question", args: ["question": .string(question)], text: question), nil, all)
        case .cannot:
            (reason, text, approval, answers) = (.cannot, TextType(
                code: "plan_stop_cannot", args: ["reason": .string(cannotReason)], text: cannotReason), nil, all)
        case .contract:
            // A contract step is approved or sent back, never skipped alone.
            (reason, text, approval, answers) = (.approval, TextType(
                code: "plan_stop_contract_written",
                args: ["number": .int(Number.block.rawValue), "title": .string(title(.block)), "criteria": .int(3)],
                text: "It wrote the contract of step #1 “Pagos con tarjeta”, which waits for approval. Criteria: 3."),
                .contract, [.asIs, .text])
        case .changedContract:
            // No agent wrote it: the engine takes no text for it.
            (reason, text, approval, answers) = (.approval, TextType(
                code: "plan_stop_contract_changed", args: ["criteria": .int(2)],
                text: "Its contract was changed by the plan's owner and waits for approval. Criteria: 2."),
                .changedContract, [.asIs, .skip])
        case .checkpoint:
            (reason, text, approval, answers) = (.approval, TextType(
                code: "plan_stop_checkpoint",
                text: "It is finished and is a checkpoint: it waits to be accepted before the plan goes on."), .checkpoint, all)
        case .rounds:
            (reason, text, approval, answers) = (.rounds, TextType(
                code: "plan_stop_rounds_spent", args: ["blocking": .int(2), "rounds": .int(3)],
                text: "Its verdict still has blocking findings (2) after 3 rounds of corrections, so nothing more is "
                    + "corrected by itself."), nil, all)
        case .ownership:
            let files = "Tienda/Pago/Cobro.swift, Tienda/Pago/Pedido.swift"
            let owner = TextType(code: "plan_stop_files_of_step", args: [
                "count": .int(2), "number": .int(Number.checkout.rawValue), "title": .string(title(.checkout)),
                "files": .string(files),
            ], text: "2 of step #4 “Checkout con tarjeta” (\(files))")
            (reason, text, approval, answers) = (.ownership, TextType(
                code: "plan_stop_others_files", args: ["files": .int(2), "owners": .array([owner.toValue()])],
                text: "Its working copy changed files that are another step's (2), so it is not delivered: \(owner.text)"),
                nil, all)
        case .cutOff:
            // An agent that ended without closing the step and said nothing, the engine's
            // usual cut-off: one sentence, which says once that it did not finish.
            (reason, text, approval, answers) = (.cutOff, TextType(
                code: "plan_stop_cut_off_silent",
                text: "Its agent ended twice without finishing the step, and gave no reason."), nil, all)
        case .git:
            let args: [String: KoeValue] = [
                "branch": .string("plan/pagos-recibo"), "path": .string("~/Planes/pagos/recibo"),
                "files": .string("Tienda/Correo/Plantilla.swift"),
            ]
            (reason, text, approval, answers) = (.git, TextType(
                code: "plan_stop_merge_conflict", args: args,
                text: "Its branch plan/pagos-recibo could not be merged into the plan branch: conflicts in "
                    + "Tienda/Correo/Plantilla.swift. Its working copy is ~/Planes/pagos/recibo."), nil, all)
        case .growth:
            (reason, text, approval, answers) = (.growth, TextType(
                code: "plan_stop_growth", args: ["asked": .int(6), "added": .int(3), "limit": .int(4)],
                text: "Its agent asked to add 6 steps, and the plan allows 4 added while it runs: its agents added 3 already."),
                nil, all)
        case .running, .paused, .reviewed, .outdated, .unreviewed:
            return nil
        }
        return PlanStop(reason: reason, text: text, at: launchedAt + 2_400_000, approval: approval, answers: answers)
    }

    static func title(_ number: Number) -> String {
        switch number {
        case .block: "Pagos con tarjeta"
        case .contract: "Contrato"
        case .build: "Construcción"
        case .checkout: "Checkout con tarjeta"
        case .receipt: "Recibo por correo"
        case .pricing: "Desglose de la web"
        case .pricingPage: "Página de precios"
        case .review: "Revisión"
        case .docs: "Documentación"
        }
    }

    private static func kind(_ number: Number) -> PlanStepKind {
        switch number {
        case .contract: .contract
        case .review: .review
        default: .work
        }
    }

    private static func parent(_ number: Number) -> Number? {
        switch number {
        case .block, .docs: nil
        case .contract, .build, .review: .block
        case .checkout, .receipt, .pricing, .pricingPage: .build
        }
    }

    private static func stepStatus(_ number: Number, at moment: Moment) -> PlanStepStatus {
        switch moment {
        case .contract:
            return [.block, .contract].contains(number) ? .stopped : .pending
        case .reviewed, .outdated, .unreviewed:
            return .done
        case .rounds:
            switch number {
            case .block, .review: return .stopped
            case .docs: return .pending
            default: return .done
            }
        default:
            // At work on the build's branches, or stopped on one of them.
            let stopped = stopped(at: moment)
            switch number {
            case .contract, .checkout: return .done
            case .pricing: return stopped == .pricing ? .stopped : .done
            case .receipt: return stopped == .receipt ? .stopped : .running
            case .block, .build: return stopped == nil ? .running : .stopped
            case .pricingPage: return .running
            case .review, .docs: return .pending
            }
        }
    }
}
