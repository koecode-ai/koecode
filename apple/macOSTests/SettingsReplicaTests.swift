// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

@MainActor
final class SettingsReplicaTests: XCTestCase {
    func testBootstrapDistinguishesMissingFromFactorySettings() {
        XCTAssertNil(SettingsReplica().merged(with: nil, account: "A"))
        let reset = SettingsReplica(owner: "A", baseline: ["volume": Data([1])])
        XCTAssertEqual(reset.merged(with: reset.baseline, account: "A"), [:])
        let local = ["language": Data("es".utf8)]
        let replica = SettingsReplica(local: local)
        XCTAssertEqual(replica.merged(with: nil, account: "A"), local)
        XCTAssertEqual(replica.merged(with: [:], account: "A"), [:])
        let remote = ["language": Data("en".utf8)]
        XCTAssertEqual(replica.merged(with: remote, account: "A"), remote)
    }

    func testInitialActivationAndNetworkPathOnlySyncOnceInEitherOrder() {
        for networkFirst in [true, false] {
            var state = SettingsSyncState()
            if networkFirst { XCTAssertTrue(state.networkChanged(online: true)) }
            XCTAssertFalse(state.activityChanged(active: true))
            if !networkFirst { XCTAssertTrue(state.networkChanged(online: true)) }
            XCTAssertFalse(state.activityChanged(active: false))
            XCTAssertTrue(state.activityChanged(active: true))
        }
    }

    func testOnlyInitialConnectionAndRecoveryStartNetworkSync() {
        var state = SettingsSyncState()
        XCTAssertTrue(state.networkChanged(online: true))
        state.owner = "A"
        XCTAssertFalse(state.networkChanged(online: true))
        XCTAssertFalse(state.networkChanged(online: false))
        XCTAssertTrue(state.networkChanged(online: true))
        XCTAssertEqual(state.owner, "A")
    }

    func testInvalidPayloadIsNeverTreatedAsFactorySettings() throws {
        XCTAssertThrowsError(try SettingsReplica.decodePayload(nil))
        XCTAssertThrowsError(try SettingsReplica.decodePayload(Data("broken".utf8)))
        XCTAssertEqual(try SettingsReplica.decodePayload(Data("{}".utf8)), [:])
    }

    func testZoneDeletionPersistsUntilAnEditForThatAccount() throws {
        var replica = SettingsReplica(local: ["volume": Data([1])], owner: "A", baseline: [:])
        replica.zoneDeleted(for: "A")
        let data = try JSONEncoder().encode(replica)
        var restored = try JSONDecoder().decode(SettingsReplica.self, from: data)
        restored.edited(for: "B")
        XCTAssertTrue(restored.deletedZones?.contains("A") == true)
        XCTAssertNil(restored.baseline)
        restored.edited(for: "A")
        XCTAssertFalse(restored.deletedZones?.contains("A") == true)
    }

    func testOfflineEditsSurviveRestartAndMergeOnlyIntoTheirAccount() throws {
        let old = Data([1]), edited = Data([2]), incoming = Data([3])
        let replica = SettingsReplica(local: ["volume": edited, "tone": old], owner: "A",
                                      baseline: ["volume": old, "tone": old, "language": old])
        let restored = try JSONDecoder().decode(SettingsReplica.self, from: JSONEncoder().encode(replica))
        let remote = ["volume": incoming, "language": old, "future": incoming]
        XCTAssertEqual(restored.merged(with: remote, account: "A"), ["volume": edited, "future": incoming])
        XCTAssertEqual(restored.merged(with: remote, account: "B"), remote)
    }

    func testAnEditAfterSeeingNoRecordSurvivesTheOneAnotherDeviceCreates() {
        var replica = SettingsReplica()
        XCTAssertNil(replica.merged(with: nil, account: "A"))
        replica.acknowledged([:], account: "A")
        XCTAssertNil(replica.merged(with: nil, account: "A"))
        replica.local["volume"] = Data([1])
        XCTAssertEqual(replica.merged(with: nil, account: "A"), ["volume": Data([1])])
        XCTAssertEqual(replica.merged(with: ["volume": Data([2]), "tone": Data([3])], account: "A"),
                       ["volume": Data([1]), "tone": Data([3])])
    }

    func testOptionalLanguageCanBeClearedIndependentlyOfVolume() {
        let settings = CloudSettingsService.shared
        let language = settings.ttsLanguage
        let volume = settings.feedbackVolume
        defer {
            settings.ttsLanguage = language
            settings.feedbackVolume = volume
        }
        settings.ttsLanguage = "es"
        settings.feedbackVolume = 0.25
        XCTAssertEqual(settings.ttsLanguage, "es")
        settings.ttsLanguage = nil
        XCTAssertNil(settings.ttsLanguage)
        XCTAssertEqual(settings.feedbackVolume, 0.25)
        settings.feedbackVolume = 0.8
        XCTAssertEqual(settings.feedbackVolume, 0.8)
    }
}
