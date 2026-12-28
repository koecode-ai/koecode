// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

/// «Vincular dispositivo»: the engine's pairing window.
struct PairingSheetView: View {
    var body: some View {
        EnginePairingSheetView()
    }
}

/// All sheets share the engine's one pairing window.
struct EnginePairingSheetView: View {
    @Environment(MacOSServices.self) private var macOSServices
    @Environment(\.dismiss) private var dismiss

    private var model: EnginePairingModel { macOSServices.enginePairing }
    /// The link shown as copied: «Nuevo código» gives another one, which is not.
    @State private var copiedLink: String?
    @State private var contentHeight: CGFloat = 290
    @State private var copyFailed = false
    private var localNetwork: EngineLocalNetworkModel { macOSServices.engineLocalNetwork }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if case .paired(let name) = model.phase {
                VStack(spacing: 14) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 64))
                        .foregroundStyle(.green)
                        .accessibilityHidden(true)
                    Text(L10n.linkDevicePaired(device: name)).font(.title.bold())
                    Text(L10n.linkDevicePairedMessage).foregroundStyle(.secondary)
                    Button(L10n.done) { dismiss() }
                        .buttonStyle(.borderedProminent)
                        .controlSize(.large)
                        .keyboardShortcut(.defaultAction)
                        .padding(.top, 10)
                }
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
            } else {
                VStack(alignment: .leading, spacing: 12) {
                    Text(L10n.engineCardWindowTitle).font(.title2.bold())
                    if model.window != nil {
                        ScrollView {
                            VStack(alignment: .leading, spacing: 12) { content }
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: {
                                    contentHeight = $0
                                }
                        }
                        .scrollBounceBehavior(.basedOnSize)
                        .frame(height: min(contentHeight, availableHeight))
                    } else {
                        content
                    }
                    HStack {
                        Spacer()
                        if model.canRenew && model.window == nil {
                            Button(renewTitle) { model.renew() }
                        }
                        Button(L10n.close) { dismiss() }
                            .keyboardShortcut(.cancelAction)
                    }
                }
            }
        }
        .padding(20)
        .frame(width: 480)
        .fixedSize(horizontal: false, vertical: true)
        .onAppear {
            model.begin()
            localNetwork.begin()
        }
        .onDisappear {
            model.end()
            localNetwork.end()
        }
    }

    // Leave room for the title, close button, sheet insets and window toolbar.
    private var availableHeight: CGFloat {
        let parent = NSApp.mainWindow
        let screen = parent?.screen ?? NSScreen.main
        return max(290, min(parent?.frame.height ?? 800, screen?.visibleFrame.height ?? 800) - 160)
    }

    private var renewTitle: String {
        if case .failed = model.phase { return L10n.retry }
        return L10n.pairingNewCode
    }

    @ViewBuilder
    private var content: some View {
        switch model.phase {
        case .idle, .opening:
            status(L10n.starting, progress: true)
        case .noConnection:
            status(L10n.engineDataOffline, systemImage: "bolt.horizontal.circle")
        case .open(let window):
            let parsed = try? PairingLink(parsing: window.link)
            let direct = window.offersPIN(direct: localNetwork.status)
            if parsed?.tailcat != nil || direct {
                if parsed?.tailcat != nil || parsed?.hosts.isEmpty == false {
                    Text(L10n.engineCardWindowQr).multilineTextAlignment(.center)
                    if window.relayState == .starting {
                        ProgressView(L10n.linkDeviceRelayStarting)
                            .frame(maxWidth: .infinity, minHeight: 250)
                    } else {
                        qrCode.frame(maxWidth: .infinity)
                    }
                    expiry
                    if window.relayState == .failed {
                        Text(L10n.linkDeviceRelayFailed).foregroundStyle(.secondary)
                    } else if window.relayState == .off {
                        notice(L10n.engineCardWindowLocal, L10n.engineCardWindowLocalHelp)
                    }
                    Text(L10n.engineCardWindowAnother).font(.headline)
                } else { expiry }
                GroupBox {
                    VStack(spacing: 10) {
                        if window.relayState != .starting && (parsed?.tailcat != nil || parsed?.hosts.isEmpty == false) {
                            LabeledContent {
                                copyLinkButton
                            } label: {
                                Text(L10n.engineCardWindowCopy)
                                Text(L10n.engineCardWindowCopyHint)
                            }
                            if copyFailed { Text(L10n.engineCardWindowCopyFail).foregroundStyle(.red) }
                            if direct { Divider() }
                        }
                        if direct {
                            HStack {
                                VStack(alignment: .leading, spacing: 3) {
                                    Text(L10n.pairingUsePin)
                                    Text(L10n.engineCardWindowPinHelp)
                                        .font(.callout)
                                        .foregroundStyle(.secondary)
                                }
                                Spacer()
                                Text("\(window.pin.prefix(3)) \(window.pin.dropFirst(3))")
                                    .font(.title.monospacedDigit().bold())
                                    .tracking(2)
                                    .fixedSize()
                            }
                        }
                    }.padding(8)
                }
            } else {
                notice(L10n.engineCardWindowOff, L10n.engineCardWindowOffHelp)
            }
        case .expired:
            status(L10n.pairingCodeExpired, systemImage: "clock.badge.exclamationmark")
        case .failed(let failure):
            VStack(spacing: 6) {
                Label(failure.title, systemImage: "exclamationmark.triangle")
                    .font(.callout)
                    .foregroundColor(.orange)
                if let message = failure.message {
                    Text(message)
                        .font(.caption)
                        .foregroundColor(.secondary)
                        .multilineTextAlignment(.center)
                }
            }
        case .paired:
            EmptyView()
        }
    }

    private func notice(_ title: String, _ detail: String) -> some View {
        GroupBox {
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: "info.circle").font(.title2).foregroundStyle(.tint)
                VStack(alignment: .leading, spacing: 4) {
                    Text(title).font(.headline)
                    Text(detail).font(.callout).foregroundStyle(.secondary)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(8)
        }
    }

    /// How long the window's code lasts, counting down.
    private var expiry: some View {
        HStack {
        TimelineView(.periodic(from: .now, by: 1)) { _ in
            Text(L10n.pairingCodeExpiresIn(time: Self.format(model.remaining() ?? 0)))
                .font(.caption)
                .monospacedDigit()
                .foregroundColor(.secondary)
        }
        .frame(height: 20)
        if model.canRenew {
            Text("·")
            Button(renewTitle) { model.renew() }.buttonStyle(.link)
        }
        }.frame(maxWidth: .infinity)
    }

    /// The QR of `link`; «Nuevo código» replaces it with the new window's.
    @ViewBuilder
    private var qrCode: some View {
        if let image = model.qrCode {
            Image(decorative: image, scale: 1)
                .interpolation(.none)
                .resizable()
                .scaledToFit()
                .frame(width: 250, height: 250)
                .background(Color.white)
        }
    }

    private var copyLinkButton: some View {
        let copied = copiedLink != nil && copiedLink == model.window?.link
        return Button {
            copyFailed = !model.copyLink()
            guard !copyFailed else { return }
            let link = model.window?.link
            copiedLink = link
            Task {
                try? await Task.sleep(for: .seconds(2))
                if copiedLink == link { copiedLink = nil }
            }
        } label: {
            Text(copied ? L10n.debugCopied : L10n.editCopy)
        }
        .buttonStyle(.bordered)
    }

    private func status(_ text: String, systemImage: String? = nil, progress: Bool = false) -> some View {
        HStack(spacing: 6) {
            if progress {
                ProgressView().scaleEffect(0.6)
            } else if let systemImage {
                Image(systemName: systemImage).foregroundColor(.secondary)
            }
            Text(text)
                .font(.callout)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)
        }
        .frame(minHeight: 20)
    }

    /// `m:ss`.
    static func format(_ seconds: TimeInterval) -> String {
        let total = Int(seconds.rounded(.up))
        return String(format: "%d:%02d", total / 60, total % 60)
    }
}

#Preview {
    PairingSheetView()
}
