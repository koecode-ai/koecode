// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit

/// Puts a layer that others fill (the camera's, the glasses' or the overlay's) in a view, at its size.
struct LayerPreview: UIViewRepresentable {
    let hostedLayer: CALayer

    func makeUIView(context: Context) -> ContainerView {
        let view = ContainerView()
        view.hostedLayer = hostedLayer
        return view
    }

    func updateUIView(_ uiView: ContainerView, context: Context) {
        uiView.hostedLayer = hostedLayer
    }

    final class ContainerView: UIView {
        var hostedLayer: CALayer? {
            didSet {
                guard hostedLayer !== oldValue else { return }
                // Another view may have taken the old one already.
                if oldValue?.superlayer === layer { oldValue?.removeFromSuperlayer() }
                if let hostedLayer {
                    hostedLayer.frame = bounds
                    layer.addSublayer(hostedLayer)
                }
            }
        }

        override func layoutSubviews() {
            super.layoutSubviews()
            hostedLayer?.frame = bounds
        }
    }
}
