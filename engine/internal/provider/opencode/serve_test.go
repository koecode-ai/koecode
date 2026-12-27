// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package opencode

import (
	"cmp"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// TestOpenUnderPrintingShell: a login shell whose interactive start prints
// a line like the server's own for another port, and exports a variable
// of its own, does not touch the server: the session opens on the real
// server's address, with no health request before its own first request,
// and the agent terminal gets the login shell's environment with the
// server's credentials and without its injected config.
func TestOpenUnderPrintingShell(t *testing.T) {
	r := newRig(t)
	shell := filepath.Join(t.TempDir(), "printingsh")
	body := "#!/bin/sh\necho 'opencode server listening on http://127.0.0.1:1'\nexport LOGIN_ONLY=yes\n" +
		"while [ $# -gt 0 ]; do [ \"$1\" = -c ] && exec /bin/sh -c \"$2\"; shift; done\nexit 1\n"
	if err := os.WriteFile(shell, []byte(body), 0o700); err != nil { //nolint:gosec // a test shell that must run
		t.Fatal(err)
	}
	opts := r.p.Opts
	opts.Shell = shell
	r.p = New(opts)

	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvStarted {
		t.Fatalf("first event %+v", ev)
	}
	if strings.HasSuffix(s.srv.client.Base, ":1") {
		t.Fatalf("the session took the shell's line: %s", s.srv.client.Base)
	}

	reqs := script.ReadLog(t, r.log)
	slices.SortStableFunc(reqs, func(a, b script.Request) int { return cmp.Compare(a.Time, b.Time) })
	for _, req := range reqs {
		if req.Path == "/api/info" {
			t.Errorf("a health request: %+v", req)
		}
	}
	if len(reqs) == 0 || reqs[0].Method != http.MethodPost || reqs[0].Path != "/api/session" {
		t.Fatalf("the first request is not the session's own: %+v", reqs)
	}

	l := s.Launch()
	env := l.Command.Env
	if !slices.Contains(env, "LOGIN_ONLY=yes") {
		t.Error("the attach environment is not the login shell's")
	}
	if !slices.Contains(env, envPassword+"="+s.srv.client.Password) {
		t.Error("the attach environment has not the server's password")
	}
	for _, kv := range env {
		if strings.HasPrefix(kv, envConfigContent+"=") {
			t.Errorf("the attach environment has the server's config")
		}
	}
}
