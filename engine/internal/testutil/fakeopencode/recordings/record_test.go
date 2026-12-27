// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build opencode_record

package recordings

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeopencode/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestRecord records every scenario with the real `opencode serve` and
// writes them next to this file, or in $KOECODE_RECORD_DIR (README.md);
// with $KOECODE_RECORD_OPENCODE_VERSION set, the server must be that
// version. The binary is
// $KOECODE_OPENCODE_BIN, or `opencode` on the PATH, or
// ~/.opencode/bin/opencode (testutil.OpenCodeBinary). -run
// TestRecord/<name> records one.
func TestRecord(t *testing.T) {
	bin := openCodeBinary(t)
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			r := startRecorder(t, bin, sc)
			sc.run(r)
			r.settle()
			r.snapshot()
			// Oldest first, as the engine reads it (OpenCode's default is
			// newest first).
			r.request(http.MethodGet, "/api/session/"+r.sid+"/message?order=asc&limit=200", nil)
			r.request(http.MethodGet, "/api/session/"+r.sid+"/diff", nil)
			r.write()
		})
	}
}

type scenario struct {
	name        string
	description string
	run         func(r *recorder)
}

var scenarios = []scenario{
	{"text", "A text answer streamed with session.text.delta, from the execution's start to its success and idle.", func(r *recorder) {
		r.prompt("[text] Say hello.")
		r.waitIdle()
	}},
	{"tool_completed", "The read tool, from its input to its success (no permission asked).", func(r *recorder) {
		r.prompt("[read] Read notes.txt.")
		r.waitIdle()
	}},
	{"tool_error", "The read tool on a missing file: the tool fails.", func(r *recorder) {
		r.prompt("[read-missing] Read missing.txt.")
		r.waitIdle()
	}},
	{"permission", "A shell command asks permission (permission.asked), the client answers once (permission.replied) and the tool succeeds.", func(r *recorder) {
		r.prompt("[bash] Run echo hi.")
		ev := r.waitType("permission.asked")
		r.reply(ev, "once")
		r.waitIdle()
	}},
	{"permission_parallel", "Two shell calls in one step ask two permissions at once; the client answers the first asked once, then the second once.", func(r *recorder) {
		r.prompt("[bash2] Run two commands.")
		asked := r.waitN("permission.asked", 2)
		r.reply(asked[0], "once")
		r.waitType("permission.replied")
		r.reply(asked[1], "once")
		r.waitIdle()
	}},
	{"permission_parallel_reject", "Two permissions at once; the client rejects the first asked.", func(r *recorder) {
		r.prompt("[bash2] Run two commands.")
		asked := r.waitN("permission.asked", 2)
		r.reply(asked[0], "reject")
		r.waitIdle()
	}},
	{"permission_reject", "A shell command asks permission and the client rejects it: the tool fails.", func(r *recorder) {
		r.prompt("[bash] Run echo hi.")
		r.reply(r.waitType("permission.asked"), "reject")
		r.waitIdle()
	}},
	{"file_edited", "write asks permission (edit), the client answers once, the file is written and the session diff has it.", func(r *recorder) {
		r.prompt("[write] Write hello.txt.")
		r.reply(r.waitType("permission.asked"), "once")
		r.waitIdle()
	}},
	{"question", "The question tool asks with a form (form.created), the client answers Red (form.replied) and the tool succeeds.", func(r *recorder) {
		r.prompt("[question] Ask me for a color.")
		f := formOf(r.waitType("form.created"))
		r.request(http.MethodPost, "/api/session/"+r.sid+"/form/"+f.ID+"/reply", map[string]any{"answer": f.answer("Red")})
		r.waitIdle()
	}},
	{"question_reject", "The question tool asks with a form and the client cancels it.", func(r *recorder) {
		r.prompt("[question] Ask me for a color.")
		f := formOf(r.waitType("form.created"))
		r.request(http.MethodDelete, "/api/session/"+r.sid+"/form/"+f.ID, nil)
		r.waitIdle()
	}},
	{"subagent", "The subagent tool starts a general subagent: a child session with our parentID that answers and goes idle.", func(r *recorder) {
		r.prompt("[task] Ask a subagent to say hi.")
		r.waitIdle()
	}},
	{"compacted", "A text answer, then /compact (POST /api/session/:id/compact) until the compaction ends.", func(r *recorder) {
		r.prompt("[text] Say hello.")
		r.waitIdle()
		r.request(http.MethodPost, "/api/session/"+r.sid+"/compact", map[string]any{})
		r.waitType("session.compaction.ended")
		r.waitIdle()
	}},
	{"session_error", "The model answers HTTP 400: the step and the execution fail, then idle.", func(r *recorder) {
		r.prompt("[fail] Fail.")
		r.waitIdle()
	}},
	{"abort", "A slow answer interrupted with POST /api/session/:id/interrupt: the execution is interrupted, then idle.", func(r *recorder) {
		r.prompt("[slow] Write a long answer.")
		r.waitType("session.text.delta")
		r.request(http.MethodPost, "/api/session/"+r.sid+"/interrupt", nil)
		r.waitIdle()
	}},
}

const (
	modelProvider = scriptedmodel.Provider
	modelID       = scriptedmodel.ID
	waitTimeout   = 90 * time.Second
)

func openCodeBinary(t *testing.T) string {
	t.Helper()
	b, err := testutil.OpenCodeBinary()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// recorder runs one real server with its own home and XDG folders and
// records the requests it makes and the events of /api/event.
type recorder struct {
	t        *testing.T
	sc       scenario
	root     string // temporary folder, as created and as resolved
	realRoot string
	dir      string // the project folder
	url      string
	password string
	model    *scriptedmodel.Model
	sid      string
	version  string

	mu     sync.Mutex
	lines  []Line
	events []Event // parsed, index into lines by eventLine
	evLine []int
	cond   *sync.Cond
}

// Env is the environment of a server that touches nothing of the user's:
// its own home and XDG folders under root.
func Env(root string) []string {
	return []string{
		"HOME=" + filepath.Join(root, "home"),
		"XDG_DATA_HOME=" + filepath.Join(root, "data"),
		"XDG_CONFIG_HOME=" + filepath.Join(root, "config"),
		"XDG_CACHE_HOME=" + filepath.Join(root, "cache"),
		"XDG_STATE_HOME=" + filepath.Join(root, "state"),
	}
}

func startRecorder(t *testing.T, bin string, sc scenario) *recorder {
	root, err := os.MkdirTemp("", "ocrec-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	realRoot, _ := filepath.EvalSymlinks(root)
	r := &recorder{t: t, sc: sc, root: root, realRoot: realRoot, dir: filepath.Join(realRoot, "work")}
	r.cond = sync.NewCond(&r.mu)
	for _, d := range []string{"home", "data", "config", "cache", "state", "work"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.dir, "notes.txt"), []byte("first line of notes\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The branch named, not the machine's default (main on one, master
	// on another): OpenCode reports it.
	if out, err := exec.Command("git", "init", "-q", "-b", "main", r.dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}

	var modelURL string
	r.model, modelURL = scriptedmodel.New(t, r.dir)
	// The engine's injected config of the `default` mode, plus the
	// scripted model as a provider.
	engineCfg, err := opencode.ServerConfig{PermissionMode: koewire.PermissionModeDefault, Model: modelProvider + "/" + modelID}.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var cfgMap map[string]any
	if err := json.Unmarshal(engineCfg, &cfgMap); err != nil {
		t.Fatal(err)
	}
	for k, v := range scriptedmodel.Config(modelURL) {
		cfgMap[k] = v
	}
	cfg, _ := json.Marshal(cfgMap)
	r.password = ids.Token(16)

	cmd := exec.Command(bin, "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), Env(root)...)
	// No model list from the network: the recordings are made offline.
	cmd.Env = append(cmd.Env, "OPENCODE_PASSWORD="+r.password, "OPENCODE_CONFIG_CONTENT="+string(cfg), "OPENCODE_DISABLE_MODELS_FETCH=1")
	out, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	tree, err := platform.StartTree(cmd, platform.TreeSpec{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		tree.Terminate()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			tree.Kill()
		}
		if t.Failed() {
			t.Logf("server stderr:\n%s", stderr.String())
			r.mu.Lock()
			for _, l := range r.lines {
				t.Logf("%s %s %s %.300s", l.Kind, l.Method, l.Path, l.Event)
			}
			r.mu.Unlock()
		}
		for _, c := range r.model.Log() {
			t.Log(c)
		}
	})
	urlc := make(chan string, 1)
	go func() {
		re := regexp.MustCompile(`listening on (http://[0-9.:]+)`)
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if m := re.FindStringSubmatch(sc.Text()); m != nil {
				urlc <- m[1]
			}
		}
	}()
	select {
	case r.url = <-urlc:
	case <-time.After(60 * time.Second):
		t.Fatalf("server did not start: %s", stderr.String())
	}

	var info struct {
		Version string `json:"version"`
	}
	r.get("/api/info", &info)
	r.version = info.Version
	if want := recfile.RecordVersion("opencode", ""); want != "" && r.version != want {
		t.Fatalf("%s is OpenCode %s, not %s (%s)", bin, r.version, want, recfile.EnvRecordVersion("opencode"))
	}

	r.subscribe()
	var sess struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	resp := r.request(http.MethodPost, "/api/session", map[string]any{"location": map[string]any{"directory": r.dir}})
	if err := json.Unmarshal(resp, &sess); err != nil || sess.Data.ID == "" {
		t.Fatalf("create session: %s", resp)
	}
	r.sid = sess.Data.ID
	r.waitType("session.created")
	return r
}

func (r *recorder) do(method, path string, body any) (int, []byte) {
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, r.url+path, rd)
	req.SetBasicAuth("opencode", r.password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		r.t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, b)
	}
	return resp.StatusCode, b
}

func (r *recorder) get(path string, v any) {
	_, b := r.do(http.MethodGet, path, nil)
	if err := json.Unmarshal(b, v); err != nil {
		r.t.Fatalf("GET %s: %v", path, err)
	}
}

// request makes a request and records it: its line goes before every event
// that arrives after it is sent.
func (r *recorder) request(method, path string, body any) []byte {
	// The recorded path has no query: the fake answers by path.
	p, _, _ := strings.Cut(path, "?")
	line := Line{Kind: KindRequest, Method: method, Path: p}
	if body != nil {
		line.Body, _ = json.Marshal(body)
	}
	r.mu.Lock()
	i := len(r.lines)
	r.lines = append(r.lines, line)
	r.mu.Unlock()
	status, resp := r.do(method, path, body)
	r.mu.Lock()
	r.lines[i].Status = status
	if json.Valid(resp) && len(resp) > 0 {
		r.lines[i].Response = json.RawMessage(resp)
	}
	r.mu.Unlock()
	return resp
}

func (r *recorder) prompt(text string) {
	r.request(http.MethodPost, "/api/session/"+r.sid+"/prompt", map[string]any{"text": text})
}

// reply answers a permission.asked with decision.
func (r *recorder) reply(ev Event, decision string) {
	r.request(http.MethodPost, "/api/session/"+r.sid+"/permission/"+dataID(ev)+"/reply", map[string]any{"decision": decision})
}

// subscribe reads /api/event into the recording until the test ends.
func (r *recorder) subscribe() {
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.url+"/api/event", nil)
	req.SetBasicAuth("opencode", r.password)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	connected := make(chan struct{})
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		first := true
		for sc.Scan() {
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok {
				continue
			}
			var ev Event
			if json.Unmarshal([]byte(data), &ev) != nil {
				continue
			}
			if first {
				first = false
				close(connected)
			}
			// The fake sends its own connection and heartbeat events.
			if ev.Type == "server.connected" || ev.Type == "server.heartbeat" {
				continue
			}
			r.mu.Lock()
			r.evLine = append(r.evLine, len(r.lines))
			r.lines = append(r.lines, Line{Kind: KindEvent, Event: json.RawMessage(data)})
			r.events = append(r.events, ev)
			r.cond.Broadcast()
			r.mu.Unlock()
		}
	}()
	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		r.t.Fatal("no server.connected")
	}
}

// waitEvent waits for an event, after the last request, that ok accepts.
func (r *recorder) waitEvent(what string, ok func(Event) bool) Event {
	r.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	timer := time.AfterFunc(waitTimeout, func() { r.mu.Lock(); r.cond.Broadcast(); r.mu.Unlock() })
	defer timer.Stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	lastReq := 0
	for i, l := range r.lines {
		if l.Kind == KindRequest && l.Method != http.MethodGet {
			lastReq = i
		}
	}
	for {
		for i, ev := range r.events {
			if r.evLine[i] > lastReq && ok(ev) {
				return ev
			}
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("no %s within %s", what, waitTimeout)
		}
		r.cond.Wait()
	}
}

// waitN waits for n events of type typ after the last request.
func (r *recorder) waitN(typ string, n int) []Event {
	r.t.Helper()
	var got []Event
	r.waitEvent(fmt.Sprintf("%d %s", n, typ), func(ev Event) bool {
		if ev.Type == typ && !slices.ContainsFunc(got, func(e Event) bool { return string(e.Data) == string(ev.Data) }) {
			got = append(got, ev)
		}
		return len(got) == n
	})
	r.snapshot()
	return got
}

func (r *recorder) waitType(typ string) Event {
	r.t.Helper()
	ev := r.waitEvent(typ, func(ev Event) bool { return ev.Type == typ })
	r.snapshot()
	return ev
}

// snapshot records the state a client reads back after a reconnection:
// the session (its status) and its pending permissions and forms.
func (r *recorder) snapshot() {
	r.t.Helper()
	for _, p := range []string{"", "/permission", "/form"} {
		r.request(http.MethodGet, "/api/session/"+r.sid+p, nil)
	}
}

// waitIdle waits for the end of our session's execution: succeeded,
// failed or interrupted.
func (r *recorder) waitIdle() {
	r.t.Helper()
	r.waitEvent("the execution's end", func(ev Event) bool {
		switch ev.Type {
		case "session.execution.succeeded", "session.execution.failed", "session.execution.interrupted":
			return ev.SessionID() == r.sid
		}
		return false
	})
	r.snapshot()
}

// settle lets trailing events (title, diff) arrive.
func (r *recorder) settle() { time.Sleep(1500 * time.Millisecond) }

// dataID is the id of an event's data (a permission request's).
func dataID(ev Event) string {
	var p struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(ev.Data, &p)
	return p.ID
}

// form is a form.created's form: its id and its fields' keys.
type form struct {
	ID     string `json:"id"`
	Fields []struct {
		Key string `json:"key"`
	} `json:"fields"`
}

func formOf(ev Event) form {
	var p struct {
		Form form `json:"form"`
	}
	_ = json.Unmarshal(ev.Data, &p)
	return p.Form
}

// answer is the form's answer with value for its first field.
func (f form) answer(value string) map[string]any {
	key := "answer"
	if len(f.Fields) > 0 {
		key = f.Fields[0].Key
	}
	return map[string]any{key: value}
}

// write saves the recording, with the placeholders, as <name>.jsonl.
func (r *recorder) write() {
	r.mu.Lock()
	lines := append([]Line(nil), r.lines...)
	events := append([]Event(nil), r.events...)
	r.mu.Unlock()

	// Each prompt's user message, as its answer gives it.
	for i, l := range lines {
		if l.Kind != KindRequest || !strings.HasSuffix(l.Path, "/prompt") {
			continue
		}
		var p struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(l.Response, &p)
		lines[i].MessageID = p.Data.ID
	}

	home, _ := os.UserHomeDir()
	pairs := []string{r.sid, Session, r.dir, Dir}
	if r.realRoot != r.root {
		pairs = append(pairs, filepath.Join(r.root, "work"), Dir)
	}
	pairs = append(pairs, r.realRoot, Root, r.root, Root)
	if home != "" {
		pairs = append(pairs, home, Home)
	}
	rep := strings.NewReplacer(pairs...)

	var buf bytes.Buffer
	meta, _ := json.Marshal(Meta{Kind: KindMeta, Name: r.sc.name, Version: r.version,
		Description: r.sc.description, Model: modelProvider + "/" + modelID})
	buf.Write(meta)
	buf.WriteByte('\n')
	for _, l := range lines {
		b, err := json.Marshal(l)
		if err != nil {
			r.t.Fatal(err)
		}
		buf.WriteString(rep.Replace(string(b)))
		buf.WriteByte('\n')
	}
	if bytes.Contains(buf.Bytes(), []byte(r.password)) {
		r.t.Fatal("the recording has the server's password")
	}
	name := r.sc.name + Ext
	if err := os.WriteFile(recfile.RecordPath(name), buf.Bytes(), 0o644); err != nil {
		r.t.Fatal(err)
	}
	if _, err := Parse(bytes.NewReader(buf.Bytes())); err != nil {
		r.t.Fatalf("%s does not parse: %v", name, err)
	}
	counts := map[string]int{}
	for _, ev := range events {
		counts[ev.Type]++
	}
	r.t.Logf("%s: %d lines, events %v", name, len(lines), counts)
	r.t.Log(strings.Join(r.model.Log(), "\n"))
}
