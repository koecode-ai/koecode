// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The one rule that turns a `Session` and a `session.patch` into the new `Session`:
/// the patch's `rev`, every field present in `changes`, and every key of `unset`
/// removed. Kept here, not in KoeWire, so the engine's repo does not change.
nonisolated enum EngineSessionPatch {
    /// The optional fields of `Session` by their wire key, as `unset` names them. The
    /// coverage test checks that every optional property has one.
    static let unsetters: [String: @Sendable (inout KoeWire.Session) -> Void] = [
        "project_id": { $0.projectID = nil },
        "task_area": { $0.taskArea = nil },
        "role": { $0.role = nil },
        "provider": { $0.provider = nil },
        "provider_capabilities": { $0.providerCapabilities = nil },
        "agent": { $0.agent = nil },
        "image_input": { $0.imageInput = nil },
        "model": { $0.model = nil },
        "agent_session_id": { $0.agentSessionID = nil },
        "turn_origin": { $0.turnOrigin = nil },
        "current_tool": { $0.currentTool = nil },
        "pending_permission": { $0.pendingPermission = nil },
        "awaiting_reply_since": { $0.awaitingReplySince = nil },
        "web_view": { $0.webView = nil },
        "permission_mode": { $0.permissionMode = nil },
        "permission_mode_saved": { $0.permissionModeSaved = nil },
        "usage": { $0.usage = nil },
        "voice_vocabulary": { $0.voiceVocabulary = nil },
        "state": { $0.state = nil },
        "waiting_for": { $0.waitingFor = nil },
        "waiting_since": { $0.waitingSince = nil },
        "dormant": { $0.dormant = nil },
        "queued_messages": { $0.queuedMessages = nil },
        "koe_footprint": { $0.koeFootprint = nil },
        "koe_footprint_at": { $0.koeFootprintAt = nil },
        "agent_terminal_open_on": { $0.agentTerminalOpenOn = nil },
        "attention_route": { $0.attentionRoute = nil },
        "attention_routed_at": { $0.attentionRoutedAt = nil },
    ]

    /// `session` with `patch` applied. It does not compare revisions nor ids: that is the
    /// mirror's job. An `unset` key this client does not know (a newer engine) is ignored.
    static func apply(_ patch: SessionPatch, to session: KoeWire.Session) -> KoeWire.Session {
        var s = session
        s.rev = patch.rev
        let c = patch.changes
        if let v = c.name { s.name = v }
        if let v = c.kind { s.kind = v }
        if let v = c.projectID { s.projectID = v }
        if let v = c.path { s.path = v }
        if let v = c.fullPath { s.fullPath = v }
        if let v = c.sortOrder { s.sortOrder = v }
        if let v = c.taskArea { s.taskArea = v }
        if let v = c.isOrchestrator { s.isOrchestrator = v }
        if let v = c.role { s.role = v }
        if let v = c.provider { s.provider = v }
        if let v = c.providerCapabilities { s.providerCapabilities = v }
        if let v = c.agent { s.agent = v }
        if let v = c.imageInput { s.imageInput = v }
        if let v = c.model { s.model = v }
        if let v = c.agentSessionID { s.agentSessionID = v }
        if let v = c.status { s.status = v }
        if let v = c.activity { s.activity = v }
        if let v = c.turnOrigin { s.turnOrigin = v }
        if let v = c.currentTool { s.currentTool = v }
        if let v = c.activeSubagentIDs { s.activeSubagentIDs = v }
        if let v = c.pendingPermission { s.pendingPermission = v }
        if let v = c.awaitingReplySince { s.awaitingReplySince = v }
        if let v = c.holdingPeerMessage { s.holdingPeerMessage = v }
        if let v = c.webView { s.webView = v }
        if let v = c.permissionMode { s.permissionMode = v }
        if let v = c.permissionModeSaved { s.permissionModeSaved = v }
        if let v = c.usage { s.usage = v }
        if let v = c.voiceVocabulary { s.voiceVocabulary = v }
        if let v = c.state { s.state = v }
        if let v = c.waitingFor { s.waitingFor = v }
        if let v = c.waitingSince { s.waitingSince = v }
        if let v = c.dormant { s.dormant = v }
        if let v = c.queuedMessages { s.queuedMessages = v }
        if let v = c.koeFootprint { s.koeFootprint = v }
        if let v = c.koeFootprintAt { s.koeFootprintAt = v }
        if let v = c.agentTerminalOpenOn { s.agentTerminalOpenOn = v }
        if let v = c.attentionRoute { s.attentionRoute = v }
        if let v = c.attentionRoutedAt { s.attentionRoutedAt = v }
        for key in patch.unset ?? [] {
            unsetters[key]?(&s)
        }
        return s
    }
}
