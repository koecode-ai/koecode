// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// Buying on the Mac (`ProBuying`) against the shared app simulator
/// (`BillingLocal`): the sign-in first (which opens the account of a new address), «Get Pro», the fake
/// payment, the same `ProAccount` with Pro, «Manage Subscription», the wait after Checkout, and the check
/// that only Stripe's two pages open. Pages are handed to a recorder instead of the browser.
@MainActor
final class ProBuyingTests: XCTestCase {
    private var billing: BillingLocal!
    private var opened: [URL] = []

    override func setUp() async throws {
        billing = try BillingLocal()
        opened = []
    }

    override func tearDown() async throws {
        billing?.stop()
        billing = nil
    }

    private func installation() throws -> ProAccount {
        ProAccount(config: try billing.config, store: MemoryItems(), platform: "macos", label: "Test Mac")
    }

    private func buying(_ account: ProAccount) -> ProBuying {
        ProBuying(account: account, schedule: .init(first: .milliseconds(50), factor: 1.5, longest: .milliseconds(200))) {
            [weak self] url in self?.opened.append(url)
        }
    }

    private func until(_ condition: () -> Bool, _ message: String) async throws {
        let deadline = Date().addingTimeInterval(20)
        while !condition() && Date() < deadline { try await Task.sleep(for: .milliseconds(50)) }
        XCTAssertTrue(condition(), message)
    }

    private func signIn(_ account: ProAccount, _ email: String) async throws {
        await account.startSignIn(email: email)
        await account.finishSignIn(code: try await billing.code(for: email))
        XCTAssertNil(account.failure)
    }

    /// Signed out, nothing is bought: the Mac signs in first, which opens the account of a new address,
    /// and then «Get Pro» opens Checkout on that account.
    func testTheMacSignsInBeforeItBuys() async throws {
        let account = try installation()
        let buying = buying(account)
        XCTAssertEqual(account.state, .signedOut)
        await buying.getPro(.monthly)
        XCTAssertEqual(buying.phase, .failed(.other), "no checkout without a session")
        XCTAssertTrue(opened.isEmpty)

        let email = "buyer@example.com"
        try await signIn(account, email)
        XCTAssertEqual(account.state, .noPro, "a new address's account, without Pro")

        XCTAssertEqual(account.answer?.trialAvailable, true)
        let client = try XCTUnwrap(account.serviceClient)
        let prices = try await client.prices()
        XCTAssertGreaterThan(prices.monthly.amount, 0)
        XCTAssertGreaterThan(prices.yearly.amount, 0)
        await buying.getPro(.monthly)
        XCTAssertEqual(buying.phase, .waiting)
        let page = try XCTUnwrap(opened.first, "Checkout was opened")
        buying.reopen()
        XCTAssertEqual(opened.popLast(), page)
        XCTAssertEqual(opened.count, 1)
        XCTAssertEqual(page.scheme, "https")
        XCTAssertEqual(page.host, "checkout.stripe.com")

        // Before the payment the account has no Pro: still waiting.
        try await Task.sleep(for: .milliseconds(300))
        XCTAssertEqual(buying.phase, .waiting)
        XCTAssertEqual(account.state, .noPro)

        try await billing.completeCheckout(url: page, email: email)
        try await until({ account.state == .pro }, "the same account has Pro after the payment")
        XCTAssertEqual(account.answer?.email, email)
        XCTAssertEqual(account.answer?.devices.map(\.platform), ["macos"], "one installation: no second account")
        XCTAssertNotNil(account.pushProof)
        try await until({ buying.phase == .idle }, "waiting ends with Pro")

        // With Pro, buying again is refused; the portal opens on billing.stripe.com.
        await buying.getPro(.yearly)
        XCTAssertEqual(buying.phase, .failed(.alreadyEntitled))
        XCTAssertEqual(account.state, .pro)
        await buying.manage()
        XCTAssertEqual(buying.phase, .idle)
        XCTAssertEqual(opened.count, 2)
        XCTAssertEqual(opened.last?.scheme, "https")
        XCTAssertEqual(opened.last?.host, "billing.stripe.com")
    }

    /// A refusal that is not transient ends the wait: the installation signed out from another app.
    func testTheWaitStopsWhenTheInstallationIsSignedOut() async throws {
        let email = "gone@example.com"
        let account = try installation()
        try await signIn(account, email)
        let buying = buying(account)
        await buying.getPro(.monthly)
        XCTAssertEqual(buying.phase, .waiting)

        let other = try installation()
        try await signIn(other, email)
        await other.signOutEverywhere()
        try await until({ buying.phase == .failed(.other) }, "the wait stops")
        XCTAssertFalse(account.signedIn)
    }

    func testCheckoutPollingCadence() {
        let schedule = ProBuying.Schedule.checkout
        let asks = schedule.asks(within: .seconds(30 * 60))
        XCTAssertLessThanOrEqual(asks, 60, "at most two calls per minute on average")
        XCTAssertGreaterThanOrEqual(asks, 5, "it still asks often enough to unlock soon after paying")
        XCTAssertEqual(schedule.delay(after: nil), schedule.first)
        XCTAssertEqual(schedule.delay(after: schedule.longest), schedule.longest)
    }

    func testGetProSignedInWithoutProUnlocks() async throws {
        let email = "lapsed@example.com"
        let accountID = try await billing.checkout(email: email)
        try await billing.setSubscription(accountID, status: "canceled")
        let account = try installation()
        try await signIn(account, email)
        XCTAssertEqual(account.state, .noPro)

        XCTAssertEqual(account.answer?.subscription, "ended")
        XCTAssertEqual(account.answer?.trialAvailable, false)
        let buying = buying(account)
        await buying.getPro(.yearly)
        XCTAssertEqual(buying.phase, .waiting)
        let page = try XCTUnwrap(opened.first)
        XCTAssertEqual(page.host, "checkout.stripe.com")
        try await billing.completeCheckout(url: page, email: email)
        try await until({ account.state == .pro }, "the signed-in account has Pro after the payment")
        try await until({ buying.phase == .idle }, "waiting ends with Pro")
    }

    func testUnknownPlanIsAUserText() {
        XCTAssertEqual(ProBuying.failure(ProServiceError.refused("unknown_plan")), .unknownPlan)
        XCTAssertEqual(ProBuying.failure(ProServiceError.refused("not_offered")), .notOffered)
        XCTAssertEqual(ProBuying.failure(ProServiceError.refused("already_entitled")), .alreadyEntitled)
        XCTAssertEqual(ProBuying.failure(ProServiceError.refused("stripe_unavailable")), .stripeUnavailable)
        XCTAssertEqual(ProBuying.failure(ProServiceError.refused(ProBuying.untrustedPage)), .untrustedPage)
        XCTAssertEqual(ProBuying.failure(ProServiceError.unreachable), .unreachable)
        for failure in [ProBuying.Failure.notOffered, .alreadyEntitled, .unknownPlan, .stripeUnavailable,
                        .untrustedPage, .noPayment] {
            let text = ProBuying.text(failure)
            XCTAssertFalse(text.isEmpty)
            XCTAssertFalse(text.hasPrefix("buying_"), "\(failure) has a text in the table")
        }
    }

    func testOnlyStripesPagesOpen() {
        XCTAssertNotNil(ProStripePage.checkout.url("https://checkout.stripe.com/c/pay/cs_test_a1#fid"))
        XCTAssertNotNil(ProStripePage.checkout.url("https://CHECKOUT.stripe.com/c/pay/cs_test_a1"))
        XCTAssertNotNil(ProStripePage.portal.url("https://billing.stripe.com/p/session/test_a1"))
        XCTAssertNotNil(ProStripePage.portal.url("https://billing.stripe.com:443/p/session/test_a1"))

        let refusedCheckout = [
            "http://checkout.stripe.com/c/pay/cs_test_a1",
            "https://billing.stripe.com/p/session/test_a1",
            "https://checkout.stripe.com.evil.io/c/pay/cs_test_a1",
            "https://evilcheckout.stripe.com/c/pay",
            "https://checkout.stripe.co/c/pay",
            "https://stripe.com/c/pay",
            "https://checkout.stripe.com@evil.io/c/pay",
            "https://user:pass@checkout.stripe.com/c/pay",
            "https://evil.io/#@checkout.stripe.com",
            "https://evil.io/?u=https://checkout.stripe.com/",
            "https://checkout.stripe.com:8443/c/pay",
            "javascript:alert(1)//checkout.stripe.com",
            "file:///checkout.stripe.com",
            "checkout.stripe.com/c/pay",
            "",
        ]
        for text in refusedCheckout {
            XCTAssertNil(ProStripePage.checkout.url(text), text)
        }
        let refusedPortal = [
            "http://billing.stripe.com/p/session/a",
            "https://checkout.stripe.com/c/pay/cs_test_a1",
            "https://billing.stripe.com.evil.io/p/session/a",
            "https://billing.stripe.com@evil.io/p/session/a",
            "https://a:b@billing.stripe.com/p/session/a",
            "https://dashboard.stripe.com/p/session/a",
        ]
        for text in refusedPortal {
            XCTAssertNil(ProStripePage.portal.url(text), text)
        }
    }

    func testAnUntrustedPageIsNeverOpened() async throws {
        // A service answering with a page that is not Stripe's: refused, nothing opened.
        UntrustedPage.answer = #"{"url":"https://checkout.stripe.com.evil.io/c/pay/cs_test","expires_at":1}"#
        let configuration = URLSessionConfiguration.ephemeral
        configuration.protocolClasses = [UntrustedPage.self]
        let faked = ProAccount(config: try billing.config, store: MemoryItems(), platform: "macos",
                               label: nil, session: URLSession(configuration: configuration))
        await faked.startSignIn(email: "faked@example.com")
        await faked.finishSignIn(code: "123456")
        XCTAssertTrue(faked.signedIn)
        let fakedBuying = ProBuying(account: faked, open: { [weak self] in self?.opened.append($0) })
        await fakedBuying.getPro(.monthly)
        XCTAssertEqual(fakedBuying.phase, .failed(.untrustedPage))
        UntrustedPage.answer = #"{"url":"http://billing.stripe.com/p/session/a"}"#
        await fakedBuying.manage()
        XCTAssertEqual(fakedBuying.phase, .failed(.untrustedPage))
        XCTAssertTrue(opened.isEmpty)
    }
}

/// A service that signs anyone in and hands out a page that is not Stripe's (`answer`), status 200.
private final class UntrustedPage: URLProtocol {
    nonisolated(unsafe) static var answer = ""

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let response = HTTPURLResponse(url: request.url!, statusCode: 200, httpVersion: nil,
                                       headerFields: ["Content-Type": "application/json"])!
        let body = switch request.url?.path {
        case "/v1/app/login/start": #"{"expires_at":1}"#
        case "/v1/app/login/finish": #"{"account":{"email":"faked@example.com","pro":false,"devices":[],"server_time":1}}"#
        default: Self.answer
        }
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}
