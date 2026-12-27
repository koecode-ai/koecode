// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Pieces of the session list shared by the Mac, the iPad and the iPhone: the
// three-way list selector, whose third view is «Lo que te espera».

import SwiftUI

public extension SharedSessionListFilter {
    var title: String {
        switch self {
        case .projects: return L10n.projects
        case .active: return L10n.filterActiveSessions
        case .inbox: return L10n.filterInboxSessions
        }
    }

    func symbol(selected: Bool) -> String {
        switch self {
        case .projects: return selected ? "folder.fill" : "folder"
        case .active: return selected ? "bolt.fill" : "bolt"
        case .inbox: return selected ? "tray.full" : "tray"  // tray.full.fill reads as a solid square at this size
        }
    }
}

/// Compact segmented control of three icons (projects, active, waiting for you) for
/// the sidebar header of the Mac and the iPad and the iPhone's navigation bar, where a
/// labelled picker does not fit.
public struct SessionListFilterSelector: View {
    @Binding var filter: SharedSessionListFilter
    /// The control's own track behind the three icons. Off in the iPhone's navigation bar, which
    /// already wraps the control in its glass capsule: the track would draw a second one inside it.
    let showsTrack: Bool
    /// The counter of «Lo que te espera», always on its segment.
    @State private var board = EngineWaitingBoard.shared

    #if os(macOS)
    private let iconSize: CGFloat = 11
    private let segment = CGSize(width: 22, height: 16)
    #else
    private let iconSize: CGFloat = 13
    private let segment = CGSize(width: 32, height: 26)
    #endif

    public init(filter: Binding<SharedSessionListFilter>, showsTrack: Bool = true) {
        self._filter = filter
        self.showsTrack = showsTrack
    }

    /// On the iPad the highlight follows the capsules of the iPhone's controls.
    private static func shape(cornerRadius: CGFloat) -> AnyShape {
        #if os(macOS)
        AnyShape(RoundedRectangle(cornerRadius: cornerRadius))
        #else
        AnyShape(Capsule())
        #endif
    }

    public var body: some View {
        HStack(spacing: 1) {
            ForEach(SharedSessionListFilter.allCases, id: \.self) { option in
                let isSelected = filter == option
                Button {
                    filter = option
                } label: {
                    Image(systemName: option.symbol(selected: isSelected))
                        .font(.system(size: iconSize, weight: .semibold))
                        .foregroundStyle(isSelected ? Color.accentColor : Color.secondary)
                        .frame(width: segment.width, height: segment.height)
                        .background {
                            if isSelected {
                                Self.shape(cornerRadius: 5).fill(Color.accentColor.opacity(0.18))
                            }
                        }
                        .contentShape(Rectangle())
                        .overlay(alignment: .topTrailing) {
                            if option == .inbox {
                                WaitingCountBadge(count: board.count)
                                    .offset(x: 5, y: -5)
                            }
                        }
                }
                .buttonStyle(.plain)
                .help(option.title)
                .accessibilityLabel(Text(option.accessibilityTitle(count: board.count)))
                .accessibilityAddTraits(isSelected ? .isSelected : [])
            }
        }
        .padding(2)
        .background {
            if showsTrack {
                Self.shape(cornerRadius: 7).fill(Color.primary.opacity(0.06))
            }
        }
        .fixedSize()
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(L10n.sessionListViewPicker))
    }
}
