// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/recfile"
)

// replay plays a recording: a client message that matches the next step
// of the recording (see matches) gets the server messages the real server
// sent after it, with the placeholders filled in and the response's id set
// to the client's. A step may be passed over when its client message is a
// notification, thread/name/set, thread/inject_items or a request the
// real server answered with an error (the recorder's probes), so a client
// that does not send them still plays the rest.
//
// The recorded thread ({{thread}}) becomes the one the client starts (a
// new id) or resumes (its id). A user message's clientId is the
// clientUserMessageId of the client's turn/start or turn/steer, as the
// real server echoes it (a steer's since 0.175.0): the recorded one, or
// {{clientId}} in a hand-written line, is replaced. Every other id the
// recording numbers (recfile.UUID: turns, items, child threads) gets a
// new one, the same for the same number all along the replay; the
// client's turn/steer and turn/interrupt carry them back, and a recorded
// one matches them. The server's request ids are the recorded ones.
//
// thread/read, thread/turns/list and thread/items/list are answered from
// the last lookup of the same method (and the same includeTurns) recorded
// up to the step played last, or from the recording's last one when none
// was played yet (a server that only reads the history).
type replay struct {
	rec  *recordings.Recording
	next int
	// ids gives each recfile.UUID(n) its id in this replay.
	ids func(n int) string
}

func newReplay(rec *recordings.Recording, newID func() string) *replay {
	return &replay{rec: rec, ids: recfile.NewIDs(newID)}
}

// expand is raw, a recorded message, with this replay's id in each
// recfile.UUID(n).
func (rp *replay) expand(raw []byte) []byte {
	return []byte(recfile.Expand(string(raw), nil, rp.ids))
}

// skippable steps may be passed over (see replay).
var skippableMethods = []string{"initialized", "thread/name/set", "thread/inject_items"}

func (rp *replay) handle(s *server, m recordings.Message) bool {
	if m.IsRequest() && recordings.IsLookup(m.Method) {
		return rp.lookup(s, m)
	}
	i, c := recfile.NextRPCStep(rp.rec.Steps, rp.next, m, func(raw json.RawMessage) recordings.Message { return recordings.Decode(rp.expand(raw)) }, matches, skippable)
	if i < 0 {
		return false
	}
	rp.next = i + 1
	rp.play(s, rp.rec.Steps[i], c, m)
	return true
}

func skippable(c recordings.Message, st recordings.Step) bool {
	if c.IsNotification() || slices.Contains(skippableMethods, c.Method) {
		return true
	}
	r, ok := recfile.RecordedAnswer(st, c)
	return ok && len(r.Error) > 0
}

// matches reports whether the client's message m is the recorded client
// message c: the same method, or both responses with the same id. When the
// recorded params name a turn (turnId, expectedTurnId) or a thread other
// than the recorded one, m must name the same.
func matches(c, m recordings.Message) bool {
	if !recfile.SameRPC(c, m) {
		return false
	}
	if c.IsResponse() {
		return true
	}
	var cp, mp map[string]json.RawMessage
	_ = json.Unmarshal(c.Params, &cp)
	_ = json.Unmarshal(m.Params, &mp)
	for _, k := range []string{"turnId", "expectedTurnId", "threadId"} {
		want, ok := cp[k]
		if !ok {
			continue
		}
		var w string
		_ = json.Unmarshal(want, &w)
		if k == "threadId" && (w == recordings.Thread || c.Method != "thread/resume") {
			continue
		}
		var got string
		_ = json.Unmarshal(mp[k], &got)
		if got != w {
			return false
		}
	}
	return true
}

func (rp *replay) play(s *server, st recordings.Step, c, m recordings.Message) {
	var p params
	_ = json.Unmarshal(m.Params, &p)
	switch m.Method {
	case "thread/start":
		s.newThread(s.newID(), p.Cwd)
	case "thread/resume":
		if ok := rp.resumes(st, c); ok {
			s.newThread(p.ThreadID, p.Cwd)
		}
	}
	rep := s.replacer("")
	echo := clientIDEcho(c, p)
	for i, raw := range st.Server {
		if i > 0 && s.pace > 0 {
			time.Sleep(s.pace)
		}
		out := rp.expand([]byte(echo.Replace(rep.Replace(string(raw)))))
		if r := recordings.Decode(raw); r.IsResponse() && c.IsRequest() && string(r.ID) == string(c.ID) {
			out = recfile.WithID(out, m.ID)
		}
		s.sendRaw(out)
	}
}

// clientIDEcho replaces, in the server's answer to turn/start or
// turn/steer, the recorded clientId of the user message with the client's
// clientUserMessageId.
func clientIDEcho(c recordings.Message, p params) *strings.Replacer {
	if (c.Method != "turn/start" && c.Method != "turn/steer") || p.ClientUserMessageID == "" {
		return strings.NewReplacer()
	}
	var cp params
	_ = json.Unmarshal(c.Params, &cp)
	pairs := []string{"{{clientId}}", p.ClientUserMessageID}
	if cp.ClientUserMessageID != "" {
		pairs = append(pairs, `"clientId":"`+cp.ClientUserMessageID+`"`, `"clientId":"`+p.ClientUserMessageID+`"`)
	}
	return strings.NewReplacer(pairs...)
}

// resumes reports whether the recorded resume succeeded.
func (rp *replay) resumes(st recordings.Step, c recordings.Message) bool {
	r, ok := recfile.RecordedAnswer(st, c)
	return ok && len(r.Error) == 0
}

func (rp *replay) lookup(s *server, m recordings.Message) bool {
	var p params
	_ = json.Unmarshal(m.Params, &p)
	find := func(steps []recordings.Step) *recordings.Lookup {
		for i := len(steps) - 1; i >= 0; i-- {
			for j := len(steps[i].Lookups) - 1; j >= 0; j-- {
				l := steps[i].Lookups[j]
				var lp params
				req := recordings.Decode(l.Request)
				_ = json.Unmarshal(req.Params, &lp)
				if req.Method == m.Method && lp.IncludeTurns == p.IncludeTurns {
					return &l
				}
			}
		}
		return nil
	}
	l := find(rp.rec.Steps[:rp.next])
	if l == nil {
		l = find(rp.rec.Steps)
	}
	if l == nil {
		return false
	}
	out := rp.expand([]byte(s.replacer(p.ThreadID).Replace(string(l.Response))))
	s.sendRaw(recfile.WithID(out, m.ID))
	return true
}

// replacer fills in a recording's placeholders: the thread (thread, or
// the current one), the working folder, CODEX_HOME, the folder above the
// working folder and the home folder.
func (s *server) replacer(thread string) *strings.Replacer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if thread == "" {
		thread = s.thread
	}
	home, _ := os.UserHomeDir()
	return recordings.Replacer(thread, s.cwd, s.home, filepath.Dir(s.cwd), home)
}
