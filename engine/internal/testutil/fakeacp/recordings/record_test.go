// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build acp_record

package recordings

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	asm "koecode.ai/engine/internal/testutil/fakeacp/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestRecord records every scenario of every agent of
// fakeacp/scriptedmodel with the real agent against the scripted model,
// the engine's ACP provider as its client, and writes them next to this
// file, or in $KOECODE_RECORD_DIR (README.md). An agent's CLI is
// $KOECODE_<ID>_BIN (KOECODE_GEMINI_BIN, KOECODE_COPILOT_BIN,
// KOECODE_GROK_BIN) or its command on the PATH; its version must be the
// one its recordings hold (Version), or $KOECODE_RECORD_<ID>_VERSION.
// -run 'TestRecord/^<agent>$/^<scenario>$' records one.
func TestRecord(t *testing.T) {
	asm.Isolate(t)
	for _, a := range asm.Agents {
		t.Run(a.ID, func(t *testing.T) {
			bin := a.Binary(t)
			want := recfile.RecordVersion(a.ID, Version(a.ID))
			for _, sc := range scenarios {
				if sc.name == "bypass" && a.ID != "copilot" || sc.asks && !a.Asks() {
					continue
				}
				t.Run(sc.name, func(t *testing.T) {
					r := newRecorder(t, a, bin)
					if v := r.version(); v != want {
						t.Fatalf("%s is %s, the recordings are of %s: set %s to record another", bin, v, want, recfile.EnvRecordVersion(a.ID))
					}
					r.open(sc.mode)
					sc.run(r)
					r.close()
					r.write(Meta{Kind: KindMeta, Name: Name(a.ID, sc.name), Agent: a.ID, Version: want, Description: sc.description, Mode: string(sc.mode)})
				})
			}
		})
	}
}

type scenario struct {
	name        string
	description string
	mode        koewire.PermissionMode
	// asks: only for an agent with a tool to ask the user.
	asks bool
	run  func(r *recorder)
}

var scenarios = []scenario{
	{name: "bypass", description: "The shell runs without requesting permission after allow_all=on.", mode: koewire.PermissionModeBypassPermissions,
		run: func(r *recorder) {
			r.drv.Prompt("[run] Create the marker file.")
			r.turnEnd(nil)
			if !r.drv.Exists("koe-marker.txt") {
				r.t.Error("command did not run")
			}
		}},
	{name: "text", description: "A text answer ([text]) streamed in chunks; the turn ends with end_turn.", mode: koewire.PermissionModeDefault,
		run: func(r *recorder) {
			r.drv.Prompt("[text] Say hello.")
			r.turnEnd(nil)
		}},
	{name: "permission", description: "The shell tool runs `touch koe-marker.txt` ([run]): session/request_permission, the engine allows it once, the command runs and the turn ends.", mode: koewire.PermissionModeDefault,
		run: func(r *recorder) {
			r.drv.Prompt("[run] Create the marker file.")
			r.drv.Answer(r.drv.Next(provider.EvPermissionRequested), true, false)
			r.turnEnd(nil)
			if !r.drv.Exists("koe-marker.txt") {
				r.t.Error("the allowed command did not run")
			}
		}},
	{name: "permission_refused", description: "The same command, refused by the engine: the tool call fails and the turn goes on, or ends cancelled, as the agent decides.", mode: koewire.PermissionModeDefault,
		run: func(r *recorder) {
			r.drv.Prompt("[run] Create the marker file.")
			r.drv.Answer(r.drv.Next(provider.EvPermissionRequested), false, false)
			r.turnEnd(nil)
			if r.drv.Exists("koe-marker.txt") {
				r.t.Error("the refused command ran")
			}
		}},
	{name: "question", description: "The agent asks the user ([question]: Which color?, Red or Blue): what reaches the engine; a question it shows is answered with the first option; the turn's end.", mode: koewire.PermissionModeDefault, asks: true,
		run: func(r *recorder) {
			r.drv.Prompt("[question] Ask me for a color.")
			r.turnEnd(func(ev provider.Event) {
				if ev.Question == nil {
					r.t.Fatalf("the question came as a permission: %+v", ev)
				}
				if err := r.session.AnswerQuestion(testutil.Context(r.t, waitTimeout), provider.QuestionAnswer{Option: 0, ToolUseID: ev.ToolUseID}); err != nil {
					r.t.Fatal(err)
				}
			})
		}},
	{name: "mcp", description: "list_tasks of the engine's MCP server (koecode), handed over in session/new ([mcp]); the engine allows it if asked; the server's answer goes back to the model.", mode: koewire.PermissionModeDefault,
		run: func(r *recorder) {
			r.drv.Prompt("[mcp] List the tasks.")
			r.turnEnd(func(ev provider.Event) { r.drv.Answer(ev, true, false) })
			if r.mcpCalls() == 0 {
				r.t.Error("the engine's MCP server was not called")
			}
		}},
	{name: "cancel", description: "A long answer ([slow], a chunk every 300 ms) the engine cancels (session/cancel) after its third chunk: the turn ends cancelled.", mode: koewire.PermissionModeDefault,
		run: func(r *recorder) {
			r.drv.Prompt("[slow] Count.")
			r.waitChunks(3)
			if err := r.session.Cancel(testutil.Context(r.t, waitTimeout)); err != nil {
				r.t.Fatal(err)
			}
			r.turnEnd(nil)
		}},
	{name: "failed", description: "The model answers HTTP 400 ([fail]): what the agent makes of it, and the turn's end.", mode: koewire.PermissionModeDefault,
		run: func(r *recorder) {
			r.drv.Prompt("[fail] Fail.")
			r.turnEnd(nil)
		}},
}

const waitTimeout = 2 * time.Minute

// recorder runs the real agent, with its own home, as the engine's ACP
// provider runs it, against the scripted model, and records every message
// between the two.
type recorder struct {
	t   *testing.T
	a   asm.Agent
	bin string
	// root is the temporary folder (resolved); home the agent's home, dir
	// the session's folder, under it. exe is this test binary.
	root, home, dir, exe string
	model                *sm.Model
	env                  []string
	provider             *acp.Provider

	session provider.Session
	drv     *providertest.Driver

	mu    sync.Mutex
	cond  *sync.Cond
	lines []recfile.RPCLine
	taps  sync.WaitGroup
	// offline refuses what the agent tries to reach off this machine.
	offline *sm.Offline
}

func newRecorder(t *testing.T, a asm.Agent, bin string) *recorder {
	// A name of a fixed length: what the agent tells the model about its
	// folders weighs the same in every run.
	var n [4]byte
	_, _ = rand.Read(n[:])
	root := filepath.Join(os.TempDir(), fmt.Sprintf("acp-record-%08x", binary.BigEndian.Uint32(n[:])))
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{t: t, a: a, bin: bin, root: root, home: filepath.Join(root, "home"), dir: filepath.Join(root, "work"), exe: exe}
	r.cond = sync.NewCond(&r.mu)
	for _, d := range []string{r.home, r.dir, filepath.Join(root, "tmp"), filepath.Join(root, "bin")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	model, agentEnv := a.New(t, r.home)
	r.model = model
	t.Cleanup(func() {
		for _, l := range model.Log() {
			t.Log("model: " + l)
		}
	})
	// Any connection the agent makes but to this machine goes through
	// this proxy, which refuses it: the recording fails (write).
	r.offline = sm.NewOffline(t)
	tapAddr := r.listen()
	r.env = append(append(agentEnv, "HOME="+r.home, "TMPDIR="+filepath.Join(root, "tmp")), r.offline.Env()...)
	r.env = append(r.env, envTap+"="+bin, envTapAddr+"="+tapAddr)
	r.installTap()
	return r
}

// installTap makes the agent's command, as the catalogue looks it up, this
// test binary as a tap of the real agent: a script named as the command in
// a folder of its own, first on the PATH of a login shell that reads no
// profile (the npm agents' node next).
func (r *recorder) installTap() {
	t := r.t
	bin := filepath.Join(r.root, "bin")
	script := fmt.Sprintf("#!/bin/sh\nexec '%s' \"$@\"\n", r.exe)
	if err := os.WriteFile(filepath.Join(bin, r.a.ID), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	path := []string{bin}
	if node, err := exec.LookPath("node"); err == nil {
		path = append(path, filepath.Dir(node))
	}
	t.Setenv("PATH", strings.Join(append(path, "/usr/bin", "/bin"), string(os.PathListSeparator)))
	shell := filepath.Join(r.root, "sh")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\nshift\nexec /bin/sh \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cat, err := acp.NewCatalog(acp.CatalogOptions{Shell: shell})
	if err != nil {
		t.Fatal(err)
	}
	r.provider = acp.New(acp.Options{Agents: cat.Agent, Reported: cat.Report, ReportedModes: cat.ReportModes,
		Shell: "/bin/sh", Env: r.env, StartTimeout: waitTimeout})
}

// listen takes the taps' lines: each connection is one process of the
// agent.
func (r *recorder) listen() string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			r.taps.Add(1)
			go func() {
				defer r.taps.Done()
				defer conn.Close()
				sc := bufio.NewScanner(conn)
				sc.Buffer(make([]byte, 1<<20), 64<<20)
				for sc.Scan() {
					var l recfile.RPCLine
					if json.Unmarshal(sc.Bytes(), &l) == nil {
						r.add(l)
					}
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func (r *recorder) add(l recfile.RPCLine) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, l)
	r.cond.Broadcast()
}

// version is the version `<agent> --version` prints, run as the agent is.
func (r *recorder) version() string {
	cmd := exec.Command(r.bin, "--version")
	cmd.Env = testutil.MergeEnv(os.Environ(), r.env...)
	out, err := cmd.Output()
	if err != nil {
		r.t.Fatalf("%s --version: %v", r.bin, err)
	}
	return regexp.MustCompile(`\d+\.\d+\.\d+`).FindString(string(out))
}

// open opens the engine's session of the agent in mode, with the engine's
// MCP server (this test binary), as the engine does.
func (r *recorder) open(mode koewire.PermissionMode) {
	t := r.t
	rig := providertest.NewRig(t)
	s, err := rig.Open(r.provider, nil, "s1", provider.SessionConfig{Agent: r.a.ID, Name: "Recording", Cwd: r.dir, PermissionMode: mode,
		KoeCodeMCP: &provider.MCPServer{Command: r.exe, Env: map[string]string{envMCP: "1"}}})
	if err != nil {
		t.Fatal(err)
	}
	r.session = s
	r.drv = providertest.NewDriver(t, s, r.dir, waitTimeout)
	r.drv.Next(provider.EvStarted)
}

// close ends the session and waits for the agent's process to end.
func (r *recorder) close() {
	if err := r.session.Close(); err != nil {
		r.t.Error(err)
	}
	done := make(chan struct{})
	go func() { r.taps.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		r.t.Fatal("the agent did not end")
	}
}

// waitChunks waits for n agent_message_chunk updates of the agent.
func (r *recorder) waitChunks(n int) {
	r.waitFor(func(lines []recfile.RPCLine) bool {
		seen := 0
		for _, l := range lines {
			if l.Kind == KindAgent && bytes.Contains(l.Message, []byte(`"sessionUpdate":"agent_message_chunk"`)) {
				seen++
			}
		}
		return seen >= n
	}, fmt.Sprintf("%d chunks", n))
}

// turnEnd waits for the turn's end, finished or interrupted, and for the
// agent's answer to session/prompt. Each permission or question asked on
// the way goes to asked; nil fails the recording on one.
func (r *recorder) turnEnd(asked func(provider.Event)) {
	r.drv.NextOf(func(ev provider.Event) bool {
		if ev.Kind == provider.EvPermissionRequested {
			if asked == nil {
				r.t.Fatalf("asked: %+v", ev)
			}
			asked(ev)
		}
		return ev.Kind == provider.EvProcessingFinished || ev.Kind == provider.EvTurnInterrupted
	})
	r.waitAnswer("session/prompt")
}

// waitAnswer waits for the agent's answer to the engine's last request
// of method.
func (r *recorder) waitAnswer(method string) {
	r.waitFor(func(lines []recfile.RPCLine) bool {
		var id string
		for _, l := range lines {
			m := recfile.DecodeRPC(l.Message)
			switch {
			case l.Kind == KindClient && m.Method == method && m.IsRequest():
				id = string(m.ID)
			case l.Kind == KindAgent && m.IsResponse() && id != "" && string(m.ID) == id:
				return true
			}
		}
		return false
	}, "the answer to "+method)
}

// waitFor waits until done holds of the lines recorded.
func (r *recorder) waitFor(done func([]recfile.RPCLine) bool, what string) {
	deadline := time.AfterFunc(waitTimeout, func() {
		r.mu.Lock()
		r.cond.Broadcast()
		r.mu.Unlock()
	})
	defer deadline.Stop()
	start := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	for !done(r.lines) {
		if time.Since(start) > waitTimeout {
			r.t.Fatalf("no %s in %s", what, waitTimeout)
		}
		r.cond.Wait()
	}
}

// mcpCalls counts the model's requests that carried a tool's output: the
// MCP server's answer went back to the model.
func (r *recorder) mcpCalls() int {
	n := 0
	for _, l := range r.model.Log() {
		if strings.Contains(l, "tasks") {
			n++
		}
	}
	return n
}

// write writes the recording: what the agent's processes and the engine
// said, normalized (README.md). It fails when the agent tried to reach off
// the machine, or when the recording would hold the developer's home or
// account.
func (r *recorder) write(meta Meta) {
	t := r.t
	r.mu.Lock()
	lines := slices.Clone(r.lines)
	r.mu.Unlock()
	off := r.offline.Refused()
	if len(off) > 0 {
		t.Errorf("the agent tried to reach %q", off)
	}
	n := r.normalizer(lines)
	var buf bytes.Buffer
	b, _ := json.Marshal(meta)
	buf.Write(b)
	buf.WriteByte('\n')
	for _, l := range lines {
		var err error
		if l.Message, err = n.JSON(l.Message); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	recfile.CheckPrivate(t, buf.Bytes())
	if bad := recfile.Unnormalized(buf.Bytes(), Session, Dir, Home, Root, MCPCommand, Install); len(bad) > 0 {
		t.Errorf("not normalized: %q", bad)
	}
	if err := os.WriteFile(recfile.RecordPath(meta.Name+Ext), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// install is the folder the agent is installed in: an npm package's
// node_modules, else its executable's folder.
func (r *recorder) install() string {
	bin, err := filepath.EvalSymlinks(r.bin)
	if err != nil {
		r.t.Fatal(err)
	}
	if i := strings.LastIndex(bin, "/node_modules/"); i >= 0 {
		return bin[:i+len("/node_modules")]
	}
	return filepath.Dir(bin)
}

// normalizer gives the recording its placeholders (README.md): the
// agent's session ids, the folders, the engine's MCP server's command, the
// machine's name, every other id numbered, and the values of the run or
// the machine fixed (Rules).
func (r *recorder) normalizer(lines []recfile.RPCLine) *recfile.Normalizer {
	named := map[string]string{}
	for _, l := range lines {
		var res struct {
			Result struct {
				SessionID string `json:"sessionId"`
			} `json:"result"`
		}
		if l.Kind == KindAgent && json.Unmarshal(l.Message, &res) == nil && res.Result.SessionID != "" {
			named[res.Result.SessionID] = Session
		}
	}
	recfile.AddHost(named)
	folders := map[string][]string{
		Install:    {r.install()},
		MCPCommand: {r.exe},
		Dir:        {r.dir},
		Home:       {r.home},
		Root:       {r.root},
	}
	if p, ok := strings.CutPrefix(r.root, "/private"); ok {
		folders[Dir] = append(folders[Dir], p+"/work")
		folders[Home] = append(folders[Home], p+"/home")
		folders[Root] = append(folders[Root], p)
	}
	return recfile.NewNormalizer(named, folders, Rules)
}
