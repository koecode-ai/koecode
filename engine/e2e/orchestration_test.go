// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// The whole orchestration cycle on one real `koecode serve`, with
// fakeclaude as Koe, as a project session and as the plan agents
// (`claude -p`), over a temporary repository. Koe defines a plan of steps
// with `koecode mcp` (a block with its contract: two steps of work and a
// review) and starts it in a turn the user opened; the agent of the first
// step stops it with a question; Koe, the plan's owner, hears it in one
// [KoeCode] digest and posts nothing, and no item opens in the book of
// escalations; the iPad (a paired device) answers the step itself, as the
// user, as answer_step does, without Koe; the steps are done, the review
// passes and the plan completes.
//
// The plans' notices coalesce in half a second (KOECODE_E2E_FAST_WAKE,
// cmd/koecode/wake_e2e.go): every rule is the production one.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// The test's names and texts.
const (
	orchProject  = "Puerta"
	orchPlan     = "Telemetría"
	orchQuestion = "¿MQTT o HTTP para la telemetría?"
	orchAnswer   = "MQTT, con el tópico documentado"
	// orchUserAnswered opens the [KoeCode] message with the user's answers
	// from the decision inbox (autonomy's TellKoe): Koe must not get one
	// for the plan's stopped step, whose answer is the step's.
	orchUserAnswered = provenance.AppMessagePrefix + "The user answered from the decision inbox"

	// The session Koe hands work to, which gets Koe's footprint.
	orchHandOff      = "Encarga la primera fase a una sesión nueva"
	orchWorker       = "trabajador"
	orchWorkerPrompt = "Haz la primera fase"
	orchWorkerReply  = "Primera fase hecha"
	orchKoeSent      = "Sigue con la segunda fase"
	orchKoeSentReply = "Segunda fase hecha"
)

// orchGitEnv is git's identity for the engine's commits: a CI container has
// none.
var orchGitEnv = []string{
	"GIT_AUTHOR_NAME=KoeCode Test", "GIT_COMMITTER_NAME=KoeCode Test",
	"GIT_AUTHOR_EMAIL=test@koecode.invalid", "GIT_COMMITTER_EMAIL=test@koecode.invalid",
}

// orchGit runs git in dir with the test's identity.
func orchGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), orchGitEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// orchMCP is an MCP step of Koe's: the calls, recorded in out.
func orchMCP(out string, calls ...script.MCPToolCall) script.Step {
	return script.Step{MCP: &script.MCPSession{Out: out, Calls: calls}}
}

// orchCall is a plan tool's call on the test's project and plan.
func orchCall(name string, args map[string]any) script.MCPToolCall {
	a := map[string]any{"project": orchProject}
	if name != "create_plan" {
		a["plan"] = "1"
	}
	for k, v := range args {
		a[k] = v
	}
	return script.MCPToolCall{Name: name, Arguments: a}
}

// orchSteps is the plan's tree: a block with its contract, holding the
// two steps of work and the review of them (1 Telemetría, 2 Transporte,
// 3 Cliente, 4 Revisión).
func orchSteps() []any {
	return []any{map[string]any{
		"title": "Telemetría", "brief": "La telemetría del dispositivo.",
		"contract": map[string]any{"criteria": []any{
			map[string]any{"text": "El transporte y el cliente funcionan.", "check": "go test ./..."},
		}},
		"steps": []any{
			map[string]any{"title": "Transporte", "brief": "Elegir y montar el transporte."},
			map[string]any{"title": "Cliente", "brief": "El cliente sobre el transporte."},
			map[string]any{"title": "Revisión", "kind": "review"},
		},
	}}
}

// orchKoeScript is what Koe does with each prompt it gets, and the worker
// Koe hands work to (in workerDir) with its own.
func orchKoeScript(out, workerDir string) []script.Step {
	return []script.Step{{
		PromptCases: map[string][]script.Step{
			// In a turn the user opened, Koe defines the plan and
			// starts it.
			"Crea el plan": {
				orchMCP(out,
					orchCall("create_plan", map[string]any{"title": orchPlan, "goal": "Telemetría del dispositivo", "steps": orchSteps()}),
					orchCall("start_plan", nil),
				),
				script.Say("Plan lanzado"),
				script.Stop(),
			},
			// In a turn the user opened, Koe hands work to a new
			// session: creating it puts Koe's footprint on it, and Koe
			// sends it the work.
			orchHandOff: {
				orchMCP(out,
					script.MCPToolCall{Name: "create_session", Arguments: map[string]any{"path": workerDir, "name": orchWorker}},
					script.MCPToolCall{Name: "send_message", Arguments: map[string]any{
						"to": orchWorker, "message": orchWorkerPrompt, "reason": "La primera fase.",
					}},
				),
				script.Say("Sesión creada"),
				script.Stop(),
			},
			// The worker's first turn (one script plays every session).
			orchWorkerPrompt: {script.Say(orchWorkerReply), script.Stop()},
			// The worker's turn with what Koe sent: exactly its text,
			// as the user's word.
			orchKoeSent: {script.Say(orchKoeSentReply), script.Stop()},
		},
		PromptContains: []script.PromptCase{
			// The plan completed, every step done: Koe
			// integrates it in the turn its notice opens.
			{When: []string{provenance.AppMessagePrefix, "plan completed"}, Steps: []script.Step{
				orchMCP(out, orchCall("integrate_plan", nil)),
				script.Say("Plan integrado"),
				script.Stop(),
			}},
			// The worker, with Koe's footprint, finished its turn. Koe tries to
			// integrate again (refused: already integrated), and sends
			// the next step with send_message. It thinks for a moment
			// first: the user starts typing in the worker meanwhile,
			// so the message waits for them.
			{When: []string{provenance.AppMessagePrefix, " finished its turn: " + provenance.DataOpen + provenance.SessionSource(orchWorker) + provenance.DataOpenEnd + " " + orchWorkerReply}, Steps: []script.Step{
				{SleepMS: 4000},
				orchMCP(out,
					orchCall("integrate_plan", nil),
					script.MCPToolCall{Name: "send_message", Arguments: map[string]any{
						"to": orchWorker, "message": orchKoeSent,
						"reason": "Terminó la primera fase y los tests pasan.",
					}},
				),
				script.Say("Enviado"),
				script.Stop(),
			}},
		},
		// Any other digest (the stopped step, which the user answers; the
		// plan's state): nothing to do.
		Default: []script.Step{script.Say("Visto"), script.Stop()},
	}}
}

// orchAgentsScript is what the plan agents do: the first agent of step 2
// stops it with the question, the one that has the answer does it; step 3
// is done at once; the review finds the contract met.
func orchAgentsScript(out string) *script.PrintScript {
	return &script.PrintScript{
		IsError: true, Result: "fakeclaude: no case for this brief", Exit: 1,
		Cases: []script.PrintCase{
			{When: []string{"Do step #2 «", orchAnswer}, Script: orchStepDone(out, "transporte.txt", "mqtt\n")},
			{When: []string{"Do step #2 «"}, Script: script.PrintScript{Steps: []script.PrintStep{
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "finish_step", Arguments: map[string]any{
					"outcome": "question", "reason": orchQuestion,
				}}}}},
			}}},
			{When: []string{"Do step #3 «"}, Script: orchStepDone(out, "cliente.txt", "cliente\n")},
			{When: []string{"You are the reviewer of review step #4 «"}, Script: script.PrintScript{Steps: []script.PrintStep{
				{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "finish_step", Arguments: map[string]any{
					"outcome": "done", "verdict": map[string]any{
						"criteria": []any{map[string]any{"criterion": 1, "met": true, "evidence": "go test ./... ok"}},
						"findings": []any{},
					},
				}}}}},
			}}},
		},
	}
}

// orchStepDone writes file in the app's folder of the working copy and
// closes the step with its handoff; the engine commits what it left.
func orchStepDone(out, file, text string) script.PrintScript {
	return script.PrintScript{Steps: []script.PrintStep{
		{Write: &script.PrintWrite{Path: "{{cwd}}/app/" + file, Text: text}},
		{MCP: &script.MCPSession{Out: out, Calls: []script.MCPToolCall{{Name: "finish_step", Arguments: map[string]any{
			"outcome": "done", "done": "Hecho: app/" + file, "deviations": "ninguna", "doubts": "ninguna", "next": "nada",
		}}}}},
	}}
}

// orchCheckCalls checks that Koe made the calls want for prompt, in order,
// and none failed; it returns their results' texts.
func orchCheckCalls(t *testing.T, out, prompt string, want ...string) []string {
	t.Helper()
	var names, texts []string
	for _, x := range mcpCalls(t, out, prompt) {
		names = append(names, x.Tool)
		r := toolResult(t, x)
		if r.IsError {
			t.Fatalf("Koe's %s failed: %s", x.Tool, r.text())
		}
		texts = append(texts, r.text())
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("Koe's calls for %q: %v, want %v", firstLine(prompt), names, want)
	}
	return texts
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

// orchEngine prepares the engine of the test: the repository with the
// app's folder on main, the plans' settings (worktrees under the
// test's folder), git's identity, and the wake in seconds.
func orchEngine(t *testing.T, sc script.Script) *engine {
	t.Helper()
	e := newEngine(t, sc)
	e.listen = "127.0.0.1:0" // the iPad pairs over TCP
	e.extraEnv = append(e.extraEnv, orchGitEnv...)
	e.extraEnv = append(e.extraEnv, "KOECODE_E2E_FAST_WAKE=1")
	if err := os.MkdirAll(filepath.Join(e.cwd, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"README.md", "app/README.md"} {
		if err := os.WriteFile(filepath.Join(e.cwd, f), []byte(f+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	orchGit(t, e.cwd, "init", "-q", "-b", "main")
	orchGit(t, e.cwd, "add", "-A")
	orchGit(t, e.cwd, "commit", "-q", "-m", "init")

	// The disk check off: a test machine may have less free space than a build needs.
	settings, _ := json.Marshal(plans.Settings{WorktreeRoot: filepath.Join(filepath.Dir(e.data), "worktrees"), AgentTimeoutMinutes: 15, MinFreeDiskGB: -1})
	if err := os.MkdirAll(filepath.Join(e.data, plans.DirName), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.data, plans.DirName, plans.SettingsFileName), settings, 0o600); err != nil {
		t.Fatal(err)
	}
	return e
}

// orchKoeMessages are the prompts typed into Koe that start with the
// [KoeCode] prefix, oldest first.
func orchKoeMessages(t *testing.T, c *client.Conn, koeID string) []string {
	t.Helper()
	limit := int64(500)
	page := call(t, c, koewire.RPCChatHistory, &koewire.ChatHistoryParams{SessionID: koeID, Limit: &limit})
	var got []string
	for _, it := range page.Items {
		if it.Kind == koewire.ChatItemKindUser && it.User != nil && strings.HasPrefix(it.User.Text, provenance.AppMessagePrefix) {
			got = append(got, it.User.Text)
		}
		// The engine's own prompts show as the app's peer items, the
		// prefix taken off; a digest that showed as both would count twice.
		if it.Kind == koewire.ChatItemKindPeer && it.Peer != nil && it.Peer.PeerKind == koewire.ChatPeerKindApp {
			got = append(got, provenance.AppMessagePrefix+it.Peer.Text)
		}
	}
	return got
}

// orchWait polls cond until it holds or within passes.
func orchWait(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// orchPlanOf is the project's first plan.
func orchPlanOf(t *testing.T, c *client.Conn, projectID string) (koewire.Plan, bool) {
	t.Helper()
	list := call(t, c, koewire.RPCPlanList, &koewire.PlanListParams{ProjectID: projectID})
	for _, p := range list.Plans {
		if p.Number == 1 {
			return call(t, c, koewire.RPCPlanGet, &koewire.PlanGetParams{PlanID: p.ID}).Plan, true
		}
	}
	return koewire.Plan{}, false
}

// orchWaitPlan waits for the first plan to reach want (or any of also); it fails at
// once when the plan settles on another end.
func orchWaitPlan(t *testing.T, e *engine, c *client.Conn, projectID string, within time.Duration, want koewire.PlanStatus, also ...koewire.PlanStatus) koewire.Plan {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		plan, ok := orchPlanOf(t, c, projectID)
		if ok && (plan.Status == want || slices.Contains(also, plan.Status)) {
			return plan
		}
		if ok && (plan.Status == koewire.PlanStatusAborted) || time.Now().After(deadline) {
			b, _ := json.MarshalIndent(plan, "", "  ")
			t.Fatalf("the plan is %q, want %q:\n%s\nengine:\n%s", plan.Status, want, b, e.logs())
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// orchPad is the iPad's connection, read all the time (so that the engine
// never sees it fall behind) and recorded: every frame it got, in order,
// for the checks of the iPad's board.
type orchPad struct {
	conn *client.Conn

	mu     sync.Mutex
	frames []koewire.Frame
	err    error
	more   chan struct{} // closed when a frame (or the end) arrives
}

func newOrchPad(t *testing.T, conn *client.Conn) *orchPad {
	p := &orchPad{conn: conn, more: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.Cleanup(func() { cancel(); conn.Close(); <-done })
	go func() {
		defer close(done)
		for {
			f, err := conn.Next(ctx)
			p.mu.Lock()
			if err != nil {
				p.err = err
			} else {
				p.frames = append(p.frames, f)
			}
			close(p.more)
			p.more = make(chan struct{})
			p.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return p
}

// send writes a message to the engine.
func (p *orchPad) send(t *testing.T, msg koewire.Message) {
	t.Helper()
	if err := p.conn.Send(koewirectx(t), msg); err != nil {
		t.Fatalf("the iPad's send %T: %v", msg, err)
	}
}

// next waits for the first frame from *from on that matches ok, and moves
// *from past it.
func (p *orchPad) next(t *testing.T, from *int, within time.Duration, what string, ok func(koewire.Frame) bool) koewire.Frame {
	t.Helper()
	timeout := time.After(within)
	for {
		p.mu.Lock()
		frames, err, more := p.frames, p.err, p.more
		p.mu.Unlock()
		for ; *from < len(frames); *from++ {
			if ok(frames[*from]) {
				*from++
				return frames[*from-1]
			}
		}
		if err != nil {
			t.Fatalf("the iPad's connection ended waiting for %s: %v", what, err)
		}
		select {
		case <-more:
		case <-timeout:
			t.Fatalf("the iPad timed out waiting for %s", what)
		}
	}
}

// all are the frames so far.
func (p *orchPad) all() []koewire.Frame {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.frames)
}

// orchBoardPlan is the status of planID when f is its plan.upsert.
func orchBoardPlan(f koewire.Frame, planID string) (status koewire.PlanStatus, ok bool) {
	m, is := f.Msg.(*koewire.PlanUpsert)
	if !is || m.Plan.ID != planID {
		return "", false
	}
	return m.Plan.Status, true
}

// orchLog is Koe's log, newest first (autonomy_log.list).
func orchLog(t *testing.T, c *client.Conn) []koewire.AutonomyLogItem {
	t.Helper()
	return call(t, c, koewire.RPCAutonomyLogList, &koewire.AutonomyLogListParams{}).Items
}

// orchLogItem waits for the log's newest item that matches ok.
func orchLogItem(t *testing.T, c *client.Conn, what string, ok func(koewire.AutonomyLogItem) bool) koewire.AutonomyLogItem {
	t.Helper()
	var found koewire.AutonomyLogItem
	orchWait(t, 30*time.Second, what+" in Koe's log", func() bool {
		for _, it := range orchLog(t, c) {
			if ok(it) {
				found = it
				return true
			}
		}
		return false
	})
	return found
}

// orchIs reports whether the optional value v is want.
func orchIs[T comparable](v *T, want T) bool { return v != nil && *v == want }

// orchSendSteps are the outcomes of Koe's send id in the log's file, in
// order (the KoeWire list shows only the last one).
func orchSendSteps(e *engine, id string) []autonomy.LogOutcome {
	var steps []autonomy.LogOutcome
	for _, l := range strings.Split(readFile(filepath.Join(e.data, autonomy.DirName, autonomy.LogFile)), "\n") {
		var en autonomy.LogEntry
		if json.Unmarshal([]byte(l), &en) == nil && en.Kind == autonomy.LogDelegation && en.Delegation != nil && en.Delegation.ID == id {
			steps = append(steps, en.Delegation.Outcome)
		}
	}
	return steps
}

// TestE2EOrchestration: Koe plans, the iPad answers the step that stopped,
// the plan is done, reviewed and integrated, and Koe sends work to a session with its
// footprint.
func TestE2EOrchestration(t *testing.T) {
	out := filepath.Join(t.TempDir(), "koe-mcp.jsonl")
	agentsOut := filepath.Join(t.TempDir(), "agents-mcp.jsonl")
	workerDir := filepath.Join(t.TempDir(), "trabajador")
	e := orchEngine(t, script.Script{
		Turns:     [][]script.Step{orchKoeScript(out, workerDir)},
		PrintMode: orchAgentsScript(agentsOut),
	})
	e.start(t)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("Koe's MCP calls:\n%s\nagents' MCP calls:\n%s", readFile(out), readFile(agentsOut))
		}
	})

	// The iPad: paired over TCP+mTLS, with the plans and the decisions.
	ipad := newKoeWireDevice(t, "iPad")
	eng := ipad.pairPIN(t, e)
	cert, err := ipad.cfg.Identity(ipad.name)
	if err != nil {
		t.Fatal(err)
	}
	padConn, err := client.Dial(koewirectx(t), client.Options{Engine: &eng, Certificate: &cert, DeviceName: ipad.name, AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial the iPad: %v", err)
	}
	pad := newOrchPad(t, padConn)

	// The project and Koe, over KoeWire on the local socket.
	c4, err := client.Dial(koewirectx(t), client.Options{Socket: e.sock, DeviceName: "e2e", AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial KoeWire: %v", err)
	}
	t.Cleanup(func() { c4.Close() })
	proj := call(t, c4, koewire.RPCProjectCreate,
		&koewire.ProjectCreateParams{Name: orchProject, RootDirectory: e.cwd}).Project
	koe := call(t, c4, koewire.RPCKoeEnsure, &koewire.KoeEnsureParams{}).Session
	e.waitState(t, koe.ID, "ready")

	// The iPad lists the project's plans, as its Plan tab does: none
	// yet.
	board := 0
	if plans := call(t, padConn, koewire.RPCPlanList, &koewire.PlanListParams{ProjectID: proj.ID}).Plans; len(plans) != 0 {
		t.Fatalf("the iPad's first plan.list %+v", plans)
	}

	// The user speaks to Koe from a paired device: `koecode client` over
	// mTLS with the iPad's identity. A local cli client's prompt would not
	// open the turn as the user's.
	asUser := []string{"--engine", e.tcpAddr, "--config-dir", ipad.cfg.Dir}

	// Koe defines the plan with koecode mcp and starts it in a turn
	// the user opened; the plan runs.
	turn := clientJSON[client.Turn](t, e, append([]string{"send", koe.ID, "Crea el plan de telemetría y lánzalo", "--wait"}, asUser...)...)
	if turn.Outcome != client.OutcomeFinished {
		t.Fatalf("Koe's turn %+v", turn)
	}
	texts := orchCheckCalls(t, out, "Crea el plan de telemetría y lánzalo",
		"create_plan", "start_plan")
	var started struct {
		Success bool   `json:"success"`
		Status  string `json:"status"`
		Branch  string `json:"branch"`
	}
	if err := json.Unmarshal([]byte(texts[len(texts)-1]), &started); err != nil || !started.Success || started.Status != "running" {
		t.Fatalf("start_plan answered %q (%v), want running", texts[len(texts)-1], err)
	}
	plan, ok := orchPlanOf(t, c4, proj.ID)
	if !ok || plan.Title != orchPlan || len(plan.Steps) != 4 || plan.Run == nil || plan.Run.Owner == nil || *plan.Run.Owner != koewire.PlanOwnerKindKoe || plan.Run.StartedBy != nil {
		t.Fatalf("plan after start_plan %+v", plan)
	}
	// plan.get carries the steps without their long texts: the block's
	// contract shows as has_contract.
	if block := plan.Steps[0]; block.Title != "Telemetría" || block.HasContract == nil || !*block.HasContract {
		t.Fatalf("the block after start_plan %+v, want it with its contract", block)
	}
	t.Logf("the plan is running on %s, started by Koe (now %s)", started.Branch, plan.Status)

	// The step's agent stops it: Koe, the plan's owner, hears it in one
	// digest.
	var digest string
	orchWait(t, 30*time.Second, "the digest with the stopped step", func() bool {
		stopped := 0
		for _, m := range orchKoeMessages(t, c4, koe.ID) {
			if strings.Contains(m, "STOPPED") {
				stopped++
				digest = m
			}
		}
		if stopped > 1 {
			t.Fatalf("%d [KoeCode] digests with the stopped step, want 1:\n%s", stopped, strings.Join(orchKoeMessages(t, c4, koe.ID), "\n---\n"))
		}
		return stopped == 1
	})
	if !strings.Contains(digest, "#2 «Transporte»") || !strings.Contains(digest, orchQuestion) {
		t.Fatalf("digest of the stopped step:\n%s", digest)
	}
	t.Logf("one digest with the stopped step")

	// The plan's stop opens no item in the book of escalations: the iPad
	// answers the step itself, as the user.
	if open := call(t, padConn, koewire.RPCDecisionList, &koewire.DecisionListParams{}).Decisions; len(open) != 0 {
		t.Fatalf("open decisions with the step stopped %+v", open)
	}
	plan, _ = orchPlanOf(t, c4, proj.ID)
	transport := plan.Steps[1]
	if transport.Number != 2 || transport.Stop == nil {
		t.Fatalf("step #2 is not stopped: %+v", transport)
	}
	answer := orchAnswer
	call(t, padConn, koewire.RPCPlanAnswerStep, &koewire.PlanAnswerStepParams{PlanID: plan.ID, StepID: transport.ID, Answer: &answer})

	// The plan completes, and its digest wakes Koe, which integrates it at
	// once: the plan may already be merged here.
	plan = orchWaitPlan(t, e, c4, proj.ID, 120*time.Second, koewire.PlanStatusCompleted, koewire.PlanStatusMerged)
	for _, s := range plan.Steps {
		if s.Status == nil || *s.Status != koewire.PlanStepStatusDone {
			t.Fatalf("step #%d «%s» is not done: %+v", s.Number, s.Title, s)
		}
	}
	// The review's verdict is a long text of its step, read with plan.step;
	// the plan has no correction of it.
	review := call(t, c4, koewire.RPCPlanStep, &koewire.PlanStepParams{PlanID: plan.ID, StepID: plan.Steps[3].ID}).Step
	if len(plan.Steps) != 4 || review.Verdict == nil || len(review.Verdict.Criteria) != 1 || !review.Verdict.Criteria[0].Met {
		t.Fatalf("the review's verdict %+v in a plan of %d steps, want the contract met and no correction", review.Verdict, len(plan.Steps))
	}
	t.Logf("the plan completed, every step done and the review passed")
	// Koe posted nothing for the stopped step, and the answer was the
	// step's: Koe was not told it.
	if calls := mcpCalls(t, out, digest); len(calls) != 0 {
		t.Fatalf("Koe's calls for the stopped step's digest: %+v, want none", calls)
	}
	for _, m := range orchKoeMessages(t, c4, koe.ID) {
		if strings.HasPrefix(m, orchUserAnswered) {
			t.Fatalf("Koe was told the step's answer from the inbox:\n%s", m)
		}
	}

	// Koe integrates the plan in the turn its «plan completed» digest
	// opens; the log has the action.
	var completed string
	orchWait(t, 60*time.Second, "the «plan completed» digest", func() bool {
		for _, m := range orchKoeMessages(t, c4, koe.ID) {
			if strings.Contains(m, "plan completed") {
				completed = m
				return true
			}
		}
		return false
	})
	orchWait(t, 30*time.Second, "Koe's integrate_plan", func() bool { return len(mcpCalls(t, out, completed)) == 1 })
	texts = orchCheckCalls(t, out, completed, "integrate_plan")
	var integratedAs struct {
		Success bool   `json:"success"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal([]byte(texts[0]), &integratedAs); err != nil || !integratedAs.Success || integratedAs.Status != "merged" {
		t.Fatalf("integrate_plan answered %s (%v)", texts[0], err)
	}
	plan = orchWaitPlan(t, e, c4, proj.ID, 30*time.Second, koewire.PlanStatusMerged)
	for f, want := range map[string]string{"app/transporte.txt": "mqtt", "app/cliente.txt": "cliente"} {
		if got := orchGit(t, e.cwd, "show", "main:"+f); got != want {
			t.Fatalf("%s on main after the integration: %q, want %q", f, got, want)
		}
	}
	integrated := orchLogItem(t, c4, "the integration", func(it koewire.AutonomyLogItem) bool {
		return it.Kind == koewire.AutonomyLogKindAction && orchIs(it.Outcome, koewire.AutonomyLogOutcomeDone)
	})
	if integrated.Text == nil || !strings.Contains(*integrated.Text, orchPlan) || !integrated.NeedsLook {
		t.Fatalf("the integration in the log %+v", integrated)
	}
	t.Logf("Koe integrated the plan into main on its own; log item %s", integrated.ID)

	// in a turn the user opens, Koe hands work to a new session, which
	// gets Koe's footprint.
	turn = clientJSON[client.Turn](t, e, append([]string{"send", koe.ID, orchHandOff, "--wait"}, asUser...)...)
	if turn.Outcome != client.OutcomeFinished {
		t.Fatalf("Koe's turn %+v", turn)
	}
	orchCheckCalls(t, out, orchHandOff, "create_session", "send_message")

	sessions := call(t, c4, koewire.RPCSessionList, &koewire.SessionListParams{}).Sessions
	var worker koewire.Session
	for _, s := range sessions {
		if s.Name == orchWorker {
			worker = s
		}
	}
	if worker.ID == "" {
		t.Fatalf("no session %q in %+v", orchWorker, sessions)
	}

	// The worker finishes its turn: the digest wakes Koe, which tries to
	// integrate again (refused: the plan is already integrated) and sends the next step with
	// send_message. While Koe thinks, the user starts a line in the
	// worker's terminal from the iPad, without sending it.
	var finished string
	orchWait(t, 60*time.Second, "the digest of the worker's turn", func() bool {
		for _, m := range orchKoeMessages(t, c4, koe.ID) {
			if strings.Contains(m, " finished its turn: "+provenance.DataOpen+provenance.SessionSource(orchWorker)+provenance.DataOpenEnd+" "+orchWorkerReply) {
				finished = m
				return true
			}
		}
		return false
	})
	typing := "hola"
	pad.send(t, &koewire.TerminalIn{SessionID: worker.ID, Slot: "agent", Data: []byte(typing)})
	orchWait(t, 30*time.Second, "Koe's calls on the worker's digest", func() bool { return len(mcpCalls(t, out, finished)) == 2 })
	calls := mcpCalls(t, out, finished)
	if calls[0].Tool != "integrate_plan" || calls[1].Tool != "send_message" {
		t.Fatalf("Koe's calls on the worker's digest: %s, %s", calls[0].Tool, calls[1].Tool)
	}
	if r := toolResult(t, calls[0]); !r.IsError || !strings.Contains(r.text(), "integrate_plan refused") {
		t.Fatalf("integrate_plan again: error %v, %s", r.IsError, r.text())
	}
	if r := toolResult(t, calls[1]); r.IsError {
		t.Fatalf("send_message refused: %s", r.text())
	}
	refused := orchLogItem(t, c4, "the refused integration", func(it koewire.AutonomyLogItem) bool {
		return it.Kind == koewire.AutonomyLogKindAction && orchIs(it.Outcome, koewire.AutonomyLogOutcomeRefused)
	})
	t.Logf("integrate_plan of an integrated plan was refused and logged (%s)", refused.ID)

	// Koe's message waits while the user's line is there; they erase it,
	// and it goes. The worker gets exactly Koe's text as a normal prompt:
	// no header and no context from the prompt hook.
	sent := orchLogItem(t, c4, "Koe's queued message", func(it koewire.AutonomyLogItem) bool {
		return it.Kind == koewire.AutonomyLogKindDelegation && orchIs(it.Text, orchKoeSent)
	})
	if sent.SessionID == nil || !strings.EqualFold(*sent.SessionID, worker.ID) {
		t.Fatalf("Koe's message in the log %+v", sent)
	}
	if steps := orchSendSteps(e, sent.ID); !slices.Equal(steps, []autonomy.LogOutcome{autonomy.OutcomeQueued}) {
		t.Fatalf("the steps of Koe's message while the user types: %v", steps)
	}
	erase := strings.Repeat("\x7f", len(typing))
	pad.send(t, &koewire.TerminalIn{SessionID: worker.ID, Slot: "agent", Data: []byte(erase)})
	orchWait(t, 30*time.Second, "the worker's turn with Koe's message", func() bool {
		for _, m := range orchKoeMessages(t, c4, koe.ID) {
			if strings.Contains(m, " finished its turn: "+provenance.DataOpen+provenance.SessionSource(orchWorker)+provenance.DataOpenEnd+" "+orchKoeSentReply) {
				return true
			}
		}
		return false
	})
	// The hook's notes on Koe's own [KoeCode] digests aside, nothing tells
	// a prompt apart as typed for Koe: no verified or imitation context.
	for _, l := range fakeLines(e, "hook UserPromptSubmit -> ") {
		if strings.Contains(l, "Verified by KoeCode") || strings.Contains(l, "Warning from KoeCode") || strings.Contains(l, orchKoeSent) {
			t.Fatalf("the prompt hook added context: %s", l)
		}
	}
	t.Logf("Koe's message reached %s as the user's word after the user's line was erased", orchWorker)

	// the iPad got the plan's changes all along, as plan.upsert.
	planID := plan.ID
	pad.next(t, &board, 30*time.Second, "the merged plan on the board", func(f koewire.Frame) bool {
		st, ok := orchBoardPlan(f, planID)
		return ok && st == koewire.PlanStatusMerged
	})
	var seen []koewire.PlanStatus
	for _, f := range pad.all() {
		if st, ok := orchBoardPlan(f, planID); ok && (len(seen) == 0 || seen[len(seen)-1] != st) {
			seen = append(seen, st)
		}
	}
	for _, want := range []koewire.PlanStatus{koewire.PlanStatusNeedsAttention, koewire.PlanStatusCompleted, koewire.PlanStatusMerged} {
		if !slices.Contains(seen, want) {
			t.Fatalf("the plan on the iPad's board went %v, without %s", seen, want)
		}
	}
	t.Logf("the plan on the iPad's board went %v", seen)
}
