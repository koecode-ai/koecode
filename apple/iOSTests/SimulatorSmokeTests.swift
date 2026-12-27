// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import Foundation
import KoeWire
import SwiftUI
import XCTest
@testable import iOS

/// The iOS app, built for iOS and running on a simulator, pairs with an engine of the oracle,
/// sees its project and session and has one chat turn — with the app's own classes: the pairing
/// flow of `iOSServices`, the app's `MacRegistry` and pin store, `HostConnection`, `AppState` and
/// `ActionDispatcher`.
///
/// Run only by the iOS oracle script, which starts the engine (127.0.0.1, a free port), opens
/// the pairing window, prepares the project and the session, creates a
/// simulator of its own (so the keychain and `MacRegistry` start empty and are thrown away)
/// and hands everything in as `TEST_RUNNER_` variables, which xcodebuild gives this process
/// without the prefix. Outside the oracle the test is skipped; inside it, a missing variable
/// fails it.
///
/// The target only builds and launches with what the oracle passes to xcodebuild (never in
/// `project.pbxproj`): `TEST_HOST` set to `iOS.app/iOS` for this target alone, the module maps
/// of the app's C packages (yyjson, FluidAudio's wrappers) that this target does not link,
/// ad-hoc signing (unsigned, the glasses SDK's setup traps in Debug and there is no keychain),
/// and no parallel testing (it would pair a clone of the simulator).
@MainActor
final class SimulatorSmokeTests: XCTestCase {
    nonisolated static let skipReason = "only with KOE_ORACLE=1"

    /// What the oracle prepared.
    struct Oracle {
        let host: String
        let port: UInt16
        let pin: String
        let projectID: UUID
        let projectName: String
        let sessionID: UUID
        let sessionName: String
        /// The prompt sent, and the reply the fake claude's script gives it.
        let prompt: String
        let reply: String

        static func fromEnvironment(_ environment: [String: String] = ProcessInfo.processInfo.environment) throws -> Oracle {
            guard environment["KOE_ORACLE"] == "1" else { throw XCTSkip(skipReason) }
            var missing: [String] = []
            func value(_ name: String) -> String {
                let text = environment["KOE_SMOKE_\(name)"]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                if text.isEmpty { missing.append("KOE_SMOKE_\(name)") }
                return text
            }
            let host = value("HOST"), port = value("PORT"), pin = value("PIN")
            let projectID = value("PROJECT_ID"), projectName = value("PROJECT_NAME")
            let sessionID = value("SESSION_ID"), sessionName = value("SESSION_NAME")
            let prompt = value("PROMPT"), reply = value("REPLY")
            guard missing.isEmpty else {
                throw SmokeSetupError("under the oracle, but without \(missing.joined(separator: ", ")) "
                                      + "(passed as TEST_RUNNER_<name>)")
            }
            guard let portNumber = UInt16(port), portNumber != 0 else { throw SmokeSetupError("KOE_SMOKE_PORT is not a port: \(port)") }
            guard let project = EngineID.app(projectID) else { throw SmokeSetupError("KOE_SMOKE_PROJECT_ID is not an id: \(projectID)") }
            guard let session = EngineID.app(sessionID) else { throw SmokeSetupError("KOE_SMOKE_SESSION_ID is not an id: \(sessionID)") }
            return Oracle(host: host, port: portNumber, pin: pin, projectID: project, projectName: projectName,
                          sessionID: session, sessionName: sessionName, prompt: prompt, reply: reply)
        }
    }

    func testPairsListsAndHasATurnOnTheSimulator() async throws {
        let oracle = try Oracle.fromEnvironment()
        // Construct the chat environment before pairing. Its registry would
        // otherwise open a second connection alongside the one under test.
        let services = AppServices().ios

        // Pairing as the app does it (`iOSServices.makePairingFlow`: this device's
        // keychain identity, made the first time), the PIN exchange (`pairing.pin_exchange` and
        // `pairing.pin_confirm`, the engine's `Tb` checked), then the
        // pinned connection up to an authenticated `welcome`; the Mac saved in the app's registry.
        let pins = CertificateService()
        let registry = MacRegistry(certificateService: pins, pushRegistrar: nil)
        let flow = iOSServices.makePairingFlow(certificateService: pins, macRegistry: registry)
        addTeardownBlock { @MainActor in flow.cancel() }
        await flow.connect(host: oracle.host, port: oracle.port)
        XCTAssertEqual(flow.phase, .awaitingPin, "connected in pairing mode, asking for the PIN")
        guard flow.phase == .awaitingPin else { return }
        await flow.pair(pin: oracle.pin)
        XCTAssertEqual(flow.phase, .success, "pin error: \(String(describing: flow.pinError))")
        let welcome = try XCTUnwrap(flow.pairedWelcome, "no authenticated welcome")
        XCTAssertTrue(welcome.authenticated)
        let mac = try XCTUnwrap(flow.pairedMac)
        // Later AppServices instances would reconnect and replace the demo projects, hiding the Tasks panel.
        addTeardownBlock { @MainActor in
            registry.forget(id: mac.id)
            let restored = MacRegistry(certificateService: pins, pushRegistrar: nil)
            XCTAssertFalse(restored.macs.contains { $0.id == mac.id })
            XCTAssertNil(pins.pinnedCertificate(for: mac.id))
        }
        XCTAssertEqual(mac.localHost, oracle.host)
        XCTAssertEqual(mac.port, oracle.port)
        XCTAssertTrue(welcome.deviceID.map(mac.hasDeviceId) ?? false,
                      "the device id the engine gave: \(String(describing: welcome.deviceID))")
        XCTAssertNotNil(pins.pinnedCertificate(for: mac.id), "the engine's certificate pinned under the entry")
        XCTAssertTrue(registry.macs.contains { $0.id == mac.id })
        let reloaded = MacRegistry(certificateService: CertificateService(), pushRegistrar: nil)
        XCTAssertTrue(reloaded.macs.contains { $0.id == mac.id }, "the Mac is saved in the app's registry, not only in memory")

        // The app's connection to that entry (as `iOSServices.hostConfiguration`), feeding the
        // app's state through its dispatcher.
        let identity = try XCTUnwrap(pins.getIdentity(), "the device identity in the keychain")
        let configuration = try XCTUnwrap(
            HostConnection.Configuration(pairedMac: mac, pins: pins, identity: EngineDeviceIdentity(identity),
                                         client: HostConnection.deviceClientInfo(),
                                         primary: EngineTCPEndpoint(host: mac.localHost, port: mac.port),
                                         fallback: nil),
            "no pin for the paired Mac")
        let appState = services.appState
        let dispatcher = services.actionDispatcher
        let connection = HostConnection(configuration: configuration, appState: appState)
        connection.attach(dispatcher: dispatcher)
        connection.remembersWelcomes(in: registry, macId: mac.id)
        addTeardownBlock { await connection.stop() }
        let rpcs = SmokeRPCLog()
        await connection.client.setRPCObserver(rpcs.observer)
        var events: [AppEvent] = []
        let subscription = dispatcher.eventPublisher.sink { event in
            MainActor.assumeIsolated { events.append(event) }
        }
        defer { subscription.cancel() }

        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "not connected with the pin: \(state)")
        guard state.isConnected else { return }
        XCTAssertEqual(registry.macs.first { $0.id == mac.id }?.engineId, connection.info?.engineID,
                       "the engine's id remembered in the entry")

        // The project and the session of `session.list`, with its id, name and project.
        let listed = try await connection.client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(10)).sessions
        let entry = try XCTUnwrap(listed.first { EngineID.app($0.id) == oracle.sessionID },
                                  "the oracle's session in session.list: \(listed.map(\.id))")
        XCTAssertEqual(entry.name, oracle.sessionName)
        XCTAssertEqual(entry.projectID.flatMap(EngineID.app), oracle.projectID)
        try await waitUntil(15, "AppState has the project and the session, running and idle") {
            appState.projects.contains { $0.id == oracle.projectID }
                && appState.sessions[oracle.sessionID]?.isSessionReady == true
                && appState.sessions[oracle.sessionID]?.isProcessing == false
        }
        XCTAssertEqual(appState.projects.first { $0.id == oracle.projectID }?.name, oracle.projectName)
        let session = try XCTUnwrap(appState.sessions[oracle.sessionID])
        XCTAssertEqual(session.name, entry.name)
        XCTAssertEqual(session.projectId, oracle.projectID)

        // The session shown, as tapping it in the list does, and its chat loaded.
        let histories = rpcs.calls(RPCMethods.ChatHistory.name).count
        connection.selectSession(oracle.sessionID)
        XCTAssertEqual(appState.activeSessionId, oracle.sessionID)
        try await waitUntil(10, "the shown session's chat loads") {
            rpcs.calls(RPCMethods.ChatHistory.name).dropFirst(histories)
                .contains { $0.params["session_id"] == .string(EngineID.wire(oracle.sessionID)) }
                && !appState.historyLoadingSessionIds.contains(oracle.sessionID)
        }
        try await Task.sleep(for: .milliseconds(100))

        // A prompt through the chat's input, as the app sends one.
        let mark = events.count
        let sent = Date()
        dispatcher.onTranscriptionReady?(oracle.prompt, false)
        func messages(_ type: iOS.MessageType) -> [ChatMessage] {
            (appState.sessions[oracle.sessionID]?.messages ?? []).filter { $0.type == type }
        }
        func sessionEvents() -> [AppEventType] {
            events.dropFirst(mark).filter { $0.sessionId == oracle.sessionID }.map(\.type)
        }
        func turnState() -> String {
            let snapshot = appState.sessions[oracle.sessionID]
            return "user \(messages(.user).map(\.text)), assistant \(messages(.assistant).map(\.text)), "
                + "events \(sessionEvents()), processing \(String(describing: snapshot?.isProcessing)), "
                + "session.send \(rpcs.count(RPCMethods.SessionSend.name))"
        }
        try await waitUntil(30, "the reply «\(oracle.reply)» and the session back to idle", state: turnState) {
            messages(.assistant).contains { $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == oracle.reply }
                && sessionEvents().contains(.processingFinished)
                && appState.sessions[oracle.sessionID]?.isProcessing == false
        }
        let elapsed = Date().timeIntervalSince(sent)
        XCTAssertLessThan(elapsed, 30, "the turn took \(elapsed) s")

        XCTAssertEqual(rpcs.count(RPCMethods.SessionSend.name), 1, "one session.send")
        XCTAssertEqual(messages(.user).filter { $0.text == oracle.prompt }.count, 1,
                       "the prompt once: \(messages(.user).map(\.text))")
        XCTAssertEqual(messages(.assistant).filter {
            $0.text.trimmingCharacters(in: .whitespacesAndNewlines) == oracle.reply
        }.count, 1, "the reply once")
        let turn = sessionEvents()
        let started = turn.firstIndex(of: .processingStarted)
        let finished = turn.lastIndex(of: .processingFinished)
        XCTAssertNotNil(started, "the session went through «processing»: \(turn)")
        XCTAssertNotNil(finished, "and back to idle: \(turn)")
        if let started, let finished { XCTAssertLessThan(started, finished) }

        let observed = appState.observedSession(for: oracle.sessionID)
        dispatcher.onTranscriptionReady?("Stream conversation", false)
        func received(_ fragment: String) -> Bool {
            observed.messages.contains { $0.type == .assistant && $0.text.contains(fragment) }
        }
        try await waitUntil(15, "long history") { received("History line 119") }
        let chat = ChatView(sessionId: oracle.sessionID, session: observed, host: connection,
                            actionDispatcher: dispatcher, appState: appState, onViewTerminal: {})
            .environment(services)
        let host = UIHostingController(rootView: chat)
        let navigation = UINavigationController(rootViewController: host)
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = navigation
        window.isHidden = false
        defer { window.isHidden = true }
        func capture(_ name: String) {
            window.layoutIfNeeded()
            let image = UIGraphicsImageRenderer(bounds: window.bounds).image { context in
                window.layer.render(in: context.cgContext)
            }
            let shot = XCTAttachment(image: image)
            shot.name = name
            shot.lifetime = .keepAlways
            add(shot)
        }
        func findChat(_ view: UIView) -> UIScrollView? {
            if let scroll = view as? UIScrollView, scroll.contentSize.height > scroll.bounds.height { return scroll }
            for child in view.subviews {
                if let chat = findChat(child) { return chat }
            }
            return nil
        }
        try await waitUntil(5, "enter session with new messages") { findChat(host.view) != nil }
        let viewport = try XCTUnwrap(findChat(host.view))
        func gap() -> CGFloat {
            viewport.contentSize.height + viewport.adjustedContentInset.bottom - viewport.bounds.maxY
        }
        try await waitUntil(8, "visible stream") { received("Part 3 line 9") }
        capture("01-stream")
        XCTAssertEqual(gap(), 0, accuracy: 1)
        let details = UIHostingController(rootView: Text("Usage"))
        navigation.pushViewController(details, animated: false)
        let previous = viewport.contentSize.height
        try await waitUntil(8, "stream behind details") { received("Part 7 line 9") }
        capture("02-away")
        navigation.popViewController(animated: false)
        try await waitUntil(5, "new lines laid out") { viewport.contentSize.height > previous }
        capture("03-return")
        XCTAssertEqual(gap(), 0, accuracy: 1)
        // Drive the same drag boundaries as a finger, without momentum.
        viewport.delegate?.scrollViewWillBeginDragging?(viewport)
        viewport.setContentOffset(CGPoint(x: 0, y: viewport.contentOffset.y - 500), animated: false)
        viewport.delegate?.scrollViewDidEndDragging?(viewport, willDecelerate: false)
        try await waitUntil(5, "reading earlier lines") { gap() > 400 }
        let reading = viewport.contentOffset.y
        let count = observed.messages.count
        try await waitUntil(5, "stream while reading") { observed.messages.count > count }
        XCTAssertEqual(viewport.contentOffset.y, reading, accuracy: 1)
        let height = viewport.contentSize.height
        navigation.pushViewController(details, animated: false)
        try await waitUntil(12, "last streamed line") { received("Part 16 line 9") }
        navigation.popViewController(animated: false)
        try await waitUntil(5, "remaining lines laid out") { viewport.contentSize.height > height }
        capture("04-reading")
        XCTAssertEqual(viewport.contentOffset.y, reading, accuracy: 1)
    }

    /// Waits until `condition` holds, checking every 50 ms; fails with `what` (and what `state`
    /// says then) after `seconds`.
    private func waitUntil(_ seconds: Double, _ what: String, state: (@MainActor () -> String)? = nil,
                           _ condition: @MainActor () async throws -> Bool) async throws {
        let deadline = Date().addingTimeInterval(seconds)
        while true {
            if try await condition() { return }
            if Date() >= deadline {
                let detail = state.map { ": " + $0() } ?? ""
                throw SmokeSetupError("timed out after \(seconds) s waiting for \(what)\(detail)")
            }
            try await Task.sleep(for: .milliseconds(50))
        }
    }
}

struct SmokeSetupError: Error, CustomStringConvertible {
    let description: String
    init(_ description: String) { self.description = description }
}

/// Every rpc the app's connection sent, once settled.
final class SmokeRPCLog: @unchecked Sendable {
    private let lock = NSLock()
    private var records: [EngineRPCRecord] = []

    var observer: EngineRPCObserver {
        { [weak self] record in self?.lock.withLock { self?.records.append(record) } }
    }

    func calls(_ method: String) -> [EngineRPCRecord] {
        lock.withLock { records.filter { $0.method == method } }
    }

    func count(_ method: String) -> Int { calls(method).count }
}
