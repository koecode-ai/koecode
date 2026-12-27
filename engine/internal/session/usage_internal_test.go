// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

func i64(n int64) *int64 { return &n }

// The counts of two messages add up, the model is the last one's, and a
// count the agent does not tell stays absent instead of 0.
func TestUsageAddedSums(t *testing.T) {
	u := usageAdded(nil, &provider.TokenUsage{Input: 3, Output: 8, CacheCreate5m: 100, Model: "a", Unknown: provider.CountCacheRead})
	u = usageAdded(u, &provider.TokenUsage{Input: 2, Output: 1, CacheCreate1h: 5, Model: "b", Unknown: provider.CountCacheRead})
	want := koewire.SessionUsage{InputTokens: i64(5), OutputTokens: i64(9), CacheWriteTokens: i64(105), Model: koewire.OptString("b")}
	if *u.InputTokens != *want.InputTokens || *u.OutputTokens != *want.OutputTokens || *u.CacheWriteTokens != *want.CacheWriteTokens ||
		*u.Model != "b" || u.CacheReadTokens != nil || u.ContextTokens != nil || u.Cost != nil {
		t.Errorf("usage %+v", u)
	}
	// A message without a model keeps the last one.
	u = usageAdded(u, &provider.TokenUsage{Output: 1, Unknown: provider.CountCacheRead})
	if *u.Model != "b" || *u.OutputTokens != 10 {
		t.Errorf("usage %+v", u)
	}
}

// An ACP usage_update tells no counts: the context and cost replace what
// was there, and the cost goes in millionths.
func TestUsageAddedContextAndCost(t *testing.T) {
	ctx := int64(1200)
	u := usageAdded(nil, &provider.TokenUsage{Unknown: provider.CountsAll, Context: &ctx,
		Cost: &provider.UsageCost{Amount: 0.42, Unit: "USD"}})
	if u.InputTokens != nil || u.OutputTokens != nil || u.CacheReadTokens != nil || u.CacheWriteTokens != nil || u.Model != nil {
		t.Errorf("counts filled in: %+v", u)
	}
	if *u.ContextTokens != 1200 || u.Cost == nil || u.Cost.AmountMicros != 420000 || u.Cost.Unit != "USD" {
		t.Errorf("usage %+v cost %+v", u, u.Cost)
	}
	ctx2 := int64(1500)
	u = usageAdded(u, &provider.TokenUsage{Unknown: provider.CountsAll, Context: &ctx2})
	if *u.ContextTokens != 1500 || u.Cost == nil || u.Cost.AmountMicros != 420000 {
		t.Errorf("second update %+v", u)
	}
	// Tokens without a percent (Codex, ACP) give no share of the context.
	if u.CompactionWindowUsedPercent != nil {
		t.Errorf("a percent worked out of the tokens: %+v", u)
	}
	// Nothing told at all leaves no usage.
	if got := usageAdded(nil, &provider.TokenUsage{Unknown: provider.CountsAll}); got != nil {
		t.Errorf("empty usage %+v", got)
	}
}

// A context the agent states as a whole (Claude Code's status line)
// replaces the percent as told and, with none told, removes the context
// and percent there were, keeping the counts; a context not stated leaves
// them.
func TestUsageAddedStatedContext(t *testing.T) {
	ctx, pct := int64(50609), 13.0
	u := usageAdded(nil, &provider.TokenUsage{Input: 5, Unknown: provider.CountsAll &^ provider.CountInput})
	u = usageAdded(u, &provider.TokenUsage{Unknown: provider.CountsAll, Context: &ctx, CompactionPercent: &pct, ContextStated: true})
	if *u.ContextTokens != 50609 || *u.CompactionWindowUsedPercent != 13 || *u.InputTokens != 5 {
		t.Fatalf("stated context %+v", u)
	}
	// A message with counts keeps the context told before.
	u = usageAdded(u, &provider.TokenUsage{Input: 1, Unknown: provider.CountsAll &^ provider.CountInput})
	if *u.InputTokens != 6 || u.CompactionWindowUsedPercent == nil || *u.CompactionWindowUsedPercent != 13 {
		t.Fatalf("after a message %+v", u)
	}
	half := 61.5
	u = usageAdded(u, &provider.TokenUsage{Unknown: provider.CountsAll, CompactionPercent: &half})
	if *u.CompactionWindowUsedPercent != 62 || *u.ContextTokens != 50609 {
		t.Errorf("percent not stated as a whole %+v", u)
	}
	u = usageAdded(u, &provider.TokenUsage{Unknown: provider.CountsAll, ContextStated: true})
	if u.ContextTokens != nil || u.CompactionWindowUsedPercent != nil || *u.InputTokens != 6 {
		t.Errorf("after /compact %+v", u)
	}
	// A stated context that removes all there was leaves no usage.
	only := usageAdded(nil, &provider.TokenUsage{Unknown: provider.CountsAll, Context: &ctx, CompactionPercent: &pct, ContextStated: true})
	if got := usageAdded(only, &provider.TokenUsage{Unknown: provider.CountsAll, ContextStated: true}); got != nil {
		t.Errorf("emptied usage %+v", got)
	}
}

// The percent goes out as the agent told it, rounded, whatever its value:
// the engine sets no thresholds nor zones of its own, and never sends the
// fields of before (context_window, context_used_percent, context_zone).
func TestUsageAddedNoThresholds(t *testing.T) {
	for _, c := range []struct {
		pct  float64
		want int64
	}{{0, 0}, {49.4, 49}, {49.5, 50}, {80, 80}, {92, 92}, {100, 100}, {130, 130}} {
		u := usageAdded(nil, &provider.TokenUsage{Unknown: provider.CountsAll, CompactionPercent: &c.pct, ContextStated: true})
		if u == nil || u.CompactionWindowUsedPercent == nil || *u.CompactionWindowUsedPercent != c.want {
			t.Errorf("%v %%: %+v, want %d", c.pct, u, c.want)
			continue
		}
		raw, err := json.Marshal(u)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"context_window", "context_used_percent", "context_zone"} {
			if _, ok := fields[k]; ok {
				t.Errorf("%v %%: %s sent: %s", c.pct, k, raw)
			}
		}
	}
}
