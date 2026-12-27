// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages

import (
	"maps"
	"slices"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// ExcerptRunes bounds a queue entry's excerpt (koewire.QueueEntry.Excerpt): an
// ellipsis ends one that was clipped.
const ExcerptRunes = 200

// The KoeWire view of a queue: session.queue reads
// it (View), session.queue_changed brings it again after every change of
// the queue (an entry queued, delivered, dropped or withdrawn) and after
// each try of it that changed what an entry waits for (the target's gate
// or session changing, Koe's pause), and Session.queued_messages is its
// length. An entry found in flight at load shows in no queue: it is
// never typed again (dropInFlight).

// listed tells whether e shows in its queue's view: every entry but one
// found in flight at load. s.mu is held.
func (e *Entry) listed() bool { return !e.InFlight || e.delivering }

// View is session id's queue as KoeWire shows it (session.queue): its entries
// in delivery order, each with its sender, its kind, its queue time, its
// excerpt and what it waits for now (the words of Waiting). Empty, never
// nil, for none.
func (s *Service) View(id string) []koewire.QueueEntry {
	id = ids.Norm(id)
	s.mu.Lock()
	var list []*Entry
	var seen []Entry
	if q := s.queues[id]; q != nil {
		for _, e := range q.items {
			if e.listed() {
				list, seen = append(list, e), append(seen, *e)
			}
		}
	}
	s.mu.Unlock()
	out := make([]koewire.QueueEntry, 0, len(list))
	for i, e := range list {
		v := s.entryView(&seen[i])
		// What it waits for is read as a send of it answers (waiting), out
		// of s.mu: it reads the target's input gate.
		w := s.waiting(id, e)
		v.Waiting = koewire.QueueWaiting(w)
		out = append(out, v)
	}
	return out
}

// entryView is e's KoeWire view but for what it waits for.
func (s *Service) entryView(e *Entry) koewire.QueueEntry {
	kind, sender := s.senderOf(e)
	return koewire.QueueEntry{ID: e.ID, Sender: sender, Kind: kind, QueuedAt: e.QueuedAt.UnixMilli(), Excerpt: Excerpt(e.Text)}
}

// Excerpt is the start of a queued message's text as its view shows it:
// on one line, defanged as provenance.Data defangs another agent's text
// (no line of it reads as the engine's own [KoeCode] header), and clipped
// to ExcerptRunes with an ellipsis.
func Excerpt(text string) string {
	return ids.ClipEllipsis(strings.Join(strings.Fields(provenance.Defang(text)), " "), ExcerptRunes)
}

// senderOf is the kind and the sender of e, from the provenance its target
// records: another session's message, Koe's, the engine's own notices (a
// digest, a plan's, the app's), and the user's (a device's, a local
// client's, or none: the user's first prompt).
func (s *Service) senderOf(e *Entry) (koewire.QueueEntryKind, koewire.QueueSender) {
	switch e.Origin.Kind {
	case provenance.KindSession:
		id := ids.Norm(e.Origin.SenderID)
		if id == "" {
			id = e.From
		}
		return koewire.QueueEntryKindSession, koewire.QueueSender{Kind: koewire.QueueSenderKindSession, SessionID: optString(id), Name: optString(e.Origin.SenderName)}
	case provenance.KindKoe:
		sender := koewire.QueueSender{Kind: koewire.QueueSenderKindKoe, SessionID: optString(e.From)}
		if from, ok := s.cfg.Sessions.Session(e.From); ok && e.From != "" {
			sender.Name = optString(from.Name)
		}
		return koewire.QueueEntryKindKoe, sender
	case provenance.KindDevice, provenance.KindLocal, "":
		return koewire.QueueEntryKindUser, koewire.QueueSender{Kind: koewire.QueueSenderKindUser}
	}
	// A digest, a plan's notice, the app's own message.
	return koewire.QueueEntryKindNotice, koewire.QueueSender{Kind: koewire.QueueSenderKindEngine}
}

// optString is s, nil when empty.
func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// QueueCount is what Config.Count is told: the length of a session's
// queue view.
type QueueCount func(id string, n int)

// markLocked notes that the queues of targets changed, for the next flush.
// s.mu is held.
func (s *Service) markLocked(targets ...string) {
	for _, id := range targets {
		s.dirty[ids.Norm(id)] = true
	}
}

// flush tells what changed in the queues marked since the last one: the
// session's queued_messages (Config.Count) and session.queue_changed
// (Config.Publisher), for each queue whose view is not the one told last.
// It runs with s.mu released, since both reach the session manager, which
// publishes under its own lock; one flush at a time, each reading the
// views after taking the marks, so the last one told is never older than
// the last change.
func (s *Service) flush() {
	s.fmu.Lock()
	defer s.fmu.Unlock()
	s.mu.Lock()
	marked := slices.Sorted(maps.Keys(s.dirty))
	clear(s.dirty)
	s.mu.Unlock()
	for _, id := range marked {
		view := s.View(id)
		if last, ok := s.told[id]; ok && slices.EqualFunc(last, view, sameEntry) {
			continue
		}
		if len(view) == 0 {
			// An empty queue told once is told again only once it changes.
			s.told[id] = nil
		} else {
			s.told[id] = view
		}
		if s.cfg.Count != nil {
			s.cfg.Count(id, len(view))
		}
		s.publishQueue(id, view)
	}
}

// sameEntry tells whether two views of an entry are the same.
func sameEntry(a, b koewire.QueueEntry) bool {
	return a.ID == b.ID && a.Kind == b.Kind && a.Waiting == b.Waiting && a.Excerpt == b.Excerpt && a.QueuedAt == b.QueuedAt &&
		a.Sender.Kind == b.Sender.Kind && ptrEq(a.Sender.SessionID, b.Sender.SessionID) && ptrEq(a.Sender.Name, b.Sender.Name)
}

func ptrEq[T comparable](a, b *T) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// publishQueue publishes session id's queue view (session.queue_changed)
// on the session's topic.
func (s *Service) publishQueue(id string, view []koewire.QueueEntry) {
	if s.cfg.Publisher == nil {
		return
	}
	topic := session.SessionTopic(id)
	if snap, ok := s.cfg.Sessions.Session(id); ok && snap.ProjectID != nil {
		topic.ProjectID = *snap.ProjectID
	}
	s.cfg.Publisher.Publish(session.Event{Topic: topic, Time: s.cfg.Now(), Frame: &koewire.SessionQueueChanged{SessionID: id, Entries: view}})
}
