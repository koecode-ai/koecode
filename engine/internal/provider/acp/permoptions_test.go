// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestLivePermissionOptions: a permission request lists the agent's
// options, with their ids, names and kinds, one the engine does not know
// kept; an answer by option id picks that option whatever its decision; an
// option id the request does not offer is ErrInvalidAnswer and sends the
// agent nothing.
func TestLivePermissionOptions(t *testing.T) {
	options := `[{"optionId":"yes","name":"Yes, once","kind":"allow_once"},{"optionId":"yes-all","name":"Yes, for this project","kind":"allow_always"},
		{"optionId":"no","name":"No","kind":"reject_once"},{"optionId":"never","name":"Never","kind":"reject_always"},{"optionId":"ask-later","name":"Later","kind":"defer"}]`
	ask := func(id string) script.Step {
		return script.Step{Request: &script.Request{Method: "session/request_permission",
			Params: json.RawMessage(`{"toolCall":{"toolCallId":"` + id + `","title":"Run","kind":"execute"},"options":` + options + `}`)}}
	}
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{ask("t1"), ask("t2"), ask("t3"), {Text: "done"}}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	next := func() provider.Event {
		evs := until(t, s, provider.EvPermissionRequested)
		return evs[len(evs)-1]
	}

	ev := next()
	want := []koewire.PermissionOption{
		{OptionID: "yes", Kind: koewire.PermissionOptionKindAllowOnce, Name: new("Yes, once")},
		{OptionID: "yes-all", Kind: koewire.PermissionOptionKindAllowAlways, Name: new("Yes, for this project")},
		{OptionID: "no", Kind: koewire.PermissionOptionKindRejectOnce, Name: new("No")},
		{OptionID: "never", Kind: koewire.PermissionOptionKindRejectAlways, Name: new("Never")},
		{OptionID: "ask-later", Kind: koewire.PermissionOptionKind("defer"), Name: new("Later")},
	}
	if len(ev.Options) != len(want) || !ev.AllowAlways {
		t.Fatalf("options %+v", ev.Options)
	}
	for i, o := range ev.Options {
		if o.OptionID != want[i].OptionID || o.Kind != want[i].Kind || o.Name == nil || *o.Name != *want[i].Name {
			t.Errorf("option %d %+v, want %+v", i, o, want[i])
		}
	}

	// An id the request does not offer: invalid, nothing sent, still open.
	for _, bad := range []string{"maybe", "YES", "yes "} {
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, OptionID: bad, Granted: true}); !errors.Is(err, provider.ErrInvalidAnswer) {
			t.Errorf("option %q: %v", bad, err)
		}
	}
	// The option id wins over the decision.
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, OptionID: "never", Granted: true, Always: true}); err != nil {
		t.Fatal(err)
	}
	ev = next()
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, OptionID: "yes-all"}); err != nil {
		t.Fatal(err)
	}
	// Without an option id, allow is the allow_once option.
	ev = next()
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, Granted: true}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	ans := script.Answers(t, r.log, "session/request_permission")
	var got []string
	for _, a := range ans {
		got = append(got, outcome(t, a))
	}
	if strings.Join(got, ",") != "never,yes-all,yes" {
		t.Errorf("answers %v, want never,yes-all,yes", got)
	}
}
