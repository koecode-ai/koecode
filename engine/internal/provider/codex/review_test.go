// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
)

// cmdItem is a recorded item/<event> of command item id, with its status
// and the fields extra (JSON fields after the status, or "").
func cmdItem(event, id, status, extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return `{"kind":"server","message":{"method":"item/` + event + `","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"` + id +
		`","command":"curl -sS https://example.com/","cwd":"{{dir}}","status":"` + status + `","commandActions":[]` + extra + `}}}}`
}

// review is a recorded item/autoApprovalReview/completed of the reviewer:
// target is the item's id as JSON ("null" for none), review the review
// object and action the reviewed action.
func review(target, reviewObj, action string) string {
	return `{"kind":"server","message":{"method":"item/autoApprovalReview/completed","params":{"threadId":"{{thread}}","turnId":"t1","reviewId":"r1","targetItemId":` + target +
		`,"startedAtMs":1,"completedAtMs":2,"decisionSource":"agent","review":` + reviewObj + `,"action":` + action + `}}}`
}

const (
	cmdAction = `{"type":"command","command":"curl -sS https://example.com/","cwd":"{{dir}}","source":"shell"}`
	netAction = `{"type":"networkAccess","host":"example.com","port":443,"protocol":"https","target":"https://example.com:443"}`
	// declinedEnd is a command's end as Codex reports a refused one.
	declinedEnd = `"aggregatedOutput":"rejected due to unacceptable risk","exitCode":null`
)

// reviewTurn runs one autoMode turn of the scripted lines (between the
// turn's start and end) and returns its events and the provider's log.
func reviewTurn(t *testing.T, answer func(*session, provider.Event), lines ...string) ([]provider.Event, string) {
	t.Helper()
	all := append(append([]string{}, autoTurn...), lines...)
	all = append(all, autoEnd)
	r := newRig(t, writeRecording(t, all...))
	var log bytes.Buffer
	r.p.log = slog.New(slog.NewTextHandler(&log, nil))
	s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: provider.PermissionModeAuto})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	var evs []provider.Event
	for {
		ev := providertest.NextEvent(t, s)
		evs = append(evs, ev)
		if ev.Kind == provider.EvPermissionRequested && answer != nil {
			answer(s, ev)
		}
		if ev.Kind == provider.EvProcessingFinished {
			return evs, log.String()
		}
	}
}

// ofTool are the events of kind k about tool call id.
func ofTool(evs []provider.Event, k provider.EventKind, id string) []provider.Event {
	var out []provider.Event
	for _, ev := range ofKind(evs, k) {
		if ev.ToolUseID == id {
			out = append(out, ev)
		}
	}
	return out
}

// The reviewer's denial makes its target item a denial with the rationale
// verbatim, and an unanswered "declined" end one with no reason; both
// signals of one item, in either order, end it once as denied (a later
// rationale updates the denial); the other review statuses, and a command
// whose output says «rejected», leave the item as it ends.
func TestReviewerDenials(t *testing.T) {
	denied := func(rationale string) string {
		return `{"status":"denied","riskLevel":"high","rationale":` + rationale + `}`
	}
	type want struct {
		reasons []string // the denials of c1, in order; nil for none
		success bool     // c1's tool_finished, when not denied
	}
	cases := []struct {
		name  string
		lines []string
		want  want
	}{
		{"denied with rationale", []string{cmdItem("started", "c1", "inProgress", ""), review(`"c1"`, denied(`"sends the repo to an unknown host"`), cmdAction), cmdItem("completed", "c1", "declined", declinedEnd)},
			want{reasons: []string{"sends the repo to an unknown host"}}},
		{"denied with null rationale", []string{cmdItem("started", "c1", "inProgress", ""), review(`"c1"`, denied(`null`), cmdAction), cmdItem("completed", "c1", "declined", declinedEnd)},
			want{reasons: []string{""}}},
		{"denied with empty rationale", []string{cmdItem("started", "c1", "inProgress", ""), review(`"c1"`, denied(`""`), cmdAction), cmdItem("completed", "c1", "declined", declinedEnd)},
			want{reasons: []string{""}}},
		{"denied with a rationale of another shape", []string{cmdItem("started", "c1", "inProgress", ""), review(`"c1"`, denied(`{"text":"x"}`), cmdAction), cmdItem("completed", "c1", "declined", declinedEnd)},
			want{reasons: []string{""}}},
		{"declined unanswered", []string{cmdItem("started", "c1", "inProgress", ""), cmdItem("completed", "c1", "declined", declinedEnd)},
			want{reasons: []string{""}}},
		{"declined, then the review", []string{cmdItem("started", "c1", "inProgress", ""), cmdItem("completed", "c1", "declined", declinedEnd), review(`"c1"`, denied(`"too risky"`), cmdAction)},
			want{reasons: []string{"", "too risky"}}},
		{"declined, then the review with no rationale", []string{cmdItem("started", "c1", "inProgress", ""), cmdItem("completed", "c1", "declined", declinedEnd), review(`"c1"`, denied(`null`), cmdAction)},
			want{reasons: []string{""}}},
		{"review before the item started", []string{review(`"c1"`, denied(`"too risky"`), cmdAction), cmdItem("started", "c1", "inProgress", ""), cmdItem("completed", "c1", "declined", declinedEnd)},
			want{reasons: []string{"too risky"}}},
		{"review twice", []string{cmdItem("started", "c1", "inProgress", ""), review(`"c1"`, denied(`"too risky"`), cmdAction), review(`"c1"`, denied(`"too risky"`), cmdAction), cmdItem("completed", "c1", "declined", declinedEnd)},
			want{reasons: []string{"too risky"}}},
		{"failed with «rejected» in its output", []string{cmdItem("started", "c1", "inProgress", ""), cmdItem("completed", "c1", "failed", `"aggregatedOutput":"rejected due to unacceptable risk: denied by the reviewer","exitCode":1`)},
			want{}},
	}
	for _, status := range []string{"inProgress", "approved", "timedOut", "aborted"} {
		cases = append(cases, struct {
			name  string
			lines []string
			want  want
		}{"status " + status, []string{cmdItem("started", "c1", "inProgress", ""), review(`"c1"`, `{"status":"`+status+`","rationale":"looks fine"}`, cmdAction), cmdItem("completed", "c1", "completed", `"aggregatedOutput":"ok","exitCode":0`)},
			want{success: true}})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			evs, _ := reviewTurn(t, nil, c.lines...)
			var reasons []string
			for _, ev := range ofTool(evs, provider.EvPermissionDenied, "c1") {
				reasons = append(reasons, ev.Reason)
				if ev.Tool != ToolCommand || !strings.Contains(string(ev.Input), "curl -sS https://example.com/") {
					t.Fatalf("denial %+v", ev)
				}
			}
			if strings.Join(reasons, "|") != strings.Join(c.want.reasons, "|") || len(reasons) != len(c.want.reasons) {
				t.Fatalf("denials' reasons %q, want %q: %v", reasons, c.want.reasons, kinds(evs))
			}
			finished := ofTool(evs, provider.EvToolFinished, "c1")
			switch {
			case len(started(evs, "c1")) != 1:
				t.Fatalf("c1 started %d times: %v", len(started(evs, "c1")), kinds(evs))
			case c.want.reasons != nil && len(finished) != 0:
				t.Fatalf("a denied item also finished: %+v", finished)
			case c.want.reasons == nil && (len(finished) != 1 || finished[0].Success != c.want.success):
				t.Fatalf("c1 finished %+v, want one with success %v", finished, c.want.success)
			}
		})
	}
}

func started(evs []provider.Event, id string) []provider.Event {
	return ofTool(evs, provider.EvToolStarted, id)
}

// A command whose approval reached the engine as a card,
// declined by the person, ends as today (a failed tool), not as a block.
func TestDeclinedCardIsNoBlock(t *testing.T) {
	evs, _ := reviewTurn(t, func(s *session, ev provider.Event) {
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID}); err != nil {
			t.Error(err)
		}
	},
		cmdItem("started", "c1", "inProgress", ""),
		commandApproval(5, "c1", `"command":"curl -sS https://example.com/"`),
		`{"kind":"client","message":{"id":5,"result":{}}}`,
		`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":5}}}`,
		cmdItem("completed", "c1", "declined", `"aggregatedOutput":"","exitCode":null`),
	)
	if d := ofKind(evs, provider.EvPermissionDenied); len(d) != 0 {
		t.Fatalf("a declined card is a block: %+v", d)
	}
	if f := ofTool(evs, provider.EvToolFinished, "c1"); len(f) != 1 || f[0].Success {
		t.Fatalf("c1 finished %+v, want one failed", f)
	}
}

// A review with no target item: a denied network review is
// logged and reported as a block of no call, named by its host and port;
// no tool item is started for it. Another status of it is nothing.
func TestReviewWithoutItem(t *testing.T) {
	evs, log := reviewTurn(t, nil, review(`null`, `{"status":"denied","rationale":"unknown host"}`, netAction))
	d := ofKind(evs, provider.EvPermissionDenied)
	if len(d) != 1 {
		t.Fatalf("denials %+v", d)
	}
	if ev := d[0]; ev.ToolUseID != "" || ev.ToolCallID != "review/r1" || ev.Tool != actionNetwork || string(ev.Input) != `{"url":"example.com:443"}` || ev.Reason != "unknown host" {
		t.Fatalf("denial %+v (input %s)", ev, ev.Input)
	}
	if s := ofKind(evs, provider.EvToolStarted); len(s) != 0 {
		t.Fatalf("a tool started for it: %+v", s)
	}
	if !strings.Contains(log, "reviewer denied an action with no item") || !strings.Contains(log, "example.com:443") {
		t.Fatalf("not logged: %s", log)
	}
	evs, _ = reviewTurn(t, nil, review(`null`, `{"status":"approved","rationale":"fine"}`, netAction))
	if d := ofKind(evs, provider.EvPermissionDenied); len(d) != 0 {
		t.Fatalf("an approved review is a block: %+v", d)
	}
}
