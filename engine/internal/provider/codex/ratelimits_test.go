// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

// recorded is a file of testdata/usage: what codex-cli 0.179.0 answered
// for a ChatGPT Pro account, its figures and ids replaced.
func recorded(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "usage", name+"-codex-0.179.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func percentOf(w provider.SubscriptionWindow) float64 {
	if w.UsedPercent == nil {
		return -1
	}
	return *w.UsedPercent
}

// The recorded answer: the subscription's own limit, «codex», whose
// rateLimitsByLimitId entry mirrors rateLimits, gives one weekly window,
// not two.
func TestRateLimitsReadRecorded(t *testing.T) {
	var res rateLimitsReadResponse
	if err := json.Unmarshal(recorded(t, "ratelimits_read"), &res); err != nil {
		t.Fatal(err)
	}
	r := res.report()
	if r == nil || len(r.Windows) != 1 {
		t.Fatalf("report = %+v, want one window", r)
	}
	w := r.Windows[0]
	if w.ID != "primary" || w.Model != "" || percentOf(w) != 23 || w.DurationMins != 7*24*60 || !w.ResetsAt.Equal(time.Unix(1798000000, 0)) {
		t.Fatalf("window = %+v", w)
	}
}

// A model with a quota apart: its windows are named after its limit id and
// scoped to the model, by limitName, else normalModelSlug.
func TestRateLimitsReadByModel(t *testing.T) {
	const body = `{"rateLimits":{"limitId":"codex","primary":{"usedPercent":10,"windowDurationMins":300,"resetsAt":1798000000},
		"secondary":{"usedPercent":30,"windowDurationMins":10080,"resetsAt":1798500000}},
	"rateLimitsByLimitId":{
		"codex":{"limitId":"codex","primary":{"usedPercent":10,"windowDurationMins":300,"resetsAt":1798000000},
			"secondary":{"usedPercent":30,"windowDurationMins":10080,"resetsAt":1798500000}},
		"codex_luna":{"limitId":"codex_luna","limitName":null,"normalModelSlug":"gpt-6-luna",
			"primary":{"usedPercent":5,"windowDurationMins":10080,"resetsAt":1798600000}},
		"codex_astra":{"limitId":"codex_astra","limitName":"GPT-6.3 Astra",
			"primary":{"usedPercent":40,"windowDurationMins":300,"resetsAt":1798100000},
			"secondary":{"usedPercent":75,"windowDurationMins":10080,"resetsAt":1798700000}}}}`
	var res rateLimitsReadResponse
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	r := res.report()
	if r == nil {
		t.Fatal("no report")
	}
	type got struct {
		id, model string
		pct       float64
		mins      int64
	}
	var ws []got
	for _, w := range r.Windows {
		ws = append(ws, got{w.ID, w.Model, percentOf(w), w.DurationMins})
	}
	want := []got{
		{"primary", "", 10, 300},
		{"secondary", "", 30, 10080},
		{"codex_astra_primary", "GPT-6.3 Astra", 40, 300},
		{"codex_astra_secondary", "GPT-6.3 Astra", 75, 10080},
		{"codex_luna_primary", "gpt-6-luna", 5, 10080},
	}
	if !slices.Equal(ws, want) {
		t.Fatalf("windows =\n%+v\nwant\n%+v", ws, want)
	}
}

// A session's account/rateLimits/updated of a model's limit updates that
// model's windows, not the subscription's.
func TestRateLimitsUpdatedOfModel(t *testing.T) {
	m := newRecMapper()
	ms := m.handle("account/rateLimits/updated", json.RawMessage(`{"rateLimits":{"limitId":"codex_astra","limitName":"GPT-6.3 Astra",
		"primary":{"usedPercent":41,"windowDurationMins":300}}}`))
	if len(ms) != 1 || ms[0].Subscription == nil {
		t.Fatalf("mapped = %+v", ms)
	}
	ws := ms[0].Subscription.Windows
	if len(ws) != 1 || ws[0].ID != "codex_astra_primary" || ws[0].Model != "GPT-6.3 Astra" || percentOf(ws[0]) != 41 {
		t.Fatalf("windows = %+v", ws)
	}
	ms = m.handle("account/rateLimits/updated", json.RawMessage(`{"rateLimits":{"primary":{"usedPercent":12,"windowDurationMins":300}}}`))
	if len(ms) != 1 || ms[0].Subscription.Windows[0].ID != "primary" || ms[0].Subscription.Windows[0].Model != "" {
		t.Fatalf("a snapshot with no limit id is the subscription's: %+v", ms)
	}
}
