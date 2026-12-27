// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import SwiftUI
import KoeWire
import os
#if os(iOS)
import UIKit
#endif

nonisolated enum SessionDefaultView {
    /// This device's own view, what it opens sessions in while the setting is not saved.
    @MainActor static var own: SessionView {
        #if os(iOS)
        UIDevice.current.userInterfaceIdiom == .pad ? .terminal : .chat
        #elseif os(macOS)
        .terminal
        #else
        .chat
        #endif
    }

    static let key = "sessionOpeningView"

    @MainActor static var preferred: SessionView {
        guard let raw = UserDefaults.standard.string(forKey: key) else { return own }
        let view = SessionView(rawValue: raw)
        return SessionView.knownCases.contains(view) ? view : own
    }

    @MainActor static var prefersTerminal: Bool { preferred == .terminal }
}

extension AppState {
    /// The user made `sessionId` the session on this device's screen: `session.open_view` with the
    /// device's own view (`SessionDefaultView.preferred`), and the engine gives the device the agent's
    /// terminal when the device shows the session in it. Only then: a view of the same session that
    /// comes back, a reconnection or the app starting again ask for nothing. Until the engine answers,
    /// or the connection goes, the session shows neither its chat nor its terminal
    /// (`ObservedSession.isDecidingView`). The one way to ask for it, on the Mac, the iPad and the
    /// iPhone; the caller checks that `client` is connected.
    func openView(of sessionId: UUID, on client: EngineClient) {
        let session = observedSession(for: sessionId)
        session.viewAsked()
        let params = SessionOpenViewParams(sessionID: EngineID.wire(sessionId), view: SessionDefaultView.preferred)
        Task {
            do {
                let result = try await client.call(RPCMethods.SessionOpenView.self, params)
                session.viewAnswered(terminal: result.view == .terminal)
            } catch {
                Logger.engine.info("session.open_view failed: \(String(describing: error), privacy: .public)")
                session.viewAnswered(terminal: false)
            }
        }
    }
}

extension View {
    /// A restored view needs its agent without taking another device's terminal.
    @MainActor func wakeVisibleSession(_ id: UUID?, on host: HostConnection?) -> some View {
        let wire = id.map { EngineID.wire($0) }
        let dormant = wire.flatMap { host?.sessionMirror.sessions[$0]?.dormant } == true
        return wakeVisibleSession(dormant && host?.isConnected == true ? wire : nil, client: host?.client)
    }

    @MainActor func wakeVisibleSession(_ wire: String?, client: EngineClient?) -> some View {
        task(id: wire) {
            guard let wire, let client, !Task.isCancelled else { return }
            do {
                _ = try await client.call(RPCMethods.SessionStart.self, .init(sessionID: wire, ifOpen: true))
            } catch {
                Logger.engine.info("Visible session start failed: \(String(describing: error), privacy: .public)")
            }
        }
    }
}
