// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

// Hand-written helpers of the session snapshot.

// Patched is prev with a session.patch applied (a new Session; prev is not
// changed): what the engine and its clients do to keep a session list.
func Patched(prev *Session, f *SessionPatch) *Session {
	n := *prev
	n.Rev = f.Rev
	c := f.Changes
	setVal(&n.Name, c.Name)
	setVal(&n.Kind, c.Kind)
	setVal(&n.Path, c.Path)
	setVal(&n.FullPath, c.FullPath)
	setVal(&n.SortOrder, c.SortOrder)
	setVal(&n.IsOrchestrator, c.IsOrchestrator)
	setVal(&n.Status, c.Status)
	setVal(&n.Activity, c.Activity)
	setVal(&n.HoldingPeerMessage, c.HoldingPeerMessage)
	if c.ActiveSubagentIDs != nil {
		n.ActiveSubagentIDs = append([]string{}, c.ActiveSubagentIDs...)
	}
	setPtr(&n.ProjectID, c.ProjectID)
	setPtr(&n.TaskArea, c.TaskArea)
	setPtr(&n.Role, c.Role)
	setPtr(&n.Provider, c.Provider)
	if c.ProviderCapabilities != nil {
		n.ProviderCapabilities = append([]ProviderCapability{}, c.ProviderCapabilities...)
	}
	setPtr(&n.Model, c.Model)
	setPtr(&n.AgentSessionID, c.AgentSessionID)
	setPtr(&n.TurnOrigin, c.TurnOrigin)
	setPtr(&n.CurrentTool, c.CurrentTool)
	setPtr(&n.PendingPermission, c.PendingPermission)
	setPtr(&n.AwaitingReplySince, c.AwaitingReplySince)
	setPtr(&n.WebView, c.WebView)
	setPtr(&n.PermissionMode, c.PermissionMode)
	setPtr(&n.PermissionModeSaved, c.PermissionModeSaved)
	setPtr(&n.State, c.State)
	setPtr(&n.WaitingFor, c.WaitingFor)
	setPtr(&n.WaitingSince, c.WaitingSince)
	setPtr(&n.QueuedMessages, c.QueuedMessages)
	setPtr(&n.KoeFootprint, c.KoeFootprint)
	setPtr(&n.KoeFootprintAt, c.KoeFootprintAt)
	setPtr(&n.AttentionRoute, c.AttentionRoute)
	setPtr(&n.AttentionRoutedAt, c.AttentionRoutedAt)
	setPtr(&n.Agent, c.Agent)
	setPtr(&n.Dormant, c.Dormant)
	setPtr(&n.ImageInput, c.ImageInput)
	setPtr(&n.AgentTerminalOpenOn, c.AgentTerminalOpenOn)
	setPtr(&n.VoiceVocabulary, c.VoiceVocabulary)
	if c.Usage != nil {
		n.Usage = CloneSessionUsage(c.Usage)
	}
	for _, k := range f.Unset {
		switch k {
		case "project_id":
			n.ProjectID = nil
		case "task_area":
			n.TaskArea = nil
		case "role":
			n.Role = nil
		case "provider":
			n.Provider = nil
		case "provider_capabilities":
			n.ProviderCapabilities = nil
		case "model":
			n.Model = nil
		case "agent_session_id":
			n.AgentSessionID = nil
		case "turn_origin":
			n.TurnOrigin = nil
		case "current_tool":
			n.CurrentTool = nil
		case "pending_permission":
			n.PendingPermission = nil
		case "awaiting_reply_since":
			n.AwaitingReplySince = nil
		case "web_view":
			n.WebView = nil
		case "permission_mode":
			n.PermissionMode = nil
		case "permission_mode_saved":
			n.PermissionModeSaved = nil
		case "usage":
			n.Usage = nil
		case "state":
			n.State = nil
		case "waiting_for":
			n.WaitingFor = nil
		case "waiting_since":
			n.WaitingSince = nil
		case "queued_messages":
			n.QueuedMessages = nil
		case "koe_footprint":
			n.KoeFootprint = nil
		case "koe_footprint_at":
			n.KoeFootprintAt = nil
		case "attention_route":
			n.AttentionRoute = nil
		case "attention_routed_at":
			n.AttentionRoutedAt = nil
		case "agent":
			n.Agent = nil
		case "dormant":
			n.Dormant = nil
		case "image_input":
			n.ImageInput = nil
		case "agent_terminal_open_on":
			n.AgentTerminalOpenOn = nil
		case "voice_vocabulary":
			n.VoiceVocabulary = nil
		}
	}
	return &n
}

// CloneSessionUsage is a deep copy of u, or nil.
func CloneSessionUsage(u *SessionUsage) *SessionUsage {
	if u == nil {
		return nil
	}
	c := SessionUsage{
		InputTokens:                 clone(u.InputTokens),
		OutputTokens:                clone(u.OutputTokens),
		CacheReadTokens:             clone(u.CacheReadTokens),
		CacheWriteTokens:            clone(u.CacheWriteTokens),
		Model:                       clone(u.Model),
		ContextTokens:               clone(u.ContextTokens),
		CompactionWindowUsedPercent: clone(u.CompactionWindowUsedPercent),
		Cost:                        clone(u.Cost),
	}
	return &c
}

func clone[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func setVal[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

func setPtr[T any](dst **T, v *T) {
	if v != nil {
		c := *v
		*dst = &c
	}
}
