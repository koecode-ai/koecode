// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import XCTest
@testable import iOS

@MainActor
final class KnowledgeEditorTests: XCTestCase {
    func testCancelNewProcedureWithFocusedField() async throws {
        let detach = try AccessibilityProbe.attachAssistiveApp()
        defer { detach() }
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let window = UIWindow(windowScene: scene)
        window.rootViewController = UIHostingController(rootView: NewProcedure())
        window.makeKeyAndVisible()
        defer { window.isHidden = true }

        func field(in view: UIView) -> UITextField? {
            if let text = view as? UITextField { return text }
            for child in view.subviews {
                if let text = field(in: child) { return text }
            }
            return nil
        }

        window.layoutIfNeeded()
        let title = try XCTUnwrap(field(in: window))
        XCTAssertTrue(title.becomeFirstResponder())
        let cancel = try XCTUnwrap(AccessibilityProbe.elements(window).first { $0.accessibilityLabel == L10n.cancel })
        XCTAssertTrue(title.isFirstResponder)
        XCTAssertTrue(cancel.accessibilityActivate())

        // Let SwiftUI update the focused field as the editor leaves the hierarchy.
        for _ in 0..<100 {
            if field(in: window) == nil { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTAssertNil(field(in: window))
    }

    private struct NewProcedure: View {
        @State private var draft: KnowledgeEntryDraft? = KnowledgeEntryDraft(newOf: .procedure)

        var body: some View {
            KnowledgeEntryDetail(scope: .global, entry: nil, draft: $draft, actions: KnowledgeActions(
                load: { _ in fatalError() }, save: { _ in fatalError() }, setKind: { _, _ in },
                markReviewed: { _ in }, delete: { _ in }
            ), onFinished: { _ in })
        }
    }
}
