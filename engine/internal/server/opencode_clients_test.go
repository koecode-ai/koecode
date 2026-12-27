// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"slices"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The OpenCode sessions of the engine as KoeWire clients see them, with the
// real OpenCode provider over fakeopencode replaying recorded scenarios: an
// OpenCode session shows the same session state and chat items a Claude
// Code session shows.

// ocCapabilities are an OpenCode session's, its agent terminal and its
// switch of mode while open included.
var ocCapabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging, koewire.ProviderCapabilityAskUserQuestion,
	koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages,
	koewire.ProviderCapabilityAgentTerminal, koewire.ProviderCapabilityPermissionModeSwitch}

// newOpenCodeFixture is a dispatch fixture with the OpenCode provider over
// fakeopencode replaying recording ("" for none).
func newOpenCodeFixture(t *testing.T, recording string, edit func(*session.Config), env ...string) *dispatchFixture {
	t.Helper()
	oc, _ := fakeprovider.New(t, recording, env...)
	return newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.Providers = append(cfg.Providers, oc)
		if edit != nil {
			edit(cfg)
		}
	})
}

// TestOpenCodeOverKoeWirePermission: a prompt whose shell command asks shows what a
// Claude Code turn shows (the prompt, the tool, the pending permission and
// its outcome, the reply); an answer it cannot take (a question's) is
// refused, and the permission stays.
func TestOpenCodeOverKoeWirePermission(t *testing.T) {
	f := newOpenCodeFixture(t, "permission", nil)
	c := f.watchKoeWire(t)
	other := f.watchKoeWire(t)
	id := f.createProviderSession(t, c, koewire.AgentProviderOpencode, fakeprovider.Model)

	c.send(t, id, "M1", "[bash] Run echo hi.")
	p := c.pending(t, id, nil)
	if p.Tool != "shell" || !p.AllowAlways || p.Question != nil {
		t.Fatalf("pending_permission %+v", p)
	}

	// A question's answer while a permission is pending: refused, and
	// nothing is lost.
	if res := other.call(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: p.RequestID}); res.Error == nil || res.Error.Message == "" {
		t.Errorf("question.answer during a permission: %+v", res)
	}
	if s := waitSessionRunning(t, other.KoeWire, id); s.PendingPermission == nil || s.PendingPermission.Tool != "shell" {
		t.Fatalf("the permission was lost: %+v", s.PendingPermission)
	}

	// Another client allows it: every client sees the outcome and the
	// turn goes on as a Claude Code turn would.
	other.answer(t, id, koewire.PermissionAnswerParamsDecisionAllow)
	if o := c.outcome(t, id, "shell"); o != koewire.ChatPermissionOutcomeAllowed {
		t.Errorf("outcome %s", o)
	}
	c.reply(t, id, "Done.")
	c.idle(t, id)
	for _, kind := range []koewire.ChatItemKind{koewire.ChatItemKindUser, koewire.ChatItemKindTool, koewire.ChatItemKindPermission, koewire.ChatItemKindAssistant} {
		if len(c.chat(id, kind)) == 0 {
			t.Errorf("no %s item in the turn", kind)
		}
	}
	if tools := c.chat(id, koewire.ChatItemKindTool); len(tools) > 0 && tools[0].Tool.State != koewire.ChatToolStateSucceeded {
		t.Errorf("tool %+v", tools[0].Tool)
	}
}

// TestOpenCodeOverKoeWireQuestion: OpenCode's question tool reaches the client
// as Claude Code's AskUserQuestion does, a pending permission with its
// question; allowing it as a permission does nothing, as with the Mac app,
// so the question stays open; its option answers it.
func TestOpenCodeOverKoeWireQuestion(t *testing.T) {
	f := newOpenCodeFixture(t, "question", nil)
	c := f.watchKoeWire(t)
	id := f.createProviderSession(t, c, koewire.AgentProviderOpencode, fakeprovider.Model)
	c.send(t, id, "Q1", "[question] Ask me for a color.")
	p := c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil })
	q := p.Question
	if len(q.Questions) != 1 {
		t.Fatalf("question %+v", q)
	}
	red := slices.IndexFunc(q.Questions[0].Options, func(o koewire.QuestionOption) bool { return o.Label == "Red" })
	if red < 0 {
		t.Fatalf("no Red in %+v", q.Questions[0].Options)
	}

	c.call(t, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: p.RequestID, Decision: koewire.PermissionAnswerParamsDecisionAllow})
	if s := waitSessionRunning(t, c.KoeWire, id); s.PendingPermission == nil || s.PendingPermission.Question == nil {
		t.Fatalf("the question was lost: %+v", s.PendingPermission)
	}

	c.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: p.RequestID, OptionIndex: int64(red)})
	c.reply(t, id, "Done.")
	c.idle(t, id)
}

// TestOpenCodeOverKoeWireCancel: session.cancel interrupts the turn as with
// Claude Code: the session goes back to idle.
func TestOpenCodeOverKoeWireCancel(t *testing.T) {
	f := newOpenCodeFixture(t, "abort", nil)
	c := f.watchKoeWire(t)
	id := f.createProviderSession(t, c, koewire.AgentProviderOpencode, fakeprovider.Model)
	c.send(t, id, "C1", "[slow] Write a long story.")
	c.sessionIs(t, id, "the session working", func(s koewire.Session) bool { return s.Activity == koewire.SessionActivityWorking })
	c.mustCall(t, koewire.MethodSessionCancel, &koewire.SessionCancelParams{SessionID: id})
	c.idle(t, id)
}

// A session's capabilities at creation, and from a second connection once
// it runs.
func TestProviderCapabilitiesOverKoeWire(t *testing.T) {
	for _, tc := range []struct {
		kind  koewire.AgentProvider
		model string
		want  []koewire.ProviderCapability
	}{
		{koewire.AgentProviderCodex, "gpt-6-luna", cxCapabilities},
		{koewire.AgentProviderOpencode, fakeprovider.Model, ocCapabilities},
	} {
		t.Run(string(tc.kind), func(t *testing.T) {
			var f *dispatchFixture
			if tc.kind == koewire.AgentProviderCodex {
				f, _ = newCodexFixture(t, "")
			} else {
				f = newOpenCodeFixture(t, "", nil)
			}
			c, _ := f.koewireWelcome(t)
			proj := koewireCreateProject(t, c, f.cwd)
			created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &tc.kind, Model: &tc.model}))
			if err != nil {
				t.Fatal(err)
			}
			check := func(where string, s koewire.Session) {
				t.Helper()
				if s.Provider == nil || *s.Provider != tc.kind {
					t.Errorf("%s: provider %v", where, s.Provider)
				}
				if !slices.Equal(s.ProviderCapabilities, tc.want) {
					t.Errorf("%s: provider_capabilities %v, want %v", where, s.ProviderCapabilities, tc.want)
				}
			}
			check("session.create", created.Session)
			id := created.Session.ID
			s := waitKoeWireRunning(t, testclient.ConnectKoeWire(t, f.dialLocal(t), true), id)
			check("session.list", s)
			if s.Model == nil || *s.Model != tc.model {
				t.Errorf("session.list: model %v, want %s", s.Model, tc.model)
			}
			if tc.kind == koewire.AgentProviderOpencode {
				if slices.Contains(created.Session.ProviderCapabilities, koewire.ProviderCapabilityPTYTerminal) {
					t.Error("an OpenCode session claims pty_terminal")
				}
			}
		})
	}
}
