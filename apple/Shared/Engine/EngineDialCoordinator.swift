// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

@MainActor protocol EngineDialClock {
    var now: Duration { get }
    func schedule(at deadline: Duration, _ action: @escaping @MainActor () -> Void) -> () -> Void
}

@MainActor private struct DialClock: EngineDialClock {
    let origin = ContinuousClock.now
    var now: Duration { origin.duration(to: .now) }

    func schedule(at deadline: Duration, _ action: @escaping @MainActor () -> Void) -> () -> Void {
        let task = Task {
            try await Task.sleep(until: origin.advanced(by: deadline), clock: .continuous)
            try Task.checkCancellation()
            action()
        }
        return { task.cancel() }
    }
}

/// One owner per remote pairing. Effects enqueue work and never wait for I/O on this actor.
/// Each callback belongs to one Attempt object, even across a restart with identical routes.
@MainActor final class EngineDialCoordinator {
    nonisolated static let bridgeSeconds = 12

    enum Mode: String { case link, reconnect }
    enum Target {
        case direct(EngineTCPEndpoint)
        case tunnel(UInt16)

        var label: String {
            switch self {
            case .tunnel: return "tailcat"
            case .direct: return "direct"
            }
        }
    }

    nonisolated enum Failure: String, Sendable {
        case unreachable, timeout, pin, revoked, notPaired, certificateRejected, updateApp, updateEngine

        var terminal: Bool {
            switch self {
            case .unreachable, .timeout, .pin: false
            default: true
            }
        }

        static func close(_ code: CloseCode, engineOlder: Bool = false) -> Self {
            switch code {
            case .protocolIncompatible: engineOlder ? .updateEngine : .updateApp
            case .revoked: .revoked
            default: .unreachable
            }
        }
    }

    enum Greeting: Equatable {
        case device, pairing, session, refused(Failure)

        static func check(_ auth: AuthStatus, mode: Mode) -> Self {
            let client = EngineProtocolRange.current
            if auth.protocolVersion < client.min { return .refused(.updateEngine) }
            if auth.minProtocolVersion > client.max { return .refused(.updateApp) }
            guard auth.minProtocolVersion <= auth.protocolVersion else { return .refused(.unreachable) }
            if auth.authenticated { return .device }
            switch auth.reason {
            case .pairingRequired: return mode == .link ? .pairing : .refused(.notPaired)
            case .noCertificate: return .refused(.certificateRejected)
            case .sessionProcess: return .session
            default: return .refused(.unreachable)
            }
        }
    }

    enum Event {
        case idle, restart, stop, wait(Duration), cancelWait
        case failed(Attempt, Failure), terminal(Failure), claimLost
    }

    struct Handle {
        let close: @MainActor () -> Void
        let adopt: @MainActor () -> Void
        let claim: @MainActor () -> Void
    }

    @MainActor final class Attempt {
        let round: Int
        let target: Target
        fileprivate weak var owner: EngineDialCoordinator?
        fileprivate var timer: (() -> Void)?
        fileprivate var cancel: (() -> Void)?
        fileprivate var handle: Handle?
        fileprivate var greeting: Greeting?
        fileprivate var started = false
        fileprivate var bridgeOpened = false
        fileprivate var deadline: Duration?
        fileprivate(set) var greeted = false

        fileprivate init(_ owner: EngineDialCoordinator, _ target: Target) {
            self.owner = owner
            self.round = owner.round
            self.target = target
        }

        var timeoutCause: EngineConnectionTrace.Cause {
            if handle != nil { return .handshakeTimeout }
            if case .tunnel = target, !bridgeOpened { return .bridgeTimeout }
            return .connectTimeout
        }

        /// The bridge has a separate startup budget. TCP setup starts here.
        func bridgeReady() {
            guard case .tunnel = target, !bridgeOpened, handle == nil else { return }
            bridgeOpened = true
            guard let owner, owner.inTime(self) else { return }
            owner.bound(self, by: EngineTCPTransport.Timing().attemptTimeout)
        }

        func opened(_ handle: Handle) {
            guard let owner, self.handle == nil, owner.inTime(self) else { return handle.close() }
            self.handle = handle
            owner.bound(self, by: HostConnection.defaultTiming.handshakeTimeout)
        }

        /// Called on a pinned channel. The session role belongs to local processes only.
        func authenticate(_ auth: AuthStatus) -> Greeting? {
            guard let owner, handle != nil, greeting == nil, owner.inTime(self) else { return nil }
            let result = Greeting.check(auth, mode: owner.mode)
            switch result {
            case .device, .pairing:
                greeting = result
                return result
            case .refused(let failure): owner.fail(self, failure)
            case .session: owner.fail(self, .unreachable)
            }
            return nil
        }

        /// The caller validates the remote identity and role before reporting welcome.
        func welcome(authenticated: Bool) {
            guard let owner, !greeted, owner.inTime(self) else { return }
            guard greeting == (authenticated ? .device : .pairing) else {
                return owner.fail(self, .unreachable)
            }
            owner.welcome(self)
        }

        func failed(_ error: EngineTransportError) {
            owner?.fail(self, error == .serverCertificateRejected ? .pin : .unreachable)
        }

        func closed(_ frame: Close) {
            guard handle != nil else { return }
            owner?.fail(self, .close(frame.code))
        }
    }

    typealias Snapshot = (direct: [EngineTCPEndpoint], tunnelPort: UInt16?)
    private let mode: Mode
    private let clock: any EngineDialClock
    private let snapshot: () -> Snapshot
    private let launch: (Attempt) -> () -> Void
    private let observe: (Int, Event) -> Void
    private let log: (String) -> Void
    private(set) var round = 0
    private var attempts: [Attempt] = []
    private var held: (attempt: Attempt, until: Duration)?
    private var winner: Attempt?
    private var onlyPins = true
    private var eligible = false
    private var claimed = false
    /// EngineClient keeps this same counter across fresh transports, including session drops.
    nonisolated struct Backoff: Sendable {
        private(set) var failures = 0

        mutating func next(_ timing: EngineClientConfiguration.Timing) -> Duration {
            failures += 1
            return timing.reconnectDelay(attempt: failures)
        }
    }

    private var backoff = Backoff()
    private let timing: EngineClientConfiguration.Timing
    private let resume: ((Backoff) -> Void)?
    private var started = false
    private var cancelWait: (() -> Void)?

    init(mode: Mode, previousRounds: Int = 0, clock: (any EngineDialClock)? = nil,
         timing: EngineClientConfiguration.Timing = HostConnection.defaultTiming,
         backoff: Backoff = Backoff(), resume: ((Backoff) -> Void)? = nil,
         snapshot: @escaping () -> Snapshot,
         launch: @escaping (Attempt) -> () -> Void,
         observe: @escaping (Int, Event) -> Void,
         log: @escaping (String) -> Void = { Logger.engine.info("\($0, privacy: .public)") }) {
        self.timing = timing
        self.backoff = backoff
        self.resume = resume
        self.round = previousRounds
        self.mode = mode
        self.clock = clock ?? DialClock()
        self.snapshot = snapshot
        self.launch = launch
        self.observe = observe
        self.log = log
    }

    func start() {
        guard !started else { return }
        started = true
        begin()
    }

    func networkChanged() {
        if eligible { retry() }
    }

    func retry() {
        guard round > 0, !claimed else { return }
        invalidate()
        observe(round, .restart)
        backoff = Backoff()
        begin()
    }

    func stop() {
        invalidate()
        observe(round, .stop)
    }

    private func invalidate() {
        eligible = false
        if let cancelWait {
            self.cancelWait = nil
            cancelWait()
            observe(round, .cancelWait)
        }
        held = nil
        winner = nil
        disposeLosers()
    }

    private func begin() {
        round += 1
        eligible = true
        onlyPins = true
        let routes = snapshot()
        let origin = clock.now
        attempts = routes.direct.map { Attempt(self, .direct($0)) }
        if let port = routes.tunnelPort { attempts.append(Attempt(self, .tunnel(port))) }
        guard !attempts.isEmpty else { return observe(round, .idle) }
        for (index, attempt) in attempts.enumerated() {
            let offset: Int
            switch attempt.target {
            case .direct: offset = index * 250
            case .tunnel: offset = index == 0 ? 0 : 400
            }
            if offset == 0 { start(attempt) }
            else {
                attempt.timer = clock.schedule(at: origin + .milliseconds(offset)) { [weak attempt] in
                    if let attempt { attempt.owner?.start(attempt) }
                }
            }
        }
    }

    private func start(_ attempt: Attempt) {
        guard !attempt.started, attempt.owner === self else { return }
        attempt.started = true
        record(attempt, "start")
        switch attempt.target {
        case .direct: bound(attempt, by: EngineTCPTransport.Timing().attemptTimeout)
        case .tunnel: bound(attempt, by: .seconds(Self.bridgeSeconds))
        }
        let cancel = launch(attempt)
        if attempt.owner === self, !attempt.greeted { attempt.cancel = cancel }
    }

    private func bound(_ attempt: Attempt, by duration: Duration) {
        attempt.timer?()
        let deadline = clock.now + duration
        attempt.deadline = deadline
        attempt.timer = clock.schedule(at: deadline) { [weak attempt] in
            if let attempt, attempt.deadline == deadline { attempt.owner?.fail(attempt, .timeout) }
        }
    }

    /// The main actor might process a callback before a timer that was already due.
    private func inTime(_ attempt: Attempt) -> Bool {
        if let deadline = attempt.deadline, clock.now > deadline {
            fail(attempt, .timeout)
            return false
        }
        return true
    }

    private func welcome(_ attempt: Attempt) {
        let now = clock.now
        if let held, now > held.until { return adopt(held.attempt) }
        attempt.timer?()
        attempt.timer = nil
        attempt.deadline = nil
        attempt.greeted = true
        attempt.cancel = nil
        if case .tunnel = attempt.target, attempts.count > 1 {
            let deadline = now + .milliseconds(150)
            held = (attempt, deadline)
            attempt.timer = clock.schedule(at: deadline) { [weak attempt] in
                if let attempt { attempt.owner?.adopt(attempt) }
            }
        } else {
            adopt(attempt)
        }
    }

    private func adopt(_ attempt: Attempt) {
        guard attempt.owner === self, winner == nil, let handle = attempt.handle else { return }
        attempt.timer?()
        attempt.timer = nil
        held = nil
        winner = attempt
        backoff = Backoff()
        claimed = mode == .link
        disposeLosers()
        record(attempt, "win")
        handle.adopt()
        if claimed, winner === attempt { handle.claim() }
    }

    private func disposeLosers() {
        let losers = attempts.filter { $0 !== winner }
        attempts = [winner].compactMap { $0 }
        // Detach every callback before cancellation can deliver any final events.
        for loser in losers { loser.owner = nil }
        for loser in losers {
            if loser.started { record(loser, loser.greeted ? "closed" : "cancel") }
            dispose(loser, cancel: true)
        }
    }

    private func dispose(_ attempt: Attempt, cancel: Bool) {
        attempt.timer?()
        attempt.timer = nil
        if cancel { attempt.cancel?() }
        attempt.cancel = nil
        attempt.handle?.close()
        attempt.handle = nil
    }

    private func fail(_ attempt: Attempt, _ reason: Failure) {
        attempt.owner = nil
        attempts.removeAll { $0 === attempt }
        if held?.attempt === attempt { held = nil }
        if winner === attempt { winner = nil }
        record(attempt, reason.rawValue)
        observe(round, .failed(attempt, reason))
        dispose(attempt, cancel: reason == .timeout && attempt.handle == nil)
        if reason.terminal {
            invalidate()
            return observe(round, .terminal(reason))
        }
        if claimed {
            eligible = false
            return observe(round, .claimLost)
        }
        if reason != .pin { onlyPins = false }
        if let last = attempts.first {
            if attempts.count == 1, case .tunnel = last.target {
                if let held { adopt(held.attempt) }
                else { start(last) }
            }
            return
        }
        guard !onlyPins else {
            eligible = false
            return observe(round, .terminal(.pin))
        }
        let delay = backoff.next(timing)
        let generation = round
        cancelWait = clock.schedule(at: clock.now + delay) { [weak self] in
            guard let self, self.round == generation, self.cancelWait != nil else { return }
            self.cancelWait = nil
            // The core makes a fresh transport with a fresh route snapshot for each generation.
            if let resume = self.resume { resume(self.backoff) }
            else { self.begin() }
        }
        observe(round, .wait(delay))
    }

    private func record(_ attempt: Attempt, _ result: String) {
        log("Dial round=\(attempt.round) target=\(attempt.target.label) result=\(result)")
    }
}
