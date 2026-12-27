// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_record

package recordings

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
	"koecode.ai/engine/internal/wire/koewire"
)

// recordVersion is the Codex version recorded: the recordings' own, or
// $KOECODE_RECORD_CODEX_VERSION.
func recordVersion() string { return recfile.RecordVersion("codex", Version()) }

// userConfig is what the recorder's CODEX_HOME config.toml adds to the
// scripted model's: a policy and a sandbox that contradict what every
// thread asks for, so a recording shows which one wins.
const userConfig = `approval_policy = "never"
sandbox_mode = "danger-full-access"
check_for_update_on_startup = false
`

// offlineConfig turns off what reaches off the machine with no model
// call (measured on 0.175.0): the curated plugins' clone from GitHub, the
// ChatGPT apps and the analytics.
const offlineConfig = `
[features]
plugins = false
remote_plugin = false
apps = false

[analytics]
enabled = false
`

// TestRecord records every scenario with the real `codex app-server`
// against the scripted model (fakecodex/scriptedmodel: no account, no
// quota) and writes them next to this file, or in $KOECODE_RECORD_DIR.
// The binary must be the version the recordings hold, or
// $KOECODE_RECORD_CODEX_VERSION. -run TestRecord/<name>
// records one. Every scenario runs its own server and model, with its own
// CODEX_HOME (userConfig and the model's provider), home and project
// folder, behind a proxy that refuses every connection off the machine.
func TestRecord(t *testing.T) {
	bin := codexBinary(t)
	want := recordVersion()
	out, err := exec.Command(bin, "--version").Output()
	if err != nil || strings.TrimSpace(strings.TrimPrefix(string(out), "codex-cli ")) != want {
		t.Fatalf("codex --version = %q (%v), want %s (%s)", out, err, want, recfile.EnvRecordVersion("codex"))
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			r := startRecorder(t, bin, sc)
			defer func() {
				if t.Failed() {
					r.close()
					r.write(sc.name + "_partial")
				}
			}()
			sc.run(r)
			r.settle(2 * time.Second)
			r.history()
			r.close()
			t.Logf("%s: %d model requests", sc.name, r.model.Calls())
			for _, l := range r.model.Log() {
				t.Log(l)
			}
			r.write(sc.name)
			if sc.reopen {
				r2 := reopen(t, bin, r)
				r2.history()
				r2.callErr("thread/resume", map[string]any{"threadId": UnknownThread, "cwd": r.dir})
				r2.call("thread/resume", r2.threadParams(map[string]any{"threadId": r.thread}))
				r2.settle(2 * time.Second)
				r2.close()
				r2.write(sc.name + "_reopen")
			}
		})
	}
}

type scenario struct {
	name        string
	description string
	// mode is the engine permission mode the thread starts with.
	mode koewire.PermissionMode
	// approval overrides the mode's approval policy (codex.Policy): no
	// mode of the engine asks before every command and edit, the policy
	// that shows their approvals' shape.
	approval string
	// config is added to the thread's config.
	config map[string]any
	// reopen records, after the scenario, a new server of the same
	// CODEX_HOME that reads the stopped thread's history and resumes it
	// (<name>_reopen).
	reopen bool
	run    func(r *recorder)
}

var scenarios = []scenario{
	{name: "failed", description: "[fail]: the model answers HTTP 400; the turn fails (error, turn/completed failed).", mode: koewire.PermissionModeDefault, run: func(r *recorder) {
		r.turn("[fail] Fail.")
		r.waitTurnCompleted(time.Minute)
	}},
	{name: "text", description: "Context injected with thread/inject_items (a developer message), a text turn ([text]) streamed with item/agentMessage/delta, then thread/compact/start until the contextCompaction item completes.", mode: koewire.PermissionModeDefault, run: func(r *recorder) {
		r.call("thread/inject_items", map[string]any{"threadId": r.thread, "items": []any{map[string]any{
			"type": "message", "role": "developer",
			"content": []any{map[string]any{"type": "input_text", "text": "Context from KoeCode for the next prompt: the code word is ZEBRA."}},
		}}})
		r.turn("[text] Say hello.")
		r.waitTurnCompleted(time.Minute)
		r.call("thread/compact/start", map[string]any{"threadId": r.thread})
		r.waitItemCompleted("contextCompaction", time.Minute)
	}},
	{name: "command_edit", description: "Default mode's sandbox with the approval policy untrusted (workspace-write; the engine's default asks on-request, which asks nothing inside the folder), [command-edit]: a call of the koecode-test MCP tool echo (its approval comes as mcpServer/elicitation/request, accepted), a command that asks (item/commandExecution/requestApproval, answered accept) and a file edit that asks (item/fileChange/requestApproval, answered acceptForSession), then a final answer.", mode: koewire.PermissionModeDefault, approval: protocol.AskForApprovalUntrusted, run: func(r *recorder) {
		r.answers = map[string]any{
			"item/commandExecution/requestApproval": map[string]any{"decision": "accept"},
			"item/fileChange/requestApproval":       map[string]any{"decision": "acceptForSession"},
			"mcpServer/elicitation/request":         map[string]any{"action": "accept", "content": map[string]any{}},
		}
		r.turn("[command-edit] Echo, touch and write.")
		r.waitTurnCompleted(time.Minute)
	}},
	{name: "steer_interrupt", description: "A long answer ([slow]): turn/steer with a wrong expectedTurnId (an error), turn/steer with the right one (another long answer), turn/interrupt after more text (the turn ends interrupted); a steer after the turn ended (an error). steer_interrupt_reopen: a new server of the same CODEX_HOME reads the stopped thread (thread/read, thread/turns/list, thread/items/list), fails to resume a thread it does not know and resumes ours.", mode: koewire.PermissionModeDefault, reopen: true, run: func(r *recorder) {
		r.turn("[slow] Count.")
		turn := r.waitNotification("turn/started", time.Minute)
		turnID := str(turn, "turn", "id")
		// [slow] streams a chunk every 300 ms: the steer and the
		// interrupt come right after a delta, before the next.
		first := str(r.waitNotification("item/agentMessage/delta", time.Minute), "itemId")
		r.callErr("turn/steer", map[string]any{"threadId": r.thread, "expectedTurnId": "not-the-turn", "input": textInput("Stop counting.")})
		r.call("turn/steer", map[string]any{"threadId": r.thread, "expectedTurnId": turnID, "clientUserMessageId": "msg-steer", "input": textInput("[slow] Also count on.")})
		for range 3 {
			r.waitDeltaBesides(first)
		}
		r.callErr("turn/interrupt", map[string]any{"threadId": r.thread, "turnId": turnID})
		r.waitTurnCompleted(time.Minute)
		r.callErr("turn/steer", map[string]any{"threadId": r.thread, "expectedTurnId": turnID, "input": textInput("Too late.")})
	}},
	{name: "interrupt", description: "A long answer ([slow]) interrupted after its third delta: turn/interrupt, the turn ends interrupted with the answer cut.", mode: koewire.PermissionModeDefault, run: func(r *recorder) {
		r.turn("[slow] Count.")
		turnID := str(r.waitNotification("turn/started", time.Minute), "turn", "id")
		// [slow] streams a chunk every 300 ms: the interrupt comes right
		// after the third, before the next.
		for range 3 {
			r.waitNotification("item/agentMessage/delta", time.Minute)
		}
		r.call("turn/interrupt", map[string]any{"threadId": r.thread, "turnId": turnID})
		r.waitTurnCompleted(time.Minute)
	}},
	{name: "subagent", description: "With the feature multi_agent_v2 (the subagents of Codex's own models), [collab-task]: spawn_agent starts a subagent (a subAgentActivity item) whose prompt is [child]; its own thread's notifications arrive on the same connection without subscribing; the parent waits for it (wait_agent) and answers.", mode: koewire.PermissionModeDefault,
		config: map[string]any{"features": map[string]any{"multi_agent_v2": true}}, run: func(r *recorder) {
			r.turn("[collab-task] Ask a subagent to say hi.")
			r.waitTurnCompleted(time.Minute)
			r.settle(3 * time.Second)
		}},
	{name: "plan", description: "Plan mode (never + read-only): a text answer ([text]), nothing written and nothing asked.", mode: koewire.PermissionModePlan, run: func(r *recorder) {
		r.turn("[text] Plan only.")
		r.waitTurnCompleted(time.Minute)
	}},
	{name: "unknown_thread", description: "History reads without a turn: thread/items/list of a thread the server does not know (an error), then the end lookups of the thread just started and named, before any turn (empty lists). No model call.", mode: koewire.PermissionModeDefault, run: func(r *recorder) {
		r.lookup("thread/items/list", map[string]any{"threadId": UnknownThread, "limit": 200, "sortDirection": "desc"})
	}},
	{name: "permissions", description: "With the feature request_permissions_tool (under development, off by default) turned on for the thread, [permissions]: the model asks for network access (item/permissions/requestApproval), answered with the profile for the turn.", mode: koewire.PermissionModeAcceptEdits,
		config: map[string]any{"features": map[string]any{"request_permissions_tool": true}}, run: func(r *recorder) {
			r.answerFn = func(m Message) any {
				if m.Method != "item/permissions/requestApproval" {
					return nil
				}
				var p struct {
					Permissions json.RawMessage `json:"permissions"`
				}
				_ = json.Unmarshal(m.Params, &p)
				return map[string]any{"permissions": p.Permissions, "scope": "turn"}
			}
			r.answers = map[string]any{"item/commandExecution/requestApproval": map[string]any{"decision": "decline"}}
			r.turn("[permissions] Ask for network access.")
			r.waitTurnCompleted(time.Minute)
		}},
}

type recorder struct {
	t      *testing.T
	sc     scenario
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	root   string
	dir    string
	home   string
	thread string
	// userHome is the server's HOME; model the scripted model; env the
	// server's environment (env); offline what it tried to reach off the
	// machine, through the proxy that refused it.
	userHome string
	model    *scriptedmodel.Model
	env      []string
	offline  *offline
	// turns numbers the clientUserMessageId of each turn/start.
	turns int

	// answers is the result sent to a server request of each method
	// (default: an error); answerFn, when it gives a result, wins.
	answers  map[string]any
	answerFn func(Message) any

	mu      sync.Mutex
	cond    *sync.Cond
	lines   []Line
	server  []Message // every server message, in order
	waiting map[string]chan json.RawMessage
	lookups map[string]bool
	nextID  int
	ended   bool
	cursors map[string]int
}

// codexBinary is the real Codex CLI (testutil.CodexBinary): the recorder
// fails without it, as OpenCode's does.
func codexBinary(t *testing.T) string {
	t.Helper()
	b, err := testutil.CodexBinary()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func startRecorder(t *testing.T, bin string, sc scenario) *recorder {
	// Not t.TempDir, whose RemoveAll may race with what the server still
	// writes when the test ends; a name of a fixed length, since the
	// server's estimate of the tokens of a compaction counts its paths.
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("codex-record-%08x", rand.Uint32()))
	must(t, os.Mkdir(tmp, 0o700))
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })
	root, err := filepath.EvalSymlinks(tmp)
	must(t, err)
	r := newRecorder(t, sc, root)
	for _, d := range []string{r.dir, r.home, r.userHome} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var url string
	r.model, url = scriptedmodel.New(t)
	r.offline = &offline{}
	r.env = recordEnv(t, r.home, r.userHome, r.offline)
	must(t, os.WriteFile(filepath.Join(r.home, "config.toml"), []byte(userConfig+scriptedmodel.ConfigTOML(url)+offlineConfig), 0o600))
	must(t, os.WriteFile(filepath.Join(r.dir, "README.md"), []byte("# Recording project\n"), 0o600))
	if out, err := exec.Command("git", "-C", r.dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	r.start(bin)
	res := r.call("thread/start", r.threadParams(nil))
	r.thread = str(res, "thread", "id")
	if r.thread == "" {
		t.Fatalf("thread/start gave no thread id: %s", res)
	}
	t.Logf("thread/start: approvalPolicy %s sandbox %s model %s", jsonOf(res, "approvalPolicy"), jsonOf(res, "sandbox"), jsonOf(res, "model"))
	r.call("thread/name/set", map[string]any{"threadId": r.thread, "name": "Recording " + sc.name})
	return r
}

// reopen starts a new server on prev's CODEX_HOME and project, for its
// thread.
func reopen(t *testing.T, bin string, prev *recorder) *recorder {
	r := newRecorder(t, prev.sc, prev.root)
	r.thread, r.model, r.env, r.offline = prev.thread, prev.model, prev.env, prev.offline
	r.start(bin)
	return r
}

func newRecorder(t *testing.T, sc scenario, root string) *recorder {
	r := &recorder{t: t, sc: sc, root: root, dir: filepath.Join(root, "project"), home: filepath.Join(root, "codex-home"),
		userHome: filepath.Join(root, "home"), waiting: map[string]chan json.RawMessage{}, lookups: map[string]bool{}}
	r.cond = sync.NewCond(&r.mu)
	return r
}

// start runs the server and initializes the connection.
func (r *recorder) start(bin string) {
	t := r.t
	r.cmd = exec.Command(bin, "app-server")
	r.cmd.Dir = r.dir
	r.cmd.Env = r.env
	var err error
	r.stdin, err = r.cmd.StdinPipe()
	must(t, err)
	stdout, err := r.cmd.StdoutPipe()
	must(t, err)
	stderr, err := os.OpenFile(filepath.Join(r.root, "stderr.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	must(t, err)
	r.cmd.Stderr = stderr
	must(t, r.cmd.Start())
	t.Cleanup(func() { r.close() })
	go r.read(stdout)
	r.call("initialize", map[string]any{"clientInfo": map[string]any{"name": "koecode-recorder", "title": "KoeCode recorder", "version": "0"},
		"capabilities": map[string]any{"experimentalApi": false}})
	r.notify("initialized", nil)
}

// offline is what the server tried to reach off the machine.
type offline struct {
	mu    sync.Mutex
	hosts []string
}

// recordEnv is the server's environment: the developer's without their
// OpenAI and Codex variables nor proxies, with codexHome, home as HOME,
// and every HTTP connection through a proxy that refuses it and notes it
// in off (the scripted model is on 127.0.0.1, which goes direct).
func recordEnv(t *testing.T, codexHome, home string, off *offline) []string {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		off.mu.Lock()
		off.hosts = append(off.hosts, req.Method+" "+req.Host)
		off.mu.Unlock()
		http.Error(w, "the recorder allows no connection off this machine", http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "OPENAI_") || strings.HasPrefix(k, "CODEX_") || strings.EqualFold(k, "HTTP_PROXY") ||
			strings.EqualFold(k, "HTTPS_PROXY") || strings.EqualFold(k, "NO_PROXY") || strings.EqualFold(k, "ALL_PROXY") || k == "HOME" {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "CODEX_HOME="+codexHome, "HOME="+home,
		"HTTPS_PROXY="+proxy.URL, "HTTP_PROXY="+proxy.URL, "NO_PROXY=127.0.0.1,localhost")
}

// threadParams are the parameters of thread/start (and thread/resume,
// with extra) for the scenario's mode, as the engine sends them.
func (r *recorder) threadParams(extra map[string]any) map[string]any {
	approval, sandbox := codex.Policy(r.sc.mode)
	if r.sc.approval != "" {
		approval = r.sc.approval
	}
	self, err := os.Executable()
	must(r.t, err)
	config := map[string]any{"mcp_servers": map[string]any{"koecode-test": map[string]any{
		"command": self, "args": []string{"-test.run=^$"}, "env": map[string]any{envMCP: "1"},
	}}}
	for k, v := range r.sc.config {
		config[k] = v
	}
	p := map[string]any{
		"cwd": r.dir, "model": scriptedmodel.Name, "approvalPolicy": approval, "sandbox": sandbox,
		"developerInstructions": "You are being recorded for automated tests. Follow the user's instructions exactly and keep answers short.",
		"config":                config,
	}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

// history reads the thread as the engine's history does: its metadata,
// the deprecated full read and the paginated lists.
func (r *recorder) history() {
	r.lookup("thread/read", map[string]any{"threadId": r.thread})
	r.lookup("thread/read", map[string]any{"threadId": r.thread, "includeTurns": true})
	r.lookup("thread/turns/list", map[string]any{"threadId": r.thread, "itemsView": "full", "limit": 50})
	r.lookup("thread/items/list", map[string]any{"threadId": r.thread, "limit": 500, "sortDirection": "desc"})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (r *recorder) read(stdout io.Reader) {
	br := bufio.NewReaderSize(stdout, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			r.got(bytes.TrimSpace(line))
		}
		if err != nil {
			r.mu.Lock()
			r.ended = true
			r.cond.Broadcast()
			r.mu.Unlock()
			return
		}
	}
}

func (r *recorder) got(raw []byte) {
	if !json.Valid(raw) {
		r.t.Logf("not JSON: %s", raw)
		return
	}
	m := Decode(raw)
	r.mu.Lock()
	if m.IsResponse() {
		id := string(m.ID)
		if ch, ok := r.waiting[id]; ok {
			delete(r.waiting, id)
			if r.lookups[id] {
				delete(r.lookups, id)
				r.mu.Unlock()
				ch <- append(json.RawMessage(nil), raw...)
				return
			}
			r.lines = append(r.lines, Line{Kind: KindServer, Message: append(json.RawMessage(nil), raw...)})
			r.server = append(r.server, m)
			r.cond.Broadcast()
			r.mu.Unlock()
			ch <- append(json.RawMessage(nil), raw...)
			return
		}
	}
	r.lines = append(r.lines, Line{Kind: KindServer, Message: append(json.RawMessage(nil), raw...)})
	r.server = append(r.server, m)
	r.cond.Broadcast()
	r.mu.Unlock()
	if m.IsRequest() {
		r.answer(m)
	}
}

// answer replies to a server request from answerFn or answers, or with an
// error.
func (r *recorder) answer(m Message) {
	var result any
	if r.answerFn != nil {
		result = r.answerFn(m)
	}
	if result == nil {
		result = r.answers[m.Method]
	}
	r.t.Logf("server request %s: %s", m.Method, m.Params)
	if result == nil {
		r.t.Logf("answering %s with an error", m.Method)
		r.send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "not supported by the recorder"}}, false)
		return
	}
	r.send(map[string]any{"id": m.ID, "result": result}, false)
}

func (r *recorder) send(msg map[string]any, lookup bool) {
	b, err := json.Marshal(msg)
	must(r.t, err)
	r.mu.Lock()
	if !lookup {
		r.lines = append(r.lines, Line{Kind: KindClient, Message: b})
	}
	r.mu.Unlock()
	if _, err := r.stdin.Write(append(b, '\n')); err != nil {
		r.t.Fatalf("write: %v", err)
	}
}

func (r *recorder) request(method string, params any, lookup bool) (json.RawMessage, json.RawMessage) {
	r.mu.Lock()
	r.nextID++
	id := r.nextID
	ch := make(chan json.RawMessage, 1)
	r.waiting[fmt.Sprint(id)] = ch
	if lookup {
		r.lookups[fmt.Sprint(id)] = true
	}
	r.mu.Unlock()
	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	r.send(msg, lookup)
	select {
	case raw := <-ch:
		if lookup {
			req, _ := json.Marshal(msg)
			r.mu.Lock()
			r.lines = append(r.lines, Line{Kind: KindClient, Message: req, Lookup: raw})
			r.mu.Unlock()
		}
		m := Decode(raw)
		return m.Result, m.Error
	case <-time.After(3 * time.Minute):
		r.t.Fatalf("%s: no response", method)
		return nil, nil
	}
}

// call sends a request that must succeed and returns its result.
func (r *recorder) call(method string, params any) json.RawMessage {
	res, e := r.request(method, params, false)
	if e != nil {
		r.t.Fatalf("%s: %s", method, e)
	}
	return res
}

// callErr sends a request that is expected to fail and logs its error.
func (r *recorder) callErr(method string, params any) {
	res, e := r.request(method, params, false)
	r.t.Logf("%s: result %s error %s", method, res, e)
}

func (r *recorder) lookup(method string, params any) {
	res, e := r.request(method, params, true)
	r.t.Logf("lookup %s: %d bytes, error %s", method, len(res), e)
}

func (r *recorder) notify(method string, params any) {
	msg := map[string]any{"method": method}
	if params != nil {
		msg["params"] = params
	}
	r.send(msg, false)
}

func textInput(s string) []any {
	return []any{map[string]any{"type": "text", "text": s, "text_elements": []any{}}}
}

func (r *recorder) turn(text string) {
	r.turns++
	r.call("turn/start", map[string]any{"threadId": r.thread, "input": textInput(text), "clientUserMessageId": fmt.Sprintf("msg-%d", r.turns)})
}

// waitFor waits for the next server message (after the ones already
// matched by an earlier wait of the same kind) that ok accepts.
func (r *recorder) waitFor(what string, from int, ok func(Message) bool, d time.Duration) (Message, int) {
	deadline := time.Now().Add(d)
	timer := time.AfterFunc(d, func() { r.mu.Lock(); r.cond.Broadcast(); r.mu.Unlock() })
	defer timer.Stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := from; ; i++ {
		for i >= len(r.server) {
			if r.ended || time.Now().After(deadline) {
				r.t.Fatalf("waiting for %s: ended %v", what, r.ended)
			}
			r.cond.Wait()
		}
		if ok(r.server[i]) {
			return r.server[i], i + 1
		}
	}
}

func (r *recorder) cursor(key string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cursors == nil {
		r.cursors = map[string]int{}
	}
	return r.cursors[key]
}

func (r *recorder) setCursor(key string, i int) {
	r.mu.Lock()
	r.cursors[key] = i
	r.mu.Unlock()
}

func (r *recorder) ofThread(m Message) bool {
	return str(m.Params, "threadId") == r.thread
}

func (r *recorder) waitNotification(method string, d time.Duration) json.RawMessage {
	key := "n:" + method
	m, i := r.waitFor(method, r.cursor(key), func(m Message) bool { return m.Method == method && r.ofThread(m) }, d)
	r.setCursor(key, i)
	return m.Params
}

// waitDeltaBesides waits for the next answer delta of an item other than
// item.
func (r *recorder) waitDeltaBesides(item string) {
	for str(r.waitNotification("item/agentMessage/delta", time.Minute), "itemId") == item {
		r.t.Logf("a late delta of %s", item)
	}
}

func (r *recorder) waitTurnCompleted(d time.Duration) {
	p := r.waitNotification("turn/completed", d)
	r.t.Logf("turn/completed: %s", jsonOf(p, "turn"))
}

func (r *recorder) waitItemCompleted(itemType string, d time.Duration) {
	key := "i:" + itemType
	_, i := r.waitFor("item "+itemType, r.cursor(key), func(m Message) bool {
		return m.Method == "item/completed" && r.ofThread(m) && str(m.Params, "item", "type") == itemType
	}, d)
	r.setCursor(key, i)
}

// settle waits until the server has been quiet for d.
func (r *recorder) settle(d time.Duration) {
	for {
		r.mu.Lock()
		n := len(r.lines)
		r.mu.Unlock()
		time.Sleep(d)
		r.mu.Lock()
		same := n == len(r.lines)
		r.mu.Unlock()
		if same {
			return
		}
	}
}

func (r *recorder) close() {
	if r.stdin != nil {
		_ = r.stdin.Close()
	}
	if r.cmd != nil && r.cmd.Process != nil {
		done := make(chan struct{})
		go func() { _ = r.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = r.cmd.Process.Kill()
			<-done
		}
		r.cmd = nil
	}
}

// write checks the recording and saves it, normalized (normalizer): it
// fails when the server tried to reach anything off this machine, or when
// the recording names the developer's home or account.
func (r *recorder) write(name string) {
	t := r.t
	r.offline.mu.Lock()
	off := slices.Clone(r.offline.hosts)
	r.offline.mu.Unlock()
	if len(off) > 0 {
		t.Errorf("the server tried to reach %q", off)
	}
	self, _ := os.Executable()
	n := r.normalizer(self)
	var buf bytes.Buffer
	meta, _ := json.Marshal(Meta{Kind: KindMeta, Name: name, Version: recordVersion(), Description: r.sc.description, Model: scriptedmodel.Name, Mode: string(r.sc.mode)})
	buf.Write(meta)
	buf.WriteByte('\n')
	r.mu.Lock()
	lines := slices.Clone(r.lines)
	r.mu.Unlock()
	for _, l := range lines {
		var err error
		if l.Message, err = n.JSON(l.Message); err == nil && len(l.Lookup) > 0 {
			l.Lookup, err = n.JSON(l.Lookup)
		}
		must(t, err)
		b, err := json.Marshal(l)
		must(t, err)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	recfile.CheckPrivate(t, buf.Bytes())
	must(t, os.WriteFile(recfile.RecordPath(name+Ext), buf.Bytes(), 0o644))
}

// normalizer gives the recording its placeholders (README.md): the thread
// and the thread the recorder asks about without knowing it, the folders,
// this test binary as the MCP server's command, the machine's name as
// recording-host, every other id numbered, and the values of the run or
// the machine fixed (Rules).
func (r *recorder) normalizer(self string) *recfile.Normalizer {
	named := map[string]string{r.thread: Thread, UnknownThread: UnknownThreadPlace}
	recfile.AddHost(named)
	folders := map[string][]string{
		"koecode-test-mcp": {self},
		Dir:                {r.dir},
		CodexHome:          {r.home},
		Home:               {r.userHome},
		Root:               {r.root},
	}
	if p, ok := strings.CutPrefix(r.root, "/private"); ok {
		folders[Dir] = append(folders[Dir], p+"/project")
		folders[CodexHome] = append(folders[CodexHome], p+"/codex-home")
		folders[Home] = append(folders[Home], p+"/home")
		folders[Root] = append(folders[Root], p)
	}
	return recfile.NewNormalizer(named, folders, Rules)
}

// str is the string at path in raw ("" when missing).
func str(raw json.RawMessage, path ...string) string {
	var s string
	_ = json.Unmarshal(at(raw, path...), &s)
	return s
}

func jsonOf(raw json.RawMessage, path ...string) string { return string(at(raw, path...)) }

func at(raw json.RawMessage, path ...string) json.RawMessage {
	for _, p := range path {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil {
			return nil
		}
		raw = m[p]
	}
	return raw
}
