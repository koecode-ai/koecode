// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/antigravity"
	"koecode.ai/engine/internal/provider/copilot"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/hooktest"
	"koecode.ai/engine/internal/testutil/termtest"
	"koecode.ai/engine/internal/wire/koewire"
)

// The adapter uses the real editor, status and HTTP hooks with a fake PTY.
// The manager must not launch a CLI.
type pasteSession struct{ *tuihooks.Session }

func (pasteSession) Launch() provider.Launch {
	return provider.Launch{Terminal: provider.TerminalNever}
}

type pastePTY struct{ termtest.FakePTY }

func (*pastePTY) PasteMode() (bool, bool)             { return true, true }
func (*pastePTY) NotifyOutput(chan<- struct{}) func() { return func() {} }

func TestUserPasteDraft(t *testing.T) {
	for _, app := range []string{"copilot", "antigravity"} {
		for _, tc := range []struct {
			name, input, accepted string
			voice                 bool
		}{
			{"erased", "x\x7f", "hello", true},
			{"escape", "\x1b", "hello", true},
			{"draft", "draft", "draft hello", false},
			{"cursor", "draft\x1b[D", "draft hello", true},
		} {
			t.Run(app+"/"+tc.name, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				t.Setenv("USERPROFILE", t.TempDir())
				srv := hooktest.StartServer(t)
				f := &chatFixture{p: newStubProvider()}
				f.p.caps = []koewire.ProviderCapability{koewire.ProviderCapabilityPTYTerminal}
				f.m = newStubManager(t, f.p, nil)
				ctx := t.Context()
				cwd := t.TempDir()
				rec, err := f.m.Create(ctx, session.CreateRequest{Cwd: cwd, NoStart: true})
				if err != nil {
					t.Fatal(err)
				}
				f.id = rec.ID()
				agent := ids.UUID()
				in := tuihooks.LaunchInput{New: agent, Executable: app, Config: provider.SessionConfig{StateDir: t.TempDir(), SessionID: f.id, Cwd: cwd, GrantTerminalTrust: func(string) error { return nil }}}
				var s *tuihooks.Session
				var hook any
				var editor *tuihooks.EditorSession
				end := "\x1b[1;5F"
				if app == "copilot" {
					c, err := copilot.Start(srv, f.m.ProvenanceHost(), in, t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					s, editor = c.Session, &c.EditorSession
					hook = tuihooks.HookEvent{SessionID: agent, Cwd: cwd, HookEventName: "UserPromptSubmit", Prompt: tc.accepted}
				} else {
					end = "\x05"
					a, err := antigravity.Start(srv, f.m.ProvenanceHost(), in, time.Minute)
					if err != nil {
						t.Fatal(err)
					}
					s, editor = a.Session, &a.EditorSession
					hook = map[string]any{"ConversationID": agent, "RootConversationID": agent, "Cwd": cwd, "HookEventName": "PreInvocation", "InitialNumSteps": 1, "LastUserInput": tc.accepted}
				}
				editor.HistoryReader = func(context.Context, provider.SessionConfig) ([]koewire.ChatItem, error) {
					return []koewire.ChatItem{
						{ID: "previous", User: &koewire.ChatUser{Text: tc.accepted}},
						{ID: "replayed", User: &koewire.ChatUser{Text: tc.accepted}},
					}, nil
				}
				f.p.wrap = func(*stubSession) provider.Session { return pasteSession{s} }
				pty := &pastePTY{}
				t.Cleanup(pty.End)
				s.Attach(pty)
				if err := f.m.Resume(ctx, f.id); err != nil {
					t.Fatal(err)
				}
				s.OnProgramStatus(term.ProgramStatus{App: app, State: "idle"})
				if app == "antigravity" {
					if err := s.Route.Side("status", []byte("{\"agent_state\":\"idle\"}")); err != nil {
						t.Fatal(err)
					}
				}
				testutil.Eventually(t, "editor ready", 5*time.Second, func() bool { return f.m.MayType(f.id) })
				input := func(keys string) {
					f.m.TerminalInput(f.id, term.SlotAgent, provenance.Device("mac", "Mac"), []byte(keys))
					if err := s.Keyboard.ClientTyped([]byte(keys), pty.Write); err != nil {
						t.Fatal(err)
					}
				}
				input(tc.input)
				if tc.name == "draft" {
					wait, err := f.m.DeliverMessage(ctx, f.id, session.Delivery{Text: "peer", Origin: provenance.Session("other", "Peer")})
					if err != nil || wait != session.NotNowTyping {
						t.Fatalf("peer: %v %v", wait, err)
					}
				}
				p := session.Prompt{Origin: provenance.Device("phone", "Phone"), Text: "hello", Voice: tc.voice, MessageID: "m"}
				for range 2 { // a retry must not paste twice
					if err := f.m.Deliver(ctx, f.id, p); err != nil {
						t.Fatal(err)
					}
				}
				if w, _, _ := pty.Typed(); strings.Join(w, "") != tc.input+end+"\x1b[200~ hello\x1b[201~\r" {
					t.Fatalf("writes %q", w)
				}
				if tc.name == "erased" {
					input("next")
				}
				if code, _ := hooktest.Post(t, s.Route.URL(), hook); code != 200 {
					t.Fatal(code)
				}
				testutil.Eventually(t, "one delivered chat item", 5*time.Second, func() bool {
					items := f.page(t, "", "", 100).Items
					it, n := findItem(items, "m")
					for _, row := range items {
						if row.User != nil && row.ID != "m" && row.ID != "previous" {
							t.Fatalf("duplicate prompt %q", row.ID)
						}
					}
					_, earlier := findItem(items, "previous")
					return earlier == 1 && n == 1 && it.User != nil && it.User.Delivery == koewire.ChatUserDeliveryDelivered && it.User.Voice == tc.voice
				})
				if last, ok := f.m.LastPrompt(f.id); !ok || last.Origin != p.Origin || last.Voice != p.Voice {
					t.Fatalf("lost prompt origin or voice: %+v", last)
				}
				want := tc.name == "erased"
				if s.Keyboard.ClientInput() != want || f.m.CanTakeInput(f.id).Has(session.HoldInputBox) != want {
					t.Fatalf("keyboard %v, holds %v", s.Keyboard.ClientInput(), f.m.CanTakeInput(f.id))
				}
			})
		}
	}
}
