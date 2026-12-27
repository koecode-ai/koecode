// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

// What the web preview of an iPhone or iPad decides about a page of the engine's computer, on
// top of the port mirror (`EngineLoopbackMirror`): which previews hold the mirror open, whether a
// navigation of the main frame may load now, and which error page it shows otherwise. Pure
// values, so the views only forward what WebKit and SwiftUI tell them.

/// Why the preview cannot show a page of the engine's computer. Chosen from structured state
/// (the engine's capabilities; the mirror's list of ports and listener's result on the iPhone
/// and iPad; the tunnel's status through the Mac's loopback proxy), never from an error's text.
/// `LoopbackPreviewErrorPage` shows it.
nonisolated enum LoopbackPreviewError: Sendable, Equatable {
    /// The engine does not announce `localhost_tunnel`: it has to be updated.
    case engineNeedsUpdate
    /// Another app of this device holds the port, on `127.0.0.1` or `::1`.
    case portBusyOnDevice(UInt16)
    /// The engine does not serve this port to the device: it is not in its list of ports (the
    /// iPhone and iPad), or it refused the tunnel (`403`, or `502` when nothing answered there; the
    /// Mac with a remote engine). Nothing it admits listens there, or the port is one it never
    /// admits (below 1024, its own, another user's): the client does not tell them apart, and the
    /// text holds for all. On the iPhone and iPad the held page loads by itself once the engine
    /// lists the port.
    case portNotServed(UInt16)
    /// The engine's or the device's limit of tunnels at once was reached.
    case tooManyConnections
    /// No connection to the engine lets tunnels in now.
    case engineOffline
    /// `https` of the engine's loopback: it reaches the device under another name, which the
    /// server's certificate does not match, so it is never loaded.
    case httpsLoopback

    /// The error the mirror's status of the main frame means, if any.
    init?(_ status: EngineLoopbackMirror.MainFrameStatus) {
        switch status {
        case .engineWithoutTunnel: self = .engineNeedsUpdate
        case .busyOnDevice(let port): self = .portBusyOnDevice(port)
        case .notAdmitted(let port): self = .portNotServed(port)
        case .notLoopback, .inactive, .waiting, .mirrored: return nil
        }
    }
}

/// The previews of one engine on screen, each with its scene's phase and its main frame. The
/// mirror is one per engine; the preview that changed last decides its main frame and whether
/// the app is in the foreground (two previews of the same engine at once are rare: an iPad
/// with two windows, a page pushed over another on the iPhone).
nonisolated struct LoopbackPreviewViews: Sendable, Equatable {
    nonisolated struct View: Sendable, Equatable {
        var mainFrame: URL?
        var foreground: Bool
    }

    private var views: [UUID: View] = [:]
    /// The previews' ids, the one that changed last at the end.
    private var order: [UUID] = []

    var isEmpty: Bool { views.isEmpty }

    mutating func set(_ id: UUID, mainFrame: URL?, foreground: Bool) {
        views[id] = View(mainFrame: mainFrame, foreground: foreground)
        order.removeAll { $0 == id }
        order.append(id)
    }

    mutating func remove(_ id: UUID) {
        views[id] = nil
        order.removeAll { $0 == id }
    }

    /// The preview's part of the mirror's conditions.
    func apply(to conditions: inout EngineLoopbackMirror.Conditions) {
        let latest = order.last.flatMap { views[$0] }
        conditions.previewOnScreen = latest != nil
        conditions.foreground = latest?.foreground ?? false
        conditions.mainFrame = latest?.mainFrame
    }
}

/// Whether a navigation of the preview's main frame loads now, held until the mirror serves its
/// port, or shows an error page. A page of loopback loads only once the mirror listens on its
/// port: before that, `localhost` would be this device's own, and whatever listens there (another
/// app, or the port another app holds) would answer instead of the engine's server. The mirror
/// listens while the preview is on screen in the foreground, whatever its main frame shows: as in
/// a browser on the engine's computer, any page in the preview reaches the ports the engine admits.
nonisolated struct LoopbackPreviewGate: Sendable, Equatable {
    nonisolated enum Decision: Sendable, Equatable {
        case allow
        /// Cancelled until `mirrorChanged` gives the URL back, when it may load.
        case hold
    }

    /// What the web view does when the mirror changes.
    nonisolated enum MirrorAction: Sendable, Equatable {
        /// The held page may load now.
        case load(URL)
        /// The page of loopback shown is no longer served by the mirror: its port is held by
        /// another app, or the mirror stopped. Its scripts would reach whatever listens on the
        /// device's `localhost` now, so it stops and goes; it is held, to load again.
        case unload
    }

    /// The page held until the mirror serves its port.
    private(set) var pending: URL?
    /// A request handed to WebKit before its policy callback. A background transition
    /// can interrupt it without ever committing a document.
    private var issued: URL?
    /// What the preview shows instead of the held page.
    private(set) var error: LoopbackPreviewError?
    /// The main frame's page the gate let through last, shown or loading: the page that has to go
    /// when the mirror stops serving its port. The gate keeps it, not WebKit: the web view's URL
    /// is the one asked for as soon as a load starts, before its policy says whether it may go.
    private(set) var shown: URL?

    private var finished = false

    mutating func documentFinished() {
        finished = shown != nil
    }

    /// The preview shows the wait (no error yet) while a page is held.
    var isWaiting: Bool { (pending != nil || issued != nil) && error == nil }

    /// The page the mirror serves first: the one held, or else the one shown.
    var mainFrame: URL? { pending ?? issued ?? shown }

    /// Record explicit requests before crossing into WebKit, including the first load.
    mutating func request(_ url: URL, mirror: EngineLoopbackMirror.Snapshot) -> Decision {
        guard EngineLoopbackMirror.Conditions.isLoopbackPage(url) else {
            pending = nil
            issued = nil
            error = nil
            return .allow
        }
        pending = url
        issued = nil
        let status = Self.status(of: url, in: mirror)
        guard case .mirrored = status else {
            hold(status, mirror: mirror)
            return .hold
        }
        pending = nil
        issued = url
        error = nil
        return .allow
    }

    /// A navigation of the main frame to `url`, with the mirror as it is now. The empty document
    /// (the gate's own unload) always loads and keeps the held page and its error.
    mutating func navigate(to url: URL, mirror: EngineLoopbackMirror.Snapshot) -> Decision {
        if Self.isEmptyDocument(url) {
            shown = nil
            return .allow
        }
        issued = nil
        let status = Self.status(of: url, in: mirror)
        switch status {
        case .mirrored, .notLoopback:
            pending = nil
            error = nil
            finished = false
            shown = url
            return .allow
        default:
            pending = url
            hold(status, mirror: mirror)
            return .hold
        }
    }

    /// The mirror changed: the held page when it may load now, or the page shown when the mirror
    /// no longer serves its port. A held page loads once: one that waited for its server
    /// (`portNotServed`) loads when the engine's list brings its port.
    mutating func mirrorChanged(_ mirror: EngineLoopbackMirror.Snapshot) -> MirrorAction? {
        if let issued, !Self.isMirrored(issued, in: mirror) {
            pending = issued
            self.issued = nil
        }
        // The page shown goes once, while the empty document replaces it, and is held to load again.
        if let page = shown, EngineLoopbackMirror.Conditions.isLoopbackPage(page),
           !Self.isMirrored(page, in: mirror, requireTunnel: !finished) {
            shown = nil
            let held = pending ?? issued ?? page
            issued = nil
            pending = held
            hold(Self.status(of: held, in: mirror), mirror: mirror)
            return .unload
        }
        guard let url = pending else { return nil }
        if Self.isMirrored(url, in: mirror) {
            pending = nil
            error = nil
            issued = url
            return .load(url)
        }
        // While the conditions do not hold (the app in the background, the connection gone) the
        // last error stays: it is still what the page would say.
        if let next = LoopbackPreviewError(Self.status(of: url, in: mirror)) { error = next }
        return nil
    }

    /// A process can die before policy. Keep the failed URL for retry without
    /// covering the load error with a wait for a callback that can no longer arrive.
    mutating func processTerminated() {
        finished = false
        if let issued {
            shown = issued
            self.issued = nil
        }
    }

    /// An unload may leave WebKit with only about:blank to reload.
    func retry() -> URL? {
        guard let page = mainFrame, EngineLoopbackMirror.Conditions.isLoopbackPage(page) else { return nil }
        return page
    }

    /// The error a held page shows. A mirror that was not running keeps the list of its last
    /// run: only what does not depend on the list is said before the next one arrives.
    private mutating func hold(_ status: EngineLoopbackMirror.MainFrameStatus, mirror: EngineLoopbackMirror.Snapshot) {
        let error = LoopbackPreviewError(status)
        self.error = mirror.isActive || error == .engineNeedsUpdate ? error : nil
    }

    /// `about:blank`, which the gate's unload loads in place of a page.
    static func isEmptyDocument(_ url: URL) -> Bool {
        url.scheme?.lowercased() == "about"
    }

    private static func isMirrored(_ url: URL, in mirror: EngineLoopbackMirror.Snapshot, requireTunnel: Bool = true) -> Bool {
        if case .mirrored = status(of: url, in: mirror, requireTunnel: requireTunnel) { return true }
        return false
    }

    /// The mirror's status of a main frame at `url`, from a snapshot taken with another main
    /// frame: the ports it lists and listens on do not depend on which one is first.
    static func status(of url: URL, in mirror: EngineLoopbackMirror.Snapshot,
                       requireTunnel: Bool = true) -> EngineLoopbackMirror.MainFrameStatus {
        var snapshot = mirror
        snapshot.conditions.mainFrame = url
        let status = snapshot.mainFrameStatus
        if case .mirrored = status, requireTunnel, !mirror.conditions.tunnelsReady { return .waiting }
        return status
    }
}
