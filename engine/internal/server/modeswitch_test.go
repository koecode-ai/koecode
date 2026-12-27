// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// setMode calls session.set_permission_mode.
func setMode(c *testclient.KoeWire, id string, mode koewire.PermissionMode, cont bool) (*koewire.SessionSetPermissionModeResult, *koewire.RPCError) {
	out, _, err := setModeKeep(c, id, mode, cont)
	return out, err
}

// setModeKeep is setMode that also returns the frames that came before its
// result: the continuation's chat item comes first, as the call answers
// once the agent took it.
func setModeKeep(c *testclient.KoeWire, id string, mode koewire.PermissionMode, cont bool) (*koewire.SessionSetPermissionModeResult, []koewire.Frame, *koewire.RPCError) {
	p := &koewire.SessionSetPermissionModeParams{SessionID: id, PermissionMode: mode}
	if cont {
		p.Continue = &cont
	}
	res, frames := c.CallKeep(koewire.MethodSessionSetPermissionMode, p)
	if res.Error != nil {
		return nil, frames, res.Error
	}
	out, err := koewire.RPCSessionSetPermissionMode.ParseResult(res)
	if err != nil {
		return nil, frames, &koewire.RPCError{Code: koewire.RPCErrorCodeInternal, Message: err.Error()}
	}
	return out, frames, nil
}

// wantModeError checks that err is code with the detail text code.
func wantModeError(t *testing.T, what string, err *koewire.RPCError, code koewire.RPCErrorCode, detail string) {
	t.Helper()
	if err == nil || err.Code != code || err.Detail == nil || err.Detail.Code != detail {
		t.Errorf("%s: %+v, want %s with %s", what, err, code, detail)
	}
}

// TestSetPermissionModeCodex: a Codex session in plan leaves it while
// open, keeping its thread: the mode becomes its own, the next turn/start
// carries the new policy, and with continue the engine's fixed prompt
// shows as a peer item of kind app. The same mode changes nothing, a mode
// the open agent cannot reach is unavailable, and a stopped session only
// keeps the mode, which it has once it reopens.
func TestSetPermissionModeCodex(t *testing.T) {
	cx, log := fakeprovider.New(t, "")
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.Providers = append(cfg.Providers, cx)
	})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	proj := koewireCreateProject(t, c, f.cwd)
	kind, plan := koewire.AgentProviderCodex, koewire.PermissionModePlan
	created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate,
		&koewire.SessionCreateParams{ProjectID: proj, Provider: &kind, PermissionMode: &plan}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	var thread string
	testutil.Eventually(t, "the Codex session running", 15*time.Second, func() bool {
		x, ok := f.m.Session(id)
		if ok && x.AgentSessionID != nil {
			thread = *x.AgentSessionID
		}
		return ok && x.Status == koewire.SessionStatusRunning && x.AgentSessionID != nil && session.Idle(x)
	})

	res, before, rerr := setModeKeep(c, id, koewire.PermissionModeDefault, true)
	if rerr != nil || !res.Changed {
		t.Fatalf("set_permission_mode default: %+v %+v", res, rerr)
	}
	s, _ := f.m.Session(id)
	if s.PermissionMode == nil || *s.PermissionMode != koewire.PermissionModeDefault ||
		s.PermissionModeSaved == nil || !*s.PermissionModeSaved {
		t.Errorf("mode %v saved %v", s.PermissionMode, s.PermissionModeSaved)
	}
	if rec, _ := f.m.Store().Session(id); rec.PermissionMode != koewire.PermissionModeDefault {
		t.Errorf("record's mode %q", rec.PermissionMode)
	}

	// The continuation: the app's message, the next turn on the same
	// thread with Auto's policy.
	testclient.ExpectKoeWireAfter(t, c, before, func(m *koewire.ChatUpsert) bool {
		return m.Item.SessionID == id && m.Item.Peer != nil && m.Item.Peer.PeerKind == koewire.ChatPeerKindApp &&
			m.Item.Peer.Text == strings.TrimSpace(strings.TrimPrefix(session.ContinuePrompt, "[KoeCode]"))
	})
	var turn map[string]any
	testutil.Eventually(t, "the continuation's turn/start", 15*time.Second, func() bool {
		starts := cxscript.Requests(t, log, "turn/start")
		if len(starts) == 0 {
			return false
		}
		turn = nil
		return json.Unmarshal(starts[len(starts)-1].Params, &turn) == nil
	})
	if turn["threadId"] != thread || turn["approvalPolicy"] != "on-request" {
		t.Errorf("turn/start %v, want thread %s on-request", turn, thread)
	}
	testutil.Eventually(t, "the turn to end", 15*time.Second, func() bool {
		x, _ := f.m.Session(id)
		return session.Idle(x)
	})
	if x, _ := f.m.Session(id); x.AgentSessionID == nil || *x.AgentSessionID != thread {
		t.Errorf("agent session %v, want %s", x.AgentSessionID, thread)
	}

	// The same mode changes nothing; a mode Codex does not offer is
	// refused, with nothing changed.
	if res, rerr := setMode(c, id, koewire.PermissionModeDefault, true); rerr != nil || res.Changed {
		t.Errorf("same mode: %+v %+v", res, rerr)
	}
	_, rerr = setMode(c, id, koewire.PermissionModeAcceptEdits, false)
	wantModeError(t, "acceptEdits on Codex", rerr, koewire.RPCErrorCodeUnavailable, "session_mode_unsupported")
	if x, _ := f.m.Session(id); x.PermissionMode == nil || *x.PermissionMode != koewire.PermissionModeDefault {
		t.Errorf("mode after a refusal %v", x.PermissionMode)
	}

	// Stopped, it keeps the mode for its next start, and nothing is sent.
	if r := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); r.Error != nil {
		t.Fatalf("session.close %+v", r.Error)
	}
	waitSessionStopped(t, f, id)
	turns := len(cxscript.Requests(t, log, "turn/start"))
	if res, rerr := setMode(c, id, koewire.PermissionModePlan, true); rerr != nil || !res.Changed {
		t.Fatalf("set_permission_mode on a stopped session: %+v %+v", res, rerr)
	}
	if rec, _ := f.m.Store().Session(id); rec.PermissionMode != koewire.PermissionModePlan {
		t.Errorf("stopped session's mode %q", rec.PermissionMode)
	}
	if r := c.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: id}); r.Error != nil {
		t.Fatalf("session.start %+v", r.Error)
	}
	testutil.Eventually(t, "the Codex session running again in plan", 15*time.Second, func() bool {
		x, ok := f.m.Session(id)
		return ok && x.Status == koewire.SessionStatusRunning && x.AgentSessionID != nil &&
			x.PermissionMode != nil && *x.PermissionMode == koewire.PermissionModePlan
	})
	if x, _ := f.m.Session(id); *x.AgentSessionID != thread {
		t.Errorf("reopened on %s, want %s", *x.AgentSessionID, thread)
	}
	if n := len(cxscript.Requests(t, log, "turn/start")); n != turns {
		t.Errorf("turn/start sent %d times after the stopped change, want %d", n, turns)
	}
}

// TestSetPermissionModeClaude: Claude Code keeps its own way out of plan
// mode: starting, running or stopped, its session has no
// permission_mode_switch, so the change is unavailable and the mode is not
// kept; a session that does not exist is not_found.
func TestSetPermissionModeClaude(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	name := "sesión"
	out, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: koewireCreateProject(t, c, f.cwd), Name: &name}))
	if err != nil {
		t.Fatal(err)
	}
	id := out.Session.ID
	_, rerr := setMode(c, id, koewire.PermissionModePlan, true)
	wantModeError(t, "Claude", rerr, koewire.RPCErrorCodeUnavailable, "session_mode_unsupported")

	if r := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); r.Error != nil {
		t.Fatalf("session.close %+v", r.Error)
	}
	waitSessionStopped(t, f, id)
	_, rerr = setMode(c, id, koewire.PermissionModePlan, false)
	wantModeError(t, "Claude stopped", rerr, koewire.RPCErrorCodeUnavailable, "session_mode_unsupported")
	if rec, _ := f.m.Store().Session(id); rec.PermissionMode == koewire.PermissionModePlan {
		t.Errorf("a refused change was kept")
	}

	_, rerr = setMode(c, "00000000-0000-4000-8000-000000000000", koewire.PermissionModePlan, false)
	if rerr == nil || rerr.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("unknown session: %+v", rerr)
	}
}
