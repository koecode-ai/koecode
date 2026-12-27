// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// dialKoeWire is a KoeWire client on the engine's local socket announcing caps.
func (r *serveRun) dialKoeWire(t *testing.T, caps ...koewire.Capability) *testclient.KoeWire {
	t.Helper()
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{Socket: r.sock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return testclient.ConnectKoeWireWith(t, raw, true, caps...)
}

// dialDeviceKoeWire pairs a device named name with the engine and connects it
// over mTLS as a KoeWire client: the user's own client, whose prompts
// speak as the user (a local client's do not).
func (r *serveRun) dialDeviceKoeWire(t *testing.T, name string) *testclient.KoeWire {
	t.Helper()
	cert, err := testclient.NewCertificate(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.engine.devices.Add(name, cert.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{
		Addr: r.tcpAddr(t), Certificate: &cert, FP: r.engine.id.FingerprintHex()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return testclient.ConnectKoeWire(t, raw, true)
}

// `koecode serve` serves the plan.* methods over its store in
// <data>/plans: a client reads a plan, changes it
// and sees its plan.upsert, archives it and deletes it. The plan is made
// of steps, with the engine's plans service: no KoeWire method writes
// steps.
func TestServePlans(t *testing.T) {
	r := startServe(t, script.Script{})
	root := r.cwd
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	c := r.dialKoeWire(t)
	// Made, and read.
	rec, _, err := r.engine.planSvc.CreatePlan(plans.Actor{Kind: plans.ActorUser}, proj.ID, plans.PlanFields{
		Title: ptr("Motor"), Goal: ptr("Los planes viven en el motor."), Steps: []plans.StepInput{{Title: "Planes", Brief: "Guarda los planes."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	planID := rec.Plan.ID
	if rec.Plan.Number != 1 || rec.Plan.Status != koewire.PlanStatusDrafting {
		t.Fatalf("the plan made %+v", rec.Plan)
	}
	if _, err := os.Stat(filepath.Join(r.engine.dirs.State, plans.DirName, planID+".json")); err != nil {
		t.Errorf("plan file in <data>/plans: %v", err)
	}
	res := c.Call(koewire.MethodPlanGet, &koewire.PlanGetParams{PlanID: planID})
	got := rpctest.Decode[koewire.PlanGetResult](t, res)
	if len(got.Plan.Steps) != 1 || got.Plan.Steps[0].Title != "Planes" {
		t.Fatalf("plan.get %+v", got.Plan)
	}

	// An edit's plan.upsert is later than plan.get's as_of_seq.
	goal := "Los planes viven en el motor, y sus pasos también."
	if _, err := r.engine.planSvc.UpdatePlan(plans.Actor{}, planID, plans.PlanFields{Goal: &goal}); err != nil {
		t.Fatal(err)
	}
	up, fr := testclient.ExpectKoeWire(t, c, func(m *koewire.PlanUpsert) bool { return m.Plan.ID == planID && m.Plan.Goal == goal })
	if up.ProjectID != proj.ID || !slices.Equal(up.StepIDs, []string{got.Plan.Steps[0].ID}) || fr.Seq == nil || res.AsOfSeq == nil || int64(*fr.Seq) <= *res.AsOfSeq {
		t.Errorf("plan.upsert %+v seq %v (plan.get at %d)", up, fr.Seq, res.AsOfSeq)
	}

	// Archive and delete, through the same socket.
	arch := rpctest.Decode[koewire.PlanArchiveResult](t, c.Call(koewire.MethodPlanArchive, &koewire.PlanArchiveParams{PlanID: planID}))
	if arch.Plan.Status != koewire.PlanStatusArchived {
		t.Errorf("plan.archive %+v", arch.Plan)
	}
	m, _ := koewire.ToMap(&koewire.PlanDeleteParams{PlanID: planID})
	c.SendKoeWire(&koewire.RPC{ID: "delete", Method: koewire.MethodPlanDelete, Params: m})
	removed, deleted := false, false
	for !removed || !deleted {
		fr, _, err := c.Frame(testutil.Context(t, 10*time.Second))
		if err != nil {
			t.Fatalf("waiting for plan.delete and plan.removed: %v", err)
		}
		switch msg := fr.Msg.(type) {
		case *koewire.RPCResult:
			if msg.ID == "delete" {
				deleted = rpctest.Decode[koewire.PlanDeleteResult](t, msg).PlanID == planID
			}
		case *koewire.PlanRemoved:
			removed = removed || msg.PlanID == planID && msg.ProjectID == proj.ID
		}
	}
	if _, err := os.Stat(filepath.Join(r.engine.dirs.State, plans.DirName, planID)); !os.IsNotExist(err) {
		t.Errorf("documents folder after plan.delete: %v", err)
	}
}

// mcpRun is what fakeclaude recorded of the koecode MCP server for prompt:
// the tools it listed and each tools/call's text and error flag, in order.
type mcpRun struct {
	tools []string
	texts []string
	isErr []bool
}

// readMCPCalls is what fakeclaude recorded for prompt, a script of calls
// tools/call.
func readMCPCalls(t *testing.T, path, prompt string, calls int) mcpRun {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var run mcpRun
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var x script.MCPExchange
		if json.Unmarshal([]byte(line), &x) != nil || x.Prompt != prompt {
			continue
		}
		if x.Failure != "" || len(x.Error) > 0 {
			t.Fatalf("MCP %s %s: %s %s", x.Method, x.Tool, x.Failure, x.Error)
		}
		switch x.Method {
		case "tools/list":
			var list struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			}
			if err := json.Unmarshal(x.Result, &list); err != nil {
				t.Fatal(err)
			}
			for _, tool := range list.Tools {
				run.tools = append(run.tools, tool.Name)
			}
		case "tools/call":
			var res struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			}
			if err := json.Unmarshal(x.Result, &res); err != nil || len(res.Content) != 1 {
				t.Fatalf("tools/call %s: %s %v", x.Tool, x.Result, err)
			}
			run.texts = append(run.texts, res.Content[0].Text)
			run.isErr = append(run.isErr, res.IsError)
		}
	}
	if len(run.texts) != calls {
		t.Fatalf("%d tools/call for %q, want %d", len(run.texts), prompt, calls)
	}
	return run
}

// stepToolCalls are the plan tools a session's agent calls in
// TestServePlanTools: a plan of two steps, reading it, then delete_plan of
// the plan number 1.
var stepToolCalls = []script.MCPToolCall{
	{Name: "create_plan", Arguments: map[string]any{"title": "Web", "goal": "La web nueva", "steps": []any{
		map[string]any{"title": "Modelo", "brief": "Los datos."},
		map[string]any{"title": "Pantalla", "brief": "La pantalla."},
	}}},
	{Name: "get_plan"},
	{Name: "delete_plan", Arguments: map[string]any{"plan": "1"}},
}

// A session's agent (fakeclaude) defines a plan of steps through `koecode
// mcp` on the real engine and reads it with get_plan; delete_plan is not
// in a standard session's catalogue and calling it is an error. Then the
// orchestrator (a fake one standing in for Koe) sees and uses it, while its
// other calls find two open plans and ask for `plan`.
func TestServePlanTools(t *testing.T) {
	out := filepath.Join(t.TempDir(), "mcp.jsonl")
	var koeID atomic.Value
	koeID.Store("")
	role := func(id string) catalog.Role {
		if id != "" && id == koeID.Load().(string) {
			return catalog.RoleOrchestrator
		}
		return catalog.RoleStandard
	}
	t.Setenv(catalog.RoleEnv, "")
	r := startServeRole(t, script.Script{Turns: [][]script.Step{{
		{MCP: &script.MCPSession{Out: out, Calls: stepToolCalls}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}}, role)
	root := r.cwd
	proj, err := r.engine.mgr.CreateProject(koewire.Project{Name: "Proyecto", Color: "blue", Icon: "folder", RootDirectory: &root})
	if err != nil {
		t.Fatal(err)
	}
	send := func(s koewire.Session, prompt string) {
		t.Helper()
		turn := clientJSON[client.Turn](t, r, "send", s.ID, prompt, "--wait")
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: "+prompt {
			t.Fatalf("turn %+v", turn)
		}
	}

	// A standard session of the project.
	web := clientJSON[koewire.Session](t, r, "session", "create", proj.ID, "--name", "web")
	waitState(t, r, web.ID, "ready")
	send(web, "Define el plan")
	run := readMCPCalls(t, out, "Define el plan", len(stepToolCalls))
	if slices.Contains(run.tools, "delete_plan") || !slices.Contains(run.tools, "create_plan") || !slices.Contains(run.tools, "get_plan") {
		t.Errorf("standard tools/list: %v", run.tools)
	}
	for i, txt := range run.texts[:2] {
		if run.isErr[i] {
			t.Fatalf("%s: %s", stepToolCalls[i].Name, txt)
		}
	}
	// Drafting, number 1, its file in <data>/plans.
	var created struct {
		Success bool
		Plan    struct {
			ID     string
			Number int
			Status string
		}
	}
	if err := json.Unmarshal([]byte(run.texts[0]), &created); err != nil || !created.Success || created.Plan.Number != 1 || created.Plan.Status != "drafting" {
		t.Fatalf("create_plan: %s %v", run.texts[0], err)
	}
	file := filepath.Join(r.engine.dirs.State, plans.DirName, created.Plan.ID+".json")
	if _, err := os.Stat(file); err != nil {
		t.Errorf("plan file: %v", err)
	}
	// get_plan: the goal and the two steps, in order.
	var got struct {
		Number int
		Goal   string
		Steps  []struct {
			Number int
			Title  string
		}
	}
	if err := json.Unmarshal([]byte(run.texts[1]), &got); err != nil {
		t.Fatalf("get_plan %s: %v", run.texts[1], err)
	}
	var titles []string
	for _, s := range got.Steps {
		titles = append(titles, s.Title)
	}
	if want := []string{"Modelo", "Pantalla"}; got.Number != 1 || got.Goal != "La web nueva" || !slices.Equal(titles, want) {
		t.Errorf("get_plan: %v, want %v\n%s", titles, want, run.texts[1])
	}
	// delete_plan is the orchestrator's.
	if !run.isErr[2] || run.texts[2] != catalog.NotAvailable("delete_plan") {
		t.Errorf("standard delete_plan: %v %q", run.isErr[2], run.texts[2])
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the plan went: %v", err)
	}

	// The fake orchestrator: its koecode mcp lists delete_plan (the
	// variable it inherits) and the engine lets it through (its session's
	// role).
	t.Setenv(catalog.RoleEnv, string(catalog.RoleOrchestrator))
	koe := clientJSON[koewire.Session](t, r, "session", "create", proj.ID, "--name", "driver")
	koeID.Store(koe.ID)
	waitState(t, r, koe.ID, "ready")
	send(koe, "Borra el plan")
	run = readMCPCalls(t, out, "Borra el plan", len(stepToolCalls))
	if !slices.Contains(run.tools, "delete_plan") {
		t.Errorf("orchestrator tools/list: %v", run.tools)
	}
	if run.isErr[0] || !strings.Contains(run.texts[0], "The project has other open plans (1 «Web»): pass `plan: 2` in every call about this one.") {
		t.Errorf("second create_plan: %s", run.texts[0])
	}
	open := "project 'Proyecto' has 2 open plans: 2 «Web» (drafting), 1 «Web» (drafting); pass `plan` (its number or UUID)"
	if want := "get_plan failed: " + open; !run.isErr[1] || run.texts[1] != want {
		t.Errorf("get_plan: %q, want %q", run.texts[1], want)
	}
	if run.isErr[2] || !strings.Contains(run.texts[2], `"deleted": "Plan 1 «Web»"`) {
		t.Errorf("orchestrator delete_plan: %s", run.texts[2])
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the deleted plan's file: %v", err)
	}
}

// A plan's [KoeCode] notice is never typed into a session while a client
// typed into its agent terminal less than session.RecentTyping ago, even
// with the input box read empty: it waits in the session's queue and
// nothing reaches the agent. Once the window's own deadline passes, the
// gate's change signal lets the queue deliver it as one prompt of its own.
func TestPlanNoticeWaitsForTheTyping(t *testing.T) {
	var mu sync.Mutex
	var windowEnds []func()
	afterFunc := func(d time.Duration, f func()) session.Timer {
		mu.Lock()
		defer mu.Unlock()
		if d == session.RecentTyping {
			windowEnds = append(windowEnds, f)
		}
		return time.AfterFunc(time.Hour, func() {}) // never fires within the test
	}
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) { h.sessionAfterFunc = afterFunc })
	// prompts counts the prompts the agent got (fakeclaude's log).
	prompts := func() int {
		b, err := os.ReadFile(r.fake.Log)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), " prompt ")
	}
	testutil.SetHome(t, t.TempDir())
	phone := r.dialKoeWire(t)
	koe := rpctest.Decode[koewire.KoeEnsureResult](t, phone.Call(koewire.MethodKoeEnsure, &koewire.KoeEnsureParams{})).Session
	waitState(t, r, koe.ID, "ready")

	r.engine.mgr.TerminalInput(koe.ID, term.SlotAgent, provenance.Device("d1", "iPhone"), []byte("hola, quiero\x15"))
	notice := plans.NoticeDigest{Text: provenance.AppMessagePrefix + "Plan 1 «Web» ready for review", PlanID: "p1"}
	if got := r.engine.queuePlanNotice(koe.ID, "0c000000-0000-4000-8000-0000000000e1", notice); got != plans.Queued {
		t.Fatalf("hand-over while the user types: %v, want Queued", got)
	}
	r.engine.messages.Settle()
	if n := prompts(); n != 0 {
		t.Fatalf("the agent got %d prompts while the user typed", n)
	}
	// The typing window's end is the gate's change: the queue delivers it.
	mu.Lock()
	ends := windowEnds
	mu.Unlock()
	ends[len(ends)-1]()
	waitFor(t, 20*time.Second, "the notice's prompt", func() bool { return prompts() == 1 })
}
