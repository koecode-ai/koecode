// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import os

// MARK: - Host

/// One engine connection as the registrar needs it: `device.register_push` and
/// `device.unregister_push`. The KoeWire client core (`EngineClient`) fulfils it with its own `call`.
nonisolated protocol PushChannelHost: AnyObject, Sendable {
    func registerPush(_ params: DeviceRegisterPushParams, timeout: Duration) async throws
    func unregisterPush(_ params: DeviceUnregisterPushParams, timeout: Duration) async throws
}

extension EngineClient: PushChannelHost {
    func registerPush(_ params: DeviceRegisterPushParams, timeout: Duration) async throws {
        _ = try await call(RPCMethods.DeviceRegisterPush.self, params, timeout: timeout)
    }

    func unregisterPush(_ params: DeviceUnregisterPushParams, timeout: Duration) async throws {
        _ = try await call(RPCMethods.DeviceUnregisterPush.self, params, timeout: timeout)
    }
}

// MARK: - Registrar

/// Keeps each engine's APNs channel as this device is now: every
/// time an engine that pushes through the relay (`push_relay`) connects, when APNs hands a new token,
/// and when the notification settings change, it registers the token, its environment, this device's
/// public key and that engine's own auth secret; with
/// notifications not allowed it unregisters instead. Nothing without an APNs token (a build without
/// push) or a keychain to keep the keys in. One sync runs at a time, so a slow registration never lands
/// after a newer one. A call that fails is sent again on the engine's next connection, never on a timer.
///
/// Alerts outside the app are Pro: while the account's proof is valid for push (`account(_:)` gives
/// it), the registrar first registers the token with KoeCode's push relay in account mode, for the
/// fingerprints of the engines the app shows, and hands each engine its permit in `relay_permit`. It
/// asks the relay again when the set of shown engines or the token changes, and with a renewed proof once
/// the permits in hand are past half their life (each account answer renews the proof, and permits
/// last as long as the proof they were issued under). A refused request is never sent again until it
/// changes; a relay not reached or busy is asked again at the next occasion, not before the delay it
/// gave. Without Pro it calls no relay and registers without a permit, so the engine's last permit goes.
/// Android's twin is `PushRegistrar.kt`.
actor PushRegistrar {

    /// What the device's settings say now.
    nonisolated struct Settings: Sendable, Equatable {
        /// Whether the system lets the app show notifications.
        var allowed: Bool
    }

    nonisolated struct Timing: Sendable {
        var callTimeout: Duration = .seconds(15)
    }

    /// The account's side: its proof while it has Pro (nil otherwise), and the fingerprint (SPKI
    /// SHA-256, lower-case hex) of each engine the app shows, by its paired entry's id.
    nonisolated struct Account: Sendable, Equatable {
        var proof: String?
        var engines: [UUID: String]

        static let none = Account(proof: nil, engines: [:])
    }

    /// One registration with the relay: what was asked, so the same request is never sent twice.
    nonisolated struct RelayAsk: Sendable, Equatable {
        let relay: PushRelayConfig
        let proof: String
        let environment: String
        let token: String
        /// Sorted, each once.
        let engines: [String]

        /// The same destination and engines, whatever the proof.
        func sameDestination(as other: RelayAsk) -> Bool {
            relay == other.relay && environment == other.environment && token == other.token
                && engines == other.engines
        }
    }

    /// Registers with the relay (`ProAccount.registerPush`): each engine's permit by fingerprint. Its
    /// failures are `PushRelayError`s.
    typealias RelayRegister = @Sendable (RelayAsk) async throws -> [String: ProServiceClient.RelayPermit]

    /// One connection to a paired engine.
    private struct Attached {
        let host: any PushChannelHost
        let engineID: String
        let engineName: String
        let offersRelay: Bool
    }

    /// What an engine took in its last registration on its current connection.
    private struct Sent: Equatable {
        let token: String
        let permit: String?
    }

    nonisolated let environment: ApnsEnvironment
    nonisolated let timing: Timing
    private let keys: any PushKeyStore
    private let settings: @Sendable () async -> Settings
    /// Withdraws an engine's delivered push alerts: only its decisions (connected, its inbox shows
    /// them), or all of them (unpaired).
    private let withdraw: @Sendable (_ engineID: String, _ decisionsOnly: Bool) async -> Void
    nonisolated let relay: PushRelayConfig
    private let relayRegister: RelayRegister?
    private let now: @Sendable () -> Date

    private var token: String?
    private var attached: [UUID: Attached] = [:]
    private var sent: [UUID: Sent] = [:]
    private var queue: Task<Void, Never>?
    private var account = Account.none
    /// Each shown engine's permit, by paired entry, the request that gave them, and when they are past
    /// half their life (from then a renewed proof asks the relay again).
    private var permits: [UUID: String] = [:]
    private var permitsAsk: RelayAsk?
    private var permitsHalfLife: Date?
    /// The last request the relay refused (`not_entitled`, a bad request): not sent again.
    private var refusedAsk: RelayAsk?
    /// The relay asked to wait until then (`retry_after`).
    private var relayNotBefore: Date?

    init(keys: any PushKeyStore,
         environment: ApnsEnvironment = APNsEnvironment.current,
         timing: Timing = Timing(),
         settings: @escaping @Sendable () async -> Settings,
         withdraw: @escaping @Sendable (_ engineID: String, _ decisionsOnly: Bool) async -> Void = { _, _ in },
         relay: PushRelayConfig = .release,
         relayRegister: RelayRegister? = nil,
         now: @escaping @Sendable () -> Date = { Date() }) {
        self.keys = keys
        self.relay = relay
        self.relayRegister = relayRegister
        self.now = now
        self.environment = environment
        self.timing = timing
        self.settings = settings
        self.withdraw = withdraw
    }

    // MARK: Inputs

    /// APNs gave the app its device token (every launch): sent as hex, the form APNs and the relay take.
    func tokenArrived(_ deviceToken: Data) {
        let hex = deviceToken.map { String(format: "%02x", $0) }.joined()
        guard hex != token else { return }
        token = hex
        enqueue(Set(attached.keys))
    }

    /// The connection `host` of the paired entry `hostID` authenticated with `engineID` (each
    /// `welcome`, so a reconnection registers again).
    func connected(_ host: any PushChannelHost, hostID: UUID, engineID: String, engineName: String,
                   offersRelay: Bool) async {
        attached[hostID] = Attached(host: host, engineID: engineID, engineName: engineName, offersRelay: offersRelay)
        sent[hostID] = nil
        await withdraw(engineID, true)
        enqueue([hostID])
    }

    /// The connection `host` of `hostID` ended. A newer connection already attached under the same id
    /// stays: the hops to this actor have no order between them.
    func disconnected(_ host: any PushChannelHost, hostID: UUID) {
        guard let current = attached[hostID], current.host === host else { return }
        attached[hostID] = nil
        sent[hostID] = nil
    }

    /// The notification settings or the system's permission may have changed: each engine whose
    /// registration says otherwise is told.
    func settingsChanged() {
        enqueue(Set(attached.keys), onlyChanged: true)
    }

    /// The account's proof or the shown engines changed: the relay is asked again when that changes its
    /// request, and each engine whose permit changes registers again.
    func account(_ account: Account) {
        guard account != self.account else { return }
        self.account = account
        enqueue(Set(attached.keys), onlyChanged: true)
    }

    /// `engineID` was unpaired: its secret goes, so no push of it opens any more, and its alerts are
    /// withdrawn. The engine drops the registration itself when it unpairs the device.
    func forget(engineID: String) async {
        keys.forget(engineID)
        await withdraw(engineID, false)
    }

    /// Keeps only the secrets of the paired engines: one unpaired while the app was not running.
    func retain(engineIDs: Set<String>) {
        keys.retain(engineIDs)
    }

    /// Waits for the syncs queued so far (the tests).
    func settle() async {
        await queue?.value
    }

    var registeredHostIDs: Set<UUID> { Set(sent.keys) }

    // MARK: Sync

    private func enqueue(_ hostIDs: Set<UUID>, onlyChanged: Bool = false) {
        guard !hostIDs.isEmpty else { return }
        let previous = queue
        queue = Task {
            await previous?.value
            await self.sync(hostIDs, onlyChanged: onlyChanged)
        }
    }

    private func sync(_ hostIDs: Set<UUID>, onlyChanged: Bool) async {
        let now = await settings()
        if now.allowed, let token { await renewPermits(token: token) }
        for hostID in hostIDs.sorted(by: { $0.uuidString < $1.uuidString }) {
            guard let entry = attached[hostID], entry.offersRelay else { continue }
            guard now.allowed else {
                guard !onlyChanged || sent[hostID] != nil else { continue }
                sent[hostID] = nil
                await call("unregister", entry) {
                    try await entry.host.unregisterPush(DeviceUnregisterPushParams(provider: .apns),
                                                        timeout: self.timing.callTimeout)
                }
                continue
            }
            // No token yet (or a build without push): it registers when one comes.
            guard let token else { continue }
            let permit = permits[hostID]
            let want = Sent(token: token, permit: permit)
            if onlyChanged, sent[hostID] == want { continue }
            guard let key = keys.privateKey() else {
                Logger.push.error("Push channel: no keys (the keychain group is missing)")
                return
            }
            // Not saved, so not sent: an engine never holds a secret this device would lose.
            guard let auth = keys.auth(for: entry.engineID, name: entry.engineName) else {
                Logger.push.error("Push channel: the engine's secret could not be saved")
                continue
            }
            let params = DeviceRegisterPushParams(
                provider: .apns, token: token, environment: environment,
                keys: PushKeys(p256dh: key.publicKey.x963Representation.base64URLEncoded, auth: auth.base64URLEncoded),
                relayPermit: permit)
            let done = await call("register", entry) {
                try await entry.host.registerPush(params, timeout: self.timing.callTimeout)
            }
            // The connection may have changed meanwhile: only the one that answered counts.
            guard attached[hostID]?.host === entry.host else { continue }
            sent[hostID] = done ? want : nil
        }
    }

    /// The permits for the shown engines, from the relay when the request changed: new engines, a new
    /// token or environment, or a renewed proof once the permits in hand are past half their life.
    private func renewPermits(token: String) async {
        guard let proof = account.proof, !account.engines.isEmpty, let relayRegister,
              let relayEnvironment = ProServices.bundled.relayName(of: environment) else {
            permits = [:]
            permitsAsk = nil
            permitsHalfLife = nil
            return
        }
        let ask = RelayAsk(relay: relay, proof: proof, environment: relayEnvironment, token: token,
                           engines: Set(account.engines.values).sorted())
        let clock = now()
        if let held = permitsAsk, held.sameDestination(as: ask) {
            // The same proof gets the same permits; a renewed one is worth asking for only once the permits
            // in hand are past half their life.
            if held.proof == ask.proof { return }
            if let half = permitsHalfLife, clock < half { return }
        }
        guard ask != refusedAsk else { return }
        if let notBefore = relayNotBefore, clock < notBefore { return }
        do {
            let byEngine = try await relayRegister(ask)
            permits = account.engines.compactMapValues { byEngine[$0]?.permit }
            permitsAsk = ask
            let issued = now()
            permitsHalfLife = byEngine.values.map(\.expiresAt).min().map { earliest in
                let expires = Date(timeIntervalSince1970: TimeInterval(earliest))
                return issued.addingTimeInterval(expires.timeIntervalSince(issued) / 2)
            }
            refusedAsk = nil
            relayNotBefore = nil
            Logger.push.info("Push relay: \(self.permits.count, privacy: .public) permits")
        } catch PushRelayError.refused(let code) {
            // Refused (no Pro at the relay, a bad request): never asked again for the same request.
            permits = [:]
            permitsAsk = nil
            permitsHalfLife = nil
            refusedAsk = ask
            Logger.push.info("Push relay refused: \(code, privacy: .public)")
        } catch {
            // Not reached or busy: the permits in hand stay for the engines still shown, and the next
            // occasion asks again, not before the relay's delay.
            permits = permits.filter { account.engines[$0.key] != nil }
            if case PushRelayError.transient(let retryAfter?) = error {
                relayNotBefore = now().addingTimeInterval(TimeInterval(retryAfter))
            }
            Logger.push.info("Push relay not reached: \(String(describing: error), privacy: .public)")
        }
    }

    @discardableResult
    private func call(_ name: String, _ entry: Attached, _ body: () async throws -> Void) async -> Bool {
        do {
            try await body()
            Logger.push.info("Push channel \(name, privacy: .public): done (\(self.environment.rawValue, privacy: .public))")
            return true
        } catch {
            Logger.push.info("Push channel \(name, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            return false
        }
    }
}

/// Where a connection's push channel goes: the app's registrar, and the paired entry's id it files
/// the connection under.
nonisolated struct HostPushRegistration: Sendable {
    let registrar: PushRegistrar
    let hostID: UUID
}
