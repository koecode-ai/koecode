// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import CoreImage
import CoreImage.CIFilterBuiltins
import Foundation
import KoeWire
import Observation
import os

/// The engine's pairing window as `pairing.open` gives it.
nonisolated struct EnginePairingWindow: Equatable, Sendable {
    let relayState: RemoteState?
    let pin: String
    /// The `koecode://pair?…` link for the QR code.
    let link: String
    let expiresAt: Date

    /// The link and PIN belong to this window. A later listener shutdown
    /// withdraws the PIN even before a new pairing window is requested.
    func offersPIN(direct: LocalNetworkStatus?) -> Bool {
        guard !pin.isEmpty else { return false }
        guard let direct else { return true } // Not read yet: only the window says it.
        return direct.enabled && direct.tcp.state == .listening
    }

    init(_ result: PairingOpenResult) {
        relayState = result.relayState
        pin = result.pin
        link = result.link
        expiresAt = Date(timeIntervalSince1970: TimeInterval(result.expiresAt) / 1000)
    }
}

/// An error of the engine, as the sheet shows it: a localized title and, when the engine
/// gave one, its text.
nonisolated struct EnginePairingFailure: Equatable, Sendable {
    let title: String
    let message: String?

    init(title: String) {
        self.title = title
        message = nil
    }

    init(title: String, error: Error) {
        self.title = title
        if case EngineRPCError.engine(let rpcError) = error {
            message = rpcError.detail.map(EngineText.display) ?? rpcError.message
        } else {
            message = nil
        }
    }
}

/// «Vincular dispositivo» on the engine: the sheet asks the engine for a pairing
/// window (`pairing.open`), shows its PIN until it expires and closes by itself once a new
/// device appears in `device.list`. Closing the sheet without pairing sends one
/// `pairing.close`. Nothing here touches the app's `CertificateService`.
///
/// There is one model for the app, shared by every sheet: the engine has a single window, so
/// two sheets (the sidebar's and the settings') show the same PIN and the window closes when
/// the last one goes. The engine sends no event when a device pairs, so the model polls
/// `device.list` while a sheet is open.
@MainActor
@Observable
final class EnginePairingModel {
    enum Phase: Equatable {
        /// No sheet is open.
        case idle
        /// Asking the engine for a window.
        case opening
        /// The engine is not connected (or still starting): no PIN; the window is asked for
        /// again by itself once it connects.
        case noConnection
        case open(EnginePairingWindow)
        /// The window expired without a device: no PIN, and no new window until «Nuevo código».
        case expired
        /// `pairing.open` failed: no PIN, «Reintentar».
        case failed(EnginePairingFailure)
        /// A new device paired during this sheet's window: the sheet closes.
        case paired(deviceName: String)
    }

    private(set) var phase: Phase = .idle
    @ObservationIgnored private var relayTask: Task<Void, Never>?

    /// The open window, while the PIN is valid to show.
    var window: EnginePairingWindow? {
        if case .open(let window) = phase { return window }
        return nil
    }

    /// Whether «Nuevo código» (or «Reintentar») can ask for another window now.
    var canRenew: Bool {
        switch phase {
        case .open, .expired, .failed: return true
        case .idle, .opening, .noConnection, .paired: return false
        }
    }

    /// The QR code of the open window's `link`: «QR first, PIN as fallback», so the iPhone pairs pinning
    /// the engine's fingerprint.
    var qrCode: CGImage? {
        guard let link = window?.link else { return nil }
        if let qrCache, qrCache.link == link { return qrCache.image }
        let image = Self.qrCode(for: link)
        qrCache = image.map { (link, $0) }
        return image
    }

    @ObservationIgnored private let engine: @MainActor () async throws -> EngineClient
    @ObservationIgnored private let copyToPasteboard: @MainActor (String) -> Void
    @ObservationIgnored private var qrCache: (link: String, image: CGImage)?
    @ObservationIgnored private let now: @MainActor () -> Date
    @ObservationIgnored private let pollInterval: Duration
    @ObservationIgnored private let rpcTimeout: Duration = .seconds(10)

    /// How many sheets show the model now.
    @ObservationIgnored private var holders = 0
    /// Changes when the last sheet closes: work of a closed sheet sees it and stops.
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var client: EngineClient?
    /// The devices the engine had before this sheet's first window: a device not among them
    /// is one that paired during the sheet.
    @ObservationIgnored private var baseline: Set<String>?
    @ObservationIgnored private var openedAt: Date?
    /// The link of the window of this sheet that may be open in the engine (none after a device paired with it).
    @ObservationIgnored private var openLink: String?
    @ObservationIgnored private var openTask: Task<Void, Never>?
    @ObservationIgnored private var pollTask: Task<Void, Never>?
    @ObservationIgnored private var checking = false

    /// `engine` gives the connection (the app's: `EngineService.engine()`); `now` is the clock
    /// the expiry is measured with; `copyToPasteboard` is where «Copiar enlace» puts the link.
    init(engine: @escaping @MainActor () async throws -> EngineClient,
         now: @escaping @MainActor () -> Date = { Date() },
         pollInterval: Duration = .seconds(1),
         copyToPasteboard: @escaping @MainActor (String) -> Void = EnginePairingModel.copyToSystemPasteboard) {
        self.engine = engine
        self.now = now
        self.pollInterval = pollInterval
        self.copyToPasteboard = copyToPasteboard
    }

    /// «Copiar enlace»: the open window's `link`. Returns whether there was one to copy.
    @discardableResult
    func copyLink() -> Bool {
        guard let link = window?.link else { return false }
        copyToPasteboard(link)
        return true
    }

    static func copyToSystemPasteboard(_ text: String) {
        let pasteboard = NSPasteboard.general
        pasteboard.clearContents()
        pasteboard.setString(text, forType: .string)
    }

    /// A QR code of `text`, `scale` pixels per module, sharp for `.interpolation(.none)`.
    nonisolated static func qrCode(for text: String, scale: CGFloat = 8) -> CGImage? {
        let filter = CIFilter.qrCodeGenerator()
        filter.message = Data(text.utf8)
        filter.correctionLevel = "M"
        guard let symbol = filter.outputImage else { return nil }
        // Core Image includes one white module. Complete the four-module quiet
        // zone before scaling so it stays proportional for every QR version.
        let bounds = symbol.extent.insetBy(dx: -3, dy: -3)
        let output = symbol.composited(over: CIImage(color: .white))
            .cropped(to: bounds)
            .transformed(by: CGAffineTransform(scaleX: scale, y: scale))
        return CIContext().createCGImage(output, from: output.extent)
    }

    /// The time left before the window expires, at the model's clock; nil without a window.
    func remaining() -> TimeInterval? {
        window.map { max(0, $0.expiresAt.timeIntervalSince(now())) }
    }

    // MARK: The sheet

    /// A sheet appeared. The first one asks for a window; the others show the same.
    func begin() {
        holders += 1
        guard holders == 1 else { return }
        generation += 1
        phase = .opening
        openWindow()
        startPolling()
    }

    /// A sheet went away (Cancelar, the X, closing it, or after pairing). With the last one
    /// gone, a window of this sheet that may still be open gets one `pairing.close`.
    func end() {
        guard holders > 0 else { return }
        holders -= 1
        guard holders == 0 else { return }
        generation += 1
        relayTask?.cancel()
        pollTask?.cancel()
        pollTask = nil
        if let openLink, let client {
            closeWindow(openLink, on: client)
        }
        openLink = nil
        phase = .idle
        client = nil
        baseline = nil
        openedAt = nil
    }

    /// «Nuevo código» and «Reintentar»: another `pairing.open`, which replaces the engine's
    /// window (PIN and token).
    func renew() {
        guard holders > 0, canRenew else { return }
        phase = .opening
        openWindow()
    }

    /// One step of the poll: expiry, a new device, or the engine connecting again. The poll
    /// calls it every `pollInterval` while a sheet is open; the tests call it too.
    func tick() async {
        switch phase {
        case .noConnection:
            openWindow()
        case .open(let window):
            if now() >= window.expiresAt {
                phase = .expired
                return
            }
            await checkForNewDevice()
        case .idle, .opening, .expired, .failed, .paired:
            break
        }
    }

    // MARK: Engine

    private func openWindow() {
        guard openTask == nil else { return }
        let generation = generation
        openTask = Task { [weak self] in
            await self?.runOpen(generation)
            guard let self else { return }
            openTask = nil
            // A sheet reopened while the last one's window was on its way: ask again for it.
            if holders > 0, phase == .opening { openWindow() }
        }
    }

    private func runOpen(_ generation: Int) async {
        let client: EngineClient
        do {
            client = try await engine()
        } catch {
            if generation == self.generation { phase = .noConnection }
            return
        }
        do {
            if baseline == nil || self.client !== client {
                let devices = try await client.call(RPCMethods.DeviceList.self, .init(), timeout: rpcTimeout).devices
                guard generation == self.generation else { return }
                baseline = Set(devices.map(\.deviceID))
            }
            let result = try await client.call(RPCMethods.PairingOpen.self, .init(), timeout: rpcTimeout)
            guard generation == self.generation else {
                // The sheet closed while the engine opened the window: close it, unless another
                // sheet is already asking for one (its `pairing.open` replaces this window).
                if holders == 0 { closeWindow(result.link, on: client) }
                return
            }
            self.client = client
            openLink = result.link
            openedAt = now()
            phase = .open(EnginePairingWindow(result))
            relayTask?.cancel()
            if result.relayState == .starting {
                relayTask = Task { [weak self] in
                    await self?.followRelay(client, result, generation)
                }
            }
        } catch {
            guard generation == self.generation else { return }
            Logger.pairing.error("pairing.open on the engine failed: \(String(describing: error), privacy: .public)")
            phase = EngineDataStatus.isUnreachable(error)
                ? .noConnection
                : .failed(EnginePairingFailure(title: L10n.enginePairingFailedTitle, error: error))
        }
    }

    // Each refresh waits on the engine's relay notification. Keep device
    // detection independent so a PIN claim can finish during startup.
    private func followRelay(_ client: EngineClient, _ initial: PairingOpenResult, _ generation: Int) async {
        var result = initial
        while result.relayState == .starting, !Task.isCancelled {
            guard let next = try? await client.call(RPCMethods.PairingOpen.self,
                .init(refreshLink: result.link), timeout: rpcTimeout),
                self.generation == generation, window?.link == result.link else { return }
            result = next
            phase = .open(EnginePairingWindow(next))
        }
    }

    /// Closes the window of `link` alone: another client's may have replaced it.
    private func closeWindow(_ link: String, on client: EngineClient) {
        let timeout = rpcTimeout
        Task {
            do {
                _ = try await client.call(RPCMethods.PairingClose.self, .init(link: link), timeout: timeout)
            } catch {
                Logger.pairing.error("pairing.close on the engine failed: \(String(describing: error), privacy: .public)")
            }
        }
    }

    private func startPolling() {
        pollTask?.cancel()
        let interval = pollInterval
        pollTask = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: interval)
                guard !Task.isCancelled, let self else { return }
                await self.tick()
            }
        }
    }

    /// A device that is not in the baseline and paired after this window opened is this
    /// sheet's: the engine closed the window with it.
    private func checkForNewDevice() async {
        guard !checking, let client, let baseline, let openedAt else { return }
        checking = true
        defer { checking = false }
        let generation = generation
        guard let devices = try? await client.call(RPCMethods.DeviceList.self, .init(), timeout: rpcTimeout).devices,
              generation == self.generation, case .open = phase else { return }
        // A margin for the clocks of the engine and the app (the same Mac, but not the same read).
        let since = openedAt.addingTimeInterval(-2)
        guard let device = devices.first(where: {
            !baseline.contains($0.deviceID)
                && Date(timeIntervalSince1970: TimeInterval($0.pairedAt) / 1000) >= since
        }) else { return }
        openLink = nil
        phase = .paired(deviceName: device.name)
    }
}
