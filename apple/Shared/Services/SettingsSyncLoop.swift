// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CloudKit
import Foundation

/// Runs one sync pass at a time and decides what follows a failed one. Only an error Apple documents as
/// temporary is tried again on its own. Any other waits for the next `request()`: a local edit, the
/// account, the network or the app coming back to the front.
@MainActor
final class SettingsSyncLoop {
    enum Recovery: Equatable {
        case now
        /// CloudKit said how long to wait: nothing may cut it short.
        case wait(TimeInterval)
        /// CloudKit gave no time: a request may come first.
        case backOff(TimeInterval)
        case onRequest
    }

    private let pass: () async throws -> Void
    private let report: (any Error, Recovery) -> Void
    private let sleep: (TimeInterval) async throws -> Void
    private var worker: Task<Void, Never>?
    private var retry: Task<Void, Never>?
    private var retryCanBeAdvanced = false
    private var requested = false
    private var generation = 0
    private var failures = 0
    private var reported: Set<String> = []

    var isWaitingToRetry: Bool { retry != nil }

    init(pass: @escaping () async throws -> Void,
         report: @escaping (any Error, Recovery) -> Void,
         sleep: @escaping (TimeInterval) async throws -> Void = { try await Task.sleep(for: .seconds($0)) }) {
        self.pass = pass
        self.report = report
        self.sleep = sleep
    }

    /// A request during a pass runs another one after it.
    func request() {
        requested = true
        if retryCanBeAdvanced { cancelRetry() }
        guard worker == nil, retry == nil else { return }
        worker = Task { [generation] in
            await run()
            if self.generation == generation { worker = nil }
        }
    }

    /// Forgets the work under way and what went wrong before: another account starts afresh.
    func restart() {
        generation += 1
        cancelRetry()
        worker?.cancel()
        worker = nil
        failures = 0
        reported = []
        request()
    }

    /// Returns when the pass under way ends. It does not wait for a retry, so a background push finishes
    /// promptly even if CloudKit asks for longer than the app can stay awake.
    func finishPass() async {
        await worker?.value
    }

    private func run() async {
        while requested, !Task.isCancelled {
            requested = false
            do {
                try await pass()
                guard !Task.isCancelled else { return }
                failures = 0
                reported = []
            } catch {
                guard !Task.isCancelled else { return }
                let recovery = Self.recovery(from: error, failures: failures)
                failures += 1
                if recovery != .now, reported.insert(Self.kind(of: error)).inserted { report(error, recovery) }
                switch recovery {
                case .now: requested = true
                case .wait(let seconds): return scheduleRetry(after: seconds, canBeAdvanced: false)
                case .backOff(let seconds): return scheduleRetry(after: seconds, canBeAdvanced: true)
                case .onRequest: break
                }
            }
        }
    }

    private func scheduleRetry(after seconds: TimeInterval, canBeAdvanced: Bool) {
        retryCanBeAdvanced = canBeAdvanced
        retry = Task {
            try? await sleep(seconds)
            guard !Task.isCancelled else { return }
            retry = nil
            retryCanBeAdvanced = false
            request()
        }
    }

    private func cancelRetry() {
        retry?.cancel()
        retry = nil
        retryCanBeAdvanced = false
    }

    private static func kind(of error: any Error) -> String {
        (error as? CKError).map { "CloudKit \($0.code.rawValue)" } ?? String(describing: error)
    }

    /// `failures` counts those since the last pass that worked. The error's code decides, not the
    /// presence of a delay: CloudKit also attaches one to errors that waiting does not solve, such as
    /// `badContainer`.
    static func recovery(from error: any Error, failures: Int) -> Recovery {
        guard let error = error as? CKError else { return .onRequest }
        let backOff = Recovery.backOff(min(5 * pow(2, Double(min(failures, 7))), 600))
        switch error.code {
        case .networkUnavailable, .networkFailure, .serviceUnavailable, .requestRateLimited, .zoneBusy,
             .serverResponseLost:
            return error.retryAfterSeconds.map(Recovery.wait) ?? backOff
        case .serverRecordChanged:
            // Another device wrote first: read its record and merge again.
            return failures == 0 ? .now : backOff
        case .zoneNotFound:
            // The next pass creates the zone.
            return failures == 0 ? .now : .onRequest
        default:
            return .onRequest
        }
    }
}
