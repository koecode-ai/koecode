// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Testing
@testable import KoeCode

/// «Do you trust this folder?» while a project waits for it: the buttons answer, and an alert
/// SwiftUI takes away by itself answers «Don't Trust» instead of leaving the creation waiting,
/// without overriding a button that answered first or a later question.
@MainActor
struct FolderTrustQuestionTests {
    private let folder = URL(fileURLWithPath: "/Users/demo/Projects/new-idea", isDirectory: true)

    @Test func aDismissedAlertAnswersDontTrust() async {
        let question = FolderTrustQuestion()
        let answer = Task { await question.ask(folder) }
        await waitUntilAsking(question)
        question.dismissed()
        #expect(await answer.value == false)
        #expect(!question.isAsking)
    }

    @Test func aButtonThatAnsweredFirstKeepsItsAnswer() async {
        let question = FolderTrustQuestion()
        let answer = Task { await question.ask(folder) }
        await waitUntilAsking(question)
        // SwiftUI may clear the binding before it runs the button's action.
        question.dismissed()
        question.answer(true)
        #expect(await answer.value == true)
    }

    @Test func aDismissalLeavesTheNextQuestionAsking() async {
        let question = FolderTrustQuestion()
        let first = Task { await question.ask(folder) }
        await waitUntilAsking(question)
        question.answer(true)
        question.dismissed()
        #expect(await first.value == true)
        let second = Task { await question.ask(folder) }
        await waitUntilAsking(question)
        // The first question's dismissal has run by now and left this one alone.
        for _ in 0..<5 { await Task.yield() }
        try? await Task.sleep(for: .milliseconds(50))
        #expect(question.isAsking)
        question.answer(false)
        #expect(await second.value == false)
    }

    private func waitUntilAsking(_ question: FolderTrustQuestion) async {
        for _ in 0..<200 where !question.isAsking {
            try? await Task.sleep(for: .milliseconds(5))
        }
        #expect(question.isAsking)
    }
}
