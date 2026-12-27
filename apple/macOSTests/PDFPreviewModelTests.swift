// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import PDFKit
import XCTest
@testable import KoeCode

/// The PDF preview's bar on a real `PDFView` with the four-page sample: «Fit» to the whole page
/// and leaving it with a zoom, going to a page, and the search with its matches.
@MainActor
final class PDFPreviewModelTests: XCTestCase {
    private var model: PDFPreviewModel!
    private var container: PDFPreviewContainer!

    override func setUp() async throws {
        let document = try XCTUnwrap(PDFDocument(data: FilePreviewSamples.pdf))
        XCTAssertEqual(document.pageCount, 4)
        model = PDFPreviewModel(document: document)
        // Too narrow for the thumbnails: the document takes the whole frame.
        container = PDFPreviewContainer(document: document)
        container.frame = CGRect(x: 0, y: 0, width: 400, height: 500)
        container.layoutSubtreeIfNeeded()
        model.attach(container.pdfView)
    }

    override func tearDown() async throws {
        model.detach()
        container = nil
        model = nil
    }

    private var pdfView: PDFView { container.pdfView }

    /// The observers get the view's notifications on the main queue.
    private func settle() async {
        await Task.yield()
        try? await Task.sleep(for: .milliseconds(50))
    }

    func testFitShowsTheWholePageAndAZoomLeavesIt() async throws {
        model.fitPage()
        XCTAssertTrue(model.fitsPage)
        let page = try XCTUnwrap(pdfView.currentPage)
        let size = page.bounds(for: pdfView.displayBox).size
        XCTAssertLessThanOrEqual(size.width * pdfView.scaleFactor, pdfView.bounds.width)
        XCTAssertLessThanOrEqual(size.height * pdfView.scaleFactor, pdfView.bounds.height)
        let fitted = pdfView.scaleFactor

        model.zoomIn()
        await settle()
        XCTAssertFalse(model.fitsPage)
        XCTAssertEqual(pdfView.scaleFactor, fitted * 1.25, accuracy: 0.001)
        model.zoomOut()
        XCTAssertEqual(pdfView.scaleFactor, fitted, accuracy: 0.001)
    }

    func testAFittedPageStaysFittedWhenTheViewGrows() {
        model.fitPage()
        let before = pdfView.scaleFactor
        container.onResize = { [weak model] in model?.viewResized() }
        container.frame = CGRect(x: 0, y: 0, width: 800, height: 1000)
        container.layoutSubtreeIfNeeded()
        XCTAssertTrue(model.fitsPage)
        XCTAssertGreaterThan(pdfView.scaleFactor, before)
    }

    func testGoingToAPageClampsTheNumber() async {
        model.goToPage(number: 3)
        await settle()
        XCTAssertEqual(model.pageIndex, 2)
        model.goToPage(number: 99)
        await settle()
        XCTAssertEqual(model.pageIndex, 3)
        model.goToPage(number: 0)
        await settle()
        XCTAssertEqual(model.pageIndex, 0)
    }

    func testSearchHighlightsEveryMatchAndReturnGoesToTheNext() {
        model.search("ACEITE")
        XCTAssertEqual(model.searchedText, "ACEITE")
        XCTAssertGreaterThan(model.matches.count, 1)
        XCTAssertEqual(model.matchIndex, 0)
        XCTAssertEqual(pdfView.highlightedSelections?.count, model.matches.count)
        XCTAssertEqual(currentHighlights, [0])

        model.search("ACEITE")
        XCTAssertEqual(model.matchIndex, 1)
        XCTAssertEqual(currentHighlights, [1])
        model.previousMatch()
        model.previousMatch()
        XCTAssertEqual(model.matchIndex, model.matches.count - 1)

        model.search("  ")
        XCTAssertNil(model.searchedText)
        XCTAssertNil(model.matchIndex)
        XCTAssertNil(pdfView.highlightedSelections)
    }

    /// The matches drawn in the current match's colour, by their place among the matches.
    private var currentHighlights: [Int] {
        let highlighted = pdfView.highlightedSelections ?? []
        return model.matches.indices.filter { index in
            highlighted.contains { $0 === model.matches[index] && $0.color == PDFPreviewModel.currentHighlight }
        }
    }

    func testASearchWithoutMatchesSaysSo() {
        model.search("sushi")
        XCTAssertEqual(model.searchedText, "sushi")
        XCTAssertTrue(model.matches.isEmpty)
        XCTAssertNil(model.matchIndex)
        XCTAssertNil(pdfView.highlightedSelections)
    }
}
