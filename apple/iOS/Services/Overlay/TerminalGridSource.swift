// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// "Headless" terminal engine for the overlay: it uses SwiftTerm's parser, which resolves colors,
// cursor and screen clears, but WITHOUT its UIKit view: capturing the graphics-accelerated
// `SwiftTerm.TerminalView` 24-30 times per second hangs the app. The resolved character grid is read
// here and drawn by `TerminalGridRasterizer`.

import Combine
import Foundation
import SwiftTerm
import SwiftUI
import os

/// The only `TerminalDelegate` method without a default implementation. This
/// terminal is read only, so it does nothing.
private final class ReadOnlyTerminalDelegate: TerminalDelegate {
    func send(source: Terminal, data: ArraySlice<UInt8>) {}
}

// `Color` is ambiguous in this file, because `SwiftTerm` declares its own: SwiftUI's is
// always written `SwiftUI.Color`.
/// `Sendable`: the grid snapshot crosses to the rasterizer's queue
/// (`TerminalGridRasterizer`), as plain values that do not hold the `Terminal`.
struct TerminalCell: Sendable {
    let character: Character
    let foreground: SwiftUI.Color
    let background: SwiftUI.Color
    /// Text attributes the rasterizer draws. Plain Bools instead of SwiftTerm's
    /// OptionSet, so the snapshot carries no parser types; other styles (blink,
    /// invisible, crossedOut…) are left out on purpose.
    let isBold: Bool
    let isDim: Bool
    let isUnderlined: Bool

    static let blank = TerminalCell(
        character: " ",
        foreground: TerminalOverlayTheme.foreground,
        background: TerminalOverlayTheme.background,
        isBold: false, isDim: false, isUnderlined: false
    )
}

/// Theme of the overlay, the same as the interactive terminal's
/// (`RemoteSwiftTermView`). SwiftTerm's own defaults (54% grey on black) would
/// turn inverse video, which Claude Code uses for blocks such as the user's
/// message, into mid-grey bands.
///
/// `background` is mostly a SENTINEL for "default background": cells that carry
/// it are not painted and stay transparent over the band. It is a real color only
/// for the text of cells in inverse video. Cells and checks must share these same
/// constants, because `==` on `SwiftUI.Color` tells representations apart (a
/// `Color(red: 0...)` is not equal to `.black`).
enum TerminalOverlayTheme {
    static let background = SwiftUI.Color(red: 0.102, green: 0.102, blue: 0.118) // #1a1a1e
    static let foreground = SwiftUI.Color(red: 0.898, green: 0.898, blue: 0.898) // #e5e5e5
}

@MainActor
final class TerminalGridSource {
    let cols: Int
    let rows: Int

    /// Goes up with each delivery of terminal data. The compositor compares it with
    /// the version it last drew, so it only rasterizes the grid when it changed.
    private(set) var version = 0

    private let terminal: Terminal
    private var cancellable: AnyCancellable?
    private let sessionId: UUID
    private let slot: TerminalSlot
    private weak var terminals: HostTerminals?

    init(sessionId: UUID, slot: TerminalSlot, terminals: HostTerminals, cols: Int = 80, rows: Int = 24) {
        self.cols = cols
        self.rows = rows
        self.sessionId = sessionId
        self.slot = slot
        self.terminals = terminals
        let terminalStreamService = terminals.streams
        terminal = Terminal(delegate: ReadOnlyTerminalDelegate(), options: TerminalOptions(cols: cols, rows: rows))

        if let buffer = terminalStreamService.getBuffer(sessionId: sessionId, slot: slot) {
            terminal.feed(byteArray: [UInt8](buffer))
        }
        // The Mac only sends this terminal once asked, with the dimensions used here,
        // not the interactive terminal's. The retain keeps other consumers from
        // unsubscribing it.
        terminals.retain(sessionId: sessionId, slot: slot, cols: cols, rows: rows, preview: true)

        // `.receive(on:)` is needed: `outputPublisher` may deliver from a network
        // thread, and `terminal.feed()` would then run at the same time as `snapshot()`
        // on the MainActor. SwiftTerm's `Terminal` is not thread-safe.
        cancellable = terminalStreamService.outputPublisher
            .filter { $0.sessionId == sessionId && $0.slot == slot }
            .receive(on: DispatchQueue.main)
            .sink { [weak self] output in
                self?.terminal.feed(byteArray: [UInt8](output.data))
                self?.version += 1
            }
    }

    /// Undoes what `init` did: cancels the sink and tells the Mac to stop sending
    /// this terminal. Every owner must call it, or the subscription stays alive on
    /// the Mac.
    func unsubscribe() {
        guard !didUnsubscribe else { return }
        didUnsubscribe = true
        cancellable = nil
        terminals?.release(sessionId: sessionId, slot: slot)
    }

    private var didUnsubscribe = false

    /// Safety net for an owner that lets the instance go without calling
    /// `unsubscribe()`. `assumeIsolated` is safe: this class and all its owners are
    /// @MainActor, so it is always released on the main thread.
    deinit {
        guard !didUnsubscribe else { return }
        Logger.terminal.warning("TerminalGridSource liberada sin unsubscribe() — soltando la suscripción desde deinit")
        MainActor.assumeIsolated { unsubscribe() }
    }

    /// Snapshot of the resolved grid: plain values, no images, so it is cheap.
    func snapshot() -> [[TerminalCell]] {
        // Copy cells and palette under the same lock so an OSC update cannot split a frame.
        let render = terminal.makeRenderSnapshot(scope: .full)
        let palette = render.palette
        return (0..<rows).map { row -> [TerminalCell] in
            guard row < render.lines.count else {
                return Array(repeating: TerminalCell.blank, count: cols)
            }
            let cells = render.lines[row].cells
            return (0..<min(cols, cells.count)).map { col -> TerminalCell in
                let cell = cells[col]
                let style = cell.attribute.style
                return TerminalCell(
                    character: cell.text.first ?? " ",
                    foreground: Self.resolve(cell.attribute.fg, isForeground: true, palette: palette),
                    background: Self.resolve(cell.attribute.bg, isForeground: false, palette: palette),
                    isBold: style.contains(.bold),
                    isDim: style.contains(.dim),
                    isUnderlined: style.contains(.underline)
                )
            }
        }
    }

    /// The default cases map to the overlay's theme, NOT to SwiftTerm's own defaults
    /// (see `TerminalOverlayTheme`). Indexed colors come from the terminal's own
    /// palette, carried by the snapshot.
    private static func resolve(_ color: Attribute.Color, isForeground: Bool, palette: [SwiftTerm.Color]) -> SwiftUI.Color {
        switch color {
        case .trueColor(let red, let green, let blue):
            return SwiftUI.Color(red: Double(red) / 255, green: Double(green) / 255, blue: Double(blue) / 255)
        case .defaultColor:
            return isForeground ? TerminalOverlayTheme.foreground : TerminalOverlayTheme.background
        case .defaultInvertedColor:
            return isForeground ? TerminalOverlayTheme.background : TerminalOverlayTheme.foreground
        case .ansi256(let code):
            guard palette.indices.contains(Int(code)) else { return SwiftUI.Color.white }
            let entry = palette[Int(code)]
            return SwiftUI.Color(
                red: Double(entry.red) / 65535,
                green: Double(entry.green) / 65535,
                blue: Double(entry.blue) / 65535
            )
        @unknown default:
            return isForeground ? TerminalOverlayTheme.foreground : TerminalOverlayTheme.background
        }
    }
}
