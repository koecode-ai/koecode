// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"slices"

	"koecode.ai/engine/internal/provider"
)

// SubagentRecordMax is how many subagents a session remembers; the oldest
// stopped ones are forgotten first.
const SubagentRecordMax = 1024

// Subagents are a session's subagents (the agent's child sessions or
// threads), running until their end is seen. It is not safe for concurrent
// use: the provider's mapper guards it.
type Subagents struct {
	running *Recent[string, bool]
}

// Reset forgets every subagent (the session follows another conversation).
func (s *Subagents) Reset() { s.running = NewRecent[string, bool](SubagentRecordMax) }

func (s *Subagents) ensure() {
	if s.running == nil {
		s.Reset()
	}
}

// Known tells whether id is a subagent of the session, running or not.
func (s *Subagents) Known(id string) bool {
	s.ensure()
	return s.running.Has(id)
}

// Running tells whether subagent id runs.
func (s *Subagents) Running(id string) bool {
	s.ensure()
	return s.running.Value(id)
}

// Owner tells whether events of id are the session's: root's own (sub "")
// or a subagent's (sub is its id).
func (s *Subagents) Owner(id, root string) (sub string, ok bool) {
	if id == root {
		return "", true
	}
	if s.Known(id) {
		return id, true
	}
	return "", false
}

// Start follows subagent id: EvSubagentStarted (with source, its type)
// the first time it is named, nothing after.
func (s *Subagents) Start(id, source string) []provider.Event {
	if s.Known(id) {
		return nil
	}
	return s.Resume(id, source)
}

// Resume starts a new execution of a known child only on its own start signal.
func (s *Subagents) Resume(id, source string) []provider.Event {
	if s.Running(id) {
		return nil
	}
	s.running.Set(id, true)
	return []provider.Event{{Kind: provider.EvSubagentStarted, SubagentID: id, Source: source}}
}

// Follow records subagent id as the session's without reporting it (one
// of before, found after a cut): its events are the session's, its start
// and stop are not reported.
func (s *Subagents) Follow(id string) {
	if !s.Known(id) {
		s.running.Set(id, false)
	}
}

// Stop is EvSubagentStopped of a subagent seen running, nothing otherwise.
func (s *Subagents) Stop(id string) []provider.Event {
	if !s.Running(id) {
		return nil
	}
	s.running.Set(id, false)
	return []provider.Event{{Kind: provider.EvSubagentStopped, SubagentID: id}}
}

// StopAll stops the subagents still running (the session's turn ended
// without their end), in the order they started.
func (s *Subagents) StopAll() []provider.Event {
	s.ensure()
	var out []provider.Event
	for _, id := range slices.Clone(s.running.Keys()) {
		out = append(out, s.Stop(id)...)
	}
	return out
}
