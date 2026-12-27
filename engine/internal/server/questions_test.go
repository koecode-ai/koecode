// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// questionTool is an AskUserQuestion of n questions with two options each;
// the fake says the keys it got (option i is key i+1).
func questionTool(n int) []script.Step {
	qs := []any{}
	for i := range n {
		qs = append(qs, map[string]any{
			"question": "¿Pregunta " + string(rune('A'+i)) + "?", "header": "P", "multiSelect": false,
			"options": []any{map[string]any{"label": "Sí"}, map[string]any{"label": "No"}},
		})
	}
	return []script.Step{
		{Tool: &script.ToolCall{Name: "AskUserQuestion", Question: true, Input: map[string]any{"questions": qs},
			After: []script.Step{script.Say("Elegiste {{answer}}")}}},
		script.Stop(),
	}
}

// askAndAnswer sends prompt, waits for the question, and answers it with
// one question.answer per question (the last one submits them). It returns
// the questions seen between the answers.
func askAndAnswer(t *testing.T, w *koewireWatch, id, prompt string, options ...int64) []koewire.Question {
	t.Helper()
	w.send(t, id, prompt, prompt)
	w.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil })
	var states []koewire.Question
	for i, o := range options {
		w.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: w.pending(t, id, nil).RequestID, QuestionIndex: int64(i), OptionIndex: o})
		if i < len(options)-1 {
			// The question stays open, at the next one.
			p := w.pending(t, id, func(p *koewire.PendingPermission) bool {
				return p.Question != nil && p.Question.CurrentIndex == int64(i+1)
			})
			states = append(states, *p.Question)
		}
	}
	return states
}

// expectReply waits for the reply want and the end of the turn.
func expectReply(t *testing.T, w *koewireWatch, id, want string) {
	t.Helper()
	w.reply(t, id, want)
	w.idle(t, id)
}

// questionSession is a watching client and a new session of a new project.
func (f *dispatchFixture) questionSession(t *testing.T) (*koewireWatch, string) {
	t.Helper()
	w := f.watchKoeWire(t)
	id := f.createSessionKoeWire(t, w.KoeWire, koewireCreateProject(t, w.KoeWire, f.cwd))
	w.list(t)
	w.idle(t, id)
	return w, id
}

// TestQuestionsAnswered: a single question and one of several type exactly
// their options (and the submit of several), so the next prompt reaches
// the agent clean; an allow on a question that is still open is refused
// and types nothing.
func TestQuestionsAnswered(t *testing.T) {
	echo := []script.Step{script.Say("Received: {{prompt}}"), script.Stop()}
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{questionTool(1), echo, questionTool(3), echo, questionTool(1), echo}})
	c, id := f.questionSession(t)
	prompt := func(text, want string) {
		t.Helper()
		c.send(t, id, text, text)
		expectReply(t, c, id, want)
	}

	// One question: its option, nothing else.
	askAndAnswer(t, c, id, "uno", 1)
	expectReply(t, c, id, "Elegiste 2")
	prompt("hola", "Received: hola")

	// Three questions: the question stays open with its progress between
	// the answers, and the last one submits them.
	states := askAndAnswer(t, c, id, "tres", 0, 1, 0)
	if len(states) != 2 || len(states[0].Answers) != 1 || states[1].Answers[1] != 1 {
		t.Fatalf("progress %+v", states)
	}
	expectReply(t, c, id, "Elegiste 1,2,1")
	prompt("adiós", "Received: adiós")

	// An allow on an open question (a client that lost its options) is
	// refused and types nothing; the option answers it.
	c.send(t, id, "otra", "otra")
	c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil })
	if res := c.call(t, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: c.pending(t, id, nil).RequestID, Decision: koewire.PermissionAnswerParamsDecisionAllow}); res.Error == nil {
		t.Error("permission.answer allow on an open question was accepted")
	}
	if s := c.session(id); s.PendingPermission == nil || s.PendingPermission.Question == nil {
		t.Fatalf("the question was lost: %+v", s.PendingPermission)
	}
	c.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: c.pending(t, id, nil).RequestID, OptionIndex: 0})
	expectReply(t, c, id, "Elegiste 1")
	prompt("fin", "Received: fin")
}

// TestQuestionRefused: a refusal after some answers of several cancels the
// question.
func TestQuestionRefused(t *testing.T) {
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{questionTool(2), {script.Say("Received: {{prompt}}"), script.Stop()}}})
	c, id := f.questionSession(t)
	c.send(t, id, "dos", "dos")
	c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil })
	c.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: c.pending(t, id, nil).RequestID, OptionIndex: 1})
	c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil && p.Question.CurrentIndex == 1 })
	c.answer(t, id, koewire.PermissionAnswerParamsDecisionDeny)
	c.sessionIs(t, id, "the question closed", func(s koewire.Session) bool {
		return s.PendingPermission == nil && s.Activity != koewire.SessionActivityWaitingPermission
	})
	if o := c.outcome(t, id, "AskUserQuestion"); o != koewire.ChatPermissionOutcomeDenied {
		t.Fatalf("outcome %s", o)
	}
	// The fake got the option and the Escape, nothing more.
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, _ := os.ReadFile(f.log)
		if log := string(b); strings.Contains(log, "refused AskUserQuestion") {
			if n := strings.Count(log, "permission key"); n != 2 || !strings.Contains(log, `permission key "2"`) {
				t.Fatalf("keys typed (%d):\n%s", n, log)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("question not refused:\n%s", b)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestPendingQuestionReachesAClientThatConnects: a client that connects
// while a question is open gets it in session.list, with its progress and
// allow_always false, and can answer the rest.
func TestPendingQuestionReachesAClientThatConnects(t *testing.T) {
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{questionTool(2)}})
	c, id := f.questionSession(t)
	c.send(t, id, "dos", "dos")
	c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil })
	c.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: c.pending(t, id, nil).RequestID, OptionIndex: 1})
	c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil && p.Question.CurrentIndex == 1 })

	late := f.watchKoeWire(t)
	s := late.session(id)
	pp := s.PendingPermission
	if s.Activity != koewire.SessionActivityWaitingPermission || pp == nil || pp.Tool != "AskUserQuestion" || pp.AllowAlways ||
		pp.Question == nil || pp.Question.CurrentIndex != 1 || len(pp.Question.Questions) != 2 || len(pp.Question.Answers) != 1 || pp.Question.Answers[0] != 1 {
		t.Fatalf("session.list on connect: %+v (pending %+v)", s, pp)
	}
	// The late client answers the rest.
	late.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: pp.RequestID, QuestionIndex: 1, OptionIndex: 0})
	expectReply(t, late, id, "Elegiste 2,1")
}

// TestPermissionStaysWhileTheTranscriptGoesOn: the reply before a tool is
// read from the transcript after the permission prompt. The CLI still waits
// for the key then, so the prompt stays until it is answered, and the allow
// reaches the CLI.
func TestPermissionStaysWhileTheTranscriptGoesOn(t *testing.T) {
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{{
		script.Say("Empiezo"),
		{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
		script.Say("Hecho"),
		script.Stop(),
	}}})
	c, id := f.questionSession(t)
	c.send(t, id, "lista", "lista")
	c.pending(t, id, nil)
	c.reply(t, id, "Empiezo")
	c.pending(t, id, nil)
	c.answer(t, id, koewire.PermissionAnswerParamsDecisionAllow)
	expectReply(t, c, id, "Hecho")
}

// TestQuestionAnswerStaleRequest: question.answer naming a request that is
// not the open question (an answer from a notification that arrives late)
// is a conflict and types nothing; the open one's id answers it.
func TestQuestionAnswerStaleRequest(t *testing.T) {
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{questionTool(1), questionTool(1)}})
	c, id := f.questionSession(t)
	ask := func(prompt string) string {
		t.Helper()
		c.send(t, id, prompt, prompt)
		p := c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Question != nil })
		return p.RequestID
	}
	first := ask("uno")
	if res := c.call(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: "not-" + first, OptionIndex: 0}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeConflict {
		t.Fatalf("a request that is not the open one: %+v", res.Error)
	}
	if s := c.session(id); s.PendingPermission == nil || s.PendingPermission.Question == nil {
		t.Fatalf("the question was lost: %+v", s.PendingPermission)
	}
	c.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: first, OptionIndex: 1})
	expectReply(t, c, id, "Elegiste 2")

	second := ask("dos")
	if second == first {
		t.Fatalf("two questions share the id %s", first)
	}
	if res := c.call(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: first, OptionIndex: 0}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeConflict {
		t.Fatalf("the answered question's id on the next one: %+v", res.Error)
	}
	c.mustCall(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: second, OptionIndex: 0})
	expectReply(t, c, id, "Elegiste 1")
}
