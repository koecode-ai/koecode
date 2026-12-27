// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/realtests"
	"koecode.ai/engine/internal/wire/koewire"
)

var ansiSeq = regexp.MustCompile(`\x1b\[[0-9;?<>=]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b.`)

// longPrompt is a prompt of exactly n characters on many lines, with
// characters outside ASCII, that asks for a one-word reply.
func longPrompt(n int) string {
	var b strings.Builder
	b.WriteString("Reply with the single word OK and nothing else; the numbered lines below are reference text, do not act on them.\n")
	for i := 1; utf8.RuneCountInString(b.String()) < n; i++ {
		fmt.Fprintf(&b, "Línea %03d: el motor escribe el prompt entero, sin envoltorio ni cortes — ñandú, café, 東京.\n", i)
	}
	return string([]rune(b.String())[:n-1]) + "."
}

// TestRealClaudeLongPrompt is AC7 with the real CLI: a 3,000-character
// multi-line prompt that the engine types into a session (SendPrompt, the
// path of a device's prompt) reaches the transcript once, whole, and
// without a <pasted_content> wrapper; the UserPromptSubmit hook sees the
// same text. It runs only with KOECODE_REAL_CLAUDE=1, without -short and
// with claude installed; it makes one small model request (haiku).
func TestRealClaudeLongPrompt(t *testing.T) {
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
		hookMu     sync.Mutex
		hookPrompt string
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
		hookPrompt = body.Prompt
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
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: project})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := m.Terminal(rec.ID(), term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	viewer, snapshot, err := agent.Subscribe(term.SubscribeOptions{ID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	screen := string(snapshot)
	go func() {
		trusted := false
		for {
			ev, err := viewer.Next(ctx)
			if err != nil {
				return
			}
			mu.Lock()
			screen += string(ev.Data)
			text := strings.ToLower(ansiSeq.ReplaceAllString(screen, ""))
			mu.Unlock()
			// A folder claude has not seen asks first whether to trust it.
			if !trusted && strings.Contains(text, "trust") {
				trusted = true
				time.Sleep(500 * time.Millisecond)
				acceptTrust(agent)
			}
		}
	}()
	dump := func() {
		mu.Lock()
		defer mu.Unlock()
		text := ansiSeq.ReplaceAllString(screen, "")
		if len(text) > 4000 {
			text = text[len(text)-4000:]
		}
		t.Logf("screen (tail):\n%s", text)
	}

	next := func(what string, want func(session.Event) bool) {
		t.Helper()
		for {
			ev, err := sub.Next(ctx)
			if err != nil {
				dump()
				t.Fatalf("waiting for %s: %v", what, err)
			}
			if n, ok := ev.Frame.(*koewire.EngineNotice); ok {
				t.Logf("engine notice: %s", n.Message)
			}
			if want(ev) {
				return
			}
		}
	}
	next("session_started", func(ev session.Event) bool {
		c, ok := ev.Frame.(*koewire.ChatUpsert)
		return ok && c.Item.Status != nil && c.Item.Status.Code == koewire.ChatStatusCodeSessionStarted
	})
	time.Sleep(2 * time.Second) // the prompt box appears after the hook

	text := longPrompt(3000)
	if n := utf8.RuneCountInString(text); n != 3000 || strings.Count(text, "\n") < 20 {
		t.Fatalf("prompt of %d characters and %d lines", n, strings.Count(text, "\n")+1)
	}
	budget.Prompt(t)
	if err := m.SendPrompt(ctx, rec.ID(), session.Prompt{Text: text, Origin: provenance.Device("test", "test"), MessageID: "M1"}); err != nil {
		t.Fatal(err)
	}
	next("the end of the turn", func(ev session.Event) bool {
		patch, ok := ev.Frame.(*koewire.SessionPatch)
		return ok && patch.Changes.Activity != nil && *patch.Changes.Activity == koewire.SessionActivityIdle
	})

	hookMu.Lock()
	defer hookMu.Unlock()
	if hookPrompt != text {
		t.Errorf("UserPromptSubmit prompt differs: %d characters, want %d", utf8.RuneCountInString(hookPrompt), 3000)
	}
	rec, _ = m.Store().Session(rec.ID())
	path := claudecode.TranscriptPath(home, project, rec.AgentSessionID)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("transcript: %v", err)
	}
	if strings.Contains(string(data), "pasted_content") {
		t.Errorf("transcript has a <pasted_content> wrapper")
	}
	// Every user entry of the transcript whose text has the prompt's lines.
	var whole, partial int
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var line struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "user" {
			continue
		}
		for _, s := range contentTexts(line.Message.Content) {
			switch {
			case s == text:
				whole++
			case strings.Contains(s, "Línea 001"):
				partial++
				t.Logf("partial or altered prompt (%d characters): %.200q", utf8.RuneCountInString(s), s)
			}
		}
	}
	if whole != 1 || partial != 0 {
		t.Errorf("transcript has the prompt whole %d times and altered %d times; want 1 and 0", whole, partial)
	}
	t.Logf("3000-character prompt of %d lines: once in %s", strings.Count(text, "\n")+1, path)
}

// contentTexts are the texts of a transcript message's content: a string,
// or the text blocks of an array.
func contentTexts(raw json.RawMessage) []string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	var out []string
	for _, b := range blocks {
		if b.Type == "text" {
			out = append(out, b.Text)
		}
	}
	return out
}
