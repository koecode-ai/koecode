// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package scriptedmodel is a model for the real agent CLIs scripted by
// markers in the prompt: the recordings and the providers' tests against
// the real binaries run the same tools, permissions and subagents every
// time, with no model account and no network.
//
// A Model speaks one wire format (Wire: ChatCompletions for OpenCode,
// Responses for Codex, Messages for Claude Code) and answers with a
// Script: the markers every agent shares ([fail], [slow], [child],
// [text]) and the agent's own, each answered with a text or tool calls in
// that agent's tools. The agents' packages (fakeopencode/scriptedmodel,
// fakecodex/scriptedmodel, fakeclaude/scriptedmodel) hold their scripts
// and their config.
package scriptedmodel

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Answer is what the model answers one request: an HTTP 400 (Fail), tool
// calls in one message (Calls: the agent runs them in parallel), or a text
// streamed in Chunks, Pause apart.
type Answer struct {
	Fail   bool
	Calls  []Call
	Chunks []string
	Pause  time.Duration
}

// Call is one function call of an answer; Namespace is the tool's
// namespace (Codex's multi_agent_v1), empty for top-level tools.
type Call struct {
	Namespace string
	Name      string
	Args      map[string]any
}

// Text is an answer of chunks, all at once.
func Text(chunks ...string) Answer { return Answer{Chunks: chunks} }

// Calls is an answer of calls.
func Calls(calls ...Call) Answer { return Answer{Calls: calls} }

// Marker is one marker of a script and its answer, given the prompt;
// Then are the answers after each round of the tools' outputs that
// follows (Steps).
type Marker struct {
	Marker string
	Answer func(prompt string) Answer
	Then   []Answer
}

// Steps is a marker answered in rounds: first, then each of then after
// the outputs of the tools the round before called, then "Done.". A
// marker of calls one after another, each the agent runs (and asks
// about) when the one before ended.
func Steps(marker string, first Answer, then ...Answer) Marker {
	return Marker{Marker: marker, Answer: func(string) Answer { return first }, Then: then}
}

// Fixed is a marker whose answer does not depend on the prompt.
func Fixed(marker string, a Answer) Marker {
	return Marker{Marker: marker, Answer: func(string) Answer { return a }}
}

// Run is the marker `[run <command>]`: the rest of the line is the command,
// run with the call exec makes.
func Run(exec func(cmd string) Call) Marker { return RunAs("[run ", exec) }

// RunAs is a marker like Run with its own opening, such as "[escalated ".
func RunAs(marker string, exec func(cmd string) Call) Marker {
	return Marker{Marker: marker, Answer: func(prompt string) Answer {
		cmd := prompt[strings.Index(prompt, marker)+len(marker):]
		cmd = strings.TrimSuffix(strings.SplitN(cmd, "\n", 2)[0], "]")
		return Calls(exec(cmd))
	}}
}

// Script is how a model answers. A request with no tools, or whose only
// tool is TitleTool, gets Title when it is set (OpenCode's and Grok's
// title requests); one whose last message is not the user's (a tool's
// output) gets the next answer of the Steps marker of the turn's prompt,
// or "Done."; a user's prompt gets the answer of the first marker it
// contains: [fail], [slow], then Markers in order, then [child] and
// [text]; else Default.
type Script struct {
	Title     string
	TitleTool string
	Markers   []Marker
	Default   string
}

// Shared answers of every agent's script.
var (
	// failBody is [fail]'s HTTP 400, in the shape of OpenAI's errors and
	// of Anthropic's (its top-level type).
	failBody = `{"type":"error","error":{"message":"The scripted model refuses this prompt.","type":"invalid_request_error","code":"scripted_failure"}}`
	child    = Text("Hi from ", "the subagent.")
	text     = Answer{Chunks: []string{"Hello from ", "the scripted ", "model. This answer ", "streams in pieces."}, Pause: 20 * time.Millisecond}
)

// TextReply is the whole text of the answer to [text]: two sentences,
// streamed in four chunks.
func TextReply() string { return strings.Join(text.Chunks, "") }

func slow() Answer {
	var chunks []string
	for i := 1; i <= 40; i++ {
		chunks = append(chunks, fmt.Sprintf("Line %d of a long answer.\n", i))
	}
	return Answer{Chunks: chunks, Pause: 300 * time.Millisecond}
}

func (s Script) answer(req request) Answer {
	switch {
	case s.Title != "" && req.toolsKnown && (len(req.tools) == 0 || s.TitleTool != "" && slices.Equal(req.tools, []string{s.TitleTool})):
		return Text(s.Title)
	case !req.user:
		for _, m := range s.Markers {
			if strings.Contains(req.prompt, m.Marker) {
				if req.round <= len(m.Then) && req.round > 0 {
					return m.Then[req.round-1]
				}
				break
			}
		}
		return Text("Done.")
	}
	markers := append([]Marker{
		Fixed("[fail]", Answer{Fail: true}),
		{Marker: "[slow]", Answer: func(string) Answer { return slow() }},
	}, s.Markers...)
	markers = append(markers, Fixed("[child]", child), Fixed("[text]", text))
	// After an interrupt Codex can send consecutive user messages with
	// no assistant item between them. Prefer the latest message, falling
	// back to the joined prompt for agents that append a reminder.
	for _, prompt := range []string{req.text, req.prompt} {
		for _, m := range markers {
			if strings.Contains(prompt, m.Marker) {
				return m.Answer(prompt)
			}
		}
	}
	return Text(s.Default)
}

// request is what the model reads of one request.
type request struct {
	// user: the last message is the user's prompt; text is the last
	// message's text.
	user bool
	text string
	// prompt is the turn's prompt, the last user's prompt of the
	// conversation, and round the number of rounds of the tools' outputs
	// after it.
	prompt string
	round  int
	// tools are the tools the request offers, when its format lists them
	// (toolsKnown).
	tools      []string
	toolsKnown bool
	// log is the request's line in Log, given its number.
	log func(call int) string
	// stream: the answer is asked for as a stream (GenerateContent's
	// streamGenerateContent; the other wires always stream).
	stream bool
}

// part is what a request's message is to the script: the user's prompt
// (its text), a tool's output, or anything else.
type part int

const (
	partOther part = iota
	partPrompt
	partOutput
)

// turnOf reads a request's conversation, its messages' parts in order
// with their texts: its last prompt (the user's messages in a row that
// hold the last one, joined: an agent may add a reminder of its own after
// the user's text) and the rounds of the tools' outputs after it (each
// run of outputs in a row is one).
func turnOf(parts []part, texts []string) (prompt string, round int) {
	last := -1
	for i, p := range parts {
		if p == partPrompt {
			last = i
		}
	}
	if last < 0 {
		return "", 0
	}
	first := last
	for first > 0 && parts[first-1] == partPrompt {
		first--
	}
	for i := last + 1; i < len(parts); i++ {
		if parts[i] == partOutput && parts[i-1] != partOutput {
			round++
		}
	}
	return strings.Join(texts[first:last+1], "\n"), round
}

// Wire is a model's wire format.
type Wire interface {
	decode(w http.ResponseWriter, r *http.Request) (request, bool)
	stream(w http.ResponseWriter, req request, call int, a Answer)
}

// Model is a scripted model served on a local port.
type Model struct {
	wire   Wire
	script Script

	mu    sync.Mutex
	calls int
	log   []string
}

// New serves a model speaking wire with script until the test ends. It
// returns the base URL for the agent's config (ending in /v1).
func New(t testing.TB, wire Wire, script Script) (*Model, string) {
	m := &Model{wire: wire, script: script}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return m, srv.URL + "/v1"
}

func (m *Model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	req, ok := m.wire.decode(w, r)
	if !ok {
		return
	}
	m.mu.Lock()
	m.calls++
	call := m.calls
	m.log = append(m.log, req.log(call))
	m.mu.Unlock()
	a := m.script.answer(req)
	if a.Fail {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(failBody))
		return
	}
	m.wire.stream(w, req, call, a)
}

// Calls is the number of requests the model answered.
func (m *Model) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// Log is one line per request: its number and its last message.
func (m *Model) Log() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.log...)
}

// startStream sends an event stream's headers.
func startStream(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
}
