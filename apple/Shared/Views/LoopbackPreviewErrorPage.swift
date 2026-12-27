// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The error page of a page of the engine's computer that cannot load: the same page and texts
// in the iPhone and iPad preview and in the Mac's Web tab of a remote engine's session.

import SwiftUI

/// Over the whole web view, in place of the page.
struct LoopbackPreviewErrorPage: View {
    let error: LoopbackPreviewError
    var retry: (() -> Void)? = nil

    var body: some View {
        ZStack {
            background
            VStack(spacing: 12) {
                Image(systemName: symbol)
                    .font(.system(size: 44, weight: .light))
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                Text(title)
                    .font(.title3.weight(.semibold))
                    .multilineTextAlignment(.center)
                Text(message)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
                if let retry { Button(L10n.retry, action: retry) }
            }
            .padding(32)
            .frame(maxWidth: 420)
        }
        .accessibilityElement(children: retry == nil ? .combine : .contain)
    }

    private var background: Color {
        #if os(macOS)
        Color(nsColor: .windowBackgroundColor)
        #else
        Color(.systemBackground)
        #endif
    }

    private var symbol: String {
        switch error {
        case .engineNeedsUpdate: "arrow.down.circle"
        case .portBusyOnDevice: "exclamationmark.triangle"
        case .portNotServed: "server.rack"
        case .tooManyConnections: "arrow.left.arrow.right.circle"
        case .engineOffline: "bolt.horizontal.circle"
        case .httpsLoopback: "lock.slash"
        }
    }

    private var title: String {
        switch error {
        case .engineNeedsUpdate: L10n.webPreviewUpdateEngineTitle
        case .portBusyOnDevice: L10n.webPreviewPortBusyTitle
        case .portNotServed: L10n.webPreviewPortNotServedTitle
        case .tooManyConnections: L10n.webPreviewTooManyConnectionsTitle
        case .engineOffline: L10n.webPreviewEngineOfflineTitle
        case .httpsLoopback: L10n.webPreviewHttpsLoopbackTitle
        }
    }

    private var message: String {
        switch error {
        case .engineNeedsUpdate: L10n.webPreviewUpdateEngineMessage
        case .portBusyOnDevice(let port): L10n.webPreviewPortBusyMessage(port: String(port))
        case .portNotServed(let port): L10n.webPreviewPortNotServedMessage(port: String(port))
        case .tooManyConnections: L10n.webPreviewTooManyConnectionsMessage
        case .engineOffline: L10n.webPreviewEngineOfflineMessage
        case .httpsLoopback: L10n.webPreviewHttpsLoopbackMessage
        }
    }
}
