// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Network
import Observation
import Security
import os

/// A transport the pairing flow can judge: what the engine presented in TLS and which host
/// answered. `EngineTCPTransport` is one; the tests wrap it, or put a double in its place.
nonisolated protocol EnginePairingTransport: EngineTransport {
    /// The DER of the certificate the engine presented in the TLS handshake.
    var serverCertificateDER: Data? { get }
    /// The host that answered, once open.
    var connectedEndpoint: EngineTCPEndpoint? { get }
}

extension EngineTCPTransport: EnginePairingTransport {}

/// Why pairing failed, each with its own text.
nonisolated enum EnginePairingError: Error, Sendable, Equatable {
    /// `invalid_credentials` for a PIN: the flow stays connected and asks again.
    case wrongPin
    /// `pairing_closed`: no window open on the Mac (closed, expired, or 5 wrong PINs).
    case pairingClosed
    /// `rate_limited`: too many wrong attempts from this device.
    case rateLimited
    /// `engine_certificate` is not the certificate the engine presented in TLS: nothing saved.
    case certificateMismatch
    /// The PIN exchange did not verify the engine: its `Tb` is wrong, its share unusable, or
    /// `engine_certificate` is not the certificate seen in TLS. Someone in between answered;
    /// nothing saved, and the QR (whose `fp` pins the engine) is the way out.
    case verificationFailed
    /// Nobody answered at that address, the connection dropped mid-way, or its handshake did not
    /// finish in time.
    case unreachable
    /// The `auth_status` of the app's old server on a Mac (the old protocol).
    case macNeedsUpdate
    /// No common protocol line with the engine.
    case updateRequired
    /// No device identity to present (none in the keychain and none could be made).
    case identity
    /// The identity the paired engines know is gone from the keychain, and none is made in its place.
    case identityLost
    /// The engine answered something unreadable, or another error.
    case failed
    /// Paired and saved, but the connection with the pinned certificate did not come up; the
    /// app's own connection keeps retrying.
    case reconnectFailed
    /// A text that is not a usable `koecode://pair` link.
    case invalidLink
    /// The engine that answered is not the link's: its SPKI is not `fp` (the token is not sent).
    case linkMismatch
    /// A link refused with `invalid_credentials` or `pairing_closed`: its token was already
    /// used, or its window is gone.
    case linkUsed
    /// The engine is the one this app runs next to (the Mac's own): it is not paired as another.
    case ownEngine
    /// Without Pro the app shows one engine and pairs no other (`MacRegistry.allowsPairing`); refused
    /// before anything is sent.
    case severalEnginesArePro

    var message: String {
        switch self {
        case .wrongPin: return L10n.incorrectPin
        case .pairingClosed: return L10n.pairingErrorClosed
        case .rateLimited: return L10n.pairingErrorRateLimited
        case .certificateMismatch: return L10n.pairingErrorCertificateMismatch
        case .verificationFailed: return L10n.pairingErrorVerificationFailed
        case .unreachable: return L10n.pairingErrorUnreachable
        case .macNeedsUpdate: return L10n.hostStatusMacNeedsUpdate
        case .updateRequired: return L10n.hostStatusUpdateKoecode
        case .identity: return L10n.pairingCertificateError
        case .identityLost: return L10n.pairingErrorIdentityLost
        case .failed: return L10n.pairingErrorFailed
        case .reconnectFailed: return L10n.pairingErrorReconnectFailed
        case .invalidLink: return L10n.pairingErrorInvalidLink
        case .linkMismatch: return L10n.pairingErrorLinkMismatch
        case .linkUsed: return L10n.pairingErrorLinkUsed
        case .ownEngine: return L10n.pairingErrorOwnEngine
        #if os(macOS)
        case .severalEnginesArePro: return L10n.pairingErrorSeveralEnginesProMac
        #else
        case .severalEnginesArePro: return L10n.engineMobileLimit
        #endif
        }
    }
}

/// Pairs this iPhone or iPad with a host's engine over KoeWire (the model
/// is the engine's own client, engine/internal/client/pair.go):
///
/// 1. the TCP transport in pairing mode, presenting the device identity, up to `welcome`
///    (unauthenticated, or authenticated when the engine already trusts this device);
/// 2. the PIN exchange (protocol/schema/koewire `pairing.pin_exchange` and
///    `pairing.pin_confirm`): CPace bound to the two certificates of this TLS connection, so
///    the PIN never travels and someone in between gets one online guess and nothing to try
///    offline; a wrong PIN leaves the connection up for another try;
/// 3. the engine's confirmation `Tb` must verify and `engine_certificate` must be the
///    certificate the engine presented in TLS, or nothing is saved;
/// 4. the pin (that DER) and the `MacRegistry` entry are saved — a known Mac (same certificate
///    or same local host) keeps its entry — and a new connection pinning it must end in
///    `welcome.authenticated`.
///
/// With a `koecode://pair` link (a scanned QR, a pasted link or a URL the app opened) the
/// link's hosts are tried in order, the engine that answers must present the certificate whose
/// SPKI is the link's `fp` before the one-time token goes out, and the claim carries the token
/// instead of a PIN (pairlink's `PairLink`).
///
/// Used by `OnboardingView` and `AddMacPairingView`; everything it needs is injected, so the
/// Mac's tests drive it against an engine of the harness.
@MainActor @Observable
final class EnginePairingFlow {
    enum Phase: Equatable {
        case idle
        case connecting
        /// Connected; waiting for the PIN (`pinError` says why it is asked again).
        case awaitingPin
        case verifying
        /// Saved; connecting again with the pinned certificate.
        case finishing
        case success
        case failed(EnginePairingError)
    }

    /// The engine this app runs next to, as far as it is known: pairing with it is refused.
    nonisolated struct OwnEngine: Sendable, Equatable {
        /// Its `engine_id`, once its `welcome` came.
        var engineId: String?
        /// The SHA-256 of its certificate's SPKI in hex, as a link's `fp`.
        var spkiFingerprints: Set<String> = []

        func matches(engineId other: String?) -> Bool {
            guard let engineId, !engineId.isEmpty, let other else { return false }
            return engineId == other
        }

        func matches(certificateDER: Data?) -> Bool {
            guard let fingerprint = certificateDER.flatMap(PairingLink.spkiFingerprint(ofCertificateDER:)) else { return false }
            return spkiFingerprints.contains(fingerprint)
        }
    }

    nonisolated struct Environment {
        /// The device identity, the same for every Mac (made the first time).
        var identity: @MainActor () throws -> EngineDeviceIdentity
        /// Another identity in place of one lost, which the user agreed to.
        var replaceIdentity: @MainActor () throws -> Void = {}
        /// `device_name` of `pairing.pin_exchange` and `pairing.claim`.
        var deviceName: String
        /// `hello.client` and the pairing calls' `client`: the iPhone's or the iPad's.
        var client: ClientInfo
        /// A transport to one endpoint, with that trust.
        var makeTransport: @Sendable (_ endpoint: EngineTCPEndpoint, _ identity: EngineDeviceIdentity,
                                      _ trust: EngineServerTrust) -> any EnginePairingTransport
        /// Turns a Bonjour service into a host and port.
        var resolveService: @Sendable (NWEndpoint) async throws -> EngineTCPEndpoint
        var timing: EngineClientConfiguration.Timing
        var claimTimeout: Duration = .seconds(15)
        /// The tunnel to a link's Tailcat address (`tc`) with this device's node key for that
        /// engine; nil where the app has no Tailcat client (the Mac).
        var makeTunnel: (@Sendable (_ address: String, _ nodePrivateKey: Data) -> (any EngineTunnel)?)?
        /// The engine of this machine, never paired as a remote one; nil where there is none
        /// (the iPhone and iPad).
        var ownEngine: (@MainActor () -> OwnEngine)?

        init(identity: @escaping @MainActor () throws -> EngineDeviceIdentity, deviceName: String, client: ClientInfo,
             makeTransport: @escaping @Sendable (EngineTCPEndpoint, EngineDeviceIdentity,
                                                 EngineServerTrust) -> any EnginePairingTransport = EnginePairingFlow.tcpTransport,
             resolveService: @escaping @Sendable (NWEndpoint) async throws -> EngineTCPEndpoint = EngineBonjourResolver.resolve,
             timing: EngineClientConfiguration.Timing = EnginePairingFlow.defaultTiming) {
            self.identity = identity
            self.deviceName = deviceName
            self.client = client
            self.makeTransport = makeTransport
            self.resolveService = resolveService
            self.timing = timing
        }
    }

    nonisolated static var defaultTiming: EngineClientConfiguration.Timing {
        var timing = EngineClientConfiguration.Timing()
        timing.handshakeTimeout = .seconds(8)
        return timing
    }

    nonisolated static let tcpTransport: @Sendable (EngineTCPEndpoint, EngineDeviceIdentity,
                                                    EngineServerTrust) -> any EnginePairingTransport = {
        EngineTCPTransport(primary: $0, identity: $1, trust: $2)
    }

    private(set) var phase: Phase = .idle
    /// The short fingerprint of the certificate the engine presented, for the user to compare
    /// with the one the engine shows; nil until connected.
    private(set) var presentedFingerprint: String?
    /// Why the PIN is asked again (a wrong one); nil the first time.
    private(set) var pinError: EnginePairingError?
    /// The Mac being paired, as the screen names it (Bonjour or the host typed).
    private(set) var targetName = ""
    /// The entry saved by the last pairing.
    private(set) var pairedMac: PairedMac?
    /// The authenticated `welcome` of the connection pinning the new certificate.
    @ObservationIgnored private(set) var pairedWelcome: Welcome?
    /// A `koecode://pair` URL the app was asked to open, waiting for a pairing screen to show
    /// it for the user to confirm. `cancel()` leaves it: the screen that opens cancels first.
    private(set) var offeredLinkText: String?
    /// A readable link (scanned, pasted or offered) waiting on a pairing screen for the user to
    /// confirm it. `cancel()` leaves it too; `cancelPendingLink()` drops it.
    private(set) var pendingLinkText: String?
    /// Pairing with a link: no PIN is asked for. Only `start(link:)` sets it; every other
    /// start, a text that is not a link included, clears it.
    private(set) var pairingByLink = false
    /// Pairing screens on show, so the app does not open another one for an offered link.
    @ObservationIgnored var visibleScreens = 0
    /// Told when an entry and its pin are saved: the app reconnects a Mac paired again (a new
    /// pin) that it was already connecting to.
    @ObservationIgnored var onSaved: (@MainActor (PairedMac) -> Void)?

    @ObservationIgnored private let environment: Environment
    @ObservationIgnored private let macRegistry: MacRegistry
    @ObservationIgnored private let pins: CertificateService

    /// Bumped by each start and by `cancel()`: work of an older attempt finds it changed.
    @ObservationIgnored private var generation = 0
    @ObservationIgnored private var client: EngineClient?
    @ObservationIgnored private var transports = EnginePairingTransports()
    @ObservationIgnored private var identity: EngineDeviceIdentity?
    @ObservationIgnored private var info: EngineConnectionInfo?
    /// The host typed (or the link's host that answered), or nil for Bonjour, where the
    /// engine's own host name is kept.
    @ObservationIgnored private var typedHost: String?
    /// The link being paired: its name and its Tailscale host go into the entry.
    @ObservationIgnored private var link: PairingLink?
    /// The entry being paired again: it is the one updated, with its hosts and port.
    @ObservationIgnored private var repairingMacId: UUID?
    /// The link's tunnel while pairing (and reconnecting) through it; closed when it ends.
    @ObservationIgnored private var tunnel: (any EngineTunnel)?
    /// The id whose node key the link's tunnel uses: the known entry of the link's engine, or
    /// a new one the entry takes when it is saved. A new one that is never saved leaves no key.
    @ObservationIgnored private var tunnelMacId: UUID?
    @ObservationIgnored private var task: Task<Void, Never>?

    init(environment: Environment, macRegistry: MacRegistry, pins: CertificateService) {
        self.environment = environment
        self.macRegistry = macRegistry
        self.pins = pins
    }

    // MARK: Starting

    /// An engine from the Bonjour list.
    func start(service: MacBrowser.DiscoveredService) {
        start(serviceNamed: service.name, endpoint: service.endpoint)
    }

    /// A Bonjour service, resolved to a host and port first.
    func start(serviceNamed name: String, endpoint: NWEndpoint) {
        guard begin(name: name) else { return }
        let generation = generation
        let resolve = environment.resolveService
        task = Task { [weak self] in
            let resolved: EngineTCPEndpoint
            do {
                resolved = try await resolve(endpoint)
            } catch {
                guard let self, self.generation == generation else { return }
                Logger.pairing.error("Bonjour service not resolved")
                self.fail(.unreachable)
                return
            }
            await self?.open(resolved, typedHost: nil, generation: generation)
        }
    }

    /// A host typed by hand.
    func start(host: String, port: UInt16 = PairingLink.defaultPort) {
        start(host: host, port: port, repairing: nil)
    }

    private func start(host: String, port: UInt16, repairing: UUID?) {
        let host = host.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !host.isEmpty, begin(name: host, repairing: repairing) else { return }
        repairingMacId = repairing
        let generation = generation
        task = Task { [weak self] in
            await self?.open(EngineTCPEndpoint(host: host, port: port), typedHost: host, generation: generation)
        }
    }

    /// Pairs a saved Mac again (it no longer takes this pairing): the PIN flow towards
    /// one of its hosts, and the pairing updates that entry, keeping its `id`, hosts and port.
    func start(repairing mac: PairedMac, host: String, port: UInt16? = nil) {
        let saved = mac.routes.snapshot.first { $0.host == host }
        start(host: host, port: port ?? saved?.port ?? mac.port, repairing: mac.id)
    }

    /// `start(repairing:host:)`, waiting until the PIN is asked for or the connection failed.
    func connect(repairing mac: PairedMac, host: String) async {
        start(repairing: mac, host: host)
        await task?.value
    }

    /// `start(host:port:)`, waiting until the PIN is asked for or the connection failed.
    func connect(host: String, port: UInt16 = PairingLink.defaultPort) async {
        start(host: host, port: port)
        await task?.value
    }

    /// Keeps a link the app was asked to open for a pairing screen to confirm.
    func offer(linkText: String) {
        offeredLinkText = linkText
    }

    /// The offered link, once: the screen that shows it takes it.
    func takeOfferedLink() -> String? {
        defer { offeredLinkText = nil }
        return offeredLinkText
    }

    /// `pendingLinkText` read as a link.
    var pendingLink: PairingLink? {
        pendingLinkText.flatMap { try? PairingLink(parsing: $0) }
    }

    /// A scanned, pasted or opened link: a readable one waits for confirmation; any other text
    /// goes to `start(linkText:)`, whose reader says why it is not a link.
    func offerLink(_ text: String) {
        guard (try? PairingLink(parsing: text)) != nil else {
            start(linkText: text)
            return
        }
        pendingLinkText = text
    }

    /// Pairs with the link the user confirmed.
    func pairWithLink(repairing: UUID? = nil) {
        guard let text = pendingLinkText else { return }
        pendingLinkText = nil
        start(linkText: text, repairing: repairing)
    }

    func cancelPendingLink() {
        pendingLinkText = nil
    }

    /// A scanned QR, a pasted link or a URL the app opened: all of them come in here, read by
    /// `PairingLink(parsing:)`.
    func start(linkText: String, repairing: UUID? = nil) {
        do {
            start(link: try PairingLink(parsing: linkText), repairing: repairing)
        } catch {
            Logger.pairing.error("Not a pairing link")
            guard begin(name: "") else { return }
            fail(.invalidLink)
        }
    }

    /// A link already read: connects to its hosts in order and claims with its token.
    func start(link: PairingLink, repairing: UUID? = nil) {
        guard begin(name: link.name ?? link.hosts.first ?? "", repairing: repairing) else { return }
        repairingMacId = repairing
        self.link = link
        pairingByLink = true
        let generation = generation
        task = Task { [weak self] in
            await self?.pairLink(link, generation: generation)
        }
    }

    /// `start(linkText:)`, waiting until it is paired or failed.
    func pair(linkText: String) async {
        start(linkText: linkText)
        await task?.value
    }

    /// Runs the PIN exchange; a wrong PIN asks again on the same connection.
    func submitPin(_ pin: String) {
        guard phase == .awaitingPin, EngineCPace.isPin(pin) else { return }
        let generation = generation
        task = Task { [weak self] in
            await self?.exchangePin(pin, generation: generation)
        }
    }

    /// `submitPin`, waiting until it is settled (asked again, paired or failed).
    func pair(pin: String) async {
        submitPin(pin)
        await task?.value
    }

    /// Closes the pairing connection; nothing half-saved is left (nothing is saved before the
    /// engine has answered and been verified). A PIN exchange under way lives in its task,
    /// which finds `generation` changed and drops it.
    func cancel() {
        generation += 1
        task?.cancel()
        task = nil
        dropClient()
        closeTunnel()
        identity = nil
        info = nil
        typedHost = nil
        link = nil
        pairingByLink = false
        repairingMacId = nil
        targetName = ""
        pinError = nil
        presentedFingerprint = nil
        pairedMac = nil
        pairedWelcome = nil
        phase = .idle
    }

    /// A new attempt, or the refusal of a pairing the lock on several engines does not allow: then
    /// it fails at once, nothing is dialled, and the caller stops.
    @discardableResult
    private func begin(name: String, repairing: UUID? = nil) -> Bool {
        cancel()
        targetName = name
        guard allowsPairing(repairing: repairing) else {
            Logger.pairing.info("Pairing refused: several engines at once need Pro")
            fail(.severalEnginesArePro)
            return false
        }
        phase = .connecting
        return true
    }

    /// Whether a pairing may begin now: with Pro always; without it only the first engine of a phone
    /// or the shown engine again. The screens ask it to show the refusal before the form.
    func allowsPairing(repairing: UUID? = nil) -> Bool {
        macRegistry.allowsPairing(repairing: repairing)
    }

    /// Saving the first engine changes the limit while its connection is still finishing.
    func showsEngineLimit(repairing: UUID? = nil) -> Bool {
        pairedMac == nil && !allowsPairing(repairing: repairing)
    }

    // MARK: Connection

    private func open(_ endpoint: EngineTCPEndpoint, typedHost: String?, generation: Int) async {
        guard self.generation == generation, loadIdentity() else { return }
        self.typedHost = typedHost
        switch await connectForPairing(endpoint, generation: generation) {
        case .connected:
            phase = .awaitingPin
        case .failed(let error):
            fail(error)
        case .superseded:
            return
        }
    }

    /// pairlink's `PairLink` in the dial order of every connection (`EngineDialTransport`): the
    /// link's hosts in order, and its Tailcat address in parallel when
    /// they have not answered in a moment. A connection is kept only when the engine presented
    /// the certificate whose SPKI is the link's `fp`; another engine's is closed before anything
    /// is sent, and when no way reaches the link's engine the token never goes out. The one
    /// connection kept sends the only `pairing.claim`.
    private func pairLink(_ link: PairingLink, generation: Int) async {
        guard self.generation == generation else { return }
        if let own = environment.ownEngine?(), own.spkiFingerprints.contains(link.fingerprint) {
            Logger.pairing.error("The link is the link of this machine's own engine")
            return fail(.ownEngine)
        }
        guard loadIdentity(), let identity else { return }
        let tunnel = makeTunnel(for: link)
        self.tunnel = tunnel
        let endpoints = EngineRoutes(source: .link(link.endpoints)).snapshot
        guard !endpoints.isEmpty || tunnel != nil else { return fail(.unreachable) }
        let knownID = pins.trustedDevices.first { link.matches(certificateDER: $0.certificateDER) }?.id
        if let repairingMacId, let knownID, knownID != repairingMacId { return fail(.linkMismatch) }
        let expected = macRegistry.macs.first { $0.id == (repairingMacId ?? knownID) }?.engineId
        let factory = dialFactory(endpoints: endpoints, tunnel: tunnel, identity: identity,
                                  trust: .fingerprint(link.fingerprint), expectedID: expected,
                                  accepts: { $0.map(link.matches(certificateDER:)) ?? false })
        switch await connectForPairing(description: "the link", factory: factory, timing: environment.timing,
                                       generation: generation) {
        case .superseded:
            return
        case .failed(let error):
            return fail(error)
        case .connected:
            // Checked by the dial transport already; checked again here, right before the token.
            guard let presented = transports.latest?.serverCertificateDER, link.matches(certificateDER: presented) else {
                Logger.pairing.error("The engine that answered is not the engine of the link")
                return fail(.linkMismatch)
            }
            guard let dial = transports.latest as? EngineDialTransport, dial.takeClaim() else {
                return fail(.unreachable)
            }
            guard macRegistry.reserveClaim(token: link.token) else { return fail(.linkUsed) }
            await claim(.init(token: link.token, deviceName: environment.deviceName, client: environment.client),
                        generation: generation)
        }
    }

    /// Each attempt as an `EngineDialTransport` over `endpoints` (in order, as every connection
    /// tries its hosts) and `tunnel`, with the same identity and trust on every way.
    private func dialFactory(endpoints: [EngineTCPEndpoint], tunnel: (any EngineTunnel)?,
                             identity: EngineDeviceIdentity, trust: EngineServerTrust,
                             expectedID: String? = nil,
                             accepts: (@Sendable (Data?) -> Bool)? = nil) -> @Sendable () -> any EnginePairingTransport {
        let make = environment.makeTransport
        return {
            EngineDialTransport(direct: endpoints, tunnel: tunnel, expectedID: expectedID, accepts: accepts) {
                make($0, identity, trust)
            }
        }
    }

    /// The user agreed to another identity in place of the lost one: the engines already paired do not know it, and are
    /// paired again one by one. The pairing that needed it can be tried again.
    func replaceLostIdentity() {
        guard phase == .failed(.identityLost) else { return }
        do {
            try environment.replaceIdentity()
            cancel()
        } catch {
            Logger.pairing.error("No other identity: \(error, privacy: .public)")
            fail(.identity)
        }
    }

    private func loadIdentity() -> Bool {
        do {
            identity = try environment.identity()
            return true
        } catch {
            Logger.pairing.error("No device identity: \(error, privacy: .public)")
            if case CertificateError.identityLost = error { fail(.identityLost) } else { fail(.identity) }
            return false
        }
    }

    private enum PairingConnection {
        case connected
        case failed(EnginePairingError)
        /// A newer attempt or `cancel()` took over.
        case superseded
    }

    /// A connection in pairing mode up to `welcome`; it stays as `client`, its transport in
    /// `transports`, when it came up.
    private func connectForPairing(_ endpoint: EngineTCPEndpoint, generation: Int) async -> PairingConnection {
        guard let identity else { return .failed(.identity) }
        let make = environment.makeTransport
        return await connectForPairing(description: endpoint.description, factory: { make(endpoint, identity, .pairing) },
                                       timing: environment.timing, generation: generation)
    }

    private func connectForPairing(description: String, factory: @escaping @Sendable () -> any EnginePairingTransport,
                                   timing: EngineClientConfiguration.Timing, generation: Int) async -> PairingConnection {
        dropClient()
        transports = EnginePairingTransports()
        let client = makeClient(factory: factory, timing: timing, record: transports)
        self.client = client
        let state = await client.connect()
        guard self.generation == generation else {
            await client.disconnect()
            return .superseded
        }
        var connected: EngineConnectionInfo?
        if case .unauthenticated(let info) = state { connected = info }
        // The engine already trusts this device: the pairing calls are allowed then too, so
        // the PIN or the link still makes the entry.
        if case .connected(let info) = state { connected = info }
        if let info = connected {
            let presented = transports.latest?.serverCertificateDER
            if let own = environment.ownEngine?(),
               own.matches(engineId: info.engineID) || own.matches(certificateDER: presented) {
                Logger.pairing.error("Pairing connection to \(description, privacy: .public): this machine's own engine")
                if self.client === client { self.client = nil }
                await client.disconnect()
                return .failed(.ownEngine)
            }
            self.info = info
            presentedFingerprint = presented.flatMap(PairingLink.spkiFingerprint(ofCertificateDER:))
                .map(PairingLink.shortFingerprint(hex:))
            return .connected
        }
        // Before the next host, so the core does not retry this one meanwhile.
        if self.client === client { self.client = nil }
        await client.disconnect()
        switch state {
        case .incompatible, .closed(code: .protocolIncompatible, _):
            return .failed(.updateRequired)
        case .disconnected(.legacyHost):
            return .failed(.macNeedsUpdate)
        case .disconnected(.transport(.serverCertificateRejected)):
            // Only a link's check refuses certificates while pairing: no way reached its engine.
            Logger.pairing.error("Pairing connection to \(description, privacy: .public): not the engine of the link")
            return .failed(.linkMismatch)
        default:
            Logger.pairing.error("Pairing connection to \(description, privacy: .public) failed")
            return .failed(.unreachable)
        }
    }

    /// The link's claim: `pairing.claim` with its token.
    private func claim(_ params: PairingClaimParams, generation: Int) async {
        guard self.generation == generation, let client else { return }
        phase = .verifying
        let result: PairingClaimResult
        do {
            result = try await client.call(RPCMethods.PairingClaim.self, params, timeout: environment.claimTimeout)
        } catch {
            guard self.generation == generation else { return }
            return refused(error, method: RPCMethods.PairingClaim.name, byLink: true)
        }
        guard self.generation == generation else { return }
        // The engine closes the pairing connection after a claim; its core must not retry.
        let presented = transports.latest?.serverCertificateDER
        let answered = transports.latest?.connectedEndpoint
        dropClient()
        guard let presented, presented == result.engineCertificate, info?.engineID == result.engine.engineID else {
            Logger.pairing.error("engine_certificate is not the certificate presented in TLS")
            return fail(.certificateMismatch)
        }
        await paired(result, endpoint: answered, generation: generation)
    }

    /// The PIN's exchange: `pairing.pin_exchange` with Ya, `pairing.pin_confirm` with Ta, and
    /// the engine's Tb checked before anything is saved. The exchange's secrets live only in
    /// this call; a newer attempt or `cancel()` (a changed `generation`) abandons them.
    private func exchangePin(_ pin: String, generation: Int) async {
        guard self.generation == generation, let client else { return }
        guard let clientCertificate = identity?.certificateDER else { return fail(.identity) }
        guard let presented = transports.latest?.serverCertificateDER else {
            Logger.pairing.error("No server certificate seen in TLS for the PIN exchange")
            return fail(.verificationFailed)
        }
        var exchange: EngineCPaceInitiator
        do {
            exchange = try EngineCPaceInitiator(pin: pin, serverCertificate: presented, clientCertificate: clientCertificate)
        } catch {
            Logger.pairing.error("PIN exchange not started")
            return fail(.failed)
        }
        phase = .verifying
        let engineShare: PairingPinExchangeResult
        do {
            engineShare = try await client.call(
                RPCMethods.PairingPinExchange.self,
                .init(sid: exchange.sid, share: exchange.share, deviceName: environment.deviceName, client: environment.client),
                timeout: environment.claimTimeout)
        } catch {
            guard self.generation == generation else { return }
            return refused(error, method: RPCMethods.PairingPinExchange.name, byLink: false)
        }
        guard self.generation == generation else { return }
        let clientConfirmation: Data
        do {
            clientConfirmation = try exchange.confirm(engineShare: engineShare.share)
        } catch {
            Logger.pairing.error("The engine's PIN share is unusable")
            return fail(.verificationFailed)
        }
        let result: PairingPinConfirmResult
        do {
            result = try await client.call(RPCMethods.PairingPinConfirm.self, .init(confirmation: clientConfirmation),
                                           timeout: environment.claimTimeout)
        } catch {
            guard self.generation == generation else { return }
            return refused(error, method: RPCMethods.PairingPinConfirm.name, byLink: false)
        }
        guard self.generation == generation else { return }
        // The engine closes the pairing connection after a confirmation; its core must not retry.
        let answered = transports.latest?.connectedEndpoint
        dropClient()
        do {
            try exchange.verify(engineConfirmation: result.confirmation)
        } catch {
            Logger.pairing.error("The engine's PIN confirmation does not verify")
            return fail(.verificationFailed)
        }
        guard presented == result.engineCertificate else {
            Logger.pairing.error("engine_certificate is not the certificate presented in TLS")
            return fail(.verificationFailed)
        }
        await paired(PairingClaimResult(deviceID: result.deviceID, engineCertificate: result.engineCertificate,
                                        engine: result.engine),
                     endpoint: answered, generation: generation)
    }

    /// The engine answered and was checked: save the entry and its pin, then reconnect.
    private func paired(_ result: PairingClaimResult, endpoint: EngineTCPEndpoint?, generation: Int) async {
        if let own = environment.ownEngine?(),
           own.matches(engineId: result.engine.engineID) || own.matches(certificateDER: result.engineCertificate) {
            Logger.pairing.error("The engine that answered is this machine's own engine: nothing saved")
            return fail(.ownEngine)
        }
        guard let mac = save(result, endpoint: endpoint) else { return fail(.failed) }
        pairedMac = mac
        onSaved?(mac)
        await finish(mac, certificate: result.engineCertificate, endpoint: endpoint, generation: generation)
    }

    private func refused(_ error: Error, method: String, byLink: Bool) {
        guard case EngineRPCError.engine(let rpcError) = error else {
            Logger.pairing.error("\(method, privacy: .public) failed")
            return fail(.unreachable)
        }
        Logger.pairing.info("\(method, privacy: .public) refused: \(rpcError.code.description, privacy: .public)")
        switch rpcError.code {
        case .invalidCredentials where byLink, .pairingClosed where byLink:
            // A link's token is good for its window only: claimed (which closes the window),
            // expired, or a newer window open on the Mac.
            fail(.linkUsed)
        case .invalidCredentials:
            pinError = .wrongPin
            phase = .awaitingPin
        case .pairingClosed:
            fail(.pairingClosed)
        case .rateLimited:
            fail(.rateLimited)
        default:
            fail(.failed)
        }
    }

    /// The pin and the entry, both or none. An engine already known by its certificate or its id keeps its
    /// entry, with what the user edited (`remoteHost`, port); so does the entry the user repairs. The
    /// address says nothing: another engine may answer at the same host.
    private func save(_ result: PairingClaimResult, endpoint: EngineTCPEndpoint?) -> PairedMac? {
        guard let deviceId = EngineID.app(result.deviceID), let identity, identity.certificateDER != nil else {
            Logger.pairing.error("The engine answered an unreadable device_id")
            return nil
        }
        let engineName = result.engine.engineName.isEmpty ? targetName : result.engine.engineName
        let name = link?.name ?? engineName
        let engineHost = info?.authStatus.hostname.flatMap { $0.isEmpty ? nil : $0 }
        let localHost = typedHost ?? engineHost ?? endpoint?.host ?? ""
        let port = link?.port ?? endpoint?.port ?? PairingLink.defaultPort
        let hosts = link?.endpoints ?? [EngineTCPEndpoint(host: localHost, port: port)]
        let certificate = result.engineCertificate
        let previousPins: [CertificateService.TrustedDevice]
        do { previousPins = try pins.readTrustedDevices() } catch {
            Logger.pairing.error("The certificates of the paired engines cannot be read")
            return nil
        }
        let engineId = result.engine.engineID
        let entries = Set(macRegistry.macs.map(\.id))
        let known = pins.verifyTrustedCertificate(certificate).flatMap { entries.contains($0.id) ? $0.id : nil }
            ?? macRegistry.macs.first { !engineId.isEmpty && $0.engineId == engineId }?.id
        let repairing = known == nil || known == repairingMacId ? repairingMacId.flatMap { entries.contains($0) ? $0 : nil } : nil
        let macId = known ?? repairing ?? tunnelMacId ?? UUID()
        guard SecCertificateCreateWithData(nil, certificate as CFData) != nil,
              PairingLink.spkiFingerprint(ofCertificateDER: certificate) != nil else { return nil }
        var mac = macRegistry.macs.first(where: { $0.id == macId })
            ?? PairedMac(id: macId, name: name, routes: EngineRoutes(source: .link(hosts)), port: port,
                         deviceId: deviceId, addedAt: Date())
        mac.name = name
        mac.deviceId = deviceId
        mac.engineId = engineId
        if let link {
            mac.port = link.port
            mac.routes = EngineRoutes(source: .link(hosts), additional: mac.routes.additional)
        } else if repairing == nil, case .legacy(_, let candidate) = mac.routes.source {
            mac.routes.source = .legacy(rows: hosts + [candidate].compactMap { $0 }, candidate: candidate)
        } else if repairing == nil {
            mac.routes.source = .link(hosts)
        }
        // The pin first: alone it is never read, while an entry without one could not connect.
        do {
            try pins.addTrustedDevice(id: macId, name: name, certificateDER: certificate)
        } catch {
            Logger.pairing.error("Error saving the engine certificate")
            return nil
        }
        guard macRegistry.add(mac) else {
            do { try pins.setTrustedDevices(previousPins) } catch {
                Logger.pairing.error("The certificate of an engine that was not saved stays")
            }
            return nil
        }
        // The link's Tailcat address replaces the one kept, whichever way the pairing went (the
        // LAN or Tailcat), so the engine can be reached from outside afterwards. A link without
        // one leaves the kept address alone: `remote.tailcat` settles it on the next connection.
        // The node key, if any, stays: the engine already knows it.
        if let tailcat = link?.tailcat {
            macRegistry.tailcatCredentials.setAddress(tailcat, for: mac.id)
        }
        // The first Mac becomes the active one; another one does not take the selection.
        if macRegistry.activeMacId == nil { macRegistry.activeMacId = mac.id }
        Logger.pairing.info("Pairing succeeded")
        return mac
    }

    /// Connects again pinning the engine's certificate: paired once `welcome` is authenticated.
    private func finish(_ mac: PairedMac, certificate: Data, endpoint: EngineTCPEndpoint?, generation: Int) async {
        guard let identity else { return fail(.failed) }
        phase = .finishing
        let target = endpoint ?? EngineTCPEndpoint(host: mac.localHost, port: mac.port)
        let make = environment.makeTransport
        let factory: @Sendable () -> any EnginePairingTransport
        if link != nil {
            let endpoints = mac.routes.snapshot
            factory = dialFactory(endpoints: endpoints, tunnel: tunnel, identity: identity, trust: .pinned(certificate), expectedID: mac.engineId)
        } else {
            factory = { make(target, identity, .pinned(certificate)) }
        }
        let client = makeClient(factory: factory, timing: environment.timing, record: EnginePairingTransports())
        self.client = client
        let state = await client.connect()
        await client.disconnect()
        guard self.generation == generation else { return }
        if self.client === client { self.client = nil }
        closeTunnel()
        if case .connected(let info) = state, info.authenticated {
            pairedWelcome = info.welcome
            macRegistry.touchConnected(id: mac.id)
            pairedMac = macRegistry.macs.first { $0.id == mac.id } ?? mac
            phase = .success
        } else {
            Logger.pairing.error("Paired, but the pinned connection failed")
            fail(.reconnectFailed)
        }
    }

    private func makeClient(factory: @escaping @Sendable () -> any EnginePairingTransport,
                            timing: EngineClientConfiguration.Timing, record: EnginePairingTransports) -> EngineClient {
        var configuration = EngineClientConfiguration(
            transportFactory: {
                let transport = factory()
                record.latest = transport
                return transport
            },
            client: environment.client,
            timing: timing)
        configuration.automaticRetry = false
        return EngineClient(configuration: configuration)
    }

    private func dropClient() {
        guard let client else { return }
        self.client = nil
        Task { await client.disconnect() }
    }

    private func fail(_ error: EnginePairingError) {
        dropClient()
        closeTunnel()
        phase = .failed(error)
    }

    /// Closes the link's tunnel, and drops the node key made for an entry never saved.
    private func closeTunnel() {
        if let tunnel {
            self.tunnel = nil
            Task { await tunnel.close() }
        }
        if let id = tunnelMacId {
            tunnelMacId = nil
            if !macRegistry.macs.contains(where: { $0.id == id }) {
                macRegistry.tailcatCredentials.removeAll(for: id)
            }
        }
    }

    /// The tunnel to the link's Tailcat address, with the node key of the entry the link's
    /// engine has (or will have): one key per engine, the same the engine learns afterwards.
    private func makeTunnel(for link: PairingLink) -> (any EngineTunnel)? {
        guard let address = link.tailcat, let makeTunnel = environment.makeTunnel else { return nil }
        let known = pins.trustedDevices.first { device in
            link.matches(certificateDER: device.certificateDER) && macRegistry.macs.contains { $0.id == device.id }
        }?.id
        let id = repairingMacId ?? known ?? UUID()
        tunnelMacId = id
        guard let key = macRegistry.tailcatCredentials.nodePrivateKey(for: id) else {
            Logger.pairing.error("No Tailcat node key: pairing by the link's hosts only")
            return nil
        }
        return makeTunnel(address, key)
    }
}

/// The last transport a pairing core made, read after an rpc from the main actor.
nonisolated final class EnginePairingTransports: @unchecked Sendable {
    private let lock = NSLock()
    private var _latest: (any EnginePairingTransport)?

    var latest: (any EnginePairingTransport)? {
        get { lock.withLock { _latest } }
        set { lock.withLock { _latest = newValue } }
    }
}

/// A Bonjour service as a host and port: a plain TCP connection to it, whose remote end is the
/// address. IPv4, so the address makes a URL (a link-local IPv6 one needs its interface).
nonisolated enum EngineBonjourResolver {
    static func resolve(_ endpoint: NWEndpoint) async throws -> EngineTCPEndpoint {
        let parameters = NWParameters.tcp
        if let ip = parameters.defaultProtocolStack.internetProtocol as? NWProtocolIP.Options {
            ip.version = .v4
        }
        let connection = NWConnection(to: endpoint, using: parameters)
        let queue = DispatchQueue(label: DiagnosticNames.queueLabel("pairing.bonjour"))
        let once = EngineResolveOnce()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (cont: CheckedContinuation<EngineTCPEndpoint, Error>) in
                once.set(cont)
                connection.stateUpdateHandler = { state in
                    switch state {
                    case .ready:
                        if case .hostPort(let host, let port)? = connection.currentPath?.remoteEndpoint {
                            once.resume(.success(EngineTCPEndpoint(host: Self.text(host), port: port.rawValue)))
                        } else {
                            once.resume(.failure(EngineTransportError.connectionFailed(posixCode: nil, description: "no address")))
                        }
                        connection.cancel()
                    case .failed(let error), .waiting(let error):
                        once.resume(.failure(error))
                        connection.cancel()
                    default:
                        break
                    }
                }
                connection.start(queue: queue)
                queue.asyncAfter(deadline: .now() + 8) {
                    once.resume(.failure(EngineTransportError.connectionFailed(posixCode: ETIMEDOUT, description: "Bonjour timed out")))
                    connection.cancel()
                }
            }
        } onCancel: {
            once.resume(.failure(CancellationError()))
            connection.cancel()
        }
    }

    /// The host of the `wss://` URL. Bonjour's IPv4 address carries the interface it was found
    /// on, and its text with it (`192.168.1.20%en0`) makes no URL: only the four bytes count.
    static func text(_ host: NWEndpoint.Host) -> String {
        switch host {
        case .name(let name, _): return name
        case .ipv4(let address): return address.rawValue.map(String.init).joined(separator: ".")
        case .ipv6(let address): return "\(address)"
        @unknown default: return "\(host)"
        }
    }
}

private nonisolated final class EngineResolveOnce: @unchecked Sendable {
    private let lock = NSLock()
    private var continuation: CheckedContinuation<EngineTCPEndpoint, Error>?

    func set(_ continuation: CheckedContinuation<EngineTCPEndpoint, Error>) {
        lock.withLock { self.continuation = continuation }
    }

    func resume(_ result: Result<EngineTCPEndpoint, Error>) {
        let continuation = lock.withLock {
            let continuation = self.continuation
            self.continuation = nil
            return continuation
        }
        continuation?.resume(with: result)
    }
}
