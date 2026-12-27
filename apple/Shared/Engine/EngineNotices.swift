// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

// What an engine tells the user outside a chat (`engine.notice`): an update of the engine, an
// action that failed on its own, a terminal that takes no more input. Every engine's notices show
// over the window for a while and then go; nothing keeps them.

/// The notices on screen, newest last.
@MainActor @Observable
final class EngineNotices {
    static let shared = EngineNotices()

    enum Level: Equatable, Sendable {
        case info, warning, error

        /// One the app does not know shows as information.
        init(_ wire: EngineNoticeLevel) {
            switch wire {
            case .warning: self = .warning
            case .error: self = .error
            default: self = .info
            }
        }
    }

    struct Notice: Identifiable, Equatable, Sendable {
        let id: UUID
        let engineID: String
        let engineName: String
        let level: Level
        let text: String
        /// The session it concerns: the notice takes there.
        let sessionID: String?
    }

    private(set) var notices: [Notice] = []

    /// How long a notice stays unless the user closes it.
    @ObservationIgnored private let duration: Duration
    @ObservationIgnored private let render: (TextType) -> String

    init(duration: Duration = .seconds(8), render: @escaping (TextType) -> String = EngineText.display) {
        self.duration = duration
        self.render = render
    }

    /// Shows the notices of `client`'s engine until the task that runs it is cancelled.
    func follow(_ client: EngineClient) async {
        for await event in await client.events([.engineNotice]) {
            guard case .engineNotice(let notice) = event.message, let info = await client.state.info else { continue }
            show(notice, engineID: info.engineID, engineName: info.engine.engineName)
        }
    }

    func show(_ notice: EngineNotice, engineID: String, engineName: String) {
        show(Notice(id: UUID(), engineID: engineID, engineName: engineName, level: Level(notice.level),
                    text: render(notice.message), sessionID: notice.sessionID))
    }

    /// An action of the user's on an engine that this app could not do.
    func showFailure(_ text: String, engineID: String, engineName: String) {
        show(Notice(id: UUID(), engineID: engineID, engineName: engineName, level: .error, text: text, sessionID: nil))
    }

    private func show(_ shown: Notice) {
        notices.append(shown)
        Task { [weak self, duration] in
            try? await Task.sleep(for: duration)
            self?.dismiss(shown.id)
        }
    }

    func dismiss(_ id: UUID) {
        notices.removeAll { $0.id == id }
    }
}
