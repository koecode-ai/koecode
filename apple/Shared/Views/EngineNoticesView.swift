// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

extension View {
    /// The engines' notices (`EngineNotices`) over the bottom of the window.
    func engineNotices(_ notices: EngineNotices? = nil) -> some View {
        let notices = notices ?? .shared
        return overlay(alignment: .bottom) {
            EngineNoticesView(notices: notices)
        }
        .animation(.easeInOut(duration: 0.25), value: notices.notices)
    }
}

struct EngineNoticesView: View {
    let notices: EngineNotices
    var namesEngines = EngineWaitingBoard.shared.namesEngines
    var open: (AlertTarget) -> Void = { WaitingNavigation.shared.open($0) }

    var body: some View {
        VStack(spacing: 8) {
            ForEach(notices.notices) { notice in
                row(notice)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .frame(maxWidth: 480)
        .padding(.horizontal, 16)
        .padding(.bottom, 12)
    }

    private func row(_ notice: EngineNotices.Notice) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(systemName: notice.level.systemImage)
                .foregroundStyle(notice.level.color)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 4) {
                if namesEngines {
                    Text(notice.engineName)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Text(notice.text)
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                if let session = notice.sessionID {
                    Button(L10n.waitingEscalationGoToSession) {
                        notices.dismiss(notice.id)
                        open(.session(engineID: notice.engineID, sessionID: session))
                    }
                    .buttonStyle(.borderless)
                    .font(.callout)
                }
            }
            Spacer(minLength: 0)
            Button {
                notices.dismiss(notice.id)
            } label: {
                Image(systemName: "xmark")
            }
            .buttonStyle(.borderless)
            .foregroundStyle(.secondary)
            .accessibilityLabel(L10n.close)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .modifier(GlassEffectRectModifier(tint: nil, cornerRadius: 14))
        .accessibilityElement(children: .contain)
    }
}

private extension EngineNotices.Level {
    var systemImage: String {
        switch self {
        case .info: return "info.circle"
        case .warning: return "exclamationmark.triangle"
        case .error: return "exclamationmark.octagon"
        }
    }

    var color: Color {
        switch self {
        case .info: return .secondary
        case .warning: return .orange
        case .error: return .red
        }
    }
}
