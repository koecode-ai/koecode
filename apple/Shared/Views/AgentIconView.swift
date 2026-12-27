// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// How an agent's icon is drawn: the image set `AgentIcons/<catalogue id>` of the asset
// catalogue, generated from the common source in `../assets/agents` (its README and
// TRADEMARKS.md), else `AgentIcons/generic`. Every icon already has its tile, corner radius,
// margin and dark variant, so it is drawn as it is, never clipped or rounded here. Every place
// that names an agent (the pickers, Settings › Agents, session rows, onboarding) draws it
// through here.

import SwiftUI
#if os(macOS)
import AppKit
#else
import UIKit
#endif

extension AgentIcon {
    /// The asset catalogue's folder of the agents' icons (a namespace).
    nonisolated static let assetFolder = "AgentIcons"

    /// The name of the asset that draws the icon: its own when the asset catalogue has one,
    /// else the generic icon's.
    @MainActor
    var assetName: String { AgentIconAssets.name(for: self) }

    /// The icon for a menu's item (a menu picker's line), which ignores frames: the same asset
    /// as `AgentIconView`, drawn at `size` points.
    @MainActor
    func menuImage(size: CGFloat = 16) -> Image {
        AgentIconAssets.menuImage(assetName, size: size)
    }
}

/// An agent's icon in a view, `size` points square. Decorative: the agent's name is always
/// next to it.
struct AgentIconView: View {
    let icon: AgentIcon
    var size: CGFloat = 16

    var body: some View {
        Image(icon.assetName)
            .resizable()
            .interpolation(.high)
            .scaledToFit()
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }
}

/// Which ids have an asset of their own, and the menus' images, kept once looked up.
@MainActor
private enum AgentIconAssets {
    private static var names: [String: String] = [:]
    private static var menuImages: [String: Image] = [:]

    static func name(for icon: AgentIcon) -> String {
        if let known = names[icon.id] { return known }
        let own = "\(AgentIcon.assetFolder)/\(icon.id)"
        let name = exists(own) ? own : "\(AgentIcon.assetFolder)/\(AgentIcon.genericID)"
        names[icon.id] = name
        return name
    }

    private static func exists(_ asset: String) -> Bool {
        #if os(macOS)
        NSImage(named: asset) != nil
        #else
        UIImage(named: asset) != nil
        #endif
    }

    static func menuImage(_ asset: String, size: CGFloat) -> Image {
        let key = "\(asset)@\(size)"
        if let cached = menuImages[key] { return cached }
        let side = CGSize(width: size, height: size)
        #if os(macOS)
        // Drawn when the menu draws it, so it takes the menu's appearance, light or dark.
        let source = NSImage(named: asset)
        let drawn = NSImage(size: side, flipped: false) { rect in
            source?.draw(in: rect)
            return true
        }
        let image = Image(nsImage: drawn)
        #else
        // Both variants drawn at the size and registered by appearance, so the menu picks the
        // one of its own.
        let variants = UIImageAsset()
        for style in [UIUserInterfaceStyle.light, .dark] {
            let traits = UITraitCollection(userInterfaceStyle: style)
            guard let source = UIImage(named: asset, in: nil, compatibleWith: traits) else { continue }
            let drawn = UIGraphicsImageRenderer(size: side, format: UIGraphicsImageRendererFormat(for: traits))
                .image { _ in source.draw(in: CGRect(origin: .zero, size: side)) }
            variants.register(drawn.withRenderingMode(.alwaysOriginal), with: traits)
        }
        let image = Image(uiImage: variants.image(with: UITraitCollection.current))
        #endif
        menuImages[key] = image
        return image
    }
}
