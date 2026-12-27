// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages

import (
	"slices"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// Discarded is a queued message dropped by DiscardFrom: its target's id
// and name and its text.
type Discarded struct {
	Target string
	To     string
	Text   string
}

// DiscardFrom drops every queued message the session senderID sent, but
// one being delivered, with no notice to anybody, and returns them (a
// paused sender's messages must not go out later).
func (s *Service) DiscardFrom(senderID string) []Discarded {
	sender := ids.Norm(senderID)
	if sender == "" {
		return nil
	}
	defer s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Discarded
	for id, q := range s.queues {
		q.items = slices.DeleteFunc(q.items, func(e *Entry) bool {
			if e.From != sender || !e.withdrawable() {
				return false
			}
			e.withdraw()
			out = append(out, Discarded{Target: e.Target, To: e.TargetName, Text: e.Text})
			s.markLocked(id)
			return true
		})
	}
	if len(out) > 0 {
		s.changedLocked()
	}
	return out
}

// DropTaken drops from session id's queue the messages of Koe sent in a
// turn the user did not open (Entry.UserTurn false), but one being
// delivered: the user took the session from Koe. Koe gets the app's
// notice of each, as for any message dropped, and Config.Taken hears them
// for Koe's log. The ones Koe sent in a turn the user opened stay.
func (s *Service) DropTaken(id string) []Discarded {
	id = ids.Norm(id)
	s.mu.Lock()
	q := s.queues[id]
	if q == nil {
		s.mu.Unlock()
		return nil
	}
	var drops []dropped
	var out []Discarded
	q.items = slices.DeleteFunc(q.items, func(e *Entry) bool {
		if e.Origin.Kind != provenance.KindKoe || e.UserTurn || !e.withdrawable() {
			return false
		}
		e.withdraw()
		drops = append(drops, dropped{e, whyTaken, CauseTaken})
		out = append(out, Discarded{Target: e.Target, To: e.TargetName, Text: e.Text})
		return true
	})
	if len(drops) > 0 {
		s.changedLocked(id)
		s.gcLocked(id, q)
	}
	s.mu.Unlock()
	if len(drops) == 0 {
		return nil
	}
	s.flush()
	s.finish(drops, nil, nil)
	if s.cfg.Taken != nil {
		target, _ := s.cfg.Sessions.Session(id)
		if target.ID == "" {
			target = koewire.Session{ID: id, Name: out[0].To}
		}
		s.cfg.Taken(target, out)
	}
	return out
}
