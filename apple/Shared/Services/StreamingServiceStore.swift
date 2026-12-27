// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Configurable streaming services: the name and the RTMP ingest URL
// travel with the iCloud settings (CloudSettingsService, like the rest of the settings), but the
// STREAM KEY is a credential — whoever has it broadcasts on your channel — and lives ONLY in the
// device's keychain. Accepted consequence: a service configured on one device shows up on the
// others without a key, until it is entered there. The key goes only to the server it was entered
// for: the URL can change on another device.

import Foundation
import Security
import os

public struct StreamingService: Codable, Identifiable, Hashable, Sendable {
    public var id: UUID
    public var name: String
    /// The ingest URL WITHOUT the stream key (such as `rtmp://live.twitch.tv/app`). The live
    /// stream goes to `url + "/" + streamKey`.
    public var url: String

    public init(id: UUID = UUID(), name: String = "", url: String = "") {
        self.id = id
        self.name = name
        self.url = url
    }

    /// Whether both stream to the same server: a slash at the end makes no other one.
    func hasServer(_ other: String) -> Bool { Self.server(url) == Self.server(other) }

    private static func server(_ url: String) -> Substring { url.hasSuffix("/") ? url.dropLast() : url[...] }
}

@MainActor
public enum StreamingServiceStore {
    // MARK: - List (iCloud settings)

    public static func services() -> [StreamingService] {
        (try? JSONDecoder().decode([StreamingService].self, from: Data(CloudSettingsService.shared.streamingServicesJSON.utf8))) ?? []
    }

    public static func upsert(_ service: StreamingService) {
        var list = services()
        if let index = list.firstIndex(where: { $0.id == service.id }) {
            list[index] = service
        } else {
            list.append(service)
        }
        save(list)
    }

    public static func delete(_ id: UUID) {
        save(services().filter { $0.id != id })
        keys.delete(id)
    }

    private static func save(_ list: [StreamingService]) {
        guard let data = try? JSONEncoder().encode(list),
              let json = String(data: data, encoding: .utf8) else { return }
        CloudSettingsService.shared.streamingServicesJSON = json
    }

    /// The service the stream button uses: the last one used if it still exists, otherwise the
    /// first one.
    public static func defaultService() -> StreamingService? {
        let list = services()
        if let lastId = UUID(uuidString: CloudSettingsService.shared.streamingLastServiceId),
           let last = list.first(where: { $0.id == lastId }) {
            return last
        }
        return list.first
    }

    public static func markUsed(_ id: UUID) {
        CloudSettingsService.shared.streamingLastServiceId = id.uuidString
    }

    // MARK: - Stream key

    /// Needed only while the device is unlocked, and it must not move to other devices in backups or
    /// transfers: each device has its own credential.
    static let keys = StreamKeys(items: KeychainItems(service: "com.koecode.streaming-key", log: Logger.contentOverlay,
                                                      accessible: kSecAttrAccessibleWhenUnlockedThisDeviceOnly))
}

/// The stream key of each service, with the server it was entered for.
struct StreamKeys {
    let items: any SecureItemStore

    enum Lookup: Equatable {
        case found(String)
        /// None on this device, or one entered for another server.
        case missing
        /// The keychain does not answer now, as with the device locked.
        case unreadable
    }

    private struct Saved: Codable {
        let key: String
        let url: String
    }

    private enum Stored {
        case saved(Saved)
        /// Saved by a version that kept the key alone.
        case keyOnly(String)
    }

    private func stored(_ data: Data) -> Stored? {
        if let saved = try? JSONDecoder().decode(Saved.self, from: data) { return .saved(saved) }
        return String(data: data, encoding: .utf8).map(Stored.keyOnly)
    }

    /// The key to send to `service.url`.
    func key(for service: StreamingService) -> Lookup {
        switch items.lookup(service.id.uuidString) {
        case .absent: return .missing
        case .unreadable: return .unreadable
        case .found(let data):
            switch stored(data) {
            case .saved(let saved): return service.hasServer(saved.url) && !saved.key.isEmpty ? .found(saved.key) : .missing
            case .keyOnly(let key): return key.isEmpty ? .missing : .found(key)
            case nil: return .missing
            }
        }
    }

    /// Keeps `key` for the server of `service`; an empty one deletes it. False when the keychain refused it.
    func save(_ key: String, for service: StreamingService) -> Bool {
        guard !key.isEmpty else {
            delete(service.id)
            return true
        }
        guard let data = try? JSONEncoder().encode(Saved(key: key, url: service.url)) else { return false }
        return items.write(data, item: service.id.uuidString)
    }

    /// Keeps the key of `service`, about to become `edited`: the one `typed` or, with none, the one it has, which
    /// goes on being of its server. False when the keychain refused it: the change must not be made.
    func save(_ typed: String?, changing service: StreamingService, to edited: StreamingService) -> Bool {
        if let typed { return save(typed, for: edited) }
        return edited.hasServer(service.url) || bindKeysSavedAlone(to: [service])
    }

    func delete(_ id: UUID) { items.delete(id.uuidString) }

    /// Before the servers of `services` change: a key saved alone takes the one it has had until now.
    /// False when the keychain did not let it be known.
    func bindKeysSavedAlone(to services: [StreamingService]) -> Bool {
        services.allSatisfy { service in
            switch items.lookup(service.id.uuidString) {
            case .absent: return true
            case .unreadable: return false
            case .found(let data):
                guard case .keyOnly(let key)? = stored(data) else { return true }
                return save(key, for: service)
            }
        }
    }
}

/// The key's field in a service's form.
struct StreamKeyField {
    /// The key saved for the service's server.
    var saved = ""
    /// What the user typed as the key; nil while they have not touched it.
    private(set) var typed: String?

    /// What the field shows; `isOfServer` says whether the form still has the server of the saved key.
    func text(isOfServer: Bool) -> String { typed ?? (isOfServer ? saved : "") }

    /// The field gives its text, also the one it already had, as when it takes the keyboard: that is no change.
    mutating func give(_ text: String, isOfServer: Bool) {
        if text != self.text(isOfServer: isOfServer) { typed = text }
    }
}
