// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The five steps of the cut-over, in order.
enum CutOverStep: Int, CaseIterable, Comparable, Sendable, CustomStringConvertible {
    /// `legacy.import` of every project, then the global layers.
    case legacyImport = 1
    /// The app's identity exported and `identity.import`.
    case identity = 2
    /// «Koe on the engine» (the single point that does it, `koe.ensure`).
    case koe = 3
    /// The old app's hooks removed and the engine with the identity its TCP port needs.
    case handOver = 4
    /// The marker written.
    case marker = 5

    static func < (lhs: CutOverStep, rhs: CutOverStep) -> Bool { lhs.rawValue < rhs.rawValue }

    var description: String {
        switch self {
        case .legacyImport: return "1 legacy.import"
        case .identity: return "2 identity.import"
        case .koe: return "3 koe.ensure"
        case .handOver: return "4 hand-over"
        case .marker: return "5 marker"
        }
    }
}

/// Why a step failed, in English for the log; `step` names it for the notice.
struct CutOverFailure: Error, Equatable, Sendable, CustomStringConvertible {
    let step: CutOverStep
    let reason: String

    var description: String { "step \(step): \(reason)" }
}

/// What one run of the cut-over did (the log, the notices and the tests read it).
struct CutOverResult: Sendable {
    /// One `legacy.import` that answered: the project (nil for the global layers) and what
    /// the engine said it imported.
    struct Import: Sendable, Equatable {
        let projectId: UUID?
        let counts: LegacyImportCounts
    }

    /// A folder whose `settings.local.json` was left as it was, and why.
    struct SkippedFolder: Sendable, Equatable {
        let folder: URL
        let reason: String
    }

    /// The steps that finished, in order.
    var completed: [CutOverStep] = []
    /// The step that failed and why; nil when none did.
    var failure: CutOverFailure?
    /// The run was cut short on purpose by the tests' seam, with nothing undone.
    var abandoned = false
    var imports: [Import] = []
    /// The sources `legacy.import` could not read (`Tasks/<id>.json`, a preference…): noted,
    /// they do not fail step 1, and the app's files stay on disk.
    var unreadableSources: [String] = []
    /// Whether the app had an identity to hand over (nil until step 2 ran).
    var hadIdentity: Bool?
    /// Whether the keychain gave the app's key (nil until step 2 ran; false with no identity).
    var keyExported: Bool?
    /// Why the key could not be exported, when it could not.
    var keyExportProblem: String?
    /// How many iPhones and iPads `trusted_devices.json` listed (nil until step 2 ran).
    var pairedDevices: Int?
    /// `engine_id` as `identity.import` gave it.
    var importedEngineID: String?
    /// The folders whose app hooks were removed.
    var hooksRemovedFrom: [URL] = []
    var skippedFolders: [SkippedFolder] = []
    /// The engine's TCP port as last read.
    var tcp: TcpStatus?
    /// The engine sessions found running and closed before step 1, by id.
    var closedEngineSessions: [String] = []

    /// The step the tests' seam cut short, when it did.
    var abandonedAt: CutOverStep?

    /// All five steps finished.
    var succeeded: Bool { failure == nil && !abandoned && completed == CutOverStep.allCases }

    /// What a step came to, for the log.
    enum StepOutcome: Equatable, Sendable {
        case done
        case failed(String)
        case cutShort
        case notRun
    }

    func outcome(of step: CutOverStep) -> StepOutcome {
        if completed.contains(step) { return .done }
        if let failure, failure.step == step { return .failed(failure.reason) }
        if abandonedAt == step { return .cutShort }
        return .notRun
    }

    /// The log's account of a run, done or failed: one line per step with its outcome,
    /// then one saying whether the keychain gave the app's key. Whoever looks into a cut-over
    /// reads these in Console (`log show --predicate 'category == "CutOver"'`).
    var summary: [LogLine] {
        var lines = CutOverStep.allCases.map { step -> LogLine in
            let outcome: String
            var isProblem = false
            switch self.outcome(of: step) {
            case .done: outcome = "done"
            case .failed(let reason): outcome = "failed: \(reason)"; isProblem = true
            case .cutShort: outcome = "cut short"
            case .notRun: outcome = "not run"
            }
            return LogLine(text: "Cut-over step \(step.description): \(outcome)", isProblem: isProblem)
        }
        let key: String
        switch (hadIdentity, keyExported) {
        case (_, true?):
            key = "exported from the keychain; the engine has the app's identity and its devices"
        case (true?, false?):
            key = "could not be exported from the keychain (\(keyExportProblem ?? "no reason given")); a new identity went to the engine and the iPhones and iPads must pair again"
        case (false?, _):
            key = "none: the app had no identity, a new one went to the engine"
        default:
            key = "not tried: step 2 did not run"
        }
        lines.append(LogLine(text: "Cut-over keychain key: \(key)", isProblem: needsRepairing))
        return lines
    }

    struct LogLine: Equatable, Sendable {
        let text: String
        /// Logged as an error rather than a notice.
        let isProblem: Bool
    }

    /// The users had iPhones paired with a key that could not go to the engine: they must pair
    /// them again.
    var needsRepairing: Bool { hadIdentity == true && keyExported == false }

    /// The Mac had iPhones or iPads paired: they need this same version to connect.
    var hadPairedDevices: Bool { (pairedDevices ?? 0) > 0 }

    /// The devices in a `trusted_devices.json`, counted without decoding them: a file that does
    /// not read as a list counts as none.
    static func pairedDeviceCount(in file: Data?) -> Int {
        guard let file, let list = (try? JSONSerialization.jsonObject(with: file)) as? [Any] else { return 0 }
        return list.count
    }
}

/// A point of the cut-over where the tests' seam can act.
enum CutOverCheckpoint: Sendable, Equatable {
    /// When the step starts, before it does anything.
    case start(CutOverStep)
    /// In step 4, once the app's hooks are out of `count` folders.
    case afterHooksRemoved(count: Int)
    /// Once the step finished.
    case end(CutOverStep)
}

#if DEBUG
/// The tests' seam: one failure, or one cut, at a point of the cut-over. It exists
/// only in Debug builds, which is where the tests run.
struct CutOverFault: Sendable, Equatable {
    enum Kind: Sendable, Equatable {
        /// The step fails, as for any failure: nothing is undone and the marker is not written.
        case fail
        /// The run stops there with nothing undone, as if the app had quit.
        case abandon
    }

    let point: CutOverCheckpoint
    let kind: Kind

    static func fail(at point: CutOverCheckpoint) -> CutOverFault { CutOverFault(point: point, kind: .fail) }
    static func abandon(at point: CutOverCheckpoint) -> CutOverFault { CutOverFault(point: point, kind: .abandon) }
}
#endif
