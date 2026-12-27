// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// replay plays a recording (script.EnvRecording) step by step: when a
// request matches the recording's next step, the fake answers what the real
// server answered and sends that step's events to /api/event. The recorded
// session id becomes the session the client named (or the one it created),
// and the recorded user message id the id the client chose. GET
// requests are answered from the lookups recorded up to the last step
// played.
type replay struct {
	rec *recordings.Recording
	bus *bus
	// store keeps the messages of the session, as the last step played
	// recorded them.
	store func(session string, messages []byte)

	mu      sync.Mutex
	next    int // next step to match
	played  int // last step played, -1 for none
	session string
	dir     string
	extra   []string // more old/new pairs (message ids)
}

func newReplay(rec *recordings.Recording, b *bus, store func(string, []byte)) *replay {
	return &replay{rec: rec, bus: b, store: store, played: -1}
}

// replacer substitutes the placeholders and the ids bound so far.
func (r *replay) replacer() *strings.Replacer {
	home, _ := os.UserHomeDir()
	return recordings.Replacer(r.session, r.dir, strings.TrimSuffix(os.TempDir(), "/"), home, r.extra...)
}

// matchPath reports whether path matches a recorded path, where the Session
// placeholder stands for any session id; bound is the id it stood for.
func matchPath(recorded, path, session string) (bound string, ok bool) {
	rs, ps := strings.Split(recorded, "/"), strings.Split(path, "/")
	if len(rs) != len(ps) {
		return "", false
	}
	for i := range rs {
		if rs[i] == recordings.Session {
			if !strings.HasPrefix(ps[i], "ses") || (session != "" && ps[i] != session) {
				return "", false
			}
			bound = ps[i]
			continue
		}
		if rs[i] != ps[i] {
			return "", false
		}
	}
	return bound, true
}

// created binds a session the client created when the next step is the
// recorded creation, and plays that step.
func (r *replay) created(sess script.Session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.session != "" || r.next >= len(r.rec.Steps) {
		return
	}
	req := r.rec.Steps[r.next].Request
	if req.Method != http.MethodPost || req.Path != createPath {
		return
	}
	r.session, r.dir = sess.ID, sess.Directory
	r.play(r.next)
}

// handle answers a request that matches the next step (or the one after a
// recorded creation the client skipped, resuming a session instead) and
// plays it. It reports whether it answered.
func (r *replay) handle(w http.ResponseWriter, req *http.Request, body []byte, dirOf func(string) string) (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req.Method == http.MethodGet {
		return r.lookup(w, req.URL.Path)
	}
	for i := r.next; i < len(r.rec.Steps) && i <= r.next+1; i++ {
		step := r.rec.Steps[i]
		if i > r.next && !(r.rec.Steps[r.next].Request.Method == http.MethodPost && r.rec.Steps[r.next].Request.Path == createPath) {
			break
		}
		if step.Request.Method != req.Method {
			continue
		}
		bound, ok := matchPath(step.Request.Path, req.URL.Path, r.session)
		if !ok {
			continue
		}
		if r.session == "" && bound != "" {
			r.session = bound
			r.dir = dirOf(bound)
		}
		if step.Request.MessageID != "" {
			var b struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(body, &b) == nil && b.ID != "" {
				r.extra = append(r.extra, step.Request.MessageID, b.ID)
			}
		}
		status := step.Request.Status
		if status == 0 {
			status = http.StatusOK
		}
		rep := r.replacer()
		if len(step.Request.Response) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(rep.Replace(string(step.Request.Response))))
		} else {
			w.WriteHeader(status)
		}
		r.play(i)
		return status, true
	}
	return 0, false
}

// play sends step i's events and moves past it. Called with r.mu held.
func (r *replay) play(i int) {
	rep := r.replacer()
	for _, ev := range r.rec.Steps[i].Events {
		r.bus.publish([]byte(rep.Replace(string(ev))))
	}
	r.played, r.next = i, i+1
	messages := "/api/session/" + recordings.Session + "/message"
	for _, l := range r.rec.Steps[i].Lookups {
		if l.Path == messages && r.store != nil && r.session != "" {
			r.store(r.session, []byte(rep.Replace(string(l.Response))))
		}
	}
}

// lookup answers a GET from the last lookup of its path recorded up to the
// last step played. Called with r.mu held.
func (r *replay) lookup(w http.ResponseWriter, path string) (int, bool) {
	for i := r.played; i >= 0; i-- {
		lookups := r.rec.Steps[i].Lookups
		for j := len(lookups) - 1; j >= 0; j-- {
			l := lookups[j]
			if _, ok := matchPath(l.Path, path, r.session); !ok || r.session == "" && strings.Contains(l.Path, recordings.Session) {
				continue
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(r.replacer().Replace(string(l.Response))))
			return http.StatusOK, true
		}
	}
	return 0, false
}

// createPath is the route that creates a session.
const createPath = "/api/session"

// bus fans the events out to every /api/event subscriber, in order.
type bus struct {
	pace time.Duration

	mu   sync.Mutex
	subs map[chan []byte]struct{}
	q    chan []byte
}

func newBus(pace time.Duration) *bus {
	b := &bus{pace: pace, subs: map[chan []byte]struct{}{}, q: make(chan []byte, 1<<14)}
	go b.run()
	return b
}

func (b *bus) publish(ev []byte) { b.q <- ev }

func (b *bus) run() {
	for ev := range b.q {
		if b.pace > 0 {
			time.Sleep(b.pace)
		}
		b.mu.Lock()
		for c := range b.subs {
			select {
			case c <- ev:
			default: // a subscriber that does not read loses events, as with the real server
			}
		}
		b.mu.Unlock()
	}
}

func (b *bus) subscribe() chan []byte {
	c := make(chan []byte, 1<<12)
	b.mu.Lock()
	b.subs[c] = struct{}{}
	b.mu.Unlock()
	return c
}

func (b *bus) unsubscribe(c chan []byte) {
	b.mu.Lock()
	delete(b.subs, c)
	b.mu.Unlock()
}

// cut ends every subscription: their channels close, so their streams
// end, and no event published afterwards reaches them.
func (b *bus) cut() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.subs {
		delete(b.subs, c)
		close(c)
	}
}

// heartbeat is how often /api/event sends server.heartbeat.
const heartbeat = 10 * time.Second

var eventSeq struct {
	sync.Mutex
	n int
}

func serverEvent(typ string) []byte {
	eventSeq.Lock()
	eventSeq.n++
	n := eventSeq.n
	eventSeq.Unlock()
	return []byte(fmt.Sprintf(`{"id":"evt_fake%08d","type":%q,"data":{}}`, n, typ))
}

// serveEvents is GET /api/event: server.connected, then the bus and a
// heartbeat until the client goes.
func (s *server) serveEvents(w http.ResponseWriter, r *http.Request) {
	c := s.bus.subscribe()
	defer s.bus.unsubscribe(c)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	f, _ := w.(http.Flusher)
	send := func(ev []byte) bool {
		if _, err := fmt.Fprintf(w, "data: %s\n\n", ev); err != nil {
			return false
		}
		if f != nil {
			f.Flush()
		}
		return true
	}
	if !send(serverEvent("server.connected")) {
		return
	}
	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-c:
			if !ok || !send(ev) {
				return
			}
		case <-tick.C:
			if !send(serverEvent("server.heartbeat")) {
				return
			}
		}
	}
}

// defaultReply answers the control and state routes a recording does not
// (or no longer) covers, as the real server does with nothing to say.
func defaultReply(w http.ResponseWriter, r *http.Request) (int, bool) {
	if r.Method == http.MethodGet && r.URL.Path == "/api/command" {
		// The server's commands: the fake has one, review.
		return reply(w, []any{map[string]any{"name": "review", "description": "review changes"}}), true
	}
	_, rest, ok := sessionRoute(r.URL.Path)
	if !ok {
		return 0, false
	}
	switch r.Method {
	case http.MethodGet:
		switch rest {
		case "permission", "form", "message", "diff":
			return reply(w, []any{}), true
		}
	case http.MethodPost:
		switch {
		case rest == "interrupt":
			return reply(w, map[string]any{"interrupted": false}), true
		case rest == "synthetic", rest == "command", rest == "compact", rest == "agent", rest == "model":
			return reply(w, map[string]any{}), true
		case strings.HasPrefix(rest, "permission/") && strings.HasSuffix(rest, "/reply"),
			strings.HasPrefix(rest, "form/") && strings.HasSuffix(rest, "/reply"):
			return reply(w, map[string]any{}), true
		}
	case http.MethodDelete:
		if strings.HasPrefix(rest, "form/") {
			return reply(w, map[string]any{}), true
		}
	}
	return 0, false
}
