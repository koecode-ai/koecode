// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"reflect"
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// liveExtras is the part of a running session's live state that does not
// come from the FSM, each wait with where the provider learned of it
// (provider.Event.Signal).
type liveExtras struct {
	// HoldingPeerMessage: a peer message waits for approval in the terminal.
	HoldingPeerMessage bool
	HeldSignal         provider.WaitSignal
	// Dialog is the agent's own dialog open in its terminal (folder trust,
	// a first-use question of the CLI), answered there.
	Dialog       provider.Dialog
	DialogSignal provider.WaitSignal
	// Elicitation: an MCP server asks the user for input in the agent's
	// terminal (Claude Code's Elicitation hook), apart from Dialog so that
	// neither closes the other.
	Elicitation bool
	// Retry is the agent's own retry of its open turn after its usage
	// limit or a failure of its service (EvRetrying), never saved: the
	// turn's next activity, its end or the session's clear it (send).
	Retry *Block
}

// projectLive writes the live fields of s from the FSM state, its context and
// the extras. It is the only mapping from the FSM to the Session. State and
// waiting_for come from the one classifier (Classify, through
// Inputs.Project).
//
//	FSM state            status    activity (no dialog open)
//	disconnected, ended  stopped   idle
//	starting             starting  idle
//	ready                running   idle
//	processing           running   working
//	awaitingPermission   running   waiting_permission
//	compacting           running   compacting
//	cancelling           running   working
//	restarting           running   idle
//
// An open dialog of the agent wins over the activity, whatever the status:
// waiting_folder_trust for folder trust (shown before the session starts),
// waiting_dialog for any other or an elicitation. turn_origin only while
// working, from the turn record (user unless something else opened the
// turn); current_tool, active_subagent_ids and the agent session id come
// from the FSM context; pending_permission is the head of its pending
// queue, the request shown, with that request's own options and Koe's note
// on it ("" for none). k is what the engine keeps of the session for
// the classifier (keptOf: its saved block, its plans' needs).
func projectLive(s *koewire.Session, st State, ctx Context, x liveExtras, koeNote string, k keptBlocks) {
	in := Inputs{
		Status: koewire.SessionStatusStopped, Activity: koewire.SessionActivityIdle,
		Dialog: x.Dialog, DialogSignal: x.DialogSignal,
		Held: x.HoldingPeerMessage, HeldSignal: x.HeldSignal,
		Elicitation: x.Elicitation,
		Retry:       x.Retry,
		Saved:       k.Saved, PlanIDs: k.PlanIDs, PlanSince: k.PlanSince,
	}
	switch {
	case st == StateStarting:
		in.Status = koewire.SessionStatusStarting
	case st.IsActive(), st == StateRestarting:
		// A conversation that restarts in place (/clear) runs on in the
		// same process: it never shows stopped.
		in.Status = koewire.SessionStatusRunning
	}
	if in.Status == koewire.SessionStatusRunning {
		switch st {
		case StateProcessing, StateCancelling:
			// A turn being cancelled works until the agent ends it.
			in.Activity = koewire.SessionActivityWorking
		case StateAwaitingPermission:
			in.Activity = koewire.SessionActivityWaitingPermission
		case StateCompacting:
			in.Activity = koewire.SessionActivityCompacting
		}
	}
	in.Background = st == StateReady && ctx.Background()
	if p, ok := ctx.Head(); ok {
		in.Pending = pendingKoeWire(p, koeNote)
		in.PendingSignal = p.Signal
	}
	if in.Status != koewire.SessionStatusRunning || st == StateRestarting {
		s.ImageInput = nil
	}
	s.Dormant = nil
	in.Project(s)
	// What opened the turn, while it works or compacts inside it: a
	// background turn compacting is still not the user's to stop, and a
	// turn being cancelled keeps its own origin.
	s.TurnOrigin = nil
	if s.Activity == koewire.SessionActivityWorking || s.Activity == koewire.SessionActivityCompacting {
		origin := koewire.TurnOriginUser
		if ctx.Turn.Open && ctx.Turn.Origin != "" {
			origin = ctx.Turn.Origin
		}
		s.TurnOrigin = &origin
	}
	s.CurrentTool = koewire.OptString(ctx.CurrentTool)
	s.ActiveSubagentIDs = slices.Clone(ctx.ActiveSubagentIDs)
	if s.ActiveSubagentIDs == nil {
		s.ActiveSubagentIDs = []string{}
	}
	s.AgentSessionID = koewire.OptString(ctx.AgentSessionID)
}

// recordSession is the Session of a saved session that is not running:
// its saved fields, stopped, and blocked when it keeps a block (its
// Record's, or its plans' needs: planIDs).
func recordSession(r Record, plans planNeed) koewire.Session {
	s := cloneSession(&r.Session)
	s.ID = ids.Norm(s.ID)
	s.Rev = 0
	if s.Kind == "" {
		s.Kind = koewire.SessionKindAgent
	}
	s.Role = nil
	if s.IsOrchestrator {
		s.Role = new(roleOrchestrator)
	}
	var saved *Block
	if r.Block != nil {
		c := *r.Block
		saved = &c
	}
	projectLive(&s, StateDisconnected, Context{}, liveExtras{}, "", keptBlocks{Saved: saved, planNeed: plans})
	// The conversation its first start resumes (an imported session's
	// providerSessionId), as session.list shows it.
	s.AgentSessionID = koewire.OptString(r.AgentSessionID)
	return s
}

// diffSession is what changed from old to cur, as a session.patch carries
// it: changes holds the fields with their new values, unset the optional
// fields that became absent. changed is false when nothing did (rev and id
// are not compared).
func diffSession(old, cur *koewire.Session) (changes koewire.SessionChanges, unset []string, changed bool) {
	n := 0
	val := func(differ bool, set func()) {
		if differ {
			set()
			n++
		}
	}
	val(old.Name != cur.Name, func() { changes.Name = new(cur.Name) })
	val(old.Kind != cur.Kind, func() { changes.Kind = new(cur.Kind) })
	val(old.Path != cur.Path, func() { changes.Path = new(cur.Path) })
	val(old.FullPath != cur.FullPath, func() { changes.FullPath = new(cur.FullPath) })
	val(old.SortOrder != cur.SortOrder, func() { changes.SortOrder = new(cur.SortOrder) })
	val(old.IsOrchestrator != cur.IsOrchestrator, func() { changes.IsOrchestrator = new(cur.IsOrchestrator) })
	val(old.Status != cur.Status, func() { changes.Status = new(cur.Status) })
	val(old.Activity != cur.Activity, func() { changes.Activity = new(cur.Activity) })
	val(old.HoldingPeerMessage != cur.HoldingPeerMessage, func() { changes.HoldingPeerMessage = new(cur.HoldingPeerMessage) })
	val(!slices.Equal(old.ActiveSubagentIDs, cur.ActiveSubagentIDs), func() {
		changes.ActiveSubagentIDs = append([]string{}, cur.ActiveSubagentIDs...)
	})

	opt := func(key string, was, is any, set func()) {
		wasNil, isNil := reflect.ValueOf(was).IsNil(), reflect.ValueOf(is).IsNil()
		switch {
		case wasNil && isNil:
		case isNil:
			unset = append(unset, key)
			n++
		case wasNil || !reflect.DeepEqual(was, is):
			set()
			n++
		}
	}
	opt("project_id", old.ProjectID, cur.ProjectID, func() { changes.ProjectID = clonePtr(cur.ProjectID) })
	opt("task_area", old.TaskArea, cur.TaskArea, func() { changes.TaskArea = clonePtr(cur.TaskArea) })
	opt("role", old.Role, cur.Role, func() { changes.Role = clonePtr(cur.Role) })
	opt("provider", old.Provider, cur.Provider, func() { changes.Provider = clonePtr(cur.Provider) })
	opt("provider_capabilities", old.ProviderCapabilities, cur.ProviderCapabilities, func() {
		changes.ProviderCapabilities = slices.Clone(cur.ProviderCapabilities)
	})
	opt("image_input", old.ImageInput, cur.ImageInput, func() { changes.ImageInput = clonePtr(cur.ImageInput) })
	opt("model", old.Model, cur.Model, func() { changes.Model = clonePtr(cur.Model) })
	opt("agent_session_id", old.AgentSessionID, cur.AgentSessionID, func() { changes.AgentSessionID = clonePtr(cur.AgentSessionID) })
	opt("turn_origin", old.TurnOrigin, cur.TurnOrigin, func() { changes.TurnOrigin = clonePtr(cur.TurnOrigin) })
	opt("current_tool", old.CurrentTool, cur.CurrentTool, func() { changes.CurrentTool = clonePtr(cur.CurrentTool) })
	opt("pending_permission", old.PendingPermission, cur.PendingPermission, func() {
		changes.PendingPermission = clonePtr(cur.PendingPermission)
	})
	opt("awaiting_reply_since", old.AwaitingReplySince, cur.AwaitingReplySince, func() {
		changes.AwaitingReplySince = clonePtr(cur.AwaitingReplySince)
	})
	opt("web_view", old.WebView, cur.WebView, func() { changes.WebView = clonePtr(cur.WebView) })
	opt("permission_mode", old.PermissionMode, cur.PermissionMode, func() { changes.PermissionMode = clonePtr(cur.PermissionMode) })
	opt("permission_mode_saved", old.PermissionModeSaved, cur.PermissionModeSaved, func() {
		changes.PermissionModeSaved = clonePtr(cur.PermissionModeSaved)
	})
	opt("usage", old.Usage, cur.Usage, func() { changes.Usage = koewire.CloneSessionUsage(cur.Usage) })
	opt("voice_vocabulary", old.VoiceVocabulary, cur.VoiceVocabulary, func() {
		changes.VoiceVocabulary = cloneVoiceVocabulary(cur.VoiceVocabulary)
	})
	opt("state", old.State, cur.State, func() { changes.State = clonePtr(cur.State) })
	opt("waiting_for", old.WaitingFor, cur.WaitingFor, func() { changes.WaitingFor = clonePtr(cur.WaitingFor) })
	opt("waiting_since", old.WaitingSince, cur.WaitingSince, func() { changes.WaitingSince = clonePtr(cur.WaitingSince) })
	opt("dormant", old.Dormant, cur.Dormant, func() { changes.Dormant = clonePtr(cur.Dormant) })
	opt("queued_messages", old.QueuedMessages, cur.QueuedMessages, func() {
		changes.QueuedMessages = clonePtr(cur.QueuedMessages)
	})
	opt("koe_footprint", old.KoeFootprint, cur.KoeFootprint, func() { changes.KoeFootprint = clonePtr(cur.KoeFootprint) })
	opt("koe_footprint_at", old.KoeFootprintAt, cur.KoeFootprintAt, func() { changes.KoeFootprintAt = clonePtr(cur.KoeFootprintAt) })
	opt("agent_terminal_open_on", old.AgentTerminalOpenOn, cur.AgentTerminalOpenOn, func() {
		changes.AgentTerminalOpenOn = clonePtr(cur.AgentTerminalOpenOn)
	})
	opt("attention_route", old.AttentionRoute, cur.AttentionRoute, func() { changes.AttentionRoute = clonePtr(cur.AttentionRoute) })
	opt("attention_routed_at", old.AttentionRoutedAt, cur.AttentionRoutedAt, func() {
		changes.AttentionRoutedAt = clonePtr(cur.AttentionRoutedAt)
	})
	return changes, unset, n > 0
}

// cloneSession is a deep copy of s (what a caller may keep or change).
func cloneSession(s *koewire.Session) koewire.Session {
	c := *s
	c.ProjectID = clonePtr(s.ProjectID)
	c.TaskArea = clonePtr(s.TaskArea)
	c.Role = clonePtr(s.Role)
	c.Provider = clonePtr(s.Provider)
	c.ProviderCapabilities = slices.Clone(s.ProviderCapabilities)
	c.ImageInput = clonePtr(s.ImageInput)
	c.Model = clonePtr(s.Model)
	c.AgentSessionID = clonePtr(s.AgentSessionID)
	c.TurnOrigin = clonePtr(s.TurnOrigin)
	c.CurrentTool = clonePtr(s.CurrentTool)
	c.ActiveSubagentIDs = slices.Clone(s.ActiveSubagentIDs)
	if c.ActiveSubagentIDs == nil {
		c.ActiveSubagentIDs = []string{}
	}
	if s.PendingPermission != nil {
		pp := *s.PendingPermission
		pp.ToolUseID = clonePtr(pp.ToolUseID)
		pp.Question = cloneQuestion(pp.Question)
		pp.Route = clonePtr(pp.Route)
		pp.RoutedAt = clonePtr(pp.RoutedAt)
		pp.KoeNote = clonePtr(pp.KoeNote)
		c.PendingPermission = &pp
	}
	c.AwaitingReplySince = clonePtr(s.AwaitingReplySince)
	c.WebView = clonePtr(s.WebView)
	c.PermissionMode = clonePtr(s.PermissionMode)
	c.PermissionModeSaved = clonePtr(s.PermissionModeSaved)
	c.Usage = koewire.CloneSessionUsage(s.Usage)
	c.VoiceVocabulary = cloneVoiceVocabulary(s.VoiceVocabulary)
	c.State = clonePtr(s.State)
	c.WaitingFor = clonePtr(s.WaitingFor)
	if c.WaitingFor != nil {
		c.WaitingFor.PlanIDs = slices.Clone(c.WaitingFor.PlanIDs)
	}
	c.WaitingSince = clonePtr(s.WaitingSince)
	c.Dormant = clonePtr(s.Dormant)
	c.QueuedMessages = clonePtr(s.QueuedMessages)
	c.KoeFootprint = clonePtr(s.KoeFootprint)
	c.KoeFootprintAt = clonePtr(s.KoeFootprintAt)
	c.AgentTerminalOpenOn = clonePtr(s.AgentTerminalOpenOn)
	c.AttentionRoute = clonePtr(s.AttentionRoute)
	c.AttentionRoutedAt = clonePtr(s.AttentionRoutedAt)
	return c
}

// cloneVoiceVocabulary is a deep copy of v, with both lists present (the
// wire requires them).
func cloneVoiceVocabulary(v *koewire.VoiceVocabulary) *koewire.VoiceVocabulary {
	if v == nil {
		return nil
	}
	return &koewire.VoiceVocabulary{Terms: append([]string{}, v.Terms...), Boosted: append([]string{}, v.Boosted...)}
}

func cloneQuestion(q *koewire.Question) *koewire.Question {
	if q == nil {
		return nil
	}
	c := *q
	c.Answers = slices.Clone(q.Answers)
	c.Questions = make([]koewire.QuestionItem, len(q.Questions))
	for i, it := range q.Questions {
		it.Options = slices.Clone(it.Options)
		c.Questions[i] = it
	}
	return &c
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
