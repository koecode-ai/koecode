// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	koewiretexts "koecode.ai/engine/internal/wire/koewire/texts"
)

// TestThreadNotFoundRecorded: the real server's answer to thread/resume of
// a thread it does not have (recording steer_interrupt_reopen) is the one
// threadNotFound reads as not found. A Codex that changes the answer fails
// here, not in the users' reopens. The same code with another message,
// and another code, are not.
func TestThreadNotFoundRecorded(t *testing.T) {
	rec, err := recordings.Load("steer_interrupt_reopen")
	if err != nil {
		t.Fatal(err)
	}
	var found []error
	for _, st := range rec.Steps {
		if recordings.Decode(st.Client).Method != "thread/resume" {
			continue
		}
		for _, raw := range st.Server {
			if m := recordings.Decode(raw); m.IsResponse() && len(m.Error) > 0 {
				var e jsonrpc.Error
				if err := json.Unmarshal(m.Error, &e); err != nil {
					t.Fatal(err)
				}
				found = append(found, &e)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("the recording has %d refused thread/resume, want 1", len(found))
	}
	if !threadNotFound(found[0]) {
		t.Fatalf("the recorded answer %v is not read as not found", found[0])
	}
	for _, other := range []error{
		&jsonrpc.Error{Code: codeInvalidRequest, Message: script.ResumeRefusedMessage},
		&jsonrpc.Error{Code: -32603, Message: noRolloutFound + " x"},
		errors.New(noRolloutFound),
	} {
		if threadNotFound(other) {
			t.Errorf("%v read as not found", other)
		}
	}
}

// A saved thread the server does not have («no rollout found»): the
// session starts a new thread (thread/start, source startup) and says so
// in a status line, instead of failing its start.
func TestResumeUnknownThread(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{AgentSessionID: "no-such-thread"})
	thread := providertest.CheckConversationUnknown(t, s, "Codex", "no-such-thread")
	if s.AgentSessionID() != thread {
		t.Fatalf("the session follows %s, want %s", s.AgentSessionID(), thread)
	}
	methods := script.Methods(t, r.log)
	if !slices.Contains(methods, "thread/resume") || !slices.Contains(methods, "thread/start") {
		t.Fatalf("methods %v", methods)
	}
}

// Any other refusal of thread/resume, the same -32600 with another
// message included, fails the start with that error, not as an unknown
// thread, and starts no thread in its place.
func TestResumeRefused(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeResumeRefused)
	_, err := r.open("s1", provider.SessionConfig{AgentSessionID: "some-thread"})
	var se *StartError
	if !errors.As(err, &se) || se.Message.Code != koewiretexts.CodeAgentStartFailed || !strings.Contains(se.Message.Text, script.ResumeRefusedMessage) {
		t.Fatalf("err %v", err)
	}
	if slices.Contains(script.Methods(t, r.log), "thread/start") {
		t.Fatal("a new thread was started in its place")
	}
}

// A session opened only to read the history of a thread the server does
// not have creates nothing.
func TestHistoryOnlyUnknownThread(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{AgentSessionID: "no-such-thread", HistoryOnly: true})
	if _, err := s.History(t.Context()); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	for _, m := range script.Methods(t, r.log) {
		if m == "thread/start" || m == "thread/resume" {
			t.Fatalf("sent %s", m)
		}
	}
}
