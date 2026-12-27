// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

final class EngineDialCoordinatorTests: XCTestCase {
    private func data(_ name: String) throws -> Data {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        return try Data(contentsOf: root.appendingPathComponent("assets/\(name)/cases.json"))
    }

    private struct Table: Decodable {
        let version: Int
        let cases: [Row]
    }

    private struct Row: Decodable {
        let id: String
        let input: Input
        let expected: [Event]
    }

    private struct Input: Decodable {
        enum Network: String, Decodable { case wifi, cellular }
        let network: Network
        let mode: String
        let direct: [Route]
        let app: Route?
        let tunnel: Bool
        let until: Int
        let events: [Event]
    }

    private struct Route: Decodable {
        let id: String
        let host: String
        let port: UInt16
        var endpoint: EngineTCPEndpoint { .init(host: host, port: port) }
    }

    private struct Event: Decodable, Hashable {
        let ms: Int
        let round: Int
        let op: String
        var candidate: String?
        var delay: Int?
    }

    private typealias Dial = EngineDialCoordinator

    @MainActor private final class Clock: EngineDialClock {
        var now = Duration.zero
        var timers: [Int: (Duration, () -> Void)] = [:]
        var serial = 0

        func schedule(at deadline: Duration, _ action: @escaping @MainActor () -> Void) -> () -> Void {
            serial += 1
            let key = serial
            timers[key] = (deadline, action)
            return { [weak self] in self?.timers[key] = nil }
        }

        func advance(_ ms: Int, inclusive: Bool) {
            let end = Duration.milliseconds(ms)
            XCTAssertLessThanOrEqual(now, end)
            while let (id, timer) = timers.min(by: {
                ($0.value.0, $0.key) < ($1.value.0, $1.key)
            }), timer.0 < end || (inclusive && timer.0 == end) {
                timers[id] = nil
                now = max(now, timer.0)
                timer.1()
            }
            now = end
        }
    }

    @MainActor private final class Driver {
        let clock = Clock()
        let input: Input
        var trace: [Event] = []
        var log: [String] = []
        var attempts: [String: Dial.Attempt] = [:]
        var opened = Set<String>()
        var adopted: Dial.Attempt?
        var claims = 0

        init(_ input: Input) { self.input = input }

        func record(_ op: String, _ round: Int, _ id: String? = nil, delay: Duration? = nil) {
            func ms(_ d: Duration) -> Int {
                let value = Int(d / .milliseconds(1))
                XCTAssertEqual(d, .milliseconds(value))
                return value
            }
            trace.append(Event(ms: ms(clock.now), round: round, op: op, candidate: id, delay: delay.map(ms)))
        }

        func name(_ attempt: Dial.Attempt) -> String {
            switch attempt.target {
            case .direct(let endpoint):
                let routes = input.direct + [input.app].compactMap { $0 }
                guard let route = routes.first(where: { $0.endpoint == endpoint }) else {
                    XCTFail("Unknown destination")
                    return "?"
                }
                return route.id
            case .tunnel(let port):
                XCTAssertTrue(input.tunnel)
                XCTAssertEqual(port, 8765)
                return "t"
            }
        }

        func run() throws {
            let mode = try XCTUnwrap(Dial.Mode(rawValue: input.mode))
            let dial = Dial(mode: mode, clock: clock, snapshot: {
                (EngineRoutes(source: .link(self.input.direct.map(\.endpoint)), additional: self.input.app?.endpoint).snapshot,
                 self.input.tunnel ? 8765 : nil)
            }, launch: { attempt in
                let id = self.name(attempt)
                let round = attempt.round
                XCTAssertNil(self.attempts.updateValue(attempt, forKey: "\(round)/\(id)"))
                self.record("start", round, id)
                return { self.record("cancel", round, id) }
            }, observe: { round, event in
                switch event {
                case .failed(let attempt, let reason):
                    let op: String
                    switch reason {
                    case .pin: op = "pin"
                    case .revoked: op = "revoked"
                    case .timeout: op = "timeout"
                    default: op = attempt.greeted ? "drop" : "fail"
                    }
                    self.record(op, round, self.name(attempt))
                case .idle: self.record("idle", round)
                case .terminal(.pin): self.record("untrusted", round)
                case .terminal(.revoked), .claimLost: break
                case .terminal: XCTFail("Unexpected terminal refusal")
                case .restart: self.record("restart", round)
                case .stop: self.record("stop", round)
                case .wait(let delay): self.record("wait", round, delay: delay)
                case .cancelWait: self.record("cancelWait", round)
                }
            }, log: { self.log.append($0) })
            dial.start()
            for event in input.events {
                clock.advance(event.ms, inclusive: event.op != "welcome" && event.op != "authenticated")
                guard let id = event.candidate else {
                    XCTAssertEqual(event.round, dial.round)
                    switch event.op {
                    case "change": dial.networkChanged()
                    case "retry": dial.retry()
                    case "stop": dial.stop()
                    default: XCTFail("Unknown round event \(event.op)")
                    }
                    continue
                }
                let key = "\(event.round)/\(id)"
                let attempt = try XCTUnwrap(attempts[key], key)
                let round = event.round
                switch event.op {
                case "open", "welcome", "authenticated":
                    if opened.insert(key).inserted {
                        attempt.opened(.init(close: { self.record("close", round, id) }, adopt: {
                            self.adopted = attempt
                            self.record("win", round, id)
                        }, claim: {
                            XCTAssertTrue(self.adopted === attempt)
                            self.claims += 1
                            XCTAssertEqual(self.claims, 1)
                            self.record("claim", round, id)
                        }))
                    } else { XCTAssertNotEqual(event.op, "open") }
                    if event.op != "open" {
                        let authenticated = mode == .reconnect || event.op == "authenticated"
                        let version = Int64(EngineProtocolRange.current.max)
                        let auth = AuthStatus(authenticated: authenticated, reason: authenticated ? nil : .pairingRequired,
                                              protocolVersion: version, minProtocolVersion: version, appVersion: "private-version")
                        if attempt.authenticate(auth) != nil { attempt.welcome(authenticated: authenticated) }
                    }
                case "pin": attempt.failed(.serverCertificateRejected)
                case "fail", "drop": attempt.failed(.connectionLost(posixCode: nil, description: "private-error revoked"))
                case "revoked": attempt.closed(Close(code: .revoked, message: "private-error retry"))
                default: XCTFail("Unknown candidate event \(event.op)")
                }
            }
            clock.advance(input.until, inclusive: true)
            let observed = trace
            dial.stop()
            XCTAssertTrue(clock.timers.isEmpty)
            trace = observed
            XCTAssertFalse(log.joined().contains("private-"))
        }
    }

    @MainActor func testEveryConnectionCase() throws {
        let table = try JSONDecoder().decode(Table.self, from: data("connections"))
        XCTAssertEqual(table.version, 1)
        XCTAssertEqual(table.cases.count, 35)
        var ran = Set<String>()
        for row in table.cases {
            print("Connection case \(row.id)")
            let driver = Driver(row.input)
            do { try driver.run() } catch { XCTFail("\(row.id): \(error)"); continue }
            XCTAssertTrue(ran.insert(row.id).inserted, row.id)
            func counts(_ events: [Event]) -> [Event: Int] {
                Dictionary(grouping: events, by: { $0 }).mapValues(\.count)
            }
            XCTAssertEqual(counts(driver.trace), counts(row.expected), row.id)
        }
        XCTAssertEqual(ran, Set(table.cases.map(\.id)))
    }

    private struct Notices: Decodable {
        struct Wire: Decodable {
            let code: String
            let outcome: String
            let during_pairing: String?
            let engine_older: String?
        }
        let close: [Wire]
        let auth_status: [Wire]
    }

    @MainActor func testWireDecisions() throws {
        let notices = try JSONDecoder().decode(Notices.self, from: data("connection-notice"))
        func outcome(_ failure: Dial.Failure) -> String {
            switch failure {
            case .certificateRejected, .notPaired, .revoked: "pair_again"
            case .updateApp: "update_app"
            case .updateEngine: "update_engine"
            default: "reconnect"
            }
        }
        let version = Int64(EngineProtocolRange.current.max)
        for row in notices.close {
            let code = CloseCode(rawValue: row.code)
            let failure = Dial.Failure.close(code)
            XCTAssertEqual(outcome(failure), row.outcome, row.code)
            XCTAssertEqual(failure.terminal, row.outcome != "reconnect", row.code)
            XCTAssertEqual(outcome(.close(code, engineOlder: true)), row.engine_older ?? row.outcome)
        }
        for row in notices.auth_status {
            for mode in [Dial.Mode.link, .reconnect] {
                for text in ["revoked", "retry", "0.0.0", "999.0.0"] {
                    var auth = AuthStatus(authenticated: false, reason: .init(rawValue: row.code),
                                          protocolVersion: version, minProtocolVersion: version, appVersion: text)
                    let actual: String
                    switch Dial.Greeting.check(auth, mode: mode) {
                    case .device: actual = "device"
                    case .session: actual = "continue_session"
                    case .pairing: actual = "continue_pairing"
                    case .refused(let failure): actual = outcome(failure)
                    }
                    XCTAssertEqual(actual, mode == .link ? row.during_pairing ?? row.outcome : row.outcome)
                    auth.protocolVersion = Int64(EngineProtocolRange.current.min) - 1
                    auth.minProtocolVersion = auth.protocolVersion
                    XCTAssertEqual(Dial.Greeting.check(auth, mode: mode), .refused(.updateEngine))
                    auth.protocolVersion = version + 1
                    auth.minProtocolVersion = version + 1
                    XCTAssertEqual(Dial.Greeting.check(auth, mode: mode), .refused(.updateApp))
                }
            }
        }
    }

    @MainActor func testLogsAndTerminalStateIgnorePeerText() throws {
        for text in ["revoked", "unauthorized", "koecode://pair?t=token&tc=key", "https://relay.example/private"] {
            let clock = Clock()
            var logs = [String]()
            var starts = [Dial.Attempt]()
            var terminal: Dial.Failure?
            let dial = Dial(mode: .reconnect, clock: clock, snapshot: {
                ([.init(host: "host.local", port: 11), .init(host: "wss://user:secret@host", port: 22)], 8765)
            }, launch: { attempt in starts.append(attempt); return {} }, observe: { _, event in
                if case .terminal(let failure) = event { terminal = failure }
            }, log: { logs.append($0) })
            dial.start()
            try XCTUnwrap(starts.first).failed(.connectionFailed(posixCode: nil, description: text))
            clock.advance(250, inclusive: true)
            let second = try XCTUnwrap(starts.last)
            second.failed(.serverCertificateRejected)
            let tunnel = try XCTUnwrap(starts.last)
            tunnel.opened(.init(close: {}, adopt: {}, claim: { XCTFail() }))
            let version = Int64(EngineProtocolRange.current.max)
            _ = tunnel.authenticate(.init(authenticated: true, protocolVersion: version,
                                          minProtocolVersion: version, appVersion: text))
            tunnel.welcome(authenticated: true)
            second.failed(.connectionLost(posixCode: nil, description: text))
            tunnel.closed(.init(code: .revoked, message: text))
            dial.networkChanged()
            clock.advance(30000, inclusive: true)
            XCTAssertEqual(terminal, .revoked)
            XCTAssertEqual(logs, [
                "Dial round=1 target=direct result=start",
                "Dial round=1 target=direct result=unreachable",
                "Dial round=1 target=direct result=start",
                "Dial round=1 target=direct result=pin",
                "Dial round=1 target=tailcat result=start",
                "Dial round=1 target=tailcat result=win",
                "Dial round=1 target=tailcat result=revoked"
            ])
        }
    }

    @MainActor func testIndependentBridgeTransportAndGreetingBudgets() throws {
        let clock = Clock()
        var attempts = [Dial.Attempt]()
        var failures = [Dial.Failure]()
        let dial = Dial(mode: .reconnect, clock: clock, snapshot: { ([], 8765) }, launch: {
            attempts.append($0)
            return {}
        }, observe: { _, event in
            if case .failed(_, let failure) = event { failures.append(failure) }
        }, log: { _ in })
        dial.start()
        clock.advance(11999, inclusive: true)
        XCTAssertTrue(failures.isEmpty)
        clock.advance(12000, inclusive: true)
        XCTAssertEqual(failures, [.timeout])
        clock.advance(12500, inclusive: true)
        let next = try XCTUnwrap(attempts.last)
        clock.advance(23500, inclusive: true)
        next.bridgeReady()
        clock.advance(37500, inclusive: true)
        var closes = 0
        next.opened(.init(close: { closes += 1 }, adopt: {}, claim: {}))
        clock.advance(47499, inclusive: true)
        XCTAssertEqual(closes, 0)
        clock.advance(47500, inclusive: true)
        XCTAssertEqual(closes, 1)
        XCTAssertEqual(failures, [.timeout, .timeout])
        dial.stop()
        dial.networkChanged()
        clock.advance(60000, inclusive: true)
        XCTAssertEqual(attempts.count, 2)
        XCTAssertTrue(clock.timers.isEmpty)
    }

    @MainActor func testLateTimerCannotExtendDirectPreference() throws {
        let clock = Clock()
        var attempts = [Dial.Attempt]()
        var adopted = [Int]()
        var closed = [Int]()
        let dial = Dial(mode: .reconnect, clock: clock, snapshot: {
            ([.init(host: "host.local", port: 11)], 8765)
        }, launch: {
            attempts.append($0)
            return {}
        }, observe: { _, _ in }, log: { _ in })
        dial.start()
        clock.advance(400, inclusive: true)
        let version = Int64(EngineProtocolRange.current.max)
        let auth = AuthStatus(authenticated: true, protocolVersion: version,
                              minProtocolVersion: version, appVersion: "")
        for (index, attempt) in attempts.enumerated() {
            attempt.opened(.init(close: { closed.append(index) }, adopt: { adopted.append(index) }, claim: { XCTFail() }))
            XCTAssertEqual(attempt.authenticate(auth), .device)
        }
        XCTAssertEqual(attempts.count, 2)
        try XCTUnwrap(attempts.last).welcome(authenticated: true)
        clock.now += .milliseconds(151)
        try XCTUnwrap(attempts.first).welcome(authenticated: true)
        XCTAssertEqual(adopted, [1])
        XCTAssertEqual(closed, [0])
        clock.advance(30000, inclusive: true)
        dial.stop()
        XCTAssertEqual(closed, [0, 1])
    }
}
