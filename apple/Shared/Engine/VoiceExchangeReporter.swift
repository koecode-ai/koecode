// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Observation
import os

/// `session.voice_exchange`: while this device talks
/// with Koe by voice, the engine holds Koe's notices, so a wake does not open a turn over the
/// user's voice nor a new answer over the one being read. Before the engine the Mac app applied
/// the same rule by itself (`MacOSServices.isKoeAvailableForWake`). The Mac and the iPhone/iPad
/// each follow their own voice machine with one of these.
@MainActor
final class VoiceExchangeReporter {
    /// The voice machine is not idle listening: capturing, transcribing, waiting for the agent,
    /// speaking, starting up or asking for a permission.
    nonisolated static let busyStates: Set<VoiceConversationState> = [
        .initializing, .capturing, .transcribing, .waitingForAgent, .speaking, .awaitingPermission,
    ]
    /// The engine forgets an exchange after 2 minutes without a renewal; the client renews it
    /// every minute.
    nonisolated static let renewalInterval: Duration = .seconds(60)

    /// The session the exchange is with: the active one, when it is Koe and the voice machine
    /// is busy.
    nonisolated static func exchangeSession(state: VoiceConversationState, activeSession: UUID?, activeIsKoe: Bool) -> UUID? {
        guard let activeSession, activeIsKoe, busyStates.contains(state) else { return nil }
        return activeSession
    }

    /// The session reported as in an exchange, nil when none is.
    private(set) var session: UUID?
    private let renewal: Duration
    private let output: AsyncStream<Report>.Continuation
    private var renewing: Task<Void, Never>?

    struct Report: Sendable, Equatable {
        let session: UUID
        let active: Bool
    }

    /// `send` gets the reports one at a time, in order; it answers nothing back: a report that
    /// cannot go out (no engine, no connection) is lost, and the renewal sends it again.
    init(renewal: Duration = VoiceExchangeReporter.renewalInterval,
         send: @escaping @Sendable (Report) async -> Void) {
        self.renewal = renewal
        let (reports, output) = AsyncStream.makeStream(of: Report.self, bufferingPolicy: .unbounded)
        self.output = output
        Task {
            for await report in reports { await send(report) }
        }
    }

    /// The exchange is now with `newSession` (nil: with none): the one that ended gets `false`,
    /// the new one `true` and its renewals.
    func update(_ newSession: UUID?) {
        guard newSession != session else { return }
        renewing?.cancel()
        renewing = nil
        if let old = session { output.yield(Report(session: old, active: false)) }
        session = newSession
        guard let newSession else { return }
        output.yield(Report(session: newSession, active: true))
        let renewal = renewal
        renewing = Task { [weak self] in
            while true {
                try? await Task.sleep(for: renewal)
                guard !Task.isCancelled, let self, self.session == newSession else { return }
                self.output.yield(Report(session: newSession, active: true))
            }
        }
    }

    /// Follows `appState`: its voice machine's state and its active session. Whether that
    /// session is Koe is read on each change of those two, not followed itself: the sessions
    /// change all the time and Koe's flag almost never.
    func follow(_ appState: AppState) {
        let (state, active) = withObservationTracking {
            (appState.voiceFSMState, appState.activeSessionId)
        } onChange: { [weak self, weak appState] in
            Task { @MainActor [weak self, weak appState] in
                guard let self, let appState else { return }
                self.follow(appState)
            }
        }
        let isKoe = active.flatMap { appState.sessions[$0]?.isOrchestrator } ?? false
        update(Self.exchangeSession(state: state, activeSession: active, activeIsKoe: isKoe))
    }

    /// The engine's rpc for a report, on the client the caller has now.
    nonisolated static func send(_ report: Report, on client: EngineClient?) async {
        guard let client else { return }
        do {
            try await EngineSessionCommands(sessionId: report.session).voiceExchange(active: report.active).run(on: client)
        } catch {
            Logger.engine.info("session.voice_exchange not sent: \(String(describing: error), privacy: .public)")
        }
    }
}
