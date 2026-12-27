// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package autonomy

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/session"
)

// The decision inbox's rules.

func newDecisionID() string { return ids.UpperUUID() }

func intp(i int) *int { return &i }

func choice(title, session string, when time.Time, urgency DecisionUrgency) Decision {
	return Decision{
		ID: newDecisionID(), Kind: DecisionChoice, Title: title, Context: "Telemetría del sensor",
		Options:        []DecisionOption{{Label: "MQTT"}, {Label: "HTTPS", Detail: "Más simple"}},
		Recommendation: intp(1), Cause: DecisionCause{SessionID: session}, Urgency: urgency, Status: StatusOpen, CreatedAt: when,
	}
}

// userAction is an open action of session (if any) with cause, whose
// session is session's when it names none.
func userAction(title, session string, when time.Time, cause DecisionCause) Decision {
	if cause.SessionID == "" {
		cause.SessionID = session
	}
	return Decision{ID: newDecisionID(), Kind: DecisionAction, Title: title,
		Cause: cause, Urgency: UrgencyNormal, Status: StatusOpen, CreatedAt: when}
}

func mustPost(t *testing.T, b *DecisionBook, d Decision) (Decision, bool) {
	t.Helper()
	got, isNew, err := b.Post(d)
	if err != nil {
		t.Fatalf("post %q: %v", d.Title, err)
	}
	return got, isNew
}

func TestDecisionValidation(t *testing.T) {
	var b DecisionBook
	one := choice("¿MQTT o HTTPS?", "", t0, UrgencyNormal)
	one.Options = one.Options[:1]
	badPick := choice("¿MQTT o HTTPS?", "", t0, UrgencyNormal)
	badPick.Recommendation = intp(7)
	long := choice("¿MQTT o HTTPS?", "", t0, UrgencyNormal)
	long.Context = strings.Repeat("x", 601)
	withOptions := userAction("Aprobar el permiso", "", t0, DecisionCause{})
	withOptions.Options = []DecisionOption{{Label: "A"}, {Label: "B"}}
	blankLabel := choice("¿MQTT o HTTPS?", "", t0, UrgencyNormal)
	blankLabel.Options[1].Label = "  "
	six := choice("¿Cuál?", "", t0, UrgencyNormal)
	six.Options = []DecisionOption{{Label: "1"}, {Label: "2"}, {Label: "3"}, {Label: "4"}, {Label: "5"}, {Label: "6"}}
	noTitle := choice("   ", "", t0, UrgencyNormal)
	longTitle := choice(strings.Repeat("t", 201), "", t0, UrgencyNormal)
	longTopic := choice("¿Cuál?", "", t0, UrgencyNormal)
	longTopic.Topic = strings.Repeat("t", 41)
	// The limit is the title kept, headed by its topic.
	longWithTopic := choice(strings.Repeat("t", 190), "", t0, UrgencyNormal)
	longWithTopic.Topic = "MCP por proyecto"
	for name, d := range map[string]Decision{
		"one option": one, "bad pick": badPick, "long context": long, "action with options": withOptions,
		"blank label": blankLabel, "six options": six, "no title": noTitle, "long title": longTitle,
		"long topic": longTopic, "long title with its topic": longWithTopic,
	} {
		_, _, err := b.Post(d)
		var de *DecisionError
		if !errors.As(err, &de) {
			t.Errorf("%s: posted, want refused (err %v)", name, err)
		}
	}
	if len(b.Items) != 0 {
		t.Fatalf("refused items were kept: %d", len(b.Items))
	}
	// 600 characters of accented text are not 600 bytes.
	ok := choice("¿MQTT o HTTPS?", "", t0, UrgencyNormal)
	ok.Context = strings.Repeat("é", 600)
	if _, isNew := mustPost(t, &b, ok); !isNew {
		t.Fatal("a valid decision is not new")
	}
	if _, isNew := mustPost(t, &b, userAction("Aprobar el permiso", "", t0, DecisionCause{})); !isNew {
		t.Fatal("a valid action is not new")
	}
}

func TestDecisionDedupe(t *testing.T) {
	var b DecisionBook
	first, isNew := mustPost(t, &b, choice("¿MQTT o HTTPS?", "s1", t0, UrgencyNormal))
	again := choice("  ¿mqtt o https?  ", "S1", at(time.Minute), UrgencyBlocking)
	again.Context = "Contexto nuevo"
	second, isNew2 := mustPost(t, &b, again)
	if !isNew || isNew2 {
		t.Fatalf("isNew %v, %v; want true, false", isNew, isNew2)
	}
	if second.ID != first.ID || len(b.Items) != 1 || b.Items[0].Context != "Contexto nuevo" || b.Items[0].Urgency != UrgencyBlocking {
		t.Fatalf("not updated in place: %+v", b.Items)
	}
	if !second.CreatedAt.Equal(t0) {
		t.Fatalf("the update moved created_at to %v", second.CreatedAt)
	}
	// Another origin is another item.
	if _, isNew := mustPost(t, &b, choice("¿MQTT o HTTPS?", "s2", t0, UrgencyNormal)); !isNew {
		t.Fatal("another session's question was merged")
	}
	// An answered one is not reused.
	if _, err := b.Answer(first.ID, DecisionAnswer{OptionIndex: intp(0), At: t0, Device: "Mac"}); err != nil {
		t.Fatal(err)
	}
	if _, isNew := mustPost(t, &b, choice("¿MQTT o HTTPS?", "s1", t0, UrgencyNormal)); !isNew {
		t.Fatal("a closed item was reopened")
	}
}

func TestDecisionAnswers(t *testing.T) {
	var b DecisionBook
	d, _ := mustPost(t, &b, choice("¿MQTT o HTTPS?", "", t0, UrgencyNormal))
	if _, err := b.Answer(d.ID, DecisionAnswer{At: t0, Device: "Mac"}); err == nil {
		t.Fatal("an empty answer was taken")
	}
	if _, err := b.Answer(d.ID, DecisionAnswer{OptionIndex: intp(5), At: t0, Device: "Mac"}); err == nil {
		t.Fatal("option 5 was taken")
	}
	got, err := b.Answer(strings.ToLower(d.ID), DecisionAnswer{OptionIndex: intp(1), Text: "con TLS", At: at(10 * time.Second), Device: "iPhone"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusAnswered || got.AnswerSummary() != "HTTPS — con TLS" || !got.ClosedAt.Equal(at(10*time.Second)) {
		t.Fatalf("answered: %+v (%q)", got, got.AnswerSummary())
	}
	if _, err := b.Answer(d.ID, DecisionAnswer{OptionIndex: intp(0), At: t0, Device: "Mac"}); err == nil || !strings.Contains(err.Error(), "already answered") {
		t.Fatalf("second answer: %v", err)
	}
	if _, err := b.Withdraw(d.ID, "x", t0); err == nil {
		t.Fatal("withdrew an answered item")
	}
	if ids := idsOf(b.Undelivered()); !slices.Equal(ids, []string{d.ID}) {
		t.Fatalf("undelivered %v", ids)
	}
	b.MarkDelivered([]string{strings.ToLower(d.ID)}, at(20*time.Second))
	if len(b.Undelivered()) != 0 {
		t.Fatal("still undelivered after MarkDelivered")
	}
	// An action is answered by «Done», with nothing else.
	a, _ := mustPost(t, &b, userAction("Firmar", "", t0, DecisionCause{}))
	if _, err := b.Answer(a.ID, DecisionAnswer{At: t0, Device: "Mac"}); err != nil {
		t.Fatalf("«Done»: %v", err)
	}
	if _, err := b.Answer("nope", DecisionAnswer{At: t0}); err == nil {
		t.Fatal("answered an unknown id")
	}
}

func TestDecisionWithdrawResolve(t *testing.T) {
	var b DecisionBook
	a, _ := mustPost(t, &b, choice("A", "", t0, UrgencyNormal))
	c, _ := mustPost(t, &b, choice("C", "", t0, UrgencyNormal))
	w, err := b.Withdraw(a.ID, "ya no hace falta", at(time.Minute))
	if err != nil || w.Status != StatusWithdrawn || w.ClosedReason != "ya no hace falta" {
		t.Fatalf("withdraw: %+v %v", w, err)
	}
	r, err := b.Resolve(c.ID, "the permission was answered", at(time.Minute))
	if err != nil || r.Status != StatusResolved {
		t.Fatalf("resolve: %+v %v", r, err)
	}
	if len(b.Open()) != 0 || len(b.Undelivered()) != 0 {
		t.Fatal("closed items are open or undelivered")
	}
}

func idsOf(ds []Decision) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.ID
	}
	return out
}

func TestDecisionOrder(t *testing.T) {
	var b DecisionBook
	normal, _ := mustPost(t, &b, choice("Normal", "", t0, UrgencyNormal))
	blocking, _ := mustPost(t, &b, choice("Bloquea", "", at(time.Minute), UrgencyBlocking))
	if got := idsOf(b.Open()); !slices.Equal(got, []string{blocking.ID, normal.ID}) {
		t.Fatalf("open %v", got)
	}
}

func TestDecisionPrune(t *testing.T) {
	var b DecisionBook
	withdrawn, _ := mustPost(t, &b, choice("Retirada", "", t0, UrgencyNormal))
	if _, err := b.Withdraw(withdrawn.ID, "ya no", t0); err != nil {
		t.Fatal(err)
	}
	undelivered, _ := mustPost(t, &b, choice("Sin entregar", "", t0, UrgencyNormal))
	if _, err := b.Answer(undelivered.ID, DecisionAnswer{OptionIndex: intp(0), At: t0, Device: "Mac"}); err != nil {
		t.Fatal(err)
	}
	delivered, _ := mustPost(t, &b, choice("Entregada", "", t0, UrgencyNormal))
	if _, err := b.Answer(delivered.ID, DecisionAnswer{OptionIndex: intp(0), At: t0, Device: "Mac"}); err != nil {
		t.Fatal(err)
	}
	b.MarkDelivered([]string{delivered.ID}, t0)
	open, _ := mustPost(t, &b, choice("Abierta", "", t0, UrgencyNormal))
	if b.Prune(at(29 * 24 * time.Hour)) {
		t.Fatal("pruned before 30 days")
	}
	if !b.Prune(at(31 * 24 * time.Hour)) {
		t.Fatal("nothing pruned after 31 days")
	}
	got := idsOf(b.Items)
	slices.Sort(got)
	want := []string{undelivered.ID, open.ID}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("kept %v, want %v", got, want)
	}
}

func TestDecisionAnswersMessage(t *testing.T) {
	var b DecisionBook
	d, _ := mustPost(t, &b, choice("¿MQTT o HTTPS?", "", t0, UrgencyNormal))
	a, _ := mustPost(t, &b, userAction("Aprobar el permiso", "", t0, DecisionCause{}))
	if _, err := b.Answer(d.ID, DecisionAnswer{OptionIndex: intp(1), At: t0, Device: "iPhone"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Answer(a.ID, DecisionAnswer{At: at(time.Second), Device: "Mac"}); err != nil {
		t.Fatal(err)
	}
	text := DecisionAnswersMessage(b.Undelivered())
	for _, want := range []string{
		"[KoeCode] The user answered 2 items of the decision inbox:\n",
		"- «¿MQTT o HTTPS?» (decision " + d.ID + ") — the user answered: HTTPS (from iPhone)",
		"- «Aprobar el permiso» (decision " + a.ID + ") — the user marked as done (from Mac)",
		"\n\nAct on it now: pass the answer to the session that needs it, or carry it out yourself. It is the user's own answer, recorded by KoeCode.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("message lacks %q:\n%s", want, text)
		}
	}
	one := DecisionAnswersMessage(b.Undelivered()[:1])
	if !strings.HasPrefix(one, "[KoeCode] The user answered from the decision inbox:\n") {
		t.Fatalf("one answer: %s", one)
	}
}

func TestApprovedSeries(t *testing.T) {
	series := func() Decision {
		d := choice("¿Lanzo los planes 4 y 5?", "", t0, UrgencyNormal)
		d.Options = SeriesOptions()
		d.Series = []string{"koewire", "p5"}
		return d
	}
	var b DecisionBook
	d, _ := mustPost(t, &b, series())
	if len(b.ApprovedSeries()) != 0 {
		t.Fatal("approved while open")
	}
	if _, err := b.Answer(d.ID, DecisionAnswer{OptionIndex: intp(1), At: t0, Device: "Mac"}); err != nil {
		t.Fatal(err)
	}
	if len(b.ApprovedSeries()) != 0 {
		t.Fatal("option 1 approved the series")
	}
	var other DecisionBook
	d2, _ := mustPost(t, &other, series())
	if _, err := other.Answer(d2.ID, DecisionAnswer{OptionIndex: intp(0), At: t0, Device: "Mac"}); err != nil {
		t.Fatal(err)
	}
	if got := other.ApprovedSeries(); len(got) != 1 || !slices.Equal(got[0], []string{"koewire", "p5"}) {
		t.Fatalf("approved %v", got)
	}
}

// A topic heads the title kept, once: a title Koe already started with it
// (case aside) is not headed again, and an update of the open item keeps
// the topic. Without a topic the title stays as Koe wrote it.
func TestDecisionTopicHeadsTheTitle(t *testing.T) {
	var b DecisionBook
	post := func(topic, title string) (Decision, bool) {
		d := choice(title, "", t0, UrgencyNormal)
		d.Topic = topic
		return mustPost(t, &b, d)
	}
	got, _ := post("  MCP por proyecto ", "¿Dónde se guardan?")
	if got.Topic != "MCP por proyecto" || got.Title != "MCP por proyecto: ¿Dónde se guardan?" {
		t.Fatalf("posted = %q / %q", got.Topic, got.Title)
	}
	if again, isNew := post("MCP por proyecto", "mcp por proyecto: ¿dónde se guardan?"); isNew || again.ID != got.ID || again.Title != got.Title {
		t.Fatalf("the same item headed by its topic: new %v, %q", isNew, again.Title)
	}
	// Asked again without the topic, the open item keeps it.
	if again, isNew := post("", "MCP por proyecto: ¿Dónde se guardan?"); isNew || again.Topic != "MCP por proyecto" {
		t.Fatalf("updated without a topic: new %v, topic %q", isNew, again.Topic)
	}
	if plain, _ := post("", "¿Recupero mi conversación?"); plain.Topic != "" || plain.Title != "¿Recupero mi conversación?" {
		t.Fatalf("no topic = %q / %q", plain.Topic, plain.Title)
	}
	// One kept without a topic, asked again with one, is the same item: it
	// takes the topic and alerts no one again.
	if again, isNew := post("Conversación", "¿Recupero mi conversación?"); isNew || again.Topic != "Conversación" || again.Title != "Conversación: ¿Recupero mi conversación?" {
		t.Errorf("asked again with a topic: new %v, %q / %q", isNew, again.Topic, again.Title)
	}
	// Another topic is another matter, even with the same question: it does
	// not hide the first.
	if other, isNew := post("Recetas 2.4", "¿Dónde se guardan?"); !isNew || other.ID == got.ID || other.Title != "Recetas 2.4: ¿Dónde se guardan?" {
		t.Errorf("another topic, same question: new %v, %q", isNew, other.Title)
	}
	if n := len(b.Open()); n != 3 {
		t.Fatalf("open items = %d, want 3", n)
	}
	for _, c := range []struct{ topic, title, want string }{
		{"Web", "Web: revisa la portada", "revisa la portada"},
		{"Web", "web:  revisa la portada", "revisa la portada"},
		{"Web", "Revisa la web", "Revisa la web"},
		{"Web", "Web: ", "Web: "},
		{"", "Web: revisa la portada", "Web: revisa la portada"},
	} {
		if got := TitleWithoutTopic(c.topic, c.title); got != c.want {
			t.Errorf("TitleWithoutTopic(%q, %q) = %q, want %q", c.topic, c.title, got, c.want)
		}
	}
}

// The book's copies never share memory with what it keeps.
func TestDecisionBookCopies(t *testing.T) {
	var b DecisionBook
	d, _ := mustPost(t, &b, choice("A", "", t0, UrgencyNormal))
	d.Options[0].Label = "changed"
	got, _ := b.Item(d.ID)
	if got.Options[0].Label != "MQTT" {
		t.Fatal("Post's result shares options with the book")
	}
	open := b.Open()
	open[0].Options[0].Label = "changed"
	if got, _ := b.Item(d.ID); got.Options[0].Label != "MQTT" {
		t.Fatal("Open shares options with the book")
	}
}

func TestDecisionJSONRoundTrip(t *testing.T) {
	var b DecisionBook
	d := choice("¿MQTT o HTTPS?", "s1", t0, UrgencyBlocking)
	d.Cause = DecisionCause{SessionID: "s1", Request: RequestQuestion, PlanID: "p1"}
	d.Series = []string{"p1"}
	mustPost(t, &b, d)
	if _, err := b.Answer(d.ID, DecisionAnswer{OptionIndex: intp(0), At: at(time.Minute), Device: "Sam's iPhone"}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var back DecisionBook
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(back)
	if string(raw) != string(again) {
		t.Fatalf("round trip changed it:\n%s\n%s", raw, again)
	}
	for _, key := range []string{`"option_index":0`, `"cause":{"session_id":"s1","request":"question","plan_id":"p1"}`, `"closed_at"`, `"urgency":"blocking"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON lacks %s: %s", key, raw)
		}
	}
}

// The plan's four ends close an item about it, each with its
// reason; a going plan keeps it open.
func TestAutoResolvePlan(t *testing.T) {
	plans := map[string]PlanFate{"p1": PlanGoing, "p2": PlanAborted, "p3": PlanArchived}
	facts := ResolveFacts{Plan: func(id string) (PlanFate, bool) { f, ok := plans[id]; return f, ok }}
	var b DecisionBook
	mustPost(t, &b, userAction("Revisar el plan", "", t0, DecisionCause{PlanID: "p1"}))
	var r AutoResolver
	if got, _ := r.Check(b.Open(), facts); len(got) != 0 {
		t.Fatalf("resolved a going plan: %v", got)
	}
	plans["p1"] = PlanMerged
	if got, _ := r.Check(b.Open(), facts); len(got) != 1 || got[0].Reason != "the plan was integrated" {
		t.Fatalf("merged: %v", got)
	}
	var b2 DecisionBook
	mustPost(t, &b2, userAction("Abortado", "", t0, DecisionCause{PlanID: "p2"}))
	mustPost(t, &b2, userAction("Archivado", "", t0, DecisionCause{PlanID: "p3"}))
	mustPost(t, &b2, userAction("Borrado", "", t0, DecisionCause{PlanID: "p9"}))
	got, _ := r.Check(b2.Open(), facts)
	reasons := make([]string, len(got))
	for i, g := range got {
		reasons[i] = g.Reason
	}
	if want := []string{"the plan was aborted", "the plan was archived", "the plan was deleted"}; !slices.Equal(reasons, want) {
		t.Fatalf("ends: %q, want %q", reasons, want)
	}
}

// An item with no cause, or only a session that exists, stays open.
func TestAutoResolveSessionCause(t *testing.T) {
	facts := ResolveFacts{Session: func(id string) (session.OpenRequests, bool) {
		return session.OpenRequests{Running: false}, id == "s1"
	}}
	var b DecisionBook
	mustPost(t, &b, userAction("Sin causa", "", t0, DecisionCause{}))
	mustPost(t, &b, userAction("De la sesión", "s1", t0, DecisionCause{}))
	gone, _ := mustPost(t, &b, userAction("Borrada", "s9", t0, DecisionCause{}))
	var r AutoResolver
	got, _ := r.Check(b.Open(), facts)
	if len(got) != 1 || got[0].ID != gone.ID || got[0].Reason != "the session no longer exists" {
		t.Fatalf("got %v, want only the deleted session's item", got)
	}
}

// An item saved before causes existed is read with its session_id and
// resolves_when as its cause; reminded_at is dropped.
func TestDecisionReadsAnOlderBook(t *testing.T) {
	raw := `{"items":[
	{"id":"A","kind":"action","title":"Permiso","context":"","session_id":"s1","resolves_when":{"event":"permissionAnswered","target":"s1","request_id":"tu_1"},"urgency":"normal","status":"open","created_at":"2026-11-01T10:00:00Z","reminded_at":"2026-11-01T11:00:00Z"},
	{"id":"B","kind":"action","title":"Plan","context":"","resolves_when":{"event":"planMerged","target":"p1"},"urgency":"normal","status":"open","created_at":"2026-11-01T10:00:00Z"},
	{"id":"C","kind":"action","title":"Sesión","context":"","session_id":"s2","urgency":"normal","status":"open","created_at":"2026-11-01T10:00:00Z"}]}`
	var b DecisionBook
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		t.Fatal(err)
	}
	want := map[string]DecisionCause{
		"A": {SessionID: "s1", Request: RequestPermission, RequestID: new("tu_1")},
		"B": {PlanID: "p1"},
		"C": {SessionID: "s2"},
	}
	for id, c := range want {
		got, ok := b.Item(id)
		if !ok || !reflect.DeepEqual(got.Cause, c) {
			t.Errorf("%s: cause %+v, want %+v", id, got.Cause, c)
		}
	}
	again, _ := json.Marshal(b)
	for _, gone := range []string{"resolves_when", "reminded_at", `"session_id":"s2","urgency"`} {
		if strings.Contains(string(again), gone) {
			t.Errorf("written again with %s: %s", gone, again)
		}
	}
}
