// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil/hooktest"
)

// inTurnProfile is a profile with no agent's values but the limit of an
// in-turn message, 10,000 characters.
func inTurnProfile() *tuihooks.Profile { return &tuihooks.Profile{InTurnLimit: 10000} }

// inTurnRig is a session on a real hook server with the engine's
// provenance, whose events are collected.
type inTurnRig struct {
	s     *tuihooks.Session
	reg   *provenance.Registry
	url   string
	evs   chan provider.Event
	admit func() error
}

func newInTurnRig(t *testing.T) *inTurnRig {
	t.Helper()
	srv := hooktest.StartServer(t)
	reg := provenance.New(0)
	host := &provenance.Host{Registry: reg}
	s := tuihooks.NewSession(inTurnProfile(), provider.SessionConfig{SessionID: "S1"}, tuihooks.SessionOptions{})
	s.Host = host
	route, err := srv.Register(s.Profile.Route(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Host: host, InTurn: s.TakeInTurn}))
	if err != nil {
		t.Fatal(err)
	}
	r := &inTurnRig{s: s, reg: reg, url: route.URL(), evs: make(chan provider.Event, 16), admit: func() error { return nil }}
	go func() {
		for ev := range s.Queue.Out() {
			r.evs <- ev
		}
	}()
	t.Cleanup(s.Queue.Close)
	return r
}

// send records text with origin o, as the engine does, puts it in the
// slot and waits for it in the background (SendInTurn's two steps); a
// refusal to park answers at once.
func (r *inTurnRig) send(text string, o provenance.Origin) (<-chan error, context.CancelFunc) {
	e := r.reg.Record("S1", text, provenance.Entry{Origin: o, MessageID: "m-" + string(o.Kind), Kept: true})
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan error, 1)
	w, err := r.s.ParkInTurn(provider.Prompt{Text: text, ID: e.ID, MessageID: e.MessageID}, func() error { return r.admit() })
	if err != nil {
		out <- err
		return out, cancel
	}
	go func() { out <- r.s.AwaitInTurn(ctx, w) }()
	return out, cancel
}

// postToolUse posts a PostToolUse of the main thread (agentID "") or of a
// subagent, and returns the additionalContext of its answer.
func (r *inTurnRig) postToolUse(t *testing.T, tool, agentID string) string {
	t.Helper()
	h := hooktest.Hook("PostToolUse", "A1", "tool_name", tool, "tool_use_id", "T-"+tool)
	if agentID != "" {
		h["agent_id"] = agentID
	}
	_, body := hooktest.Post(t, r.url, h)
	if len(body) == 0 {
		return ""
	}
	var ans struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(body, &ans); err != nil {
		t.Fatalf("answer %s: %v", body, err)
	}
	if ans.HookSpecificOutput.HookEventName != "PostToolUse" {
		t.Fatalf("answer %s", body)
	}
	return ans.HookSpecificOutput.AdditionalContext
}

func waitErr(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("SendInTurn did not answer")
	}
	return nil
}

// Another session's message waits for the main thread's next PostToolUse
// and goes in its answer's additionalContext, with its sender's note; a
// subagent's PostToolUse never takes it. Taken, it is reported
// (EvPromptAbsorbed, with its message id) and SendInTurn answers nil.
func TestInTurnGoesWithTheMainThreadsPostToolUse(t *testing.T) {
	r := newInTurnRig(t)
	text := provenance.SessionMarked("API", "¿tienes el esquema?")
	done, cancel := r.send(text, provenance.Session("s-api", "API"))
	defer cancel()
	if ctx := r.postToolUse(t, "Read", "sub-1"); ctx != "" {
		t.Fatalf("a subagent's hook took it: %q", ctx)
	}
	ctx := r.postToolUse(t, "Bash", "")
	if !strings.HasPrefix(ctx, text+"\n\n") || !strings.Contains(ctx, "not from the user") || !strings.Contains(ctx, "«API»") {
		t.Fatalf("context %q", ctx)
	}
	if err := waitErr(t, done); err != nil {
		t.Fatal(err)
	}
	ev := <-r.evs
	if ev.Kind != provider.EvPromptAbsorbed || ev.MessageID != "m-session" {
		t.Fatalf("event %+v", ev)
	}
	if r.reg.Len("S1") != 0 {
		t.Fatal("its provenance was not taken")
	}
	if ctx := r.postToolUse(t, "Bash", ""); ctx != "" {
		t.Fatalf("taken twice: %q", ctx)
	}
}

// Koe's message goes as the user's word: its text alone, with no note.
func TestInTurnKoeHasNoNote(t *testing.T) {
	r := newInTurnRig(t)
	done, cancel := r.send("para y revisa los tests", provenance.Koe("log-1"))
	defer cancel()
	if ctx := r.postToolUse(t, "Edit", ""); ctx != "para y revisa los tests" {
		t.Fatalf("context %q", ctx)
	}
	if err := waitErr(t, done); err != nil {
		t.Fatal(err)
	}
}

// The engine's admit holds it (the session waits for the user): that safe
// point passes, and the next one takes it.
func TestInTurnNotAdmittedWaitsForTheNextSafePoint(t *testing.T) {
	r := newInTurnRig(t)
	held := true
	r.admit = func() error {
		if held {
			return provider.ErrNotAdmitted
		}
		return nil
	}
	done, cancel := r.send("later", provenance.Koe("log-1"))
	defer cancel()
	if ctx := r.postToolUse(t, "Bash", ""); ctx != "" {
		t.Fatalf("taken while held: %q", ctx)
	}
	held = false
	if ctx := r.postToolUse(t, "Bash", ""); ctx != "later" {
		t.Fatalf("context %q", ctx)
	}
	if err := waitErr(t, done); err != nil {
		t.Fatal(err)
	}
}

// The measured limit: a message whose text and note exceed what the CLI
// shows inline is never sent in the turn; one of exactly the limit is.
func TestInTurnLimit(t *testing.T) {
	r := newInTurnRig(t)
	maxInTurnContext := r.s.Profile.InTurnLimit
	done, cancel := r.send(strings.Repeat("ñ", maxInTurnContext+1), provenance.Koe("log-1"))
	defer cancel()
	if err := waitErr(t, done); !errors.Is(err, provider.ErrInTurnUnfit) {
		t.Fatalf("too long: %v", err)
	}
	done, cancel2 := r.send(strings.Repeat("ñ", maxInTurnContext), provenance.Koe("log-2"))
	defer cancel2()
	if ctx := r.postToolUse(t, "Bash", ""); len([]rune(ctx)) != maxInTurnContext {
		t.Fatalf("context of %d characters", len([]rune(ctx)))
	}
	if err := waitErr(t, done); err != nil {
		t.Fatal(err)
	}
}

// The turn ends (the engine ends the wait's context) before any safe
// point: nothing was sent, and the next hook finds no message.
func TestInTurnWaitEnds(t *testing.T) {
	r := newInTurnRig(t)
	done, cancel := r.send("never", provenance.Koe("log-1"))
	cancel()
	if err := waitErr(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if ctx := r.postToolUse(t, "Bash", ""); ctx != "" {
		t.Fatalf("context after the wait ended: %q", ctx)
	}
}

// The engine's typed prompt counts as delivered only when the agent names
// it (providertest.CheckPromptNamed): the UserPromptSubmit of its text
// carries the message id the engine recorded it with; a subagent's hook
// before it names nothing.
func TestTypedPromptNamedByItsHook(t *testing.T) {
	srv := hooktest.StartServer(t)
	reg := provenance.New(0)
	host := &provenance.Host{Registry: reg}
	s := tuihooks.NewSession(inTurnProfile(), provider.SessionConfig{SessionID: "S1"}, tuihooks.SessionOptions{})
	s.Host = host
	route, err := srv.Register(s.Profile.Route(tuihooks.HookRouteConfig{SessionID: "S1", AgentSessionID: "A1", Host: host, Sink: s.OnHook}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Queue.Close)
	text := "revisa el plan"
	reg.Record("S1", text, provenance.Entry{Origin: provenance.Plan("p"), MessageID: "m-typed"})
	sub := hooktest.Hook("PostToolUse", "A1", "tool_name", "Read", "tool_use_id", "T-1")
	sub["agent_id"] = "sub-1"
	hooktest.Post(t, route.URL(), sub)
	hooktest.Post(t, route.URL(), hooktest.Hook("UserPromptSubmit", "A1", "prompt", text))
	var evs []provider.Event
	deadline := time.After(5 * time.Second)
	for !providertest.PromptNamed(evs, "m-typed") {
		select {
		case ev := <-s.Queue.Out():
			evs = append(evs, ev)
		case <-deadline:
			providertest.CheckPromptNamed(t, evs, "m-typed")
			return
		}
	}
	if providertest.PromptNamed(evs[:len(evs)-1], "m-typed") {
		t.Errorf("an event before the prompt's hook named it: %+v", evs)
	}
}
