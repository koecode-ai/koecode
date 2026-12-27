// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agenttext"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// rig is one engine-side setup for the provider (providertest.Rig: a
// process host, the state and project folders) and the fake server's
// message log.
type rig struct {
	*providertest.Rig
	log string
	env []string
	p   *Provider
	// host is the sessions' provider.Host; nil is AllowAll.
	host provider.Host
}

func newRig(t *testing.T, recording string, env ...string) *rig {
	t.Helper()
	r := &rig{Rig: providertest.NewRig(t)}
	r.env, r.log = script.Env(r.Base, recording, env...)
	r.p = New(Options{Executable: script.Build(t), Shell: "/bin/sh", Env: r.env, StartTimeout: 10 * time.Second})
	return r
}

// open opens the engine session id with cfg's other fields.
func (r *rig) open(id string, cfg provider.SessionConfig) (*session, error) {
	r.T.Helper()
	ps, err := r.Open(r.p, r.host, id, cfg)
	if err != nil {
		return nil, err
	}
	return ps.(*session), nil
}

func (r *rig) mustOpen(id string, cfg provider.SessionConfig) *session {
	r.T.Helper()
	s, err := r.open(id, cfg)
	if err != nil {
		r.T.Fatal(err)
	}
	return s
}

// params is the params of the n-th (from 0) message of method the fake
// read.
func (r *rig) params(method string, n int) map[string]any {
	r.T.Helper()
	reqs := script.Requests(r.T, r.log, method)
	if len(reqs) <= n {
		r.T.Fatalf("%s #%d not sent; methods: %v", method, n, script.Methods(r.T, r.log))
	}
	var p map[string]any
	if err := json.Unmarshal(reqs[n].Params, &p); err != nil {
		r.T.Fatal(err)
	}
	return p
}

// until reads events up to the first of kind, returning all of them.
func until(t *testing.T, s *session, kind provider.EventKind) []provider.Event {
	t.Helper()
	var out []provider.Event
	for {
		ev := providertest.NextEvent(t, s)
		out = append(out, ev)
		if ev.Kind == kind {
			return out
		}
	}
}

func kinds(evs []provider.Event) []provider.EventKind {
	var out []provider.EventKind
	for _, ev := range evs {
		out = append(out, ev.Kind)
	}
	return out
}

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		out  string
		v    string
		ok   bool
		newE bool
	}{
		{"codex-cli 0.175.0\n", "0.175.0", true, true},
		{"codex-cli 0.176.0", "0.176.0", true, true},
		{"codex-cli 1.0.0", "1.0.0", true, true},
		{"codex-cli 0.171.0", "0.171.0", true, false},
		{"codex-cli 0.99.9", "0.99.9", true, false},
		{"codex-cli 0.175.0-alpha.3", "0.175.0-alpha.3", true, false},
		{"codex-cli 0.176.0-alpha.1", "0.176.0-alpha.1", true, true},
		{"codex-cli", "", false, false},
	} {
		v, ok := agentkit.ParseVersion(c.out)
		if string(v) != c.v || ok != c.ok {
			t.Errorf("agentkit.ParseVersion(%q) = %q %v", c.out, v, ok)
		}
		if ok && v.AtLeast(MinVersion) != c.newE {
			t.Errorf("%q.AtLeast(%s) = %v", v, MinVersion, !c.newE)
		}
	}
}

// The mode's approval policy and sandbox.
func TestPolicyByMode(t *testing.T) {
	for mode, want := range map[koewire.PermissionMode][2]string{
		"":                                      {"on-request", "workspace-write"},
		provider.PermissionModeAuto:             {"on-request", "workspace-write"},
		koewire.PermissionModeDefault:           {"on-request", "workspace-write"},
		"weird":                                 {"on-request", "workspace-write"},
		koewire.PermissionModeAcceptEdits:       {"on-request", "workspace-write"},
		koewire.PermissionModePlan:              {"never", "read-only"},
		koewire.PermissionModeBypassPermissions: {"never", "danger-full-access"},
	} {
		a, s := Policy(mode)
		if a != want[0] || string(s) != want[1] {
			t.Errorf("mode %q: %s + %s, want %v", mode, a, s, want)
		}
		// Only the mode that asks and autoMode name who reviews.
		reviewer := map[koewire.PermissionMode]protocol.ApprovalsReviewer{
			koewire.PermissionModeDefault: protocol.ApprovalsReviewerUser,
			provider.PermissionModeAuto:   protocol.ApprovalsReviewerAutoReview,
		}[mode]
		if r := Reviewer(mode); (r == nil) != (reviewer == "") || r != nil && *r != reviewer {
			t.Errorf("mode %q: reviewer %v, want %q", mode, r, reviewer)
		}
	}
}

// The provider's kind and capabilities, the minimum
// version and an old or missing CLI.
func TestAvailableAndVersion(t *testing.T) {
	r := newRig(t, "")
	if !r.p.Available(context.Background()) || New(Options{}).Kind() != "codex" {
		t.Fatal("the fake of the recordings' version is not available")
	}
	want := []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging,
		koewire.ProviderCapabilityResume, koewire.ProviderCapabilityInternalMessages, koewire.ProviderCapabilityAskUserQuestion,
		koewire.ProviderCapabilityAgentTerminal}
	if got := r.p.Capabilities(); !slices.Equal(got, want) {
		t.Fatalf("capabilities %v", got)
	}
	old := New(Options{Executable: script.Build(t), Env: append(r.env, script.EnvVersion+"=0.160.0")})
	if old.Available(context.Background()) {
		t.Fatal("an old codex is available")
	}
	missing := New(Options{Executable: filepath.Join(t.TempDir(), "codex")})
	if missing.Available(context.Background()) {
		t.Fatal("a missing codex is available")
	}
	// Opening a saved session with an old CLI fails with a
	// Text naming both versions.
	r.p = old
	_, err := r.open("old", provider.SessionConfig{AgentSessionID: "thread-1"})
	var se *StartError
	if !errors.As(err, &se) || !reflect.DeepEqual(se.Message, texts.AgentVersionTooOld(Name, "0.160.0", MinVersion, updateCommand)) ||
		se.Message.Code != "agent_version_too_old" || !strings.Contains(se.Message.Text, "0.160.0") || !strings.Contains(se.Message.Text, MinVersion) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(r.log); err == nil {
		t.Fatal("a server started for an old codex")
	}
}

// Initialize without the experimental API, then
// thread/start with the folder, the model, the mode, the engine's
// instructions and blocks and the koecode MCP server; the thread is named
// and reported (EvStarted).
func TestOpenStartsThread(t *testing.T) {
	r := newRig(t, "")
	mcp := &provider.MCPServer{Command: "/usr/bin/true", Args: []string{"mcp"}, Env: map[string]string{"KOECODE_X": "1"}}
	s := r.mustOpen("s1", provider.SessionConfig{Name: "My session", Model: "gpt-6-luna", PermissionMode: koewire.PermissionModePlan,
		PromptBlocks: []string{"BLOCK ONE", "", "BLOCK TWO"}, KoeCodeMCP: mcp})
	// A new thread's agent terminal can start at once
	// (TestLaunchBeforeFirstTurn).
	if l := s.Launch(); l.Terminal != provider.TerminalOnDemand || l.Command.Path == "" || l.Waiting != "" {
		t.Fatalf("launch %v %q %q", l.Terminal, l.Command.Path, l.Waiting)
	}
	ev := providertest.NextEvent(t, s)
	if ev.Kind != provider.EvStarted || ev.AgentSessionID == "" || ev.Source != provider.SourceStartup || ev.AgentSessionID != s.AgentSessionID() {
		t.Fatalf("first event %+v", ev)
	}
	// account/rateLimits/read goes in the background, once (ratelimits.go).
	methods := slices.DeleteFunc(script.Methods(t, r.log), func(m string) bool { return m == "account/rateLimits/read" })
	// account/read comes before any thread: no turn runs without a sign-in.
	if want := []string{"initialize", "initialized", "account/read", "thread/start", "thread/name/set"}; !slices.Equal(methods, want) {
		t.Fatalf("methods %v, want %v", methods, want)
	}
	init := r.params("initialize", 0)
	if caps, _ := init["capabilities"].(map[string]any); caps["experimentalApi"] != false {
		t.Fatalf("initialize %v", init)
	}
	if ci, _ := init["clientInfo"].(map[string]any); ci["name"] != agentkit.ClientName {
		t.Fatalf("clientInfo %v", init)
	}
	p := r.params("thread/start", 0)
	if p["cwd"] != r.Cwd || p["model"] != "gpt-6-luna" || p["approvalPolicy"] != "never" || p["sandbox"] != "read-only" ||
		p["sessionStartSource"] != "startup" {
		t.Fatalf("thread/start %v", p)
	}
	want := agenttext.Codex.Compose("", false, nil) + "\n\nBLOCK ONE\n\nBLOCK TWO"
	if p["developerInstructions"] != want {
		t.Fatalf("developerInstructions %q", p["developerInstructions"])
	}
	cfg, _ := json.Marshal(p["config"])
	if string(cfg) != `{"mcp_servers":{"koecode":{"args":["mcp"],"command":"/usr/bin/true","env":{"KOECODE_X":"1"},"tool_timeout_sec":86400}}}` {
		t.Fatalf("config %s", cfg)
	}
	if n := r.params("thread/name/set", 0); n["name"] != "My session" || n["threadId"] != ev.AgentSessionID {
		t.Fatalf("thread/name/set %v", n)
	}
}

// Without a model or an MCP server, thread/start names neither.
func TestOpenWithoutModel(t *testing.T) {
	r := newRig(t, "")
	r.mustOpen("s1", provider.SessionConfig{})
	p := r.params("thread/start", 0)
	if _, ok := p["model"]; ok {
		t.Fatalf("model sent: %v", p)
	}
	if _, ok := p["config"]; ok {
		t.Fatalf("config sent: %v", p)
	}
	// No mode is Codex's Auto preset, reviewed by whom Codex chooses.
	if p["approvalPolicy"] != "on-request" || p["sandbox"] != "workspace-write" || p["approvalsReviewer"] != nil {
		t.Fatalf("no mode %v", p)
	}
}

// Edge case: two Codex sessions in the same folder each have their own
// server and thread, and neither sees the other's turns.
func TestTwoSessionsSameFolder(t *testing.T) {
	r := newRig(t, "")
	a := r.mustOpen("s1", provider.SessionConfig{})
	b := r.mustOpen("s2", provider.SessionConfig{})
	providertest.NextEvent(t, a) // EvStarted
	providertest.NextEvent(t, b)
	if a.AgentSessionID() == "" || a.AgentSessionID() == b.AgentSessionID() {
		t.Fatalf("threads %q and %q", a.AgentSessionID(), b.AgentSessionID())
	}
	if n := len(script.Requests(t, r.log, "initialize")); n != 2 {
		t.Fatalf("%d servers initialized, want one per session", n)
	}
	if err := a.SendPrompt(context.Background(), provider.Prompt{Text: "only a", MessageID: "m-a"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, a, provider.EvProcessingFinished)
	if evs[len(evs)-2].Text != "echo: only a" {
		t.Fatalf("a's answer %+v", evs[len(evs)-2])
	}
	if p := r.params("turn/start", 0); p["threadId"] != a.AgentSessionID() {
		t.Fatalf("turn/start %v", p)
	}
	select {
	case ev := <-b.Events():
		t.Fatalf("the other session got %+v", ev)
	case <-time.After(300 * time.Millisecond):
	}
	if err := b.SendPrompt(context.Background(), provider.Prompt{Text: "only b", MessageID: "m-b"}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, b, provider.EvProcessingFinished)
	if prompts := ofKind(evs, provider.EvPromptSubmitted); len(prompts) != 1 || prompts[0].MessageID != "m-b" || evs[len(evs)-2].Text != "echo: only b" {
		t.Fatalf("b's turn %v", kinds(evs))
	}
	if p := r.params("turn/start", 1); p["threadId"] != b.AgentSessionID() {
		t.Fatalf("turn/start %v", p)
	}
}

// A prompt is turn/start with its text as it is, and the chat gets
// processing_started, the prompt with the client's id (its turn's user
// message), the answer and processing_finished, in that order.
func TestPromptTurn(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s) // EvStarted
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hello", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	k := kinds(evs)
	if k[0] != provider.EvProcessingStarted || k[1] != provider.EvPromptSubmitted || k[len(k)-1] != provider.EvProcessingFinished {
		t.Fatalf("events %v", k)
	}
	if evs[1].MessageID != "m-1" || evs[1].Text != "hello" {
		t.Fatalf("prompt %+v", evs[1])
	}
	providertest.CheckPromptNamed(t, evs, "m-1")
	last := evs[len(evs)-2]
	if last.Kind != provider.EvResponse || last.Text != "echo: hello" || last.ID == "" {
		t.Fatalf("answer %+v", last)
	}
	if n := len(ofKind(evs, provider.EvPromptSubmitted)); n != 1 {
		t.Fatalf("prompt reported %d times: %v", n, k)
	}
	p := r.params("turn/start", 0)
	in, _ := json.Marshal(p["input"])
	if p["threadId"] != s.AgentSessionID() || string(in) != `[{"text":"hello","type":"text"}]` {
		t.Fatalf("turn/start %v", p)
	}
	if id, _ := p["clientUserMessageId"].(string); !strings.HasPrefix(id, promptIDPrefix) {
		t.Fatalf("clientUserMessageId %v", p["clientUserMessageId"])
	}
}

// A long prompt with new lines, quotes and non-ASCII text reaches
// the server byte for byte.
func TestPromptBytes(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	var b strings.Builder
	for b.Len() < 2600 {
		b.WriteString("línea «uno» con \"comillas\" y 'apóstrofos', tabs\tand ünïcødé ✓ 日本語\n")
	}
	text := b.String()
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	input, _ := r.params("turn/start", 0)["input"].([]any)
	if len(input) != 1 || input[0].(map[string]any)["text"] != text {
		t.Fatalf("the prompt changed on the way")
	}
}

// promptHost answers every prompt with a voice context, an extra context
// and the client's id.
type promptHost struct{ provider.AllowAll }

func (promptHost) PromptSubmitted(_, text string) provider.PromptContext {
	return provider.PromptContext{Voice: true, Language: "es", Extra: "EXTRA CONTEXT", MessageID: "from-registry"}
}

func (h promptHost) PromptSent(sessionID string, p provider.Prompt) provider.PromptContext {
	return h.PromptSubmitted(sessionID, p.Text)
}

// The voice context and Extra go to the model before the prompt
// (thread/inject_items) and not as the user's text.
func TestPromptContext(t *testing.T) {
	r := newRig(t, "")
	r.host = promptHost{}
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hola"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	if prompts := ofKind(evs, provider.EvPromptSubmitted); len(prompts) != 1 || prompts[0].MessageID != "from-registry" || prompts[0].Text != "hola" {
		t.Fatalf("prompts %+v", prompts)
	}
	methods := script.Methods(t, r.log)
	i, j := slices.Index(methods, "thread/inject_items"), slices.Index(methods, "turn/start")
	if i < 0 || j < i {
		t.Fatalf("methods %v", methods)
	}
	items, _ := json.Marshal(r.params("thread/inject_items", 0)["items"])
	want := agenttext.PromptContext(true, "es", "EXTRA CONTEXT")
	wantJSON, _ := json.Marshal(want)
	if !strings.Contains(string(items), `"role":"developer"`) || !strings.Contains(string(items), string(wantJSON)) {
		t.Fatalf("injected %s", items)
	}
	input, _ := json.Marshal(r.params("turn/start", 0)["input"])
	if string(input) != `[{"text":"hola","type":"text"}]` {
		t.Fatalf("turn/start input %s", input)
	}
}

// Edge cases: an empty prompt is refused and nothing is sent; Cancel
// without a turn sends nothing (provider.ErrNoTurn).
func TestEmptyPromptAndIdleCancel(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	for _, text := range []string{"", "  \n\t "} {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text}); !errors.Is(err, agentkit.ErrEmptyPrompt) {
			t.Fatalf("%q: %v", text, err)
		}
	}
	if err := s.Cancel(context.Background()); !errors.Is(err, provider.ErrNoTurn) {
		t.Fatal(err)
	}
	for _, m := range script.Methods(t, r.log) {
		if strings.HasPrefix(m, "turn/") {
			t.Fatalf("sent %s", m)
		}
	}
}

// A saved thread is resumed (thread/resume, no thread/start) and
// the next prompt goes to it. A thread the server does not have:
// conversation_test.go.
func TestResume(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	thread := providertest.NextEvent(t, s).AgentSessionID
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "one"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	_ = s.Close()
	_ = os.Remove(r.log)

	s2 := r.mustOpen("s2", provider.SessionConfig{AgentSessionID: thread, Model: "m"})
	ev := providertest.NextEvent(t, s2)
	if ev.Kind != provider.EvStarted || ev.AgentSessionID != thread || ev.Source != provider.SourceResume {
		t.Fatalf("started %+v", ev)
	}
	if p := r.params("thread/resume", 0); p["threadId"] != thread || p["model"] != "m" || p["cwd"] != r.Cwd ||
		p["approvalPolicy"] != "on-request" || p["approvalsReviewer"] != nil || p["developerInstructions"] == nil {
		t.Fatalf("thread/resume %v", p)
	}
	if err := s2.SendPrompt(context.Background(), provider.Prompt{Text: "two"}); err != nil {
		t.Fatal(err)
	}
	until(t, s2, provider.EvProcessingFinished)
	if p := r.params("turn/start", 0); p["threadId"] != thread {
		t.Fatalf("turn/start %v", p)
	}
	if slices.Contains(script.Methods(t, r.log), "thread/start") {
		t.Fatal("thread/start sent on resume")
	}

}

// A server that dies mid-session ends it with a Text error that has its
// exit status, then Done. Its connection on the loopback ends during its
// exit, and the engine may read that end before it sees the exit; it then
// kills the server, which leaves a dying process its own status, so either
// order gives the same report (each run takes the order the system
// gives).
func TestServerDies(t *testing.T) {
	for range 5 {
		r := newRig(t, "", script.EnvMode+"="+script.ModeDieOnTurn)
		s := r.mustOpen("s1", provider.SessionConfig{})
		providertest.NextEvent(t, s)
		_ = s.SendPrompt(context.Background(), provider.Prompt{Text: "hi"})
		evs := until(t, s, provider.EvFailed)
		if got := evs[len(evs)-1].Error; !reflect.DeepEqual(got, texts.AgentServerExited("Codex", 3)) || got.Text != "The Codex server ended (exit status 3)" {
			t.Fatalf("error %+v", got)
		}
		select {
		case <-s.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("not done")
		}
		if code := s.srv.Proc.ExitCode(); code != 3 {
			t.Fatalf("the server's exit status %d, want 3", code)
		}
	}
}

// A server closed by the engine ends the session without an error.
func TestClosedServerIsNoError(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	_ = s.Cfg.Spawner.Close(ServerSlot)
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("not done")
	}
	for {
		select {
		case ev := <-s.Events():
			if ev.Kind == provider.EvFailed {
				t.Fatalf("error %q", ev.Error)
			}
		default:
			return
		}
	}
}

// Edge case: the server's stderr and a stdout line that is not JSON-RPC
// do not break the session.
func TestServerNoise(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeNoise)
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
}

// A server that does not answer within the start
// timeout fails the open with the Text agent_start_timeout, whose
// arguments the client translates and whose text is the English fallback.
func TestServerStartTimeout(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeSilent)
	r.p.Opts.StartTimeout = 300 * time.Millisecond
	_, err := r.open("s1", provider.SessionConfig{})
	var se *StartError
	if !errors.As(err, &se) {
		t.Fatalf("err %v", err)
	}
	m := se.Message
	if m.Code != "agent_start_timeout" {
		t.Fatalf("code %q (%+v)", m.Code, m)
	}
	if agent, _ := texttest.String(m, "agent"); agent != "Codex" {
		t.Fatalf("agent %q", agent)
	}
	if ms, _ := texttest.Int(m, "timeout"); ms != 300 {
		t.Fatalf("timeout %d ms", ms)
	}
	cause, ok := texttest.String(m, "error")
	if !ok || cause == "" {
		t.Fatalf("error argument %q", cause)
	}
	if want := "The Codex server did not answer within 300 ms: " + cause; m.Text != want {
		t.Fatalf("text %q, want %q", m.Text, want)
	}
}

// A server that cannot start fails the open with its Text.
func TestServerFailsToStart(t *testing.T) {
	r := newRig(t, "", script.EnvMode+"="+script.ModeFail)
	_, err := r.open("s1", provider.SessionConfig{})
	var se *StartError
	if !errors.As(err, &se) || se.Message.Code != "agent_start_failed" || !strings.HasPrefix(se.Message.Text, "The Codex server did not start") {
		t.Fatalf("err %v", err)
	}
}

// inProgress waits for the session's turn in progress (the replay's new id
// for the recorded one) and returns its id.
func inProgress(t *testing.T, s *session) string {
	t.Helper()
	var turn string
	testutil.Eventually(t, "the turn in progress", 5*time.Second, func() bool {
		_, turn = s.mapper.activeTurn()
		return turn != ""
	})
	return turn
}

// Recording steer_interrupt: a prompt during a turn is
// turn/steer with that turn's id and shows as accepted; Cancel is
// turn/interrupt of that turn, which ends with processing_finished and
// the partial answer; the next prompt is a new turn.
func TestSteerAndInterrupt(t *testing.T) {
	r := newRig(t, "steer_interrupt")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "count", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPromptSubmitted)
	turn := inProgress(t, s)
	// The recorded steer's text: 0.175.0's user message of the steer
	// (which the fake echoes) may be what reports it.
	const steerText = "[slow] Also count on."
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: steerText, MessageID: "m-2"}); err != nil {
		t.Fatal(err)
	}
	if p := r.params("turn/steer", 0); p["expectedTurnId"] != turn || p["threadId"] != s.AgentSessionID() {
		t.Fatalf("turn/steer %v", p)
	}
	if len(script.Requests(t, r.log, "turn/start")) != 1 {
		t.Fatal("the steered prompt was also a turn")
	}
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvTurnInterrupted)
	steered := 0
	for _, ev := range evs {
		if ev.Kind == provider.EvPromptSubmitted {
			steered++
			if ev.MessageID != "m-2" || ev.Text != steerText {
				t.Fatalf("steered prompt %+v", ev)
			}
		}
	}
	if steered != 1 {
		t.Fatalf("steered prompt reported %d times: %v", steered, kinds(evs))
	}
	if p := r.params("turn/interrupt", 0); p["turnId"] != turn || p["threadId"] != s.AgentSessionID() {
		t.Fatalf("turn/interrupt %v", p)
	}
	if _, active := s.mapper.activeTurn(); active != "" {
		t.Fatalf("turn %s still active", active)
	}
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "pong", MessageID: "m-3"}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, provider.EvProcessingFinished)
	if prompts := ofKind(evs, provider.EvPromptSubmitted); len(prompts) != 1 || prompts[0].MessageID != "m-3" {
		t.Fatalf("events %v", kinds(evs))
	}
	if n := len(script.Requests(t, r.log, "turn/start")); n != 2 {
		t.Fatalf("%d turn/start", n)
	}
}

// When the server refuses the steer (the turn ended meanwhile) the
// prompt is a turn/start, reported once.
func TestSteerRefusedStartsTurn(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	startTurn(s, "gone") // a turn the server no longer runs
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvProcessingFinished)
	n := 0
	for _, ev := range evs {
		if ev.Kind == provider.EvPromptSubmitted {
			n++
		}
	}
	methods := script.Methods(t, r.log)
	if n != 1 || !slices.Contains(methods, "turn/steer") || len(script.Requests(t, r.log, "turn/start")) != 1 {
		t.Fatalf("prompts %d, methods %v", n, methods)
	}
}

// A new conversation gets the initial prompt as its first turn.
func TestInitialPrompt(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{InitialPrompt: "first"})
	evs := until(t, s, provider.EvProcessingFinished)
	if evs[0].Kind != provider.EvStarted || evs[1].Kind != provider.EvProcessingStarted || evs[2].Kind != provider.EvPromptSubmitted || evs[2].Text != "first" {
		t.Fatalf("events %v", kinds(evs))
	}
}

// The recordings' version is the minimum.
func TestMinVersionIsTheRecordings(t *testing.T) {
	if recordings.Version() != MinVersion {
		t.Fatalf("recordings %s, minimum %s", recordings.Version(), MinVersion)
	}
}

// A CLI that passed when the engine started and is replaced by an
// older one is checked again: opening a saved session then fails with the
// error naming both versions, and no server is started.
func TestReplacedByAnOldVersion(t *testing.T) {
	r := newRig(t, "")
	exe := filepath.Join(t.TempDir(), "codex")
	write := func(version string, mtime time.Time) {
		t.Helper()
		exe = fakecli.Write(t, exe, fakecli.Spec{Stdout: "codex-cli " + version + "\n"})
		if err := os.Chtimes(exe, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	write(MinVersion, time.Now().Add(-time.Hour))
	r.p = New(Options{Executable: exe, Shell: "/bin/sh", Env: r.env})
	if !r.p.Available(context.Background()) {
		t.Fatal("the recent CLI is not available")
	}
	write("0.166.9", time.Now())
	_, err := r.open("old", provider.SessionConfig{AgentSessionID: "thread-1"})
	var se *StartError
	if !errors.As(err, &se) || !reflect.DeepEqual(se.Message, texts.AgentVersionTooOld(Name, "0.166.9", MinVersion, updateCommand)) ||
		!strings.Contains(se.Message.Text, "0.166.9") || !strings.Contains(se.Message.Text, MinVersion) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(r.log); err == nil {
		t.Fatal("a server started for an old codex")
	}
}

// TestNewTurnPromptNeverSteers: a NewTurn prompt (the engine's own
// message) during a turn is refused as busy, with nothing sent: no
// turn/steer, no second turn/start.
func TestNewTurnPromptNeverSteers(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	startTurn(s, "running")
	err := s.SendPrompt(context.Background(), provider.Prompt{Text: "from API", MessageID: "m-1", NewTurn: true})
	if !errors.Is(err, provider.ErrBusy) {
		t.Fatalf("err = %v", err)
	}
	methods := script.Methods(t, r.log)
	if slices.Contains(methods, "turn/steer") || slices.Contains(methods, "turn/start") || slices.Contains(methods, "thread/inject_items") {
		t.Fatalf("methods %v", methods)
	}
}

// startTurn has the session see turn/started of turn on its thread.
func startTurn(s *session, turn string) {
	s.mapper.handle("turn/started", json.RawMessage(`{"threadId":"`+s.AgentSessionID()+`","turn":{"id":"`+turn+`","items":[],"status":"inProgress"}}`))
}
