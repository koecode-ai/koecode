// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import OSLog
import XCTest
@testable import KoeCode

/// The app's account (`ProAccount`) against the shared app simulator (`BillingLocal`):
/// signing in with an address and a mailed code, the Pro state from the verified proof, signing out,
/// the limit of installations, the service stopped and a clock ahead. Each installation has a store in
/// memory, so nothing touches the test host's keychain.
@MainActor
final class ProAccountTests: XCTestCase {
    private var billing: BillingLocal!

    override func setUp() async throws {
        billing = try BillingLocal()
    }

    override func tearDown() async throws {
        billing?.stop()
        billing = nil
    }

    /// A clock the test moves.
    private final class Clock: @unchecked Sendable {
        var offset: TimeInterval = 0
        func now() -> Date { Date().addingTimeInterval(offset) }
    }

    private func installation(platform: String = "macos", store: SecureItemStore = MemoryItems(),
                              clock: Clock = Clock()) throws -> ProAccount {
        ProAccount(config: try billing.config, store: store, platform: platform, label: "Test \(platform)",
                   clock: { clock.now() })
    }

    /// Signs `account` in to `email`'s account; the code it used.
    @discardableResult
    private func signIn(_ account: ProAccount, _ email: String, previous: String? = nil) async throws -> String {
        await account.startSignIn(email: email)
        XCTAssertNil(account.failure)
        XCTAssertEqual(account.step, .code(email))
        let code = try await billing.code(for: email, notAgain: previous)
        await account.finishSignIn(code: code)
        return code
    }

    func testSignInWithProAndSignOut() async throws {
        let email = "ana@example.com"
        try await billing.checkout(email: email)
        let store = MemoryItems()
        let account = try installation(store: store)
        XCTAssertEqual(account.state, .signedOut)

        await account.startSignIn(email: "  \(email) ")
        XCTAssertEqual(account.step, .code(email), "the address is trimmed")
        let code = try await billing.code(for: email)
        await account.finishSignIn(code: code)
        XCTAssertNil(account.failure)
        XCTAssertEqual(account.state, .pro)
        XCTAssertTrue(account.hasPush, "the plan's proof lists push too")
        XCTAssertNotNil(account.pushProof)
        XCTAssertEqual(account.answer?.email, email)
        XCTAssertNotNil(account.proofExpiresAt)
        XCTAssertNotNil(account.answer?.renewsAt, "the date the app shows")
        let mine = account.answer?.devices.filter { $0.this == true }.map(\.id) ?? []
        XCTAssertEqual(mine, [try XCTUnwrap(account.installationID)])

        // A new app start reads the stored account and is still Pro.
        let restarted = try installation(store: store)
        XCTAssertEqual(restarted.state, .pro)

        await account.signOut()
        XCTAssertEqual(account.state, .signedOut)
        XCTAssertNil(account.answer)
        XCTAssertEqual(store.itemNames, ["installation-key"], "signing out keeps the key and drops the account")
        let again = try installation(store: store)
        XCTAssertEqual(again.state, .signedOut)
    }

    /// A phone only enters an account that exists: an address with none gets the same answer, no code
    /// and no account, and any code is wrong.
    func testAPhoneSignInToAnUnknownAddressOpensNothing() async throws {
        try await billing.checkout(email: "known@example.com")
        let known = try installation(platform: "ios")
        let unknown = try installation(platform: "ios")
        await known.startSignIn(email: "known@example.com")
        await unknown.startSignIn(email: "nobody@example.com")
        XCTAssertNil(known.failure)
        XCTAssertNil(unknown.failure)
        XCTAssertEqual(unknown.step, .code("nobody@example.com"), "the same answer as a known address")
        XCTAssertFalse(unknown.isComputer)
        _ = try await billing.code(for: "known@example.com")
        await unknown.finishSignIn(code: "123456")
        XCTAssertEqual(unknown.failure, .wrongCode)
        XCTAssertEqual(unknown.state, .signedOut)
    }

    /// The Mac signs in before it buys: the code goes to an address with no account too, and the right
    /// code opens its account, without Pro. A phone then signs in to that account like to any.
    func testTheMacsSignInOpensTheAccountOfANewAddress() async throws {
        let email = "new@example.com"
        let mac = try installation(platform: "macos")
        XCTAssertTrue(mac.isComputer)
        let code = try await signIn(mac, email)
        XCTAssertNil(mac.failure)
        XCTAssertTrue(mac.signedIn)
        XCTAssertEqual(mac.state, .noPro, "an account without a subscription")
        XCTAssertEqual(mac.answer?.email, email)
        XCTAssertFalse(mac.hasPush)

        let phone = try installation(platform: "ios")
        try await signIn(phone, email, previous: code)
        XCTAssertNil(phone.failure)
        XCTAssertEqual(phone.state, .noPro)
        XCTAssertEqual(Set(phone.answer?.devices.map(\.platform) ?? []), ["macos", "ios"], "the same account")
    }

    /// A Mac's wrong code opens nothing: the address still has no account for a phone.
    func testTheMacsWrongCodeOpensNoAccount() async throws {
        let email = "wrong@example.com"
        let mac = try installation(platform: "macos")
        await mac.startSignIn(email: email)
        let code = try await billing.code(for: email)
        await mac.finishSignIn(code: code == "000000" ? "111111" : "000000")
        XCTAssertEqual(mac.failure, .wrongCode)
        XCTAssertFalse(mac.signedIn)

        let phone = try installation(platform: "ios")
        await phone.startSignIn(email: email)
        await phone.finishSignIn(code: code)
        XCTAssertEqual(phone.failure, .wrongCode, "no account was opened")
    }

    /// A code is exactly six digits, as the contract has it; spaces and dashes are dropped.
    func testACodeIsSixDigits() {
        for good in ["123456", "123 456", "123-456", " 123456 "] {
            XCTAssertTrue(ProAccount.isCode(good), good)
            XCTAssertEqual(ProAccount.normalizedCode(good), "123456", good)
        }
        for bad in ["12345", "1234567", "12345678", "12345a", "abcdef", "١٢٣٤٥٦", ""] {
            XCTAssertFalse(ProAccount.isCode(bad), bad)
        }
    }

    func testAWrongOrExpiredCodeIsOneError() async throws {
        let email = "bo@example.com"
        try await billing.checkout(email: email)
        let account = try installation()
        await account.startSignIn(email: email)
        let code = try await billing.code(for: email)
        let wrong = code == "000000" ? "111111" : "000000"
        await account.finishSignIn(code: wrong)
        XCTAssertEqual(account.failure, .wrongCode)
        XCTAssertEqual(account.state, .signedOut)

        // A code from an earlier request is no longer the live one: the same error.
        await account.startSignIn(email: email)
        _ = try await billing.code(for: email, notAgain: code)
        await account.finishSignIn(code: code)
        XCTAssertEqual(account.failure, .wrongCode)
        XCTAssertEqual(account.state, .signedOut)
    }

    func testEveryStateShowsTheServicesAnswer() async throws {
        let email = "cy@example.com"
        let accountID = try await billing.checkout(email: email)
        let account = try installation()
        try await signIn(account, email)
        XCTAssertEqual(account.state, .pro)
        for status in ["active", "trialing", "canceled"] {
            try await billing.setSubscription(accountID, status: status)
            await account.refresh()
            let answer = try XCTUnwrap(account.answer, status)
            XCTAssertEqual(account.state, answer.pro ? .pro : .noPro, status)
            XCTAssertEqual(answer.proof != nil, answer.pro, status)
        }
    }

    /// The same code replaces the selected installation. A phone can then remove another one.
    func testTheSixthSignInIsRefusedWithTheDevices() async throws {
        let email = "dee@example.com"
        try await billing.checkout(email: email)
        var installations: [ProAccount] = []
        var code: String?
        for platform in ["macos", "ios", "ipados", "ios", "ios"] {
            let account = try installation(platform: platform)
            code = try await signIn(account, email, previous: code)
            XCTAssertEqual(account.state, .pro, platform)
            installations.append(account)
        }
        let sixth = try installation(platform: "macos")
        code = try await signIn(sixth, email, previous: code)
        guard case .installationLimit(let limit, let devices) = sixth.failure else {
            return XCTFail("refused with the devices, got \(String(describing: sixth.failure))")
        }
        XCTAssertEqual(limit, 5)
        XCTAssertEqual(Set(devices.map(\.id)), Set(installations.compactMap(\.installationID)))
        XCTAssertEqual(sixth.state, .signedOut)

        await sixth.finishSignIn(code: try XCTUnwrap(code), replacing: try XCTUnwrap(installations[2].installationID))
        XCTAssertEqual(sixth.state, .pro)
        await installations[2].refresh()
        XCTAssertEqual(installations[2].state, .signedOut)

        // The phone removes another phone.
        let firstPhone = installations[1]
        let phone = installations[4]
        await firstPhone.refreshForSettings()
        XCTAssertEqual(firstPhone.answer?.devices.count, 5)
        await firstPhone.removeDevice(try XCTUnwrap(phone.installationID))
        XCTAssertNil(firstPhone.failure)
        XCTAssertEqual(firstPhone.answer?.devices.count, 4)
        await phone.refresh()
        XCTAssertEqual(phone.state, .signedOut, "a removed installation is signed out")

        XCTAssertNil(sixth.failure)
    }

    func testConsumedCodeDoesNotOfferReplacement() async throws {
        var requests = 0
        do {
            _ = try await ProAccount.finishAttempt(replacing: nil) { id in
                XCTAssertNil(id)
                requests += 1
                if requests == 1 {
                    let device = ProDevice(id: "old", platform: "ios", label: nil, lastActive: nil, this: nil)
                    throw ProServiceError.installationLimit(limit: 5, devices: [device])
                }
                throw ProServiceError.wrongCode
            }
            XCTFail("No sign-in on an old service at capacity")
        } catch ProServiceError.installationLimit(let limit, let devices) {
            XCTAssertEqual(requests, 2)
            XCTAssertEqual(limit, 5)
            XCTAssertTrue(devices.isEmpty)
        }
    }

    func testLegacyPhoneOnlyControlsItsOwnSession() throws {
        let phone = try installation(platform: "ios")
        phone.showForDemo(.legacy)
        let other = try XCTUnwrap(phone.answer?.devices.last)
        XCTAssertFalse(phone.canRemove(other))
        phone.showForDemo(.pro)
        XCTAssertTrue(phone.canRemove(other))
        XCTAssertFalse(phone.canRemove(try XCTUnwrap(phone.answer?.devices.first)))
    }

    func testLegacyAccountAnswer() throws {
        let answer = try XCTUnwrap(ProAccountAnswer.parse(["server_time": 42, "pro": false]))
        XCTAssertNil(answer.subscription)
        XCTAssertNil(answer.trialAvailable)
        XCTAssertNil(ProPrices(["options": []]))
        let partial: [String: Any] = ["currency": "eur", "tax": "inclusive", "plans": [
            ["key": "monthly", "amount": 399, "interval": "month"]
        ]]
        XCTAssertNil(ProPrices(["options": [partial]]))
    }

    func testSignOutEverywhereEndsEveryInstallation() async throws {
        let email = "eve@example.com"
        try await billing.checkout(email: email)
        let first = try installation()
        let second = try installation(platform: "ios")
        let code = try await signIn(first, email)
        try await signIn(second, email, previous: code)
        XCTAssertEqual(second.state, .pro)
        await first.signOutEverywhere()
        XCTAssertEqual(first.state, .signedOut)
        await second.refresh()
        XCTAssertEqual(second.state, .signedOut)
    }

    /// With the service stopped, the stored proof keeps Pro until it expires, then the app says the
    /// service cannot be reached, not «no Pro».
    func testTheServiceStoppedPastTheProofsExpiryIsUnreachable() async throws {
        let email = "fay@example.com"
        try await billing.checkout(email: email)
        let clock = Clock()
        let account = try installation(clock: clock)
        try await signIn(account, email)
        let expiry = try XCTUnwrap(account.proofExpiresAt)
        billing.stop()

        clock.offset = expiry.timeIntervalSinceNow - 60
        await account.refresh()
        XCTAssertEqual(account.state, .pro, "the proof still counts")

        clock.offset = expiry.timeIntervalSinceNow + 1
        await account.refresh()
        XCTAssertEqual(account.state, .unreachable)
        XCTAssertTrue(account.signedIn, "still signed in")
    }

    /// Pro ends when its proof does, not at the next 12-hour refresh: the account asks the service when
    /// the proof stops counting, and without an answer it is unreachable.
    func testTheAccountAsksAgainWhenTheProofStopsCounting() async throws {
        let email = "ida@example.com"
        try await billing.checkout(email: email)
        let clock = Clock()
        let account = try installation(clock: clock)
        try await signIn(account, email)
        let expiry = try XCTUnwrap(account.proofExpiresAt)
        billing.stop()

        // A second before the proof stops counting, with nothing else asking the service.
        clock.offset = expiry.timeIntervalSinceNow - 1
        account.recompute()
        XCTAssertEqual(account.state, .pro)
        let deadline = Date().addingTimeInterval(10)
        while account.state == .pro, Date() < deadline { try await Task.sleep(for: .milliseconds(50)) }
        XCTAssertEqual(account.state, .unreachable, "asked the service at the proof's end")
        XCTAssertNil(account.proofExpiresAt)
    }

    /// A device clock far ahead of the service's: the fresh proof looks expired, and the app says the
    /// date is wrong instead of «no Pro».
    func testAClockAheadIsClockWrong() async throws {
        let email = "gil@example.com"
        try await billing.checkout(email: email)
        let clock = Clock()
        let account = try installation(clock: clock)
        try await signIn(account, email)
        XCTAssertEqual(account.state, .pro)
        clock.offset = 100 * 3600
        await account.refresh()
        XCTAssertEqual(account.state, .clockWrong)
    }

    /// No account and no service: the account stays signed out, and asking for a code says the service
    /// cannot be reached. Nothing else of the app depends on it.
    func testNoServiceAndNoAccount() async throws {
        let config = try billing.config
        billing.stop()
        let account = ProAccount(config: config, store: MemoryItems(), platform: "macos", label: nil)
        XCTAssertEqual(account.state, .signedOut)
        await account.refresh()
        XCTAssertEqual(account.state, .signedOut)
        await account.startSignIn(email: "hal@example.com")
        XCTAssertEqual(account.failure, .unreachable)
        XCTAssertEqual(account.step, .address)
    }

    /// After a sign-in, neither the address, the code nor the key reach a log or plain settings.
    func testTheAddressCodeAndKeyReachNoLogOrSettings() async throws {
        let email = "ivy-private@example.com"
        try await billing.checkout(email: email)
        let started = Date()
        let account = try installation()
        let code = try await signIn(account, email)
        XCTAssertEqual(account.state, .pro)
        let fingerprint = try XCTUnwrap(account.installationID)
        let secrets = [email, code, fingerprint]

        let defaults = UserDefaults.standard.dictionaryRepresentation().description
        for secret in secrets { XCTAssertFalse(defaults.contains(secret), "plain settings hold a secret") }

        let store = try OSLogStore(scope: .currentProcessIdentifier)
        let entries = try store.getEntries(at: store.position(date: started))
        var lines = 0
        for case let entry as OSLogEntryLog in entries where entry.subsystem == DiagnosticNames.logSubsystem {
            lines += 1
            for secret in secrets { XCTAssertFalse(entry.composedMessage.contains(secret), entry.composedMessage) }
        }
        XCTAssertGreaterThan(lines, 0, "the account logged its state")
    }
}
