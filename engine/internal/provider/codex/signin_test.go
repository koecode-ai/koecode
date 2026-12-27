// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"errors"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	koewiretexts "koecode.ai/engine/internal/wire/koewire/texts"
)

// A Codex with no account, before `codex login`, is never given a turn:
// the start asks the app-server for its account and fails with the
// sign-in text, starts no thread, and the catalogue learns that the agent
// asks to sign in; a start that finds the account says it is signed in.
func TestNotSignedInStartsNoThread(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeSignedOut)
	_, err := r.open("s1", provider.SessionConfig{})
	var se *StartError
	if !errors.Is(err, provider.ErrAgentNotSignedIn) || !errors.As(err, &se) || se.Message.Code != koewiretexts.CodeAcpLoginRequired {
		t.Fatalf("err %v", err)
	}
	if slices.Contains(script.Methods(t, r.log), "thread/start") {
		t.Fatal("a thread was started")
	}
	if got := r.p.Describe(t.Context()).Login; got != provider.AgentLoginRequired {
		t.Fatalf("login %q, want required", got)
	}

	// Reading an old thread's history asks for no account: the catalogue
	// still says it is required.
	r.mustOpen("s1-history", provider.SessionConfig{AgentSessionID: "old-thread", HistoryOnly: true})
	if got := r.p.Describe(t.Context()).Login; got != provider.AgentLoginRequired {
		t.Fatalf("login %q after a history read, want still required", got)
	}

	signedIn := newRig(t, "")
	signedIn.mustOpen("s2", provider.SessionConfig{})
	if got := signedIn.p.Describe(t.Context()).Login; got != provider.AgentLoginOK {
		t.Fatalf("login %q, want ok", got)
	}
}
