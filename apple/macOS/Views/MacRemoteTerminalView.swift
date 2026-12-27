// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A remote engine's terminal in the Mac's window: the iPad's remote terminal on AppKit. Its bytes come from that engine's
// connection (`HostTerminals`, `TerminalStreamService`) and the keys go back to it; the
// local engine's terminals keep `MacTerminal`.

import AppKit
import Combine
import os
import SwiftTerm
import SwiftUI
import SwiftUI

/// The live terminal of a remote session's slot, with writing, over its engine's connection.
@MainActor
struct MacRemoteTerminalView: View {
    let sessionId: UUID
    let slot: TerminalSlot
    let connection: HostConnection
    /// Opens a link the user clicked, where `MacRemoteLink` sends it.
    let openLink: @MainActor (MacRemoteLink) -> Void

    @State private var isReady = false
    /// How many processes of the agent have ended under this view.
    @State private var ended = 0

    var body: some View {
        ZStack {
            MacRemoteSwiftTermView(sessionId: sessionId, slot: slot, connection: connection, openLink: openLink,
                                   isReady: $isReady, onClosed: agentEnded)
            if !isReady {
                ZStack {
                    Color(red: 0.102, green: 0.102, blue: 0.118)
                    ProgressView {
                        Text(L10n.loadingTerminal)
                            .foregroundStyle(Color(white: 0.9))
                    }
                    .controlSize(.small)
                }
                .transition(.opacity)
            }
        }
        .animation(.easeInOut(duration: 0.2), value: isReady)
        .pastingImages(connection.terminals.isPastingImages(sessionId: sessionId, slot: slot))
        // A fresh view per session, slot and process: the retain and release of the stream pair up
        // in one coordinator.
        .id(MacRemoteTerminalKey(sessionId: sessionId, slot: slot, ended: ended))
    }

    /// A session closed and started again at once never leaves the screen: the new process needs a
    /// view of its own. A shell that ends is not opened again:
    /// its tab leaves it.
    private func agentEnded() {
        guard slot == .agent else { return }
        isReady = false
        ended += 1
    }
}

/// What a remote engine's terminal may do on this Mac: what its device rpcs may
/// (`MacRemoteDeviceSinks`). Its output comes from another computer, so a link opens only by
/// the rule of every link of a remote session (`MacRemoteLink`), never as one of this Mac's
/// files or apps (`ProjectPathActions`), and its OSC 52 copies keep the clipboard's size and rate.
@MainActor
enum MacRemoteTerminalLimits {
    /// Where a click on `link` goes, or nil when it must not open. Every other scheme, a plain
    /// path and `~/` are nil: SwiftTerm's default handler would turn them into this Mac's files
    /// and apps.
    static func allowedLink(_ link: String) -> MacRemoteLink? {
        MacRemoteLink(link)
    }

    /// The `openURL` of every view in a remote session's tabs (`MacRemoteTabBody`): the same
    /// rule as the terminal's, for the URL as SwiftUI hands it over.
    static func openURLAction(open: @escaping @MainActor (MacRemoteLink) -> Void) -> OpenURLAction {
        OpenURLAction { url in
            guard let link = MacRemoteLink(url) else { return .discarded }
            MainActor.assumeIsolated { open(link) }
            return .handled
        }
    }

    /// One gate per connection, shared by all its terminals; it goes with the connection.
    private static let clipboardGates = NSMapTable<HostConnection, MacRemoteClipboardGate>.weakToStrongObjects()

    static func clipboardGate(for connection: HostConnection) -> MacRemoteClipboardGate {
        if let gate = clipboardGates.object(forKey: connection) { return gate }
        let gate = MacRemoteClipboardGate()
        clipboardGates.setObject(gate, forKey: connection)
        return gate
    }
}

/// A remote engine's terminal copies to the clipboard: at most
/// `MacRemoteDeviceSinks.maxClipboardBytes` each and `MacRemoteDeviceSinks.callsPerMinute` a
/// minute, as its `device.clipboard` rpc.
@MainActor
final class MacRemoteClipboardGate {
    private var copies = RateWindow()

    func admits(_ text: String, at now: Date = Date()) -> Bool {
        guard text.utf8.count <= MacRemoteDeviceSinks.maxClipboardBytes else { return false }
        return (try? copies.admit(at: now, limit: MacRemoteDeviceSinks.callsPerMinute)) != nil
    }
}

private struct MacRemoteTerminalKey: Hashable {
    let sessionId: UUID
    let slot: TerminalSlot
    let ended: Int
}

@MainActor
private struct MacRemoteSwiftTermView: NSViewRepresentable {
    let sessionId: UUID
    let slot: TerminalSlot
    let connection: HostConnection
    let openLink: @MainActor (MacRemoteLink) -> Void
    @Binding var isReady: Bool
    let onClosed: @MainActor () -> Void

    func makeNSView(context: Context) -> RendererAwareTerminalView {
        let view = RendererAwareTerminalView(frame: CGRect(x: 0, y: 0, width: 800, height: 600))
        view.applyAppearance()
        view.terminalDelegate = context.coordinator
        context.coordinator.view = view
        view.controlVPastesImages = slot == .agent
        view.onPasteImages = { [weak coordinator = context.coordinator] in coordinator?.pasteImages($0) }
        // The first layout gives the real columns and rows.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) { context.coordinator.start() }
        return view
    }

    func updateNSView(_ nsView: RendererAwareTerminalView, context: Context) {
        // Remote sessions currently show a single tab outside the panel tree.
        context.coordinator.focus.update(nsView, selected: context.environment.isFocusedPanel ?? true,
                                         request: context.environment.panelKeyboardRequest)
    }

    static func dismantleNSView(_ nsView: RendererAwareTerminalView, coordinator: Coordinator) {
        nsView.keepsMetalOffWindow = false
        coordinator.stop()
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(sessionId: sessionId, slot: slot, connection: connection, openLink: openLink, isReady: $isReady,
                    onClosed: onClosed)
    }

    @MainActor
    final class Coordinator: NSObject, TerminalViewDelegate {
        let sessionId: UUID
        let slot: TerminalSlot
        let streams: TerminalStreamService
        let terminals: HostTerminals
        let connection: HostConnection
        let openLink: @MainActor (MacRemoteLink) -> Void
        let clipboard: MacRemoteClipboardGate
        let isReady: Binding<Bool>
        let onClosed: @MainActor () -> Void
        var focus = TerminalPanelFocus()
        weak var view: RendererAwareTerminalView?
        private var output: AnyCancellable?
        private var resizeTask: Task<Void, Never>?
        /// The stream is retained once and released once, by this coordinator alone.
        private var retained = false
        private var stopped = false
        private var size = (cols: 0, rows: 0)

        init(sessionId: UUID, slot: TerminalSlot, connection: HostConnection,
             openLink: @escaping @MainActor (MacRemoteLink) -> Void, isReady: Binding<Bool>,
             onClosed: @escaping @MainActor () -> Void) {
            self.sessionId = sessionId
            self.slot = slot
            self.streams = connection.terminalStreams
            self.terminals = connection.terminals
            self.connection = connection
            self.openLink = openLink
            self.clipboard = MacRemoteTerminalLimits.clipboardGate(for: connection)
            self.isReady = isReady
            self.onClosed = onClosed
        }

        /// Release even when SwiftUI drops the view without dismantling it: otherwise the
        /// engine would keep streaming this terminal.
        deinit {
            guard retained else { return }
            MainActor.assumeIsolated { stop() }
        }

        /// Subscribes at the view's size (it takes nothing: only the Terminal button does), paints
        /// what the stream holds and follows its output.
        func start() {
            guard !retained, !stopped, let view else { return }
            let dims = view.terminalDimensions
            size = (dims.cols, dims.rows)
            terminals.retain(sessionId: sessionId, slot: slot, cols: dims.cols, rows: dims.rows)
            retained = true
            terminals.closedHandlers[.init(sessionId: sessionId, slot: slot)] = onClosed
            if let buffer = streams.getBuffer(sessionId: sessionId, slot: slot) {
                view.feed(byteArray: ArraySlice([UInt8](buffer)))
                isReady.wrappedValue = true
            }
            let sessionId = sessionId, slot = slot
            // Filtered before the hop to the main queue, so other terminals' output costs nothing.
            output = streams.outputPublisher
                .filter { $0.sessionId == sessionId && $0.slot == slot }
                .receive(on: DispatchQueue.main)
                .sink { [weak self] chunk in
                    guard let self, let view = self.view else { return }
                    view.feed(byteArray: ArraySlice([UInt8](chunk.data)))
                    if !self.isReady.wrappedValue { self.isReady.wrappedValue = true }
                }
            // An idle terminal sends nothing: it is shown anyway after a while.
            DispatchQueue.main.asyncAfter(deadline: .now() + 3) { [weak self] in
                guard let self, !self.isReady.wrappedValue else { return }
                self.isReady.wrappedValue = true
            }
        }

        func stop() {
            stopped = true
            output?.cancel()
            output = nil
            resizeTask?.cancel()
            resizeTask = nil
            guard retained else { return }
            retained = false
            terminals.release(sessionId: sessionId, slot: slot)
        }

        func pasteImages(_ images: PastedImages) {
            guard connection.isConnected else { return }
            terminals.pasteImages(images, sessionId: sessionId, slot: slot)
        }

        // MARK: TerminalViewDelegate

        nonisolated func send(source: SwiftTerm.TerminalView, data: ArraySlice<UInt8>) {
            // The bytes as the terminal made them: a key cut mid-UTF-8 reaches the PTY untouched.
            let bytes = Data(data)
            MainActor.assumeIsolated {
                guard connection.isConnected else { return }
                terminals.send(bytes, sessionId: sessionId, slot: slot)
            }
        }

        nonisolated func sizeChanged(source: SwiftTerm.TerminalView, newCols: Int, newRows: Int) {
            MainActor.assumeIsolated {
                guard retained else {
                    start()
                    return
                }
                guard newCols != size.cols || newRows != size.rows else { return }
                size = (newCols, newRows)
                // Settles while the window is being resized.
                resizeTask?.cancel()
                resizeTask = Task { @MainActor [weak self] in
                    try? await Task.sleep(for: .milliseconds(150))
                    guard !Task.isCancelled, let self, self.retained else { return }
                    self.terminals.resize(sessionId: self.sessionId, slot: self.slot, cols: newCols, rows: newRows)
                }
            }
        }

        /// OSC 52 from the remote machine's output: within the engine's clipboard limits.
        nonisolated func clipboardCopy(source: SwiftTerm.TerminalView, content: Data) {
            guard let string = String(data: content, encoding: .utf8) else { return }
            MainActor.assumeIsolated {
                guard clipboard.admits(string) else { return }
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(string, forType: .string)
            }
        }

        /// Replaces SwiftTerm's default, which opens any scheme and this Mac's own paths.
        nonisolated func requestOpenLink(source: SwiftTerm.TerminalView, link: String, params: [String: String]) {
            MainActor.assumeIsolated {
                guard let link = MacRemoteTerminalLimits.allowedLink(link) else { return }
                openLink(link)
            }
        }

        nonisolated func scrolled(source: SwiftTerm.TerminalView, position: Double) {}
        nonisolated func setTerminalTitle(source: SwiftTerm.TerminalView, title: String) {}
        nonisolated func hostCurrentDirectoryUpdate(source: SwiftTerm.TerminalView, directory: String?) {}
        nonisolated func rangeChanged(source: SwiftTerm.TerminalView, startY: Int, endY: Int) {}
    }
}
