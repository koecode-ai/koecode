// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package alerts

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	sessID = "11111111-1111-4111-8111-111111111111"
	koeID  = "22222222-2222-4222-8222-222222222222"
	projID = "33333333-3333-4333-8333-333333333333"
	planID = "44444444-4444-4444-8444-444444444444"
	decID  = "55555555-5555-4555-8555-555555555555"
)

func ms(v int64) *int64 { return &v }

func opts(n int) []koewire.QuestionOption {
	out := make([]koewire.QuestionOption, n)
	for i := range out {
		out[i] = koewire.QuestionOption{Label: fmt.Sprintf("option %d", i)}
	}
	return out
}

// waitSession is a session waiting for the user for kind, as the engine
// classifies it.
func waitSession(id string, kind session.AttentionKind) koewire.Session {
	s := koewire.Session{ID: id, Name: "web", ProjectID: koewire.OptString(projID), Status: koewire.SessionStatusRunning}
	waiting := koewire.SessionStateWaitingForUser
	switch kind {
	case session.AttentionPermission:
		s.State = &waiting
		s.WaitingFor = &koewire.SessionWait{Kind: koewire.SessionWaitKindPermission}
		s.WaitingSince = ms(1000)
		s.PendingPermission = &koewire.PendingPermission{RequestID: "r-1", Tool: "Bash", Message: koewire.Text{Text: "rm -rf build"}}
	case session.AttentionQuestion:
		s.State = &waiting
		s.WaitingFor = &koewire.SessionWait{Kind: koewire.SessionWaitKindQuestion}
		s.WaitingSince = ms(2000)
		s.PendingPermission = &koewire.PendingPermission{
			RequestID: "q-1",
			Tool:      "AskUserQuestion",
			Question:  &koewire.Question{Questions: []koewire.QuestionItem{{Question: "Which one?", Options: opts(2)}}},
		}
	case session.AttentionBlocked:
		reason := koewire.SessionBlockReasonUsageLimit
		s.State = &waiting
		s.WaitingFor = &koewire.SessionWait{Kind: koewire.SessionWaitKindBlocked, Reason: &reason, Since: ms(3000)}
		s.WaitingSince = ms(3000)
	case session.AttentionTurnEnded:
		idle := koewire.SessionStateIdle
		s.State = &idle
		s.AwaitingReplySince = ms(4000)
	}
	return s
}

var kindReason = map[session.AttentionKind]koewire.AlertReason{
	session.AttentionPermission: koewire.AlertReasonPermission,
	session.AttentionQuestion:   koewire.AlertReasonQuestion,
	session.AttentionBlocked:    koewire.AlertReasonBlocked,
	session.AttentionTurnEnded:  koewire.AlertReasonTurnEnded,
}

func contains(list []koewire.Alert, id string) bool {
	for _, a := range list {
		if a.ID == id {
			return true
		}
	}
	return false
}

// TestRecipientTable checks the one rule on every reason × route
// (koe, user, absent) × Koe's session or not × the switches.
func TestRecipientTable(t *testing.T) {
	koe, user := koewire.QuestionRouteKoe, koewire.QuestionRouteUser
	routes := map[string]*koewire.QuestionRoute{"koe": &koe, "user": &user, "absent": nil}
	for kind, reason := range kindReason {
		for routeName, route := range routes {
			for _, isKoe := range []bool{false, true} {
				for _, needs := range []bool{false, true} {
					for _, informs := range []bool{false, true} {
						name := fmt.Sprintf("%s/route=%s/koe=%v/needs=%v/informs=%v", reason, routeName, isKoe, needs, informs)
						t.Run(name, func(t *testing.T) {
							s := waitSession(sessID, kind)
							s.AttentionRoute = route
							s.IsOrchestrator = isKoe
							settings := koewire.AlertSettings{NeedsYou: needs, TurnEnded: &informs}

							events := Events(Inputs{Sessions: []koewire.Session{s}})
							wantUser := (kind == session.AttentionPermission || routeName != "koe") &&
								!(kind == session.AttentionTurnEnded && isKoe)
							if !wantUser {
								if len(events) != 0 {
									t.Fatalf("events = %+v, want none", events)
								}
								return
							}
							if len(events) != 1 {
								t.Fatalf("events = %+v, want one", events)
							}
							a := events[0]
							wantFamily := koewire.AlertFamilyNeedsYou
							if kind == session.AttentionTurnEnded {
								wantFamily = koewire.AlertFamilyInformsYou
							}
							if a.Reason != reason || a.Family != wantFamily {
								t.Fatalf("reason, family = %s, %s; want %s, %s", a.Reason, a.Family, reason, wantFamily)
							}
							if a.SessionID == nil || *a.SessionID != sessID || a.ProjectID == nil || *a.ProjectID != projID {
								t.Fatalf("opens %v in %v", a.SessionID, a.ProjectID)
							}
							wantSounds := wantFamily == koewire.AlertFamilyNeedsYou && needs || wantFamily == koewire.AlertFamilyInformsYou && informs
							if got := contains(InForce(events, settings), a.ID); got != wantSounds {
								t.Fatalf("in force = %v, want %v", got, wantSounds)
							}
							wantWaiting := wantFamily == koewire.AlertFamilyNeedsYou
							if got := contains(Waiting(events), a.ID); got != wantWaiting {
								t.Fatalf("waiting = %v, want %v", got, wantWaiting)
							}
						})
					}
				}
			}
		}
	}
}

func TestEscalationAlwaysSounds(t *testing.T) {
	d := koewire.Decision{
		ID: decID, Kind: koewire.DecisionKindDecision, Title: "Merge now?", Status: koewire.DecisionStatusOpen,
		CreatedAt: 5000, ProjectID: koewire.OptString(projID),
		Options: []koewire.DecisionOption{{Label: "Yes"}, {Label: "No"}},
		Cause:   &koewire.DecisionCause{SessionID: koewire.OptString(sessID), PlanID: koewire.OptString(planID)},
	}
	koe := koewire.Session{ID: koeID, Name: "Koe", IsOrchestrator: true}
	events := Events(Inputs{Sessions: []koewire.Session{koe}, Decisions: []Escalation{{Decision: d}}})
	if len(events) != 1 {
		t.Fatalf("events = %+v", events)
	}
	a := events[0]
	if a.Family != koewire.AlertFamilyEscalation || a.Reason != koewire.AlertReasonEscalation || a.Body.Code != "alert_decision" {
		t.Fatalf("alert = %+v", a)
	}
	if *a.DecisionID != decID || *a.SessionID != sessID || *a.PlanID != planID || a.Since != 5000 || a.Title.Text != "Koe" {
		t.Fatalf("alert = %+v", a)
	}
	off := koewire.AlertSettings{}
	if !contains(InForce(events, off), a.ID) || !contains(Waiting(events), a.ID) {
		t.Fatal("an escalation sounds and waits with both switches off")
	}

	// Closed: nothing.
	closed := d
	closed.Status = koewire.DecisionStatusAnswered
	if got := Events(Inputs{Decisions: []Escalation{{Decision: closed}}}); len(got) != 0 {
		t.Fatalf("closed items = %+v, want none", got)
	}
}

// An escalation's alert is titled by its topic, and its body says the kind
// with its question (the title without the topic that heads it); one with
// no topic keeps Koe's name and its whole title.
func TestEscalationTitledByItsTopic(t *testing.T) {
	koe := koewire.Session{ID: koeID, Name: "Koe", IsOrchestrator: true}
	open := func(kind koewire.DecisionKind, title string) koewire.Decision {
		return koewire.Decision{ID: decID, Kind: kind, Title: title, Status: koewire.DecisionStatusOpen}
	}
	for _, c := range []struct {
		name, topic, title, question string
		kind                         koewire.DecisionKind
		wantTitle, code              string
		wantBody                     string
	}{
		{"decision with a topic", "MCP per project", "MCP per project: where are a project's own servers kept?", "where are a project's own servers kept?",
			koewire.DecisionKindDecision, "MCP per project", "alert_decision", "Decide: where are a project's own servers kept?"},
		{"action with a topic", "Release 2.2", "Release 2.2: restart the Mac app", "restart the Mac app",
			koewire.DecisionKindAction, "Release 2.2", "alert_action", "Your turn: restart the Mac app"},
		{"no topic", "", "Without Pro, which engine stays visible?", "",
			koewire.DecisionKindDecision, "Koe", "alert_decision", "Decide: Without Pro, which engine stays visible?"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := Escalation{Decision: open(c.kind, c.title), Topic: c.topic, Question: c.question}
			events := Events(Inputs{Sessions: []koewire.Session{koe}, Decisions: []Escalation{e}})
			if len(events) != 1 {
				t.Fatalf("events = %+v", events)
			}
			a := events[0]
			if a.Title.Code != "push_title" || a.Title.Text != c.wantTitle {
				t.Errorf("title = %+v, want %q", a.Title, c.wantTitle)
			}
			if a.Body.Code != c.code || a.Body.Text != c.wantBody {
				t.Errorf("body = %+v, want %s %q", a.Body, c.code, c.wantBody)
			}
		})
	}
}

func TestKoeMessage(t *testing.T) {
	koe := koewire.Session{ID: koeID, Name: "Koe", IsOrchestrator: true}
	m := KoeMessage{ID: "m1", Text: "The plan merged.", At: time.UnixMilli(6000)}
	events := Events(Inputs{Sessions: []koewire.Session{koe}, KoeMessages: []KoeMessage{m}})
	if len(events) != 1 {
		t.Fatalf("events = %+v", events)
	}
	a := events[0]
	if a.Family != koewire.AlertFamilyInformsYou || a.Reason != koewire.AlertReasonKoeMessage || a.Body.Code != "alert_koe_message" {
		t.Fatalf("alert = %+v", a)
	}
	if a.SessionID == nil || *a.SessionID != koeID || a.Since != 6000 || a.Reply != nil {
		t.Fatalf("alert = %+v", a)
	}
	if contains(InForce(events, koewire.AlertSettings{NeedsYou: true}), a.ID) {
		t.Fatal("Koe's message sounds with the Koe message switch off")
	}
	if !contains(InForce(events, koewire.AlertSettings{KoeMessage: ptr(true)}), a.ID) {
		t.Fatal("Koe's message is silent with the Koe message switch on")
	}
	if contains(Waiting(events), a.ID) {
		t.Fatal("Koe's message waits for the user")
	}
}

func TestPlanItems(t *testing.T) {
	needs := PlanItem{PlanID: planID, ProjectID: projID, Title: "Release", Reason: koewire.AlertReasonPlanNeedsYou,
		Key: "step_stopped", Since: time.UnixMilli(7000), Body: PlanStepStoppedBody(1, "Release notes", koewire.Text{Text: "Stopped"})}
	done := PlanItem{PlanID: planID, ProjectID: projID, Title: "Release", Reason: koewire.AlertReasonPlanFinished,
		Key: "completed", Since: time.UnixMilli(8000), Body: PlanFinishedBody()}
	events := Events(Inputs{Plans: []PlanItem{needs, done}})
	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	byReason := map[koewire.AlertReason]koewire.Alert{}
	for _, a := range events {
		byReason[a.Reason] = a
	}
	n, f := byReason[koewire.AlertReasonPlanNeedsYou], byReason[koewire.AlertReasonPlanFinished]
	if n.Family != koewire.AlertFamilyNeedsYou || f.Family != koewire.AlertFamilyInformsYou {
		t.Fatalf("families = %s, %s", n.Family, f.Family)
	}
	if *n.PlanID != planID || *n.ProjectID != projID || n.Title.Text != "Release" || n.Body.Code != "alert_plan_step_stopped" {
		t.Fatalf("alert = %+v", n)
	}
	if n.ID == f.ID {
		t.Fatal("two events of one plan share an id")
	}
	waiting := Waiting(events)
	if len(waiting) != 1 || waiting[0].ID != n.ID {
		t.Fatalf("waiting = %+v, want the plan that needs the user", waiting)
	}
}

func TestReply(t *testing.T) {
	question := func(items ...koewire.QuestionItem) koewire.Session {
		s := waitSession(sessID, session.AttentionQuestion)
		s.PendingPermission.Question = &koewire.Question{Questions: items}
		return s
	}
	one := func(s koewire.Session) koewire.Alert {
		t.Helper()
		events := Events(Inputs{Sessions: []koewire.Session{s}})
		if len(events) != 1 {
			t.Fatalf("events = %+v", events)
		}
		return events[0]
	}

	t.Run("permission", func(t *testing.T) {
		a := one(waitSession(sessID, session.AttentionPermission))
		if a.Reply == nil || a.Reply.Kind != koewire.AlertReplyKindPermission || *a.Reply.RequestID != "r-1" || a.Reply.Options != nil {
			t.Fatalf("reply = %+v", a.Reply)
		}
		if *a.SessionID != sessID || a.Body.Code != "alert_permission" {
			t.Fatalf("alert = %+v", a)
		}
	})
	t.Run("held peer message only opens", func(t *testing.T) {
		s := waitSession(sessID, session.AttentionPermission)
		s.PendingPermission = nil
		if a := one(s); a.Reply != nil {
			t.Fatalf("reply = %+v", a.Reply)
		}
	})
	t.Run("question of 4 options", func(t *testing.T) {
		a := one(question(koewire.QuestionItem{Question: "Which?", Options: opts(4)}))
		r := a.Reply
		if r == nil || r.Kind != koewire.AlertReplyKindQuestion || *r.RequestID != "q-1" || len(r.Options) != 4 || r.Options[3].Label != "option 3" {
			t.Fatalf("reply = %+v", r)
		}
	})
	t.Run("question of 5 options only opens", func(t *testing.T) {
		if a := one(question(koewire.QuestionItem{Question: "Which?", Options: opts(5)})); a.Reply != nil {
			t.Fatalf("reply = %+v", a.Reply)
		}
	})
	t.Run("several questions only open", func(t *testing.T) {
		a := one(question(koewire.QuestionItem{Question: "A?", Options: opts(2)}, koewire.QuestionItem{Question: "B?", Options: opts(2)}))
		if a.Reply != nil {
			t.Fatalf("reply = %+v", a.Reply)
		}
	})
	t.Run("question passed on by Koe", func(t *testing.T) {
		s := question(koewire.QuestionItem{Question: "Which?", Options: opts(2)})
		s.PendingPermission.KoeNote = koewire.OptString("I'd pick the first")
		if a := one(s); a.Body.Code != "alert_question_note" {
			t.Fatalf("body = %+v", a.Body)
		}
	})
	t.Run("escalation", func(t *testing.T) {
		series := "approve_series"
		d := koewire.Decision{ID: decID, Kind: koewire.DecisionKindDecision, Title: "Run the series?", Status: koewire.DecisionStatusOpen,
			Options: []koewire.DecisionOption{{ID: &series, Label: "Approve the series"}, {Label: "Not yet"}}}
		events := Events(Inputs{Decisions: []Escalation{{Decision: d}}})
		r := events[0].Reply
		if r == nil || r.Kind != koewire.AlertReplyKindDecision || len(r.Options) != 2 || *r.Options[0].ID != series || r.Options[1].ID != nil {
			t.Fatalf("reply = %+v", r)
		}
		d.Options = make([]koewire.DecisionOption, 5)
		if r := Events(Inputs{Decisions: []Escalation{{Decision: d}}})[0].Reply; r != nil {
			t.Fatalf("5 options: reply = %+v", r)
		}
	})
	t.Run("your turn", func(t *testing.T) {
		d := koewire.Decision{ID: decID, Kind: koewire.DecisionKindAction, Title: "Sign in to the store", Status: koewire.DecisionStatusOpen}
		a := Events(Inputs{Decisions: []Escalation{{Decision: d}}})[0]
		if a.Reply == nil || a.Reply.Kind != koewire.AlertReplyKindAction || a.Reply.Options != nil || a.Body.Code != "alert_action" {
			t.Fatalf("alert = %+v", a)
		}
	})
}

func TestBlockReason(t *testing.T) {
	s := waitSession(sessID, session.AttentionBlocked)
	a := Events(Inputs{Sessions: []koewire.Session{s}})[0]
	if a.BlockReason == nil || *a.BlockReason != koewire.SessionBlockReasonUsageLimit || a.Body.Code != "alert_blocked_usage_limit" || a.Since != 3000 {
		t.Fatalf("alert = %+v", a)
	}
	s.WaitingFor.Reason = nil
	a = Events(Inputs{Sessions: []koewire.Session{s}})[0]
	if a.BlockReason != nil || a.Body.Code != "alert_blocked" {
		t.Fatalf("unknown reason: alert = %+v", a)
	}
}

var idFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// TestStableIDs: the same event gives the same id every time, a new
// appearance another.
func TestStableIDs(t *testing.T) {
	inputs := func() Inputs {
		return Inputs{
			Sessions: []koewire.Session{
				waitSession("a", session.AttentionPermission),
				waitSession("b", session.AttentionQuestion),
				waitSession("c", session.AttentionBlocked),
				waitSession("d", session.AttentionTurnEnded),
			},
			Plans:       []PlanItem{{PlanID: planID, Reason: koewire.AlertReasonPlanFinished, Key: "completed"}},
			Decisions:   []Escalation{{Decision: koewire.Decision{ID: decID, Kind: koewire.DecisionKindAction, Status: koewire.DecisionStatusOpen}}},
			KoeMessages: []KoeMessage{{ID: "m1", Text: "hi"}},
		}
	}
	first, again := Events(inputs()), Events(inputs())
	seen := map[string]bool{}
	for i, a := range first {
		if !idFormat.MatchString(a.ID) {
			t.Fatalf("id %q is not 16 bytes of base64url", a.ID)
		}
		if seen[a.ID] {
			t.Fatalf("id %q repeated", a.ID)
		}
		seen[a.ID] = true
		if again[i].ID != a.ID {
			t.Fatalf("id of %s changed: %s, %s", a.Reason, a.ID, again[i].ID)
		}
	}

	// The same event keeps its id whatever else changes in the session.
	q := waitSession("b", session.AttentionQuestion)
	q.Name, q.WaitingSince = "renamed", ms(99)
	if got := Events(Inputs{Sessions: []koewire.Session{q}})[0].ID; !seen[got] {
		t.Fatal("a question's id changed with its session's name")
	}

	// A new appearance is a new event.
	renew := map[string]func(*koewire.Session){
		"permission": func(s *koewire.Session) { s.PendingPermission.RequestID = "r-9" },
		"question":   func(s *koewire.Session) { s.PendingPermission.RequestID = "q-9" },
		"blocked":    func(s *koewire.Session) { s.WaitingFor.Since = ms(9999) },
		"turn_ended": func(s *koewire.Session) { s.AwaitingReplySince = ms(9999) },
	}
	for kind, reason := range kindReason {
		s := waitSession("x", kind)
		before := Events(Inputs{Sessions: []koewire.Session{s}})[0].ID
		renew[string(reason)](&s)
		if after := Events(Inputs{Sessions: []koewire.Session{s}})[0].ID; after == before {
			t.Fatalf("a new %s kept the id %s", reason, before)
		}
	}
}

func TestWaitingOrder(t *testing.T) {
	events := Events(Inputs{
		Sessions: []koewire.Session{
			waitSession("a", session.AttentionPermission), // since 1000
			waitSession("b", session.AttentionQuestion),   // since 2000
		},
		Decisions: []Escalation{{Decision: koewire.Decision{ID: decID, Kind: koewire.DecisionKindAction, Status: koewire.DecisionStatusOpen, CreatedAt: 1500}}},
	})
	w := Waiting(events)
	if len(w) != 3 || w[0].Since != 2000 || w[1].Since != 1500 || w[2].Since != 1000 {
		t.Fatalf("waiting = %+v, want since descending", w)
	}
}

// A long request says in its alert that it goes on.
func TestPermissionBodyMarksItsCut(t *testing.T) {
	request := func(s string) string {
		v, _ := texttest.String(PermissionBody(s), "request")
		return v
	}
	if got := request("Bash ls"); got != "Bash ls" {
		t.Errorf("short request %q", got)
	}
	if got := []rune(request(strings.Repeat("x", 5000))); len(got) != 1000 || got[999] != '…' {
		t.Errorf("long request of %d characters, want 1000 with the mark", len(got))
	}
}
