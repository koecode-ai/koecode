// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// queueRecorder hears what the messages service tells of the queues: the
// count, written into the fake session as the session manager does, and
// session.queue_changed.
type queueRecorder struct {
	live   *liveSessions
	mu     sync.Mutex
	events []*koewire.SessionQueueChanged
}

func (q *queueRecorder) count(id string, n int) {
	q.live.mu.Lock()
	defer q.live.mu.Unlock()
	for i := range q.live.sessions {
		if q.live.sessions[i].ID == id {
			q.live.sessions[i].QueuedMessages = nil
			if n > 0 {
				c := int64(n)
				q.live.sessions[i].QueuedMessages = &c
			}
		}
	}
}

func (q *queueRecorder) Publish(ev session.Event) {
	if f, ok := ev.Frame.(*koewire.SessionQueueChanged); ok {
		q.mu.Lock()
		q.events = append(q.events, f)
		q.mu.Unlock()
	}
}

func (q *queueRecorder) eventsFor(id string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for _, e := range q.events {
		if e.SessionID == id {
			n++
		}
	}
	return n
}

// nthFor is the n-th (from 0) queue event of session id.
func (q *queueRecorder) nthFor(id string, n int) *koewire.SessionQueueChanged {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, e := range q.events {
		if e.SessionID == id {
			if n == 0 {
				return e
			}
			n--
		}
	}
	return &koewire.SessionQueueChanged{}
}

// A session asks the user a question, and four messages
// come for it while it waits, from another session and then from Koe.
// Every reader names the wait (list_recipients: waiting_for_user, a
// question from a hook, queued_messages 4); the queue lists the four, the
// head waiting for the user and the rest behind it; nobody is refused, and
// Koe's four sends are logged queued. Once the question is answered the
// four are delivered in order, one per turn, each change told.
func TestPendingQuestionQueuesEveryone(t *testing.T) {
	for _, from := range []string{"session", "koe"} {
		t.Run(from, func(t *testing.T) {
			rec := &queueRecorder{}
			k := newKoeRig(t, func(c *messages.Config) { c.Count = rec.count; c.Publisher = rec })
			rec.live = k.live
			ask := func(open bool) {
				k.live.mu.Lock()
				for i := range k.live.sessions {
					if s := &k.live.sessions[i]; s.ID == msgCodex {
						s.State, s.WaitingFor, s.PendingPermission = new(koewire.SessionStateIdle), nil, nil
						if open {
							s.Activity = koewire.SessionActivityWaitingPermission
							s.State = new(koewire.SessionStateWaitingForUser)
							s.WaitingFor = &koewire.SessionWait{Kind: koewire.SessionWaitKindQuestion, Signal: koewire.WaitSignalHook}
							s.PendingPermission = &koewire.PendingPermission{Tool: "AskUserQuestion", Question: &koewire.Question{
								Questions: []koewire.QuestionItem{{Question: "¿Seguimos?", Options: []koewire.QuestionOption{{Label: "Sí"}, {Label: "No"}}}}, Answers: []int64{}}}
						} else {
							s.Activity = koewire.SessionActivityIdle
						}
					}
				}
				k.live.mu.Unlock()
				hold := session.InputHolds(0)
				if open {
					hold = session.HoldAwaiting
				}
				k.setHold(msgCodex, hold)
			}
			ask(true)
			for i := range 4 {
				msg := fmt.Sprintf("mensaje %d", i+1)
				var res *koewire.McpCallResult
				if from == "koe" {
					res = k.koeSend("Web/worker", msg, "the plan says go on")
				} else {
					res = k.send(catalog.RoleStandard, "Web/worker", msg)
				}
				if isError(res) || !strings.Contains(text(res), "The message is queued") {
					t.Fatalf("send %d refused: %s", i+1, text(res))
				}
			}
			k.svc.Settle()

			res := k.tools.Run(Call{Ctx: context.Background(), Session: msgCaller}, "list_recipients", Args{})
			var got []map[string]any
			if err := json.Unmarshal([]byte(text(res)), &got); err != nil {
				t.Fatalf("%v: %s", err, text(res))
			}
			i := slices.IndexFunc(got, func(r map[string]any) bool { return r["to"] == "Web/worker" })
			if i < 0 {
				t.Fatalf("no worker in %s", text(res))
			}
			w := got[i]
			wf, _ := w["waiting_for"].(map[string]any)
			if w["state"] != "waiting_for_user" || wf["kind"] != "question" || wf["signal"] != "hook" || w["queued_messages"] != 4.0 {
				t.Fatalf("recipient %v", w)
			}

			view := k.svc.View(msgCodex)
			if len(view) != 4 || view[0].Waiting != koewire.QueueWaitingUser {
				t.Fatalf("queue %+v", view)
			}
			kind := koewire.QueueEntryKindSession
			if from == "koe" {
				kind = koewire.QueueEntryKindKoe
			}
			for j, e := range view {
				if e.Kind != kind || e.Excerpt != fmt.Sprintf("mensaje %d", j+1) || j > 0 && e.Waiting != koewire.QueueWaitingBehind {
					t.Errorf("entry %d: %+v", j, e)
				}
			}
			told := rec.eventsFor(msgCodex)
			if told != 4 {
				t.Errorf("%d queue events for four sends", told)
			}
			if from == "koe" {
				steps := k.steps(t)
				if len(steps) != 4 {
					t.Fatalf("log %+v", steps)
				}
				for j, s := range steps {
					if s.Outcome != autonomy.OutcomeQueued || s.Refusal != "" {
						t.Errorf("Koe's send %d: %+v", j+1, s)
					}
				}
			}

			// The user answers: the four go, in order, one per turn.
			ask(false)
			for j := range 4 {
				k.svc.Settle()
				k.mu.Lock()
				n := len(k.delivered)
				k.mu.Unlock()
				if n != j+1 {
					t.Fatalf("after turn %d: %d delivered", j, n)
				}
				if s, _ := k.live.Session(msgCodex); 3-j > 0 && (s.QueuedMessages == nil || *s.QueuedMessages != int64(3-j)) || 3-j == 0 && s.QueuedMessages != nil {
					t.Fatalf("after delivery %d: queued_messages %v", j+1, s.QueuedMessages)
				}
				k.endLastTurn(msgCodex)
			}
			k.svc.Settle()
			k.mu.Lock()
			want := []string{msgCodex + ": mensaje 1", msgCodex + ": mensaje 2", msgCodex + ": mensaje 3", msgCodex + ": mensaje 4"}
			if !slices.Equal(k.delivered, want) {
				t.Errorf("delivered %v", k.delivered)
			}
			k.mu.Unlock()
			// The answer changes what the head waits for (told once, with
			// the four still queued), then each delivery is told.
			if got := rec.eventsFor(msgCodex) - told; got != 5 {
				t.Errorf("%d queue events for the answer and four deliveries", got)
			} else if ev := rec.nthFor(msgCodex, told); len(ev.Entries) != 4 || ev.Entries[0].Waiting == koewire.QueueWaitingUser {
				t.Errorf("the answer's queue event %+v", ev.Entries)
			}
			if k.svc.Pending(msgCodex) != 0 {
				t.Errorf("%d left", k.svc.Pending(msgCodex))
			}
		})
	}
}
