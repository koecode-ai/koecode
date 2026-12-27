// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit

extension EnvironmentValues {
    @Entry var panelKeyboardRequest: PanelKeyboardRequest?
}

extension SessionTab {
    var hasPanelKeyboardTarget: Bool {
        switch self {
        case .agent, .shell, .files, .git, .web: true
        default: false
        }
    }
}

/// A loading overlay can cover a terminal and a file tree can occupy the middle of
/// a panel. Deliver directly to the active content, before or after it joins a window.
@MainActor
protocol PanelKeyboardTarget: UIView {
    var panelRequest: PanelKeyboardRequest? { get set }
    func takePanelKeyboard()
}

extension PanelKeyboardTarget {
    func receive(_ request: PanelKeyboardRequest?) {
        panelRequest = request
        deliverPanelKeyboard()
    }

    func deliverPanelKeyboard() {
        guard window != nil, let request = panelRequest, request.consume(),
              HardwareKeyboard.shared.isConnected else { return }
        takePanelKeyboard()
    }

    func takePanelKeyboard() { becomeFirstResponder() }
}

extension RendererAwareTerminalView: PanelKeyboardTarget {}
extension PreviewWebView: PanelKeyboardTarget {}
extension MonacoWebView: PanelKeyboardTarget {}
