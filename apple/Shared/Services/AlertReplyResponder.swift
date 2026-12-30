// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// The calls an answer from a notification makes, on the engine of its alert; the tests put a
/// double in its place.
protocol AlertReplyEngine: Sendable {
    func answerPermission(_ params: PermissionAnswerParams) async throws
    func answerQuestion(_ params: QuestionAnswerParams) async throws
    func answerDecision(_ params: DecisionAnswerParams) async throws
}

extension EngineClient: AlertReplyEngine {
    func answerPermission(_ params: PermissionAnswerParams) async throws {
        _ = try await call(RPCMethods.PermissionAnswer.self, params)
    }

    func answerQuestion(_ params: QuestionAnswerParams) async throws {
        _ = try await call(RPCMethods.QuestionAnswer.self, params)
    }

    func answerDecision(_ params: DecisionAnswerParams) async throws {
        _ = try await call(RPCMethods.DecisionAnswer.self, params)
    }

    /// Whether the connection is up and authenticated, waiting while it connects: an action of a
    /// notification may wake the app before its connection to the engine is back. Bounded by
    /// `timeout`; a connection that fails or closes ends the wait at once.
    func untilConnected(timeout: Duration) async -> Bool {
        if case .connected = state { return true }
        let updates = stateUpdates()
        return await withTaskGroup(of: Bool.self) { group in
            group.addTask {
                for await state in updates {
                    switch state {
                    case .connected: return true
                    case .incompatible, .unauthenticated, .closed: return false
                    case .disconnected, .connecting: continue
                    }
                }
                return false
            }
            group.addTask {
                try? await Task.sleep(for: timeout)
                return false
            }
            let first = await group.next() ?? false
            group.cancelAll()
            return first
        }
    }
}

/// Sends an answer given from a notification to its engine. The
/// action ends when the engine answers the call. A call that fails, or that the engine refuses for
/// anything but `conflict` (already settled, by this or another device), shows the app's one own
/// notification of the kind: «The answer did not reach the engine», which opens what the alert named.
struct AlertReplyResponder: Sendable {
    enum Outcome: Equatable, Sendable {
        /// The engine took the answer.
        case answered
        /// The engine had it settled already (`conflict`): nothing to tell.
        case alreadySettled
        /// It did not reach the engine; the failure notification is up.
        case failed
        /// The action does not answer (Open, a tap): the app opens what the alert names.
        case open(AlertTarget?)
        /// Dismissed: nothing to do.
        case none
    }

    /// The engine of an alert by its `engine_id`, connected; nil when it cannot be reached. The
    /// app may bring its connection up for the answer (it is down in the background).
    var engine: @Sendable (_ engineID: String) async -> (any AlertReplyEngine)?
    var center: any AlertNotificationCenter = SystemAlertNotificationCenter()
    /// Called once an answer is through, whatever came of it, after `engine` was asked for its
    /// engine: the app lets go of what it brought up for the answer.
    var finished: @Sendable (_ engineID: String) async -> Void = { _ in }

    var onAnswer: (@MainActor @Sendable (AlertAnswer) -> Void)? = nil

    /// Handles `action` of a notification titled `title` that carries `userInfo`.
    func respond(action: String, title: String, userInfo info: [String: String]) async -> Outcome {
        guard action != AlertReplies.dismissAction else { return .none }
        guard let answer = AlertReplies.answer(action: action, userInfo: info) else {
            return .open(AlertReplies.target(of: info))
        }
        await onAnswer?(answer)
        let outcome = await deliver(answer, title: title, userInfo: info)
        await finished(answer.engineID)
        return outcome
    }

    private func deliver(_ answer: AlertAnswer, title: String, userInfo info: [String: String]) async -> Outcome {
        do {
            guard let engine = await engine(answer.engineID) else { throw EngineRPCError.notConnected }
            try await Self.send(answer.call, to: engine)
            return .answered
        } catch EngineRPCError.engine(let error) where error.code == .conflict {
            return .alreadySettled
        } catch {
            Logger.push.error("Answer from a notification failed: \(String(describing: error), privacy: .public)")
            await center.add(AlertReplies.failureNotification(title: title, userInfo: info))
            return .failed
        }
    }

    static func send(_ call: AlertAnswer.Call, to engine: any AlertReplyEngine) async throws {
        switch call {
        case .permission(let session, let request, let allow):
            try await engine.answerPermission(PermissionAnswerParams(
                sessionID: session, requestID: request, decision: allow ? .allow : .deny))
        case .question(let session, let request, let option):
            // A notification answers only a question of one part.
            try await engine.answerQuestion(QuestionAnswerParams(
                sessionID: session, requestID: request, questionIndex: 0, optionIndex: Int64(option)))
        case .decision(let decision, let option):
            try await engine.answerDecision(DecisionAnswerParams(
                decisionID: decision, optionIndex: option.map { Int64($0) }))
        }
    }
}

/// Keeps the app awake and its engine's connection up while answers from notifications are
/// under way. With no voice, the app in the background has its connections closed and the
/// network unwatched, and an action that answers does not bring it to the foreground: each
/// answer brings its engine's connection up (`bringUp`, which does nothing to one already up)
/// inside a background task, and when the last answer ends `letGo` closes again what the
/// background closes, if the app is still there (it decides that). Answers that overlap share
/// one background task and one `letGo`.
@MainActor
final class AlertReplyWake {
    struct Operations {
        /// Brings up the connection of the engine with this `engine_id`.
        var bringUp: (_ engineID: String) -> Void
        /// Puts back what the background closes, unless the app has left it.
        var letGo: () -> Void
        /// Starts a background task; the closure it returns ends it.
        var beginBackgroundTask: () -> () -> Void
    }

    private let operations: Operations
    private var pending = 0
    private var endBackgroundTask: (() -> Void)?

    init(_ operations: Operations) {
        self.operations = operations
    }

    /// An answer to `engineID` starts.
    func begin(engineID: String) {
        pending += 1
        if endBackgroundTask == nil { endBackgroundTask = operations.beginBackgroundTask() }
        operations.bringUp(engineID)
    }

    /// An answer ended.
    func end() {
        guard pending > 0 else { return }
        pending -= 1
        guard pending == 0 else { return }
        operations.letGo()
        endBackgroundTask?()
        endBackgroundTask = nil
    }
}
