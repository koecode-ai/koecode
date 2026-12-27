// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Live Activity to show the state of the voice session
// in the Dynamic Island and on the Lock Screen

import ActivityKit
import AppIntents
import WidgetKit
import SwiftUI

// VoiceActivityAttributes is in Shared/Models/VoiceActivityAttributes.swift, which must belong to
// this target too.

// MARK: - Live Activity Widget

struct VoiceActivityWidgetLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: VoiceActivityAttributes.self) { context in
            // Lock Screen / Banner UI
            lockScreenView(context: context)
                // Fixed dark background, so the text must always use dark-mode colours.
                .environment(\.colorScheme, .dark)
                // The background is the container's own: when the activity grows or shrinks the system animates
                // it with its color. A view of ours behind the content would come later, over the container's
                // default black, which would show for a moment at each change of size.
                .activityBackgroundTint(activityBackgroundColor)
                .activitySystemActionForegroundColor(.white)

        } dynamicIsland: { context in
            DynamicIsland {
                // Expanded view (press and hold)
                DynamicIslandExpandedRegion(.leading) {
                    sessionIcon(context.attributes, size: 30)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    expandedTrailingButton(context: context)
                }
                DynamicIslandExpandedRegion(.center) {
                    if let projectName = context.attributes.projectName, !projectName.isEmpty {
                        HStack(spacing: 4) {
                            Text(projectName)
                                .font(.subheadline)
                                .foregroundColor(.white.opacity(0.7))
                            Image(systemName: "chevron.right")
                                .font(.caption2)
                                .foregroundColor(.white.opacity(0.5))
                            Text(context.attributes.sessionName)
                                .font(.headline)
                                .foregroundColor(.white)
                        }
                        .lineLimit(1)
                    } else {
                        Text(context.attributes.sessionName)
                            .font(.headline)
                            .foregroundColor(.white)
                    }
                }
                DynamicIslandExpandedRegion(.bottom) {
                    if context.state.state == .permission {
                        // Permission: the text and two round buttons
                        VStack(spacing: 8) {
                            Text(stateText(for: context.state))
                                .font(.subheadline)
                                .foregroundColor(.white.opacity(0.8))
                            HStack(spacing: 16) {
                                Button(intent: DenyPermissionIntent(sessionId: context.attributes.sessionId, requestId: context.state.permissionRequestId ?? "")) {
                                    Image(systemName: "xmark")
                                        .font(.system(size: 14, weight: .bold))
                                        .foregroundColor(.white)
                                        .frame(width: 36, height: 36)
                                        .background(Color.red.opacity(0.6))
                                        .clipShape(Circle())
                                }
                                .buttonStyle(.plain)
                                Button(intent: AllowPermissionIntent(sessionId: context.attributes.sessionId, requestId: context.state.permissionRequestId ?? "")) {
                                    Image(systemName: "checkmark")
                                        .font(.system(size: 14, weight: .bold))
                                        .foregroundColor(.white)
                                        .frame(width: 36, height: 36)
                                        .background(Color.green.opacity(0.6))
                                        .clipShape(Circle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    } else {
                        Text(stateText(for: context.state))
                            .font(.subheadline)
                            .foregroundColor(.white.opacity(0.8))
                    }
                }
            } compactLeading: {
                sessionIcon(context.attributes, size: 22.5)
                    .padding(.leading, CompactLeading.inset(forHeight: 22.5))
            } compactTrailing: {
                stateIcon(for: context.state)
                    .font(.caption)
                    .foregroundColor(iconColor(for: context.state))
            } minimal: {
                sessionIcon(context.attributes, size: 15)
            }
            .widgetURL(URL(string: "koecode://voice"))
            .keylineTint(context.state.status.color)
        }
    }

    // MARK: - Lock Screen View

    @ViewBuilder
    private func lockScreenView(context: ActivityViewContext<VoiceActivityAttributes>) -> some View {
        HStack(spacing: 12) {
            sessionIcon(context.attributes, size: 45)

            VStack(alignment: .leading, spacing: 4) {
                // [Project] > Session, or the session alone
                if let projectName = context.attributes.projectName, !projectName.isEmpty {
                    HStack(spacing: 6) {
                        Text(projectName)
                            .font(.subheadline)
                            .foregroundColor(.white.opacity(0.7))
                        Image(systemName: "chevron.right")
                            .font(.caption2)
                            .foregroundColor(.white.opacity(0.5))
                        Text(context.attributes.sessionName)
                            .font(.headline)
                            .foregroundColor(.white)
                    }
                    .lineLimit(1)
                } else {
                    Text(context.attributes.sessionName)
                        .font(.headline)
                        .foregroundColor(.white)
                        .lineLimit(1)
                }

                HStack(spacing: 4) {
                    stateIcon(for: context.state)
                        .font(.caption)
                    // One line, cut short: the agent's message would otherwise take two now and then, and the
                    // activity would change height with it.
                    Text(stateText(for: context.state))
                        .lineLimit(1)
                }
                .font(.subheadline)
                .foregroundColor(.white.opacity(0.8))
            }

            Spacer()

            lockScreenActionButtons(sessionId: context.attributes.sessionId, state: context.state.state, micMuted: context.state.micMuted,
                                    permissionRequestId: context.state.permissionRequestId)
        }
        .padding()
    }

    // MARK: - Action Buttons

    /// The round button of the expanded island's trailing region.
    @ViewBuilder
    private func expandedTrailingButton(context: ActivityViewContext<VoiceActivityAttributes>) -> some View {
        switch Self.buttonState(context.state.state, micMuted: context.state.micMuted) {
        case .listening:
            Button(intent: ToggleMicrophoneIntent(sessionId: context.attributes.sessionId)) {
                Image(systemName: "mic.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 32, height: 32)
                    .background(Color.white.opacity(0.2))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        case .speaking:
            Button(intent: SkipTTSIntent(sessionId: context.attributes.sessionId)) {
                Image(systemName: "forward.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 32, height: 32)
                    .background(Color.white.opacity(0.2))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        case .waitingForAgent:
            Button(intent: CancelExecutionIntent(sessionId: context.attributes.sessionId)) {
                Image(systemName: "stop.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 32, height: 32)
                    .background(Color.red.opacity(0.5))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        case .paused:
            Button(intent: ToggleMicrophoneIntent(sessionId: context.attributes.sessionId)) {
                Image(systemName: "mic.slash.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 32, height: 32)
                    .background(Color.red.opacity(0.5))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        default:
            // No action: the state's icon.
            stateIcon(for: context.state)
                .font(.title3)
                .foregroundColor(iconColor(for: context.state))
        }
    }

    /// The state whose button shows: listening with the mic muted offers to unmute it, as `.paused` does; the
    /// other states keep their own button (skip, cancel, answer) whatever the mute.
    static func buttonState(_ state: VoiceActivityAttributes.VoiceState, micMuted: Bool) -> VoiceActivityAttributes.VoiceState {
        micMuted && state == .listening ? .paused : state
    }

    /// The round buttons of the Lock Screen view.
    @ViewBuilder
    private func lockScreenActionButtons(sessionId: String, state: VoiceActivityAttributes.VoiceState, micMuted: Bool,
                                         permissionRequestId: String?) -> some View {
        switch Self.buttonState(state, micMuted: micMuted) {
        case .listening:
            Button(intent: ToggleMicrophoneIntent(sessionId: sessionId)) {
                Image(systemName: "mic.fill")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 40, height: 40)
                    .background(Color.white.opacity(0.2))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        case .speaking:
            Button(intent: SkipTTSIntent(sessionId: sessionId)) {
                Image(systemName: "forward.fill")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 40, height: 40)
                    .background(Color.white.opacity(0.2))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        case .waitingForAgent:
            Button(intent: CancelExecutionIntent(sessionId: sessionId)) {
                Image(systemName: "stop.fill")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 40, height: 40)
                    .background(Color.red.opacity(0.5))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        case .paused:
            Button(intent: ToggleMicrophoneIntent(sessionId: sessionId)) {
                Image(systemName: "mic.slash.fill")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundColor(.white)
                    .frame(width: 40, height: 40)
                    .background(Color.red.opacity(0.5))
                    .clipShape(Circle())
            }
            .buttonStyle(.plain)
        case .permission:
            HStack(spacing: 10) {
                Button(intent: DenyPermissionIntent(sessionId: sessionId, requestId: permissionRequestId ?? "")) {
                    Image(systemName: "xmark")
                        .font(.system(size: 16, weight: .bold))
                        .foregroundColor(.white)
                        .frame(width: 40, height: 40)
                        .background(Color.red.opacity(0.6))
                        .clipShape(Circle())
                }
                .buttonStyle(.plain)
                Button(intent: AllowPermissionIntent(sessionId: sessionId, requestId: permissionRequestId ?? "")) {
                    Image(systemName: "checkmark")
                        .font(.system(size: 16, weight: .bold))
                        .foregroundColor(.white)
                        .frame(width: 40, height: 40)
                        .background(Color.green.opacity(0.6))
                        .clipShape(Circle())
                }
                .buttonStyle(.plain)
            }
        default:
            EmptyView()
        }
    }

    // MARK: - Helper Views

    /// The state's icon; the mic struck through while it is muted, as the text starts with the mute.
    @ViewBuilder
    private func stateIcon(for content: VoiceActivityAttributes.ContentState) -> some View {
        if content.micMuted {
            Image(systemName: "mic.slash.fill")
        } else {
            stateIcon(for: content.state, toolName: content.statusMessage)
        }
    }

    @ViewBuilder
    private func stateIcon(for state: VoiceActivityAttributes.VoiceState, toolName: String? = nil) -> some View {
        switch state {
        case .listening:
            Image(systemName: "waveform")
        case .processing:
            Image(systemName: "text.bubble")
        case .waitingForAgent:
            Image(systemName: toolIcon(for: toolName))
        case .speaking:
            Image(systemName: "speaker.wave.2.fill")
        case .question:
            Image(systemName: "questionmark.circle")
        case .permission:
            Image(systemName: "exclamationmark.shield")
        case .paused:
            Image(systemName: "pause.circle")
        }
    }

    /// A tool's icon by its name, as in SharedStatusBarView.
    private func toolIcon(for toolName: String?) -> String {
        guard let name = toolName?.lowercased() else { return "sparkles" }
        if name.contains("bash") { return "terminal" }
        if name.contains("web") || name.contains("fetch") { return "globe" }
        if name.contains("read") { return "doc.text" }
        if name.contains("write") { return "doc.badge.plus" }
        if name.contains("edit") { return "pencil" }
        if name.contains("glob") || name.contains("grep") { return "magnifyingglass" }
        return "sparkles"
    }

    private func durationText(_ duration: TimeInterval) -> Text {
        let minutes = Int(duration) / 60
        let seconds = Int(duration) % 60
        return Text(String(format: "%d:%02d", minutes, seconds))
    }

    private func stateText(for state: VoiceActivityAttributes.ContentState) -> String {
        state.text { key in
            switch key {
            case .state(let voiceState): defaultStateText(for: voiceState)
            case .ready: L10n.ready
            case .micMutedState(let base): L10n.voiceMicMutedState(state: base)
            }
        }
    }

    private func defaultStateText(for state: VoiceActivityAttributes.VoiceState) -> String {
        switch state {
        case .listening: return L10n.listening
        case .processing: return L10n.transcribing
        case .waitingForAgent: return L10n.processing
        case .speaking: return L10n.reading
        case .question: return L10n.waitingAnswer
        case .permission: return L10n.permissionRequired
        case .paused: return L10n.paused
        }
    }

    private func shortStateText(for state: VoiceActivityAttributes.VoiceState) -> String {
        switch state {
        case .listening: return "🎙"
        case .processing: return "..."
        case .waitingForAgent: return "✨"
        case .speaking: return "🔊"
        case .question: return "?"
        case .permission: return "⚠️"
        case .paused: return "⏸"
        }
    }

    // MARK: - Colors

    /// The card's background on the lock screen and in Notification Centre: the onboarding's dark night blue, one
    /// colour so the system draws and animates it with the container.
    private var activityBackgroundColor: Color {
        Color(red: 0.04, green: 0.05, blue: 0.12)
    }

    private func iconColor(for content: VoiceActivityAttributes.ContentState) -> Color {
        content.micMuted ? .gray : iconColor(for: content.state)
    }

    private func iconColor(for state: VoiceActivityAttributes.VoiceState) -> Color {
        switch state {
        case .listening: return .blue
        case .processing: return .orange
        case .waitingForAgent: return .purple
        case .speaking: return .green
        case .permission, .question: return .yellow
        case .paused: return .gray
        }
    }
}

// MARK: - Previews

extension VoiceActivityAttributes {
    fileprivate static var preview: VoiceActivityAttributes {
        VoiceActivityAttributes(sessionId: "preview", sessionName: "Mi Proyecto", startTime: Date())
    }
}

extension VoiceActivityAttributes.ContentState {
    fileprivate static var listening: VoiceActivityAttributes.ContentState {
        VoiceActivityAttributes.ContentState(state: .listening, statusMessage: nil, duration: 45)
    }

    fileprivate static var processing: VoiceActivityAttributes.ContentState {
        VoiceActivityAttributes.ContentState(state: .waitingForAgent, statusMessage: "Bash: npm install", duration: 120)
    }
}

#Preview("Notification", as: .content, using: VoiceActivityAttributes.preview) {
    VoiceActivityWidgetLiveActivity()
} contentStates: {
    VoiceActivityAttributes.ContentState.listening
    VoiceActivityAttributes.ContentState.processing
}

// MARK: - Compact region

/// The compact presentation's leading region, as the island clips it (measured on iOS 26; the island is the same on
/// every iPhone that has one): 26⅓ high, centred in the island's 36⅔, its outer corners rounded at 10. Whatever
/// reaches those corners is cut, as the fox's left ear was. The minimal presentation is a capsule 26⅓ high, which
/// the 15 drawn there fits whole.
private enum CompactLeading {
    static let height: CGFloat = 26.33
    static let cornerRadius: CGFloat = 10

    /// How far from the region's leading edge a square `height` high, centred in it, has to start for its top and
    /// bottom leading corners to stay inside the rounding, to the half point.
    static func inset(forHeight drawn: CGFloat) -> CGFloat {
        let fromCorner = max(0, cornerRadius - (height - drawn) / 2)
        let inset = cornerRadius - (cornerRadius * cornerRadius - fromCorner * fromCorner).squareRoot()
        return (inset * 2).rounded(.up) / 2
    }
}

// MARK: - Session

/// Who the person is talking to: the session's icon as the app's title draws it, or Koe's fox when
/// talking with Koe (no icon in the attributes).
@ViewBuilder
private func sessionIcon(_ attributes: VoiceActivityAttributes, size: CGFloat) -> some View {
    if let icon = attributes.sessionIcon, let image = UIImage(data: icon.image) {
        Image(uiImage: image)
            .resizable()
            .interpolation(.high)
            .scaledToFit()
            .mask { sessionIconMask(icon) }
            .frame(width: size, height: size)
    } else {
        koeFox(height: size)
    }
}

/// The transparency a JPEG icon carries apart; the whole square for a PNG, which keeps its own.
@ViewBuilder
private func sessionIconMask(_ icon: VoiceActivityAttributes.SessionIcon) -> some View {
    if let data = icon.mask, let mask = UIImage(data: data) {
        Image(uiImage: mask)
            .resizable()
            .interpolation(.high)
            .scaledToFit()
    } else {
        Rectangle()
    }
}

// MARK: - Koe

/// Koe's face without the icon tile: on the island's black the night tile just
/// read as a dark blob, so the fox shows on its own and bigger. Nearest-neighbour
/// scaling keeps the pixel edges sharp; heights are whole or half points per
/// art pixel (the art is 15 rows tall).
@ViewBuilder
private func koeFox(height: CGFloat) -> some View {
    Image("KoeFox")
        .resizable()
        .interpolation(.none)
        .aspectRatio(contentMode: .fit)
        .frame(height: height)
}

