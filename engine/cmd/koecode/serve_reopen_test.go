// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The sessions open when the engine stopped come back when it starts again,
// continuing their conversations; one the user closed does not.
func TestServeReopensOpenSessions(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	short := func(h *serveHooks) { h.reopenGap = 10 * time.Millisecond }
	r := startServeAt(t, data, cwd, script.Script{}, short)
	startAllOnLaunch(t, r)
	c := r.dialKoeWire(t)
	// «una» is the project's main session, made and started with it.
	made := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{
		Name: "Proyecto", RootDirectory: cwd, MainSession: &koewire.ProjectMainSession{Name: ptrTo("una"), Start: ptrTo(true)},
	}))
	proj := made.Project
	ids := []string{made.Session.ID}
	waitState(t, r, made.Session.ID, "ready")
	for _, name := range []string{"otra", "cerrada"} {
		created := rpctest.Decode[koewire.SessionCreateResult](t, c.Call(koewire.MethodSessionCreate,
			&koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo(name)}))
		ids = append(ids, created.Session.ID)
		waitState(t, r, created.Session.ID, "ready")
	}
	open, closed := ids[:2], ids[2]
	if res := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: closed}); res.Error != nil {
		t.Fatal(res.Error)
	}
	agentIDs := map[string]string{}
	for _, rec := range r.engine.mgr.Store().Sessions() {
		agentIDs[rec.ID()] = rec.AgentSessionID
		if want := rec.ID() != closed; rec.Open != want {
			t.Errorf("before the stop, session %s open %v, want %v", rec.Session.Name, rec.Open, want)
		}
	}
	c.Close()
	r.stopServe(t)

	// Stopped with the engine, the two stay open in the registry.
	// Simulate a volume that never answers a directory listing. Even
	// the first client and both agents must be able to use the engine.
	reading, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	r = startServeAt(t, data, cwd, script.Script{}, func(h *serveHooks) {
		short(h)
		h.listDir = func(string) []koewire.FileEntry {
			select {
			case reading <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-time.After(30 * time.Second):
				t.Error("engine waited for a directory listing")
			}
			return nil
		}
	})
	select {
	case <-reading:
	case <-time.After(20 * time.Second):
		t.Fatal("no directory listing")
	}
	r.dialKoeWire(t).Close()
	testutil.Eventually(t, "the open sessions running", 20*time.Second, func() bool {
		running := r.engine.mgr.Running()
		return len(running) == 2 && slices.Contains(running, open[0]) && slices.Contains(running, open[1])
	})
	for _, id := range open {
		waitState(t, r, id, "ready")
	}
	// Each with its own conversation: --resume with its transcript, or
	// --session-id with the same id without one (claudecode.LaunchIDs;
	// this fakeclaude has a home of its own, without the first's).
	testutil.Eventually(t, "both relaunched with their conversation", 10*time.Second, func() bool {
		b, _ := os.ReadFile(r.fake.Log)
		for _, id := range open {
			agent := agentIDs[id]
			if agent == "" || !strings.Contains(string(b), "start --resume "+agent) && !strings.Contains(string(b), "start --session-id "+agent) {
				return false
			}
		}
		return true
	})
	if slices.Contains(r.engine.mgr.Running(), closed) {
		t.Error("the session the user closed came back")
	}
	if b, _ := os.ReadFile(r.fake.Log); strings.Contains(string(b), agentIDs[closed]) {
		t.Errorf("the closed session's agent was started:\n%s", b)
	}
}

// With the Mac app's «Restore sessions on launch» off (restoreSessions false
// in its preferences) a start reopens no session and forgets which were open;
// after a restart of the engine's own (an update, engine.restart_when_idle)
// they come back all the same.
func TestServeReopenMigratesRestoreSetting(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "prefs.plist")
	if err := os.WriteFile(prefs, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>restoreSessions</key>
	<false/>
</dict>
</plist>
`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(appimport.EnvVar, prefs)
	data, cwd := t.TempDir(), t.TempDir()
	short := func(h *serveHooks) { h.reopenGap = 10 * time.Millisecond }
	r := startServeAt(t, data, cwd, script.Script{}, short)
	c := r.dialKoeWire(t)
	proj := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: cwd})).Project
	id := rpctest.Decode[koewire.SessionCreateResult](t, c.Call(koewire.MethodSessionCreate,
		&koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("una")})).Session.ID
	waitState(t, r, id, "ready")
	c.Close()
	r.stopServe(t)
	if err := os.Remove(prefs); err != nil {
		t.Fatal(err)
	}

	r = startServeAt(t, data, cwd, script.Script{}, short)
	testutil.Eventually(t, "the open mark forgotten", 10*time.Second, func() bool {
		rec, ok := r.engine.mgr.Store().Session(id)
		return ok && !rec.Open
	})
	if slices.Contains(r.engine.mgr.Running(), id) {
		t.Fatal("reopened with «Restaurar sesiones» off")
	}

	// Started again, then the engine restarts on its own.
	c = r.dialKoeWire(t)
	if res := c.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: id}); res.Error != nil {
		t.Fatal(res.Error)
	}
	waitState(t, r, id, "ready")
	c.Close()
	r.engine.restarting.Store(true)
	r.stopServe(t)
	marker := filepath.Join(r.engine.dirs.State, restartMarker)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("no restart mark: %v", err)
	}
	r = startServeAt(t, data, cwd, script.Script{}, short)
	if s, ok := r.engine.mgr.Session(id); !ok || s.Dormant == nil || !*s.Dormant || !r.engine.mgr.Reopening(id) {
		t.Fatalf("restart with restoration off should still reopen on use: %+v", s)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("the restart mark outlived its start: %v", err)
	}

	// The marker overrides only restore_sessions. Cover the remaining
	// combinations, including both switches off.
	for _, settings := range []struct{ restore, lazy bool }{{true, true}, {false, false}, {true, false}} {
		c = r.dialKoeWire(t)
		if res := c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{
			RestoreSessions: &settings.restore, StartOnUse: &settings.lazy,
		}); res.Error != nil {
			t.Fatal(res.Error)
		}
		c.Close()
		r.engine.restarting.Store(true)
		r.stopServe(t)
		r = startServeAt(t, data, cwd, script.Script{}, short)
		if settings.lazy {
			if s, ok := r.engine.mgr.Session(id); !ok || s.Dormant == nil || !*s.Dormant || !r.engine.mgr.Reopening(id) {
				t.Fatalf("restart with %+v should reopen on use: %+v", settings, s)
			}
		} else {
			waitState(t, r, id, "ready")
		}
	}

	r.stopServe(t)
	r = startServeAt(t, data, cwd, script.Script{}, short)
	testutil.Eventually(t, "engine choice survives a normal start", 20*time.Second, func() bool {
		return slices.Contains(r.engine.mgr.Running(), id)
	})
}

func startAllOnLaunch(t *testing.T, r *serveRun) {
	t.Helper()
	c := r.dialKoeWire(t)
	defer c.Close()
	if res := c.Call(koewire.MethodAgentsUpdateSettings, &koewire.AgentsUpdateSettingsParams{StartOnUse: new(false)}); res.Error != nil {
		t.Fatal(res.Error)
	}
}

func TestServeStartOnUse(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, nil)
	c := r.dialKoeWire(t)
	made := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{
		Name: "Project", RootDirectory: cwd, MainSession: &koewire.ProjectMainSession{Name: ptrTo("first"), Start: ptrTo(true)},
	}))
	first := made.Session.ID
	second := createSession(t, c, &koewire.SessionCreateParams{ProjectID: made.Project.ID, Name: ptrTo("second")}).ID
	fourth := createSession(t, c, &koewire.SessionCreateParams{ProjectID: made.Project.ID, Name: ptrTo("fourth")}).ID
	third := createSession(t, c, &koewire.SessionCreateParams{ProjectID: made.Project.ID, Name: ptrTo("third")}).ID
	for _, id := range []string{first, second, third, fourth} {
		waitState(t, r, id, "ready")
	}
	c.Close()
	r.stopServe(t)
	r = startServeAt(t, data, cwd, script.Script{}, nil)
	c = r.dialKoeWire(t)
	defer c.Close()
	for _, id := range []string{first, second, third, fourth} {
		s, _ := r.engine.mgr.Session(id)
		if s.Dormant == nil || !*s.Dormant || s.Status != koewire.SessionStatusRunning || !r.engine.mgr.Reopening(id) {
			t.Fatalf("not open on demand: %+v", s)
		}
	}
	if err := r.engine.mgr.Close(t.Context(), third); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{third, first, first} {
		if res := c.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: id, IfOpen: new(true)}); res.Error != nil {
			t.Fatal(res.Error)
		}
	}
	testutil.Eventually(t, "visible agent ready", 20*time.Second, func() bool {
		s, _ := r.engine.mgr.Session(first)
		return s.Dormant == nil && s.Status == koewire.SessionStatusRunning
	})
	if r.engine.mgr.IsOpen(third) || len(r.engine.mgr.Running()) != 1 {
		t.Fatal("view reopened a closed or hidden session")
	}
	for range 2 {
		res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: fourth, MessageID: "unique", Text: "sent once"})
		if res.Error != nil {
			t.Fatal(res.Error)
		}
	}
	testutil.Eventually(t, "user delivery", 20*time.Second, func() bool { return historyHas(t, r, fourth, isUserText("sent once")) })
	userItems := clientJSON[koewire.ChatHistoryResult](t, r, "history", fourth).Items
	if n := len(slices.DeleteFunc(userItems, func(it koewire.ChatItem) bool { return !isUserText("sent once")(it) })); n != 1 {
		t.Fatalf("got %d user messages", n)
	}
	r.engine.messages.Send(t.Context(), first, "second", "wake once")
	match := isPeerFrom("first", "wake once")
	testutil.Eventually(t, "peer delivery", 20*time.Second, func() bool { return historyHas(t, r, second, match) })
	items := clientJSON[koewire.ChatHistoryResult](t, r, "history", second).Items
	if n := len(slices.DeleteFunc(items, func(it koewire.ChatItem) bool { return !match(it) })); n != 1 {
		t.Fatalf("got %d peer messages", n)
	}
}

// Fail both the start and the history-only open, like a provider that
// needs its server to read an earlier conversation.
type failedWakeProvider struct {
	provider.Provider
	target string
	err    *provider.StartError
}

func (p failedWakeProvider) Open(ctx context.Context, cfg provider.SessionConfig, host provider.Host) (provider.Session, error) {
	if cfg.SessionID == p.target {
		return nil, p.err
	}
	return p.Provider.Open(ctx, cfg, host)
}

func TestServeFailedWakeNotifiesSenderAndTarget(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	r := startServeAt(t, data, cwd, script.Script{}, nil)
	c := r.dialKoeWire(t)
	made := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{
		Name: "Project", RootDirectory: cwd, MainSession: &koewire.ProjectMainSession{Name: ptrTo("sender"), Start: ptrTo(true)},
	}))
	sender := made.Session.ID
	target := createSession(t, c, &koewire.SessionCreateParams{ProjectID: made.Project.ID, Name: ptrTo("target")}).ID
	waitState(t, r, sender, "ready")
	waitState(t, r, target, "ready")
	c.Close()
	r.stopServe(t)

	why := texts.AgentStartTimeout("Claude Code", 30*time.Second, "test failure")
	r = startServeAt(t, data, cwd, script.Script{}, func(h *serveHooks) {
		providers := h.providers
		h.providers = func() []provider.Provider {
			ps := providers()
			for i, p := range ps {
				ps[i] = failedWakeProvider{p, target, &provider.StartError{Message: why}}
			}
			return ps
		}
	})
	if err := r.engine.mgr.Resume(t.Context(), sender); err != nil {
		t.Fatal(err)
	}
	waitState(t, r, sender, "ready")
	if result := r.engine.messages.Send(t.Context(), sender, "target", "check this change"); result.Outcome != messages.Queued {
		t.Fatalf("message was not queued: %+v", result)
	}
	testutil.Eventually(t, "failed start closes the target and settles its queue", 10*time.Second, func() bool {
		return !r.engine.mgr.IsOpen(target) && r.engine.messages.Pending(target) == 0
	})
	testutil.Eventually(t, "the target chat explains the failed start", 10*time.Second, func() bool {
		return historyHas(t, r, target, func(it koewire.ChatItem) bool {
			return it.Error != nil && it.Error.Message.Code == why.Code && it.Error.Message.Text == why.Text
		})
	})
	testutil.Eventually(t, "sender gets the undelivered message notice", 10*time.Second, func() bool {
		return historyHas(t, r, sender, func(it koewire.ChatItem) bool {
			return it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp && strings.Contains(it.Peer.Text, "check this change")
		})
	})
}
