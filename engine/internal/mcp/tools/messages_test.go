// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	msgCaller   = "0c000000-0000-4000-8000-000000000001"
	msgCodex    = "0c000000-0000-4000-8000-000000000002"
	msgOpen     = "0c000000-0000-4000-8000-000000000003"
	msgOld      = "0c000000-0000-4000-8000-000000000004"
	msgStopped  = "0c000000-0000-4000-8000-000000000005"
	msgKoe      = "0c000000-0000-4000-8000-000000000006"
	msgACP      = "0c000000-0000-4000-8000-000000000007"
	msgShell    = "0c000000-0000-4000-8000-000000000008"
	msgProjWeb  = "0c000000-0000-4000-8000-0000000000aa"
	msgProjShop = "0c000000-0000-4000-8000-0000000000bb"
)

// messageRig is the message tools over a real messages.Service whose
// deliveries a test records and answers.
type messageRig struct {
	tools *Tools
	live  *liveSessions
	svc   *messages.Service

	mu        sync.Mutex
	delivered []string // "target id: text"
	origins   []provenance.Origin
	msgIDs    []string
	notNow    session.NotNow
	// hold, when set, holds every session's gate for it (a question open:
	// session.HoldAwaiting), whatever notNow says.
	hold session.InputHolds
	// The input gate's and the turns' watchers.
	inputs []func(string)
	turns  []func(session.TurnEnded)
}

// CanTakeInput is the rig's gate: every session holds while notNow is set.
func (r *messageRig) CanTakeInput(string) session.InputHolds {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hold != 0 {
		return r.hold
	}
	if r.notNow != "" {
		return session.HoldTurn
	}
	return 0
}

func (r *messageRig) WatchInput(fn func(string)) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inputs = append(r.inputs, fn)
	return func() {}
}

func (r *messageRig) WatchTurns(fn func(session.TurnEnded)) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.turns = append(r.turns, fn)
	return func() {}
}

// setNotNow changes what every delivery answers, and the gate with it,
// raising the gate's change signal for id.
func (r *messageRig) setNotNow(id string, n session.NotNow) {
	r.mu.Lock()
	r.notNow = n
	fns := slices.Clone(r.inputs)
	r.mu.Unlock()
	for _, fn := range fns {
		fn(id)
	}
}

// setHold holds every session's gate for h (0: lets it go), raising the
// gate's change signal for id.
func (r *messageRig) setHold(id string, h session.InputHolds) {
	r.mu.Lock()
	r.hold = h
	fns := slices.Clone(r.inputs)
	r.mu.Unlock()
	for _, fn := range fns {
		fn(id)
	}
}

// endLastTurn ends the turn of the last message delivered to id.
func (r *messageRig) endLastTurn(id string) {
	r.mu.Lock()
	last := r.msgIDs[len(r.msgIDs)-1]
	fns := slices.Clone(r.turns)
	r.mu.Unlock()
	for _, fn := range fns {
		fn(session.TurnEnded{SessionID: id, MessageIDs: []string{last}, Outcome: session.OutcomeFinished})
	}
}

func newMessageRig(t *testing.T, opts ...func(*messages.Config)) *messageRig {
	t.Helper()
	msgCaps := []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging}
	agent := func(id, name, projectID string, kind koewire.AgentProvider, caps []koewire.ProviderCapability) koewire.Session {
		s := koewire.Session{ID: id, Name: name, Kind: koewire.SessionKindAgent, Provider: &kind, ProviderCapabilities: caps,
			Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle, ActiveSubagentIDs: []string{}}
		if projectID != "" {
			s.ProjectID = &projectID
		}
		return s
	}
	stopped := agent(msgStopped, "sleepy", "", koewire.AgentProviderClaudeCode, msgCaps)
	stopped.Status = koewire.SessionStatusStopped
	koe := agent(msgKoe, "Koe", "", koewire.AgentProviderClaudeCode, msgCaps)
	koe.IsOrchestrator = true
	acp := agent(msgACP, "gem", "", koewire.AgentProviderAcp, msgCaps)
	acp.Agent = new("gemini")
	acp.Activity = koewire.SessionActivityWorking
	live := &liveSessions{
		sessions: []koewire.Session{
			agent(msgCaller, "caller", msgProjWeb, koewire.AgentProviderClaudeCode, msgCaps),
			// Two sessions called worker, in two projects.
			agent(msgCodex, "worker", msgProjWeb, koewire.AgentProviderCodex, msgCaps),
			agent(msgOpen, "Worker", msgProjShop, koewire.AgentProviderOpencode, msgCaps),
			// An agent that cannot take messages.
			agent(msgOld, "old", "", koewire.AgentProviderCodex, []koewire.ProviderCapability{koewire.ProviderCapabilityResume}),
			stopped, koe, acp,
			{ID: msgShell, Name: "shell", Kind: koewire.SessionKindShell, Status: koewire.SessionStatusRunning, ActiveSubagentIDs: []string{}},
		},
		projects: []koewire.Project{{ID: msgProjWeb, Name: "Web"}, {ID: msgProjShop, Name: "Shop"}},
	}
	r := &messageRig{live: live}
	cfg := messages.Config{Sessions: live, Input: r, Deliver: func(_ context.Context, id string, d session.Delivery) (session.NotNow, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.notNow != "" {
			return r.notNow, nil
		}
		r.delivered = append(r.delivered, id+": "+d.Text)
		r.origins = append(r.origins, d.Origin)
		r.msgIDs = append(r.msgIDs, d.ID)
		return "", nil
	}}
	for _, o := range opts {
		o(&cfg)
	}
	svc, err := messages.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	svc.Start()
	t.Cleanup(svc.Close)
	r.tools = New(Deps{Sessions: live, Messages: svc})
	t.Cleanup(r.tools.Close)
	return r
}

func (r *messageRig) send(role catalog.Role, to, message string) *koewire.McpCallResult {
	return r.tools.Run(Call{Ctx: context.Background(), Session: msgCaller, Role: role}, "send_message", Args{"to": to, "message": message})
}

// send_message delivers to a session of any agent, by its name or
// project/name, marked as the caller's; a busy one queues it. Without
// Koe's step (koesend_test), nobody's send follows its target.
func TestSendMessage(t *testing.T) {
	r := newMessageRig(t)
	res := r.send(catalog.RoleStandard, "Web/worker", "the API changed")
	if isError(res) || !strings.Contains(text(res), "delivered to session 'worker'") {
		t.Fatalf("delivered: %s", text(res))
	}
	r.mu.Lock()
	if !slices.Equal(r.delivered, []string{msgCodex + ": the API changed"}) ||
		r.origins[0].Kind != provenance.KindSession || r.origins[0].SenderID != msgCaller || r.origins[0].SenderName != "caller" {
		t.Errorf("deliveries %v, origins %+v", r.delivered, r.origins)
	}
	r.mu.Unlock()

	// Koe writes to the ACP session by its name.
	if res := r.send(catalog.RoleOrchestrator, "@GEM", "how is it going?"); isError(res) {
		t.Fatalf("koe: %s", text(res))
	}

	// A busy target: queued.
	r.setNotNow(msgOpen, session.NotNowBusy)
	res = r.send(catalog.RoleOrchestrator, "Shop/Worker", "later")
	if isError(res) || !strings.Contains(text(res), "The message is queued") || !strings.Contains(text(res), "never expires") {
		t.Fatalf("queued: %s", text(res))
	}
}

// What send_message refuses, with why, and nothing delivered:
// an empty message, the caller itself, an ambiguous name (with the form of
// each candidate), an unknown one, a target without the capability, a
// stopped one, and a caller that is no session.
func TestSendMessageRejections(t *testing.T) {
	r := newMessageRig(t)
	for _, c := range []struct{ to, message, want string }{
		{"worker", "   ", "Failed to send message: the message is empty"},
		{"caller", "hi", "Failed to send message: that is your own session"},
		{"worker", "hi", "'worker' names more than one session; send it again to one of: 'Web/worker', 'Shop/Worker'"},
		{"nobody", "hi", "no session of this engine is called 'nobody'. Call list_recipients"},
		{"old", "hi", "session 'old' cannot receive messages from other sessions (its agent, codex, does not support them)"},
		{"sleepy", "hi", "session 'sleepy' is stopped and sending never starts it. Start it with open_session (open: false)"},
		{"shell", "hi", "session 'shell' has no agent to receive messages"},
	} {
		res := r.send(catalog.RoleOrchestrator, c.to, c.message)
		if !isError(res) || !strings.Contains(text(res), c.want) {
			t.Errorf("to %q, %q: %s", c.to, c.message, text(res))
		}
	}
	if res := r.tools.Run(Call{Ctx: context.Background(), Job: "job-1", Role: catalog.RoleStandard}, "send_message", Args{"to": "worker", "message": "hi"}); !isError(res) || !strings.Contains(text(res), "only a session can send messages") {
		t.Errorf("no session: %s", text(res))
	}
	if res := r.tools.Run(Call{Ctx: context.Background(), Session: msgCaller}, "send_message", Args{"message": "hi"}); text(res) != "Missing required parameter: to" {
		t.Errorf("no recipient: %s", text(res))
	}
	if len(r.delivered) != 0 {
		t.Errorf("delivered %v", r.delivered)
	}
	// Without the messages service the tool says so.
	tl := New(Deps{Sessions: &liveSessions{}})
	defer tl.Close()
	if res := tl.Run(Call{Ctx: context.Background(), Session: msgCaller}, "send_message", Args{"to": "x", "message": "y"}); !isError(res) || !strings.Contains(text(res), "not available") {
		t.Errorf("no service: %s", text(res))
	}
}

// list_recipients lists only this engine's sessions that take messages,
// without the caller, each with the form that names it alone, its project,
// agent and state (the classifier's four fields, never the raw
// activity), and Claude Code's with their native address but Koe,
// which is written to with send_message only.
func TestListRecipients(t *testing.T) {
	r := newMessageRig(t)
	res := r.tools.Run(Call{Ctx: context.Background(), Session: msgCaller}, "list_recipients", Args{})
	if isError(res) {
		t.Fatal(text(res))
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(text(res)), &got); err != nil {
		t.Fatalf("%v: %s", err, text(res))
	}
	want := []map[string]any{
		{"to": "Web/worker", "name": "worker", "project": "Web", "agent": "codex", "state": "idle", "queued_messages": 0},
		{"to": "Shop/Worker", "name": "Worker", "project": "Shop", "agent": "opencode", "state": "idle", "queued_messages": 0},
		{"to": "sleepy", "name": "sleepy", "agent": "claude_code", "state": "stopped", "queued_messages": 0, "claude_code_address": "sleepy"},
		{"to": "Koe", "name": "Koe", "agent": "claude_code", "state": "idle", "queued_messages": 0, "is_orchestrator": true},
		{"to": "gem", "name": "gem", "agent": "gemini", "state": "working", "queued_messages": 0},
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Errorf("recipients\n%s\nwant\n%s", a, b)
	}
	// Each `to` names its session alone for send_message.
	for _, d := range got {
		if res := r.send(catalog.RoleStandard, d["to"].(string), "ping"); d["state"] != "stopped" && isError(res) {
			t.Errorf("%v: %s", d["to"], text(res))
		}
	}

	// Alone in the engine: nobody to write to.
	tl := New(Deps{Sessions: &liveSessions{sessions: []koewire.Session{{ID: msgCaller, Name: "caller", Kind: koewire.SessionKindAgent,
		ProviderCapabilities: []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging}}}}})
	defer tl.Close()
	if res := tl.Run(Call{Ctx: context.Background(), Session: msgCaller}, "list_recipients", Args{}); text(res) != "No other session of this engine can receive messages." {
		t.Errorf("alone: %s", text(res))
	}
}

// A sender sees its own messages waiting for each recipient in
// list_recipients (their ids, what they wait for, an excerpt) and takes
// one back with withdraw_message while it waits; send_message's queued
// answer gives the id too. Another session's messages are not shown to it
// nor withdrawn by it.
func TestWithdrawMessage(t *testing.T) {
	r := newMessageRig(t)
	r.setNotNow(msgOpen, session.NotNowBusy)
	res := r.send(catalog.RoleStandard, "Shop/Worker", "first")
	if isError(res) || !strings.Contains(text(res), "withdraw_message") {
		t.Fatalf("queued: %s", text(res))
	}
	r.send(catalog.RoleStandard, "Shop/Worker", "second")
	waiting := func(caller string) []map[string]any {
		t.Helper()
		res := r.tools.Run(Call{Ctx: context.Background(), Session: caller}, "list_recipients", Args{})
		var got []map[string]any
		if err := json.Unmarshal([]byte(text(res)), &got); err != nil {
			t.Fatalf("%v: %s", err, text(res))
		}
		for _, d := range got {
			if d["to"] == "Shop/Worker" {
				w, _ := d["your_waiting_messages"].([]any)
				out := make([]map[string]any, len(w))
				for i, m := range w {
					out[i] = m.(map[string]any)
				}
				return out
			}
		}
		t.Fatal("no Shop/Worker")
		return nil
	}
	mine := waiting(msgCaller)
	if len(mine) != 2 || mine[0]["excerpt"] != "first" || mine[1]["excerpt"] != "second" || mine[0]["message_id"] == "" || mine[0]["waits_for"] == "" {
		t.Fatalf("waiting: %v", mine)
	}
	if theirs := waiting(msgCodex); len(theirs) != 0 {
		t.Fatalf("another session sees the caller's messages: %v", theirs)
	}
	id := mine[0]["message_id"].(string)
	withdraw := func(caller, id string) *koewire.McpCallResult {
		return r.tools.Run(Call{Ctx: context.Background(), Session: caller}, "withdraw_message", Args{"message_id": id})
	}
	if res := withdraw(msgCodex, id); !isError(res) || !strings.Contains(text(res), "no message of yours") {
		t.Fatalf("another session withdrew it: %s", text(res))
	}
	if res := withdraw(msgCaller, id); isError(res) || !strings.Contains(text(res), "'Worker'") || !strings.Contains(text(res), "first") {
		t.Fatalf("withdraw: %s", text(res))
	}
	if res := withdraw(msgCaller, id); !isError(res) {
		t.Fatalf("withdrawn twice: %s", text(res))
	}
	if mine := waiting(msgCaller); len(mine) != 1 || mine[0]["excerpt"] != "second" {
		t.Fatalf("waiting after the withdrawal: %v", mine)
	}
	if res := r.tools.Run(Call{Ctx: context.Background(), Session: msgCaller}, "withdraw_message", Args{}); text(res) != "Missing required parameter: message_id" {
		t.Errorf("no id: %s", text(res))
	}
}

type recipientReads struct {
	fakeSessions
	lists, lookups int
}

func (r *recipientReads) Projects() []koewire.Project {
	r.lists++
	return r.projects
}

func (r *recipientReads) Project(id string) (koewire.Project, bool) {
	r.lookups++
	return r.fakeSessions.Project(id)
}

func TestRecipientReads(t *testing.T) {
	r := &recipientReads{}
	r.projects = []koewire.Project{{ID: "a", Name: "Web"}, {ID: "b", Name: "Shop"}}
	r.sessions = []koewire.Session{
		{ID: "ID1", Name: "Σ", ProjectID: new("a")},
		{ID: "ID2", Name: "ς", ProjectID: new("b")},
		{ID: "ID3", Name: "σ"},
		{ID: "ID4", Name: "other", ProjectID: new("a")},
		// Hidden sessions also participate in disambiguation.
		{ID: "hidden", Name: "WEB/σ"},
	}
	for i := range r.sessions[:4] {
		r.sessions[i].Kind = koewire.SessionKindAgent
		r.sessions[i].ProviderCapabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging}
	}
	tl := &Tools{deps: Deps{Sessions: r}}
	res, err := tl.listRecipients(Call{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ To string }
	if err := json.Unmarshal([]byte(text(res)), &rows); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, row := range rows {
		got = append(got, row.To)
	}
	if !slices.Equal(got, []string{"id1", "Shop/ς", "id3", "other"}) {
		t.Fatalf("addresses: %q", got)
	}
	if r.lists != 1 || r.lookups != 0 {
		t.Fatalf("listing read %d project lists and %d projects", r.lists, r.lookups)
	}
	matches := session.ResolveRecipient(r.sessions, r, "σ").Candidates
	if len(matches) != 3 {
		t.Fatalf("candidates: %+v", matches)
	}
	for i, c := range matches {
		if c.Address != got[i] {
			t.Errorf("candidate %d: %s, listed %s", i, c.Address, got[i])
		}
	}
	if r.lookups != 2 {
		t.Fatalf("ambiguous resolution read %d projects, want one per project", r.lookups)
	}
}
