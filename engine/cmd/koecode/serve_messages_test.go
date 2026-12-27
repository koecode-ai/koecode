// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Messages between sessions, end to end: `koecode serve` runs sessions of
// Claude Code (fakeclaude), Codex (fakecodex), OpenCode (fakeopencode) and
// an ACP agent (fakeacp as Gemini), and the engine's messages service
// carries what one sends to another through each agent's own way in.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/testutil"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	fcscript "koecode.ai/engine/internal/testutil/fakeclaude/script"
	cxprovider "koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/fakekit"
	ocprovider "koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	ocscript "koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// messagesEngine is an engine with a session on each kind of agent.
type messagesEngine struct {
	r        *serveRun
	c        *testclient.KoeWire
	codexLog string
	toolsOut string                     // the MCP exchanges of the fakes' cases
	release  string                     // the file that ends Codex's long turn (longWork)
	answered string                     // the file that ends Codex's turn that asks OpenCode
	sessions map[string]koewire.Session // by agent: claude, codex, opencode, gemini
}

func startMessagesEngine(t *testing.T) *messagesEngine {
	t.Helper()
	// Codex and OpenCode are built while go is still in the PATH.
	dir := t.TempDir()
	e := &messagesEngine{toolsOut: filepath.Join(dir, "mcp.jsonl"), release: filepath.Join(dir, "release"), answered: filepath.Join(dir, "answered"), sessions: map[string]koewire.Session{}}
	cx, cxLog := cxprovider.New(t, "", turnCases(t, dir, "codex",
		fakekit.TurnCase{When: []string{askOpenCode}, Out: e.toolsOut, HoldAfter: e.answered,
			Calls: []fakekit.TurnCall{{Name: "send_message", Arguments: map[string]any{"to": "opencode-s", "message": question}}}},
		fakekit.TurnCase{When: []string{longWork}, Out: e.toolsOut, Hold: e.release}))
	oc, _ := ocprovider.New(t, "", ocscript.EnvEchoPrompts+"=1", turnCases(t, dir, "opencode", fakekit.TurnCase{When: []string{question}, Out: e.toolsOut,
		Calls: []fakekit.TurnCall{{Name: "send_message", Arguments: map[string]any{"to": "codex-s", "message": answer}}}}))
	e.codexLog = cxLog
	path := newAgentPath(t)
	path.install(t, "gemini", fakeacp.Script{})
	data, cwd := t.TempDir(), t.TempDir()
	e.r = startServeAt(t, data, cwd, fcscript.Script{}, path.hooks, cx, oc)
	e.c = e.r.dialKoeWire(t)
	clientJSON[koewire.Project](t, e.r, "project", "create", "Proyecto", cwd)
	e.sessions["claude"] = clientJSON[koewire.Session](t, e.r, "session", "create", "Proyecto", "--name", "claude-s")
	e.sessions["codex"] = clientJSON[koewire.Session](t, e.r, "session", "create", "Proyecto", "--name", "codex-s", "--provider", "codex")
	e.sessions["opencode"] = clientJSON[koewire.Session](t, e.r, "session", "create", "Proyecto", "--name", "opencode-s",
		"--provider", "opencode", "--model", ocprovider.Model)
	proj := client.Deref(e.sessions["claude"].ProjectID)
	e.sessions["gemini"] = createSession(t, e.c, &koewire.SessionCreateParams{ProjectID: proj, Name: ptrTo("gemini-s"), Agent: ptrTo("gemini")})
	e.waitReady(t)
	return e
}

// waitReady waits until every session of e is ready.
func (e *messagesEngine) waitReady(t *testing.T) {
	t.Helper()
	for agent, s := range e.sessions {
		waitShow(t, e.r, s.ID, agent+" ready", func(x koewire.Session) bool { return client.Ready(&x) })
	}
}

// addTwins gives e a second session of each kind of agent, under the key
// of the first with "2" (claude2, codex2…), so a session can write to
// another of its own kind.
func (e *messagesEngine) addTwins(t *testing.T) {
	t.Helper()
	proj := client.Deref(e.sessions["claude"].ProjectID)
	e.sessions["claude2"] = clientJSON[koewire.Session](t, e.r, "session", "create", "Proyecto", "--name", "claude-t")
	e.sessions["codex2"] = clientJSON[koewire.Session](t, e.r, "session", "create", "Proyecto", "--name", "codex-t", "--provider", "codex")
	e.sessions["opencode2"] = clientJSON[koewire.Session](t, e.r, "session", "create", "Proyecto", "--name", "opencode-t",
		"--provider", "opencode", "--model", ocprovider.Model)
	e.sessions["gemini2"] = createSession(t, e.c, &koewire.SessionCreateParams{ProjectID: proj, Name: ptrTo("gemini-t"), Agent: ptrTo("gemini")})
	e.waitReady(t)
}

// The exchange the fakes play through `koecode mcp`: Codex, told by its
// user, asks OpenCode with send_message, and OpenCode answers the same way.
const (
	askOpenCode = "Pregunta a opencode-s"
	question    = "¿Qué endpoint usas?"
	answer      = "Uso /api/v2"
	// longWork is a prompt whose Codex turn lasts until the test ends it.
	longWork = "Trabajo largo"
)

// turnCases is the environment of a fake that plays cases (a
// fakekit.TurnCase per prompt that holds its When).
func turnCases(t *testing.T, dir, agent string, cases ...fakekit.TurnCase) string {
	t.Helper()
	b, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, agent+"-cases.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return fakekit.EnvTurnCases + "=" + path
}

// isPeerFrom matches the chat item of a message from the session named
// sender with text.
func isPeerFrom(sender, text string) func(koewire.ChatItem) bool {
	return func(it koewire.ChatItem) bool {
		return it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindSession && !it.Peer.Outgoing &&
			client.Deref(it.Peer.SessionName) == sender && it.Peer.Text == text
	}
}

// isUserText matches a user item holding text.
func isUserText(text string) func(koewire.ChatItem) bool {
	return func(it koewire.ChatItem) bool { return it.User != nil && strings.Contains(it.User.Text, text) }
}

// send is what the send_message tool does for the session from.
func (e *messagesEngine) send(t *testing.T, from koewire.Session, to, text string) messages.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.r.engine.messages.Send(ctx, from.ID, to, text)
}

// Every kind of agent writes to every kind, its own included (to a second
// session of its kind), in both directions, by name: the 16 combinations.
// Each message is delivered or queued, reaches its target as a turn, and
// the target's chat shows it as a peer item of the sender's session with
// its name, never as the user's.
func TestServeMessagesAcrossAgents(t *testing.T) {
	e := startMessagesEngine(t)
	e.addTwins(t)
	agents := []string{"claude", "codex", "opencode", "gemini"}
	type sent struct{ from, to, text string }
	var all []sent
	for _, from := range agents {
		for _, to := range agents {
			if from == to {
				to += "2"
			}
			text := fmt.Sprintf("Hola de %s a %s", from, to)
			res := e.send(t, e.sessions[from], e.sessions[to].Name, text)
			if res.Outcome != messages.Delivered && res.Outcome != messages.DeliveredInTurn && res.Outcome != messages.Queued {
				t.Fatalf("%s → %s: %+v", from, to, res)
			}
			if res.To.ID != e.sessions[to].ID {
				t.Fatalf("%s → %s went to %s", from, to, res.To.ID)
			}
			all = append(all, sent{from, to, text})
		}
	}
	if len(all) != 16 {
		t.Fatalf("%d combinations, want 16", len(all))
	}
	for _, m := range all {
		from, to := e.sessions[m.from], e.sessions[m.to]
		testutil.Eventually(t, m.from+" → "+m.to+" in the target's chat", 90*time.Second, func() bool {
			return historyHas(t, e.r, to.ID, isPeerFrom(from.Name, m.text))
		})
		if !strings.HasPrefix(m.to, "claude") && historyHas(t, e.r, to.ID, isUserText(m.text)) {
			t.Errorf("%s → %s shows as the user's word", m.from, m.to)
		}
	}
	// Through the tool: Codex, told by its user, asks OpenCode, and
	// OpenCode answers; each chat shows the other's message as its.
	// Codex's turn stays in progress after asking, as a real agent's that
	// waits for the answer, until the answer has gone into it.
	codex, oc := e.sessions["codex"], e.sessions["opencode"]
	asking := sendAsync(t, e.r, codex.ID, askOpenCode)
	testutil.Eventually(t, "the question in OpenCode's chat", 30*time.Second, func() bool {
		return historyHas(t, e.r, oc.ID, isPeerFrom(codex.Name, question))
	})
	testutil.Eventually(t, "the answer in Codex's turn", 30*time.Second, func() bool {
		return slices.Contains(e.codexSteers(t), answer)
	})
	if err := os.WriteFile(e.answered, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if turn := waitTurn(t, asking); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("Codex's turn %+v", turn)
	}
	testutil.Eventually(t, "the answer in Codex's chat", 30*time.Second, func() bool {
		return historyHas(t, e.r, codex.ID, isPeerFrom(oc.Name, answer))
	})
	// The answer reaches Codex while OpenCode's send_message is still being
	// answered; the fake appends that exchange to toolsOut once the answer
	// is back, and only then ends its turn.
	waitIdle(t, e.r, oc.ID, "OpenCode's turn over")
	for _, x := range turnTools(t, e.toolsOut) {
		if x.Tool != "send_message" || x.Failure != "" || strings.Contains(string(x.Result), `"isError":true`) {
			t.Errorf("%s: %s %s %s", x.Client, x.Tool, x.Result, x.Failure)
		}
	}
	if n := len(turnTools(t, e.toolsOut)); n != 2 {
		t.Errorf("%d send_message calls, want 2", n)
	}

	// Codex got each message, as a turn of its own or into the turn it was
	// working on; OpenCode's answer, which came while Codex's turn waited
	// for it, went into that turn (turn/steer).
	got := append(e.codexPrompts(t), e.codexSteers(t)...)
	for _, from := range agents {
		if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "Hola de "+from+" a codex") }) {
			t.Errorf("Codex never got the message of %s: %q", from, got)
		}
	}
	steers := e.codexSteers(t)
	if n := len(slices.DeleteFunc(slices.Clone(steers), func(s string) bool { return s != answer })); n != 1 {
		t.Errorf("OpenCode's answer went into Codex's turn %d times, want once: steers %q", n, steers)
	}
	peers := clientJSON[koewire.ChatHistoryResult](t, e.r, "history", codex.ID).Items
	if n := len(slices.DeleteFunc(peers, func(it koewire.ChatItem) bool { return !isPeerFrom(oc.Name, answer)(it) })); n != 1 {
		t.Errorf("OpenCode's answer is %d times in Codex's chat, want once", n)
	}

	// Restarted, Codex and OpenCode read their conversation back from
	// their agent: the messages they got are still other sessions', never
	// the user's (the chat record keeps them under the same id).
	for _, agent := range []string{"codex", "opencode"} {
		s := e.sessions[agent]
		if code, _, errOut := e.r.clientCLI(t, "restart", s.ID); code != 0 {
			t.Fatalf("restart %s: %s", agent, errOut)
		}
		waitShow(t, e.r, s.ID, agent+" running again", func(x koewire.Session) bool { return client.Ready(&x) })
		for _, m := range all {
			if m.to != agent {
				continue
			}
			if !historyHas(t, e.r, s.ID, isPeerFrom(e.sessions[m.from].Name, m.text)) {
				t.Errorf("%s after the restart lacks %q as a peer item", agent, m.text)
			}
			if historyHas(t, e.r, s.ID, isUserText(m.text)) {
				t.Errorf("%s after the restart shows %q as the user's", agent, m.text)
			}
		}
	}
}

// codexPrompts are the texts Codex got as turn/start, in order.
func (e *messagesEngine) codexPrompts(t *testing.T) []string {
	t.Helper()
	return e.codexInputs(t, "turn/start")
}

// codexSteers are the texts Codex got into a turn in progress
// (turn/steer), in order.
func (e *messagesEngine) codexSteers(t *testing.T) []string {
	t.Helper()
	return e.codexInputs(t, "turn/steer")
}

// codexInputs are the texts of Codex's requests of method, in order.
func (e *messagesEngine) codexInputs(t *testing.T, method string) []string {
	t.Helper()
	var out []string
	for _, st := range cxscript.Requests(t, e.codexLog, method) {
		var p struct {
			Input []struct {
				Text string `json:"text"`
			} `json:"input"`
		}
		if err := json.Unmarshal(st.Params, &p); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, in := range p.Input {
			b.WriteString(in.Text)
		}
		out = append(out, b.String())
	}
	return out
}

// While a Codex session is in a turn, three messages of two senders go
// into that turn at once (turn/steer), in the order they were sent, and
// their senders hear so; the app's plan notices wait for the turn's end:
// the notices (five of one plan, one of another and one no longer
// relevant) come together as one message of the app, a turn of its own,
// with a section per plan and without the stale one, shown in the chat as
// the app's.
func TestServeMessagesWaitForABusyCodex(t *testing.T) {
	e := startMessagesEngine(t)
	codex, claude, oc := e.sessions["codex"], e.sessions["claude"], e.sessions["opencode"]
	long := sendAsync(t, e.r, codex.ID, longWork)
	waitShow(t, e.r, codex.ID, "Codex in its turn", func(x koewire.Session) bool { return !client.Ready(&x) })

	for i, from := range []koewire.Session{claude, oc, claude} {
		res := e.send(t, from, codex.Name, fmt.Sprintf("M%d de %s", i+1, from.Name))
		if res.Outcome != messages.DeliveredInTurn {
			t.Fatalf("M%d to a busy Codex: %+v, want delivered in the turn", i+1, res)
		}
	}
	notices := plans.NewNotices(plans.NoticesConfig{Queue: e.r.engine.queuePlanNotice, Coalesce: 50 * time.Millisecond})
	t.Cleanup(notices.Close)
	for i := 1; i <= 5; i++ {
		notices.Post(codex.ID, plans.Notice{Header: "Plan 1 «P»", Line: fmt.Sprintf("#%d «T%d» built", i, i),
			Footer: "Review them.", PlanID: "p1"})
		if i == 3 {
			notices.Post(codex.ID, plans.Notice{Header: "Plan 1 «P»", Line: "#9 «Old» requirements: drafted",
				Footer: "Review them.", PlanID: "p1", Relevant: func() bool { return false }})
		}
	}
	notices.Post(codex.ID, plans.Notice{Header: "Plan 2 «Q»", Line: "#1 «X» design: drafted", Footer: "Review them.", PlanID: "p2"})
	// Busy all along: the digest waits in Codex's queue, and no turn
	// starts.
	want := []string{"M1 de claude-s", "M2 de opencode-s", "M3 de claude-s"}
	if got := e.codexSteers(t); !slices.Equal(got, want) {
		t.Errorf("steered into the turn %q, want %q", got, want)
	}
	time.Sleep(time.Second)
	if got := e.codexPrompts(t); len(got) != 1 || got[0] != longWork {
		t.Fatalf("Codex got %q while in its turn", got)
	}

	if err := os.WriteFile(e.release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if turn := waitTurn(t, long); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("the long turn %+v", turn)
	}
	testutil.Eventually(t, "the notices", 90*time.Second, func() bool {
		return len(e.codexPrompts(t)) >= 2
	})
	time.Sleep(500 * time.Millisecond)
	got := e.codexPrompts(t)
	if len(got) != 2 || !strings.HasPrefix(got[1], provenance.AppMessagePrefix) {
		t.Fatalf("Codex got the turns %q, want the long one and the notices'", got)
	}
	d := got[1]
	for i := 1; i <= 5; i++ {
		if !strings.Contains(d, fmt.Sprintf("- #%d «T%d» built", i, i)) {
			t.Errorf("the notice lacks line %d:\n%s", i, d)
		}
	}
	if !strings.Contains(d, "Plan 1 «P»:\n") || !strings.Contains(d, "\n\nPlan 2 «Q»:\n- #1 «X» design: drafted") ||
		strings.Count(d, "Review them.") != 1 || strings.Contains(d, "«Old»") {
		t.Errorf("the notice:\n%s", d)
	}
	if got := e.codexSteers(t); len(got) != len(want) {
		t.Errorf("steered %q, want only the three messages", got)
	}
	// The chat shows the notice as the app's, not as the user's.
	if !historyHas(t, e.r, codex.ID, func(it koewire.ChatItem) bool {
		return it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp && strings.Contains(it.Peer.Text, "Plan 2 «Q»")
	}) {
		t.Error("no app peer item for the notice")
	}
	if historyHas(t, e.r, codex.ID, isUserText("Plan 1 «P»")) {
		t.Error("the notice shows as the user's word")
	}
	for _, m := range want {
		_, sender, _ := strings.Cut(m, " de ")
		if !historyHas(t, e.r, codex.ID, isPeerFrom(sender, m)) {
			t.Errorf("%q is not a peer item of %s", m, sender)
		}
	}
}
