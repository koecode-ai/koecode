// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build qwen_record

package recordings

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	qsm "koecode.ai/engine/internal/testutil/fakeqwen/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/enginetest"
)

const waitTimeout = 90 * time.Second

// hookEvents are the 23 hook events of Qwen Code 0.29.9 (its hooks
// page): the recorder installs an HTTP hook for each.
var hookEvents = []string{
	"PreToolUse", "PostToolUse", "PostToolUseFailure", "PostToolBatch",
	"UserPromptSubmit", "UserPromptExpansion",
	"SessionStart", "SessionEnd", "SessionDelete",
	"MessageDisplay", "Stop", "StopFailure",
	"SubagentStart", "SubagentStop",
	"PreCompact", "PostCompact",
	"Notification", "PermissionRequest", "PermissionDenied",
	"TodoCreated", "TodoCompleted", "InstructionsLoaded", "FileChanged",
}

// recorder runs the real CLI, with its own home, against the scripted
// model, and records what it sends on every channel.
type recorder struct {
	t       *testing.T
	meta    Meta
	bin     string
	install string
	// root is the temporary folder (resolved); home the CLI's home, dir
	// the project, files the folder of the session's files (the dual
	// output, the input file, the defaults file), under it. exe is this
	// test binary.
	root, rawRoot, home, dir, files, exe string
	model                                *sm.Model
	modelURL                             string
	env                                  []string
	offline                              *sm.Offline
	hookURL                              string
	// conversation is the conversation the scenario started.
	conversation string

	mu    sync.Mutex
	cond  *sync.Cond
	lines []Line
	// answers are the scenario's answers to hooks, by event name;
	// others get {}.
	answers map[string]func(body map[string]any) any
	// tools are the tools of the model's last request.
	tools []string

	// The running CLI in its terminal (openTUI).
	agent    *term.Terminal
	input    string
	launches int
}

func newRecorder(t *testing.T, bin, version string, meta Meta) *recorder {
	qsm.Isolate(t)
	meta.Kind, meta.Version = KindMeta, version
	// A name of a fixed length: what the CLI tells the model about its
	// folders weighs the same in every run.
	var n [4]byte
	_, _ = rand.Read(n[:])
	root := filepath.Join(os.TempDir(), fmt.Sprintf("qwen-record-%08x", binary.BigEndian.Uint32(n[:])))
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	raw := root
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{t: t, meta: meta, bin: bin, install: installFolder(bin), root: root, rawRoot: raw, exe: exe,
		home: filepath.Join(root, "home"), dir: filepath.Join(root, "work"), files: filepath.Join(root, "session"),
		answers: map[string]func(map[string]any) any{}}
	r.cond = sync.NewCond(&r.mu)
	for _, d := range []string{r.home, r.dir, r.files, filepath.Join(root, "tmp")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	model, base, modelEnv := qsm.New(t, r.home)
	r.model = model
	r.modelURL = r.modelTap(t, base)
	r.rewriteBaseURL(base)
	r.offline = sm.NewOffline(t)
	r.hookURL = r.hookServer(t)
	r.writeDefaults()
	// The CLI's home is the recording's own on every system: HOME, and
	// USERPROFILE on Windows, where node's os.homedir reads it.
	r.env = slices.Concat(modelEnv, enginetest.HomeEnv(r.home), []string{"TMPDIR=" + filepath.Join(root, "tmp"),
		"QWEN_CODE_SYSTEM_DEFAULTS_PATH=" + filepath.Join(r.files, "system-defaults.json")}, r.offline.Env())
	return r
}

// installFolder is the CLI's package folder: where its command resolves,
// the folder of a node package's entry script; for npm's shim (qwen.cmd
// on Windows, which is no link), the package in node_modules beside it.
func installFolder(bin string) string {
	real, err := filepath.EvalSymlinks(bin)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(real)
	if pkg := filepath.Join(dir, "node_modules", "@qwen-code", "qwen-code"); isDir(pkg) {
		return pkg
	}
	return dir
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// version is the version `qwen --version` prints.
func version(t *testing.T, bin string) string {
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		t.Fatalf("%s --version: %v", bin, err)
	}
	return regexp.MustCompile(`\d+\.\d+\.\d+`).FindString(string(out))
}

// add records a line now and returns its index.
func (r *recorder) add(l Line) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, l)
	r.cond.Broadcast()
	return len(r.lines) - 1
}

// mark is the index the next line will have.
func (r *recorder) mark() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.lines)
}

// --- the model

// modelTap serves a proxy in front of the scripted model at base: it
// records what each request holds (KindModel) and passes it on. It
// returns the proxy's base URL.
func (r *recorder) modelTap(t *testing.T, base string) string {
	target, err := url.Parse(strings.TrimSuffix(base, "/v1"))
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
		if strings.HasSuffix(req.URL.Path, "/chat/completions") {
			r.recordModel(body)
		}
		proxy.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

// rewriteBaseURL points the settings qsm.New wrote at the model's proxy.
func (r *recorder) rewriteBaseURL(base string) {
	path := filepath.Join(r.home, ".qwen", "settings.json")
	b, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.ReplaceAll(b, []byte(base), []byte(r.modelURL)), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *recorder) recordModel(body []byte) {
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		r.t.Errorf("a request to the model: %v", err)
		return
	}
	start := 0
	for i, m := range req.Messages {
		if m.Role == "assistant" {
			start = i + 1
		}
	}
	mr := &ModelRequest{}
	for _, m := range req.Messages[:start] {
		if m.Role != "system" {
			mr.Earlier++
		}
	}
	for _, m := range req.Messages[start:] {
		if m.Role == "system" {
			continue
		}
		mr.Messages = append(mr.Messages, ModelMessage{Role: m.Role, Parts: contentParts(m.Content)})
	}
	var tools []string
	for _, tl := range req.Tools {
		tools = append(tools, tl.Function.Name)
	}
	r.mu.Lock()
	if !slices.Equal(tools, r.tools) {
		mr.Tools, r.tools = tools, tools
		if len(tools) == 0 {
			mr.Tools = []string{}
		}
	}
	r.mu.Unlock()
	r.add(Line{Kind: KindModel, Model: mr})
}

// contentParts are the texts of a message's parts (a string is one).
func contentParts(c json.RawMessage) []string {
	var texts []string
	var s string
	if json.Unmarshal(c, &s) == nil {
		texts = []string{s}
	} else {
		var parts []struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(c, &parts)
		for _, p := range parts {
			texts = append(texts, p.Text)
		}
	}
	return texts
}

// --- hooks

// hookServer serves the hooks: it records each one with its answer. It
// returns the URL the hooks post to.
func (r *recorder) hookServer(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var b map[string]any
		_ = json.Unmarshal(body, &b)
		name, _ := b["hook_event_name"].(string)
		r.mu.Lock()
		answer := r.answers[name]
		r.mu.Unlock()
		var out any = map[string]any{}
		if answer != nil {
			out = answer(b)
		}
		a, _ := json.Marshal(out)
		r.add(Line{Kind: KindHook, Hook: name, Body: body, Answer: a})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(a)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/hook"
}

// answer makes the recorder answer the hook event with what answer
// gives.
func (r *recorder) answer(event string, answer func(body map[string]any) any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answers[event] = answer
}

// context answers event with additionalContext text.
func (r *recorder) context(event, text string) {
	r.answer(event, func(map[string]any) any {
		return map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": event, "additionalContext": text}}
	})
}

// writeDefaults writes the system defaults file the CLI gets
// (QWEN_CODE_SYSTEM_DEFAULTS_PATH): an HTTP hook for every event, as the
// engine would install them.
func (r *recorder) writeDefaults() {
	hooks := map[string]any{}
	for _, ev := range hookEvents {
		hooks[ev] = []any{map[string]any{"hooks": []any{map[string]any{"type": "http", "url": r.hookURL, "timeout": 5, "name": "koecode"}}}}
	}
	b, err := json.MarshalIndent(map[string]any{"hooks": hooks}, "", "  ")
	if err != nil {
		r.t.Fatal(err)
	}
	if err := qsm.WriteFile(filepath.Join(r.files, "system-defaults.json"), b); err != nil {
		r.t.Fatal(err)
	}
}

// --- the terminal interface

// tuiArgs are the arguments every launch in the terminal gets, before the
// scenario's: the dual output and the input file of the launch.
func (r *recorder) tuiArgs() []string {
	r.launches++
	events := filepath.Join(r.files, fmt.Sprintf("events-%d.jsonl", r.launches))
	r.input = filepath.Join(r.files, fmt.Sprintf("input-%d.jsonl", r.launches))
	for _, f := range []string{events, r.input} {
		if err := qsm.WriteFile(f, nil); err != nil {
			r.t.Fatal(err)
		}
	}
	go r.tail(events)
	return []string{"--json-file", events, "--input-file", r.input}
}

// openTUI starts the CLI in a terminal of 120×40 with args after the
// launch's own, and waits for its SessionStart hook.
func (r *recorder) openTUI(args ...string) {
	t := r.t
	args = append(r.tuiArgs(), args...)
	from := r.mark()
	r.add(Line{Kind: KindLaunch, Transport: TransportTUI, Args: args})
	agent, err := term.StartTerminal(term.SlotAgent, term.Spec{Path: r.bin, Args: args, Dir: r.dir,
		Env: testutil.MergeEnv(os.Environ(), r.env...), Cols: 120, Rows: 40}, term.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })
	r.agent = agent
	r.watchReports(agent)
	go func() {
		<-agent.Done()
		code := agent.ExitCode()
		r.add(Line{Kind: KindExit, Transport: TransportTUI, Code: &code})
	}()
	r.waitHook(from, "SessionStart", nil)
}

// newSession is a conversation id for --session-id, which becomes the
// scenario's conversation.
func (r *recorder) newSession() []string {
	r.conversation = newUUID()
	return []string{"--session-id", r.conversation}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// tail records each line of the dual output at path as it comes, until
// the test ends.
func (r *recorder) tail(path string) {
	var off int64
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	done := make(chan struct{})
	r.t.Cleanup(func() { close(done) })
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			f.Close()
			continue
		}
		rd := bufio.NewReaderSize(f, 1<<20)
		for {
			line, err := rd.ReadBytes('\n')
			if err != nil {
				// A line not yet whole is read again next time.
				break
			}
			off += int64(len(line))
			line = bytes.TrimSpace(line)
			if !json.Valid(line) {
				r.t.Errorf("a line of the dual output is no JSON: %q", line)
				continue
			}
			r.add(Line{Kind: KindStream, Data: line})
		}
		f.Close()
	}
}

// write appends a command to the input file.
func (r *recorder) write(cmd map[string]any) int {
	b, err := json.Marshal(cmd)
	if err != nil {
		r.t.Fatal(err)
	}
	i := r.add(Line{Kind: KindInput, Data: b})
	f, err := os.OpenFile(r.input, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		r.t.Fatal(err)
	}
	return i
}

// submit sends a prompt through the input file.
func (r *recorder) submit(text string) int {
	return r.write(map[string]any{"type": "submit", "text": text})
}

// confirm answers a control_request through the input file.
func (r *recorder) confirm(requestID string, allowed bool) int {
	return r.write(map[string]any{"type": "confirmation_response", "request_id": requestID, "allowed": allowed})
}

// keys types into the terminal.
func (r *recorder) keys(action, keys string) int {
	i := r.add(Line{Kind: KindKeys, Action: action, Keys: keys})
	if err := r.agent.Write([]byte(keys)); err != nil {
		r.t.Fatal(err)
	}
	return i
}

// quit ends the CLI with /quit, typed, and waits for it to exit.
func (r *recorder) quit() {
	r.keys(ActionCommand, "/quit")
	time.Sleep(300 * time.Millisecond)
	r.keys(ActionCommand, "\r")
	select {
	case <-r.agent.Done():
	case <-time.After(30 * time.Second):
		r.screen("quit")
		r.t.Fatal("the CLI did not exit after /quit")
	}
	r.settle()
}

// statusSeq is an OSC 7501 sequence.
var statusSeq = regexp.MustCompile("\x1b\\]7501;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")

// watchReports records the CLI's reports of its state to its terminal.
func (r *recorder) watchReports(agent *term.Terminal) {
	v, _, err := agent.Subscribe(term.SubscribeOptions{ID: "recorder"})
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(cancel)
	go func() {
		defer v.Close()
		var pending []byte
		for {
			ev, err := v.Next(ctx)
			if err != nil || ev.Kind == term.EventExit {
				return
			}
			pending = append(pending, ev.Data...)
			end := 0
			for _, m := range statusSeq.FindAllSubmatchIndex(pending, -1) {
				end = m[1]
				r.add(Line{Kind: KindReport, Report: string(pending[m[2]:m[3]])})
			}
			pending = pending[end:]
			if i := bytes.LastIndex(pending, []byte("\x1b]")); i >= 0 {
				pending = pending[i:]
			} else {
				pending = nil
			}
		}
	}()
}

// screen records the agent's screen as the engine's emulator sees it.
func (r *recorder) screen(label string) {
	if r.agent == nil {
		return
	}
	rows := r.agent.ScreenText()
	for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
		rows = rows[:len(rows)-1]
	}
	r.add(Line{Kind: KindScreen, Label: label, Rows: rows})
}

// --- ACP

// acpConn is the CLI as an ACP server (`qwen --acp`), spoken to as the
// engine's ACP provider does.
type acpConn struct {
	r     *recorder
	cmd   *exec.Cmd
	in    io.WriteCloser
	mu    sync.Mutex
	next  int
	waits map[string]chan json.RawMessage
	done  chan struct{}
}

// openACP starts `qwen --acp` with the recorder's environment and
// initializes it.
func (r *recorder) openACP() *acpConn {
	t := r.t
	args := []string{"--acp"}
	r.add(Line{Kind: KindLaunch, Transport: TransportACP, Args: args})
	cmd := exec.Command(r.bin, args...)
	cmd.Dir = r.dir
	cmd.Env = testutil.MergeEnv(os.Environ(), r.env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &acpConn{r: r, cmd: cmd, in: in, waits: map[string]chan json.RawMessage{}, done: make(chan struct{})}
	t.Cleanup(func() {
		c.close()
		if stderr.Len() > 0 {
			t.Logf("qwen --acp stderr: %s", stderr.Bytes())
		}
	})
	go c.read(out)
	c.call("initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false}})
	return c
}

func (c *acpConn) send(msg map[string]any) {
	msg["jsonrpc"] = "2.0"
	b, err := json.Marshal(msg)
	if err != nil {
		c.r.t.Fatal(err)
	}
	c.r.add(Line{Kind: KindACP, From: FromClient, Data: b})
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.in.Write(append(b, '\n')); err != nil {
		c.r.t.Fatal(err)
	}
}

// call sends a request and waits for its answer's result; an error answer
// fails the recording.
func (c *acpConn) call(method string, params any) json.RawMessage {
	c.mu.Lock()
	c.next++
	id := fmt.Sprint(c.next)
	ch := make(chan json.RawMessage, 1)
	c.waits[id] = ch
	c.mu.Unlock()
	c.send(map[string]any{"id": c.next, "method": method, "params": params})
	select {
	case raw := <-ch:
		var res struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		_ = json.Unmarshal(raw, &res)
		if res.Error != nil {
			c.r.t.Fatalf("%s: %s", method, res.Error)
		}
		return res.Result
	case <-c.done:
		c.r.t.Fatalf("%s: the agent ended", method)
	case <-time.After(waitTimeout):
		c.r.t.Fatalf("%s: no answer in %s", method, waitTimeout)
	}
	return nil
}

// read records every message of the agent, passes answers to their
// calls, and refuses its requests (the recorder offers it no file system
// and no terminal).
func (c *acpConn) read(out io.Reader) {
	defer close(c.done)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if !json.Valid(line) {
			continue
		}
		data := slices.Clone(line)
		c.r.add(Line{Kind: KindACP, From: FromAgent, Data: data})
		m := recfile.DecodeRPC(data)
		switch {
		case m.IsResponse():
			c.mu.Lock()
			ch := c.waits[string(m.ID)]
			c.mu.Unlock()
			if ch != nil {
				ch <- data
			}
		case m.IsRequest():
			var id any
			_ = json.Unmarshal(m.ID, &id)
			c.send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "method not found"}})
		}
	}
}

// close ends the agent: its stdin closes, then it is killed if it is
// still there after 10 s.
func (c *acpConn) close() {
	_ = c.in.Close()
	select {
	case <-c.done:
	case <-time.After(10 * time.Second):
		_ = c.cmd.Process.Kill()
		<-c.done
	}
	err := c.cmd.Wait()
	if c.cmd.ProcessState == nil {
		return
	}
	code := c.cmd.ProcessState.ExitCode()
	if err != nil && code == 0 {
		code = -1
	}
	c.r.add(Line{Kind: KindExit, Transport: TransportACP, Code: &code})
}

// prompt sends session/prompt with text and returns its result.
func (c *acpConn) prompt(session, text string) json.RawMessage {
	return c.call("session/prompt", map[string]any{"sessionId": session, "prompt": []any{map[string]any{"type": "text", "text": text}}})
}

// --- waiting

// waitFor waits for the first line after from that match takes and
// returns its index; desc names it when it does not come.
func (r *recorder) waitFor(from int, desc string, match func(Line) bool) int {
	r.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	timer := time.AfterFunc(waitTimeout, func() { r.mu.Lock(); r.cond.Broadcast(); r.mu.Unlock() })
	defer timer.Stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	for seen := from; ; {
		for ; seen < len(r.lines); seen++ {
			if match(r.lines[seen]) {
				return seen
			}
		}
		if time.Now().After(deadline) {
			r.mu.Unlock()
			r.screen("timeout")
			r.mu.Lock()
			r.t.Fatalf("no %s in %v; so far: %s; screen:\n%s", desc, waitTimeout, r.summary(), strings.Join(r.lines[len(r.lines)-1].Rows, "\n"))
		}
		r.cond.Wait()
	}
}

// waitHook waits for a hook named name after from (that match takes,
// when set) and returns its index.
func (r *recorder) waitHook(from int, name string, match func(map[string]any) bool) int {
	r.t.Helper()
	return r.waitFor(from, name+" hook", func(l Line) bool {
		if l.Kind != KindHook || l.Hook != name {
			return false
		}
		var b map[string]any
		_ = json.Unmarshal(l.Body, &b)
		return match == nil || match(b)
	})
}

// mainThread is a hook of the main conversation, not of a subagent.
func mainThread(b map[string]any) bool { _, sub := b["agent_id"]; return !sub }

// waitStream waits for a line of the dual output after from whose type
// is typ (that match takes, when set) and returns its index and the
// line.
func (r *recorder) waitStream(from int, typ string, match func(map[string]any) bool) (int, map[string]any) {
	r.t.Helper()
	var got map[string]any
	i := r.waitFor(from, typ+" line of the dual output", func(l Line) bool {
		if l.Kind != KindStream {
			return false
		}
		var b map[string]any
		_ = json.Unmarshal(l.Data, &b)
		if b["type"] != typ || match != nil && !match(b) {
			return false
		}
		got = b
		return true
	})
	return i, got
}

// controlRequest waits for a control_request after from and returns its
// index and request_id.
func (r *recorder) controlRequest(from int) (int, string) {
	r.t.Helper()
	i, b := r.waitStream(from, "control_request", nil)
	id, _ := b["request_id"].(string)
	return i, id
}

// controlResponse waits for the control_response to request id after
// from.
func (r *recorder) controlResponse(from int, id string) int {
	r.t.Helper()
	i, _ := r.waitStream(from, "control_response", func(b map[string]any) bool {
		return recfile.Path(b, "response", "request_id") == id
	})
	return i
}

// turn waits for the end of the main conversation's turn after from (its
// Stop or StopFailure hook) and for what follows it to come in. The dual
// output of the TUI has no result line (0.29.9: its bridge writes none),
// so the hooks end the turn.
func (r *recorder) turn(from int) int {
	r.t.Helper()
	i := r.waitFor(from, "Stop or StopFailure", func(l Line) bool {
		if l.Kind != KindHook || l.Hook != "Stop" && l.Hook != "StopFailure" {
			return false
		}
		var b map[string]any
		_ = json.Unmarshal(l.Body, &b)
		return mainThread(b)
	})
	r.settle()
	return i
}

// report waits for an OSC 7501 report after from that holds state.
func (r *recorder) report(from int, state string) int {
	r.t.Helper()
	return r.waitFor(from, "the report "+state, func(l Line) bool {
		return l.Kind == KindReport && strings.Contains(l.Report, "state="+state)
	})
}

// settle lets what the CLI does after the scenario's last wait come in:
// until nothing came for a second.
func (r *recorder) settle() {
	for {
		n := r.mark()
		time.Sleep(time.Second)
		if r.mark() == n {
			return
		}
	}
}

// summary is what was recorded so far, in short (r.mu held).
func (r *recorder) summary() string {
	var out []string
	for _, l := range r.lines {
		switch l.Kind {
		case KindHook:
			out = append(out, l.Hook)
		case KindStream:
			var b struct{ Type, Subtype string }
			_ = json.Unmarshal(l.Data, &b)
			out = append(out, "stream:"+b.Type+"/"+b.Subtype)
		case KindReport:
			out = append(out, "osc:"+l.Report)
		case KindInput:
			out = append(out, "input:"+string(l.Data))
		case KindKeys:
			out = append(out, fmt.Sprintf("keys:%q", l.Keys))
		}
	}
	return strings.Join(out, " ")
}

// exists reports whether the project folder has name.
func (r *recorder) exists(name string) bool {
	_, err := os.Stat(filepath.Join(r.dir, name))
	return err == nil
}
