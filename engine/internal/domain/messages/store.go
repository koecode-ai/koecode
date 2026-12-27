// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages

import (
	"context"
	"fmt"
	"slices"
	"time"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/provenance"
)

// The queues' file: <state dir>/messages/queue.json.
const (
	DirName  = "messages"
	FileName = "queue.json"
)

// Kind is what a queued entry is.
type Kind string

// The kinds of entry.
const (
	// KindMessage: another session's message, or Koe's.
	KindMessage Kind = "message"
	// KindDigest: Koe's wake digest, or its inbox answers.
	KindDigest Kind = "digest"
	// KindNotice: the app's notice (a plan's, a drop notice to a sender).
	KindNotice Kind = "notice"
	// KindHandoff: a handoff to a fresh conversation.
	KindHandoff Kind = "handoff"
	// KindContinuation: the prompt that carries on after a mode change.
	KindContinuation Kind = "continuation"
	// KindFirstPrompt: a session's first prompt, given when it was made or
	// opened.
	KindFirstPrompt Kind = "first_prompt"
)

// Entry is a delivery queued for one session. It is persisted.
type Entry struct {
	// ID is the message id its delivery and its turn carry.
	ID string `json:"id"`
	// Target is the session it goes to (ids.Norm), TargetName its name
	// when it was queued, for its sender's notice.
	Target     string `json:"target"`
	TargetName string `json:"target_name,omitempty"`
	Text       string `json:"text"`
	Kind       Kind   `json:"kind"`
	// Origin is the provenance the target records.
	Origin provenance.Origin `json:"-"`
	// From is the session that sent it ("" for the engine's own): its
	// sender's notices go there, and DiscardFrom drops by it.
	From     string    `json:"from,omitempty"`
	QueuedAt time.Time `json:"queued_at"`
	// InFlight: the gates let its delivery type it (session.Delivery.Typing).
	// An entry found so at load may have reached the agent: it is reported,
	// never typed again.
	InFlight bool `json:"in_flight,omitempty"`
	// delivering: its delivery began in this run, the gates' wait
	// included; the drops and the withdrawals leave it to the delivery, but
	// for one waiting for a turn's safe point (stopWait). Never saved.
	delivering bool
	// stopWait, while it waits for the safe point of the turn it goes into,
	// ends that wait; withdrawn, once its sender withdrew it then, keeps
	// the gates from letting it go (Service.typing). Never saved.
	stopWait  context.CancelFunc
	withdrawn bool
	// sending: its sender delivers it on its own goroutine (Queue,
	// deliverOwn), so the queue's goroutines leave it until the sender
	// lets it go: the sender hears what became of it, not that it was
	// queued while the queue took it. Never saved.
	sending bool
	// unfit: its target's agent cannot take it inside a turn
	// (session.NotNowUnfit), so it waits for the turn's end. Never saved.
	unfit bool
	// inTurn: it went inside the turn its target ran, for its report.
	// Never saved.
	inTurn bool
	// Topic is its sender's own name for what it is (Koe's wake digest,
	// its inbox answers, a note), for Holds and its report.
	Topic string `json:"topic,omitempty"`
	// Refs are its sender's ids it carries (the decisions whose answers it
	// gives), for its report.
	Refs []string `json:"refs,omitempty"`
	// UserTurn: Koe sent it in a turn the user opened, for its footprint
	// (session.TurnOpening.ByUserForFootprint). When the user takes the
	// target from Koe, the messages of Koe without it leave the queue
	// (DropTaken); the ones with it stay. Saved.
	UserTurn bool `json:"user_turn,omitempty"`
}

// userPrompt tells whether e is the user's own first prompt (a first
// prompt with no provenance: the user's word, a user item and turn). The
// queue sends the user's word for this kind only.
func (e *Entry) userPrompt() bool { return e.Kind == KindFirstPrompt && e.Origin.Kind == "" }

// taken tells whether e's delivery has it: it began in this run, or it is
// marked in flight.
func (e *Entry) taken() bool { return e.delivering || e.InFlight }

// withdrawable tells whether e may leave its queue at its sender's
// withdrawal: one no delivery has, or one that waits for a turn's safe
// point and has not gone. The service's lock is held.
func (e *Entry) withdrawable() bool {
	return !e.taken() || !e.InFlight && e.stopWait != nil
}

// withdraw ends the wait of e, withdrawable and out of its queue, for a
// turn's safe point: the gates will not let it go now. The service's lock is
// held.
func (e *Entry) withdraw() {
	if e.delivering {
		e.withdrawn = true
		e.stopWait()
	}
}

// retiredOrderKind is the origin kind of a user's order an engine before
// queued: no longer delivered.
const retiredOrderKind provenance.Kind = "order"

// storedOrigin is provenance.Origin as the file keeps it.
type storedOrigin struct {
	Kind       provenance.Kind `json:"kind"`
	DeviceID   string          `json:"device_id,omitempty"`
	DeviceName string          `json:"device_name,omitempty"`
	PlanID     string          `json:"plan_id,omitempty"`
	LogID      string          `json:"log_id,omitempty"`
	SenderID   string          `json:"sender_id,omitempty"`
	SenderName string          `json:"sender_name,omitempty"`
}

// storedEntry is an Entry as the file keeps it.
type storedEntry struct {
	Entry
	Origin storedOrigin `json:"origin"`
}

// stored is the file: each session's queue, oldest first, by id.
type stored struct {
	Queues map[string][]storedEntry `json:"queues,omitempty"`
}

func storeEntry(e *Entry) storedEntry {
	o := e.Origin
	return storedEntry{Entry: *e, Origin: storedOrigin{Kind: o.Kind, DeviceID: o.DeviceID, DeviceName: o.DeviceName,
		PlanID: o.PlanID, LogID: o.LogID, SenderID: o.SenderID, SenderName: o.SenderName}}
}

func loadEntry(s storedEntry) *Entry {
	e := s.Entry
	o := s.Origin
	e.Origin = provenance.Origin{Kind: o.Kind, DeviceID: o.DeviceID, DeviceName: o.DeviceName,
		PlanID: o.PlanID, LogID: o.LogID, SenderID: o.SenderID, SenderName: o.SenderName}
	return &e
}

// saveLocked writes every queue to the file, when there is one; a failure
// is logged, and the next change of any queue, or Close, saves it. s.mu is
// held.
func (s *Service) saveLocked() {
	if err := s.persistLocked(); err != nil {
		s.logUnsaved(err)
	}
}

// persistLocked writes every queue to the file, when there is one. s.mu is
// held.
func (s *Service) persistLocked() (err error) {
	if s.file == nil {
		return nil
	}
	defer func() { s.unsaved = err != nil }()
	v := stored{Queues: map[string][]storedEntry{}}
	for id, q := range s.queues {
		for _, e := range q.items {
			v.Queues[id] = append(v.Queues[id], storeEntry(e))
		}
	}
	return s.file.Update(func(cur *stored) error {
		*cur = v
		return nil
	})
}

// addLocked puts e at the end of session id's queue q and saves the queues.
// One that cannot be saved is not queued, as its sender is told: but for the
// app's own notices, which wait in memory, since nobody would hear that they
// were lost. s.mu is held.
func (s *Service) addLocked(id string, q *queue, e *Entry) error {
	q.items = append(q.items, e)
	if err := s.persistLocked(); err != nil {
		s.logUnsaved(err)
		if e.Kind != KindNotice {
			s.removeLocked(q, e)
			s.gcLocked(id, q)
			return notSaved(err)
		}
	}
	s.markLocked(id)
	return nil
}

// withdrawLocked takes out of session id's queue q the entries match accepts
// that may leave it (Entry.withdrawable), and returns them once the file no
// longer has them: when it cannot be saved the queue stays as it was, for
// their sender would be told that they are not delivered and a restart
// would find them. s.mu is held.
func (s *Service) withdrawLocked(id string, q *queue, match func(Entry) bool) ([]Entry, error) {
	was := q.items
	var out []*Entry
	q.items = slices.DeleteFunc(slices.Clone(was), func(e *Entry) bool {
		if !match(*e) || !e.withdrawable() {
			return false
		}
		out = append(out, e)
		return true
	})
	if len(out) == 0 {
		return nil, nil
	}
	if err := s.persistLocked(); err != nil {
		s.logUnsaved(err)
		q.items = was
		return nil, notSaved(err)
	}
	taken := make([]Entry, len(out))
	for i, e := range out {
		e.withdraw()
		taken[i] = *e
	}
	s.markLocked(id)
	s.gcLocked(id, q)
	return taken, nil
}

// notSaved is the error of a change of the queues that could not be saved.
func notSaved(err error) error { return fmt.Errorf("messages: the queue could not be saved: %w", err) }

func (s *Service) logUnsaved(err error) {
	s.cfg.Log.Error("messages: the queue could not be saved", "path", s.file.Path(), "err", err)
}

// open loads the queues in path. An unreadable file is moved aside, logged
// and told to the clients (an engine notice); the queues start empty.
func (s *Service) open(path string) error {
	f, recovered, err := jsonfile.Open[stored](path, jsonfile.Options[stored]{Now: s.cfg.Now})
	if err != nil {
		return err
	}
	s.file = f
	if recovered != "" {
		s.cfg.Log.Error("messages: the queue file could not be read; moved aside, the queues start empty", "moved_to", recovered)
		s.publishNotice("", "the messages queued for the sessions could not be read and were set aside in "+recovered)
	}
	v := f.Snapshot()
	for id, items := range v.Queues {
		q := s.queueLocked(id)
		for _, it := range items {
			if it.Origin.Kind == retiredOrderKind {
				// An order of the user from an engine before: orders are
				// gone, so it is never typed.
				s.cfg.Log.Info("messages: a retired order dropped at load", "to", id, "message_id", it.ID)
				continue
			}
			q.items = append(q.items, loadEntry(it))
		}
	}
	return nil
}
