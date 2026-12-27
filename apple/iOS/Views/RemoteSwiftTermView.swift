// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Remote terminal view using SwiftTerm (native).
// Receives data from the engine over the KoeWire connection (`HostTerminals`) and renders it with
// SwiftTerm.TerminalView.

import SwiftUI
import SwiftTerm
import Combine
import os

/// Wraps SwiftTerm.TerminalView for a remote terminal on iOS.
struct RemoteSwiftTermView: UIViewRepresentable {
    let sessionId: UUID
    let slot: TerminalSlot
    let terminalStreamService: TerminalStreamService?
    let terminals: HostTerminals
    var acceptsInput = true
    @Binding var isSubscribed: Bool
    @Binding var isReady: Bool
    /// Opens a link the user taps in the output (`EngineLinkOpener`).
    let openLink: (URL) -> Void

    func makeUIView(context: Context) -> SwiftTerm.TerminalView {
        let terminalView = RendererAwareTerminalView(frame: CGRect(x: 0, y: 0, width: 800, height: 600))
        terminalView.applyAppearance()
        terminalView.terminalDelegate = context.coordinator
        context.coordinator.setTerminalView(terminalView)
        // A process is no session's terminal: it takes no images.
        if slot != .process {
            terminalView.controlVPastesImages = slot == .agent
            terminalView.onPasteImages = { [weak coordinator = context.coordinator] in coordinator?.pasteImages($0) }
        }
        // SwiftTerm's row of Esc, Ctrl and the arrows, only without a hardware keyboard.
        context.coordinator.keysBar = TerminalKeysBar(terminal: terminalView)
        if Self.takesKeyboardOnShow(slot: slot, keyboard: .shared, focusedPanel: context.environment.isFocusedPanel) {
            terminalView.requestKeyboard()
        }

        // A long press hides the keyboard.
        let longPress = UILongPressGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handleLongPress(_:)))
        longPress.minimumPressDuration = 0.5
        terminalView.addGestureRecognizer(longPress)

        // Wait for the first layout, which gives the real cols and rows.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) {
            context.coordinator.notifyReadyFromLayout()
        }

        return terminalView
    }

    /// On iPad the saved panel owns the hardware keyboard, even when both
    /// terminals mount together. Outside a panel tree only the agent takes it.
    static func takesKeyboardOnShow(slot: TerminalSlot, keyboard: HardwareKeyboard, focusedPanel: Bool? = nil) -> Bool {
        keyboard.isConnected && slot != .process && (focusedPanel ?? (slot == .agent))
    }

    static func dismantleUIView(_ uiView: SwiftTerm.TerminalView, coordinator: Coordinator) {
        coordinator.cleanup()
    }

    func updateUIView(_ uiView: SwiftTerm.TerminalView, context: Context) {
        if slot != .process {
            (uiView as? RendererAwareTerminalView)?.receive(context.environment.panelKeyboardRequest)
        }
        let hadService = context.coordinator.terminalStreamService != nil
        context.coordinator.terminalStreamService = terminalStreamService
        context.coordinator.sessionId = sessionId
        context.coordinator.slot = slot
        context.coordinator.openLink = openLink
        context.coordinator.acceptsInput = acceptsInput

        // The service arrived after notifyReady ran without it: load the buffer and
        // subscribe to the stream now.
        if !hadService, terminalStreamService != nil, context.coordinator.hasNotifiedReady {
            context.coordinator.lateSubscribe(terminalView: uiView)
        }
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(
            sessionId: sessionId,
            slot: slot,
            terminalStreamService: terminalStreamService,
            terminals: terminals,
            isSubscribedBinding: $isSubscribed,
            isReadyBinding: $isReady
        )
    }

    // MARK: - Coordinator

    class Coordinator: NSObject, SwiftTerm.TerminalViewDelegate {
        var acceptsInput = true
        var sessionId: UUID
        var slot: TerminalSlot
        var terminalStreamService: TerminalStreamService?
        let terminals: HostTerminals
        var isSubscribedBinding: Binding<Bool>
        var isReadyBinding: Binding<Bool>
        var openLink: ((URL) -> Void)?

        private var cancellable: AnyCancellable?
        private weak var terminalView: SwiftTerm.TerminalView?
        var keysBar: TerminalKeysBar?
        private var isTerminalReady = false
        fileprivate(set) var hasNotifiedReady = false
        /// The key the subscription was retained with, nil without one. `sessionId` and `slot` are
        /// rewritten by updateUIView: releasing with the current key instead of this one would leave
        /// an orphan subscription in the engine. Retain and release both live in this Coordinator so
        /// that they always pair up.
        private var retainedSubscriptionKey: (sessionId: UUID, slot: TerminalSlot)?
        private var currentCols: Int = 80
        private var currentRows: Int = 24
        private var resizeTask: Task<Void, Never>?

        init(
            sessionId: UUID,
            slot: TerminalSlot,
            terminalStreamService: TerminalStreamService?,
            terminals: HostTerminals,
            isSubscribedBinding: Binding<Bool>,
            isReadyBinding: Binding<Bool>
        ) {
            self.sessionId = sessionId
            self.slot = slot
            self.terminalStreamService = terminalStreamService
            self.terminals = terminals
            self.isSubscribedBinding = isSubscribedBinding
            self.isReadyBinding = isReadyBinding
            super.init()
        }

        func setTerminalView(_ view: SwiftTerm.TerminalView) {
            self.terminalView = view
        }

        /// Safety net, as in `TerminalGridSource`: if the Coordinator dies without
        /// `dismantleUIView` (the whole hosting controller torn down), the engine would keep
        /// sending this terminal's output. `assumeIsolated` is safe because the Coordinator
        /// lives in SwiftUI views and dies on the main thread.
        deinit {
            guard retainedSubscriptionKey != nil else { return }
            Logger.terminal.warning("Coordinator liberado sin cleanup() — soltando la suscripción desde deinit")
            MainActor.assumeIsolated { cleanup() }
        }

        func cleanup() {
            terminalView?.notifyUpdateChanges = false
            cancellable?.cancel()
            cancellable = nil
            resizeTask?.cancel()
            resizeTask = nil
            // Releases with the key retained in notifyReadyFromLayout. `dismantleUIView` runs
            // once per representable.
            if let key = retainedSubscriptionKey {
                retainedSubscriptionKey = nil
                isSubscribedBinding.wrappedValue = false
                terminals.release(sessionId: key.sessionId, slot: key.slot)
            }
        }

        /// Called after the first layout or from sizeChanged.
        func notifyReadyFromLayout() {
            guard !hasNotifiedReady, let view = terminalView else { return }
            hasNotifiedReady = true
            isTerminalReady = true

            let dims = view.terminalDimensions
            let (cols, rows) = (dims.cols, dims.rows)
            currentCols = cols
            currentRows = rows
            Logger.terminal.info("SwiftTerm ready: \(cols, privacy: .public)x\(rows, privacy: .public)")

            // The subscription is counted by (sessionId, slot), shared with the overlay's
            // sources: closing one consumer does not unsubscribe the others.
            // This is the user's view, so the terminal takes its size, but showing it does not
            // bring the terminal to this device (../engine/docs/protocol.md, «Terminals: open on
            // one device»): only the Terminal button or «Abrir aquí» do.
            terminals.retain(sessionId: sessionId, slot: slot, cols: cols, rows: rows)
            retainedSubscriptionKey = (sessionId, slot)
            isSubscribedBinding.wrappedValue = true

            if let service = terminalStreamService,
               let buffer = service.getBuffer(sessionId: sessionId, slot: slot) {
                let bytes = ArraySlice([UInt8](buffer))
                view.feed(byteArray: bytes)
                Logger.terminal.debug("SwiftTerm initial buffer: \(buffer.count) bytes")
                // feed() is synchronous: the content is already in the terminal.
                isReadyBinding.wrappedValue = true
            }

            subscribeToStream()

            // Nothing arrived in 3 seconds: hide the loading view anyway.
            DispatchQueue.main.asyncAfter(deadline: .now() + 3.0) { [weak self] in
                guard let self = self, self.isReadyBinding.wrappedValue == false else { return }
                Logger.terminal.debug("SwiftTerm ready (fallback timeout)")
                self.terminalView?.notifyUpdateChanges = false
                self.isReadyBinding.wrappedValue = true
            }
        }

        /// Subscribes when terminalStreamService arrives after notifyReady.
        func lateSubscribe(terminalView view: SwiftTerm.TerminalView) {
            if let service = terminalStreamService,
               let buffer = service.getBuffer(sessionId: sessionId, slot: slot) {
                let bytes = ArraySlice([UInt8](buffer))
                view.feed(byteArray: bytes)
                Logger.terminal.debug("SwiftTerm late buffer: \(buffer.count) bytes")
            }
            subscribeToStream()
            // feed() is synchronous, so it is ready.
            if !isReadyBinding.wrappedValue {
                isReadyBinding.wrappedValue = true
            }
        }

        private func subscribeToStream() {
            guard let service = terminalStreamService else { return }

            // Filter before the hop: `receive(on:)` enqueues a main-queue
            // block per subscriber per chunk, so with the filter after it
            // every terminal paid a dispatch for every other terminal's output.
            cancellable = service.outputPublisher
                .filter { [weak self] output in
                    guard let self = self else { return false }
                    return output.sessionId == self.sessionId && output.slot == self.slot
                }
                .receive(on: DispatchQueue.main)
                .sink { [weak self] output in
                    guard let self = self, let view = self.terminalView else { return }
                    let bytes = ArraySlice([UInt8](output.data))
                    // SwiftTerm applies the scroll position when it prepares the frame.
                    // Keep the overlay until that frame so the initial cursor stays hidden.
                    if !self.isReadyBinding.wrappedValue {
                        view.notifyUpdateChanges = true
                    }
                    view.feed(byteArray: bytes)
                }
        }

        // MARK: - Gestures

        @objc func handleLongPress(_ gesture: UILongPressGestureRecognizer) {
            guard gesture.state == .began else { return }
            _ = terminalView?.resignFirstResponder()
        }

        func pasteImages(_ images: PastedImages) {
            guard acceptsInput else { return }
            terminals.pasteImages(images, sessionId: sessionId, slot: slot)
        }

        // MARK: - TerminalViewDelegate

        public func send(source: SwiftTerm.TerminalView, data: ArraySlice<UInt8>) {
            // The bytes as the terminal produced them: a key cut mid-UTF-8 or a
            // non-UTF-8 sequence reaches the PTY untouched.
            guard acceptsInput else { return }
            terminals.send(Data(data), sessionId: sessionId, slot: slot)

            if data.contains(0x0D) || data.contains(0x0A) {
                // Nothing to do on Enter.
            }
        }

        public func sizeChanged(source: SwiftTerm.TerminalView, newCols: Int, newRows: Int) {
            if !hasNotifiedReady {
                currentCols = newCols
                currentRows = newRows
                notifyReadyFromLayout()
                return
            }

            guard newCols != currentCols || newRows != currentRows else { return }
            currentCols = newCols
            currentRows = newRows
            Logger.terminal.debug("SwiftTerm resize: \(newCols)x\(newRows)")

            // Wait for the size to settle (the keyboard's animation).
            resizeTask?.cancel()
            resizeTask = Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(150))
                guard !Task.isCancelled, let self, self.isSubscribedBinding.wrappedValue else { return }
                self.terminals.resize(sessionId: self.sessionId, slot: self.slot, cols: newCols, rows: newRows)
            }
        }

        public func scrolled(source: SwiftTerm.TerminalView, position: Double) {
            // No-op
        }

        public func setTerminalTitle(source: SwiftTerm.TerminalView, title: String) {
            // No-op
        }

        public func hostCurrentDirectoryUpdate(source: SwiftTerm.TerminalView, directory: String?) {
            // No-op
        }

        public func clipboardCopy(source: SwiftTerm.TerminalView, content: Data) {
            if let string = String(data: content, encoding: .utf8) {
                UIPasteboard.general.string = string
            }
        }

        public func rangeChanged(source: SwiftTerm.TerminalView, startY: Int, endY: Int) {
            guard source.notifyUpdateChanges else { return }
            source.notifyUpdateChanges = false
            isReadyBinding.wrappedValue = true
        }

        public func requestOpenLink(source: SwiftTerm.TerminalView, link: String, params: [String: String]) {
            if let url = URL(string: link) {
                openLink?(url)
            }
        }
    }
}
