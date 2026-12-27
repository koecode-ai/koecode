// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Testing
import Foundation
@testable import KoeCode

// MARK: - ChatMessage Tests

@Suite("ChatMessage Tests")
struct ChatMessageTests {

    // MARK: - Message Creation

    @Test("Crear mensaje de usuario")
    func createUserMessage() {
        let message = ChatMessage(
            text: "Hola, ¿puedes ayudarme?",
            isUser: true,
            timestamp: Date()
        )

        #expect(message.type == .user)
        #expect(message.isUser == true)
        #expect(message.text == "Hola, ¿puedes ayudarme?")
        #expect(message.status == .delivered)
    }

    @Test("Crear mensaje de asistente")
    func createAssistantMessage() {
        let message = ChatMessage(
            text: "Claro, ¿en qué te ayudo?",
            isUser: false,
            timestamp: Date()
        )

        #expect(message.type == .assistant)
        #expect(message.isUser == false)
    }

}
