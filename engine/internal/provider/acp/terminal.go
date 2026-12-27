// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// defaultOutputLimit bounds the output a terminal keeps when the agent
// gives no outputByteLimit.
const defaultOutputLimit = 1 << 20

// outputWait bounds the wait for the rest of a terminal's output once its
// command exited (a child of it may hold the pipes open).
const outputWait = 500 * time.Millisecond

// terminalSlotPrefix names the session's process slots of its terminals:
// terminal-1, terminal-2… The host records them and ends them with the
// session.
const terminalSlotPrefix = "terminal-"

// releasedKept is how many released terminals the session keeps, for the
// output of the tool calls that embed them: an agent may release a
// terminal before it reports its call over.
const releasedKept = 16

// terminals are the commands the agent runs through the engine
// (terminal/*), each in a slot of the session's own.
type terminals struct {
	mu     sync.Mutex
	n      int
	byID   map[string]*terminal
	closed bool
	// released are the terminals released last (terminal/release), by id,
	// kept with their output (each bounded by its limit) and exit status.
	released *agentkit.Recent[string, *terminal]
}

// terminal is one command the agent runs.
type terminal struct {
	id, slot string
	proc     *term.Piped
	out      *output
	// read is closed once its stdout and stderr were read to the end.
	read chan struct{}
}

// output is a terminal's output, kept up to limit bytes: past it, the
// start is dropped, at a character boundary, and it is marked truncated.
type output struct {
	mu        sync.Mutex
	buf       []byte
	limit     int
	truncated bool
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.buf = append(o.buf, p...)
	if len(o.buf) > o.limit {
		cut := len(o.buf) - o.limit
		for cut < len(o.buf) && !utf8.RuneStart(o.buf[cut]) {
			cut++
		}
		o.buf = append([]byte(nil), o.buf[cut:]...)
		o.truncated = true
	}
	return len(p), nil
}

func (o *output) get() (string, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return string(o.buf), o.truncated
}

// terminalRequest serves the terminal/* requests. create starts the
// command at once; output answers at once; wait_for_exit, kill and
// release answer once done, off the connection's goroutine.
func (s *session) terminalRequest(req *jsonrpc.Request) {
	if req.Method == protocol.MethodTerminalCreate {
		s.createTerminal(req)
		return
	}
	var r struct {
		TerminalID string `json:"terminalId"`
	}
	if err := json.Unmarshal(req.Params, &r); err != nil {
		_ = req.Fail(jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	s.terms.mu.Lock()
	t := s.terms.byID[r.TerminalID]
	s.terms.mu.Unlock()
	if t == nil {
		_ = req.Fail(codeResourceNotFound, "no terminal "+r.TerminalID)
		return
	}
	switch req.Method {
	case protocol.MethodTerminalOutput:
		text, truncated := t.out.get()
		res := protocol.TerminalOutputResponse{Output: text, Truncated: truncated}
		select {
		case <-t.proc.Exited():
			st := t.status()
			res.ExitStatus = &st
		default:
		}
		_ = req.Reply(res)
	case protocol.MethodTerminalWaitForExit:
		go func() {
			select {
			case <-t.proc.Exited():
			case <-s.Ctx.Done():
				_ = req.Fail(codeInternal, "the session ended")
				return
			}
			st := t.status()
			_ = req.Reply(protocol.WaitForTerminalExitResponse{ExitCode: st.ExitCode, Signal: st.Signal})
		}()
	case protocol.MethodTerminalKill:
		go func() {
			_ = s.Cfg.Spawner.Close(t.slot)
			_ = req.Reply(protocol.KillTerminalResponse{})
		}()
	case protocol.MethodTerminalRelease:
		s.terms.mu.Lock()
		delete(s.terms.byID, t.id)
		if s.terms.released == nil {
			s.terms.released = agentkit.NewRecent[string, *terminal](releasedKept)
		}
		s.terms.released.Set(t.id, t)
		s.terms.mu.Unlock()
		go func() {
			_ = s.Cfg.Spawner.Close(t.slot)
			_ = req.Reply(protocol.ReleaseTerminalResponse{})
		}()
	}
}

// createTerminal is terminal/create: the command runs in a slot of the
// session's own, in cwd (the session's folder when not given) with the
// agent's environment plus the request's, its stdin empty and its stdout
// and stderr kept together, up to outputByteLimit. A command with args is
// the program and its arguments; one with none is a command line, run by
// the POSIX shell (term.CommandLine), as the reference client (Zed) runs
// every command through a shell: Grok Build sends its commands whole,
// `/bin/bash -lc '…'` with no args. Plan mode turns it down, as it does a
// write; a plan agent's command runs only where it may write
// (provider.PlanPolicy.AllowPath).
func (s *session) createTerminal(req *jsonrpc.Request) {
	var r protocol.CreateTerminalRequest
	if err := json.Unmarshal(req.Params, &r); err != nil {
		_ = req.Fail(jsonrpc.CodeInvalidParams, err.Error())
		return
	}
	if strings.TrimSpace(r.Command) == "" {
		_ = req.Fail(jsonrpc.CodeInvalidParams, "no command")
		return
	}
	dir := s.Cfg.Cwd
	if r.Cwd != nil && *r.Cwd != "" {
		if dir = provider.AgentPath(s.Cfg.Cwd, *r.Cwd); dir == "" {
			_ = req.Fail(jsonrpc.CodeInvalidParams, "a folder relative to an unknown one: "+*r.Cwd)
			return
		}
	}
	if s.PermissionMode() == koewire.PermissionModePlan {
		s.log.Info("acp: terminal turned down in plan mode", "command", r.Command)
		_ = req.Fail(codeInternal, "plan mode: commands cannot run")
		return
	}
	if p := s.Cfg.PlanAgent; p != nil && !p.AllowPath(dir, true) {
		s.log.Info("acp: plan agent's terminal outside its worktree turned down", "cwd", dir)
		_ = req.Fail(codeInternal, "not available: outside the plan agent's worktree")
		return
	}
	limit := defaultOutputLimit
	if r.OutputByteLimit != nil && *r.OutputByteLimit >= 0 && *r.OutputByteLimit < int64(defaultOutputLimit) {
		limit = int(*r.OutputByteLimit)
	}
	env := s.terminalEnv()
	for _, v := range r.Env {
		env = append(env, v.Name+"="+v.Value)
	}
	spec := term.CommandLine(r.Command)
	if len(r.Args) > 0 {
		spec = term.Spec{Path: lookPath(r.Command, env), Args: r.Args}
	}
	spec.Dir, spec.Env, spec.Label = dir, env, s.agent.Name+" terminal"

	s.terms.mu.Lock()
	if s.terms.closed {
		s.terms.mu.Unlock()
		_ = req.Fail(codeInternal, "the session ended")
		return
	}
	s.terms.n++
	n := strconv.Itoa(s.terms.n)
	t := &terminal{id: "term-" + n, slot: terminalSlotPrefix + n, out: &output{limit: limit}, read: make(chan struct{})}
	proc, err := s.Cfg.Spawner.StartPiped(t.slot, spec)
	if err != nil {
		s.terms.mu.Unlock()
		_ = req.Fail(codeInternal, err.Error())
		return
	}
	t.proc = proc
	if s.terms.byID == nil {
		s.terms.byID = map[string]*terminal{}
	}
	s.terms.byID[t.id] = t
	s.terms.mu.Unlock()
	go t.collect()
	s.log.Info("acp: terminal started", "terminal", t.id, "command", r.Command)
	_ = req.Reply(protocol.CreateTerminalResponse{TerminalID: protocol.TerminalId(t.id)})
}

// collect reads the command's stdout and stderr into its output.
func (t *terminal) collect() {
	var wg sync.WaitGroup
	for _, r := range []io.ReadCloser{t.proc.Stdout(), t.proc.Stderr()} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = io.Copy(t.out, r)
			_ = r.Close()
		}()
	}
	wg.Wait()
	close(t.read)
}

// commandOutput is the output of engine terminal id, live or released,
// for the chat: what it kept, and how it exited when it did. nil when
// the session has no such terminal. It does not wait: the output is what
// was read so far.
func (ts *terminals) commandOutput(id string) *provider.CommandOutput {
	if ts == nil {
		return nil
	}
	ts.mu.Lock()
	t := ts.byID[id]
	if t == nil && ts.released != nil {
		t = ts.released.Value(id)
	}
	ts.mu.Unlock()
	if t == nil {
		return nil
	}
	text, truncated := t.out.get()
	c := &provider.CommandOutput{Text: text, Truncated: truncated}
	select {
	case <-t.proc.Exited():
		st := t.exitStatus()
		c.ExitCode = st.ExitCode
		if st.Signal != nil {
			c.Signal = *st.Signal
		}
	default:
	}
	return c
}

// status is how the command exited, once it did and its output was read
// (or outputWait passed): its exit code, or the signal that ended it.
func (t *terminal) status() protocol.TerminalExitStatus {
	select {
	case <-t.read:
	case <-time.After(outputWait):
	}
	return t.exitStatus()
}

// exitStatus is how the command, which exited, did: its exit code, or the
// signal that ended it.
func (t *terminal) exitStatus() protocol.TerminalExitStatus {
	code := t.proc.ExitCode()
	if code >= 0 {
		c := int64(code)
		return protocol.TerminalExitStatus{ExitCode: &c}
	}
	sig := signalName(-code)
	return protocol.TerminalExitStatus{Signal: &sig}
}

// signalName is the name of signal n.
func signalName(n int) string {
	switch n {
	case 1:
		return "SIGHUP"
	case 2:
		return "SIGINT"
	case 3:
		return "SIGQUIT"
	case 6:
		return "SIGABRT"
	case 9:
		return "SIGKILL"
	case 13:
		return "SIGPIPE"
	case 15:
		return "SIGTERM"
	}
	return "SIG" + strconv.Itoa(n)
}

// terminalEnv is a copy of the environment the session's terminals start
// from: the one the session's agent server was started with
// (agentkit.Server.Env, the login shell's, read once at its start), so a
// restarted agent's terminals get its own. A terminal is asked for by
// the live server (serverHandler), so the session has one.
func (s *session) terminalEnv() []string {
	return slices.Clone(s.agentServer().Env)
}

// closeTerminals ends every terminal of the session: it ends.
func (s *session) closeTerminals() {
	s.terms.mu.Lock()
	s.terms.closed = true
	n := s.terms.n
	s.terms.byID = nil
	s.terms.released = nil
	s.terms.mu.Unlock()
	if s.Cfg.Spawner == nil {
		return
	}
	for i := 1; i <= n; i++ {
		_ = s.Cfg.Spawner.Close(terminalSlotPrefix + strconv.Itoa(i))
	}
}

// lookPath is command's path: as given when it is one (platform.HasDir),
// else found in env's PATH (the agent's, which the engine's may lack),
// else as given.
func lookPath(command string, env []string) string {
	if platform.HasDir(command) {
		return command
	}
	path := ""
	for _, v := range env {
		if p, ok := strings.CutPrefix(v, "PATH="); ok {
			path = p
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, command)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return command
}
