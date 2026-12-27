// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// How «New project» and «New session» draw a project's look, the same on the iPad, the iPhone
// and the Mac: the palette's swatches, the grid of icons and a project's icon in a menu.

import SwiftUI

extension ProjectColor {
    /// Its name, for VoiceOver and the pointer.
    var localizedName: String {
        switch self {
        case .blue: L10n.engineColorBlue
        case .purple: L10n.engineColorPurple
        case .pink: L10n.engineColorPink
        case .red: L10n.projectColorRed
        case .orange: L10n.engineColorOrange
        case .yellow: L10n.projectColorYellow
        case .green: L10n.projectColorGreen
        case .teal: L10n.engineColorTeal
        case .gray: L10n.projectColorGray
        }
    }
}

extension ProjectDraft {
    /// The project as the lists will show it once made.
    @MainActor
    var summary: ProjectSummary {
        ProjectSummary(id: id, name: name, color: color ?? ProjectColor.default.rawValue,
                       icon: icon ?? ProjectIcon.default.rawValue, customIconData: picture,
                       rootDirectory: rootDirectory, agent: agent, model: model)
    }
}

/// The project's colours, the chosen one ringed; none is while the engine has not said which it
/// would give.
struct ProjectColorSwatches: View {
    let selected: ProjectColor?
    /// The side of a swatch, with its ring.
    let size: CGFloat
    let choose: (ProjectColor) -> Void

    var body: some View {
        HStack(spacing: 0) {
            ForEach(ProjectColor.allCases, id: \.self) { color in
                let isSelected = color == selected
                Button { choose(color) } label: {
                    Circle()
                        .fill(color.color)
                        .padding(size * 0.12)
                        .overlay {
                            if isSelected {
                                Circle().strokeBorder(color.color, lineWidth: size * 0.07)
                            }
                        }
                        .frame(width: size, height: size)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .help(color.localizedName)
                .accessibilityLabel(color.localizedName)
                .accessibilityAddTraits(isSelected ? .isSelected : [])
                if color != ProjectColor.allCases.last { Spacer(minLength: 0) }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(L10n.projectColor)
    }
}

/// The icons a project may choose, the chosen one in the project's colour. With a picture, which
/// shows instead of the icon, the grid is dimmed and none is marked, but an icon can still be
/// chosen: it takes the picture's place.
struct ProjectIconGrid: View {
    let selected: ProjectIcon
    let color: ProjectColor?
    let isDimmed: Bool
    let columns: Int
    /// The side of a cell.
    let size: CGFloat
    let choose: (ProjectIcon) -> Void

    var body: some View {
        let tint = (color ?? .default).color
        LazyVGrid(columns: Array(repeating: GridItem(.flexible(minimum: size), spacing: 0), count: columns),
                  spacing: size * 0.15) {
            ForEach(ProjectIcon.allCases, id: \.self) { icon in
                let isSelected = icon == selected && !isDimmed
                Button { choose(icon) } label: {
                    Image(systemName: icon.rawValue)
                        .font(.system(size: size * 0.5))
                        .foregroundStyle(isSelected ? AnyShapeStyle(tint) : AnyShapeStyle(.secondary))
                        .frame(width: size, height: size)
                        .background {
                            if isSelected {
                                RoundedRectangle(cornerRadius: size * 0.24, style: .continuous).fill(tint.opacity(0.15))
                            }
                        }
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(icon.localizedName)
                .accessibilityLabel(icon.localizedName)
                .accessibilityAddTraits(isSelected ? .isSelected : [])
            }
        }
        .opacity(isDimmed ? 0.45 : 1)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(L10n.projectIcon)
    }
}

extension ProjectIconView {
    /// A project's icon or picture for a menu's item, which draws only images: the same drawing
    /// as in the lists, in its colours.
    @MainActor
    static func menuImage(for project: ProjectSummary, in scheme: ColorScheme, size: CGFloat = 20) -> Image? {
        let renderer = ImageRenderer(content: ProjectIconView(project: project, size: size)
            .environment(\.colorScheme, scheme))
        renderer.scale = 3
        #if os(macOS)
        return renderer.nsImage.map(Image.init(nsImage:))
        #else
        return renderer.uiImage.map { Image(uiImage: $0.withRenderingMode(.alwaysOriginal)) }
        #endif
    }
}
