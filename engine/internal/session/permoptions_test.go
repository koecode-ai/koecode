// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// card is the chat item of request id, nil when there is none.
func (f *awaitingFixture) card(t *testing.T, id string) *koewire.ChatPermission {
	t.Helper()
	page, err := f.m.ChatHistory(context.Background(), f.id, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if it.ID == "perm-"+id {
			return it.Permission
		}
	}
	return nil
}

// agentOptions are a request's options as an agent of its own names them.
func agentOptions(prefix string) []koewire.PermissionOption {
	allow, deny := "Yes", "No, and tell the agent"
	return []koewire.PermissionOption{
		{OptionID: prefix + "-yes", Kind: koewire.PermissionOptionKindAllowOnce, Name: &allow},
		{OptionID: prefix + "-always", Kind: koewire.PermissionOptionKindAllowAlways},
		{OptionID: prefix + "-no", Kind: koewire.PermissionOptionKindRejectAlways, Name: &deny},
	}
}

// A request lists its options in pending_permission and in its chat item
// alike: the engine's for an agent that names none, the agent's own
// otherwise, and allow_always says whether one is allow_always.
func TestPermissionOptionsShown(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "ls", false)
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Edit", ToolUseID: "tu_2", Permission: texts.PermissionRun("edit"),
		Options: agentOptions("tu_2")})
	f.handled(t)
	pp := f.shown(t, "tu_1")
	engine := []koewire.PermissionOption{
		{OptionID: provider.PermissionOptionAllowOnce, Kind: koewire.PermissionOptionKindAllowOnce},
		{OptionID: provider.PermissionOptionRejectOnce, Kind: koewire.PermissionOptionKindRejectOnce},
	}
	if !reflect.DeepEqual(pp.Options, engine) || pp.AllowAlways {
		t.Fatalf("pending %+v, want the engine's options without always", pp)
	}
	if c := f.card(t, "tu_1"); c == nil || !reflect.DeepEqual(c.Options, engine) || c.OptionID != nil {
		t.Fatalf("card %+v, want the same options", c)
	}
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_1"), provider.PermissionAnswer{Granted: true}); err != nil {
		t.Fatal(err)
	}
	pp = f.shown(t, "tu_2")
	if !reflect.DeepEqual(pp.Options, agentOptions("tu_2")) || !pp.AllowAlways {
		t.Fatalf("pending %+v, want the agent's options with always", pp)
	}
	if c := f.card(t, "tu_2"); c == nil || !reflect.DeepEqual(c.Options, agentOptions("tu_2")) {
		t.Fatalf("card %+v, want the agent's options", c)
	}
}

// An answer by option id picks that option: the agent gets its id with the
// granted and always of its kind, the decision is ignored, and the card
// records the option and the outcome of its kind.
func TestPermissionAnsweredByOptionID(t *testing.T) {
	for _, c := range []struct {
		option          string
		granted, always bool
		outcome         koewire.ChatPermissionOutcome
	}{
		{"tu_1-yes", true, false, koewire.ChatPermissionOutcomeAllowed},
		{"tu_1-always", true, true, koewire.ChatPermissionOutcomeAllowedAlways},
		{"tu_1-no", false, false, koewire.ChatPermissionOutcomeDenied},
	} {
		t.Run(c.option, func(t *testing.T) {
			f := newAwaitingFixture(t, false)
			f.emit(provider.Event{Kind: provider.EvProcessingStarted})
			f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Edit", ToolUseID: "tu_1", Permission: texts.PermissionRun("edit"),
				Options: agentOptions("tu_1")})
			f.handled(t)
			f.shown(t, "tu_1")
			ctx := testutil.Context(t, 10*time.Second)
			// The decision says the opposite: the option wins.
			if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{OptionID: c.option, Granted: !c.granted}); err != nil {
				t.Fatal(err)
			}
			got := f.sentAnswers()
			if len(got) != 1 || got[0].OptionID != c.option || got[0].Granted != c.granted || got[0].Always != c.always || got[0].ToolUseID != "tu_1" {
				t.Fatalf("the agent got %+v", got)
			}
			card := f.card(t, "tu_1")
			if card == nil || card.Outcome == nil || *card.Outcome != c.outcome || card.OptionID == nil || *card.OptionID != c.option {
				t.Fatalf("card %+v, want %s by %s", card, c.outcome, c.option)
			}
			if pp := f.pendingNow(); pp != nil {
				t.Fatalf("pending %+v after the answer", pp)
			}
		})
	}
}

// A decision becomes the request's option of its kind, also for the
// engine's options: the agent gets that option's id, and the card records
// it. A deny with no reject_once picks reject_always.
func TestPermissionDecisionPicksItsOption(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.request("tu_1", "Bash", "ls", true)
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Edit", ToolUseID: "tu_2", Permission: texts.PermissionRun("edit"),
		Options: agentOptions("tu_2")})
	f.handled(t)
	f.shown(t, "tu_1")
	ctx := testutil.Context(t, 10*time.Second)
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_1"), provider.PermissionAnswer{Granted: true, Always: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, "tu_2"), provider.PermissionAnswer{}); err != nil {
		t.Fatal(err)
	}
	got := f.sentAnswers()
	if len(got) != 2 || got[0].OptionID != provider.PermissionOptionAllowAlways || !got[0].Granted || !got[0].Always ||
		got[1].OptionID != "tu_2-no" || got[1].Granted || got[1].Always {
		t.Fatalf("the agent got %+v", got)
	}
	if c := f.card(t, "tu_1"); c.OptionID == nil || *c.OptionID != provider.PermissionOptionAllowAlways || *c.Outcome != koewire.ChatPermissionOutcomeAllowedAlways {
		t.Fatalf("card tu_1 %+v", c)
	}
	if c := f.card(t, "tu_2"); c.OptionID == nil || *c.OptionID != "tu_2-no" || *c.Outcome != koewire.ChatPermissionOutcomeDenied {
		t.Fatalf("card tu_2 %+v", c)
	}
}

// Attacker: an option id that is not the open request's (unknown, or
// another request's), an option id on a question, or a decision the
// request has no option for is invalid. Nothing reaches the agent, the
// request stays open and its card unchanged.
func TestPermissionInvalidOption(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Edit", ToolUseID: "tu_1", Permission: texts.PermissionRun("edit"),
		Options: []koewire.PermissionOption{{OptionID: "tu_1-always", Kind: koewire.PermissionOptionKindAllowAlways}, {OptionID: "tu_1-no", Kind: koewire.PermissionOptionKindRejectOnce}}})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "Edit", ToolUseID: "tu_2", Permission: texts.PermissionRun("edit"),
		Options: agentOptions("tu_2")})
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: provider.QuestionTool, ToolUseID: "q_1", Permission: texts.PermissionRun("which?"),
		Question: &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which?", Options: []koewire.QuestionOption{{Label: "A"}, {Label: "B"}}}}, Answers: []int64{}}})
	f.handled(t)
	f.shown(t, "tu_1")
	before := f.card(t, "tu_1")
	ctx := testutil.Context(t, 10*time.Second)
	for _, c := range []struct {
		name string
		tool string // the request answered; "" the one shown
		a    provider.PermissionAnswer
	}{
		{"unknown option", "", provider.PermissionAnswer{OptionID: "nope", Granted: true}},
		{"unknown option of the request named", "tu_1", provider.PermissionAnswer{OptionID: "nope"}},
		{"another request's option", "", provider.PermissionAnswer{OptionID: "tu_2-yes", Granted: true}},
		{"another request's option, the request named", "tu_1", provider.PermissionAnswer{OptionID: "tu_2-yes"}},
		{"the engine's id on an agent's options", "", provider.PermissionAnswer{OptionID: provider.PermissionOptionAllowOnce}},
		{"allow without allow_once", "", provider.PermissionAnswer{Granted: true}},
		{"option on a question", "q_1", provider.PermissionAnswer{OptionID: "tu_2-yes"}},
		{"engine's option on a question", "q_1", provider.PermissionAnswer{OptionID: provider.PermissionOptionRejectOnce}},
	} {
		if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, c.tool), c.a); !errors.Is(err, provider.ErrInvalidAnswer) {
			t.Errorf("%s: %v, want ErrInvalidAnswer", c.name, err)
		}
	}
	if got := f.sentAnswers(); len(got) != 0 {
		t.Fatalf("the agent got %+v", got)
	}
	f.shown(t, "tu_1")
	if after := f.card(t, "tu_1"); !reflect.DeepEqual(before, after) || after.Outcome != nil {
		t.Fatalf("card %+v, want it unchanged: %+v", after, before)
	}
	if o := f.outcomes(t); o["perm-tu_2"] != "" || o["perm-q_1"] != "" {
		t.Fatalf("outcomes %v, want none", o)
	}
	// The request is still answerable.
	if err := f.m.AnswerPermission(ctx, f.id, f.m.RequestID(f.id, ""), provider.PermissionAnswer{OptionID: "tu_1-always"}); err != nil {
		t.Fatal(err)
	}
	if got := f.sentAnswers(); len(got) != 1 || got[0].OptionID != "tu_1-always" {
		t.Fatalf("the agent got %+v", got)
	}
}

// What a request asks is cut, and marked, alike in pending_permission and
// in its chat item, however much the agent puts in it.
func TestPermissionMessageBounded(t *testing.T) {
	f := newAwaitingFixture(t, false)
	f.emit(provider.Event{Kind: provider.EvProcessingStarted})
	long := strings.Repeat("ñ", 1<<20)
	f.emit(provider.Event{Kind: provider.EvPermissionRequested, Tool: "mcp__docs__write", ToolUseID: "tu_1", Permission: texts.PermissionMessage(long)})
	f.handled(t)
	pp := f.shown(t, "tu_1")
	want := strings.Repeat("ñ", provider.MaxPermissionBytes/2) + "…"
	if pp.Message.Text != want || pp.Message.Args["message"] != want {
		t.Errorf("message of %d bytes, argument of %d, want both cut to %d and marked", len(pp.Message.Text), len(pp.Message.Args["message"].(string)), len(want))
	}
	if card := f.card(t, "tu_1"); card == nil || !reflect.DeepEqual(card.Message, pp.Message) {
		t.Error("the chat item asks something else")
	}
}
