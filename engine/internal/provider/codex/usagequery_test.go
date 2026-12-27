// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// account/read: a ChatGPT account is its user and workspace, labelled by
// its e-mail; an API key, another provider or no one is no account.
func TestUsageAccountOf(t *testing.T) {
	var res accountResponse
	if err := json.Unmarshal(recorded(t, "account_read"), &res); err != nil {
		t.Fatal(err)
	}
	if a := res.account(); a.ID != "user-0000000000000000000000a1/00000000-0000-4000-8000-0000000000a1" || a.Label != "user@example.com" {
		t.Fatalf("recorded account = %+v", a)
	}
	for _, body := range []string{
		`{"account":{"type":"apiKey"},"requiresOpenaiAuth":true}`,
		`{"account":null,"requiresOpenaiAuth":true}`,
		`{"account":{"type":"amazonBedrock"},"requiresOpenaiAuth":false}`,
	} {
		var r accountResponse
		if err := json.Unmarshal([]byte(body), &r); err != nil {
			t.Fatal(err)
		}
		if a := r.account(); a.ID != "" {
			t.Errorf("%s: account %+v, want none", body, a)
		}
	}
	var team accountResponse
	_ = json.Unmarshal([]byte(`{"account":{"type":"chatgpt","email":"a@example.com","workspaceName":"Think Big"},"userId":"u1"}`), &team)
	if a := team.account(); a.ID != "u1" || a.Label != "Think Big" {
		t.Fatalf("workspace account = %+v", a)
	}
}

// usageRig is the provider over fakecodex, answering the recorded account
// and usage unless env says otherwise.
func usageRig(t *testing.T, env ...string) (*Usage, string, string) {
	t.Helper()
	dir := t.TempDir()
	base := []string{
		script.EnvAccount + "=" + string(recorded(t, "account_read")),
		script.EnvRateLimits + "=" + `{"result":` + string(recorded(t, "ratelimits_read")) + `}`,
	}
	full, log := script.Env(dir, "", append(base, env...)...)
	p := New(Options{Executable: script.Build(t), Shell: "/bin/sh", Env: full})
	return p.Usage(), log, filepath.Join(dir, "codex-home")
}

// The usage query runs a server of its own that answers initialize,
// account/read and account/rateLimits/read: no thread, no turn.
func TestUsageQueryAsksNoTurn(t *testing.T) {
	u, log, _ := usageRig(t)
	a, err := u.Account()
	if err != nil || a.ID != "user-0000000000000000000000a1/00000000-0000-4000-8000-0000000000a1" {
		t.Fatalf("account = %+v, %v", a, err)
	}
	r, err := u.Query(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Windows) != 1 || r.Windows[0].ID != "primary" || percentOf(r.Windows[0]) != 23 {
		t.Fatalf("report = %+v", r)
	}
	want := []string{"initialize", "initialized", "account/read", "initialize", "initialized", "account/read", "account/rateLimits/read"}
	if got := script.Methods(t, log); !slices.Equal(got, want) {
		t.Fatalf("methods = %v, want %v", got, want)
	}
}

// The account is read again only when auth.json changes.
func TestUsageAccountFollowsAuthFile(t *testing.T) {
	u, log, home := usageRig(t)
	auth := filepath.Join(home, "auth.json")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(auth, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reads := func() int { return len(script.Requests(t, log, "account/read")) }
	for range 3 {
		if _, err := u.Account(); err != nil {
			t.Fatal(err)
		}
	}
	if n := reads(); n != 1 {
		t.Fatalf("%d account/read with auth.json unchanged, want 1", n)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(auth, later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Account(); err != nil {
		t.Fatal(err)
	}
	if n := reads(); n != 2 {
		t.Fatalf("%d account/read after auth.json changed, want 2", n)
	}
}

// An API key has no subscription: no account, and the usage is never
// asked.
func TestUsageQueryAPIKey(t *testing.T) {
	u, log, _ := usageRig(t, script.EnvAccount+"=")
	if a, err := u.Account(); err != nil || a.ID != "" {
		t.Fatalf("account = %+v, %v", a, err)
	}
	if _, err := u.Query(context.Background()); err == nil {
		t.Fatal("an API key's usage was given")
	}
	if n := len(script.Requests(t, log, "account/rateLimits/read")); n != 0 {
		t.Fatalf("account/rateLimits/read asked %d times", n)
	}
}
