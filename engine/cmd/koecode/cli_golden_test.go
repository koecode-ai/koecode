// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Golden tests of the command line: for each administration command and
// each `koecode client` subcommand, what it prints on stdout and stderr and
// its exit code for its usage, -h, a wrong argument, no engine on the
// socket, an engine that refuses the caller (a process of one of its
// sessions) and a case that works. The engine is the server alone
// (testclient.LocalServerWith) with a fake domain registered on it, so the
// texts do not depend on sessions or agents.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	goldenSessionID = "6B1C9A57-0F43-4E5C-9C11-2E6F3D2A7B01"
	goldenProjectID = "A3E0C4D2-7B5F-4C1A-8E2D-0F9B6C3A5D17"
)

// goldenDomain is the fake domain the golden engine serves: one project
// with one idle session that has a question open, until a case starts
// its agent again (restarted: a new agent has no request open).
type goldenDomain struct {
	mu        sync.Mutex
	stopped   bool
	restarted bool
}

func (d *goldenDomain) session() koewire.Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	pid, model := goldenProjectID, "opus"
	prov := koewire.AgentProviderClaudeCode
	s := koewire.Session{
		ID: goldenSessionID, Rev: 1, Name: "demo", Kind: koewire.SessionKind("standard"), ProjectID: &pid,
		Path: "/work/demo", FullPath: "/work/demo", Provider: &prov, Model: &model,
		ProviderCapabilities: []koewire.ProviderCapability{koewire.ProviderCapabilityPTYTerminal, koewire.ProviderCapabilityResume},
		Status:               koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle, ActiveSubagentIDs: []string{},
		PendingPermission: &koewire.PendingPermission{RequestID: "7b0c1a52-90de-4c1f-8a63-2f1d0c9b7e11", Tool: "AskUserQuestion", Message: koewire.Text{Text: "Which colour?"}, Question: &koewire.Question{
			Questions: []koewire.QuestionItem{{Question: "Which colour?", Options: []koewire.QuestionOption{{Label: "Red"}, {Label: "Blue"}}}},
			Answers:   []int64{},
		}},
	}
	if d.stopped {
		s.Status = koewire.SessionStatusStopped
	}
	if d.restarted {
		s.PendingPermission = nil
	}
	return s
}

// reset is the domain as every case begins with it.
func (d *goldenDomain) reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopped, d.restarted = false, false
}

func (d *goldenDomain) setStopped(v bool) {
	d.mu.Lock()
	d.stopped = v
	d.mu.Unlock()
}

func goldenProject() koewire.Project {
	root := "/work/demo"
	return koewire.Project{ID: goldenProjectID, Rev: 1, Name: "demo", Color: "blue", Icon: "folder", RootDirectory: &root}
}

// register serves the domain's methods on reg.
func (d *goldenDomain) register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCEngineInfo, func(_ rpc.Call, p *koewire.EngineInfoParams) (*koewire.EngineInfoResult, error) {
		res := &koewire.EngineInfoResult{
			Engine:       koewire.EngineInfo{EngineID: "engine-0001", EngineName: "golden", Kind: koewire.EngineKind("headless"), OS: "linux", Arch: "amd64", EngineVersion: "1.2.3"},
			Capabilities: []koewire.Capability{koewire.Capability("sessions")},
		}
		if p.Debug != nil && *p.Debug {
			res.Debug = &koewire.EngineDebugInfo{Goroutines: 12, RssBytes: 3 << 20, OpenFds: 9, ChildProcesses: 1}
		}
		return res, nil
	})
	rpc.Handle(reg, koewire.RPCSessionList, func(rpc.Call, *koewire.SessionListParams) (*koewire.SessionListResult, error) {
		return &koewire.SessionListResult{Sessions: []koewire.Session{d.session()}}, nil
	})
	rpc.Handle(reg, koewire.RPCProjectList, func(rpc.Call, *koewire.ProjectListParams) (*koewire.ProjectListResult, error) {
		return &koewire.ProjectListResult{Projects: []koewire.Project{goldenProject()}}, nil
	})
	rpc.Handle(reg, koewire.RPCProjectCreate, func(_ rpc.Call, p *koewire.ProjectCreateParams) (*koewire.ProjectCreateResult, error) {
		pr := goldenProject()
		pr.Name, pr.RootDirectory = p.Name, &p.RootDirectory
		return &koewire.ProjectCreateResult{Project: pr}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionCreate, func(_ rpc.Call, p *koewire.SessionCreateParams) (*koewire.SessionCreateResult, error) {
		s := d.session()
		if p.Name != nil {
			s.Name = *p.Name
		}
		return &koewire.SessionCreateResult{Session: s}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionSend, func(rpc.Call, *koewire.SessionSendParams) (*koewire.SessionSendResult, error) {
		return &koewire.SessionSendResult{ItemID: "item-1"}, nil
	})
	rpc.Handle(reg, koewire.RPCPermissionAnswer, func(rpc.Call, *koewire.PermissionAnswerParams) (*koewire.PermissionAnswerResult, error) {
		return &koewire.PermissionAnswerResult{}, nil
	})
	rpc.Handle(reg, koewire.RPCQuestionAnswer, func(rpc.Call, *koewire.QuestionAnswerParams) (*koewire.QuestionAnswerResult, error) {
		return &koewire.QuestionAnswerResult{}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionCancel, func(rpc.Call, *koewire.SessionCancelParams) (*koewire.SessionCancelResult, error) {
		return &koewire.SessionCancelResult{}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionClose, func(rpc.Call, *koewire.SessionCloseParams) (*koewire.SessionCloseResult, error) {
		d.setStopped(true)
		return &koewire.SessionCloseResult{}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionStart, func(rpc.Call, *koewire.SessionStartParams) (*koewire.SessionStartResult, error) {
		d.mu.Lock()
		d.stopped, d.restarted = false, true
		d.mu.Unlock()
		return &koewire.SessionStartResult{}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionClear, func(rpc.Call, *koewire.SessionClearParams) (*koewire.SessionClearResult, error) {
		return &koewire.SessionClearResult{}, nil
	})
	rpc.Handle(reg, koewire.RPCChatHistory, func(_ rpc.Call, p *koewire.ChatHistoryParams) (*koewire.ChatHistoryResult, error) {
		cursor := "item-0"
		return &koewire.ChatHistoryResult{Items: []koewire.ChatItem{
			{ID: "item-1", SessionID: p.SessionID, Rev: 1, Kind: koewire.ChatItemKind("user"), User: &koewire.ChatUser{Text: "hello"}},
			{ID: "item-2", SessionID: p.SessionID, Rev: 1, Kind: koewire.ChatItemKind("assistant"), Assistant: &koewire.ChatAssistant{Text: "hi there"}},
		}, HasMore: true, Cursor: &cursor}, nil
	})
}

// goldenEngine is a running golden engine: its socket and its domain.
type goldenEngine struct {
	sock   string
	domain *goldenDomain
	// device is the id of the one device paired with the engine.
	device string
}

// startGoldenEngine starts the golden engine; refuse makes it take every
// local client for a process of one of its sessions.
func startGoldenEngine(t *testing.T, refuse bool) *goldenEngine {
	t.Helper()
	d := &goldenDomain{}
	var device string
	srv, sock := testclient.LocalServerWith(t, func(c *server.Config) {
		if refuse {
			c.SessionOf = func(int) (string, bool) { return goldenSessionID, true }
		}
		cert, err := testclient.NewCertificate("phone")
		if err != nil {
			t.Fatal(err)
		}
		dev, err := c.Devices.Add("Phone", cert.Certificate[0], "ios")
		if err != nil {
			t.Fatal(err)
		}
		device = dev.ID
	})
	d.register(srv.Registry())
	return &goldenEngine{sock: sock, domain: d, device: device}
}

// cliCase is one run of the command line in a golden file.
type cliCase struct {
	// what the case shows: usage, -h, wrong, absent, refused or works.
	what  string
	args  []string
	stdin string
	// engine: where --socket points (none adds no --socket).
	engine string
}

// Where a case's --socket points.
const (
	engNone    = ""
	engAbsent  = "absent"
	engRefused = "refused"
	engWorks   = "works"
)

// cliGolden runs the cases and compares their transcript with
// testdata/golden/cli_<name>.golden.
func cliGolden(t *testing.T, name string, cases []cliCase) {
	t.Helper()
	works := startGoldenEngine(t, false)
	refused := startGoldenEngine(t, true)
	data := t.TempDir()
	config := t.TempDir()
	absent := filepath.Join(testutil.SocketDir(t), "none.sock")
	var b strings.Builder
	for _, c := range cases {
		works.domain.reset()
		args := make([]string, 0, len(c.args)+6)
		for _, a := range c.args {
			args = append(args, strings.ReplaceAll(a, "<DEVICE>", works.device))
		}
		switch c.engine {
		case engAbsent:
			args = append(args, "--socket", absent)
		case engRefused:
			args = append(args, "--socket", refused.sock)
		case engWorks:
			args = append(args, "--socket", works.sock)
		}
		if c.engine != engNone {
			args = append(args, "--data-dir", data)
		}
		if args[0] == "client" && len(args) > 1 && args[1] != "-h" {
			args = append(args, "--config-dir", config)
		}
		var out, errb lockedBuffer
		env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(c.stdin), stdout: &out, stderr: &errb}
		code := dispatch(env, args)
		fmt.Fprintf(&b, "### %s: koecode %s\n", c.what, strings.Join(c.args, " "))
		fmt.Fprintf(&b, "--- stdout\n%s--- stderr\n%s--- exit %d\n\n", out.String(), errb.String(), code)
	}
	got := b.String()
	for _, r := range []struct{ from, to string }{
		// On Windows the client reaches a socket's path at its pipe.
		{platform.PipeName(works.sock), "<SOCKET>"}, {platform.PipeName(refused.sock), "<SOCKET>"}, {platform.PipeName(absent), "<ABSENT>"},
		{works.sock, "<SOCKET>"}, {refused.sock, "<SOCKET>"}, {absent, "<ABSENT>"},
		{data, "<DATA>"}, {config, "<CONFIG>"}, {works.device, "<DEVICE>"}, {refused.device, "<DEVICE>"},
	} {
		got = strings.ReplaceAll(got, r.from, r.to)
	}
	got = goldenDial.ReplaceAllString(got, "dial $1: <NO ENGINE>")
	got = goldenVarying.ReplaceAllString(got, "<DATE>")
	got = goldenUUID.ReplaceAllStringFunc(got, func(id string) string {
		if id == goldenSessionID || id == goldenProjectID {
			return id
		}
		return "<UUID>"
	})
	got = goldenTs.ReplaceAllString(got, `"$1": <MS>`)
	testutil.Golden(t, filepath.Join("testdata", "golden", "cli_"+name+".golden"), got)
}

// goldenUUID is an upper-case UUID, as the client makes its message ids.
var goldenUUID = regexp.MustCompile(`[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}`)

// goldenDial is the system's words for a local socket with no engine
// (a Unix socket's connect, a pipe that is not there), which the
// client's error carries.
var goldenDial = regexp.MustCompile(`dial (?:unix|pipe) (<\w+>): [^\n]*`)

// goldenTs are the times in milliseconds a JSON answer carries.
var goldenTs = regexp.MustCompile(`"(ts|paired_at|last_seen_at)": \d+`)

// goldenVarying are the dates and times a transcript shows.
var goldenVarying = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}(:\d{2})?(Z|[+-]\d{2}:\d{2})?`)

func TestCLIGoldenAdmin(t *testing.T) {
	cliGolden(t, "status", []cliCase{
		{"usage", []string{"status", "extra"}, "", engNone},
		{"-h", []string{"status", "-h"}, "", engNone},
		{"wrong", []string{"status", "--nope"}, "", engNone},
		{"absent", []string{"status"}, "", engAbsent},
		{"refused", []string{"status"}, "", engRefused},
		{"works", []string{"status"}, "", engWorks},
	})
	cliGolden(t, "devices", []cliCase{
		{"usage", []string{"devices"}, "", engNone},
		{"-h", []string{"devices", "-h"}, "", engNone},
		{"wrong", []string{"devices", "revoke"}, "", engNone},
		{"wrong", []string{"devices", "forget", "x"}, "", engNone},
		{"absent", []string{"devices", "list"}, "", engAbsent},
		{"refused", []string{"devices", "list"}, "", engRefused},
		{"refused", []string{"devices", "revoke", "abc"}, "", engRefused},
		{"works", []string{"devices", "list"}, "", engWorks},
		{"works", []string{"devices", "revoke", "abc"}, "", engWorks},
		{"works", []string{"devices", "revoke", "<DEVICE>"}, "", engWorks},
		{"works", []string{"devices", "list"}, "", engWorks},
	})
	cliGolden(t, "pair", []cliCase{
		{"usage", []string{"pair", "extra"}, "", engNone},
		{"-h", []string{"pair", "-h"}, "", engNone},
		{"wrong", []string{"pair", "--json=maybe"}, "", engNone},
		{"absent", []string{"pair"}, "", engAbsent},
		{"refused", []string{"pair", "--json"}, "", engRefused},
		{"works", []string{"pair", "--json"}, "", engWorks},
	})
	cliGolden(t, "alerts", []cliCase{
		{"usage", []string{"alerts"}, "", engNone},
		{"-h", []string{"alerts", "-h"}, "", engNone},
		{"wrong", []string{"alerts", "api-token"}, "", engNone},
		{"absent", []string{"alerts", "status"}, "", engAbsent},
		{"refused", []string{"alerts", "status"}, "", engRefused},
		{"works", []string{"alerts", "status"}, "", engWorks},
		{"works", []string{"alerts", "test"}, "", engWorks},
	})
	cliGolden(t, "update", []cliCase{
		{"usage", []string{"update", "extra"}, "", engNone},
		{"-h", []string{"update", "-h"}, "", engNone},
		{"wrong", []string{"update", "--bogus"}, "", engAbsent},
		{"absent", []string{"update"}, "", engAbsent},
		{"refused", []string{"update"}, "", engRefused},
		{"works", []string{"update"}, "", engWorks},
	})
	cliGolden(t, "version", []cliCase{
		{"usage", []string{"version", "extra"}, "", engNone},
		{"-h", []string{"version", "-h"}, "", engNone},
		{"wrong", []string{"version", "--nope"}, "", engNone},
	})
}

// clientCases are the six cases of a client subcommand: no arguments, -h,
// wrong ones, and good ones against no engine, a refusing one and a working
// one.
func clientCases(sub string, usage, wrong, good []string) []cliCase {
	cmd := func(a []string) []string { return append([]string{"client", sub}, a...) }
	return []cliCase{
		{"usage", cmd(usage), "", engAbsent},
		{"-h", cmd([]string{"-h"}), "", engNone},
		{"wrong", cmd(wrong), "", engAbsent},
		{"absent", cmd(good), "", engAbsent},
		{"refused", cmd(good), "", engRefused},
		{"works", cmd(good), "", engWorks},
	}
}

func TestCLIGoldenClient(t *testing.T) {
	var cases []cliCase
	cases = append(cases,
		cliCase{"usage", []string{"client"}, "", engNone},
		cliCase{"-h", []string{"client", "-h"}, "", engNone},
		cliCase{"wrong", []string{"client", "frobnicate"}, "", engNone},
	)
	id := goldenSessionID
	for _, c := range []struct {
		sub                string
		usage, wrong, good []string
	}{
		{"info", nil, []string{"extra"}, nil},
		{"info", nil, []string{"--debug=maybe"}, []string{"--debug"}},
		{"sessions", nil, []string{"extra"}, nil},
		{"sessions", nil, []string{"extra"}, []string{"--json"}},
		{"projects", nil, []string{"extra"}, nil},
		{"project", nil, []string{"rename", "a", "b"}, []string{"create", "web", "/work/web"}},
		{"session", nil, []string{"create", "demo", "--provider", "nope"}, []string{"create", "demo", "--name", "second", "--no-wait"}},
		{"session", nil, []string{"destroy", "demo"}, []string{"show", "demo"}},
		{"send", []string{id}, nil, []string{"demo", "hello", "there"}},
		{"permission", []string{id}, []string{id, "maybe"}, []string{id, "allow", "--always"}},
		{"permission", []string{id}, []string{id, "deny", "--always"}, []string{"demo", "deny"}},
		{"answer", []string{id}, []string{id, "x"}, []string{"demo", "1"}},
		{"cancel", nil, []string{id, "extra"}, []string{"demo"}},
		{"close", nil, []string{id, "extra"}, []string{"demo"}},
		{"restart", nil, []string{id, "extra"}, []string{"demo"}},
		{"clear", nil, []string{id, "extra"}, []string{id}},
		{"history", nil, []string{id, "--limit", "many"}, []string{"demo", "--limit", "2"}},
		{"devices", nil, []string{"extra"}, nil},
		{"devices", nil, []string{"extra"}, []string{"--json"}},
		{"revoke", nil, []string{"a", "b"}, []string{"abc"}},
		{"revoke", nil, []string{"a", "b"}, []string{"<DEVICE>"}},
		{"rpc", nil, []string{"no.such_method"}, []string{"engine.ping"}},
		{"rpc", nil, []string{"engine.info", "[1]"}, []string{"engine.info", "{\"debug\": true}", "--json"}},
	} {
		cases = append(cases, clientCases(c.sub, c.usage, c.wrong, c.good)...)
	}
	// attach is interactive: only what it says before it connects, and
	// without an engine.
	cases = append(cases,
		cliCase{"usage", []string{"client", "attach"}, "", engAbsent},
		cliCase{"-h", []string{"client", "attach", "-h"}, "", engNone},
		cliCase{"wrong", []string{"client", "attach", "--watch", "--terminal"}, "", engAbsent},
		cliCase{"absent", []string{"client", "attach", "demo"}, "", engAbsent},
		// Commands that read only the client's configuration.
		cliCase{"usage", []string{"client", "pair"}, "", engNone},
		cliCase{"-h", []string{"client", "pair", "-h"}, "", engNone},
		cliCase{"wrong", []string{"client", "pair", "koecode://pair?x", "--pin", "1234"}, "", engNone},
		cliCase{"wrong", []string{"client", "pair", "not-a-link"}, "", engNone},
		cliCase{"usage", []string{"client", "engines", "extra"}, "", engNone},
		cliCase{"-h", []string{"client", "engines", "-h"}, "", engNone},
		cliCase{"works", []string{"client", "engines"}, "", engNone},
		cliCase{"works", []string{"client", "engines", "--json"}, "", engNone},
		cliCase{"wrong", []string{"client", "info", "--engine", "nowhere"}, "", engNone},
	)
	cliGolden(t, "client", cases)
}
