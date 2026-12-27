// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// When the iPad places a session's page (`WebPageArrivals`): on the agent's request, or the first time the session
/// shows with its page since the app started; never only because the user comes back to the session.
final class WebPageArrivalsTests: XCTestCase {
    private let koe = UUID()
    private let other = UUID()

    func testComingBackToASessionDoesNotPlaceItsPageAgain() {
        var arrivals = WebPageArrivals()
        XCTAssertTrue(arrivals.shows(koe, hasPage: true), "the first time since the app started")
        XCTAssertFalse(arrivals.shows(other, hasPage: false))
        XCTAssertFalse(arrivals.shows(koe, hasPage: true), "back to Koe: the tab the user was on stays")
    }

    func testTheAgentsRequestPlacesThePageOnScreenAtOnce() {
        var arrivals = WebPageArrivals()
        _ = arrivals.shows(koe, hasPage: true)
        XCTAssertTrue(arrivals.agentAsked(for: koe, onScreen: koe, hasPage: true))
        XCTAssertFalse(arrivals.shows(koe, hasPage: true), "placed once, not again on the next show")
    }

    func testARequestForAnotherSessionWaitsUntilItShows() {
        var arrivals = WebPageArrivals()
        _ = arrivals.shows(koe, hasPage: true)
        XCTAssertFalse(arrivals.agentAsked(for: koe, onScreen: other, hasPage: true))
        XCTAssertTrue(arrivals.shows(koe, hasPage: true), "its agent asked while it was off screen")
        XCTAssertFalse(arrivals.shows(koe, hasPage: true))
    }

    /// At launch the engine's state may come after the view: a session shown before its page is known still gets it
    /// placed when the page arrives, once.
    func testAPageThatArrivesAfterTheFirstShowIsPlacedOnce() {
        var arrivals = WebPageArrivals()
        XCTAssertFalse(arrivals.shows(koe, hasPage: false))
        XCTAssertTrue(arrivals.shows(koe, hasPage: true))
        XCTAssertFalse(arrivals.shows(koe, hasPage: true))
    }

    /// The engine clears the session's page before `webview.open`: a request that finds the session
    /// on screen without its page waits for it instead of being spent.
    func testARequestOnScreenWithoutItsPageWaitsForIt() {
        var arrivals = WebPageArrivals()
        _ = arrivals.shows(koe, hasPage: true)
        XCTAssertFalse(arrivals.agentAsked(for: koe, onScreen: koe, hasPage: false))
        XCTAssertTrue(arrivals.shows(koe, hasPage: true), "the page came: the request is placed")
        XCTAssertFalse(arrivals.shows(koe, hasPage: true))
    }

    /// A page that went (the engine's clearing reaching the iPad after the agent's request): the next one is a new page.
    func testAPageThatWentMakesTheNextOneNew() {
        var arrivals = WebPageArrivals()
        XCTAssertTrue(arrivals.shows(koe, hasPage: true))
        XCTAssertFalse(arrivals.shows(koe, hasPage: true))
        arrivals.pageWent(koe)
        XCTAssertTrue(arrivals.shows(koe, hasPage: true))
        XCTAssertFalse(arrivals.shows(koe, hasPage: true), "back to the session afterwards: it stays")
    }

    func testAClosedPageIsNotPlaced() {
        var arrivals = WebPageArrivals()
        XCTAssertFalse(arrivals.agentAsked(for: koe, onScreen: other, hasPage: true))
        XCTAssertFalse(arrivals.shows(koe, hasPage: false), "closed before its session showed")
    }
}
