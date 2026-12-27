// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
@testable import iOS

#if DEBUG
/// A session list on the simulator, the iPad's sidebar or the iPhone's screen.
@MainActor
enum SessionListWindow {
    /// `list` in a window of its own, with the demo's projects.
    static func mount<List: View>(
        _ filter: SharedSessionListFilter,
        @ViewBuilder list: (HostConnection) -> List
    ) throws -> (AppState, UIWindow) {
        UserDefaults.standard.set(filter.rawValue, forKey: "sessionListFilter")
        let services = iOSServices(shared: SharedServices())
        let state = services.appState
        DemoContent.fill(state, recipesWorking: false)
        let pins = CertificateService()
        if pins.getIdentity() == nil { _ = try pins.generateIdentity(commonName: "Sidebar test") }
        let identity = EngineDeviceIdentity(try XCTUnwrap(pins.getIdentity()))
        let host = HostConnection(configuration: .init(
            primary: .init(host: "sidebar.invalid", port: 8765), identity: identity,
            trust: .pinned(try XCTUnwrap(identity.certificateDER)), client: HostConnection.deviceClientInfo()), appState: state)

        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: list(host)
            .environment(host).environment(state).environment(services.actionDispatcher)
            .environment(services.macRegistry).environment(services))
        window.makeKeyAndVisible()
        return (state, window)
    }

    /// What the bell of a row says.
    static let bellLabels = [L10n.attentionWaiting, L10n.sessionFinishedWhileAway]

    /// How many bells each thing that waits gives the list that shows its session once: none what
    /// Koe asks about it.
    static let waits: [(AlertReason, Int)] = [(.permission, 1), (.escalation, 0), (.question, 1), (.escalation, 0), (.blocked, 1)]

    /// The engine's «Lo que te espera», `board`'s, with `reason` alone, which names `session`.
    static func wait(_ session: UUID, for reason: AlertReason, on board: UUID) {
        let text = TextType(code: "test", text: "test")
        let alert = Alert(id: reason.rawValue, family: reason == .escalation ? .escalation : .needsYou, reason: reason,
                          title: text, body: text, since: 1, sessionID: EngineID.wire(session),
                          decisionID: reason == .escalation ? EngineID.wire(UUID()) : nil)
        EngineWaitingBoard.shared.received(EngineWaitingList(alerts: [alert], engineID: "demo", engineName: "Demo"),
                                           from: board, answer: { _ in })
    }
}
#endif
