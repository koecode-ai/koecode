// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

// claudeJSON is a ~/.claude.json signed in with account in org, whose
// cached usage is of cachedFor, with other keys the engine does not read.
func claudeJSON(account, org, email, cachedFor string) string {
	return claudeJSONOf(account, org, email, "claude_max", cachedFor)
}

func claudeJSONOf(account, org, email, orgType, cachedFor string) string {
	return `{"numStartups":3,"projects":{"/x":{"allowedTools":[]}},` +
		`"oauthAccount":{"accountUuid":"` + account + `","organizationUuid":"` + org + `","emailAddress":"` + email + `","organizationName":"Org","organizationType":"` + orgType + `"},` +
		`"cachedUsageUtilization":{"fetchedAtMs":1,"accountUuid":"` + cachedFor + `","utilization":{` +
		`"five_hour":null,"seven_day":{"utilization":40,"resets_at":"2026-11-27T02:00:00+00:00"},` +
		`"limits":[{"kind":"weekly_all","group":"weekly","percent":40,"resets_at":"2026-11-27T02:00:00+00:00","scope":null},` +
		`{"kind":"session","group":"session","percent":3,"resets_at":"2026-11-22T09:00:00+00:00","scope":null}]}}}`
}

func TestParseClaudeAccount(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	a, err := ParseClaudeAccount([]byte(claudeJSON("acc-1", "org-1", "a@example.com", "acc-1")), now)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "acc-1/org-1" || a.Label != "a@example.com" {
		t.Fatalf("account = %+v", a)
	}
	// The five-hour row reset before now: only the week seeds.
	if a.Seed == nil || a.Seed.Source != provider.SourceCached || a.Seed.Account != a.ID ||
		len(a.Seed.Windows) != 1 || a.Seed.Windows[0].ID != "seven_day" || *a.Seed.Windows[0].UsedPercent != 40 {
		t.Fatalf("seed = %+v", a.Seed)
	}

	// An organisation's plan is known by the organisation's name.
	for _, orgType := range []string{"claude_team", "claude_enterprise"} {
		if a, _ := ParseClaudeAccount([]byte(claudeJSONOf("acc-1", "org-1", "a@example.com", orgType, "acc-1")), now); a.Label != "Org" {
			t.Errorf("%s: label %q, want the organisation's", orgType, a.Label)
		}
	}
	if a, _ := ParseClaudeAccount([]byte(claudeJSONOf("acc-1", "org-1", "", "claude_pro", "acc-1")), now); a.Label != "Org" {
		t.Errorf("no e-mail: label %q, want the organisation's", a.Label)
	}

	// The cached usage of another account seeds nothing.
	a, err = ParseClaudeAccount([]byte(claudeJSON("acc-2", "org-1", "b@example.com", "acc-1")), now)
	if err != nil || a.ID != "acc-2/org-1" || a.Seed != nil {
		t.Fatalf("account = %+v, %v; want acc-2 with no seed", a, err)
	}

	// Not signed in.
	for _, data := range []string{`{}`, `{"oauthAccount":null}`, `{"oauthAccount":{"emailAddress":"x@example.com"}}`} {
		if a, err := ParseClaudeAccount([]byte(data), now); err != nil || a.ID != "" {
			t.Errorf("%s: account = %+v, %v; want none", data, a, err)
		}
	}
	if _, err := ParseClaudeAccount([]byte(`{"oauthAccount":`), now); err == nil {
		t.Fatal("a cut file read as no account")
	}
}

// The file is parsed again only when it changed; a file that is not there
// is no account; a broken one is an error.
func TestAccountFile(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude.json")
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	f := NewAccountFile(home, func() time.Time { return now })
	if a, err := f.Read(); err != nil || a.ID != "" {
		t.Fatalf("no file: %+v, %v", a, err)
	}
	write := func(s string, mtime time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	t0 := now.Add(-time.Hour)
	write(claudeJSON("acc-1", "org-1", "a@example.com", "acc-1"), t0)
	if a, err := f.Read(); err != nil || a.ID != "acc-1/org-1" {
		t.Fatalf("first: %+v, %v", a, err)
	}
	write(claudeJSON("acc-2", "org-1", "b@example.com", "acc-2"), t0.Add(time.Second))
	if a, err := f.Read(); err != nil || a.ID != "acc-2/org-1" {
		t.Fatalf("after /login: %+v, %v", a, err)
	}
	write(`{"oauthAccount":`, t0.Add(2*time.Second))
	if _, err := f.Read(); err == nil {
		t.Fatal("a broken file was read")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if a, err := f.Read(); err != nil || a.ID != "" {
		t.Fatalf("removed: %+v, %v", a, err)
	}
}

// The folder of .claude.json is CLAUDE_CONFIG_DIR of the CLI's
// environment, the last value winning, when absolute; else the home.
func TestAccountDir(t *testing.T) {
	// Absolute paths of this system: / on Unix, a drive's root on Windows.
	root := filepath.VolumeName(os.TempDir()) + string(filepath.Separator)
	home, a, b := filepath.Join(root, "home", "u"), filepath.Join(root, "cfg", "a"), filepath.Join(root, "cfg", "b")
	for _, c := range []struct {
		env  []string
		want string
	}{
		{nil, home},
		{[]string{"PATH=/bin"}, home},
		{[]string{"CLAUDE_CONFIG_DIR=" + a}, a},
		{[]string{"CLAUDE_CONFIG_DIR=" + a, "CLAUDE_CONFIG_DIR=" + b}, b},
		{[]string{"CLAUDE_CONFIG_DIR=relative"}, home},
		{[]string{"CLAUDE_CONFIG_DIR="}, home},
	} {
		if got := AccountDir(c.env, home); got != c.want {
			t.Errorf("AccountDir(%q) = %q, want %q", c.env, got, c.want)
		}
	}
}
