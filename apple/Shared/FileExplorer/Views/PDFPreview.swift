// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A PDF in the Files panel's viewer area, with PDFKit's `PDFView`: zoom with a pinch (the
// trackpad on the Mac) and with the bar's buttons, «Fit» to the whole page, the page shown and
// a field to go to another, text search with its matches highlighted and, on the Mac, the
// pages' thumbnails at the side. Read-only, like every preview of the panel. A file PDFKit
// cannot open, or one locked with a password, goes to Quick Look, which asks for it.

import Combine
import PDFKit
import SwiftUI

struct PDFPreview: View {
    /// The file to show: the project's own (the Mac's engine) or a copy in the caches.
    let fileURL: URL

    var body: some View {
        if let document = PDFDocument(url: fileURL), !document.isLocked {
            PDFDocumentPreview(document: document)
                .accessibilityElement(children: .contain)
                .accessibilityLabel(L10n.filesPreviewOf(name: fileURL.lastPathComponent))
        } else {
            QuickLookPreview(fileURL: fileURL)
        }
    }
}

/// What the bar shows and asks of the `PDFView`: the page, the fit and the search.
@MainActor
final class PDFPreviewModel: ObservableObject {
    let document: PDFDocument
    /// The page shown, from zero.
    @Published private(set) var pageIndex = 0
    /// Whether the scale is the bar's «Fit»: kept while the view changes size.
    @Published private(set) var fitsPage = false
    @Published private(set) var matches: [PDFSelection] = []
    /// The match selected, from zero; nil before a search or when it found nothing.
    @Published private(set) var matchIndex: Int?
    /// The text the matches are of; nil before a search.
    @Published private(set) var searchedText: String?

    weak var pdfView: PDFView?
    private var observers: [NSObjectProtocol] = []
    /// The scale «Fit» set last: a scale change that is not this one is the user's zoom.
    private var fittedScale: CGFloat?

    static let minScale: CGFloat = 0.1
    static let maxScale: CGFloat = 8
    private static let zoomStep: CGFloat = 1.25

    init(document: PDFDocument) {
        self.document = document
    }

    var pageCount: Int { document.pageCount }

    func attach(_ view: PDFView) {
        pdfView = view
        let center = NotificationCenter.default
        observers = [
            center.addObserver(forName: .PDFViewPageChanged, object: view, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.pageChanged() }
            },
            center.addObserver(forName: .PDFViewScaleChanged, object: view, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.scaleChanged() }
            },
        ]
    }

    func detach() {
        observers.forEach(NotificationCenter.default.removeObserver)
        observers = []
        pdfView = nil
    }

    private func pageChanged() {
        guard let page = pdfView?.currentPage else { return }
        let index = document.index(for: page)
        if index != NSNotFound, index != pageIndex { pageIndex = index }
    }

    private func scaleChanged() {
        guard let view = pdfView, let fittedScale else { return }
        if abs(view.scaleFactor - fittedScale) > 0.001 {
            self.fittedScale = nil
            fitsPage = false
        }
    }

    // MARK: Zoom

    func zoomIn() { zoom(by: Self.zoomStep) }
    func zoomOut() { zoom(by: 1 / Self.zoomStep) }

    private func zoom(by factor: CGFloat) {
        guard let view = pdfView else { return }
        view.autoScales = false
        view.scaleFactor = min(Self.maxScale, max(Self.minScale, view.scaleFactor * factor))
    }

    /// Scales the page shown so the whole of it fits the view, and puts it at the top.
    func fitPage() {
        guard let view = pdfView, let page = view.currentPage ?? document.page(at: 0) else { return }
        let box = page.bounds(for: view.displayBox)
        let rotated = page.rotation % 180 != 0
        let pageSize = CGSize(width: rotated ? box.height : box.width, height: rotated ? box.width : box.height)
        // PDFView keeps a margin around the pages; the page's shadow takes a few points more.
        let margins = view.pageBreakMargins
        let available = CGSize(width: view.bounds.width - margins.left - margins.right - 8,
                               height: view.bounds.height - margins.top - margins.bottom - 8)
        guard pageSize.width > 0, pageSize.height > 0, available.width > 0, available.height > 0 else { return }
        let scale = min(Self.maxScale, max(Self.minScale,
                                           min(available.width / pageSize.width, available.height / pageSize.height)))
        view.autoScales = false
        fittedScale = scale
        view.scaleFactor = scale
        view.go(to: page)
        fitsPage = true
    }

    /// The view changed size: a page fitted with «Fit» stays fitted.
    func viewResized() {
        if fitsPage { fitPage() }
    }

    // MARK: Pages

    /// Goes to page `number`, counted from one; a number out of range goes to the nearest page.
    func goToPage(number: Int) {
        guard pageCount > 0, let page = document.page(at: min(max(number, 1), pageCount) - 1) else { return }
        pdfView?.go(to: page)
    }

    // MARK: Search

    /// Searches `text` in the whole document and selects the first match; the same text again
    /// selects the next match, as Return does in a find field.
    func search(_ text: String) {
        let query = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else { return clearSearch() }
        if query == searchedText, !matches.isEmpty { return nextMatch() }
        let found = document.findString(query, withOptions: [.caseInsensitive, .diacriticInsensitive])
        matches = found
        searchedText = query
        select(found.isEmpty ? nil : 0)
    }

    func nextMatch() {
        guard !matches.isEmpty else { return }
        select(((matchIndex ?? -1) + 1) % matches.count)
    }

    func previousMatch() {
        guard !matches.isEmpty else { return }
        select(((matchIndex ?? 0) - 1 + matches.count) % matches.count)
    }

    func clearSearch() {
        guard searchedText != nil else { return }
        matches = []
        searchedText = nil
        select(nil)
    }

    /// Highlights every match and, in a stronger colour, the one at `index`, and shows it. The
    /// current match is told by its colour, not by the view's selection: the selection is drawn
    /// as inactive while the search field keeps the focus, and hardly shows over a highlight.
    private func select(_ index: Int?) {
        matchIndex = index
        guard let view = pdfView else { return }
        guard let index else {
            view.highlightedSelections = nil
            return
        }
        for (position, match) in matches.enumerated() {
            match.color = position == index ? Self.currentHighlight : Self.highlight
        }
        // The current one last, so it is drawn over a match it touches.
        let current = matches[index]
        view.highlightedSelections = matches.enumerated().filter { $0.offset != index }.map(\.element) + [current]
        show(current, in: view)
    }

    /// Scrolls to `match` with a third of the view above it, so it is not pressed against the
    /// top edge with nothing of what comes before.
    private func show(_ match: PDFSelection, in view: PDFView) {
        guard let page = match.pages.first else { return view.go(to: match) }
        let bounds = match.bounds(for: page)
        let above = view.bounds.height / max(view.scaleFactor, Self.minScale) / 3
        // Page space grows upwards: the margin goes on top of the match.
        view.go(to: CGRect(x: bounds.minX, y: bounds.minY, width: bounds.width, height: bounds.height + above), on: page)
    }

    #if os(macOS)
    static let highlight = NSColor.systemYellow.withAlphaComponent(0.35)
    static let currentHighlight = NSColor.systemOrange.withAlphaComponent(0.75)
    #else
    static let highlight = UIColor.systemYellow.withAlphaComponent(0.35)
    static let currentHighlight = UIColor.systemOrange.withAlphaComponent(0.75)
    #endif
}

private struct PDFDocumentPreview: View {
    @StateObject private var model: PDFPreviewModel

    init(document: PDFDocument) {
        _model = StateObject(wrappedValue: PDFPreviewModel(document: document))
    }

    var body: some View {
        VStack(spacing: 0) {
            PDFKitView(model: model)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            PDFPreviewBar(model: model)
        }
    }
}

// MARK: - The bar

/// The bar below the document, in the style of the image preview's: the search on the left;
/// the page, the zoom and «Fit» on the right. When it does not fit in one row (the iPhone) the
/// search takes a row of its own, and in a narrower pane the page and the zoom too.
private struct PDFPreviewBar: View {
    @ObservedObject var model: PDFPreviewModel
    @State private var query = ""
    @State private var pageText = ""
    @FocusState private var pageFieldFocused: Bool

    #if os(macOS)
    private let iconSize: CGFloat = 12
    private let buttonSide: CGFloat = 22
    private var barBackground: Color { Color(nsColor: .windowBackgroundColor).opacity(0.5) }
    #else
    private let iconSize: CGFloat = 17
    private let buttonSide: CGFloat = 36
    private var barBackground: Color { Color(uiColor: .secondarySystemBackground).opacity(0.5) }
    #endif

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 12) {
                searchControls(fillsRow: false)
                Spacer(minLength: 0)
                pageControls
                zoomControls
            }
            VStack(spacing: 6) {
                searchControls(fillsRow: true)
                HStack(spacing: 12) {
                    pageControls
                    Spacer(minLength: 0)
                    zoomControls
                }
            }
            // A pane narrower still (the iPad's files beside the tree): the page and the zoom
            // take a row each.
            VStack(alignment: .leading, spacing: 6) {
                searchControls(fillsRow: true)
                pageControls
                zoomControls
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(barBackground)
        .onAppear { pageText = "\(model.pageIndex + 1)" }
        .onChange(of: model.pageIndex) { _, index in
            if !pageFieldFocused { pageText = "\(index + 1)" }
        }
        .onChange(of: pageFieldFocused) { _, focused in
            if !focused { pageText = "\(model.pageIndex + 1)" }
        }
    }

    /// The field and its matches; `fillsRow` when the search has a row of its own.
    private func searchControls(fillsRow: Bool) -> some View {
        HStack(spacing: 6) {
            HStack(spacing: 4) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: iconSize - 1))
                    .foregroundStyle(.secondary)
                    .accessibilityHidden(true)
                TextField(L10n.filesPdfSearch, text: $query)
                    .textFieldStyle(.plain)
                    .autocorrectionDisabled()
                    #if os(iOS)
                    .textInputAutocapitalization(.never)
                    .submitLabel(.search)
                    #endif
                    .onSubmit { model.search(query) }
                    .onChange(of: query) { _, text in
                        // A new text clears the old matches: Return searches it.
                        if text.trimmingCharacters(in: .whitespacesAndNewlines) != model.searchedText {
                            model.clearSearch()
                        }
                    }
            }
            .padding(.horizontal, 6)
            .padding(.vertical, 3)
            .background(fieldBackground)
            .frame(minWidth: 140, maxWidth: fillsRow ? .infinity : 240)
            matchControls
        }
    }

    @ViewBuilder
    private var matchControls: some View {
        if model.searchedText != nil {
            if let index = model.matchIndex {
                Text(L10n.filesPdfMatch(index: index + 1, count: model.matches.count))
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(.secondary)
                    .fixedSize()
                iconButton("chevron.up", label: L10n.filesPdfPreviousMatch) { model.previousMatch() }
                iconButton("chevron.down", label: L10n.filesPdfNextMatch) { model.nextMatch() }
            } else {
                Text(L10n.filesPdfNoMatches)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize()
            }
        }
    }

    private var pageControls: some View {
        HStack(spacing: 4) {
            TextField(L10n.filesPdfPage, text: $pageText)
                .textFieldStyle(.plain)
                .multilineTextAlignment(.center)
                .monospacedDigit()
                .frame(width: model.pageCount >= 100 ? 40 : 30)
                .padding(.vertical, 3)
                .background(fieldBackground)
                .focused($pageFieldFocused)
                #if os(iOS)
                .keyboardType(.numbersAndPunctuation)
                .submitLabel(.go)
                #endif
                .accessibilityLabel(L10n.filesPdfPage)
                .onSubmit {
                    if let number = Int(pageText.trimmingCharacters(in: .whitespaces)) {
                        model.goToPage(number: number)
                    }
                    pageText = "\(model.pageIndex + 1)"
                }
            Text(L10n.filesPdfPageCount(count: model.pageCount))
                .font(.caption.monospacedDigit())
                .foregroundStyle(.secondary)
                .fixedSize()
                .accessibilityHidden(true)
        }
    }

    private var zoomControls: some View {
        HStack(spacing: 2) {
            iconButton("minus.magnifyingglass", label: L10n.filesZoomOut) { model.zoomOut() }
            iconButton("plus.magnifyingglass", label: L10n.filesZoomIn) { model.zoomIn() }
            Divider().frame(height: 12).padding(.horizontal, 4)
            Button {
                model.fitPage()
            } label: {
                Text(L10n.filesZoomFit)
                    .font(.caption)
                    .lineLimit(1)
                    .fixedSize()
                    .fontWeight(model.fitsPage ? .semibold : .regular)
                    .foregroundStyle(model.fitsPage ? Color.accentColor : Color.secondary)
                    .frame(minHeight: buttonSide)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(L10n.filesPdfFitPage)
            .accessibilityLabel(L10n.filesPdfFitPage)
        }
    }

    private var fieldBackground: some View {
        RoundedRectangle(cornerRadius: 6).fill(Color.secondary.opacity(0.12))
    }

    private func iconButton(_ symbol: String, label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: iconSize))
                .frame(width: buttonSide, height: buttonSide)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(label)
        .accessibilityLabel(label)
    }
}

// MARK: - PDFView

#if os(macOS)
/// The `PDFView` with the pages' thumbnails at its left, which hide when the panel is too
/// narrow for both.
private struct PDFKitView: NSViewRepresentable {
    let model: PDFPreviewModel

    func makeNSView(context: Context) -> PDFPreviewContainer {
        let container = PDFPreviewContainer(document: model.document)
        container.onResize = { [weak model] in model?.viewResized() }
        model.attach(container.pdfView)
        return container
    }

    func updateNSView(_ container: PDFPreviewContainer, context: Context) {}

    func makeCoordinator() -> PDFPreviewModel { model }

    static func dismantleNSView(_ container: PDFPreviewContainer, coordinator: PDFPreviewModel) {
        coordinator.detach()
        container.onResize = nil
        container.pdfView.document = nil
    }
}

final class PDFPreviewContainer: NSView {
    let pdfView = PDFView()
    private let thumbnails = PDFThumbnailView()
    private let separator = NSBox()
    var onResize: (() -> Void)?

    private static let thumbnailsWidth: CGFloat = 116
    /// Below this width the document keeps the whole panel.
    private static let thumbnailsMinPanelWidth: CGFloat = 520

    init(document: PDFDocument) {
        super.init(frame: .zero)
        pdfView.displayMode = .singlePageContinuous
        pdfView.displayDirection = .vertical
        // The limits before the fit: setting one sets the scale, which turns `autoScales` off.
        pdfView.minScaleFactor = PDFPreviewModel.minScale
        pdfView.maxScaleFactor = PDFPreviewModel.maxScale
        pdfView.backgroundColor = .underPageBackgroundColor
        pdfView.document = document
        pdfView.autoScales = true

        thumbnails.pdfView = pdfView
        thumbnails.thumbnailSize = CGSize(width: 76, height: 98)
        thumbnails.maximumNumberOfColumns = 1
        thumbnails.backgroundColor = .windowBackgroundColor

        separator.boxType = .separator
        [thumbnails, separator, pdfView].forEach(addSubview)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("init(coder:) is not used") }

    override func layout() {
        super.layout()
        let showsThumbnails = bounds.width >= Self.thumbnailsMinPanelWidth
        thumbnails.isHidden = !showsThumbnails
        separator.isHidden = !showsThumbnails
        let side = showsThumbnails ? Self.thumbnailsWidth : 0
        thumbnails.frame = CGRect(x: 0, y: 0, width: side, height: bounds.height)
        separator.frame = CGRect(x: side, y: 0, width: showsThumbnails ? 1 : 0, height: bounds.height)
        let documentFrame = CGRect(x: side + (showsThumbnails ? 1 : 0), y: 0,
                                   width: bounds.width - side - (showsThumbnails ? 1 : 0), height: bounds.height)
        if pdfView.frame != documentFrame {
            pdfView.frame = documentFrame
            onResize?()
        }
    }
}
#else
private struct PDFKitView: UIViewRepresentable {
    let model: PDFPreviewModel

    func makeUIView(context: Context) -> PDFPreviewDocumentView {
        let view = PDFPreviewDocumentView()
        view.displayMode = .singlePageContinuous
        view.displayDirection = .vertical
        // The limits before the fit: setting one sets the scale, which turns `autoScales` off.
        view.minScaleFactor = PDFPreviewModel.minScale
        view.maxScaleFactor = PDFPreviewModel.maxScale
        view.backgroundColor = .secondarySystemBackground
        view.document = model.document
        view.autoScales = true
        view.onResize = { [weak model] in model?.viewResized() }
        model.attach(view)
        return view
    }

    func updateUIView(_ view: PDFPreviewDocumentView, context: Context) {}

    func makeCoordinator() -> PDFPreviewModel { model }

    static func dismantleUIView(_ view: PDFPreviewDocumentView, coordinator: PDFPreviewModel) {
        coordinator.detach()
        view.onResize = nil
        view.document = nil
    }
}

/// A `PDFView` that says when its size changes, so a page fitted with «Fit» stays fitted.
final class PDFPreviewDocumentView: PDFView {
    var onResize: (() -> Void)?
    private var laidOutSize: CGSize = .zero

    override func layoutSubviews() {
        super.layoutSubviews()
        guard bounds.size != laidOutSize else { return }
        laidOutSize = bounds.size
        onResize?()
    }
}
#endif
