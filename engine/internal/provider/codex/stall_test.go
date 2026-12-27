// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// retryLine is a recorded `willRetry` error of the session's turn t1, as
// Codex 0.179.0 sends it when the model cannot be reached (its address
// refused or not resolved, measured on macOS, network_test.go): no answer,
// the network's.
const retryLine = `{"kind":"server","message":{"method":"error","params":{"error":{"message":"Reconnecting... waiting for network","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":null}},"additionalDetails":"Connection failed: error sending request","misalignment":null},"willRetry":true,"threadId":"{{thread}}","turnId":"t1"}}}`

// oldRetryLine is the same retry as Codex 0.167.2 sent it, with no
// codexErrorInfo: nothing says what it waits on, so it has no cause, as
// its notice says none.
const oldRetryLine = `{"kind":"server","message":{"method":"error","params":{"error":{"message":"Reconnecting... waiting for network","codexErrorInfo":null,"additionalDetails":null},"willRetry":true,"threadId":"{{thread}}","turnId":"t1"}}}`

// turnLines start the session's turn t1.
var turnLines = []string{
	`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
	`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
	`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
	`{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"userMessage","id":"u1","clientId":"{{clientId}}","content":[{"type":"text","text":"hi","text_elements":[]}]}}}}`,
	`{"kind":"server","message":{"method":"item/completed","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"userMessage","id":"u1","clientId":"{{clientId}}","content":[{"type":"text","text":"hi","text_elements":[]}]}}}}`,
}

// interruptLines are the turn/interrupt of t1 and its answer.
var interruptLines = []string{
	`{"kind":"client","message":{"id":10,"method":"turn/interrupt","params":{"threadId":"{{thread}}","turnId":"t1"}}}`,
	`{"kind":"server","message":{"id":10,"result":{}}}`,
}

const interruptedLine = `{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"interrupted","error":null}}}}`

func recordingOf(t *testing.T, parts ...[]string) string {
	var lines []string
	for _, p := range parts {
		lines = append(lines, p...)
	}
	return writeRecording(t, lines...)
}

// A turn whose model cannot be reached (Codex retries for ever)
// stops after ModelRetries retries: the retries, an error in the
// session's language that says so, of the retries' cause (the network's
// when Codex says no answer came; none, the agent's own, when its
// codexErrorInfo is missing), turn/interrupt,
// and the end Codex sends; nothing more after it. The turn/interrupt is a
// handler-side call, made while the retry is handled: made with any other
// context it would wait behind that retry and never return.
func TestStallRetries(t *testing.T) {
	for _, c := range []struct {
		name  string
		line  string
		retry provider.EventKind
		cause provider.ExternalCause
	}{
		{"no answer", retryLine, provider.EvRetrying, provider.ExternalNetwork},
		{"no codexErrorInfo", oldRetryLine, provider.EvNotification, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := recordingOf(t, turnLines, []string{c.line, c.line, c.line, c.line}, interruptLines, []string{interruptedLine})
			r := newRig(t, rec)
			s := r.mustOpen("s1", provider.SessionConfig{})
			providertest.NextEvent(t, s)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi"}); err != nil {
				t.Fatal(err)
			}
			evs := until(t, s, provider.EvProcessingFinished)
			want := []provider.EventKind{provider.EvProcessingStarted, provider.EvPromptSubmitted,
				c.retry, c.retry, c.retry, c.retry, provider.EvFailed, provider.EvProcessingFinished}
			if got := kinds(evs); !slices.Equal(got, want) {
				t.Fatalf("events %v, want %v", got, want)
			}
			failed := evs[6]
			if wantMsg := texts.CodexModelUnreachable("Reconnecting... waiting for network"); !reflect.DeepEqual(failed.Error, wantMsg) {
				t.Fatalf("error %+v, want %+v", failed.Error, wantMsg)
			}
			if failed.AgentSessionID != s.AgentSessionID() || failed.External != c.cause {
				t.Fatalf("error of %q, cause %q, want %q", failed.AgentSessionID, failed.External, c.cause)
			}
			if p := r.params("turn/interrupt", 0); p["turnId"] != "t1" || p["threadId"] != s.AgentSessionID() {
				t.Fatalf("turn/interrupt %v", p)
			}
			select {
			case ev := <-s.Events():
				t.Fatalf("event after the end: %+v", ev)
			case <-time.After(200 * time.Millisecond):
			}
		})
	}
}

// The app-server may buffer a long command without emitting any events.
func TestSilentTurnCompletes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newSession(provider.SessionConfig{}, nil, nil, &agentkit.PromptIDs{}, DefaultModelRetries, slog.Default())
		defer s.EndContext()
		s.follow("T", "")
		s.Notification(t.Context(), "turn/started", json.RawMessage(`{"threadId":"T","turn":{"id":"t1","status":"inProgress"}}`))
		time.Sleep(6 * time.Minute)
		s.Notification(t.Context(), "turn/completed", json.RawMessage(`{"threadId":"T","turn":{"id":"t1","status":"completed"}}`))
		got := kinds(until(t, s, provider.EvProcessingFinished))
		if !slices.Equal(got, []provider.EventKind{provider.EvProcessingStarted, provider.EvProcessingFinished}) {
			t.Fatalf("unexpected events after silence: %v", got)
		}
	})
}

// The watch itself: the model's output between retries starts the count
// again; a subagent's retries, the user's prompt and no turn in progress
// do not count.
func TestStallObserve(t *testing.T) {
	w := stall{limit: 2}
	retry := func(thread string) string {
		return `{"error":{"message":"down","codexErrorInfo":"serverOverloaded"},"willRetry":true,"threadId":"` + thread + `","turnId":"t1"}`
	}
	turn := ""
	var cause provider.ExternalCause
	obs := func(method string, raw string) string {
		var msg koewire.Text
		msg, cause = w.observe("T", turn, method, json.RawMessage(raw))
		return msg.Text
	}
	if msg := obs("error", retry("T")); msg != "" {
		t.Fatalf("a retry without a turn stops: %q", msg)
	}
	turn = "t1"
	obs("error", retry("T"))
	obs("item/agentMessage/delta", `{"threadId":"T","turnId":"t1","itemId":"a1","delta":"x"}`)
	obs("item/started", `{"threadId":"T","turnId":"t1","item":{"type":"agentMessage","id":"a2"}}`)
	obs("error", retry("T"))
	obs("error", strings.Replace(retry("T"), "t1", "previous", 1))
	obs("item/started", `{"threadId":"T","turnId":"t1","item":{"type":"userMessage","id":"u2"}}`)
	obs("error", retry("child"))
	obs("error", `{"error":{"message":"bad"},"willRetry":false,"threadId":"T","turnId":"t1"}`)
	msg := obs("error", retry("T"))
	if !strings.Contains(msg, "down") || cause != provider.ExternalService {
		t.Fatalf("the second retry in a row: %q, cause %q", msg, cause)
	}
	if msg := obs("error", retry("T")); msg != "" {
		t.Fatalf("stopped twice: %q", msg)
	}
	turn = ""
	if msg := obs("error", retry("T")); msg != "" {
		t.Fatalf("a retry after the end stops: %q", msg)
	}
}

// A Cancel before the turn's id is known stops the turn the sent prompt's
// user message names, once; not a turn typed in Codex's terminal that
// started meanwhile, nor the next turn after a turn/start that failed.
func TestCancelBeforeTheTurnIsKnown(t *testing.T) {
	m := newRecMapper()
	if _, turn, asked := m.cancel(); turn != "" || asked {
		t.Fatal("a turn with nothing sent")
	}
	m.expect("p1", "", "hi")
	if _, turn, asked := m.cancel(); turn != "" || !asked {
		t.Fatalf("turn %q (asked %v) before turn/start answered", turn, asked)
	}
	user := func(m *mapper, turn, clientID string) {
		client := ""
		if clientID != "" {
			client = `"clientId":"` + clientID + `",`
		}
		m.handle("item/started", json.RawMessage(`{"threadId":"`+m.thread+`","turnId":"`+turn+`","item":{"type":"userMessage","id":"u-`+turn+`",`+client+`"content":[{"type":"text","text":"hi","text_elements":[]}]}}`))
	}
	// A turn typed in the terminal starts before the prompt's own.
	m.handle("turn/started", json.RawMessage(`{"threadId":"`+m.thread+`","turn":{"id":"tui","items":[],"status":"inProgress"}}`))
	user(m, "tui", "")
	if stop := m.takeStop(); stop != "" {
		t.Fatalf("the terminal's turn %q is stopped", stop)
	}
	user(m, "t1", "p1")
	if stop := m.takeStop(); stop != "t1" {
		t.Fatalf("the cancelled prompt's turn is not stopped: %q", stop)
	}
	if stop := m.takeStop(); stop != "" {
		t.Fatal("stopped twice")
	}
	// A turn/start that failed leaves no cancel behind.
	m2 := newRecMapper()
	m2.expect("p2", "", "hi")
	m2.cancel()
	m2.drop("p2")
	m2.expect("p3", "", "hi")
	user(m2, "t3", "p3")
	if stop := m2.takeStop(); stop != "" {
		t.Fatal("the cancel of a failed turn/start stops the next turn")
	}
}

// The end of a turn that is not the one in progress ends nothing: the
// turn in progress goes on, and its own end ends it.
func TestEndOfAnotherTurn(t *testing.T) {
	m := newRecMapper()
	turn := func(method, id string) []provider.Event {
		return unwrap(m.handle(method, json.RawMessage(`{"threadId":"`+m.thread+`","turn":{"id":"`+id+`","items":[],"status":"completed"}}`)))
	}
	if evs := turn("turn/started", "b"); len(evs) != 1 || evs[0].Kind != provider.EvProcessingStarted {
		t.Fatalf("start %v", kinds(evs))
	}
	if evs := turn("turn/completed", "a"); len(evs) != 0 {
		t.Fatalf("a late end of another turn: %v", kinds(evs))
	}
	if _, cur := m.activeTurn(); cur != "b" || !m.inTurn() {
		t.Fatalf("turn in progress %q", cur)
	}
	if evs := turn("turn/completed", "b"); len(evs) != 1 || evs[0].Kind != provider.EvProcessingFinished {
		t.Fatalf("end %v", kinds(evs))
	}
}

// Prompts pair with turns by the clientId Codex echoes, not by order: a
// turn typed in Codex's terminal that starts while the engine's turn/start
// waits keeps its own message, and the engine's prompt comes with its own
// turn's user message.
func TestPromptPairsByClientID(t *testing.T) {
	m := newRecMapper()
	m.expect("koecode-1", "m-1", "from the app")
	user := func(turn, text, clientID string) []provider.Event {
		cid := ""
		if clientID != "" {
			cid = `"clientId":"` + clientID + `",`
		}
		return unwrap(m.handle("item/started", json.RawMessage(`{"threadId":"`+m.thread+`","turnId":"`+turn+`","item":{"type":"userMessage","id":"u-`+turn+`",`+cid+`"content":[{"type":"text","text":"`+text+`","text_elements":[]}]}}`)))
	}
	m.handle("turn/started", json.RawMessage(`{"threadId":"`+m.thread+`","turn":{"id":"tui","items":[],"status":"inProgress"}}`))
	evs := user("tui", "typed", "")
	if len(evs) != 1 || evs[0].Kind != provider.EvPromptSubmitted || evs[0].Text != "typed" || evs[0].MessageID != "" {
		t.Fatalf("the terminal's turn: %+v", evs)
	}
	if !m.inTurn() {
		t.Fatal("the engine's prompt is no longer waited for")
	}
	m.handle("turn/completed", json.RawMessage(`{"threadId":"`+m.thread+`","turn":{"id":"tui","items":[],"status":"completed"}}`))
	m.handle("turn/started", json.RawMessage(`{"threadId":"`+m.thread+`","turn":{"id":"t1","items":[],"status":"inProgress"}}`))
	evs = user("t1", "from the app", "koecode-1")
	if len(evs) != 1 || evs[0].Kind != provider.EvPromptSubmitted || evs[0].Text != "from the app" || evs[0].MessageID != "m-1" {
		t.Fatalf("the engine's turn: %+v", evs)
	}
	if evs := user("t1", "from the app", "koecode-1"); len(evs) != 0 {
		t.Fatalf("reported twice: %+v", evs)
	}
}

// unwrap is the events of ms.
func unwrap(ms []mapped) []provider.Event {
	out := make([]provider.Event, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Event)
	}
	return out
}
