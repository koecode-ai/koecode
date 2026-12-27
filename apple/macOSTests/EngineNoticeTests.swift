// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
#if os(iOS)
@testable import iOS
#else
@testable import KoeCode
#endif

@MainActor
final class EngineNoticeTests: XCTestCase {
    private struct Table: Decodable {
        let reasons: [Reason]
        let secondary_action: String
        let transitions: [Sequence]
        let close, auth_status: [Wire]

        struct Reason: Decodable {
            let key, title, advice, action: String
            let signals: [String]
            let auto_retry: Bool
            let icons: [String: String]
        }
        struct Sequence: Decodable {
            let id: String
            let steps: [Step]
        }
        struct Step: Decodable {
            let signal, state: String
            let announce: Bool
            let reason, detail: String?
        }
        struct Wire: Decodable {
            let code, outcome: String
            let engine_older, during_pairing: String?
        }
    }

    private func table() throws -> Table {
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("assets/connection-notice/cases.json"))
        return try JSONDecoder().decode(Table.self, from: data)
    }

    private func signal(_ name: String) throws -> HostConnectionStatus {
        let state: EngineConnectionState
        switch name {
        case "attempt", "retry": state = .connecting
        case "suspend": state = .disconnected(nil)
        case "reconnect": state = .closed(code: .slowConsumer, message: "revoked")
        case "unreachable": state = .disconnected(.handshakeTimedOut)
        case "Unreachable": state = .disconnected(.transport(.notOpen))
        case "notPaired": state = .disconnected(.notPaired)
        case "revoked": state = .closed(code: .revoked, message: "")
        case "certificateRejected": state = .disconnected(.transport(.serverCertificateRejected))
        case "macNeedsUpdate": state = .disconnected(.legacyHost)
        case "updateRequired": state = .closed(code: .protocolIncompatible, message: "")
        case "Incompatible.engine_older", "Incompatible.app_older":
            let line = name == "Incompatible.engine_older" ? 1 : 3
            state = .incompatible(.init(client: .init(min: 2, max: 2), engine: .init(min: line, max: line),
                                        engineAppVersion: "identical"))
        case "engine_state_failed": return .localStartFailed
        case "connected": return .connected
        default: throw NSError(domain: name, code: 1)
        }
        return HostConnectionStatus(state)
    }

    func testAvatarAndRing() {
        for (size, diameter, target) in [
            (SessionAvatarSize.phone, CGFloat(38), CGFloat(44)),
            (.pad, 34, 44), (.mac, 26, 28)
        ] {
            XCTAssertEqual(size.diameter, diameter)
            XCTAssertEqual(size.target, target)
            XCTAssertEqual(size.face / diameter, 31 / 38, accuracy: 1e-12)
            XCTAssertEqual(size.stroke / diameter, 2 / 38, accuracy: 1e-12)
            XCTAssertEqual(size.gap / diameter, 1.5 / 38, accuracy: 1e-12)
            XCTAssertEqual(size.face + 2 * (size.stroke + size.gap), diameter, accuracy: 1e-12)
        }
        var engine = EnginePresentation()
        for signal in [HostConnectionStatus.connecting, .connected, .connecting, .unreachable, .connecting, .connected] {
            engine.receive(signal)
            for reduce in [false, true] {
                for color in [SessionStatusColor.green, .blue, .orange, .purple, .gray] {
                    let ring = SessionRing(engine: engine, session: color, reduceMotion: reduce)
                    let attempting = engine.status == .connecting
                    XCTAssertEqual(ring.fraction, attempting ? 0.38 : 1)
                    XCTAssertEqual(ring.rotates, attempting && !reduce)
                    XCTAssertEqual(ring.color, attempting ? .gray : engine.status == .connected ? color : .red)
                    XCTAssertEqual(engine.sessionStatusColor(color), ring.color)
                }
            }
        }
    }

    func testAvatarStaysCenteredAtRetinaScales() throws {
        var engine = EnginePresentation()
        engine.receive(.connected)
        let project = ProjectSummary(id: UUID(), name: "Demo", color: "blue", icon: "folder.fill")
        for size in [SessionAvatarSize.phone, .pad, .mac] {
            for scale: CGFloat in [2, 3] {
                for isKoe in [true, false] {
                    let avatar = SessionAvatarImage(size: size, project: project, isKoe: isKoe,
                                                    sessionColor: .green, engine: engine)
                    let renderer = ImageRenderer(content: avatar.environment(\.displayScale, scale))
                    renderer.scale = scale
                    let image = try XCTUnwrap(renderer.cgImage)
                    let n = Int(size.diameter * scale)
                    XCTAssertEqual(image.width, n)
                    XCTAssertEqual(image.height, n)
                    let context = try XCTUnwrap(CGContext(data: nil, width: n, height: n, bitsPerComponent: 8,
                                                          bytesPerRow: n * 4, space: CGColorSpaceCreateDeviceRGB(),
                                                          bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
                    context.draw(image, in: CGRect(x: 0, y: 0, width: n, height: n))
                    defer { withExtendedLifetime(context) {} }
                    let pixels = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
                    // Compare opposite edges through the centre. A half-pixel shift
                    // changes coverage even when the layout reports the same centre.
                    for i in 0..<(n / 2) {
                        let j = n - 1 - i
                        for (a, b) in [(n / 2 * n + i, n / 2 * n + j), (i * n + n / 2, j * n + n / 2)] {
                            XCTAssertEqual(Int(pixels[4 * a + 3]), Int(pixels[4 * b + 3]), accuracy: 5,
                                           "\(size) at \(scale)x, Koe: \(isKoe), pixel \(i)")
                        }
                    }
                }
            }
        }
    }

    func testReducedMotionDrawsAPartialArcUntilFailure() throws {
        var engine = EnginePresentation()
        for size in [SessionAvatarSize.phone, .pad, .mac] {
            func rim() throws -> [Int] {
                let avatar = SessionAvatarImage(size: size, project: nil, isKoe: false,
                                                sessionColor: .green, engine: engine)
                let renderer = ImageRenderer(content: avatar.image(reduceMotion: true))
                renderer.scale = 4
                let image = try XCTUnwrap(renderer.cgImage)
                let n = image.width
                let context = try XCTUnwrap(CGContext(data: nil, width: n, height: n, bitsPerComponent: 8,
                                                      bytesPerRow: n * 4, space: CGColorSpaceCreateDeviceRGB(),
                                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
                context.draw(image, in: CGRect(x: 0, y: 0, width: n, height: n))
                defer { withExtendedLifetime(context) {} }
                let pixels = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
                // Sample halfway across the stroke, away from antialiased edges.
                let radius = Double(n) / 2 - Double(size.stroke * renderer.scale) / 2
                return (0..<100).map { index in
                    let angle = Double(index) * .pi / 50
                    let x = Int(radius * cos(angle) + Double(n) / 2)
                    let y = Int(radius * sin(angle) + Double(n) / 2)
                    return Int(pixels[4 * (y * n + x) + 3])
                }
            }
            engine.receive(.connected)
            engine.receive(.connecting)
            let arc = try rim()
            let peak = try XCTUnwrap(arc.max())
            XCTAssertGreaterThan(peak, 0)
            XCTAssertTrue((35...45).contains(arc.filter { $0 > peak / 2 }.count))
            engine.receive(.unreachable)
            let full = try rim()
            XCTAssertTrue(full.allSatisfy { $0 > 200 })
            engine.receive(.connecting)
            XCTAssertEqual(try rim(), full)
        }
    }

    #if os(iOS)
    func testPairingOffersConnectionOnlyForTheNewlyPairedEngineWhileOffline() {
        let focused = UUID(), paired = UUID()
        var connected = focused
        func target() -> UUID? {
            OnboardingView.connectionTarget(paired) { $0 == connected ? .connected : .offline(nil) }
        }
        XCTAssertEqual(target(), paired)
        connected = paired
        XCTAssertNil(target())
    }
    #endif

    func testReasonsAndTransitions() throws {
        let table = try table()
        for row in table.reasons {
            for name in row.signals {
                var model = EnginePresentation()
                model.receive(try signal(name))
                let notice = try XCTUnwrap(model.notice)
                XCTAssertEqual(notice.reason?.rawValue, row.key, name)
                XCTAssertEqual(notice.icon, row.icons["apple"], name)
                XCTAssertEqual(notice.actions.map(\.rawValue), [row.action, table.secondary_action], name)
                XCTAssertEqual(notice.autoRetry, row.auto_retry, name)
                let owner = UUID()
                var calls: [String] = []
                let actions = EngineNoticeActions(id: owner, name: "Studio") { id, action in
                    XCTAssertEqual(id, owner)
                    calls.append(action.rawValue)
                }
                let explanation = EngineOfflineExplanation(notice: notice, actions: actions)
                _ = explanation.body
                for action in notice.actions { actions(action) }
                XCTAssertEqual(calls, [row.action, table.secondary_action])
                XCTAssertTrue(notice.label(engine: actions.name).contains(notice.title))
                XCTAssertFalse(notice.title.isEmpty)
                XCTAssertFalse(notice.advice.isEmpty)
                if Bundle.main.preferredLocalizations.first == "es" {
                    XCTAssertEqual(notice.title, row.title)
                    XCTAssertEqual(notice.advice, row.advice)
                }
                model.receive(.connecting)
                model.receive(.disconnected)
                XCTAssertEqual(model.notice, notice)
            }
        }
        for sequence in table.transitions {
            var model = EnginePresentation()
            var emitted: [String] = []
            let observer = EngineAnnouncements.observer(visibleName: { "Studio" }) { emitted.append($0) }
            for step in sequence.steps {
                let count = emitted.count
                let previous = model.status
                switch step.signal {
                case "candidate_failed", "resume_open": break
                case "abandon": model.abandon()
                default: model.receive(try signal(step.signal))
                }
                let context = sequence.id + "/" + step.signal
                let phase: String
                switch model.liveState {
                case .connected: phase = "connected"
                case .connecting: phase = "connecting"
                case .reconnecting: phase = "reconnecting"
                case .offline: phase = "failed"
                case .needsPro: phase = "hidden"
                }
                XCTAssertEqual(phase, step.state, context)
                XCTAssertEqual(model.notice?.reason?.rawValue, step.reason, context)
                model.notifyChange(from: previous, to: observer)
                XCTAssertEqual(emitted.count, count + (step.announce ? 1 : 0), context)
                if step.announce {
                    XCTAssertEqual(emitted.last, model.notice?.label(engine: "Studio")
                                   ?? L10n.engineStatusLabel(engine: "Studio", status: L10n.connected), context)
                }
                if let detail = step.detail {
                    XCTAssertEqual(model.status, try signal(detail))
                    XCTAssertNotNil(model.notice?.detail)
                    XCTAssertEqual(model.notice?.displayDetail != nil, detail != "notPaired")
                } else { XCTAssertNil(model.notice?.detail) }
                if model.liveState.isAttempting {
                    XCTAssertEqual(model.notice?.actions, [.details])
                    XCTAssertEqual(model.notice?.advice, L10n.engineNoticeQueue)
                }
            }
        }
    }

    func testReobservingAndHidingAnEngineAreSilent() {
        var model = EnginePresentation()
        var emitted: [String] = []
        var name: String? = "A"
        func observe() -> (EngineLiveState, EngineConnectionNotice?) -> Void {
            EngineAnnouncements.observer(visibleName: { name }) { emitted.append($0) }
        }
        let observer = observe()
        for signal in [HostConnectionStatus.connecting, .unreachable, .connecting, .connecting, .connected, .revoked] {
            let previous = model.status
            model.receive(signal)
            model.notifyChange(from: previous, to: observe())
        }
        name = nil
        model.receive(.connected)
        model.notifyChange(from: .revoked, to: observer)
        XCTAssertEqual(emitted, [
            EngineConnectionNotice.attempting(returning: false).label(engine: "A"),
            EngineConnectionNotice.failed(.unreachable).label(engine: "A"),
            L10n.engineStatusLabel(engine: "A", status: L10n.connected),
            EngineConnectionNotice.failed(.revoked).label(engine: "A")
        ])
    }

    func testWire() throws {
        let table = try table()
        for row in table.close {
            let code = CloseCode(rawValue: row.code)
            let state = EngineConnectionState.closed(code: code, message: "revoked")
            var model = EnginePresentation()
            model.receive(.connected)
            model.receive(HostConnectionStatus(state))
            XCTAssertEqual(model.notice?.reason?.rawValue ?? "reconnect", row.outcome)
            XCTAssertEqual(state.reconnects, row.outcome == "reconnect")
            if let older = row.engine_older {
                XCTAssertEqual(EngineDialCoordinator.Failure.close(code, engineOlder: true), .updateEngine)
                XCTAssertEqual(EngineConnectionNotice.failed(try signal("Incompatible.engine_older")).reason?.rawValue, older)
            }
        }
        let version = Int64(EngineProtocolRange.current.max)
        for row in table.auth_status {
            let auth = AuthStatus(authenticated: false, reason: .init(rawValue: row.code),
                                  protocolVersion: version, minProtocolVersion: version, appVersion: "")
            for mode in [EngineDialCoordinator.Mode.link, .reconnect] {
                let outcome: String
                switch EngineDialCoordinator.Greeting.check(auth, mode: mode) {
                case .session: outcome = "continue_session"
                case .pairing: outcome = "continue_pairing"
                case .refused(.notPaired), .refused(.certificateRejected): outcome = "pair_again"
                default: outcome = "unexpected"
                }
                XCTAssertEqual(outcome, mode == .link ? row.during_pairing ?? row.outcome : row.outcome)
            }
        }
    }

    func testDiagnosticsKeepTheAnnouncementSeparateFromTheDeviceDraft() {
        let rows = [DirectAddress(kind: .localName, host: "studio.local", port: 4321),
                    DirectAddress(kind: .shortName, host: "studio", port: 4321),
                    DirectAddress(kind: .ip, host: "2001:db8::1", port: 9000),
                    DirectAddress(kind: .additional, host: "studio.local", port: 4321)]
        var mac = PairedMac(id: UUID(), name: "Studio", localHost: "old.local", remoteHost: nil,
                            port: 8765, deviceId: UUID(), addedAt: .now)
        mac.routes.replace(with: rows)
        mac.routes.edit(.init(host: "alternate.example", port: 1234))
        XCTAssertEqual(rows[2].diagnosticEndpoint, "[2001:db8::1]:9000")
        var draft = DeviceAddressDraft(mac)
        XCTAssertFalse(DeviceAddressDraft.portLabel.contains(where: \.isNumber))
        XCTAssertEqual(draft.port, "1234")
        XCTAssertTrue(draft.valid)
        draft.port = "0"
        XCTAssertFalse(draft.valid)
        draft.host = ""
        XCTAssertTrue(draft.valid)
        mac.routes.edit(nil)
        guard case .advertised(let saved) = mac.routes.source else { return XCTFail("Lost addresses") }
        XCTAssertEqual(saved, rows)
        XCTAssertEqual(DeviceAddressDraft(mac).port, "8765")
    }

    func testRouteHistoryDoesNotMoveOnRetry() {
        var model = EnginePresentation()
        model.receive(.connecting)
        XCTAssertNil(model.lastRoute())
        model.receive(.connected, path: .tailcatDirect)
        model.receive(.connected, path: .tailcatRelay)
        let loss = Date.now
        model.receive(.disconnected, now: loss)
        model.receive(.connecting, now: loss.addingTimeInterval(60))
        model.receive(.unreachable)
        XCTAssertEqual(model.lostAt, loss)
        XCTAssertEqual(model.lastRoute(at: loss.addingTimeInterval(120)),
                       L10n.connectionPathLast(route: L10n.connectionPathTailcatRelay, duration: L10n.engineDurationMinutes(minutes: "2")))
        model.receive(.connected, path: .computer)
        XCTAssertNil(model.lastRoute())
        XCTAssertNil(model.notice)
        XCTAssertEqual(model.route?.localizedName, L10n.enginesThisComputer)
    }
}
