// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Missing keys mean the factory value. Each value is independently encoded
/// so older clients can preserve settings introduced by newer ones.
struct SettingsReplica: Codable {
    typealias Values = [String: Data]

    enum PayloadError: Error { case missing, malformed }

    static func decodePayload(_ data: Data?) throws -> Values {
        guard let data else { throw PayloadError.missing }
        do { return try JSONDecoder().decode(Values.self, from: data) }
        catch { throw PayloadError.malformed }
    }

    var local: Values = [:]
    var owner: String?
    var baseline: Values?

    // A user deletion survives launches and account switches. Only a new
    // edit for this account can opt back into creating the zone.
    private(set) var deletedZones: Set<String>?

    mutating func zoneDeleted(for account: String) {
        deletedZones = (deletedZones ?? []).union([account])
        if owner == account {
            owner = nil
            baseline = nil
        }
    }

    mutating func edited(for account: String?) {
        if let account { deletedZones?.remove(account) }
    }

    /// What the account holds, as last seen or saved by this device. No record counts as empty, so an edit
    /// made after seeing none is not taken for a first contact when another device creates it first.
    mutating func acknowledged(_ values: Values, account: String) {
        owner = account
        baseline = values
    }

    /// Only a confirmed missing record can seed a new account. On first
    /// contact with an existing record, accept it in full. Thereafter local
    /// edits win for their own keys, including resets to the factory value.
    func merged(with remote: Values?, account: String) -> Values? {
        guard var result = remote else { return local.isEmpty ? nil : local }
        guard owner == account, let baseline else { return result }
        for key in Set(local.keys).union(baseline.keys) where local[key] != baseline[key] {
            result[key] = key == Self.servicesKey
                ? Self.mergedServices(local[key], base: baseline[key], remote: result[key]) : local[key]
        }
        return result
    }

    static let servicesKey = "streamingServicesJSON"

    /// The list of streaming services goes service by service, so what each device added, changed or deleted
    /// stays. On the same service this device's edit wins, as with any other value.
    private static func mergedServices(_ local: Data?, base: Data?, remote: Data?) -> Data? {
        guard let mine = services(local), let before = services(base), var result = services(remote) else { return local }
        for service in before where !mine.contains(where: { $0.id == service.id }) {
            result.removeAll { $0.id == service.id }
        }
        for service in mine where !before.contains(service) {
            if let index = result.firstIndex(where: { $0.id == service.id }) {
                result[index] = service
            } else {
                result.append(service)
            }
        }
        if result.isEmpty { return nil }
        guard let list = try? JSONEncoder().encode(result) else { return local }
        return try? JSONEncoder().encode(String(decoding: list, as: UTF8.self))
    }

    /// Nil when the value is not a list this version reads.
    private static func services(_ value: Data?) -> [StreamingService]? {
        guard let value else { return [] }
        guard let json = try? JSONDecoder().decode(String.self, from: value) else { return nil }
        return try? JSONDecoder().decode([StreamingService].self, from: Data(json.utf8))
    }
}
