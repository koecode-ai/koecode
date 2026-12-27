// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// TestAgentAuto: the agents with an Auto of their own and its kind; any
// other has none.
func TestAgentAuto(t *testing.T) {
	for _, c := range []struct {
		command string
		modes   []protocol.SessionModeId
		args    []string
		kind    provider.AutoKind
	}{
		{"/opt/bin/agy", nil, nil, ""},
		{"goose", []protocol.SessionModeId{"smart_approve"}, nil, provider.AutoClassifier},
		{"vibe-acp", []protocol.SessionModeId{"smart-approve"}, nil, provider.AutoClassifier},
		{"kimi", []protocol.SessionModeId{"yolo"}, nil, provider.AutoRules},
		{"cline", nil, nil, ""},
		{"grok", nil, nil, ""},
		{"qwen", []protocol.SessionModeId{"auto"}, nil, provider.AutoClassifier},
		{"gemini", nil, nil, ""},
		{"copilot", nil, nil, ""},
		{"my-agent", nil, nil, ""},
	} {
		a := agentAuto(c.command)
		if !slices.Equal(a.Modes, c.modes) || !slices.Equal(a.Args, c.args) || a.Kind != c.kind {
			t.Errorf("agentAuto(%s) = %+v", c.command, a)
		}
	}
}

// TestCatalogModes: each included agent offers its known modes before a
// session announced them, starts in default, has an auto kind only with
// autoMode, and runs plan agents only with a mode that asks nothing, or
// in its own when all it does goes through the engine (Grok Build); the
// modes a session reports replace the known ones.
func TestCatalogModes(t *testing.T) {
	c, err := NewCatalog(CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	d, a, auto, p, b := koewire.PermissionModeDefault, koewire.PermissionModeAcceptEdits, provider.PermissionModeAuto, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions
	want := map[string]struct {
		modes      []koewire.PermissionMode
		kind       provider.AutoKind
		unattended bool
		// def is the mode of new sessions while the user saved none: its
		// Auto, else bypassPermissions, else default. Copilot stays manual.
		def koewire.PermissionMode
	}{
		"gemini":       {[]koewire.PermissionMode{d, a, b}, "", true, b},
		"antigravity":  {[]koewire.PermissionMode{d}, "", false, d},
		"grok":         {[]koewire.PermissionMode{d}, "", true, d},
		"copilot":      {[]koewire.PermissionMode{d, p, b}, "", true, d},
		"qwen":         {[]koewire.PermissionMode{d, a, auto, p, b}, provider.AutoClassifier, true, auto},
		"goose":        {[]koewire.PermissionMode{d, auto, b}, provider.AutoClassifier, true, auto},
		"kimi":         {[]koewire.PermissionMode{d, auto, p, b}, provider.AutoRules, true, auto},
		"mistral-vibe": {[]koewire.PermissionMode{d, a, auto, b}, provider.AutoClassifier, true, auto},
		"cline":        {[]koewire.PermissionMode{d, p}, "", false, d},
		"kiro":         {[]koewire.PermissionMode{d}, "", false, d},
		"junie":        {[]koewire.PermissionMode{d}, "", false, d},
		"auggie":       {[]koewire.PermissionMode{d}, "", false, d},
	}
	for _, info := range c.Snapshot() {
		w := want[info.ID]
		if !slices.Equal(info.PermissionModes, w.modes) || info.AutoKind != w.kind || info.Unattended != w.unattended ||
			info.DefaultPermissionMode != w.def {
			t.Errorf("%s: modes %v, auto kind %q, unattended %v, default %q", info.ID, info.PermissionModes, info.AutoKind, info.Unattended, info.DefaultPermissionMode)
		}
	}
	agent, err := c.Agent(t.Context(), "grok")
	if err != nil {
		t.Fatal(err)
	}
	modes, _ := agent.announcedModes(&protocol.SessionModeState{AvailableModes: []protocol.SessionMode{{ID: "default"}, {ID: "ask"}, {ID: "plan"}, {ID: "auto"}, {ID: "yolo"}}}, nil)
	c.ReportModes("grok", modes)
	c.ReportModes("unknown", []koewire.PermissionMode{d})
	for _, info := range c.Snapshot() {
		if info.ID == "grok" && (!info.Unattended || info.AutoKind != "" || !slices.Equal(info.PermissionModes, []koewire.PermissionMode{d}) || info.DefaultPermissionMode != d) {
			t.Errorf("grok without auto: %+v", info)
		}
	}
}

// TestAnnouncedModes: the announced ids KoeCode knows are offered as their
// KoeWire mode, in KoeWire's order with default always; the agent's own Auto ids and
// launch options are autoMode; the rest are returned apart.
func TestAnnouncedModes(t *testing.T) {
	state := func(ids ...string) *protocol.SessionModeState {
		s := &protocol.SessionModeState{}
		for _, id := range ids {
			s.AvailableModes = append(s.AvailableModes, protocol.SessionMode{ID: protocol.SessionModeId(id), Name: id})
		}
		return s
	}
	for _, c := range []struct {
		name    string
		state   *protocol.SessionModeState
		auto    Auto
		modes   []koewire.PermissionMode
		unknown []protocol.SessionModeId
	}{
		{"gemini", state("default", "autoEdit", "yolo", "plan"), Auto{},
			[]koewire.PermissionMode{"default", "acceptEdits", "plan", "bypassPermissions"}, nil},
		{"qwen", state("plan", "default", "auto-edit", "auto", "yolo"), Auto{Modes: []protocol.SessionModeId{"auto"}},
			[]koewire.PermissionMode{"default", "acceptEdits", "autoMode", "plan", "bypassPermissions"}, nil},
		{"auto without its Auto", state("auto"), Auto{}, []koewire.PermissionMode{"default"}, []protocol.SessionModeId{"auto"}},
		{"launch option", nil, Auto{Args: []string{"--mode=auto"}}, []koewire.PermissionMode{"default", "autoMode"}, nil},
		{"none", nil, Auto{}, []koewire.PermissionMode{"default"}, nil},
	} {
		modes, unknown := Agent{Auto: c.auto}.announcedModes(c.state, nil)
		if !slices.Equal(modes, c.modes) || !slices.Equal(unknown, c.unknown) {
			t.Errorf("%s: %v %v, want %v %v", c.name, modes, unknown, c.modes, c.unknown)
		}
	}
	idsFor := func(mode koewire.PermissionMode) []protocol.SessionModeId {
		var ids []protocol.SessionModeId
		for _, m := range (Agent{}).selections(mode) {
			ids = append(ids, m.ID)
		}
		return ids
	}
	if ids := idsFor(koewire.PermissionModeAcceptEdits); !slices.Equal(ids, []protocol.SessionModeId{"autoEdit", "auto_edit", "auto-edit", "acceptEdits"}) {
		t.Errorf("acceptEdits ids %v", ids)
	}
	if ids := idsFor(""); !slices.Equal(ids, []protocol.SessionModeId{"default"}) {
		t.Errorf("no mode ids %v", ids)
	}
	if ids := idsFor(provider.PermissionModeAuto); len(ids) != 0 {
		t.Errorf("autoMode with no Auto: %v", ids)
	}
}

// TestLaunchArgs: an agent's Auto launch options go after its own
// arguments in an autoMode session only, and never to a plan agent; the
// grant of the user's trust in the folder goes before them.
func TestLaunchArgs(t *testing.T) {
	a := Agent{Args: []string{"acp"}, Auto: Auto{Args: []string{"--mode=auto"}}}
	for _, c := range []struct {
		cfg  provider.SessionConfig
		want []string
	}{
		{provider.SessionConfig{PermissionMode: provider.PermissionModeAuto}, []string{"acp", "--mode=auto"}},
		{provider.SessionConfig{}, []string{"acp"}},
		{provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault}, []string{"acp"}},
		{provider.SessionConfig{PermissionMode: koewire.PermissionModeBypassPermissions}, []string{"acp"}},
		{provider.SessionConfig{PermissionMode: provider.PermissionModeAuto, PlanAgent: &provider.PlanPolicy{}}, []string{"acp"}},
		{provider.SessionConfig{FolderTrustArgs: []string{"--trust"}}, []string{"--trust", "acp"}},
		{provider.SessionConfig{PermissionMode: provider.PermissionModeAuto, FolderTrustArgs: []string{"--trust"}}, []string{"--trust", "acp", "--mode=auto"}},
	} {
		if got := a.launchArgs(c.cfg); !slices.Equal(got, c.want) {
			t.Errorf("mode %q: %v, want %v", c.cfg.PermissionMode, got, c.want)
		}
	}
	if !slices.Equal(a.Args, []string{"acp"}) {
		t.Errorf("own args changed: %v", a.Args)
	}
}

// fakeModes are the modes the fake announces: Gemini's, and one KoeCode
// does not know.
const fakeModes = `{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"},{"id":"autoEdit","name":"Auto edit"},{"id":"yolo","name":"YOLO"},{"id":"plan","name":"Plan"},{"id":"custom","name":"Custom"}]}`

// askedTurn sends text and answers every card shown with answer (by the
// request's ToolUseID) up to the turn's end: the events and the tool call
// ids of the cards shown.
func askedTurn(t *testing.T, s *session, text string, answer func(id string) provider.PermissionAnswer) ([]provider.Event, []string) {
	t.Helper()
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text}); err != nil {
		t.Fatal(err)
	}
	var all []provider.Event
	var shown []string
	for {
		ev := providertest.NextEvent(t, s)
		all = append(all, ev)
		switch ev.Kind {
		case provider.EvProcessingFinished:
			return all, shown
		case provider.EvPermissionRequested:
			shown = append(shown, ev.ToolCallID)
			if err := s.AnswerPermission(context.Background(), answer(ev.ToolUseID)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// deny turns down every card.
func deny(id string) provider.PermissionAnswer { return provider.PermissionAnswer{ToolUseID: id} }

// kindIDs are the ids of the tool calls of kindSteps, in order.
var kindIDs = []string{"read", "read-out", "search", "think", "edit-in", "edit-out", "delete", "move", "fetch", "other", "run-ls", "run-push", "run-none", "koecode"}

// kindSteps ask permission for one tool call of each kind, each started
// and finished around its request, the last a KoeCode tool.
func kindSteps() []script.Step {
	var steps []script.Step
	for _, c := range []struct{ id, kind, extra string }{
		{"read", "read", `"locations":[{"path":"{{cwd}}/a.go"}]`},
		{"read-out", "read", `"locations":[{"path":"/etc/hosts"}]`},
		{"search", "search", `"locations":[{"path":"{{cwd}}"}]`},
		{"think", "think", ``},
		{"edit-in", "edit", `"locations":[{"path":"{{cwd}}/a.go"}]`},
		{"edit-out", "edit", `"locations":[{"path":"/tmp/elsewhere/a.go"}]`},
		{"delete", "delete", `"locations":[{"path":"{{cwd}}/a.go"}]`},
		{"move", "move", `"locations":[{"path":"{{cwd}}/a.go"}]`},
		{"fetch", "fetch", `"rawInput":{"url":"https://example.com"}`},
		{"other", "other", ``},
		{"run-ls", "execute", `"rawInput":{"command":"ls -la"}`},
		{"run-push", "execute", `"rawInput":{"command":"git push"}`},
		{"run-none", "execute", ``},
		{"koecode", "other", `"title":"mcp__koecode__list_tasks"`},
	} {
		tc := `{"toolCallId":"` + c.id + `","kind":"` + c.kind + `"`
		if c.extra != "" {
			tc += "," + c.extra
		}
		if !strings.Contains(c.extra, `"title"`) {
			tc += `,"title":"` + c.id + `"`
		}
		tc += "}"
		steps = append(steps,
			script.Step{ToolCall: &script.ToolCall{ID: c.id, Title: c.id, Kind: c.kind}},
			permissionStep(tc, false),
			script.Step{ToolUpdate: &script.ToolCall{ID: c.id, Status: "completed"}})
	}
	return append(steps, script.Step{Text: "done"})
}

// answered is the option each request was answered with, by tool call id.
func answered(t *testing.T, r *rig) map[string]string {
	t.Helper()
	ans := script.Answers(t, r.log, "session/request_permission")
	out := map[string]string{}
	for _, a := range ans {
		var p struct {
			ToolCall struct {
				ToolCallID string `json:"toolCallId"`
			} `json:"toolCall"`
		}
		_ = json.Unmarshal(a.Params, &p)
		out[p.ToolCall.ToolCallID] = outcome(t, a)
	}
	return out
}

// answeredN is answered once the fake logged n answers. The fake logs
// the answer of a request it did not wait for (NoWait) from that request's
// own goroutine, which nothing the session reports is ordered with: a
// request the turn's end closes is answered after the turn ended.
func answeredN(t *testing.T, r *rig, n int) map[string]string {
	t.Helper()
	var got map[string]string
	testutil.Eventually(t, strconv.Itoa(n)+" answers logged", 10*time.Second, func() bool {
		got = answered(t, r)
		return len(got) >= n
	})
	return got
}

// marks are the approvals of the finished tool calls, by id.
func marks(evs []provider.Event) map[string]provider.Approval {
	out := map[string]provider.Approval{}
	for _, ev := range of(evs, provider.EvToolFinished) {
		if ev.Approval != "" {
			out[ev.ToolUseID] = ev.Approval
		}
	}
	return out
}

// TestEveryRequestIsACard: in every mode, every permission request of
// every kind, in the folder or outside it, is a card; only the KoeCode
// tool the list allows is answered by the engine, and marked.
func TestEveryRequestIsACard(t *testing.T) {
	for _, mode := range append(provider.AllPermissionModes(), "") {
		t.Run(string(mode)+"-", func(t *testing.T) {
			r := newRig(t, script.Script{Modes: json.RawMessage(fakeModes), Turns: []script.Turn{{Steps: kindSteps()}}})
			r.auto = Auto{Modes: []protocol.SessionModeId{"autoEdit"}, Kind: provider.AutoClassifier}
			s := r.mustOpen(provider.SessionConfig{PermissionMode: mode})
			evs, shown := askedTurn(t, s, "go", deny)
			want := kindIDs[:len(kindIDs)-1]
			if !slices.Equal(shown, want) {
				t.Errorf("cards %v, want %v", shown, want)
			}
			got := answered(t, r)
			if got["koecode"] != "a1" {
				t.Errorf("KoeCode tool answered %q", got["koecode"])
			}
			for _, id := range want {
				if got[id] != "r1" {
					t.Errorf("%s answered %q, want the person's r1", id, got[id])
				}
			}
			if m := marks(evs); len(m) != 1 || m["koecode"] != provider.ApprovalAuto {
				t.Errorf("marks %v", m)
			}
		})
	}
}

// TestModeSelected: the session's mode selects the agent's own mode of
// the same meaning (session/set_mode), none when the agent is in it
// already or does not announce it; a plan agent runs in its
// bypassPermissions mode; an Auto launch option selects nothing. The
// modes the agent announced are reported, the unknown id left out.
func TestModeSelected(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  provider.SessionConfig
		auto Auto
		want string
	}{
		{"no mode", provider.SessionConfig{}, Auto{}, ""},
		{"default", provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault}, Auto{}, ""},
		{"acceptEdits", provider.SessionConfig{PermissionMode: koewire.PermissionModeAcceptEdits}, Auto{}, "autoEdit"},
		{"plan", provider.SessionConfig{PermissionMode: koewire.PermissionModePlan}, Auto{}, "plan"},
		{"bypass", provider.SessionConfig{PermissionMode: koewire.PermissionModeBypassPermissions}, Auto{}, "yolo"},
		{"autoMode", provider.SessionConfig{PermissionMode: provider.PermissionModeAuto}, Auto{Modes: []protocol.SessionModeId{"custom"}}, "custom"},
		{"autoMode not announced", provider.SessionConfig{PermissionMode: provider.PermissionModeAuto}, Auto{Modes: []protocol.SessionModeId{"auto"}}, ""},
		{"autoMode by launch option", provider.SessionConfig{PermissionMode: provider.PermissionModeAuto}, Auto{Args: []string{"--x"}}, ""},
		{"plan agent", provider.SessionConfig{PermissionMode: koewire.PermissionModePlan, PlanAgent: &provider.PlanPolicy{Dir: t.TempDir()}}, Auto{}, "yolo"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, script.Script{Modes: json.RawMessage(fakeModes)})
			r.auto = c.auto
			r.mustOpen(c.cfg)
			sent := script.Requests(t, r.log, "session/set_mode")
			switch {
			case c.want == "" && len(sent) != 0:
				t.Errorf("set_mode sent: %s", sent[0].Params)
			case c.want != "" && (len(sent) != 1 || !strings.Contains(string(sent[0].Params), `"modeId":"`+c.want+`"`)):
				t.Errorf("set_mode %v, want %s", sent, c.want)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			wantModes := []koewire.PermissionMode{"default", "acceptEdits", "plan", "bypassPermissions"}
			if len(c.auto.Args) > 0 || slices.Contains(c.auto.Modes, "custom") {
				wantModes = []koewire.PermissionMode{"default", "acceptEdits", "autoMode", "plan", "bypassPermissions"}
			}
			if len(r.modes) != 1 || !slices.Equal(r.modes[0], wantModes) {
				t.Errorf("reported %v, want %v", r.modes, wantModes)
			}
		})
	}
}

// gooseModes are the modes Goose announces: its ids mean other modes than
// the shared table's (auto runs everything without asking).
const gooseModes = `{"currentModeId":"auto","availableModes":[{"id":"auto","name":"Autonomous"},{"id":"approve","name":"Approve"},{"id":"smart_approve","name":"Smart approve"}]}`

// TestOwnModeIDs: an agent with mode ids of its own is read and driven by
// its table, never by the shared one: default selects its approve (not
// left in its auto), bypassPermissions its auto, autoMode its Auto; and
// the catalogue gives each agent its own table by its executable.
func TestOwnModeIDs(t *testing.T) {
	goose := agentModeIDs("/usr/local/bin/goose")
	auto := agentAuto("goose")
	for _, c := range []struct {
		mode koewire.PermissionMode
		want string
	}{
		{"", "approve"},
		{koewire.PermissionModeDefault, "approve"},
		{koewire.PermissionModeBypassPermissions, ""},
		{provider.PermissionModeAuto, "smart_approve"},
		{koewire.PermissionModeAcceptEdits, ""},
	} {
		t.Run(string(c.mode)+"-", func(t *testing.T) {
			r := newRig(t, script.Script{Modes: json.RawMessage(gooseModes)})
			r.auto, r.modeIDs = auto, goose
			r.mustOpen(provider.SessionConfig{PermissionMode: c.mode})
			sent := script.Requests(t, r.log, "session/set_mode")
			switch {
			case c.want == "" && len(sent) != 0:
				t.Errorf("set_mode sent: %s", sent[0].Params)
			case c.want != "" && (len(sent) != 1 || !strings.Contains(string(sent[0].Params), `"modeId":"`+c.want+`"`)):
				t.Errorf("set_mode %v, want %s", sent, c.want)
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			want := []koewire.PermissionMode{"default", "autoMode", "bypassPermissions"}
			if len(r.modes) != 1 || !slices.Equal(r.modes[0], want) {
				t.Errorf("reported %v, want %v", r.modes, want)
			}
		})
	}
	for command, want := range map[string]map[protocol.SessionModeId]koewire.PermissionMode{
		"goose":    {"approve": "default", "auto": "bypassPermissions", "smart_approve": "", "yolo": ""},
		"vibe-acp": {"ask": "default", "accept-edits": "acceptEdits", "auto-approve": "bypassPermissions", "smart-approve": ""},
		"kimi":     {"default": "default", "plan": "plan", "auto": "bypassPermissions", "yolo": ""},
		"cline":    {"act": "default", "plan": "plan", "default": ""},
		"qwen":     {"default": "default", "auto-edit": "acceptEdits", "yolo": "bypassPermissions", "auto": ""},
	} {
		a := Agent{ModeIDs: agentModeIDs(command)}
		for id, mode := range want {
			if got, ok := a.modeOf(id); got != mode || ok != (mode != "") {
				t.Errorf("%s: %s is %q", command, id, got)
			}
		}
	}
}

// TestAlwaysIsTheAgents: the person's «always» is allow_always, which the
// agent keeps if it wants; the engine remembers nothing, so the same
// request later is a card again.
func TestAlwaysIsTheAgents(t *testing.T) {
	turn := func(id string) script.Turn {
		return script.Turn{Steps: []script.Step{
			{ToolCall: &script.ToolCall{ID: id, Title: "Run", Kind: "execute"}},
			permissionStep(`{"toolCallId":"`+id+`","title":"Run","kind":"execute","rawInput":{"command":"git push"}}`, false),
			{ToolUpdate: &script.ToolCall{ID: id, Status: "completed"}},
			{Text: "done"},
		}}
	}
	always := func(id string) provider.PermissionAnswer {
		return provider.PermissionAnswer{ToolUseID: id, Granted: true, Always: true}
	}
	r := newRig(t, script.Script{Modes: json.RawMessage(fakeModes), Turns: []script.Turn{turn("t1"), turn("t2")}})
	s := r.mustOpen(provider.SessionConfig{PermissionMode: provider.PermissionModeAuto})
	if _, shown := askedTurn(t, s, "one", always); !slices.Equal(shown, []string{"t1"}) {
		t.Fatalf("first: cards %v", shown)
	}
	if _, shown := askedTurn(t, s, "two", deny); !slices.Equal(shown, []string{"t2"}) {
		t.Fatalf("same request: cards %v", shown)
	}
	if got := answered(t, r); got["t1"] != "a2" || got["t2"] != "r1" {
		t.Errorf("answers %v", got)
	}
}

// TestGrokRunsPlanAgents: plans may use Grok Build. It announces no mode
// that asks nothing (its sessions announce no mode at all), and before,
// a plan that named it was turned down with plan_agent_not_unattended;
// it runs plan agents in its own mode, its requests answered by the plan
// agent's rule. Only the included entry does: an agent the user adds with
// Grok's command is not measured, so it runs plan agents only with a mode
// that asks nothing, as any other.
func TestGrokRunsPlanAgents(t *testing.T) {
	c, err := NewCatalog(CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.add(t.Context(), "My Grok", "grok", []string{"agent", "stdio"}, alreadyChecked); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, info := range c.Snapshot() {
		switch info.ID {
		case "grok":
			seen++
			if !info.Unattended {
				t.Errorf("grok cannot run plan agents: %+v", info)
			}
			var ae *provider.AgentError
			if err := provider.AgentNotInPlansError(info); !errors.As(err, &ae) || ae.Text.Code == texts.CodePlanAgentNotUnattended {
				t.Errorf("a plan with grok is refused as not unattended: %v", err)
			}
		case UserIDPrefix + "my-grok":
			seen++
			if info.Unattended {
				t.Errorf("the user's grok runs plan agents: %+v", info)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d of the two agents", seen)
	}
}

func TestCopilotPermissionOption(t *testing.T) {
	const base = copilotMode + "agent"
	modes := json.RawMessage(`{"currentModeId":"` + base + `","availableModes":[{"id":"` + base + `","name":"Agent"}]}`)
	options := json.RawMessage(`[{"id":"allow_all","category":"permissions","type":"select","currentValue":"on","options":[{"value":"on"},{"value":"off"}]}]`)
	sc := script.Script{Modes: modes, ConfigOptions: options, Answers: map[string]script.Answer{
		"session/set_config_option": {Result: json.RawMessage(`{"configOptions":` + strings.Replace(string(options), `"on"`, `"off"`, 1) + `}`)},
	}}
	r := newRig(t, sc)
	r.modeIDs = agentModeIDs("copilot")
	s := r.mustOpen(provider.SessionConfig{})
	if got := r.params("session/set_config_option", 0); got["value"] != "off" {
		t.Fatal(got)
	}
	if !slices.Equal(s.SwitchModes(), []koewire.PermissionMode{"default", "bypassPermissions"}) {
		t.Fatal(s.SwitchModes())
	}
	if err := s.SetPermissionMode(t.Context(), koewire.PermissionModeBypassPermissions); !errors.Is(err, provider.ErrModeUnavailable) {
		t.Fatal("accepted unconfirmed bypass", err)
	}
	if slices.Contains(s.SwitchModes(), koewire.PermissionModeBypassPermissions) {
		t.Fatal("unconfirmed bypass still offered")
	}
	if got := r.params("session/set_config_option", 1); got["value"] != "on" {
		t.Fatal(got)
	}
	sc.ConfigOptions = nil
	r = newRig(t, sc)
	r.modeIDs = agentModeIDs("copilot")
	if _, err := r.open(provider.SessionConfig{PlanAgent: &provider.PlanPolicy{Dir: r.Cwd}}); err == nil {
		t.Fatal("started without allow_all")
	}
}

func TestCopilotOptionAvailability(t *testing.T) {
	const base = copilotMode + "agent"
	const plan = copilotMode + "plan"
	modes := json.RawMessage(`{"currentModeId":"` + base + `","availableModes":[{"id":"` + base + `"},{"id":"` + plan + `"}]}`)
	const both = `[{"id":"allow_all","category":"permissions","type":"select","currentValue":"on","options":[{"value":"on"},{"value":"off"}]}]`
	off := strings.Replace(both, `"on"`, `"off"`, 1)
	onlyOff := strings.Replace(off, `{"value":"on"},`, "", 1)
	onlyOn := strings.Replace(both, `,{"value":"off"}`, "", 1)
	for _, tc := range []struct {
		name, opts, result string
		mode               koewire.PermissionMode
		fail               bool
	}{
		{"manual absent", "", "", "default", false},
		{"plan absent", "", "", "plan", false},
		{"manual managed", onlyOff, onlyOff, "default", false},
		{"plan managed", onlyOff, onlyOff, "plan", false},
		{"manual off missing", onlyOn, "", "default", true},
		{"plan off missing", onlyOn, "", "plan", true},
		{"manual unconfirmed", both, both, "default", true},
		{"plan refused", both, "", "plan", true},
		{"worker absent", "", "", "bypassPermissions", true},
		{"worker missing on", onlyOff, onlyOff, "bypassPermissions", true},
		{"worker unconfirmed", both, off, "bypassPermissions", true},
		{"worker confirmed", both, both, "bypassPermissions", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := script.Script{Modes: modes}
			if tc.opts != "" {
				sc.ConfigOptions = json.RawMessage(tc.opts)
			}
			if tc.result != "" {
				sc.Answers = map[string]script.Answer{"session/set_config_option": {Result: json.RawMessage(`{"configOptions":` + tc.result + `}`)}}
			}
			r := newRig(t, sc)
			r.modeIDs = agentModeIDs("copilot")
			cfg := provider.SessionConfig{PermissionMode: tc.mode}
			worker := tc.mode == koewire.PermissionModeBypassPermissions
			if worker {
				cfg.PermissionMode = koewire.PermissionModeDefault
				cfg.PlanAgent = &provider.PlanPolicy{Dir: r.Cwd}
			}
			s, err := r.open(cfg)
			if (err != nil) != tc.fail {
				t.Fatalf("open: %v", err)
			}
			if worker && tc.fail && !strings.Contains(err.Error(), "allow_all=on") {
				t.Fatal(err)
			}
			if tc.opts == "" && len(script.Requests(t, r.log, "session/set_config_option")) != 0 {
				t.Fatal("sent absent option")
			}
			if !worker && !tc.fail && !slices.Equal(s.SwitchModes(), []koewire.PermissionMode{"default", "plan"}) {
				t.Fatal(s.SwitchModes())
			}
			if worker {
				r.mu.Lock()
				defer r.mu.Unlock()
				if len(r.modes) == 0 || slices.Contains(r.modes[len(r.modes)-1], tc.mode) == tc.fail {
					t.Fatalf("reported %v", r.modes)
				}
			}
		})
	}
}
