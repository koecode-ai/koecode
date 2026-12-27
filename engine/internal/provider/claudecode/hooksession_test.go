// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// newHookTestSession is a session whose hooks come through a real hook
// route, with no CLI.
func newHookTestSession(t *testing.T) *session {
	t.Helper()
	server, err := tuihooks.StartHookServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	s := newSession(provider.SessionConfig{StateDir: t.TempDir(), SessionID: "S"}, Options{})
	s.Route, err = server.Register(claudeRoute(tuihooks.HookRouteConfig{SessionID: "S", AgentSessionID: "a", Cwd: t.TempDir(), Sink: s.OnHook}))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// bareRoute is a route on a server of its own that no hook reaches: a
// session's AgentSessionID with no conversation assigned.
func bareRoute(t *testing.T) *tuihooks.HookRoute {
	t.Helper()
	route, err := hooktest.StartServer(t).Register(tuihooks.HookRouteConfig{})
	if err != nil {
		t.Fatal(err)
	}
	return route
}

// nextEvent is the session's next event, or false when none comes within
// the given time.
func nextEvent(t *testing.T, s *session, within time.Duration) (provider.Event, bool) {
	t.Helper()
	select {
	case ev := <-s.Queue.Out():
		return ev, true
	case <-time.After(within):
		return provider.Event{}, false
	}
}
