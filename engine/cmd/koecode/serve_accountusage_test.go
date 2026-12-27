// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/subscription"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/builtin"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	fakecodex "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// usageHome is a home whose .claude.json names the account signed in, and
// a CLI that answers get_usage for that account, with the weekly window
// the test gave it (usage).
type usageHome struct {
	t       *testing.T
	home    string
	exe     string
	signed  string
	answers map[string]string
}

func newUsageHome(t *testing.T) *usageHome {
	h := &usageHome{t: t, home: t.TempDir(), answers: map[string]string{}}
	h.exe = filepath.Join(h.home, "claude")
	h.writeCLI()
	return h
}

// writeCLI makes the CLI read the request and answer the signed-in
// account's usage.
func (h *usageHome) writeCLI() {
	h.t.Helper()
	h.exe = fakecli.Write(h.t, h.exe, fakecli.Spec{Line: filepath.Join(h.home, "request"), Stdout: h.answers[h.signed]})
}

// signIn writes .claude.json signed in with account.
func (h *usageHome) signIn(account, email string, mtime time.Time) {
	h.t.Helper()
	path := filepath.Join(h.home, ".claude.json")
	data := `{"oauthAccount":{"accountUuid":"` + account + `","organizationUuid":"org","emailAddress":"` + email + `"}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		h.t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		h.t.Fatal(err)
	}
	h.signed = account
	h.writeCLI()
}

// usage is what the CLI answers for account: its weekly window.
func (h *usageHome) usage(account string, percent int, reset time.Time) {
	h.t.Helper()
	h.answers[account] = fmt.Sprintf(`{"type":"control_response","response":{"subtype":"success","request_id":"koecode-usage","response":{`+
		`"rate_limits_available":true,"rate_limits":{"limits":[`+
		`{"kind":"weekly_all","group":"weekly","percent":%d,"resets_at":%q,"scope":null,"severity":"normal","is_active":true}]},"behaviors":null}}}`+"\n",
		percent, reset.UTC().Format(time.RFC3339Nano))
	if account == h.signed {
		h.writeCLI()
	}
}

// Two accounts with different weeks: the one signed in at start is asked
// and shown; after /login with the other, whose week resets earlier, the
// meter shows the other's figure and account, not the first's «weekly
// 100 %».
func TestUsagePollerTwoAccounts(t *testing.T) {
	h := newUsageHome(t)
	t0 := time.Now().Add(-time.Hour)
	h.usage("acc-a", 100, time.Now().Add(6*24*time.Hour))
	h.usage("acc-b", 20, time.Now().Add(2*24*time.Hour))
	h.signIn("acc-a", "a@example.com", t0)

	published := make(chan koewire.SubscriptionUsage, 16)
	meter := subscription.New(subscription.Options{Publish: func(m koewire.Message) {
		if c, ok := m.(*koewire.AgentsSubscriptionUsageChanged); ok {
			published <- c.Usage
		}
	}})
	ticks := make(chan time.Time)
	p := newUsagePoller(usagePollerConfig{Dir: h.home, Executable: h.exe, Shell: "/bin/sh", Meter: meter, Ticks: ticks})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.Run(ctx) }()
	defer func() { cancel(); <-done }()

	weekly := func(u koewire.SubscriptionUsage) int64 {
		t.Helper()
		if len(u.Windows) != 1 || u.Windows[0].ID != "seven_day" || u.Windows[0].UsedPercent == nil {
			t.Fatalf("usage = %+v, want one weekly window", u)
		}
		return *u.Windows[0].UsedPercent
	}
	if got := weekly(<-published); got != 100 {
		t.Fatalf("the first account: %d %%, want 100", got)
	}
	h.signIn("acc-b", "b@example.com", t0.Add(time.Second))
	ticks <- time.Now()
	if u := <-published; len(u.Windows) != 0 {
		t.Fatalf("the change of account published %+v, want no window", u)
	}
	if got := weekly(<-published); got != 20 {
		t.Fatalf("the second account: %d %%, want 20", got)
	}
	if a := meter.Account("claude_code", ""); a.ID != "acc-b/org" || a.Label != "b@example.com" {
		t.Fatalf("account = %+v", a)
	}
}

// Codex's usage is asked with no session open, as Claude Code's is: the
// account signed in and its limits, each model's apart, reach the meter
// with no turn of Codex. A model's week used more than every window of the
// subscription is the one that binds.
func TestCodexUsagePollerNoSession(t *testing.T) {
	const account = `{"account":{"type":"chatgpt","email":"a@example.com","planType":"pro"},"userId":"user-1",` +
		`"workspaceRouting":{"chatgptAccountId":"acct-1"}}`
	reset := time.Now().Add(3 * 24 * time.Hour).Unix()
	limits := fmt.Sprintf(`{"result":{"rateLimits":{"limitId":"codex","primary":{"usedPercent":23,"windowDurationMins":10080,"resetsAt":%[1]d}},`+
		`"rateLimitsByLimitId":{"codex":{"limitId":"codex","primary":{"usedPercent":23,"windowDurationMins":10080,"resetsAt":%[1]d}},`+
		`"codex_astra":{"limitId":"codex_astra","limitName":"GPT-6.3 Astra","primary":{"usedPercent":61,"windowDurationMins":10080,"resetsAt":%[1]d}}}}}`, reset)
	cx, log := cxprovider.New(t, "", fakecodex.EnvAccount+"="+account, fakecodex.EnvRateLimits+"="+limits)
	u, ok := builtin.NewCodexUsage([]provider.Provider{cx})
	if !ok {
		t.Fatal("no Codex among the providers")
	}
	published := make(chan koewire.SubscriptionUsage, 16)
	meter := subscription.New(subscription.Options{Publish: func(m koewire.Message) {
		if c, ok := m.(*koewire.AgentsSubscriptionUsageChanged); ok && len(c.Usage.Windows) > 0 {
			published <- c.Usage
		}
	}})
	p := newAgentPoller(string(koewire.AgentProviderCodex), u, pollerDeps{Meter: meter, Ticks: make(chan time.Time)})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.Run(ctx) }()
	defer func() { cancel(); <-done }()

	var got koewire.SubscriptionUsage
	select {
	case got = <-published:
	case <-time.After(30 * time.Second):
		t.Fatal("no usage published")
	}
	if got.AgentID != "codex" || len(got.Windows) != 2 {
		t.Fatalf("usage = %+v, want Codex's two windows", got)
	}
	byID := map[string]koewire.UsageWindow{}
	for _, w := range got.Windows {
		byID[w.ID] = w
	}
	sub, astra := byID["primary"], byID["codex_astra_primary"]
	if sub.UsedPercent == nil || *sub.UsedPercent != 23 || sub.Model != nil || sub.Label.Text != "weekly" {
		t.Errorf("subscription's window = %+v", sub)
	}
	if astra.UsedPercent == nil || *astra.UsedPercent != 61 || astra.Model == nil || *astra.Model != "GPT-6.3 Astra" ||
		astra.Label.Text != "weekly · GPT-6.3 Astra" {
		t.Errorf("model's window = %+v", astra)
	}
	if got.BindingWindow == nil || *got.BindingWindow != "codex_astra_primary" {
		t.Errorf("binding window = %v, want the model's week", got.BindingWindow)
	}
	if a := meter.Account("codex", ""); a.ID != "user-1/acct-1" || a.Label != "a@example.com" {
		t.Errorf("account = %+v", a)
	}
	for _, m := range fakecodex.Methods(t, log) {
		if m == "thread/start" || m == "turn/start" {
			t.Fatalf("the query sent %s", m)
		}
	}
}
