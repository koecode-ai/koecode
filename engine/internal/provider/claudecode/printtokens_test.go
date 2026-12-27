// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
)

// The tokens of an agent are what its `result` line tells, and nothing is
// made up of what it does not: a count that line leaves out is marked as
// not told, not given as 0, and a line with no `usage` at all gives no
// tokens, which is not none spent. One with every count gives the four,
// one of them 0 when the agent told 0.
func TestPrintTokensAreWhatTheResultLineTells(t *testing.T) {
	exit := func(result string) provider.PrintExit {
		o := newPrintOutput("", &fakeClock{})
		o.parse([]byte(result))
		return o.exit(time.Second, 0, time.Unix(1_800_000_000, 0))
	}

	all := exit(`{"type":"result","subtype":"success","result":"Done","num_turns":2,` +
		`"usage":{"input_tokens":10,"output_tokens":45,"cache_read_input_tokens":3000,"cache_creation_input_tokens":0}}`)
	if all.Tokens == nil || *all.Tokens != (provider.PrintTokens{Input: 10, Output: 45, CacheRead: 3000}) {
		t.Fatalf("a result line with the four counts: %+v", all.Tokens)
	}

	some := exit(`{"type":"result","subtype":"success","result":"Done","num_turns":2,"usage":{"input_tokens":10,"output_tokens":45}}`)
	if some.Tokens == nil || *some.Tokens != (provider.PrintTokens{Input: 10, Output: 45, Unknown: provider.CountCacheRead | provider.CountCacheWrite}) {
		t.Fatalf("a result line without its cache counts: %+v", some.Tokens)
	}
	// What the plans keep as the sum of what was read stays what was told.
	if some.Usage.InputTokens != 10 || some.Usage.OutputTokens != 45 || some.Usage.Turns != 2 {
		t.Errorf("its usage: %+v", some.Usage)
	}

	none := exit(`{"type":"result","subtype":"success","result":"Done","num_turns":2}`)
	if none.Tokens != nil {
		t.Fatalf("a result line without usage gives tokens: %+v", none.Tokens)
	}
	if none.Failure != "" || none.ResultText != "Done" || none.Usage.Turns != 2 {
		t.Errorf("its exit: %+v", none)
	}

	// No result line: the agent told nothing.
	o := newPrintOutput("", &fakeClock{})
	if cut := o.exit(time.Second, 1, time.Unix(1_800_000_000, 0)); cut.Tokens != nil {
		t.Fatalf("an agent that wrote no result line gives tokens: %+v", cut.Tokens)
	}
}

func TestPrintTwoResults(t *testing.T) {
	o := newPrintOutput("", &fakeClock{})
	o.parse([]byte(`{"type":"result","num_turns":2,"duration_ms":31,"total_cost_usd":0.1,"usage":{"input_tokens":8,"output_tokens":3,"cache_read_input_tokens":4,"cache_creation_input_tokens":2}}`))
	o.parse([]byte(`{"type":"result","result":"Done","num_turns":1,"duration_ms":12,"total_cost_usd":0.02,"usage":{"input_tokens":1,"output_tokens":2}}`))
	e := o.exit(time.Second, 0, time.Now())
	u := e.Usage
	if e.ResultText != "Done" || u.Turns != 3 || u.WallClockMs != 43 || u.InputTokens != 15 || u.OutputTokens != 5 || u.CostMicroUsd == nil || *u.CostMicroUsd != 120000 || e.Tokens == nil || *e.Tokens != (provider.PrintTokens{Input: 9, Output: 5, CacheRead: 4, CacheWrite: 2, Unknown: provider.CountCacheRead | provider.CountCacheWrite}) {
		t.Fatalf("exit %+v tokens %+v", e, e.Tokens)
	}
}
