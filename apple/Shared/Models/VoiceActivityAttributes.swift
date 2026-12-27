// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared definition of the attributes of the voice session's Live Activity.
// This file must be included in the targets: iOS and VoiceActivityWidget

import SwiftUI

/// A session's state as a colour: the dot or ring of its title and of the session lists, and the Dynamic Island's
/// keyline. `SessionStatusFields.sessionStatusColor` decides which; this is the one table of the colours, here
/// because the widget compiles this file too.
nonisolated public enum SessionStatusColor: String, Codable, Hashable, Sendable {
    case green, blue, orange, purple, red, gray

    public var color: Color {
        switch self {
        case .green: return .green
        case .blue: return .blue
        case .orange: return .orange
        case .purple: return .purple
        case .red: return .red
        case .gray: return .gray
        }
    }
}

#if os(iOS)
import ActivityKit

/// The attributes of the voice session's Live Activity.
nonisolated public struct VoiceActivityAttributes: ActivityAttributes {

    /// What changes while the activity lasts.
    public struct ContentState: Codable, Hashable, Sendable {
        public var state: VoiceState
        /// What the agent is doing, such as a tool's name.
        public var statusMessage: String?
        /// How long the session has lasted, in seconds.
        public var duration: TimeInterval
        /// The session's state, for the island's keyline: the colour of its title's ring.
        public var status: SessionStatusColor
        /// The user muted the mic. Not a state: `state` keeps saying what the voice and the session do, and the
        /// activity says the mute beside it (`text`).
        public var micMuted: Bool
        /// The permission request shown, in `permission`: what the buttons answer.
        public var permissionRequestId: String?

        public init(
            state: VoiceState,
            statusMessage: String? = nil,
            duration: TimeInterval = 0,
            status: SessionStatusColor = .green,
            micMuted: Bool = false,
            permissionRequestId: String? = nil
        ) {
            self.state = state
            self.statusMessage = statusMessage
            self.duration = duration
            self.status = status
            self.micMuted = micMuted
            self.permissionRequestId = permissionRequestId
        }

        private enum CodingKeys: String, CodingKey {
            case state, statusMessage, duration, status, micMuted, permissionRequestId
        }

        /// An activity an earlier build started has no `micMuted`, which reads as not muted, and no
        /// `permissionRequestId`: its buttons answer nothing.
        public init(from decoder: Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            state = try values.decode(VoiceState.self, forKey: .state)
            statusMessage = try values.decodeIfPresent(String.self, forKey: .statusMessage)
            duration = try values.decode(TimeInterval.self, forKey: .duration)
            status = try values.decode(SessionStatusColor.self, forKey: .status)
            micMuted = try values.decodeIfPresent(Bool.self, forKey: .micMuted) ?? false
            permissionRequestId = try values.decodeIfPresent(String.self, forKey: .permissionRequestId)
        }

        /// What the activity says, from the words of each state (`words`, the widget's own strings): the agent's
        /// message or the state's word, and with the mic muted «Micrófono silenciado · » before it, where listening
        /// is the session ready, since a muted mic listens to no one.
        public func text(_ words: (TextKey) -> String) -> String {
            let base: String
            if let message = statusMessage, !message.isEmpty {
                base = message
            } else if micMuted, state == .listening {
                base = words(.ready)
            } else {
                base = words(.state(state))
            }
            guard micMuted else { return base }
            return words(.micMutedState(base))
        }

        /// The widget's strings `text` reads.
        public enum TextKey: Hashable {
            case state(VoiceState)
            case ready
            /// «Micrófono silenciado · ‹state›»: the mute before what the session does.
            case micMutedState(String)
        }
    }

    public enum VoiceState: String, Codable, Hashable, Sendable {
        case listening       // Listening to the user
        case processing      // Transcribing the audio
        case waitingForAgent
        case speaking        // Reading aloud
        case question
        case permission      // Waiting for a permission
        case paused          // The activity of a voice that ended (`LiveActivityManager.endActivity`)
    }

    // Fixed while the activity lasts.
    public var sessionId: String
    public var sessionName: String
    public var projectName: String?
    public var startTime: Date
    /// The session's icon as its title in the app draws it (its project's), a small image for the
    /// Dynamic Island and the lock screen. Nil for Koe (a session without a project), whose fox the
    /// widget draws itself.
    public var sessionIcon: SessionIcon?

    /// An icon the system draws: a PNG, or a JPEG with its transparency apart in `mask`. The island and the lock
    /// screen are drawn outside the widget, by the system, which leaves a HEIC empty (a grey square, and the lock
    /// screen's whole view as a placeholder) though the widget decodes it.
    public struct SessionIcon: Codable, Hashable, Sendable {
        /// A PNG or a JPEG.
        public var image: Data
        /// A PNG whose alpha is the icon's, when `image` is a JPEG and the icon is not opaque.
        public var mask: Data?

        public init(image: Data, mask: Data? = nil) {
            self.image = image
            self.mask = mask
        }
    }

    /// The side of the square `sessionIcon` is drawn at, in points: the largest the widget shows it (the lock
    /// screen's), scaled down for the island.
    public static let sessionIconSize: CGFloat = 45

    public init(sessionId: String, sessionName: String, projectName: String? = nil, startTime: Date,
                sessionIcon: SessionIcon? = nil) {
        self.sessionId = sessionId
        self.sessionName = sessionName
        self.projectName = projectName
        self.startTime = startTime
        self.sessionIcon = sessionIcon
    }
}
#endif
