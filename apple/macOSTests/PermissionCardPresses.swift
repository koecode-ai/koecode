// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
@testable import KoeCode

/// A press on the card of the permission the session shows: like the views, it answers the request on screen.
@MainActor
extension ActionDispatcher {
    func pressPermission(in sessionId: UUID, granted: Bool, always: Bool, optionId: String? = nil) {
        dispatch(.respondPermission(sessionId: sessionId, requestId: shownRequest(in: sessionId), granted: granted,
                                    always: always, optionId: optionId))
    }

    func pressQuestionCancel(in sessionId: UUID) {
        dispatch(.cancelAskUserQuestion(sessionId: sessionId, requestId: shownRequest(in: sessionId)))
    }

    func pressQuestionOption(_ index: Int, in sessionId: UUID) {
        dispatch(.answerAskUserQuestion(sessionId: sessionId, requestId: shownRequest(in: sessionId),
                                        questionIndex: state.sessions[sessionId]?.pendingAskUserQuestion?.currentIndex ?? 0,
                                        optionIndex: index))
    }

    private func shownRequest(in sessionId: UUID) -> String {
        state.sessions[sessionId]?.pendingPermissionRequestId ?? ""
    }
}
