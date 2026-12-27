// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//

import CloudKit
import Foundation
import Network
import Observation
import os
#if os(macOS)
import AppKit
#else
import UIKit
#endif

struct SettingsSyncState {
    var owner: String?
    private var isOnline = false
    private var wasInactive = false

    mutating func activityChanged(active: Bool) -> Bool {
        defer { wasInactive = !active }
        return active && wasInactive && isOnline
    }

    mutating func networkChanged(online: Bool) -> Bool {
        defer { isOnline = online }
        return online && !isOnline
    }
}

@MainActor
@Observable
public final class CloudSettingsService {
    public static let shared = CloudSettingsService()
    private var externalChangeCounter = 0

    // Property names are persistent keys. Keep stream credentials in the
    // device keychain. Only the list of endpoints belongs in this record.
    public var ttsLanguage: String? {
        get { read(#function, fallback: nil) }
        set { write(#function, newValue, fallback: nil) }
    }

    public var silenceDuration: Double {
        get { read(#function, fallback: 1.5) }
        set { write(#function, newValue, fallback: 1.5) }
    }

    public var silenceDurationRecording: Double {
        get { read(#function, fallback: 0.8) }
        set { write(#function, newValue, fallback: 0.8) }
    }

    public var voiceHandoff: Bool {
        get { read(#function, fallback: true) }
        set { write(#function, newValue, fallback: true) }
    }

    public var stopVoiceOnHeadphonesLoss: Bool {
        get { read(#function, fallback: true) }
        set { write(#function, newValue, fallback: true) }
    }

    public var autoReadLastMessage: Bool {
        get { read(#function, fallback: true) }
        set { write(#function, newValue, fallback: true) }
    }

    public var showLiveTranscript: Bool {
        get { read(#function, fallback: true) }
        set { write(#function, newValue, fallback: true) }
    }

    public var backgroundSessionReadyTone: Bool {
        get { read(#function, fallback: true) }
        set { write(#function, newValue, fallback: true) }
    }

    public var disableCoAuthorship: Bool {
        get { read(#function, fallback: false) }
        set { write(#function, newValue, fallback: false) }
    }

    public var feedbackEnabled: Bool {
        get { read(#function, fallback: true) }
        set { write(#function, newValue, fallback: true) }
    }

    public var feedbackVolume: Float {
        get { read(#function, fallback: 0.8) }
        set { write(#function, newValue, fallback: 0.8) }
    }

    public var toolVolume: Float {
        get { read(#function, fallback: 0.7) }
        set { write(#function, newValue, fallback: 0.7) }
    }

    public var processingVolume: Float {
        get { read(#function, fallback: 0.7) }
        set { write(#function, newValue, fallback: 0.7) }
    }

    public var contentOverlayVideoWidth: Int {
        get { read(#function, fallback: 1080) }
        set { write(#function, newValue, fallback: 1080) }
    }

    public var contentOverlayFrameRate: Int {
        get { read(#function, fallback: 30) }
        set { write(#function, newValue, fallback: 30) }
    }

    public var glassesStreamResolution: String {
        get { read(#function, fallback: "medium") }
        set { write(#function, newValue, fallback: "medium") }
    }

    public var contentOverlayStyle: String {
        get { read(#function, fallback: "band") }
        set { write(#function, newValue, fallback: "band") }
    }

    public var streamingServicesJSON: String {
        get { read(#function, fallback: "[]") }
        set { write(#function, newValue, fallback: "[]") }
    }

    public var streamingLastServiceId: String {
        get { read(#function, fallback: "") }
        set { write(#function, newValue, fallback: "") }
    }

    private static let storageKey = "sharedSettings.v1"
    private var replica = SettingsReplica()
    // Nil in a build without the app services.
    @ObservationIgnored private var sync: SettingsSyncLoop?
    @ObservationIgnored private var syncState = SettingsSyncState()
    @ObservationIgnored private var subscribedOwner: String?
    @ObservationIgnored private let network = NWPathMonitor()

    private init() {
        #if os(macOS)
        guard !TestHost.isActive else { return }
        let active = NSApplication.didBecomeActiveNotification
        let inactive = NSApplication.willResignActiveNotification
        #else
        let active = UIApplication.didBecomeActiveNotification
        let inactive = UIApplication.willResignActiveNotification
        #endif
        if let data = UserDefaults.standard.data(forKey: Self.storageKey),
           let saved = try? JSONDecoder().decode(SettingsReplica.self, from: data) {
            replica = saved
        }
        guard let identifier = PublisherConfig.iCloudContainer() else { return }
        let container = CKContainer(identifier: identifier)
        sync = SettingsSyncLoop(pass: { try await self.synchronize(container) }, report: Self.log)
        #if os(macOS)
        NSApplication.shared.registerForRemoteNotifications()
        #endif
        for name in [active, inactive, Notification.Name.CKAccountChanged] {
            _ = NotificationCenter.default.addObserver(forName: name, object: nil, queue: .main) { _ in
                Task { @MainActor in
                    let service = CloudSettingsService.shared
                    if name == .CKAccountChanged {
                        service.syncState.owner = nil
                        service.subscribedOwner = nil
                        service.sync?.restart()
                    } else if service.syncState.activityChanged(active: name == active) {
                        service.sync?.request()
                    }
                }
            }
        }
        network.pathUpdateHandler = { path in
            Task { @MainActor in
                let service = CloudSettingsService.shared
                if service.syncState.networkChanged(online: path.status == .satisfied) {
                    service.sync?.request()
                }
            }
        }
        // The monitor delivers the initial path as well as later changes.
        network.start(queue: DispatchQueue(label: "SettingsConnectivity"))
    }

    private func read<T: Decodable>(_ key: String, fallback: T) -> T {
        guard let data = replica.local[key] else { return fallback }
        return (try? JSONDecoder().decode(T.self, from: data)) ?? fallback
    }

    private func write<T: Codable & Equatable>(_ key: String, _ value: T, fallback: T) {
        guard value != read(key, fallback: fallback), let data = try? JSONEncoder().encode(value) else { return }
        replica.edited(for: syncState.owner)
        replica.local[key] = value == fallback ? nil : data
        persist()
        sync?.request()
    }

    private func persist() {
        #if os(macOS)
        guard !TestHost.isActive else { return }
        #endif
        UserDefaults.standard.set(try? JSONEncoder().encode(replica), forKey: Self.storageKey)
    }

    nonisolated static func isSettingsPush(_ info: [AnyHashable: Any]) -> Bool {
        CKNotification(fromRemoteNotificationDictionary: info)?.subscriptionID == subscriptionID
    }

    private nonisolated static let subscriptionID = "SharedSettings.v1"

    func receivePush() async -> Bool {
        let before = externalChangeCounter
        sync?.request()
        await sync?.finishPass()
        return externalChangeCounter != before
    }

    /// The loop reports each kind of failure once until a pass works.
    private static func log(_ error: any Error, _ recovery: SettingsSyncLoop.Recovery) {
        if let error = error as? SettingsReplica.PayloadError {
            Logger.cloudSettings.error("Cannot sync SharedSettings. Record payload is \(String(describing: error), privacy: .public). Leaving the record unchanged.")
            return
        }
        let reason = (error as? CKError).map { "CloudKit \($0.code.rawValue), \($0.localizedDescription)" }
            ?? error.localizedDescription
        if recovery == .onRequest {
            Logger.cloudSettings.error("Shared settings are not syncing through iCloud: \(reason, privacy: .public). Trying again only when a setting, the account or the network changes, or the app comes back to the front.")
        } else {
            Logger.cloudSettings.notice("Shared settings could not sync through iCloud: \(reason, privacy: .public). Trying again later.")
        }
    }

    private func synchronize(_ container: CKContainer) async throws {
        do {
            try await exchange(container)
        } catch let error as CKError where !Task.isCancelled {
            if error.code == .zoneNotFound { subscribedOwner = nil }
            guard error.code == .userDeletedZone else { throw error }
            subscribedOwner = nil
            if let currentOwner = syncState.owner {
                replica.zoneDeleted(for: currentOwner)
                persist()
            }
            Logger.cloudSettings.notice("Shared settings zone deleted. Sync paused until a local edit.")
        }
    }

    private func exchange(_ container: CKContainer) async throws {
        let owner: String
        if let cached = syncState.owner {
            owner = cached
        } else {
            guard try await container.accountStatus() == .available else { return }
            try Task.checkCancellation()
            owner = try await container.userRecordID().recordName
            try Task.checkCancellation()
            syncState.owner = owner
        }
        guard replica.deletedZones?.contains(owner) != true else { return }
        let database = container.privateCloudDatabase
        let zone = CKRecordZone(zoneName: "SharedSettings")
        if subscribedOwner != owner {
            _ = try await database.save(zone)
            try Task.checkCancellation()
            let subscription = CKRecordZoneSubscription(zoneID: zone.zoneID, subscriptionID: Self.subscriptionID)
            let info = CKSubscription.NotificationInfo()
            info.shouldSendContentAvailable = true
            subscription.notificationInfo = info
            _ = try await database.save(subscription)
            try Task.checkCancellation()
            subscribedOwner = owner
        }

        let id = CKRecord.ID(recordName: "settings", zoneID: zone.zoneID)
        let record: CKRecord
        let remote: SettingsReplica.Values?
        do {
            let fetched = try await database.record(for: id)
            remote = try SettingsReplica.decodePayload(fetched["payload"] as? Data)
            record = fetched
        } catch let error as CKError where error.code == .unknownItem {
            record = CKRecord(recordType: "SharedSettings", recordID: id)
            remote = nil
        }
        try Task.checkCancellation()
        guard let merged = replica.merged(with: remote, account: owner) else {
            replica.acknowledged([:], account: owner)
            persist()
            return
        }
        let changed = replica.local != merged
        if let remote {
            #if os(iOS)
            if merged[SettingsReplica.servicesKey] != replica.local[SettingsReplica.servicesKey],
               !StreamingServiceStore.keys.bindKeysSavedAlone(to: StreamingServiceStore.services()) {
                // The next pass takes the list, once the device is unlocked.
                throw CocoaError(.fileReadNoPermission)
            }
            #endif
            replica.local = merged
            replica.acknowledged(remote, account: owner)
            persist()
            if changed {
                externalChangeCounter += 1
                NotificationCenter.default.post(name: .voiceSettingsChanged, object: nil)
            }
        }
        guard merged != remote else { return }
        // Save with the fetched change tag. If another device created the
        // record first, refetch before establishing any local baseline.
        record["payload"] = try JSONEncoder().encode(merged)
        _ = try await database.save(record)
        try Task.checkCancellation()
        replica.acknowledged(merged, account: owner)
        persist()
    }
}
