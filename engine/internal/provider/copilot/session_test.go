// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
)

type terminal struct {
	provider.PTY
	paste, cursor bool
	output        chan<- struct{}
	bytes.Buffer
	done  chan struct{}
	wrote chan struct{}
}

func (p *terminal) Write(b []byte) error { _, err := p.Buffer.Write(b); return err }

func (p *terminal) WriteWait(_ context.Context, b []byte) error {
	err := p.Write(b)
	select {
	case p.wrote <- struct{}{}:
	default:
	}
	return err
}

func (p *terminal) PasteMode() (bool, bool)                { return p.paste, p.cursor }
func (p *terminal) NotifyOutput(ch chan<- struct{}) func() { p.output = ch; return func() {} }

func (p *terminal) Canonical() bool { return false }

func (p *terminal) Done() <-chan struct{} { return p.done }

type replay struct {
	*Session
	p *terminal
	f recording
	t *testing.T
}

func startReplay(t *testing.T, name string) *replay {
	f := fixture(t, name)
	h, err := tuihooks.ParseHookEvent(f.Hooks[0])
	if err != nil {
		t.Fatal(err)
	}
	server, err := tuihooks.StartHookServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	root := t.TempDir()
	id := h.SessionID
	if err = os.Mkdir(filepath.Join(root, id), 0700); err != nil {
		t.Fatal(err)
	}
	s, err := Start(server, nil, tuihooks.LaunchInput{New: id, Config: provider.SessionConfig{StateDir: t.TempDir(), SessionID: "test"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	s.Keyboard.Typing.SubmitDelay = 0
	p := &terminal{paste: true, cursor: true, done: make(chan struct{}), wrote: make(chan struct{}, 1)}
	s.Attach(p)
	t.Cleanup(func() {
		select {
		case <-p.done:
		default:
			close(p.done)
		}
		s.Close()
		for range s.Events() {
		}
	})
	return &replay{s, p, f, t}
}

func (r *replay) report(i int) {
	p, ok := term.ParseProgramStatus(r.f.Reports[i])
	if !ok {
		r.t.Fatal(i)
	}
	r.OnProgramStatus(p)
}

func (r *replay) hook(i int) {
	b := r.f.Hooks[i]
	url := r.Route.URL()
	if bytes.Contains(b, []byte(`"route"`)) {
		url += "/SubagentStart"
	}
	req, err := http.NewRequestWithContext(r.t.Context(), http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Close = true
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		r.t.Fatal(res.Status, i)
	}
}

func (r *replay) lines(before bool) {
	f, err := os.OpenFile(r.log.Path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	first := true
	for _, b := range r.f.Logs[r.AgentSessionID()] {
		if first == before {
			if err := json.NewEncoder(f).Encode(b); err != nil {
				r.t.Fatal(err)
			}
		}
		if bytes.Contains(b, []byte("permission.requested")) {
			first = false
		}
	}
	r.log.Flush()
}

func (r *replay) next(kind provider.EventKind) provider.Event {
	r.t.Helper()
	select {
	case e := <-r.Events():
		if e.Kind != kind {
			r.t.Fatalf("got %d want %d", e.Kind, kind)
		}
		return e
	case <-time.After(time.Second):
		r.t.Fatalf("missing %d", kind)
	}
	return provider.Event{}
}

func TestCopilotKeys(t *testing.T) {
	for _, name := range []string{"allow", "deny", "allowed", "cancel", "error", "steer"} {
		t.Run(name, func(t *testing.T) {
			r := startReplay(t, name)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if !errors.Is(r.WaitStarted(ctx), context.Canceled) {
				t.Fatal("ready too soon")
			}
			ctx = context.Background()
			r.report(0)
			r.next(provider.EvStarted)
			if err := r.SendPrompt(ctx, provider.Prompt{Text: "hello\nworld"}); err != nil {
				t.Fatal(err)
			}
			if r.p.String() != "\x1b[200~hello\nworld\x1b[201~\r" {
				t.Fatal(r.p.Bytes())
			}
			r.p.Reset()
			r.hook(1)
			r.hook(0)
			r.next(provider.EvProcessingStarted)
			r.next(provider.EvPromptSubmitted)
			r.report(1)
			if name != "error" {
				r.hook(2)
				if e := r.next(provider.EvToolStarted); e.ToolUseID != "call_1" {
					t.Fatal(e)
				}
			}
			if name == "cancel" {
				for range 2 {
					if err := r.Cancel(ctx); err != nil {
						t.Fatal(err)
					}
				}
				if r.p.String() != "\x03" {
					t.Fatal(r.p.Bytes())
				}
			}
			r.lines(true)
			switch name {
			case "error":
				if r.next(provider.EvProcessingFinished).Failure == "" {
					t.Fatal(name)
				}
			case "cancel":
				r.next(provider.EvUsage)
				r.next(provider.EvUsage)
				r.next(provider.EvTurnInterrupted)
			case "steer":
				r.hook(3)
				r.hook(4)
				r.hook(5)
			case "allowed":
				r.hook(3)
				r.hook(4)
				if !r.Gate.InTurn() {
					t.Fatal("normal turn closed before done")
				}
			default:
				r.report(2)
				a := provider.PermissionAnswer{ToolUseID: "call_1", Granted: name == "allow"}
				select {
				case <-r.p.wrote:
				default:
				}
				done := make(chan error, 1)
				go func() { done <- r.AnswerPermission(ctx, a) }()
				select {
				case <-r.p.wrote:
				case <-time.After(time.Second):
					t.Fatal("permission key not sent")
				}
				if err := r.AnswerPermission(ctx, a); !errors.Is(err, provider.ErrNotPending) {
					t.Fatal(err)
				}
				if _, _, err := r.Requests.Answering("call_1"); err != nil {
					t.Fatal("closed on key")
				}
				r.lines(false)
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				key := "1"
				if name == "deny" {
					key = "\x1b"
				} else {
					r.hook(4)
					r.hook(5)
				}
				if r.p.String() != key {
					t.Fatal(r.p.Bytes())
				}
			}
			if name == "cancel" || name == "error" {
				return
			}
			if name != "steer" && name != "deny" {
				r.report(len(r.f.Reports) - 1)
			}
			counts := map[provider.EventKind]int{}
			for {
				select {
				case e := <-r.Events():
					counts[e.Kind]++
					if e.Kind == provider.EvPermissionResolved && ((e.Resolution == provider.PermissionGranted) != (name == "allow")) {
						t.Fatal(e.Resolution)
					}
					if e.Kind == provider.EvProcessingFinished || name == "deny" && e.Kind == provider.EvPermissionResolved {
						if name == "deny" && counts[provider.EvTurnInterrupted] != 1 || name == "allowed" && counts[provider.EvPermissionRequested] != 0 || name == "steer" && counts[provider.EvPromptAbsorbed] != 1 || name != "deny" && counts[provider.EvResponse] == 0 {
							t.Fatal(counts)
						}
						return
					}
				case <-time.After(time.Second):
					t.Fatal(counts)
				}
			}
		})
	}
}

func TestCopilotFocus(t *testing.T) {
	for _, name := range []string{"switch", "subagent", "clear", "resume", "sidebar", "draft", "compact"} {
		t.Run(name, func(t *testing.T) {
			r := startReplay(t, name)
			r.report(0)
			for i, b := range r.f.Hooks {
				var h tuihooks.HookEvent
				json.Unmarshal(b, &h)
				if h.HookEventName == "Notification" {
					continue
				}
				r.hook(i)
				if h.HookEventName == "UserPromptSubmit" && h.AgentID == "" && r.AgentSessionID() != h.SessionID {
					t.Fatal(i)
				}
				if h.HookEventName == "Stop" && h.AgentID == "" {
					r.OnProgramStatus(term.ProgramStatus{App: "copilot", State: term.StatusDone})
				}
				if h.HookEventName == "Stop" && r.Gate.InTurn() != (h.AgentID != "") {
					t.Fatal(i)
				}
				if name == "clear" && i == 3 {
					ctx, cancel := context.WithCancel(context.Background())
					cancel()
					if err := r.SendPrompt(ctx, provider.Prompt{Text: "too soon"}); !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
					r.report(3)
				}
			}
		})
	}
}

func TestCopilotFallback(t *testing.T) {
	r := startReplay(t, "allow")
	close(r.p.done)
	var fb *provider.FallbackError
	if !errors.As(r.WaitStarted(t.Context()), &fb) {
		t.Fatal("missing OSC must fall back")
	}
	dir := t.TempDir()
	env := []string{"COPILOT_HOME=" + dir}
	cfg := provider.SessionConfig{Cwd: dir}
	check := func() (string, error) {
		return preflight(cfg, env, func() bool { return true }, func(path string) bool {
			rel, err := filepath.Rel(dir, path)
			return err != nil || !filepath.IsLocal(rel) || hooksAllowed(path)
		})
	}
	if _, err := check(); !errors.Is(err, provider.ErrFolderUntrusted) {
		t.Fatal("no grant")
	}
	grants := 0
	cfg.GrantTerminalTrust = func(got string) error {
		grants++
		if got != dir {
			return provider.ErrFolderUntrusted
		}
		return nil
	}
	defer func() {
		if grants != 1 {
			t.Errorf("grants %d", grants)
		}
	}()
	if _, err := check(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ path, key string }{{".github/copilot/settings.json", "disableAllHooks"}, {"managed-settings.json", "allowManagedHooksOnly"}} {
		path := filepath.Join(dir, test.path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"`+test.key+`":true}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := check(); err == nil {
			t.Fatal(test.key)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCopilotResponseModel(t *testing.T) {
	r := startReplay(t, "allowed")
	for _, test := range []struct{ line, model string }{
		{`{"type":"session.auto_mode_resolved","data":{"chosenModel":"x"}}`, ""},
		{`{"type":"assistant.message","data":{"content":"yes"}}`, "x"},
		{`{"type":"assistant.message","data":{"content":"yes","model":"y"}}`, "y"},
		{`{"type":"user.message"}`, ""},
		{`{"type":"assistant.message","data":{"content":"yes"}}`, ""},
	} {
		rec := parseRecord([]byte(test.line), time.Time{})[0]
		r.mu.Lock()
		r.reduce(rec)
		r.mu.Unlock()
		if rec.Data.Model != "" || rec.Data.ChosenModel != "" {
			r.next(provider.EvUsage)
		}
		if rec.Type == "assistant.message" && r.next(provider.EvResponse).Model != test.model {
			t.Fatal(test)
		}
	}
}

func TestCopilotStatusCause(t *testing.T) {
	r := startReplay(t, "error")
	r.hook(1)
	r.next(provider.EvProcessingStarted)
	r.next(provider.EvPromptSubmitted)
	if err := os.WriteFile(r.log.Path(), []byte(`{"type":"session.error","data":{"statusCode":429}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r.log.Flush()
	if e := r.next(provider.EvProcessingFinished); e.External != provider.ExternalUsageLimit || e.Failure == "" {
		t.Fatal(e)
	}
}

func TestCopilotPermissionBoundary(t *testing.T) {
	for _, complete := range []bool{false, true} {
		r := startReplay(t, "interrupt")
		r.report(0)
		r.hook(1)
		r.hook(0)
		r.report(1)
		r.hook(2)
		r.lines(true)
		r.report(2)
		f, err := os.OpenFile(r.log.Path(), os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range r.f.Logs[r.AgentSessionID()] {
			var rec record
			if err = json.Unmarshal(line, &rec); err != nil {
				t.Fatal(err)
			}
			if complete && rec.Type == "permission.completed" || !complete && rec.Type == "abort" {
				if err = json.NewEncoder(f).Encode(line); err != nil {
					t.Fatal(err)
				}
			}
		}
		f.Close()
		if complete {
			if _, err = r.pressPermission(t.Context(), provider.PermissionAnswer{ToolUseID: "call_1"}); !errors.Is(err, provider.ErrNotPending) || r.p.Len() != 0 {
				t.Fatal(err)
			}
		} else {
			r.report(4)
			if len(r.pending) != 0 || r.Requests.Prompting() {
				t.Fatal("permission survived abort and idle")
			}
		}
	}
}

func TestCopilotPasteSignals(t *testing.T) {
	r := startReplay(t, "allowed")
	r.p.paste = false
	r.report(0)
	if r.announced {
		t.Fatal("idle without paste mode")
	}
	r.p.paste = true
	r.p.cursor = false
	r.report(0)
	if r.announced {
		t.Fatal("editor still hidden")
	}
	r.p.cursor = true
	r.p.output <- struct{}{}
	r.next(provider.EvStarted)
	for range 2 {
		if err := r.SendPrompt(t.Context(), provider.Prompt{Text: "test"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCopilotClientInput(t *testing.T) {
	r := startReplay(t, "allowed")
	r.report(0)
	if err := r.Keyboard.ClientTyped([]byte("draft"), r.p.Write); err != nil {
		t.Fatal(err)
	}
	if err := r.SendPrompt(t.Context(), provider.Prompt{Text: "test", NewTurn: true}); !errors.Is(err, provider.ErrInputInUse) {
		t.Fatal(err)
	}
	r.hook(1)
	if r.Keyboard.ClientInput() {
		t.Fatal("accepted draft still blocks paste")
	}
}

func TestCopilotSteerLateEnd(t *testing.T) {
	r := startReplay(t, "steer")
	r.report(0)
	r.hook(0)
	r.hook(1)
	r.report(1)
	r.hook(2)
	id := r.AgentSessionID()
	lines := r.f.Logs[id]
	last := len(lines) - 1
	r.f.Logs[id] = lines[:last]
	r.lines(true)
	r.hook(3)
	r.hook(4)
	r.hook(5)
	if !r.Gate.InTurn() {
		t.Fatal("intermediate tool turn_end closed the turn")
	}
	r.f.Logs[id] = lines[last:]
	r.lines(true)
	if r.Gate.InTurn() {
		t.Fatal("missing finish after steering")
	}
	if err := r.SendPrompt(t.Context(), provider.Prompt{Text: "next"}); err != nil {
		t.Fatal(err)
	}
}

type observedEditor struct {
	*terminal
	checked chan struct{}
}

func (p observedEditor) PasteMode() (bool, bool) {
	paste, cursor := p.terminal.PasteMode()
	select {
	case p.checked <- struct{}{}:
	default:
	}
	return paste, cursor
}

func TestCopilotCursorAfterDone(t *testing.T) {
	r := startReplay(t, "allowed")
	r.report(0)
	r.hook(1)
	r.report(1)
	r.hook(4)
	r.p.cursor = false
	r.report(2)
	checked := make(chan struct{}, 1)
	r.mu.Lock()
	r.editor.Terminal = observedEditor{r.p, checked}
	r.mu.Unlock()
	result := make(chan error, 1)
	go func() { result <- r.SendPrompt(t.Context(), provider.Prompt{Text: "next"}) }()
	select {
	case <-checked:
	case err := <-result:
		t.Fatal(err)
	}
	r.mu.Lock()
	r.p.cursor = true
	r.mu.Unlock()
	r.p.output <- struct{}{}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cursor did not release prompt")
	}
}

func TestCopilotSteerThenSubagent(t *testing.T) {
	r := startReplay(t, "steer")
	r.report(0)
	r.hook(0)
	r.hook(1)
	r.report(1)
	r.hook(2)
	id := r.AgentSessionID()
	steer := r.f.Logs[id]
	// Replay through the steering message, then the delegated tool round
	// including the child's idle user.message and the next root turn_start.
	r.f.Logs[id] = steer[:10]
	r.lines(true)
	r.hook(3)
	r.hook(4)
	for _, lines := range fixture(t, "subagent").Logs {
		r.f.Logs[id] = lines[3:18]
		r.lines(true)
	}
	r.hook(5)
	if !r.Gate.InTurn() {
		t.Fatal("closed before the final root reply")
	}
	r.f.Logs[id] = steer[10:]
	r.lines(true)
	if r.Gate.InTurn() {
		t.Fatal("delegation lost steering completion")
	}
}

func TestCopilotConfirmationEndsWithConversation(t *testing.T) {
	for _, name := range []string{"SessionEnd", "UserPromptSubmit"} {
		t.Run(name, func(t *testing.T) {
			r := startReplay(t, "allow")
			r.report(0)
			r.hook(1)
			r.hook(0)
			r.report(1)
			r.hook(2)
			r.lines(true)
			r.report(2)
			ch, err := r.pressPermission(t.Context(), provider.PermissionAnswer{ToolUseID: "call_1", Granted: true})
			if err != nil {
				t.Fatal(err)
			}
			id := r.AgentSessionID()
			if name == "UserPromptSubmit" {
				id = "10000000-0000-4000-8000-000000000033"
			}
			r.ReceiveHook(tuihooks.HookEvent{HookEventName: name, SessionID: id, Prompt: "new"})
			select {
			case _, ok := <-ch:
				if ok {
					t.Fatal("confirmation without execution")
				}
			default:
				t.Fatal("confirmation survived conversation")
			}
		})
	}
}
