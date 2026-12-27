// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Foundation
import KoeWire
import SwiftTerm

import Combine

/// A persistent native surface for one host terminal, including while its panel is hidden.
@MainActor
final class MacTerminal: NSObject, TerminalViewDelegate {
    let terminals: HostTerminals
    let key: HostTerminals.Key
    var slot: TerminalSlot { key.slot }
    var id: UUID { key.sessionId }
    var terminalView: NSView { swiftTermView }
    var backgroundColor: NSColor { swiftTermView.nativeBackgroundColor }
    var onExit: (() -> Void)?
    var onSubmit: (() -> Void)?
    var wantsSubscription: Bool { terminals.phase(sessionId: id, slot: slot) != nil }
    var isSubscribed: Bool { terminals.phase(sessionId: id, slot: slot) == .subscribed }
    var away: TerminalAway? { terminals.away(sessionId: id, slot: slot) }
    private(set) var isRunning = false
    private(set) var size: (cols: Int, rows: Int) = (80, 24)
    private let swiftTermView: RendererAwareTerminalView
    private var hasPainted = false
    private var output: AnyCancellable?
    private var pendingResize: Task<Void, Never>?

    init(terminals: HostTerminals, id: UUID, slot: TerminalSlot) {
        key = .init(sessionId: id, slot: slot)
        self.terminals = terminals
        swiftTermView = RendererAwareTerminalView(frame: CGRect(x: 0, y: 0, width: 800, height: 600))
        super.init()
        swiftTermView.applyAppearance()
        swiftTermView.terminalDelegate = self
    }

    isolated deinit { stop() }

    func attach() {
        let dims = swiftTermView.terminalDimensions
        if dims.cols > 0, dims.rows > 0 { size = (dims.cols, dims.rows) }
        guard !isRunning else { return }
        isRunning = true
        swiftTermView.keepsMetalOffWindow = true
        terminals.closedHandlers[key] = { [weak self] in
            guard let self else { return }
            self.stop()
            self.onExit?()
        }
        output = terminals.streams.outputPublisher
            .filter { [key] in $0.sessionId == key.sessionId && $0.slot == key.slot }
            .sink { [weak self] chunk in
                guard let self else { return }
                if chunk.replacesScreen && hasPainted {
                    swiftTermView.feed(byteArray: [0x1B, 0x63])
                    hasPainted = false
                }
                guard !chunk.data.isEmpty else { return }
                swiftTermView.feed(byteArray: ArraySlice([UInt8](chunk.data)))
                hasPainted = true
            }
        terminals.retain(sessionId: id, slot: slot, cols: size.cols, rows: size.rows)
    }

    func resize(cols: Int, rows: Int) {
        guard cols > 0, rows > 0 else { return }
        pendingResize?.cancel()
        pendingResize = nil
        size = (cols, rows)
        terminals.resize(sessionId: id, slot: slot, cols: cols, rows: rows)
    }

    /// The user's gesture that brings the slot's terminal to the Mac, at the view's size: the
    /// Terminal button, or «Abrir aquí» of the Shell tab (`EngineTerminalSubscriptions.take`).
    /// Showing or hiding its view takes nothing: hidden, it stays open on the Mac until another
    /// device takes it.
    func take() {
        terminals.take(sessionId: id, slot: slot)
    }

    /// The user's Chat button: the slot's terminal is no longer the Mac's
    /// (`EngineTerminalSubscriptions.release`).
    func release() {
        terminals.letGo(sessionId: id, slot: slot)
    }

    func fit() {
        let dims = swiftTermView.terminalDimensions
        guard dims.cols > 0, dims.rows > 0 else { return }
        if dims.cols != size.cols || dims.rows != size.rows || pendingResize != nil {
            resize(cols: dims.cols, rows: dims.rows)
        }
    }

    func stop() {
        pendingResize?.cancel()
        pendingResize = nil
        guard isRunning else { return }
        isRunning = false
        output = nil
        terminals.closedHandlers[key] = nil
        terminals.release(sessionId: id, slot: slot)
        swiftTermView.keepsMetalOffWindow = false
    }

    func close() {
        terminals.close(sessionId: id, slot: slot)
        stop()
    }

    func scrollToBottom() {
        swiftTermView.scroll(toPosition: 1.0)
    }

    func send(source: SwiftTerm.TerminalView, data: ArraySlice<UInt8>) {
        guard terminals.send(Data(data), sessionId: id, slot: slot) else { return }
        if data.contains(0x0D) || data.contains(0x0A) {
            onSubmit?()
        }
    }

    func scrolled(source: SwiftTerm.TerminalView, position: Double) {}

    func setTerminalTitle(source: SwiftTerm.TerminalView, title: String) {}

    /// A drag or a live window resize changes the grid on every step: the size goes out once
    /// it has been still for a moment.
    func sizeChanged(source: SwiftTerm.TerminalView, newCols: Int, newRows: Int) {
        guard newCols > 0, newRows > 0 else { return }
        pendingResize?.cancel()
        guard isSubscribed else {
            resize(cols: newCols, rows: newRows)
            return
        }
        guard newCols != size.cols || newRows != size.rows else {
            pendingResize = nil
            return
        }
        schedulePendingResize(cols: newCols, rows: newRows)
    }

    private func schedulePendingResize(cols: Int, rows: Int) {
        pendingResize = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(120))
            guard !Task.isCancelled, let self else { return }
            if self.swiftTermView.inLiveResize {
                self.schedulePendingResize(cols: cols, rows: rows)
            } else {
                self.resize(cols: cols, rows: rows)
            }
        }
    }

    func hostCurrentDirectoryUpdate(source: SwiftTerm.TerminalView, directory: String?) {}

    func clipboardCopy(source: SwiftTerm.TerminalView, content: Data) {
        if let string = String(data: content, encoding: .utf8) {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(string, forType: .string)
        }
    }

    func rangeChanged(source: SwiftTerm.TerminalView, startY: Int, endY: Int) {}
}
