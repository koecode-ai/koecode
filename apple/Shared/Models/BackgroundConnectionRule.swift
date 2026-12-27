// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

/// UIKit grants time to the app as a whole. A reply can share it with a short
/// app switch, but neither a reply nor audio restarts the switch's clock.
struct BackgroundConnectionRule: Equatable {
    enum Action: Equatable {
        case bringUp
        case wakeRetries
        case letGo
    }

    private(set) var inBackground = false
    private(set) var isNeeded = false
    private(set) var replying = false
    private(set) var deadline: ContinuousClock.Instant?
    var keepsPreview: Bool { !inBackground || deadline != nil }
    var holdsConnections: Bool { keepsPreview || isNeeded || replying }
    var needsTask: Bool { deadline != nil || replying }

    /// A nil start means UIKit refused the assertion. Repeated scene reports
    /// must never extend the original window.
    mutating func scene(inBackground: Bool, start: ContinuousClock.Instant? = nil) -> Action? {
        if inBackground {
            guard !self.inBackground else { return nil }
            self.inBackground = true
            deadline = start?.advanced(by: .seconds(30))
            return holdsConnections ? nil : .letGo
        }
        let returning = deadline != nil
        self.inBackground = false
        deadline = nil
        return returning ? .wakeRetries : .bringUp
    }

    mutating func need(_ needed: Bool) -> Action? {
        let held = holdsConnections
        isNeeded = needed
        guard held != holdsConnections else { return nil }
        return holdsConnections ? .bringUp : .letGo
    }

    /// AlertReplyWake brings up just the addressed engine, even on a cold launch.
    mutating func beginReply(backgroundLaunch: Bool) {
        if backgroundLaunch { inBackground = true }
        replying = true
    }

    mutating func endReply() -> Action? {
        guard replying else { return nil }
        replying = false
        return holdsConnections ? nil : .letGo
    }

    mutating func tick(_ now: ContinuousClock.Instant) -> Action? {
        guard let deadline, now >= deadline else { return nil }
        self.deadline = nil
        return holdsConnections ? nil : .letGo
    }

    mutating func expire() -> Action? {
        let held = holdsConnections
        deadline = nil
        replying = false
        return held && !holdsConnections ? .letGo : nil
    }
}
