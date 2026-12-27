// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The picker of a project's icon that «Icon…» of the project's menus opens: the
// icons in a grid, since a system menu holds only rows, with «Custom image…» and
// «Remove custom image» under it. Laid out as a menu, and the same as the desktop
// app's (desktop/packages/sessions/src/manage/ProjectIconPicker.tsx).

import SwiftUI

/// What the picker hands back once it has closed.
enum ProjectIconPickerChoice: Equatable {
    case icon(ProjectIcon)
    case picture
    case removePicture
}

/// A place the keyboard's focus can be in the picker: a cell of the grid or an entry under
/// it, by its index.
struct ProjectIconPickerSpot: Hashable {
    enum Kind: Hashable { case cell, action }
    let kind: Kind
    let index: Int

    static func cell(_ index: Int) -> Self { Self(kind: .cell, index: index) }
    static func action(_ index: Int) -> Self { Self(kind: .action, index: index) }
}

/// The picker's state: what it offers, what is marked, where the focus is and whether the
/// keyboard or the pointer has moved it yet. Pure, so its rules are tested without a window.
struct ProjectIconPickerState: Equatable {
    /// The icons in a row of the grid: 20 icons in three rows (7, 7, 6), as wide as the entries under them.
    static let columns = 7

    enum Key: Equatable { case left, right, up, down, home, end }

    /// What a key does in the picker (`ProjectIconPickerPresenter.command(for:)`).
    enum Command: Equatable {
        case move(Key)
        case tab(backwards: Bool)
        case activate
        case close
    }

    /// What a key press does besides moving the focus.
    enum Outcome: Equatable {
        case none
        case choose(ProjectIconPickerChoice)
        case close
    }

    /// The grid's icons: every icon with `project.update`, none without.
    let icons: [ProjectIcon]
    /// The entries under the grid: «Custom image…» with `project.set_image`, and «Remove custom
    /// image» too while the project has a picture.
    let actions: [ProjectIconPickerChoice]
    /// The icon marked as the project's: none while a picture stands for it.
    let marked: Int?
    private(set) var focus: ProjectIconPickerSpot?
    /// The cell Tab stops at in the grid (one stop for the whole grid): the project's icon, then the
    /// last cell the focus was on.
    private(set) var stop: Int
    /// Until the keyboard or the pointer moves in the picker the focus is not painted, so on opening
    /// only the project's icon shows marked, not the cell the focus starts on.
    private(set) var moved = false

    init(current: ProjectIcon?, offersIcons: Bool, offersPicture: Bool, hasPicture: Bool) {
        let icons = offersIcons ? ProjectIcon.allCases : []
        self.icons = icons
        actions = offersPicture ? (hasPicture ? [.picture, .removePicture] : [.picture]) : []
        marked = current.flatMap { icons.firstIndex(of: $0) }
        stop = marked ?? 0
        focus = icons.isEmpty ? (actions.isEmpty ? nil : .action(0)) : .cell(stop)
    }

    /// The spot painted with a menu's highlight: the focus, once something moved it.
    var highlighted: ProjectIconPickerSpot? { moved ? focus : nil }

    /// The choice of the cell or entry at `spot`.
    func choice(at spot: ProjectIconPickerSpot) -> ProjectIconPickerChoice? {
        switch spot.kind {
        case .cell: icons.indices.contains(spot.index) ? .icon(icons[spot.index]) : nil
        case .action: actions.indices.contains(spot.index) ? actions[spot.index] : nil
        }
    }

    /// The focus goes to `spot` (the pointer over it, or a click), now painted.
    mutating func point(at spot: ProjectIconPickerSpot) {
        guard choice(at: spot) != nil else { return }
        moved = true
        setFocus(spot)
    }

    /// An arrow, Home or End: the focus moves as `move` says, painted from now on.
    mutating func press(_ key: Key) {
        moved = true
        guard let focus, let next = Self.move(key, from: focus, cells: icons.count, actions: actions.count,
                                              columns: Self.columns, stop: stop) else { return }
        setFocus(next)
    }

    /// Tab (Shift-Tab backwards): from the grid, as one stop, to the entries, one by one, and back
    /// to the grid's stop.
    mutating func tab(backwards: Bool) {
        moved = true
        var stops: [ProjectIconPickerSpot] = icons.isEmpty ? [] : [.cell(stop)]
        stops += actions.indices.map { .action($0) }
        guard let focus, !stops.isEmpty else { return }
        let here = stops.firstIndex { $0 == focus || (focus.kind == .cell && $0.kind == .cell) } ?? 0
        setFocus(stops[(here + (backwards ? stops.count - 1 : 1)) % stops.count])
    }

    /// Enter or Space: the focused cell or entry is chosen.
    func activate() -> Outcome {
        focus.flatMap(choice(at:)).map(Outcome.choose) ?? .none
    }

    /// A key's command: the focus moves, or the picker chooses or closes.
    mutating func apply(_ command: Command) -> Outcome {
        switch command {
        case .move(let key): press(key)
        case .tab(let backwards): tab(backwards: backwards)
        case .activate: return activate()
        case .close: return .close
        }
        return .none
    }

    private mutating func setFocus(_ spot: ProjectIconPickerSpot) {
        focus = spot
        if spot.kind == .cell { stop = spot.index }
    }

    /// Where `key` moves the focus from `from`, or nil when it stays. In the grid the arrows go to
    /// the neighbouring cell (Left and Right through the order, without wrapping; Up and Down a
    /// row; Down from a cell with nothing below it but a row further down goes to the last icon,
    /// and from the last row to the first entry); Home and End go to the first and last icon.
    /// Among the entries Up and Down go from one to the next, and Up from the first goes back to
    /// `stop`, the grid's cell Tab stops at; Home and End go to the first and last entry. The
    /// desktop's `pickerMove`.
    static func move(_ key: Key, from: ProjectIconPickerSpot, cells: Int, actions: Int, columns: Int,
                     stop: Int) -> ProjectIconPickerSpot? {
        let index = from.index
        switch from.kind {
        case .cell:
            switch key {
            case .left: return index > 0 ? .cell(index - 1) : nil
            case .right: return index < cells - 1 ? .cell(index + 1) : nil
            case .up: return index >= columns ? .cell(index - columns) : nil
            case .down:
                if index + columns < cells { return .cell(index + columns) }
                if index / columns < (cells - 1) / columns { return .cell(cells - 1) }
                return actions > 0 ? .action(0) : nil
            case .home: return .cell(0)
            case .end: return .cell(cells - 1)
            }
        case .action:
            switch key {
            case .up:
                if index > 0 { return .action(index - 1) }
                return cells > 0 ? .cell(min(stop, cells - 1)) : nil
            case .down: return index < actions - 1 ? .action(index + 1) : nil
            case .home: return .action(0)
            case .end: return .action(actions - 1)
            case .left, .right: return nil
            }
        }
    }
}

/// The measures of the picker, a menu's: the desktop's tokens (space 2, 4, 6 and 8, a control 28
/// high, a small one 22, corners 5).
enum ProjectIconPickerMetrics {
    static let padding: CGFloat = 6
    static let cell: CGFloat = 28
    static let spacing: CGFloat = 2
    static let gridInset: CGFloat = 2
    static let symbol: CGFloat = 16
    static let corner: CGFloat = 5
    static let separatorVertical: CGFloat = 4
    static let separatorHorizontal: CGFloat = 8
    static let entryHeight: CGFloat = 22
    static let entryVertical: CGFloat = 2
    static let entryHorizontal: CGFloat = 8
}

/// The picker's state, shared by its view and its presenter, which takes the keys while it is
/// open (the panel never becomes the key window).
@MainActor @Observable
final class ProjectIconPickerModel {
    var state: ProjectIconPickerState

    init(state: ProjectIconPickerState) {
        self.state = state
    }
}

/// The picker's content, in its panel (`ProjectIconPickerPanel`): the grid, a group named «Icon»
/// whose cells are buttons named by their icon, the project's marked as selected, then the entries.
/// The focus starts on the project's icon (the first, without one) unpainted; the keys the
/// presenter takes (arrows, Home, End, Tab) and the pointer move it, painted from then on with a
/// menu's highlight; Enter, Space or a click choose.
struct ProjectIconPickerView: View {
    @Bindable var model: ProjectIconPickerModel
    /// Where the pointer was first seen: a pointer resting where the picker opened does not move the
    /// focus until it moves.
    @State private var restingPointer: CGPoint?
    let onChoose: (ProjectIconPickerChoice) -> Void

    private typealias M = ProjectIconPickerMetrics
    private var state: ProjectIconPickerState { model.state }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if !state.icons.isEmpty {
                grid
            }
            if !state.icons.isEmpty, !state.actions.isEmpty {
                Rectangle()
                    .fill(Color(nsColor: .separatorColor))
                    .frame(height: 1)
                    .padding(.vertical, M.separatorVertical)
                    .padding(.horizontal, M.separatorHorizontal)
            }
            ForEach(Array(state.actions.enumerated()), id: \.offset) { index, action in
                entry(action, at: .action(index))
            }
        }
        .padding(M.padding)
        .fixedSize()
        .coordinateSpace(name: Self.space)
    }

    private static let space = "ProjectIconPicker"

    /// The identifier of a cell's or entry's accessibility element: how the presenter finds the one
    /// to announce (`ProjectIconPickerPanel.accessibilityElement(at:)`).
    static func accessibilityIdentifier(_ spot: ProjectIconPickerSpot) -> String {
        "ProjectIconPicker.\(spot.kind == .cell ? "cell" : "action").\(spot.index)"
    }

    private var grid: some View {
        LazyVGrid(columns: Array(repeating: GridItem(.fixed(M.cell), spacing: M.spacing),
                                 count: ProjectIconPickerState.columns),
                  alignment: .leading, spacing: M.spacing) {
            ForEach(Array(state.icons.enumerated()), id: \.element) { index, icon in
                cell(icon, at: index)
            }
        }
        .frame(width: CGFloat(ProjectIconPickerState.columns) * M.cell
               + CGFloat(ProjectIconPickerState.columns - 1) * M.spacing, alignment: .leading)
        .padding(M.gridInset)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(L10n.projectIcon)
    }

    private func cell(_ icon: ProjectIcon, at index: Int) -> some View {
        let spot = ProjectIconPickerSpot.cell(index)
        let isMarked = state.marked == index
        let isHighlighted = state.highlighted == spot
        return Image(systemName: icon.rawValue)
            .font(.system(size: M.symbol))
            .foregroundStyle(isHighlighted ? Color.white : isMarked ? Color.accentColor : Color.primary)
            .frame(width: M.cell, height: M.cell)
            .background {
                RoundedRectangle(cornerRadius: M.corner)
                    .fill(isHighlighted ? Color.accentColor : isMarked ? Self.selectedFill : Color.clear)
            }
            .contentShape(Rectangle())
            .modifier(Choosable(spot: spot, restingPointer: $restingPointer, state: $model.state,
                                choose: { onChoose(.icon(icon)) }))
            .accessibilityElement()
            .accessibilityLabel(icon.localizedName)
            .accessibilityAddTraits(isMarked ? [.isButton, .isSelected] : .isButton)
            .accessibilityAction { onChoose(.icon(icon)) }
            .accessibilityIdentifier(Self.accessibilityIdentifier(spot))
    }

    private func entry(_ action: ProjectIconPickerChoice, at spot: ProjectIconPickerSpot) -> some View {
        let isHighlighted = state.highlighted == spot
        let title = action == .removePicture ? L10n.removeCustomImage : L10n.customImage
        return Text(title)
            .foregroundStyle(isHighlighted ? Color.white : Color.primary)
            .lineLimit(1)
            .padding(.vertical, M.entryVertical)
            .padding(.horizontal, M.entryHorizontal)
            .frame(maxWidth: .infinity, minHeight: M.entryHeight, alignment: .leading)
            .background {
                RoundedRectangle(cornerRadius: M.corner)
                    .fill(isHighlighted ? Color.accentColor : Color.clear)
            }
            .contentShape(Rectangle())
            .modifier(Choosable(spot: spot, restingPointer: $restingPointer, state: $model.state,
                                choose: { onChoose(action) }))
            .accessibilityElement()
            .accessibilityLabel(title)
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { onChoose(action) }
            .accessibilityIdentifier(Self.accessibilityIdentifier(spot))
    }

    /// The mark of the project's icon: the user's accent at 15 % in light, as the Mac's selected
    /// rows, and at 25 % in dark, where 15 % hardly shows on a menu's grey (the desktop's selection,
    /// rgb(8 91 180 / 0.3), reads the same).
    static let selectedFill = Color(nsColor: NSColor(name: nil) { appearance in
        let dark = appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
        return NSColor.controlAccentColor.withAlphaComponent(dark ? 0.25 : 0.15)
    })

    /// A cell or entry: followed by the pointer once it moves, chosen by a click.
    private struct Choosable: ViewModifier {
        let spot: ProjectIconPickerSpot
        @Binding var restingPointer: CGPoint?
        @Binding var state: ProjectIconPickerState
        let choose: () -> Void

        func body(content: Content) -> some View {
            content
                .onContinuousHover(coordinateSpace: .named(ProjectIconPickerView.space)) { phase in
                    guard case .active(let location) = phase else { return }
                    guard let resting = restingPointer else {
                        restingPointer = location
                        return
                    }
                    if resting != location || state.moved {
                        restingPointer = location
                        state.point(at: spot)
                    }
                }
                .onTapGesture {
                    state.point(at: spot)
                    choose()
                }
        }
    }
}
