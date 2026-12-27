// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// An engine as the connection screen needs it.
struct ConnectingEngine: Equatable {
    let id: UUID
    let name: String
    /// Why it cannot be reached; nil while it may still answer. It stays through the automatic retries.
    var reason: EngineConnectionNotice.Reason?
    /// Its last attempt is over, and failed: false again during each retry.
    var attemptFailed = false
}

/// What the connection screen says. The app calls every engine at once and opens with the first
/// that answers, so it has failed only when all of them have, and an engine is named only when
/// there is no other.
enum ConnectingState: Equatable {
    case connecting(engine: String?)
    case noNetwork
    /// `reason` is nil when several engines need different things.
    case failed(engine: String?, reason: EngineConnectionNotice.Reason?)

    init(_ engines: [ConnectingEngine], hasNetwork: Bool) {
        let name = engines.count == 1 ? engines.first?.name : nil
        let reasons = Set(engines.map(\.reason))
        if !hasNetwork {
            self = .noNetwork
        } else if engines.isEmpty || reasons.contains(nil) {
            self = .connecting(engine: name)
        } else if let reason = reasons.first, reasons.count == 1,
                  name != nil || reason == .unreachable || reason == .updateApp {
            self = .failed(engine: name, reason: reason)
        } else {
            // Pairing again or updating an engine is done engine by engine, in Settings.
            self = .failed(engine: nil, reason: nil)
        }
    }

    var title: String {
        switch self {
        case .connecting(let engine): engine ?? L10n.connecting
        case .noNetwork: L10n.connectionNoNetwork
        case .failed(let engine?, _): L10n.connectionFailedEngine(name: engine)
        case .failed(nil, _): L10n.connectionFailedEngines
        }
    }

    var detail: String? {
        switch self {
        case .connecting(let engine): engine == nil ? nil : L10n.connecting
        case .noNetwork: L10n.connectionNoNetworkAdvice
        case .failed(let engine, .unreachable), .failed(let engine, .localStartFailed):
            engine == nil ? L10n.connectionCheckEngines : L10n.connectionCheckEngine
        case .failed(_, .pairAgain): L10n.connectionPairAgain
        case .failed(_, .updateEngine): L10n.engineRemedyUpdateEngine
        case .failed(_, .updateApp): L10n.connectionUpdateApp
        case .failed(_, nil): L10n.connectionSeeSettings
        }
    }

    /// The connection comes back by itself with the network: nothing to press meanwhile.
    var action: EngineConnectionNotice.Action? {
        switch self {
        case .connecting, .noNetwork: nil
        case .failed(_, .pairAgain): .pairAgain
        case .failed(_, .updateApp): .updateApp
        case .failed: .retry
        }
    }
}

/// Launch without a session or project to show yet: connecting, or why it cannot.
struct DisconnectedView: View {
    let engines: [ConnectingEngine]
    let hasNetwork: Bool
    let onSettings: () -> Void
    @Environment(\.workNoticeAction) private var action
    @ScaledMetric private var textWidth: CGFloat = 330
    /// The engines the user asked to retry whose new attempt has not failed yet.
    @State private var retrying: Set<UUID> = []

    private var failed: Set<UUID> { Set(engines.filter(\.attemptFailed).map(\.id)) }

    private var state: ConnectingState {
        let state = ConnectingState(engines, hasNetwork: hasNetwork)
        guard case .failed(let engine, _) = state, !retrying.subtracting(failed).isEmpty else { return state }
        return .connecting(engine: engine)
    }

    var body: some View {
        ViewThatFits(in: .vertical) {
            content
            ScrollView { content }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        // The list's own background: only the content changes when it takes over.
        .appBackground()
        .animation(.easeInOut(duration: 0.25), value: state)
        .onChange(of: failed) { before, now in
            retrying.subtract(now.subtracting(before))
        }
    }

    private var content: some View {
        let state = state
        return VStack(spacing: 0) {
            Image("koecode-icon")
                .resizable()
                .interpolation(.high)
                .frame(width: 48, height: 48)
                .clipShape(RoundedRectangle(cornerRadius: 48 * 0.225, style: .continuous))
                .accessibilityHidden(true)
            VStack(spacing: 6) {
                Text(state.title)
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                if let detail = state.detail {
                    Text(detail)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
            .multilineTextAlignment(.center)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: textWidth)
            .padding(.top, 16)
            if case .connecting = state {
                ProgressView()
                    .padding(.top, 20)
                    .accessibilityHidden(true)
            } else {
                buttons(state.action)
                    .padding(.top, 20)
            }
        }
        .padding(24)
        .frame(maxWidth: .infinity)
    }

    private func buttons(_ primary: EngineConnectionNotice.Action?) -> some View {
        VStack(spacing: 12) {
            if let primary {
                Button(primary.title) { perform(primary) }
                    .buttonStyle(.borderedProminent)
                    .buttonBorderShape(.capsule)
            }
            Button(L10n.settings, action: onSettings)
                .buttonStyle(.borderless)
                .frame(minHeight: 44)
        }
    }

    private func perform(_ primary: EngineConnectionNotice.Action) {
        guard primary == .retry else {
            if let id = engines.first?.id { action.perform(id, primary) }
            return
        }
        retrying = Set(engines.map(\.id))
        for engine in engines { action.perform(engine.id, .retry) }
    }
}
