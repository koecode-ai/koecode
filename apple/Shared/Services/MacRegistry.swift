// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The shared registry for iOS and Mac remote engines. A profile and its
// TrustedDevice use the same UUID. Each app has its own file and pin store.

import Combine
import CryptoKit
import Foundation
import KoeWire
import Network
import Security
import os

/// The remote access the app kept in the keychain when it paired a single Mac; read once, to
/// import that pairing.
private struct RemoteAccessInfo: Codable {
    let type: String
    let hostname: String
    let port: UInt16
}

/// A source is replaced as a unit. Only the editable field of an old profile
/// can survive that transition, and only on the first announcement.
nonisolated struct EngineRoutes: Codable, Equatable {
    enum Source: Codable, Equatable {
        case legacy(rows: [EngineTCPEndpoint], candidate: EngineTCPEndpoint?)
        case link([EngineTCPEndpoint])
        case advertised([DirectAddress])
    }

    private(set) var version = 1
    var source: Source
    var additional: EngineTCPEndpoint?

    static func legacy(local: String, remote: String?, port: UInt16) -> Self {
        func endpoint(_ host: String) -> EngineTCPEndpoint? {
            host.isEmpty ? nil : EngineTCPEndpoint(host: host, port: port)
        }
        let candidate = remote.flatMap(endpoint)
        return Self(source: .legacy(rows: [endpoint(local), candidate].compactMap { $0 }, candidate: candidate))
    }

    var editable: EngineTCPEndpoint? {
        if case .legacy(_, let candidate) = source { return additional ?? candidate }
        return additional
    }

    mutating func edit(_ value: EngineTCPEndpoint?) {
        if case .legacy(let rows, _) = source { source = .legacy(rows: rows, candidate: nil) }
        additional = value
    }

    private static func canonical(_ host: String) -> String {
        let literal = host.trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
        if let ip = IPv6Address(literal) { return ip.rawValue.base64EncodedString() }
        if let ip = IPv4Address(literal) { return ip.rawValue.base64EncodedString() }
        return host.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "."))
    }

    static func valid(_ rows: [DirectAddress]) -> Bool {
        rows.count <= 8 && rows.allSatisfy { row in
            guard (1...65535).contains(row.port), DirectAddressKind.knownCases.contains(row.kind),
                  (1...253).contains(row.host.utf8.count) else { return false }
            if row.host.contains(":") { return !row.host.contains("%") && IPv6Address(row.host) != nil }
            let name = row.host.hasSuffix(".") ? row.host.dropLast() : row.host[...]
            let labels = name.split(separator: ".", omittingEmptySubsequences: false)
            if name.utf8.allSatisfy({ (48...57).contains($0) || $0 == 46 }) {
                // A shortened or octal IPv4 literal must not pass as a DNS name.
                return labels.count == 4 && labels.allSatisfy { part in
                    guard let byte = UInt8(part) else { return false }
                    return String(byte) == part
                }
            }
            return labels.allSatisfy { label in
                (1...63).contains(label.utf8.count) && label.first != "-" && label.last != "-"
                    && label.utf8.allSatisfy { (65...90).contains($0) || (97...122).contains($0)
                        || (48...57).contains($0) || $0 == 45 }
            }
        }
    }

    mutating func replace(with rows: [DirectAddress]) {
        if case .legacy(_, let candidate?) = source,
           !rows.contains(where: { Self.canonical($0.host) == Self.canonical(candidate.host) }) {
            additional = candidate
        }
        source = .advertised(rows)
    }

    var rows: [EngineTCPEndpoint] {
        switch source {
        case .legacy(let rows, _), .link(let rows): return rows
        case .advertised(let rows):
            return rows.compactMap { row in
                UInt16(exactly: row.port).map { EngineTCPEndpoint(host: row.host, port: $0) }
            }
        }
    }

    var isValid: Bool {
        if case .advertised(let list) = source, !Self.valid(list) { return false }
        if case .legacy(let rows, let candidate?) = source,
           !rows.contains(candidate) || additional != nil { return false }
        return (rows + [additional].compactMap { $0 }).allSatisfy { !$0.host.isEmpty && $0.port > 0 }
    }

    var snapshot: [EngineTCPEndpoint] {
        var seen = Set<String>()
        return (rows + [additional].compactMap { $0 }).filter {
            seen.insert("\(Self.canonical($0.host)):\($0.port)").inserted
        }
    }
}

/// The connection profile of a paired engine.
struct PairedMac: Codable, Identifiable, Equatable {
    let id: UUID
    var name: String
    var routes: EngineRoutes
    var localHost: String { routes.rows.first?.host ?? "" }
    var remoteHost: String? { routes.editable?.host }
    var editablePort: UInt16 { routes.editable?.port ?? port }
    /// Service port, independent of direct addresses learned later.
    var port: UInt16
    /// The id that engine gave this device when they paired.
    var deviceId: UUID
    var addedAt: Date
    var lastConnectedAt: Date?
    /// `engine_id` of the Mac's engine, remembered after its first authenticated `welcome`.
    /// Missing in the entries saved before KoeWire.
    var engineId: String? = nil
    /// The engine's color (`EngineInfo.engine_color`), as it last said it, so the lists show it
    /// while the engine is offline; nil until an engine with colors connects.
    var engineColor: EngineColor? = nil

    /// Whether `deviceId` is the device id an engine gives, compared as a UUID (the engine
    /// sends it lower-case, the old Mac app made it upper-case).
    func hasDeviceId(_ engineDeviceId: String) -> Bool {
        EngineID.app(engineDeviceId) == deviceId
    }
}

extension PairedMac {
    init(id: UUID, name: String, localHost: String, remoteHost: String?, port: UInt16,
         deviceId: UUID, addedAt: Date, lastConnectedAt: Date? = nil,
         engineId: String? = nil, engineColor: EngineColor? = nil) {
        self.init(id: id, name: name, routes: .legacy(local: localHost, remote: remoteHost, port: port),
                  port: port, deviceId: deviceId, addedAt: addedAt, lastConnectedAt: lastConnectedAt,
                  engineId: engineId, engineColor: engineColor)
    }

    private enum Legacy: CodingKey { case localHost, remoteHost }

    init(from decoder: Decoder) throws {
        let data = try decoder.container(keyedBy: CodingKeys.self)
        let port = try data.decode(UInt16.self, forKey: .port)
        let routes: EngineRoutes
        if data.contains(.routes) {
            routes = try data.decode(EngineRoutes.self, forKey: .routes)
        } else {
            let old = try decoder.container(keyedBy: Legacy.self)
            routes = .legacy(local: try old.decode(String.self, forKey: .localHost),
                             remote: try old.decodeIfPresent(String.self, forKey: .remoteHost), port: port)
        }
        self.init(id: try data.decode(UUID.self, forKey: .id), name: try data.decode(String.self, forKey: .name),
                  routes: routes, port: port, deviceId: try data.decode(UUID.self, forKey: .deviceId),
                  addedAt: try data.decode(Date.self, forKey: .addedAt),
                  lastConnectedAt: try data.decodeIfPresent(Date.self, forKey: .lastConnectedAt),
                  engineId: try data.decodeIfPresent(String.self, forKey: .engineId),
                  engineColor: try data.decodeIfPresent(EngineColor.self, forKey: .engineColor))
    }
}

extension PairedMac {
    /// The first direct address and the port, as the engine pages show it; never the Tailcat address nor the
    /// local port of the forward.
    var addressLine: String {
        guard let first = routes.snapshot.first else {
            return L10n.enginesRemoteAccess
        }
        return "\(LoopbackHost.urlHost(first.host)):\(first.port)"
    }
}

extension Array where Element == PairedMac {
    /// The name a paired engine shows in the lists and the status strip: its own, or, when
    /// another paired engine has the same name, the name with its host (the local one, else the
    /// remote one) so the two can be told apart.
    /// The name is the engine's own and may carry anything: it is shown sanitised
    /// (`PairedMac.sanitizedName`). `reservedNames` are names taken outside this list (the
    /// Mac's own engine): a remote engine never shows as one of them (`PairedMac.shownName`).
    func displayName(of mac: PairedMac, reservedNames: Set<String> = []) -> String {
        let name = PairedMac.sanitizedName(mac.name)
        let clashes = contains(where: { $0.id != mac.id && PairedMac.sanitizedName($0.name) == name })
        return PairedMac.shownName(name, host: mac.shownHost, clashesWithAnother: clashes,
                                   reservedNames: reservedNames)
    }
}

extension PairedMac {
    /// The host that tells this engine apart from another of the same name: the local one,
    /// else the remote one; empty for an engine reached through remote access only.
    var shownHost: String {
        localHost.isEmpty ? (remoteHost ?? "") : localHost
    }

    /// The one rule for a remote engine's shown name, wherever it shows (lists, the sidebar's
    /// groups, notifications, «Te necesitan»). `name` comes sanitised. When another engine has
    /// it (`clashesWithAnother`, or one of `reservedNames`, the Mac's own engine), the name
    /// carries `host`. It never reads as a reserved name: with no host to tell them apart, or a
    /// name with its host that still matches one, it says «remote access» instead, so a
    /// remote engine that took the Mac's engine name never passes for it.
    static func shownName(_ name: String, host: String, clashesWithAnother: Bool,
                          reservedNames: Set<String>) -> String {
        guard clashesWithAnother || reservedNames.contains(name) else { return name }
        let shown = host.isEmpty ? name : L10n.engineNameWithHost(name: name, host: host)
        return reservedNames.contains(shown) ? L10n.engineNameWithHost(name: name, host: L10n.enginesRemoteAccess) : shown
    }
}

extension PairedMac {
    /// The longest name shown for an engine.
    static let maxNameLength = 64

    /// An engine's name as the lists show it: control characters and line breaks become
    /// spaces, runs of spaces one, and at most `maxLength` characters on one line.
    static func sanitizedName(_ name: String, maxLength: Int = maxNameLength) -> String {
        let scalars = name.unicodeScalars.map { scalar -> Character in
            CharacterSet.controlCharacters.contains(scalar) || CharacterSet.newlines.contains(scalar)
                ? " " : Character(scalar)
        }
        let words = String(scalars).split(separator: " ", omittingEmptySubsequences: true)
        let line = words.joined(separator: " ")
        guard line.count > maxLength else { return line }
        return String(line.prefix(maxLength - 1)).trimmingCharacters(in: .whitespaces) + "…"
    }
}

/// Where `MacRegistry` keeps its entries and the active Mac. The app uses `.app`; tests give a
/// temporary file and a defaults suite of their own, so the user's pairings are never read or
/// written.
struct MacRegistryStorage {
    var storeURL: URL
    var defaults: UserDefaults
    /// The pairing of a single Mac lives in loose defaults and in the keychain: only the app's
    /// own storage imports it.
    var migratesLegacyPairing: Bool
    /// Each engine's Tailcat address and node key: the keychain for the app, memory for an
    /// isolated registry unless a test gives its own.
    var tailcatCredentials: TailcatCredentialStore

    static var app: MacRegistryStorage {
        MacRegistryStorage(storeURL: MacRegistry.storeURL, defaults: .standard, migratesLegacyPairing: true,
                           tailcatCredentials: .keychain)
    }

    /// The Mac's «engines I connect to»: a file of its own (never `paired_macs.json`), no
    /// legacy migration, Tailcat credentials in the keychain. No push tokens either: the Mac
    /// passes no push registry.
    static var mac: MacRegistryStorage {
        MacRegistryStorage(storeURL: MacRegistry.appSupportFile(macStoreFileName), defaults: .standard,
                           migratesLegacyPairing: false, tailcatCredentials: .keychain)
    }

    /// The Mac's registry file in Application Support/KoeCode.
    static let macStoreFileName = "remote_engines.json"

    #if DEBUG
    /// The demo scenes' registry (iOS/Services/ScreenshotDemo.swift): a file in the temporary folder, a
    /// defaults suite and Tailcat credentials of their own, so a scene launched on a real device never
    /// reads nor replaces the pairings of the app. Each scene writes it afresh at launch.
    @MainActor static let demo = MacRegistryStorage(
        storeURL: FileManager.default.temporaryDirectory.appending(path: "KoeCodeDemo/paired_macs.json"),
        defaults: UserDefaults(suiteName: demoDefaultsSuite) ?? .standard,
        migratesLegacyPairing: false, tailcatCredentials: .inMemory())

    static let demoDefaultsSuite = "ai.koecode.demo"
    #endif

    static func isolated(storeURL: URL, defaults: UserDefaults,
                         tailcatCredentials: TailcatCredentialStore = .inMemory()) -> MacRegistryStorage {
        MacRegistryStorage(storeURL: storeURL, defaults: defaults, migratesLegacyPairing: false,
                           tailcatCredentials: tailcatCredentials)
    }
}

/// The paired engines, kept on disk, and which one is active. The trusted certificates live in
/// `CertificateService` under the same UUIDs; `remove` keeps both in step.
@MainActor
@Observable
final class MacRegistry {

    private let certificateService: CertificateService
    private let pushRegistrar: PushRegistrar?
    @ObservationIgnored private let storage: MacRegistryStorage

    // A second flow may reopen the same link after the engine lost its reply.
    // Reserve immediately before sending, keeping only the digest in memory.
    @ObservationIgnored private var claimedTokens = Set<SHA256.Digest>()

    func reserveClaim(token: String) -> Bool {
        claimedTokens.insert(SHA256.hash(data: Data(token.utf8))).inserted
    }

    private(set) var macs: [PairedMac] = []
    /// Whether this device is paired with some engine, also when the list cannot be read.
    var hasPairings: Bool { readOnly || !macs.isEmpty }
    /// A full or partial decode failure requires a backup before the next write.
    @ObservationIgnored private(set) var storeWasUnreadable = false

    /// Each paired engine's Tailcat address (`tc`) and this device's node key for it, by the
    /// entry's id. Kept apart from `macs` on purpose: the entries go to a JSON file that
    /// backups carry, the secrets only to this device's keychain.
    var tailcatCredentials: TailcatCredentialStore { storage.tailcatCredentials }

    var activeMacId: UUID? {
        didSet {
            if let id = activeMacId {
                storage.defaults.set(id.uuidString, forKey: Self.activeMacIdKey)
            } else {
                storage.defaults.removeObject(forKey: Self.activeMacIdKey)
            }
        }
    }

    /// The active engine, among the shown ones: the selected one or, without a valid selection, the
    /// most recently connected. Without Pro a phone shows one engine, so this is that one and never a
    /// kept engine out of view; `activeMacId` itself stays as it was for when Pro comes back.
    var activeMac: PairedMac? {
        let shown = visibleMacs
        if let id = activeMacId, let mac = shown.first(where: { $0.id == id }) {
            return mac
        }
        return shown.max { ($0.lastConnectedAt ?? $0.addedAt) < ($1.lastConnectedAt ?? $1.addedAt) }
    }

    var isPaired: Bool { !visibleMacs.isEmpty }

    /// The account's Pro state, as `ProAccount` gives it (`follow(_:)`); the lock on several engines
    /// reads it here only through `visibleMacs` and `hiddenMacs`.
    private(set) var proState: ProState = .signedOut

    /// The paired engines shown and connected (`ProEngines.visibleEngines`): what the connections, the
    /// engine lists and the session lists read. `macs` keeps every pairing, shown or not.
    var visibleMacs: [PairedMac] { ProEngines.visibleEngines(macs, state: proState, home: home) }

    /// Whether a pairing may begin now (`ProEngines.allowsPairing`).
    func allowsPairing(repairing: UUID?) -> Bool {
        // Pairings from the old protocol have no engine ID and cannot use a phone's slot.
        let current = home == .firstPaired ? macs.filter { $0.engineId != nil } : macs
        return ProEngines.allowsPairing(current, state: proState, repairing: repairing, home: home)
    }

    /// The pairings out of view (`ProEngines.hiddenEngines`): never connected, but listed as needing Pro
    /// where the engines are listed, with a way to sign in and to remove them.
    var hiddenMacs: [PairedMac] { ProEngines.hiddenEngines(macs, state: proState, home: home) }

    /// Engines are out of view that the app had not told of (`ProEngines.hiddenNotice`): the one notice,
    /// until it is acknowledged. Kept in defaults, with the engines told of, so a relaunch neither repeats
    /// nor loses it.
    private(set) var hiddenEnginesNotice = false

    @ObservationIgnored private let home: ProEngines.Home
    @ObservationIgnored private var proStateFollower: AnyCancellable?
    private static let toldHiddenKey = "engines.toldHidden"
    private static let hiddenNoticeKey = "engines.hiddenNotice"

    /// Takes the Pro state from the account, now and on every change.
    func follow(_ account: ProAccount) {
        proStateFollower = account.$state.sink { [weak self] state in self?.setProState(state) }
    }

    func setProState(_ state: ProState) {
        if state != proState { proState = state }
        let told = Set((storage.defaults.stringArray(forKey: Self.toldHiddenKey) ?? []).compactMap(UUID.init(uuidString:)))
        let decided = ProEngines.hiddenNotice(told: told, hidden: Set(hiddenMacs.map(\.id)), state: state)
        if decided.told != told {
            storage.defaults.set(decided.told.map(\.uuidString).sorted(), forKey: Self.toldHiddenKey)
        }
        if decided.notice {
            storage.defaults.set(true, forKey: Self.hiddenNoticeKey)
            hiddenEnginesNotice = true
        } else if state == .pro {
            // Every engine is back in view: nothing left to tell.
            acknowledgeHiddenEngines()
        }
    }

    func acknowledgeHiddenEngines() {
        storage.defaults.removeObject(forKey: Self.hiddenNoticeKey)
        hiddenEnginesNotice = false
    }

    private static let activeMacIdKey = "activeMacId"

    // MARK: - Initialization

    /// `pushRegistrar` is the app's push registrar (`.shared` on iOS); nil where no engine gets a
    /// push channel (the Mac, tests).
    /// `proState` is where the lock starts until `follow(_:)` gives the account's (tests that pair
    /// several engines start at `.pro`); `home` is which engine is kept without Pro.
    init(certificateService: CertificateService, pushRegistrar: PushRegistrar?, proState: ProState = .signedOut,
         storage: MacRegistryStorage? = nil, home: ProEngines.Home = .thisDevice) {
        self.certificateService = certificateService
        self.pushRegistrar = pushRegistrar
        let storage = storage ?? .app
        self.storage = storage
        self.home = home
        self.proState = proState
        hiddenEnginesNotice = storage.defaults.bool(forKey: Self.hiddenNoticeKey)
        load()
        if storage.migratesLegacyPairing, original == nil, !readOnly { migrateLegacyPairingIfNeeded() }
        if activeMacId == nil,
           let idString = storage.defaults.string(forKey: Self.activeMacIdKey),
           let id = UUID(uuidString: idString) {
            activeMacId = id
        }
        // A selection that is not in the list falls back to the most recent one.
        if !storeWasUnreadable, !readOnly, let id = activeMacId, !macs.contains(where: { $0.id == id }) {
            activeMacId = activeMac?.id
        }
    }

    // MARK: - Mutations

    @discardableResult
    func add(_ mac: PairedMac) -> Bool {
        save(mac, replacingLegacy: home == .firstPaired && mac.engineId != nil)
    }

    private func save(_ mac: PairedMac, replacingLegacy: Bool) -> Bool {
        guard mac.port > 0, mac.routes.isValid else { return false }
        var entries = macs
        if let index = entries.firstIndex(where: { $0.id == mac.id }) {
            entries[index] = mac
        } else {
            entries.append(mac)
        }
        // The pin is already saved. Replace old profiles in the same write so a failed
        // reconnect cannot leave the new engine hidden behind an old one.
        guard replacingLegacy else { return commit(entries) }
        guard commit(entries.filter { $0.engineId != nil }) else { return false }
        for old in entries where old.engineId == nil { didRemove(id: old.id) }
        return true
    }

    @discardableResult
    func update(_ mac: PairedMac) -> Bool {
        guard macs.contains(where: { $0.id == mac.id }) else { return false }
        return save(mac, replacingLegacy: false)
    }

    @discardableResult
    func setAdditional(_ endpoint: EngineTCPEndpoint?, for id: UUID) -> Bool {
        guard var mac = macs.first(where: { $0.id == id }) else { return false }
        let previous = mac.routes
        mac.routes.edit(endpoint)
        guard previous != mac.routes, mac.routes.isValid else { return false }
        return update(mac)
    }

    /// A forgotten or re-paired entry must not learn from the previous connection.
    func matches(_ id: UUID, engineID: String, pin: Data) -> Bool {
        guard let mac = macs.first(where: { $0.id == id }),
              mac.engineId == nil || mac.engineId == engineID else { return false }
        return certificateService.pinnedCertificate(for: id) == pin
    }

    /// The authenticated session supplies its own registry id. A missing list
    /// leaves the decision of importing the old pairing pending.
    @discardableResult
    func replaceAddresses(_ rows: [DirectAddress]?, for id: UUID) -> Bool {
        guard let rows, EngineRoutes.valid(rows), var mac = macs.first(where: { $0.id == id }) else { return false }
        let previous = mac.routes
        mac.routes.replace(with: rows)
        return previous != mac.routes && update(mac)
    }

    /// The user unpairs this host: the pairing is forgotten (the connection's own `device.unpair`
    /// drops this device's push channel on the engine).
    func remove(id: UUID) async {
        forget(id: id)
    }

    /// Removes the profile and its trusted certificate. If it was the active one, the next most
    /// recent takes its place (nil when none is left).
    /// Directly, for a host that already unpaired this device: there is nobody
    /// left to tell, and the engine drops a revoked device's push token itself.
    func forget(id: UUID) {
        guard let removed = macs.first(where: { $0.id == id }), commit(macs.filter { $0.id != id }) else { return }
        // Its push secret goes too, so no push of it opens any more, and its alerts are withdrawn.
        if let engineID = removed.engineId {
            if let pushRegistrar { Task { await pushRegistrar.forget(engineID: engineID) } }
            Task { await EngineAlertPresenter.shared.withdrawAll(of: engineID) }
        }
        didRemove(id: id)
    }

    private func didRemove(id: UUID) {
        do { try certificateService.removeTrustedDevice(id: id) } catch {
            Logger.pairing.error("The certificate of a removed Mac stays")
        }
        storage.tailcatCredentials.removeAll(for: id)
        if activeMacId == id {
            activeMacId = activeMac?.id
        }
        Logger.pairing.info("Mac removed from registry")
    }

    /// Dates the engine's last good connection.
    func touchConnected(id: UUID) {
        guard let index = macs.firstIndex(where: { $0.id == id }) else { return }
        var mac = macs[index]
        mac.lastConnectedAt = Date()
        update(mac)
    }

    /// What an authenticated `welcome` says of an entry: the engine's
    /// `engine_id`, and the id the engine knows this device by when it is not the saved one
    /// (compared as a UUID: the engine sends it lower-case, the old Mac app made it
    /// upper-case). Nothing else of the entry changes.
    /// `engineName` is the name the engine gives itself: the one the list, the connection and
    /// the chat's title show, so a renamed engine shows its new name from its next `welcome`.
    func recordWelcome(engineId: String, engineName: String? = nil, engineColor: EngineColor? = nil,
                       deviceId: String?, for id: UUID) {
        guard let index = macs.firstIndex(where: { $0.id == id }) else { return }
        var mac = macs[index]
        if !engineId.isEmpty { mac.engineId = engineId }
        if let name = engineName?.trimmedNonBlank {
            mac.name = name
        }
        mac.engineColor = engineColor
        if let deviceId, !mac.hasDeviceId(deviceId), let adopted = EngineID.app(deviceId) {
            Logger.pairing.info("Adopting the engine's device id for \(mac.name, privacy: .public)")
            mac.deviceId = adopted
        }
        mac.lastConnectedAt = Date()
        update(mac)
    }

    /// The engine renamed itself while connected (`engine.changed`): only the entry's name
    /// changes.
    func recordEngineName(_ engineName: String, for id: UUID) {
        guard let name = engineName.trimmedNonBlank, let index = macs.firstIndex(where: { $0.id == id }),
              macs[index].name != name else { return }
        var mac = macs[index]
        mac.name = name
        update(mac)
    }

    /// The engine changed its colour while connected (`engine.changed`): only the entry's colour
    /// changes.
    func recordEngineColor(_ color: EngineColor, for id: UUID) {
        guard let index = macs.firstIndex(where: { $0.id == id }), macs[index].engineColor != color else { return }
        var mac = macs[index]
        mac.engineColor = color
        update(mac)
    }

    // MARK: - Persistence

    nonisolated static var storeURL: URL { appSupportFile("paired_macs.json") }

    nonisolated static func appSupportFile(_ name: String) -> URL {
        let appSupport = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
        let appDir = appSupport.appendingPathComponent("KoeCode", isDirectory: true)
        try? FileManager.default.createDirectory(at: appDir, withIntermediateDirectories: true)
        return appDir.appendingPathComponent(name)
    }

    @ObservationIgnored private var original: Data?
    @ObservationIgnored private var readOnly = false

    private func load() {
        let url = storage.storeURL
        guard FileManager.default.fileExists(atPath: url.path) else { return }
        do {
            let data = try Data(contentsOf: url)
            original = data
            guard let entries = try JSONSerialization.jsonObject(with: data) as? [Any] else {
                readOnly = true
                return
            }
            var valid: [PairedMac] = []
            var ids = Set<UUID>()
            var upgrade = false
            for entry in entries {
                guard let object = entry as? [String: Any] else {
                    storeWasUnreadable = true
                    continue
                }
                if let routes = object["routes"] as? [String: Any], let version = routes["version"] as? Int,
                   version > 1 {
                    readOnly = true
                    continue
                }
                let bytes = try JSONSerialization.data(withJSONObject: object)
                guard let mac = try? JSONDecoder().decode(PairedMac.self, from: bytes),
                      mac.port > 0, mac.routes.version == 1, mac.routes.isValid,
                      ids.insert(mac.id).inserted else {
                    storeWasUnreadable = true
                    continue
                }
                if object["routes"] == nil { upgrade = true }
                valid.append(mac)
            }
            // Even on a read-only volume the valid pairings can still connect.
            if !upgrade || !commit(valid) { macs = valid }
        } catch {
            storeWasUnreadable = true
            if original == nil { readOnly = true }
        }
    }

    /// Main-actor transaction. Refuse a stale writer, including a second registry
    /// opened on this file. Copy first so a failed replacement leaves the original.
    @discardableResult
    private func commit(_ entries: [PairedMac]) -> Bool {
        guard !readOnly else { return false }
        let url = storage.storeURL
        do {
            let data = try JSONEncoder().encode(entries)
            if let original {
                guard try Data(contentsOf: url) == original else { return false }
                if storeWasUnreadable {
                    var backup = url.appendingPathExtension("unreadable")
                    if FileManager.default.fileExists(atPath: backup.path) {
                        backup = backup.appendingPathExtension(UUID().uuidString)
                    }
                    try FileManager.default.copyItem(at: url, to: backup)
                    guard try Data(contentsOf: backup) == original else { return false }
                }
            } else if FileManager.default.fileExists(atPath: url.path) {
                return false
            }
            try data.write(to: url, options: .atomic)
            original = data
            storeWasUnreadable = false
            macs = entries
            return true
        } catch {
            Logger.pairing.error("Could not commit paired engines")
            return false
        }
    }

    // MARK: - Legacy Migration

    /// Turns a pairing of a single Mac (loose keys in UserDefaults, device id and remote access in
    /// the keychain) into a `PairedMac`. Runs only while the registry is empty and that data exists.
    private func migrateLegacyPairingIfNeeded() {
        guard macs.isEmpty, let trusted = certificateService.trustedDevices.first else { return }

        let defaults = storage.defaults
        let localHost = defaults.string(forKey: "localHost") ?? ""
        let legacyRemote = defaults.string(forKey: "remoteHost")
        let name = defaults.string(forKey: "linkedMacName") ?? trusted.name

        let keychainRemote = loadLegacyRemoteAccess()
        let deviceId = loadLegacyDeviceId() ?? trusted.id

        let mac = PairedMac(
            id: trusted.id,
            name: name,
            localHost: localHost,
            remoteHost: legacyRemote ?? keychainRemote?.hostname,
            // The old "serverPort" is ignored: the app always dialed the default port, whatever the
            // user had written there.
            port: PairingLink.defaultPort,
            deviceId: deviceId,
            addedAt: trusted.addedAt,
            lastConnectedAt: nil
        )
        guard commit([mac]) else { return }
        activeMacId = mac.id

        for key in ["localHost", "remoteHost", "serverPort", "linkedMacName"] {
            defaults.removeObject(forKey: key)
        }
        deleteLegacyKeychainItem(key: Self.legacyDeviceIdKey)
        deleteLegacyKeychainItem(key: Self.legacyRemoteKey)

        Logger.pairing.info("Migrated legacy pairing to MacRegistry: \(mac.name, privacy: .public)")
    }

    // The keys and the format of the app that paired a single Mac.
    private static let legacyDeviceIdKey = "com.koecode.device.id"
    private static let legacyRemoteKey = "com.koecode.pairing.remote"

    private func loadLegacyDeviceId() -> UUID? {
        guard let data = loadLegacyKeychainItem(key: Self.legacyDeviceIdKey),
              let string = String(data: data, encoding: .utf8) else { return nil }
        return UUID(uuidString: string)
    }

    private func loadLegacyRemoteAccess() -> RemoteAccessInfo? {
        guard let data = loadLegacyKeychainItem(key: Self.legacyRemoteKey) else { return nil }
        return try? JSONDecoder().decode(RemoteAccessInfo.self, from: data)
    }

    private func loadLegacyKeychainItem(key: String) -> Data? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: key,
            kSecReturnData as String: true
        ]
        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        return status == errSecSuccess ? result as? Data : nil
    }

    private func deleteLegacyKeychainItem(key: String) {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: key
        ]
        SecItemDelete(query as CFDictionary)
    }
}
