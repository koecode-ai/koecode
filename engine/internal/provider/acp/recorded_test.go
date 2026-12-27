// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

// The provider against the recordings of the real Gemini CLI, GitHub
// Copilot CLI and Grok Build (fakeacp/recordings), replayed by fakeacp:
// what the engine makes of what each agent sends, scenario by scenario.

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeacp/recordings"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	asm "koecode.ai/engine/internal/testutil/fakeacp/scriptedmodel"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// recorded is a session of the fake replaying recording name, followed
// by a driver, with the rig's log of what the engine sent.
type recorded struct {
	*rig
	s *session
	d *providertest.Driver
}

func replayed(t *testing.T, agent, scenario string) recorded {
	t.Helper()
	r := newRig(t, script.Script{}, script.EnvRecording+"="+recordings.Name(agent, scenario))
	r.modeIDs = agentModeIDs(agent)
	rec, err := recordings.Load(recordings.Name(agent, scenario))
	if err != nil {
		t.Fatal(err)
	}
	s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionMode(rec.Meta.Mode)})
	d := providertest.NewDriver(t, s, r.Cwd, 10*time.Second)
	d.Next(provider.EvStarted)
	return recorded{rig: r, s: s, d: d}
}

// eachAgent runs f for every recorded agent.
func eachAgent(t *testing.T, f func(t *testing.T, agent string)) {
	for _, a := range asm.Agents {
		t.Run(a.ID, func(t *testing.T) { f(t, a.ID) })
	}
}

// turn sends prompt and waits for the turn's end, finished or
// interrupted, answering each permission with granted; it returns the
// turn's events.
func (rc recorded) turn(prompt string, granted bool) []provider.Event {
	rc.T.Helper()
	from := rc.d.Mark()
	rc.d.Prompt(prompt)
	rc.d.NextOf(func(ev provider.Event) bool {
		if ev.Kind == provider.EvPermissionRequested {
			rc.d.Answer(ev, granted, false)
		}
		return ev.Kind == provider.EvProcessingFinished || ev.Kind == provider.EvTurnInterrupted
	})
	var out []provider.Event
	for _, k := range []provider.EventKind{provider.EvResponse, provider.EvFailed, provider.EvPermissionRequested, provider.EvToolFinished, provider.EvProcessingFinished, provider.EvTurnInterrupted} {
		out = append(out, rc.d.Since(from, k)...)
	}
	return out
}

func ofKindEv(evs []provider.Event, k provider.EventKind) []provider.Event {
	var out []provider.Event
	for _, ev := range evs {
		if ev.Kind == k {
			out = append(out, ev)
		}
	}
	return out
}

func answerTexts(evs []provider.Event) []string {
	var out []string
	for _, ev := range ofKindEv(evs, provider.EvResponse) {
		out = append(out, ev.Text)
	}
	return out
}

// chosen is the kind of the option the engine picked in its answer to
// session/request_permission (allow_once, reject_once…).
func chosen(t *testing.T, a script.AnswerGot) string {
	t.Helper()
	var res struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	var req struct {
		Options []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	if json.Unmarshal(a.Result, &res) != nil || json.Unmarshal(a.Params, &req) != nil {
		t.Fatalf("answer %s to %s", a.Result, a.Params)
	}
	for _, o := range req.Options {
		if o.OptionID == res.Outcome.OptionID {
			return o.Kind
		}
	}
	return res.Outcome.Outcome
}

// Every agent's text answer reaches the session once and whole, and the
// turn finishes.
func TestRecordedText(t *testing.T) {
	eachAgent(t, func(t *testing.T, agent string) {
		rc := replayed(t, agent, "text")
		evs := rc.turn("[text] Say hello.", true)
		if got := answerTexts(evs); !slices.Equal(got, []string{sm.TextReply()}) {
			t.Errorf("answers %q", got)
		}
		if len(ofKindEv(evs, provider.EvProcessingFinished)) != 1 || len(ofKindEv(evs, provider.EvFailed)) != 0 {
			t.Errorf("events %s", rc.d.Kinds())
		}
	})
}

// Every agent asks before running the command; the engine shows it as a
// permission of the command and answers allow_once; the tool finishes
// and the model's last answer ends the turn.
func TestRecordedPermission(t *testing.T) {
	eachAgent(t, func(t *testing.T, agent string) {
		rc := replayed(t, agent, "permission")
		evs := rc.turn("[run] Create the marker file.", true)
		perms := ofKindEv(evs, provider.EvPermissionRequested)
		if len(perms) != 1 || !strings.Contains(perms[0].Permission.Text, asm.Command) {
			t.Fatalf("permissions %+v", perms)
		}
		answers := script.Answers(t, rc.log, "session/request_permission")
		if len(answers) != 1 || chosen(t, answers[0]) != "allow_once" {
			t.Fatalf("answers %+v", answers)
		}
		if len(ofKindEv(evs, provider.EvToolFinished)) == 0 || !slices.Equal(answerTexts(evs), []string{"Done."}) {
			t.Errorf("events %s, answers %q", rc.d.Kinds(), answerTexts(evs))
		}
	})
}

// Refused, the command does not run (the engine answers reject_once).
// What follows is the agent's: Gemini tells the model and goes on, Copilot
// ends the turn with a notice of its own as the answer, Grok ends it
// cancelled.
func TestRecordedPermissionRefused(t *testing.T) {
	want := map[string]struct {
		answers     []string
		interrupted bool
	}{
		"gemini":  {[]string{"Done."}, false},
		"copilot": {[]string{"Info: Operation cancelled by user"}, false},
		"grok":    {nil, true},
	}
	eachAgent(t, func(t *testing.T, agent string) {
		rc := replayed(t, agent, "permission_refused")
		evs := rc.turn("[run] Create the marker file.", false)
		answers := script.Answers(t, rc.log, "session/request_permission")
		if len(answers) != 1 || chosen(t, answers[0]) != "reject_once" {
			t.Fatalf("answers %+v", answers)
		}
		w := want[agent]
		if got := answerTexts(evs); !slices.Equal(got, w.answers) {
			t.Errorf("answers %q, want %q", got, w.answers)
		}
		if interrupted := len(ofKindEv(evs, provider.EvTurnInterrupted)) == 1; interrupted != w.interrupted {
			t.Errorf("interrupted %v: %s", interrupted, rc.d.Kinds())
		}
	})
}

// The engine's own MCP server (koecode), handed over in session/new: each
// agent calls its tool, under its own name, and asks for permission first, as
// with any other tool; allowed, the tool finishes and the turn goes on.
func TestRecordedMCP(t *testing.T) {
	names := map[string]string{"gemini": "list_tasks (koecode MCP Server)", "copilot": "list_tasks", "grok": "koecode__list_tasks"}
	eachAgent(t, func(t *testing.T, agent string) {
		rc := replayed(t, agent, "mcp")
		evs := rc.turn("[mcp] List the tasks.", true)
		perms := ofKindEv(evs, provider.EvPermissionRequested)
		if len(perms) != 1 || perms[0].Tool != names[agent] {
			t.Fatalf("permissions %+v", perms)
		}
		if len(ofKindEv(evs, provider.EvToolFinished)) == 0 || !slices.Equal(answerTexts(evs), []string{"Done."}) {
			t.Errorf("events %s, answers %q", rc.d.Kinds(), answerTexts(evs))
		}
	})
}

// Cancel during a long answer: session/cancel, the turn ends interrupted
// with the answer so far (Copilot adds a notice of its own as an answer).
func TestRecordedCancel(t *testing.T) {
	eachAgent(t, func(t *testing.T, agent string) {
		rc := replayed(t, agent, "cancel")
		from := rc.d.Mark()
		rc.d.Prompt("[slow] Count.")
		rc.d.Next(provider.EvProcessingStarted)
		if err := rc.s.Cancel(testutil.Context(t, 10*time.Second)); err != nil {
			t.Fatal(err)
		}
		rc.d.Next(provider.EvTurnInterrupted)
		if n := len(script.Requests(t, rc.log, "session/cancel")); n != 1 {
			t.Errorf("session/cancel sent %d times", n)
		}
		got := answerTexts(rc.d.Since(from, provider.EvResponse))
		if len(got) == 0 || !strings.HasPrefix(got[0], "Line 1 of a long answer.\n") || strings.Contains(got[0], "Line 40") {
			t.Errorf("answers %q", got)
		}
	})
}

// The model's failure, as each agent reports it: Gemini answers
// session/prompt with the model's error, which the engine shows; Grok
// answers it with an internal error, and the engine shows only that (the
// model's message goes in an extension notification of Grok's own);
// Copilot ends the turn as usual, with the error as its answer.
func TestRecordedFailed(t *testing.T) {
	const modelError = "The scripted model refuses this prompt."
	eachAgent(t, func(t *testing.T, agent string) {
		rc := replayed(t, agent, "failed")
		evs := rc.turn("[fail] Fail.", true)
		failed := ofKindEv(evs, provider.EvFailed)
		switch agent {
		case "gemini":
			if len(failed) != 1 || !strings.Contains(failed[0].Error.Text, modelError) {
				t.Errorf("failures %+v", failed)
			}
		case "grok":
			if len(failed) != 1 || failed[0].Error.Text != "Internal error" {
				t.Errorf("failures %+v", failed)
			}
		case "copilot":
			if got := answerTexts(evs); len(failed) != 0 || len(got) != 1 || !strings.Contains(got[0], modelError) {
				t.Errorf("failures %+v, answers %q", failed, got)
			}
		}
		if len(ofKindEv(evs, provider.EvProcessingFinished)) != 1 {
			t.Errorf("events %s", rc.d.Kinds())
		}
	})
}

// Grok asks the user through its own extension, _x.ai/ask_user_question,
// which the engine does not implement: it answers "method not found", no
// question reaches the user, Grok's tool fails and the turn goes on.
// (Gemini CLI and Copilot CLI offer the model no tool to ask.)
func TestRecordedGrokQuestion(t *testing.T) {
	rc := replayed(t, "grok", "question")
	evs := rc.turn("[question] Ask me for a color.", true)
	if perms := ofKindEv(evs, provider.EvPermissionRequested); len(perms) != 0 {
		t.Fatalf("a question reached the user: %+v", perms)
	}
	answers := script.Answers(t, rc.log, "_x.ai/ask_user_question")
	if len(answers) != 1 || answers[0].Error == nil || !strings.Contains(answers[0].Error.Message, "not found") {
		t.Fatalf("answers %+v", answers)
	}
	if !slices.Equal(answerTexts(evs), []string{"Done."}) {
		t.Errorf("answers %q", answerTexts(evs))
	}
	for _, a := range asm.Agents {
		if a.Asks() != (a.ID == "grok") {
			t.Errorf("%s asks: %v", a.ID, a.Asks())
		}
	}
}

func TestRecordedCopilotBypass(t *testing.T) {
	rc := replayed(t, "copilot", "bypass")
	if p := rc.params("session/set_config_option", 0); p["configId"] != "allow_all" || p["value"] != "on" {
		t.Fatalf("option %v", p)
	}
	events := rc.turn("[run] Create the marker file.", false)
	if len(ofKindEv(events, provider.EvPermissionRequested)) != 0 || len(ofKindEv(events, provider.EvProcessingFinished)) != 1 || len(ofKindEv(events, provider.EvToolFinished)) == 0 {
		t.Fatal(rc.d.Kinds())
	}
}
