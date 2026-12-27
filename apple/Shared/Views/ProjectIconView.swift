// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Reusable view to show a project's icon.
// Handles SF Symbols with color and custom images.

import SwiftUI

#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// A project's icon: a colored SF Symbol or a custom image. A project that kept
/// the default symbol and has no image (`hasOwnIcon` false) shows a monogram
/// of its initials on its color instead, when its name is known.
public struct ProjectIconView: View {
    /// The symbol every project gets at creation (`ProjectIcon.default` on the
    /// Mac, the wire fallback on iOS): a project still on it has no icon of its own.
    public static let defaultSymbol = "folder.fill"

    let iconName: String
    let iconColor: Color
    let customIconPath: String?
    let customIconData: Data?
    let size: CGFloat
    let name: String?
    let monogramUsesDarkText: Bool

    public init(
        iconName: String,
        colorHex: String,
        customIconPath: String? = nil,
        customIconData: Data? = nil,
        size: CGFloat = 24,
        name: String? = nil
    ) {
        self.iconName = iconName
        self.iconColor = Color(hex: colorHex) ?? .blue
        self.customIconPath = customIconPath
        self.customIconData = customIconData
        self.size = size
        self.name = name
        self.monogramUsesDarkText = Self.isLight(hex: colorHex)
    }

    public init(project: ProjectSummary, size: CGFloat = 24) {
        #if os(macOS)
        // The Mac draws its palette's own colours (`ProjectColor.hexValue`); iOS the system ones.
        self.init(
            iconName: project.projectIcon.rawValue,
            colorHex: project.projectColor.hexValue,
            customIconData: project.customIconData,
            size: size,
            name: project.name
        )
        #else
        self.iconName = project.icon
        self.iconColor = Self.color(fromName: project.color)
        self.customIconPath = nil
        self.customIconData = project.customIconData
        self.size = size
        self.name = project.name
        self.monogramUsesDarkText = ["yellow", "teal"].contains(project.color)
        #endif
    }

    /// Whether the project shows a picture or symbol the user chose rather
    /// than the default folder. Only a symbol can be compared here: a custom
    /// image always counts as the project's own icon.
    public static func hasOwnIcon(iconName: String, hasCustomImage: Bool) -> Bool {
        hasCustomImage || iconName != defaultSymbol
    }

    /// Up to two initials: the first letters of the first two words, or of the
    /// two parts of a camel-cased single word ("KoeCode" → "KC").
    public static func monogram(for name: String) -> String {
        let words = name
            .split { $0.isWhitespace || "-_/".contains($0) }
            .filter { $0.first?.isLetter == true || $0.first?.isNumber == true }
        guard let first = words.first, let initial = first.first else { return "" }
        if words.count > 1, let second = words[1].first {
            return (String(initial) + String(second)).uppercased()
        }
        let characters = Array(first)
        for index in characters.indices.dropFirst()
        where characters[index].isUppercase && characters[index - 1].isLowercase {
            return String(initial).uppercased() + String(characters[index])
        }
        return String(initial).uppercased()
    }

    static func color(fromName name: String) -> Color {
        switch name {
        case "blue": return .blue
        case "purple": return .purple
        case "pink": return .pink
        case "red": return .red
        case "orange": return .orange
        case "yellow": return .yellow
        case "green": return .green
        case "teal": return .teal
        case "gray": return .gray
        default: return .blue
        }
    }

    /// White initials disappear on yellow and pale teal.
    private static func isLight(hex: String) -> Bool {
        var rgb: UInt64 = 0
        guard Scanner(string: hex.replacingOccurrences(of: "#", with: "")).scanHexInt64(&rgb) else { return false }
        let r = Double((rgb & 0xFF0000) >> 16) / 255.0
        let g = Double((rgb & 0x00FF00) >> 8) / 255.0
        let b = Double(rgb & 0x0000FF) / 255.0
        return 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.66
    }

    public var body: some View {
        if let image = customImage {
            platformImage(image)
                .resizable()
                .interpolation(.high)
                .antialiased(true)
                .scaledToFit()
                .frame(width: size, height: size)
                .clipShape(RoundedRectangle(cornerRadius: size * 0.15))
        } else if let initials = monogramInitials {
            RoundedRectangle(cornerRadius: size * 0.24, style: .continuous)
                .fill(iconColor.gradient)
                .overlay {
                    Text(initials)
                        .font(.system(size: size * (initials.count > 1 ? 0.42 : 0.52), weight: .bold, design: .rounded))
                        .foregroundStyle(monogramUsesDarkText ? Color.black.opacity(0.75) : Color.white)
                        .lineLimit(1)
                        .minimumScaleFactor(0.5)
                        .padding(size * 0.08)
                }
                .frame(width: size * 0.9, height: size * 0.9)
                .frame(width: size, height: size)
                .accessibilityHidden(true)
        } else {
            Image(systemName: iconName)
                .foregroundStyle(iconColor)
                .font(.system(size: size * 0.65))
                .frame(width: size, height: size)
        }
    }

    private var monogramInitials: String? {
        guard let name, !Self.hasOwnIcon(iconName: iconName, hasCustomImage: false) else { return nil }
        let initials = Self.monogram(for: name)
        guard !initials.isEmpty else { return nil }
        // Two letters are unreadable in a status-bar sized icon.
        return size < 16 ? String(initials.prefix(1)) : initials
    }

    private var customImage: PlatformImage? {
        if let path = customIconPath, let image = ProjectIconCache.image(at: path) {
            return image
        }
        if let data = customIconData {
            return ProjectIconImageCache.image(for: data)
        }
        return nil
    }

    private func platformImage(_ image: PlatformImage) -> Image {
        #if os(macOS)
        Image(nsImage: image)
        #else
        Image(uiImage: image)
        #endif
    }
}

// MARK: - Avatar

extension ProjectIconView {
    /// The icon as a round avatar `size` across: a chosen picture whole inside the circle, as the
    /// Mac draws it, on a neutral fill; a symbol or the initials on the project's colour, white or
    /// dark as the colour needs.
    public var avatar: some View { avatar(in: size) }

    // Inset the shape within the outer frame so an odd pixel diameter
    // stays concentric with an even pixel ring at any display scale.
    func avatar(in diameter: CGFloat) -> some View {
        let face = Circle().inset(by: (diameter - size) / 2)
        return ZStack {
            if let image = customImage {
                face
                    .fill(Color.primary.opacity(0.08))
                platformImage(image)
                    .resizable()
                    .interpolation(.high)
                    .antialiased(true)
                    .scaledToFit()
                    .frame(width: size * Self.avatarPictureShare, height: size * Self.avatarPictureShare)
                    .clipShape(RoundedRectangle(cornerRadius: size * Self.avatarPictureShare * 0.15))
            } else {
                face
                    .fill(iconColor.gradient)
                Group {
                    if let initials = monogramInitials {
                        Text(initials)
                            .font(.system(size: size * (initials.count > 1 ? 0.38 : 0.46), weight: .bold, design: .rounded))
                            .lineLimit(1)
                            .minimumScaleFactor(0.5)
                            .padding(size * 0.14)
                    } else {
                        Image(systemName: iconName)
                            .font(.system(size: size * 0.44, weight: .medium))
                    }
                }
                .foregroundStyle(monogramUsesDarkText ? Color.black.opacity(0.75) : Color.white)
            }
        }
        .frame(width: diameter, height: diameter)
        .clipShape(face)
        .accessibilityHidden(true)
    }

    /// The picture's side against the circle's: a square with the icon's corners (15 % of its side)
    /// reaches the circle when that share is 0.5 / (0.35 · √2 + 0.15) ≈ 0.775. A little less keeps
    /// its corners off a ring drawn just inside the circle, so nothing of the picture is cut.
    static let avatarPictureShare: CGFloat = 0.74
}

// MARK: - ProjectIconImageCache

/// Decodes a custom project icon once. `customIconData` arrives with every
/// project update as a fresh buffer: a new platform image per body evaluation
/// would have its pixels decoded and uploaded again on every event that re-runs
/// a title, sidebar row or project bar. Keyed by the data's hash with an equality
/// check on hit, so a changed icon of the same length is never served stale.
enum ProjectIconImageCache {
    private final class Entry {
        let data: Data
        let image: PlatformImage
        init(data: Data, image: PlatformImage) {
            self.data = data
            self.image = image
        }
    }

    private static let cache: NSCache<NSNumber, Entry> = {
        let cache = NSCache<NSNumber, Entry>()
        cache.countLimit = 64
        return cache
    }()

    static func image(for data: Data) -> PlatformImage? {
        let key = NSNumber(value: data.hashValue)
        if let entry = cache.object(forKey: key), entry.data == data {
            return entry.image
        }
        guard let image = PlatformImage(data: data) else { return nil }
        cache.setObject(Entry(data: data, image: image), forKey: key)
        return image
    }
}

// MARK: - Color Extension for Hex

extension Color {
    init?(hex: String) {
        var hexSanitized = hex.trimmingCharacters(in: .whitespacesAndNewlines)
        hexSanitized = hexSanitized.replacingOccurrences(of: "#", with: "")

        var rgb: UInt64 = 0
        guard Scanner(string: hexSanitized).scanHexInt64(&rgb) else { return nil }

        let r = Double((rgb & 0xFF0000) >> 16) / 255.0
        let g = Double((rgb & 0x00FF00) >> 8) / 255.0
        let b = Double(rgb & 0x0000FF) / 255.0

        self.init(red: r, green: g, blue: b)
    }
}

#if DEBUG
struct ProjectIconView_Previews: PreviewProvider {
    static var previews: some View {
        VStack(spacing: 20) {
            ProjectIconView(iconName: "folder.fill", colorHex: "#007AFF", size: 32)
            ProjectIconView(iconName: "star.fill", colorHex: "#FF9500", size: 24)
            ProjectIconView(iconName: "bolt.fill", colorHex: "#34C759", size: 16)
            ProjectIconView(iconName: ProjectIconView.defaultSymbol, colorHex: "#FFCC00", size: 24, name: "Think Big Labs")
            ProjectIconView(iconName: ProjectIconView.defaultSymbol, colorHex: "#AF52DE", size: 24, name: "KoeCode")
        }
        .padding()
    }
}
#endif
