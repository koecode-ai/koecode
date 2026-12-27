// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package messages

import (
	"context"

	"koecode.ai/engine/internal/session"
)

// Handle takes one event as if from the bus (the tests have no bus).
func (s *Service) Handle(ev session.Event) { s.handle(ev) }

// HeadWaiting is what the first entry queued for session id waits for
// now, as a send of it would answer; "" when none is queued.
func (s *Service) HeadWaiting(id string) Waiting {
	s.mu.Lock()
	var head *Entry
	if q := s.queues[id]; q != nil && len(q.items) > 0 {
		head = q.items[0]
	}
	s.mu.Unlock()
	if head == nil {
		return ""
	}
	return s.waiting(id, head)
}

// QueueRacingTheQueue is Queue with the queue's own goroutine trying the
// target's queue between the entry's queueing and its sender's delivery,
// as a wake left by an earlier delivery may.
func (s *Service) QueueRacingTheQueue(ctx context.Context, e Entry) Result {
	target, _ := s.cfg.Sessions.Session(e.Target)
	if e.Kind == "" {
		e.Kind = KindMessage
	}
	own, err := s.enqueue(target, e, true)
	if err != nil {
		panic(err)
	}
	s.try(own.Target)
	return s.deliverOwn(ctx, own, target)
}
