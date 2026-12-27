// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/realtests"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestRealClaudePromptStartsStoppedSession is a device's prompt to a
// stopped session with the real CLI: session.send (Manager.Deliver)
// starts it, continuing its conversation, and the prompt reaches the agent
// once it takes input, opening a turn of the user's. Typed while the
// session was still starting, the state machine refused it and the CLI
// never submitted it: the user had to say it again. It runs only with
// KOECODE_REAL_CLAUDE=1, without -short and with claude installed; it
// makes two small model requests (haiku).
func TestRealClaudePromptStartsStoppedSession(t *testing.T) {
	budget := realtests.Start(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home")
	}
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		folder := claudecode.ProjectFolder(home, project)
		if strings.HasPrefix(folder, claudecode.ProjectsRoot(home)+string(filepath.Separator)) {
			_ = os.RemoveAll(folder)
		}
	})
	p := claudecode.New(claudecode.Options{Env: []string{"ANTHROPIC_MODEL=haiku", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}})
	var (
		hookMu  sync.Mutex
		submits []string
	)
	onHook := func(_, _, name string, raw json.RawMessage, _ time.Time) {
		if name != "UserPromptSubmit" {
			return
		}
		var body struct {
			Prompt string `json:"prompt"`
		}
		_ = json.Unmarshal(raw, &body)
		hookMu.Lock()
		submits = append(submits, body.Prompt)
		hookMu.Unlock()
	}
	m, err := session.NewManager(session.Config{StateDir: t.TempDir(), Providers: []provider.Provider{p}, Grace: 3 * time.Second, OnHook: onHook})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	sub := m.Subscribe(session.SubscribeOptions{})
	defer sub.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	next := func(what string, want func(session.Event) bool) {
		t.Helper()
		for {
			ev, err := sub.Next(ctx)
			if err != nil {
				t.Fatalf("waiting for %s: %v", what, err)
			}
			if want(ev) {
				return
			}
		}
	}
	started := func(ev session.Event) bool {
		c, ok := ev.Frame.(*koewire.ChatUpsert)
		return ok && c.Item.Status != nil && c.Item.Status.Code == koewire.ChatStatusCodeSessionStarted
	}
	idle := func(ev session.Event) bool {
		patch, ok := ev.Frame.(*koewire.SessionPatch)
		return ok && patch.Changes.Activity != nil && *patch.Changes.Activity == koewire.SessionActivityIdle
	}
	submitted := func(text string) bool {
		hookMu.Lock()
		defer hookMu.Unlock()
		for _, s := range submits {
			if s == text {
				return true
			}
		}
		return false
	}

	rec, err := m.Create(ctx, session.CreateRequest{Cwd: project})
	if err != nil {
		t.Fatal(err)
	}
	trustFolder(ctx, t, m, rec.ID())
	next("the first start", started)
	// A conversation to continue: one turn, sent once the agent takes
	// input (the input gate, as the engine's own messages wait).
	if _, err := m.WaitInput(ctx, rec.ID(), session.InputHolds.OK); err != nil {
		t.Fatal(err)
	}
	first := "Reply with the single word ONE and nothing else."
	budget.Prompt(t)
	if err := m.SendPrompt(ctx, rec.ID(), session.Prompt{Text: first, Origin: provenance.Device("test", "test"), MessageID: "M1"}); err != nil {
		t.Fatal(err)
	}
	next("the first turn's end", idle)
	if !submitted(first) {
		t.Fatal("the first prompt was not submitted")
	}
	if err := m.Close(ctx, rec.ID()); err != nil {
		t.Fatal(err)
	}

	// The user speaks to the stopped session: one session.send.
	second := "Reply with the single word TWO and nothing else."
	budget.Prompt(t)
	if err := m.Deliver(ctx, rec.ID(), session.Prompt{Text: second, Voice: true, Origin: provenance.Device("test", "test"), MessageID: "M2"}); err != nil {
		t.Fatal(err)
	}
	trustFolder(ctx, t, m, rec.ID())
	defer func() {
		if t.Failed() {
			hookMu.Lock()
			t.Logf("prompts the agent submitted: %q", submits)
			hookMu.Unlock()
		}
	}()
	next("the voice prompt's turn to end", func(ev session.Event) bool { return idle(ev) && submitted(second) })
}

// trustFolder answers the CLI's folder-trust dialog, when it shows one, on
// the session's agent terminal.
func trustFolder(ctx context.Context, t *testing.T, m *session.Manager, id string) {
	t.Helper()
	agent, err := m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	viewer, _, err := agent.Subscribe(term.SubscribeOptions{ID: "trust"})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer viewer.Close()
		for {
			if _, err := viewer.Next(ctx); err != nil {
				return
			}
			text := strings.ToLower(strings.Join(agent.ScreenText(), "\n"))
			if strings.Contains(text, "trust this folder") || strings.Contains(text, "one you trust") {
				time.Sleep(500 * time.Millisecond)
				acceptTrust(agent)
				return
			}
		}
	}()
}
