// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
import Foundation
import Combine

/// Terminal output for one engine. Transient views can replay recent history.
@MainActor
@Observable
public final class TerminalStreamService {

    // MARK: - Types

    /// Output data of a terminal
    public struct TerminalOutput {
        public let sessionId: UUID
        public let slot: TerminalSlot
        public let data: Data
        let replacesScreen: Bool
    }

    // MARK: - Publishers

    /// Publisher of the terminal stream
    @ObservationIgnored
    private let outputSubject = PassthroughSubject<TerminalOutput, Never>()

    /// Public publisher to subscribe to the terminal output
    public var outputPublisher: AnyPublisher<TerminalOutput, Never> {
        outputSubject.eraseToAnyPublisher()
    }

    // MARK: - State

    private let keepsHistory: Bool

    init(keepsHistory: Bool = true) {
        self.keepsHistory = keepsHistory
    }

    /// Recent data per session/slot for views that can be recreated.
    private var buffers: [String: Data] = [:]
    private let maxBufferSize = 50_000  // ~50KB per buffer

    // MARK: - Public API

    /// Receives terminal data and hands it to the subscribers
    public func receive(sessionId: UUID, slot: TerminalSlot, data: Data) {
        let output = TerminalOutput(sessionId: sessionId, slot: slot, data: data, replacesScreen: false)
        outputSubject.send(output)

        guard keepsHistory else { return }
        let key = "\(sessionId.uuidString):\(slot.rawValue)"
        var buffer = buffers[key] ?? Data()
        buffer.append(data)

        // Cap the buffer size (keep the most recent data)
        if buffer.count > maxBufferSize {
            buffer = buffer.suffix(maxBufferSize)
        }
        buffers[key] = buffer
    }

    /// A new `terminal.subscribe` answer: the engine's scrollback takes
    /// the place of what was kept, so a reconnection never repeats the old output. Views
    /// already showing the terminal get a full reset (ESC c) before it, as the engine's own
    /// repaints do.
    public func replaceBuffer(sessionId: UUID, slot: TerminalSlot, with data: Data) {
        let key = "\(sessionId.uuidString):\(slot.rawValue)"
        // Persistent native views own their screen, including after release.
        // An empty snapshot also replaces the old process.
        guard keepsHistory else {
            outputSubject.send(TerminalOutput(sessionId: sessionId, slot: slot, data: data, replacesScreen: true))
            return
        }
        let hadOutput = !(buffers[key]?.isEmpty ?? true)
        buffers[key] = data.count > maxBufferSize ? data.suffix(maxBufferSize) : data
        var shown = hadOutput ? Data([0x1B, 0x63]) : Data()
        shown.append(data)
        guard !shown.isEmpty else { return }
        outputSubject.send(TerminalOutput(sessionId: sessionId, slot: slot, data: shown, replacesScreen: false))
    }

    /// Everything kept, of every terminal (the host is let go of).
    public func clearAllBuffers() {
        buffers.removeAll()
    }

    /// The buffer kept for a session/slot, to fill a view that has just opened
    public func getBuffer(sessionId: UUID, slot: TerminalSlot) -> Data? {
        let key = "\(sessionId.uuidString):\(slot.rawValue)"
        return buffers[key]
    }

    /// Clears the buffer of a session
    public func clearBuffer(sessionId: UUID, slot: TerminalSlot) {
        let key = "\(sessionId.uuidString):\(slot.rawValue)"
        buffers.removeValue(forKey: key)
    }
}
