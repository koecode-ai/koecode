// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Shared session views follow their own engine even when another has focus.
/// Only the Mac's local sessions use a service instead of a host connection.
@MainActor
struct SessionViewEngine: DynamicProperty {
    @Environment(HostConnection.self) private var host: HostConnection?
    #if os(macOS)
    @Environment(EngineService.self) private var local: EngineService?
    #endif

    var presentation: EnginePresentation? {
        #if os(macOS)
        host?.presentation ?? local?.presentation
        #else
        host?.presentation
        #endif
    }

    var isConnected: Bool {
        host?.isConnected ?? presentation?.liveState.isConnected ?? true
    }
}

extension EnginePresentation {
    /// Use for both the title and stationary list dots. The session can
    /// change colour during an interruption, so never cache its old colour.
    func sessionStatusColor(_ session: SessionStatusColor) -> SessionStatusColor {
        switch notice {
        case .attempting: .gray
        case .failed: .red
        case nil: status == .connected ? session : .gray
        }
    }
}

enum SessionAvatarSize {
    case phone, pad, mac

    var diameter: CGFloat {
        switch self {
        case .phone: 38
        case .pad: 34
        case .mac: 26
        }
    }

    var target: CGFloat { self == .mac ? 28 : 44 }

    var gap: CGFloat { diameter * 1.5 / 38 }
    var stroke: CGFloat { diameter * 2 / 38 }
    var face: CGFloat { diameter * 31 / 38 }
}

struct SessionRing {
    let color: SessionStatusColor
    let fraction: CGFloat
    let rotates: Bool

    init(engine: EnginePresentation, session: SessionStatusColor, reduceMotion: Bool) {
        color = engine.sessionStatusColor(session)
        let attempting = engine.liveState.isAttempting
        fraction = attempting ? 0.38 : 1
        rotates = attempting && !reduceMotion
    }
}

/// The animated view lives only as long as a moving arc. Removing it also
/// cancels the loop when Reduce Motion changes with the popover open.
private struct RotatingArc<Arc: View>: View {
    let arc: Arc
    @State private var spinning = false

    var body: some View {
        arc.rotationEffect(.degrees(spinning ? 360 : 0))
            .onAppear {
                withAnimation(.linear(duration: 1.1).repeatForever(autoreverses: false)) { spinning = true }
            }
    }
}

struct SessionAvatarImage: View {
    let size: SessionAvatarSize
    let project: ProjectSummary?
    let isKoe: Bool
    let sessionColor: SessionStatusColor
    let engine: EnginePresentation
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        image(reduceMotion: reduceMotion)
    }

    func image(reduceMotion: Bool) -> some View {
        let ring = SessionRing(engine: engine, session: sessionColor, reduceMotion: reduceMotion)
        return ZStack {
            Group {
                if isKoe {
                    Circle().inset(by: (size.diameter - size.face) / 2)
                        .fill(Color(red: 0x31 / 255, green: 0x24 / 255, blue: 0x98 / 255))
                        .overlay { KoePixelView(exactWidth: size.face * 24 / 31) }
                } else if let project {
                    ProjectIconView(project: project, size: size.face).avatar(in: size.diameter)
                } else {
                    Image(systemName: ProjectIconView.defaultSymbol).resizable().scaledToFit().padding(4)
                        .frame(width: size.face, height: size.face)
                }
            }
            .frame(width: size.diameter, height: size.diameter)

            if ring.fraction < 1 {
                Circle().strokeBorder(.secondary.opacity(0.18), lineWidth: size.stroke)
                let arc = Circle().inset(by: size.stroke / 2)
                    .trim(from: 0, to: ring.fraction)
                    .stroke(.secondary, style: StrokeStyle(lineWidth: size.stroke, lineCap: .round))
                if ring.rotates { RotatingArc(arc: arc) } else { arc }
            } else {
                Circle().strokeBorder(ring.color.color, lineWidth: size.stroke)
            }
        }
        .frame(width: size.diameter, height: size.diameter)
        .accessibilityHidden(true)
    }
}

/// Place beside the title menu so the two controls never share a hit area.
struct SessionAvatar: View {
    let size: SessionAvatarSize
    let project: ProjectSummary?
    let isKoe: Bool
    let sessionColor: SessionStatusColor
    let engine: EnginePresentation
    let actions: EngineNoticeActions

    var body: some View {
        let avatar = SessionAvatarImage(size: size, project: project, isKoe: isKoe,
                                        sessionColor: sessionColor, engine: engine)
            .frame(width: size.target, height: size.target)
            .contentShape(Rectangle())
        if let notice = engine.notice {
            EngineNoticeButton(notice: notice, actions: actions) { avatar }
                .id(actions.id)
        } else {
            avatar
        }
    }
}
