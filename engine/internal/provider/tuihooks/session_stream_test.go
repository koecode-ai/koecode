// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	koewiretexts "koecode.ai/engine/internal/wire/koewire/texts"
)

// streamExtension records what the session's stream gives, and ends the
// session on a lost one, as an agent's provider does.
type streamExtension struct {
	NoExtension
	s *Session

	mu    sync.Mutex
	got   []string
	ended chan StreamEnd
}

func (e *streamExtension) record(what string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.got = append(e.got, what)
}

func (e *streamExtension) StreamStarted(st StreamStart) { e.record("start " + st.SessionID) }
func (e *streamExtension) StreamLine(l StreamLine)      { e.record("line " + l.Type) }
func (e *streamExtension) StreamEnded(end StreamEnd, _ error) {
	e.record("end " + end.String())
	if end == StreamLost {
		e.s.Disconnected(provider.Event{Kind: provider.EvFailed, Error: koewiretexts.AgentServerDisconnected("test-agent")})
	}
	e.ended <- end
}

// streamRig is a started session of an agent with a stream, and the
// agent's end of it.
func streamRig(t *testing.T) (*inputFileRig, *streamExtension) {
	t.Helper()
	p := inputFileProfile()
	p.Files.Stream = "events.jsonl"
	ext := &streamExtension{ended: make(chan StreamEnd, 1)}
	r := &inputFileRig{}
	p.Launch = func(in LaunchInput) (term.Spec, error) {
		r.in = in
		return term.Spec{Path: "agent"}, nil
	}
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}
	r.s = NewSession(p, cfg, SessionOptions{Extension: ext})
	ext.s = r.s
	hooks := func(string) ([]byte, error) { return []byte(`{}`), nil }
	if err := r.s.Start(startTestServer(t), "a", nil, hooks, LaunchInput{New: "a"}); err != nil {
		t.Fatal(err)
	}
	r.folder = p.Hooks.Folder(cfg.StateDir, cfg.SessionID)
	r.evs = drain(r.s)
	return r, ext
}

// agentWrites opens the stream as the agent does (openAsAgent) and writes
// lines to it.
func agentWrites(t *testing.T, path string, lines ...string) *os.File {
	t.Helper()
	f := openAsAgent(t, path)
	for _, l := range lines {
		if _, err := f.WriteString(l + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

const (
	streamStartLine = `{"type":"system","subtype":"session_start","session_id":"a","data":{"session_id":"a","protocol_version":1}}`
	streamUserLine  = `{"type":"user","session_id":"a","message":{"role":"user","content":"hola"}}`
	streamEndLine   = `{"type":"system","subtype":"session_end","session_id":"a"}`
)

func waitEnd(t *testing.T, ext *streamExtension) StreamEnd {
	t.Helper()
	select {
	case end := <-ext.ended:
		return end
	case <-time.After(5 * time.Second):
		t.Fatal("the stream's end was not handed to the extension")
	}
	return 0
}

// A profile with a stream has the session make its pipe for the session's
// folder before the launch, which is told it (checkStreamFile), and read it
// on its own goroutine: the start, every line and the end go to the
// extension, in order. A stream that ends at its session_end ends nothing
// else.
func TestSessionStream(t *testing.T) {
	r, ext := streamRig(t)
	checkStreamFile(t, r.in.StreamFile, filepath.Join(r.folder, "events.jsonl"))
	f := agentWrites(t, r.in.StreamFile, streamStartLine, streamUserLine, `not json`, streamEndLine)
	if end := waitEnd(t, ext); end != StreamEnded {
		t.Fatalf("end %v", end)
	}
	_ = f.Close()
	ext.mu.Lock()
	got := slices.Clone(ext.got)
	ext.mu.Unlock()
	if want := []string{"start a", "line user", "end ended"}; !slices.Equal(got, want) {
		t.Fatalf("the extension was told %q, want %q", got, want)
	}
	select {
	case <-r.s.Done():
		t.Fatal("a stream that ended cleanly ended the session")
	default:
	}
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.folder); !os.IsNotExist(err) {
		t.Errorf("the session's folder is still there: %v", err)
	}
}

// A stream that ends without its session_end while the agent runs is
// lost: the extension ends the session with agent_server_disconnected
// (Disconnected), which closes the open requests, ends the running turn
// after the error and closes Done.
func TestSessionStreamLost(t *testing.T) {
	r, ext := streamRig(t)
	s := r.s
	f := agentWrites(t, r.in.StreamFile, streamStartLine)
	if err := s.SendPrompt(t.Context(), provider.Prompt{Text: "hola"}); err != nil {
		t.Fatal(err)
	}
	s.OnHook(HookEvent{HookEventName: "UserPromptSubmit", SessionID: "a", Prompt: "hola", PromptID: "p1"})
	r.open("call_1", "r1")
	_ = f.Close()
	if end := waitEnd(t, ext); end != StreamLost {
		t.Fatalf("end %v", end)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed after the stream was lost")
	}
	if s.Gate.Running() {
		t.Error("the turn still runs")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	var tail []string
	for _, e := range <-r.evs {
		switch e.Kind {
		case provider.EvPermissionResolved:
			tail = append(tail, "resolved "+e.ToolUseID)
		case provider.EvFailed:
			tail = append(tail, "failed "+e.Error.Code)
		case provider.EvProcessingFinished:
			tail = append(tail, "finished")
		}
	}
	if want := []string{"resolved call_1", "failed " + koewiretexts.CodeAgentServerDisconnected, "finished"}; !slices.Equal(tail, want) {
		t.Fatalf("events %q, want %q", tail, want)
	}
}

// Closing the session before the agent wrote ends the stream's read, and
// the extension is told nothing of it.
func TestSessionStreamClosed(t *testing.T) {
	r, ext := streamRig(t)
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case end := <-ext.ended:
		t.Fatalf("the extension was told %v after Close", end)
	case <-time.After(200 * time.Millisecond):
	}
}

// A profile with a stream needs an extension that reads it.
func TestSessionStreamNeedsAReader(t *testing.T) {
	p := inputFileProfile()
	p.Files.Stream = "events.jsonl"
	p.Launch = func(LaunchInput) (term.Spec, error) { return term.Spec{Path: "agent"}, nil }
	cfg := provider.SessionConfig{SessionID: "S", StateDir: t.TempDir()}
	s := NewSession(p, cfg, SessionOptions{Extension: struct{ Extension }{NoExtension{}}})
	if err := s.Start(startTestServer(t), "a", nil, func(string) ([]byte, error) { return []byte(`{}`), nil }, LaunchInput{New: "a"}); err == nil {
		t.Fatal("a stream with no reader started")
	}
	if _, err := os.Stat(p.Hooks.Folder(cfg.StateDir, "S")); !os.IsNotExist(err) {
		t.Errorf("the session's folder is there: %v", err)
	}
}
