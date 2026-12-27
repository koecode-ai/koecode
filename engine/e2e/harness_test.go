// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

// Package e2e holds the end-to-end tests of the engine: they build the
// koecode binary, start `koecode serve` as a separate process in a temporary
// data directory with fakeclaude as `claude` in the PATH, and drive it with
// `koecode client`, as a person or a script would.
//
// Run them with `go test -tags e2e ./e2e/...`.
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/enginetest"
)

// binDir holds the koecode binary and fakeclaude, built as `claude`.
var binDir string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	// koecode is built with -tags e2e: its wake runs in seconds when the
	// test asks for it (cmd/koecode/wake_e2e.go). And with koecode_testkey:
	// it trusts the updater's test key and has no push relay.
	dir, err := testbin.BuildAll("koecode-e2e-bin",
		testbin.Program{Name: "koecode", Pkg: "koecode.ai/engine/cmd/koecode", Tags: "e2e,koecode_testkey"},
		testbin.Program{Name: "claude", Pkg: "koecode.ai/engine/internal/testutil/fakeclaude", Tags: "e2e"},
	)
	if err != nil {
		testbin.Cleanup()
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	binDir = dir
	defer func() {
		for _, f := range afterRun {
			f()
		}
	}()
	return testbin.Run(m)
}

// afterRun runs once every test has ended (shared fixtures' cleanup).
var afterRun []func()

// Timeouts of the harness: the shared harness's.
const (
	commandTimeout = enginetest.CommandTimeout
	waitTimeout    = enginetest.WaitTimeout
	stopTimeout    = enginetest.StopTimeout
)

// buffer is a process's output, safe to read while it runs.
type buffer = enginetest.Buffer

// exitCode is a finished command's exit code.
var exitCode = enginetest.ExitCode

// engine is a `koecode serve` process and its directories. Its data
// directory and home survive a stop, so it can start again (TestE2ERestart).
type engine struct {
	name      string
	home      string // HOME of the engine and of its sessions (~/.claude)
	data      string // --data-dir
	sock      string // --socket
	cwd       string // a project folder
	clientDir string // $KOECODE_CLIENT_DIR of the local clients
	script    string
	fakeLog   string
	tcpAddr   string
	// listen is serve's --listen; empty is none: a test that pairs or
	// reaches the engine over TCP sets it (startEngineTCP: 127.0.0.1:0, any
	// free port).
	listen string
	// extraEnv is added to the environment of the engine and its clients
	// (the real OpenCode's XDG folders).
	extraEnv []string

	// srv is the running serve (the shared harness's), from start on; cmd
	// is its process.
	srv *enginetest.Engine
	cmd *exec.Cmd
}

// newEngine prepares an engine that plays sc; start runs it.
func newEngine(t *testing.T, sc script.Script) *engine {
	t.Helper()
	tmp := t.TempDir()
	e := &engine{
		name:      "motor-e2e",
		home:      filepath.Join(tmp, "home"),
		data:      filepath.Join(tmp, "data"),
		sock:      filepath.Join(testutil.SocketDir(t), "run", "koecode.sock"),
		cwd:       filepath.Join(tmp, "proyecto"),
		clientDir: filepath.Join(tmp, "client"),
		script:    filepath.Join(tmp, "script.json"),
		fakeLog:   filepath.Join(tmp, "fake.log"),
	}
	for _, d := range []string{e.home, e.data, e.cwd} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The sessions run `$SHELL -l -i -c "claude …"`: a login shell may
	// rebuild the PATH (path_helper on macOS), so the profile puts
	// fakeclaude first again.
	profile := fmt.Sprintf("PATH=%s:\"$PATH\"\nexport PATH\n", shellQuote(binDir))
	if err := os.WriteFile(filepath.Join(e.home, ".profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sc.Write(e.script); err != nil {
		t.Fatal(err)
	}
	return e
}

// startEngine prepares and starts an engine reached over its socket only;
// it is stopped at the end of the test.
func startEngine(t *testing.T, sc script.Script) *engine {
	t.Helper()
	e := newEngine(t, sc)
	e.start(t)
	return e
}

// startEngineTCP is startEngine with the engine's TCP port open on
// 127.0.0.1, for the tests that pair or reach it over TCP+mTLS.
func startEngineTCP(t *testing.T, sc script.Script) *engine {
	t.Helper()
	e := newEngine(t, sc)
	e.listen = "127.0.0.1:0"
	e.start(t)
	return e
}

// koecode is the engine's binary.
func (e *engine) koecode() string {
	return filepath.Join(binDir, "koecode")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// env is the environment of the engine and of the clients: nothing of the
// user's (home, client configuration, Claude Code session markers).
func (e *engine) env() []string {
	env := append(enginetest.HomeEnv(e.home),
		"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"SHELL=/bin/sh",
		"LANG=en_US.UTF-8",
		"TMPDIR="+os.TempDir(),
		"KOECODE_CLIENT_DIR="+e.clientDir,
		script.EnvScript+"="+e.script,
		script.EnvLog+"="+e.fakeLog,
	)
	if v := os.Getenv("USER"); v != "" {
		env = append(env, "USER="+v)
	}
	if runtime.GOOS == "windows" {
		// The engine finds the CLI on the user's PATH from the registry,
		// which the profile above cannot change (cmd/koecode/wake_e2e.go).
		env = append(env, "KOECODE_E2E_CLAUDE="+filepath.Join(binDir, testbin.ExeName("claude")))
	}
	return append(env, e.extraEnv...)
}

// noDefaultRelay keeps the engines of these tests off tailcat.dev, for the
// tests that run serve themselves (start passes it).
var noDefaultRelay = enginetest.NoRelayMap

// harness is the shared harness's engine with this one's folders and
// environment: the running serve once started.
func (e *engine) harness() *enginetest.Engine {
	if e.srv != nil {
		return e.srv
	}
	return &enginetest.Engine{Bin: e.koecode(), Name: e.name, Data: e.data, Sock: e.sock, Dir: e.cwd, Listen: e.listen,
		Env: e.env()}
}

// start runs `koecode serve` and waits until it listens.
func (e *engine) start(t *testing.T) {
	t.Helper()
	e.srv = nil
	srv := e.harness()
	srv.Serve(t)
	e.srv, e.cmd, e.tcpAddr = srv, srv.Proc.Cmd, srv.TCPAddr
}

// stop sends SIGTERM and waits for the engine to end; it returns the exit
// code (killing it, and failing, if it does not end in time).
func (e *engine) stop(t *testing.T) int {
	t.Helper()
	return e.srv.Proc.Stop(t)
}

// logs is the engine's output and its log file, for failure messages.
func (e *engine) logs() string { return e.harness().Logs() }

// clientArgs adds the engine's socket and data directory to a client
// command; --engine and --config-dir, when given, take it to TCP+mTLS.
func (e *engine) clientArgs(args []string) []string { return e.harness().ClientArgs(args...) }

// client runs `koecode client <args>` and returns its exit code and output.
func (e *engine) client(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return e.harness().Client(t, args...)
}

// clientJSON runs a client command with --json and decodes its output.
func clientJSON[T any](t *testing.T, e *engine, args ...string) T {
	t.Helper()
	code, out, errOut := e.client(t, append(args, "--json")...)
	var v T
	if code != 0 {
		t.Fatalf("client %v: code %d\n%s%s", args, code, out, errOut)
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("client %v: %v\n%s", args, err, out)
	}
	return v
}

// clientAsync runs a client command with --json in the background and
// decodes its output into a T.
func clientAsync[T any](t *testing.T, e *engine, args ...string) <-chan T {
	t.Helper()
	ch := make(chan T, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, e.koecode(), e.clientArgs(append(args, "--json"))...)
		cmd.Env = e.env()
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		var v T
		if err != nil || json.Unmarshal(out.Bytes(), &v) != nil {
			t.Errorf("client %v: %v\n%s%s", args, err, out.String(), errb.String())
		}
		ch <- v
	}()
	return ch
}

// await waits for a value from a background command.
func await[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(commandTimeout):
		t.Fatalf("%s did not end", what)
	}
	var zero T
	return zero
}

// sessionState is a session's state in the words of `client sessions`.
func sessionState(s koewire.Session) string {
	switch {
	case s.Status == koewire.SessionStatusStopped:
		return "stopped"
	case s.Status == koewire.SessionStatusStarting:
		return "starting"
	case s.Activity == koewire.SessionActivityWaitingPermission:
		return "waiting permission"
	case s.Activity == koewire.SessionActivityWorking:
		return "working"
	case s.Activity == koewire.SessionActivityIdle:
		return "ready"
	}
	return "running"
}

// waitState polls `client sessions --json` until the session's state is
// want (or starts with want and a space).
func (e *engine) waitState(t *testing.T, id, want string) {
	t.Helper()
	last := ""
	deadline := time.Now().Add(waitTimeout)
	for {
		code, out, _ := e.client(t, "sessions", "--json")
		var list []koewire.Session
		if code == 0 && json.Unmarshal([]byte(out), &list) == nil {
			for _, s := range list {
				if strings.EqualFold(s.ID, id) {
					last = sessionState(s)
					if last == want || strings.HasPrefix(last, want+" ") {
						return
					}
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s: state %q, waited for %q\n%s", id, last, want, e.logs())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// newSession creates the project (once) and a session in it, and waits
// until the session is ready.
func (e *engine) newSession(t *testing.T, name string) koewire.Session {
	t.Helper()
	if projects := clientJSON[[]koewire.Project](t, e, "projects"); len(projects) == 0 {
		clientJSON[koewire.Project](t, e, "project", "create", "Proyecto", e.cwd)
	}
	s := clientJSON[koewire.Session](t, e, "session", "create", "Proyecto", "--name", name)
	e.waitState(t, s.ID, "ready")
	return s
}

// proc is a long-running client process (attach, pair) with its stdin.
type proc struct{ *enginetest.Process }

// spawn starts `koecode <args>` with the engine's environment.
func (e *engine) spawn(t *testing.T, args ...string) *proc {
	t.Helper()
	cmd := exec.Command(e.koecode(), args...)
	cmd.Env = e.env()
	return &proc{enginetest.Start(t, strings.Join(args, " "), cmd, enginetest.Options{Stdin: true})}
}

// attach starts `koecode client attach <args>`.
func (e *engine) attach(t *testing.T, args ...string) *proc {
	t.Helper()
	return e.spawn(t, e.clientArgs(append([]string{"attach"}, args...))...)
}

// leave presses keys that end attach and checks that it ends with 0.
func (p *proc) leave(t *testing.T, keys string) {
	t.Helper()
	p.Keys(t, keys)
	if code := p.Wait(t); code != 0 {
		t.Fatalf("%s ended with %d\nstdout:\n%s\nstderr:\n%s", p.Name, code, p.Out.String(), p.Err.String())
	}
}

// event is one line of `attach --json`: a KoeWire frame.
type event struct {
	Type    string         `json:"type"`
	Seq     *uint64        `json:"seq"`
	Message map[string]any `json:"message"`
}

// object is m[key] when it is a JSON object.
func object(m map[string]any, key string) map[string]any {
	o, _ := m[key].(map[string]any)
	return o
}

// session is the id of the session the frame is about ("" when none):
// session.upsert carries the session, chat.upsert the item, the others
// session_id.
func (ev event) session() string {
	if s, ok := ev.Message["session_id"].(string); ok {
		return s
	}
	for _, key := range []string{"item", "session"} {
		o := object(ev.Message, key)
		if s, ok := o["session_id"].(string); ok {
			return s
		}
		if s, ok := o["id"].(string); ok && key == "session" {
			return s
		}
	}
	return ""
}

// changes are the changes of a session.patch (nil for other frames).
func (ev event) changes() map[string]any {
	if ev.Type != string(koewire.TypeSessionPatch) {
		return nil
	}
	return object(ev.Message, "changes")
}

// activity is the activity a session.patch moves the session to ("" when
// it does not change it).
func (ev event) activity() string {
	a, _ := ev.changes()["activity"].(string)
	return a
}

// turnStarted is a session.patch that starts a turn of sid.
func turnStarted(ev event, sid string) bool {
	return ev.session() == sid && ev.activity() == string(koewire.SessionActivityWorking)
}

// turnFinished is a session.patch that leaves sid idle: the turn ended.
func turnFinished(ev event, sid string) bool {
	return ev.session() == sid && ev.activity() == string(koewire.SessionActivityIdle)
}

// permissionAsked is a session.patch that opens a permission prompt in sid.
func permissionAsked(ev event, sid string) bool {
	return ev.session() == sid && object(ev.changes(), "pending_permission") != nil
}

// permissionAnswered is the chat.upsert of sid's permission item with its
// outcome.
func permissionAnswered(ev event, sid string) bool {
	if ev.Type != string(koewire.TypeChatUpsert) || ev.session() != sid {
		return false
	}
	_, ok := object(object(ev.Message, "item"), "permission")["outcome"].(string)
	return ok
}

// events are the JSON lines of attach --json so far, of the types given
// (all with none).
func (p *proc) events(t *testing.T, types ...string) []event {
	t.Helper()
	var out []event
	sc := bufio.NewScanner(strings.NewReader(p.Out.String()))
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		l := sc.Text()
		if l == "" {
			continue
		}
		var ev event
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			// The last line may still be on its way.
			continue
		}
		if len(types) == 0 || contains(types, ev.Type) {
			out = append(out, ev)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// waitEvent waits until attach --json printed an event that match accepts.
func (p *proc) waitEvent(t *testing.T, what string, match func(event) bool) event {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		for _, ev := range p.events(t) {
			if match(ev) {
				return ev
			}
		}
		if p.Ended() || time.Now().After(deadline) {
			t.Fatalf("%s: no %s:\nstdout:\n%s\nstderr:\n%s", p.Name, what, p.Out.String(), p.Err.String())
		}
		time.Sleep(25 * time.Millisecond)
	}
}

var (
	linkRE = regexp.MustCompile(`Link: (koecode://pair\S+)`)
	pinRE  = regexp.MustCompile(`PIN: (\d{6})`)
)

// openPairing runs `koecode pair` and returns the link and the PIN it
// shows; the process ends when a client pairs.
func (e *engine) openPairing(t *testing.T) (link, pin string, p *proc) {
	t.Helper()
	if e.tcpAddr == "" {
		t.Fatal("pairing needs the engine's TCP port: start it with startEngineTCP")
	}
	p = e.spawn(t, "pair", "--data-dir", e.data, "--socket", e.sock)
	testutil.Eventually(t, "the pairing link and PIN", waitTimeout, func() bool {
		s := p.Out.String()
		return linkRE.MatchString(s) && pinRE.MatchString(s) || p.Ended()
	})
	s := p.Out.String()
	if !linkRE.MatchString(s) || !pinRE.MatchString(s) {
		t.Fatalf("koecode pair:\n%s\n%s", s, p.Err.String())
	}
	return linkRE.FindStringSubmatch(s)[1], pinRE.FindStringSubmatch(s)[1], p
}

// timestampRE matches the times of the engine's output and log, whose
// fractions of a second could hold the PIN's six digits by chance.
var timestampRE = regexp.MustCompile(`\d{4}-\d{2}-\d{2}[T ][0-9:.]+(Z|[+-]\d{2}:?\d{2})?`)

// assertPINNotLogged fails if the engine's output or its engine.log holds
// pin as a number of its own (a pairing by PIN never writes it, nor sends
// it in a KoeWire message the engine logs).
func (e *engine) assertPINNotLogged(t *testing.T, pin string) {
	t.Helper()
	text := timestampRE.ReplaceAllString(e.logs(), "")
	if regexp.MustCompile(`(^|[^0-9A-Za-z.])` + pin + `([^0-9A-Za-z]|$)`).MatchString(text) {
		t.Errorf("the PIN %s is in the engine's output or log:\n%s", pin, text)
	}
}
