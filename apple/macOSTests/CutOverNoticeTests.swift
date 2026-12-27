// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Testing
@testable import KoeCode

/// The notices after a cut-over.
@MainActor
@Suite("Cut-over notices")
struct CutOverNoticeTests {
    private func succeeded(hadIdentity: Bool, keyExported: Bool, pairedDevices: Int? = nil) -> CutOverResult {
        var result = CutOverResult()
        result.completed = CutOverStep.allCases
        result.hadIdentity = hadIdentity
        result.keyExported = keyExported
        result.pairedDevices = pairedDevices
        return result
    }

    @Test(arguments: CutOverStep.allCases)
    func aFailureNamesItsStepAndTheRetry(step: CutOverStep) throws {
        var result = CutOverResult()
        result.completed = CutOverStep.allCases.filter { $0 < step }
        result.failure = CutOverFailure(step: step, reason: "injected")
        let notice = try #require(CutOverNotice.notices(for: result).first)
        #expect(CutOverNotice.notices(for: result).count == 1)
        #expect(notice.kind == .failed(step))
        #expect(notice.title == L10n.cutOverFailedTitle)
        #expect(notice.message == L10n.cutOverFailedMessage(step: step.rawValue, what: step.localizedName))
        #expect(notice.message.contains(step.localizedName))
        #expect(notice.message.contains("\(step.rawValue)"))
    }

    @Test func aKeyThatDidNotGoAsksToPairAgain() throws {
        let notices = CutOverNotice.notices(for: succeeded(hadIdentity: true, keyExported: false))
        #expect(notices.map(\.kind) == [.pairAgain])
        #expect(notices.first?.title == L10n.cutOverRepairTitle)
        #expect(notices.first?.message == L10n.cutOverRepairMessage)
    }

    @Test func nothingToTellOtherwise() {
        #expect(CutOverNotice.notices(for: succeeded(hadIdentity: true, keyExported: true)).isEmpty)
        // No identity: nothing was paired, so nothing to pair again.
        #expect(CutOverNotice.notices(for: succeeded(hadIdentity: false, keyExported: false)).isEmpty)
        var cut = CutOverResult()
        cut.completed = [.legacyImport, .identity]
        cut.abandoned = true
        #expect(CutOverNotice.notices(for: cut).isEmpty)
    }

    // MARK: Update the iPhones and iPads

    /// A cut-over that went well on a Mac with paired devices asks to update them.
    @Test func pairedDevicesAreAskedToUpdate() throws {
        let notices = CutOverNotice.notices(for: succeeded(hadIdentity: true, keyExported: true, pairedDevices: 2))
        #expect(notices.map(\.kind) == [.updateDevices])
        let notice = try #require(notices.first)
        #expect(notice.title == L10n.cutOverUpdateDevicesTitle)
        #expect(notice.message == L10n.cutOverUpdateDevicesMessage)
        #expect(!notice.title.isEmpty && !notice.title.hasPrefix("cut_over_"))
        #expect(!notice.message.isEmpty && !notice.message.hasPrefix("cut_over_"))
    }

    /// With the key left behind: update first, then pair again; neither says otherwise.
    @Test func aKeyLeftBehindAsksToUpdateThenToPairAgain() {
        let notices = CutOverNotice.notices(for: succeeded(hadIdentity: true, keyExported: false, pairedDevices: 1))
        #expect(notices.map(\.kind) == [.updateDevices, .pairAgain])
    }

    /// No update notice after a failure, nor on a Mac without paired devices.
    @Test func noUpdateNoticeWithoutDevicesOrAfterAFailure() {
        for devices in [nil, 0] {
            #expect(CutOverNotice.notices(for: succeeded(hadIdentity: true, keyExported: true,
                                                         pairedDevices: devices)).isEmpty)
        }
        var failed = succeeded(hadIdentity: true, keyExported: true, pairedDevices: 3)
        failed.completed = [.legacyImport, .identity]
        failed.failure = CutOverFailure(step: .koe, reason: "injected")
        #expect(CutOverNotice.notices(for: failed).map(\.kind) == [.failed(.koe)])

        var cut = succeeded(hadIdentity: true, keyExported: true, pairedDevices: 3)
        cut.completed = [.legacyImport, .identity]
        cut.abandoned = true
        #expect(CutOverNotice.notices(for: cut).isEmpty)
    }

    /// A Mac already moved to the engine gets no result, so nothing to tell.
    @Test func aDoneCutOverHasNothingToTell() async {
        let name = "ai.koecode.tests.cutover-notice.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defer { defaults.removePersistentDomain(forName: name) }
        CutOverLaunchTests.Probe.seedOldApp(in: defaults)
        EngineLaunch.markDone(in: defaults)
        let probe = CutOverLaunchTests.Probe()
        for conditions in [CutOverLaunchTests.release, CutOverLaunchTests.debug] {
            let result = await EngineLaunch.launch(probe.environment(defaults), conditions: conditions,
                                                   gate: CutOverGate())
            #expect(result == nil)
        }
        #expect(probe.engineAsked == 0)
    }

    /// The count read from `trusted_devices.json`: its entries, none for a missing or
    /// unreadable file.
    @Test func pairedDevicesAreCountedFromTheFile() throws {
        let device = CertificateService.TrustedDevice(id: UUID(), name: "iPhone", certificateDER: Data([1, 2]),
                                                      addedAt: Date())
        let two = try JSONEncoder().encode([device, device])
        #expect(CutOverResult.pairedDeviceCount(in: two) == 2)
        #expect(CutOverResult.pairedDeviceCount(in: Data("[]".utf8)) == 0)
        #expect(CutOverResult.pairedDeviceCount(in: nil) == 0)
        #expect(CutOverResult.pairedDeviceCount(in: Data("not json".utf8)) == 0)
    }

    @Test func everyStepHasItsOwnName() {
        let names = CutOverStep.allCases.map(\.localizedName)
        #expect(Set(names).count == names.count)
        #expect(!names.contains { $0.isEmpty || $0.hasPrefix("cut_over_") })
    }
}
