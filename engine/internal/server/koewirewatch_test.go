// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// koewireWatch: a KoeWire client that keeps its copy of the sessions and of the
// watched chats from the frames it reads, as an app does, so a test waits
// on the state a client sees rather than on single frames.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

type koewireWatch struct {
	*testclient.KoeWire
	sessions map[string]*koewire.Session
	items    map[string]koewire.ChatItem // session id + "/" + item id
	order    []string                    // the keys of items, by first arrival
	// seen are the frames read, in order.
	seen []koewire.Frame
}

// watchKoeWire connects a KoeWire client that watches every session's chat; it
// starts from session.list.
func (f *dispatchFixture) watchKoeWire(t *testing.T) *koewireWatch {
	t.Helper()
	return newKoeWireWatch(t, testclient.ConnectKoeWire(t, f.dialLocal(t), true))
}

// newKoeWireWatch watches every chat on c and seeds the sessions from
// session.list.
func newKoeWireWatch(t *testing.T, c *testclient.KoeWire) *koewireWatch {
	t.Helper()
	w := &koewireWatch{KoeWire: c, sessions: map[string]*koewire.Session{}, items: map[string]koewire.ChatItem{}}
	w.call(t, koewire.MethodChatWatch, &koewire.ChatWatchParams{All: ptr(true)})
	w.list(t)
	return w
}

// list takes the sessions of session.list newer than the client's copy
// (a session the client made with a call it did not keep the frames of).
func (w *koewireWatch) list(t *testing.T) {
	t.Helper()
	list, err := koewire.RPCSessionList.ParseResult(w.call(t, koewire.MethodSessionList, &koewire.SessionListParams{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list.Sessions {
		if prev := w.sessions[s.ID]; prev == nil || s.Rev > prev.Rev {
			w.sessions[s.ID] = &s
		}
	}
}

// apply keeps what a frame changes.
func (w *koewireWatch) apply(fr koewire.Frame) {
	w.seen = append(w.seen, fr)
	switch m := fr.Msg.(type) {
	case *koewire.SessionUpsert:
		if prev := w.sessions[m.Session.ID]; prev == nil || m.Session.Rev > prev.Rev {
			s := m.Session
			w.sessions[s.ID] = &s
		}
	case *koewire.SessionPatch:
		if prev := w.sessions[m.SessionID]; prev != nil && m.Rev > prev.Rev {
			w.sessions[m.SessionID] = koewire.Patched(prev, m)
		}
	case *koewire.SessionRemoved:
		delete(w.sessions, m.SessionID)
	case *koewire.ChatUpsert:
		key := m.Item.SessionID + "/" + m.Item.ID
		prev, ok := w.items[key]
		if !ok {
			w.order = append(w.order, key)
		}
		if !ok || m.Item.Rev > prev.Rev {
			w.items[key] = m.Item
		}
	}
}

// call calls method; the frames before its answer are applied.
func (w *koewireWatch) call(t *testing.T, method string, params any) *koewire.RPCResult {
	t.Helper()
	res, before := w.CallKeep(method, params)
	for _, fr := range before {
		w.apply(fr)
	}
	return res
}

// mustCall is call that fails the test when the call fails.
func (w *koewireWatch) mustCall(t *testing.T, method string, params any) *koewire.RPCResult {
	t.Helper()
	res := w.call(t, method, params)
	if res.Error != nil {
		t.Fatalf("%s: %+v", method, res.Error)
	}
	return res
}

// within (15 s when 0).
func (w *koewireWatch) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	if ok() {
		return
	}
	ctx := testutil.Context(t, 15*time.Second)
	for {
		fr, _, err := w.Frame(ctx)
		if err != nil {
			t.Fatalf("waiting for %s: %v; seen %s", what, err, frameTypes(w.seen))
		}
		w.apply(fr)
		if ok() {
			return
		}
	}
}

// session is the client's copy of session id (the zero session if it has
// none).
func (w *koewireWatch) session(id string) koewire.Session {
	if s := w.sessions[id]; s != nil {
		return *s
	}
	return koewire.Session{}
}

// sessionIs waits until session id satisfies ok and returns it.
func (w *koewireWatch) sessionIs(t *testing.T, id, what string, ok func(koewire.Session) bool) koewire.Session {
	t.Helper()
	w.until(t, what, func() bool { s := w.sessions[id]; return s != nil && ok(*s) })
	return w.session(id)
}

// idle waits until session id runs, idle.
func (w *koewireWatch) idle(t *testing.T, id string) koewire.Session {
	t.Helper()
	return w.sessionIs(t, id, "the session idle", func(s koewire.Session) bool {
		return s.Status == koewire.SessionStatusRunning && s.Activity == koewire.SessionActivityIdle
	})
}

// pending waits until session id waits for the answer to a permission
// and returns it.
func (w *koewireWatch) pending(t *testing.T, id string, ok func(*koewire.PendingPermission) bool) koewire.PendingPermission {
	t.Helper()
	s := w.sessionIs(t, id, "a pending permission", func(s koewire.Session) bool {
		return s.Activity == koewire.SessionActivityWaitingPermission && s.PendingPermission != nil && (ok == nil || ok(s.PendingPermission))
	})
	return *s.PendingPermission
}

// chat are session id's chat items, in order of arrival, of kind ("" any).
func (w *koewireWatch) chat(id string, kind koewire.ChatItemKind) []koewire.ChatItem {
	var out []koewire.ChatItem
	for _, key := range w.order {
		if it := w.items[key]; it.SessionID == id && (kind == "" || it.Kind == kind) {
			out = append(out, it)
		}
	}
	return out
}

// item waits for a chat item of session id that ok accepts and returns it.
func (w *koewireWatch) item(t *testing.T, id, what string, ok func(koewire.ChatItem) bool) koewire.ChatItem {
	t.Helper()
	var found koewire.ChatItem
	w.until(t, what, func() bool {
		i := slices.IndexFunc(w.chat(id, ""), ok)
		if i >= 0 {
			found = w.chat(id, "")[i]
		}
		return i >= 0
	})
	return found
}

// reply waits for the assistant's text in session id.
func (w *koewireWatch) reply(t *testing.T, id, text string) {
	t.Helper()
	w.item(t, id, "the reply "+text, func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil && it.Assistant.Text == text
	})
}

// outcome waits for the permission item of tool with an outcome and
// returns it.
func (w *koewireWatch) outcome(t *testing.T, id, tool string) koewire.ChatPermissionOutcome {
	t.Helper()
	it := w.item(t, id, "the outcome of "+tool, func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindPermission && it.Permission != nil && it.Permission.Tool == tool && it.Permission.Outcome != nil
	})
	return *it.Permission.Outcome
}

// send sends a prompt to session id.
func (w *koewireWatch) send(t *testing.T, id, messageID, text string) {
	t.Helper()
	w.mustCall(t, koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: messageID, Text: text})
}

// answer answers session id's pending permission.
func (w *koewireWatch) answer(t *testing.T, id string, decision koewire.PermissionAnswerParamsDecision) {
	t.Helper()
	w.mustCall(t, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: w.pending(t, id, nil).RequestID, Decision: decision})
}

// frameTypes are the types of frames, in order, once each.
func frameTypes(frames []koewire.Frame) string {
	var out []string
	for _, fr := range frames {
		if typ := string(fr.Type); !slices.Contains(out, typ) {
			out = append(out, typ)
		}
	}
	return strings.Join(out, " ")
}
