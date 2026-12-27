// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package doctor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

// fakeMachine is the machine the checks see: which commands the login
// shell finds, what each status command answers (per environment), the
// clock, the free space and the port.
type fakeMachine struct {
	mu sync.Mutex
	// found are the commands LookPath finds, by name.
	found map[string]bool
	// answers are what each command prints and its exit code, by its
	// command line ("claude auth status").
	answers map[string]answer
	// needsVar are the commands whose session needs a variable: without
	// it in their environment they answer «not logged in».
	needsVar map[string]string
	// loginEnv is what a login shell started with the service's
	// environment has.
	loginEnv []string
	ran      []string
}

type answer struct {
	out  string
	code int
	err  error
}

// TestMain removes the programs the tests build (fakecli) when they end.
func TestMain(m *testing.M) { testbin.Main(m) }

func (m *fakeMachine) config() Config {
	ref := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	return Config{
		ListenAddr: ":8765",
		DataDir:    "/data/koecode",
		EngineID:   "eng-1",
		User:       "koe",
		Environ:    []string{"HOME=/home/koe", "PATH=/usr/bin"},
		ServiceEnv: []string{"HOME=/home/koe", "PATH=/usr/bin"},
		LookPath: func(_ context.Context, name string, _ []string) string {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.found[name] {
				return "/usr/bin/" + name
			}
			return ""
		},
		Run: func(_ context.Context, env []string, exe string, args ...string) (string, int, error) {
			line := filepath.Base(exe) + " " + strings.Join(args, " ")
			m.mu.Lock()
			defer m.mu.Unlock()
			m.ran = append(m.ran, line)
			if v, ok := m.needsVar[line]; ok && len(varsSet(env, []string{v})) == 0 {
				return `{"loggedIn": false}`, 1, nil
			}
			a, ok := m.answers[line]
			if !ok {
				return "", -1, errors.New("not found: " + line)
			}
			return a.out, a.code, a.err
		},
		// Version is term.Version's answer to the same table: the line
		// «<name> --version», its stderr's first line in the error of a
		// failure.
		Version: func(_ context.Context, _ []string, exe string) (string, error) {
			line := filepath.Base(exe) + " --version"
			m.mu.Lock()
			defer m.mu.Unlock()
			m.ran = append(m.ran, line)
			a, ok := m.answers[line]
			switch {
			case !ok:
				return "", errors.New("not found: " + line)
			case a.err != nil:
				return "", a.err
			case a.code != 0:
				return "", fmt.Errorf("exit status %d: %s", a.code, strings.TrimSpace(a.out))
			}
			return a.out, nil
		},
		LoginEnv: func(context.Context, []string) ([]string, error) { return m.loginEnv, nil },
		Now:      func() time.Time { return ref.Add(30 * time.Second) },
		ReferenceTime: func(context.Context) (time.Time, error) {
			return ref, nil
		},
		FreeSpace: func(string) (uint64, error) { return 50 << 30, nil },
		Listen:    func(string, string) (net.Listener, error) { return fakeListener{}, nil },
		ProbeEngine: func(context.Context, string) (string, error) {
			return "", errors.New("not an engine")
		},
	}
}

// healthy is a machine with git and claude logged in.
func healthy() *fakeMachine {
	return &fakeMachine{
		found: map[string]bool{"git": true, "claude": true},
		answers: map[string]answer{
			"git --version":      {out: "git version 2.43.0\n"},
			"claude auth status": {out: `{"loggedIn": true, "authMethod": "claude.ai"}`},
		},
	}
}

type fakeListener struct{ net.Listener }

func (fakeListener) Close() error { return nil }

func byName(t *testing.T, results []Result, name string) Result {
	t.Helper()
	for _, r := range results {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no result %q in %+v", name, results)
	return Result{}
}

func TestHealthyMachine(t *testing.T) {
	results := Run(context.Background(), healthy().config())
	var names []string
	for _, r := range results {
		names = append(names, r.Name)
		want := OK
		if r.Name == "opencode" || r.Name == "codex" {
			want = Info // not installed, and claude is enough
		}
		if r.Status != want {
			t.Errorf("%s: status %d (%s), want %d", r.Name, r.Status, r.Detail, want)
		}
	}
	if want := []string{"user", "git", "claude", "opencode", "codex", "port", "clock", "disk"}; !slices.Equal(names, want) {
		t.Errorf("order %v, want %v", names, want)
	}
	if Failed(results) {
		t.Error("Failed on a healthy machine")
	}
}

// TestUser: root fails on Unix, and an elevated process on Windows, each
// with its own words; a normal user is ok.
func TestUser(t *testing.T) {
	for _, c := range []struct {
		windows, elevated bool
		status            Status
		detail, fix       string
	}{
		{false, false, OK, "not running as root (koe)", ""},
		{false, true, Fail, "running as root", "sudo"},
		{true, false, OK, "not elevated (koe)", ""},
		{true, true, OK, "elevated (koe)", ""},
	} {
		cfg := healthy().config()
		cfg.User, cfg.Windows, cfg.Elevated = "koe", c.windows, c.elevated
		r := checkUser(context.Background(), cfg)
		if r.Status != c.status || r.Detail != c.detail || !strings.Contains(r.Fix, c.fix) || c.windows && strings.Contains(r.Detail+r.Fix, "root") {
			t.Errorf("windows %v, elevated %v: %+v", c.windows, c.elevated, r)
		}
	}
}

func TestGit(t *testing.T) {
	m := healthy()
	r := checkGit(context.Background(), m.config())
	if r.Status != OK || !strings.Contains(r.Detail, "git version 2.43.0") || !strings.Contains(r.Detail, "/usr/bin/git") {
		t.Errorf("git: %+v", r)
	}

	m.found["git"] = false
	results := Run(context.Background(), m.config())
	if r := byName(t, results, "git"); r.Status != Fail || !strings.Contains(r.Detail, "not installed") || !strings.Contains(r.Fix, "install git") {
		t.Errorf("no git: %+v", r)
	}
	if !Failed(results) {
		t.Error("no git is not a failure")
	}

	// macOS without the command line tools: /usr/bin/git is a shim.
	m.found["git"] = true
	m.answers["git --version"] = answer{out: "xcode-select: note: No developer tools were found\n", code: 1}
	if r := checkGit(context.Background(), m.config()); r.Status != Fail || !strings.Contains(r.Detail, "No developer tools") {
		t.Errorf("git shim: %+v", r)
	}
}

func TestAgentsNoneInstalled(t *testing.T) {
	m := healthy()
	m.found["claude"] = false
	results := Run(context.Background(), m.config())
	for _, n := range []string{"claude", "opencode", "codex"} {
		if r := byName(t, results, n); r.Status != Info || r.Detail != "not installed" {
			t.Errorf("%s: %+v", n, r)
		}
	}
	if r := byName(t, results, "agents"); r.Status != Fail || !strings.Contains(r.Fix, "install at least one") {
		t.Errorf("agents: %+v", r)
	}
	if !Failed(results) {
		t.Error("no agent CLI is not a failure")
	}
}

func TestAgentsNoSession(t *testing.T) {
	m := healthy()
	m.found["codex"] = true
	m.answers["claude auth status"] = answer{out: `{"loggedIn": false, "authMethod": "none"}`, code: 1}
	m.answers["codex login status"] = answer{out: "Not logged in\n", code: 1}
	results := checkAgents(context.Background(), m.config())
	if r := byName(t, results, "claude"); r.Status != Fail || !strings.Contains(r.Fix, "claude auth login") {
		t.Errorf("claude: %+v", r)
	}
	if r := byName(t, results, "codex"); r.Status != Fail || !strings.Contains(r.Fix, "codex login") {
		t.Errorf("codex: %+v", r)
	}
	if !Failed(results) {
		t.Error("no session anywhere is not a failure")
	}

	// One CLI with its session is enough: the other is a warning.
	m.answers["codex login status"] = answer{out: "Logged in using ChatGPT\n"}
	results = checkAgents(context.Background(), m.config())
	if r := byName(t, results, "claude"); r.Status != Warn {
		t.Errorf("claude beside codex: %+v", r)
	}
	if r := byName(t, results, "codex"); r.Status != OK {
		t.Errorf("codex: %+v", r)
	}
	if Failed(results) {
		t.Error("a failure with codex logged in")
	}
}

func TestAgentUnknownSession(t *testing.T) {
	m := healthy()
	m.found["opencode"] = true
	m.answers["opencode auth list --standalone --format json"] = answer{out: "Error: database is locked\n", code: 1}
	results := checkAgents(context.Background(), m.config())
	if r := byName(t, results, "opencode"); r.Status != Warn || !strings.Contains(r.Detail, "database is locked") || !strings.Contains(r.Fix, "opencode auth list --standalone --format json") {
		t.Errorf("opencode: %+v", r)
	}
	// Only an unknown session: a warning, not a failure.
	m.found["claude"] = false
	if results := checkAgents(context.Background(), m.config()); Failed(results) {
		t.Errorf("an unknown session failed: %+v", results)
	}
	// A CLI that hangs is unknown too, within the bound.
	m.answers["opencode auth list --standalone --format json"] = answer{err: context.DeadlineExceeded}
	if r := byName(t, checkAgents(context.Background(), m.config()), "opencode"); r.Status != Warn {
		t.Errorf("hung opencode: %+v", r)
	}
}

func TestAgentSessionOnlyInTerminalVariable(t *testing.T) {
	m := healthy()
	m.answers["claude auth status"] = answer{out: `{"loggedIn": true, "authMethod": "oauth_token"}`}
	m.needsVar = map[string]string{"claude auth status": "CLAUDE_CODE_OAUTH_TOKEN"}
	cfg := m.config()
	cfg.Environ = append(cfg.Environ, "CLAUDE_CODE_OAUTH_TOKEN=tok")
	// The login shell does not export it: the service will not see it.
	m.loginEnv = []string{"HOME=/home/koe", "PATH=/usr/bin"}
	r := byName(t, checkAgents(context.Background(), cfg), "claude")
	if r.Status != Warn || !strings.Contains(r.Detail, "CLAUDE_CODE_OAUTH_TOKEN") || !strings.Contains(r.Fix, "profile") {
		t.Errorf("token only in the terminal: %+v", r)
	}

	// The profile exports it: the service's sessions see it.
	m.loginEnv = []string{"HOME=/home/koe", "CLAUDE_CODE_OAUTH_TOKEN=tok"}
	if r := byName(t, checkAgents(context.Background(), cfg), "claude"); r.Status != OK {
		t.Errorf("token in the profile: %+v", r)
	}

	// Stored credentials besides the variable: no warning.
	m.needsVar = nil
	m.loginEnv = []string{"HOME=/home/koe"}
	if r := byName(t, checkAgents(context.Background(), cfg), "claude"); r.Status != OK {
		t.Errorf("stored login and a variable: %+v", r)
	}
}

func TestParsers(t *testing.T) {
	for _, c := range []struct {
		name  string
		parse func(string, int) session
		out   string
		code  int
		want  session
	}{
		{"claude in", parseClaude, `{"loggedIn": true}`, 0, sessionYes},
		{"claude out", parseClaude, "{\n  \"loggedIn\": false\n}\n", 1, sessionNo},
		{"claude noise", parseClaude, "warning: x\n{\"loggedIn\": true}\n", 0, sessionYes},
		{"claude old", parseClaude, "error: unknown command 'auth'", 1, sessionUnknown},
		{"claude brace", parseClaude, "} {", 1, sessionUnknown},
		{"codex in", parseCodex, "Logged in using ChatGPT", 0, sessionYes},
		{"codex key", parseCodex, "API key configured - sk-***\n", 0, sessionYes},
		{"codex out", parseCodex, "Not logged in", 1, sessionNo},
		{"codex error", parseCodex, "boom", 2, sessionUnknown},
		// As OpenCode 2.5.1 prints them.
		{"opencode stored", parseOpenCode, `[{"id":"anthropic","name":"Anthropic","connections":[{"type":"credential","id":"cred_1","label":"API key","method":"key"}]}]`, 0, sessionYes},
		{"opencode none", parseOpenCode, "[]\n", 0, sessionNo},
		{"opencode env", parseOpenCode, `[{"id":"anthropic","name":"Anthropic","connections":[{"type":"env","name":"ANTHROPIC_API_KEY"}]}]`, 0, sessionYes},
		{"opencode no connection", parseOpenCode, `[{"id":"anthropic","name":"Anthropic","connections":[]}]`, 0, sessionNo},
		{"opencode garbage", parseOpenCode, "panic", 0, sessionUnknown},
		{"opencode failed", parseOpenCode, "[]", 1, sessionUnknown},
	} {
		if got := c.parse(c.out, c.code); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// inUse is the system's error for a listen on an address another listener
// holds (Winsock's own on Windows).
func inUse(t *testing.T) error {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, err = net.Listen("tcp", l.Addr().String())
	if err == nil {
		t.Fatalf("a second listener on %s", l.Addr())
	}
	return err
}

func TestPort(t *testing.T) {
	cfg := healthy().config()
	if r := checkPort(context.Background(), cfg); r.Status != OK || !strings.Contains(r.Detail, ":8765 free") {
		t.Errorf("free: %+v", r)
	}

	busy := inUse(t)
	cfg.Listen = func(string, string) (net.Listener, error) { return nil, busy }
	var probed string
	cfg.ProbeEngine = func(_ context.Context, addr string) (string, error) { probed = addr; return "eng-1", nil }
	if r := checkPort(context.Background(), cfg); r.Status != OK || !strings.Contains(r.Detail, "this engine") {
		t.Errorf("own engine: %+v", r)
	}
	if probed != "127.0.0.1:8765" {
		t.Errorf("probed %q", probed)
	}

	cfg.ProbeEngine = func(context.Context, string) (string, error) { return "eng-other", nil }
	if r := checkPort(context.Background(), cfg); r.Status != Fail || !strings.Contains(r.Fix, "--listen") {
		t.Errorf("another engine: %+v", r)
	}
	cfg.ProbeEngine = func(context.Context, string) (string, error) { return "", errors.New("not tls") }
	if r := checkPort(context.Background(), cfg); r.Status != Fail {
		t.Errorf("another process: %+v", r)
	}
	// No engine id yet: whatever holds the port is not this engine.
	cfg.EngineID = ""
	cfg.ProbeEngine = func(context.Context, string) (string, error) { return "", nil }
	if r := checkPort(context.Background(), cfg); r.Status != Fail {
		t.Errorf("no id: %+v", r)
	}

	cfg.Listen = func(string, string) (net.Listener, error) { return nil, os.NewSyscallError("bind", syscall.EACCES) }
	if r := checkPort(context.Background(), cfg); r.Status != Fail || !strings.Contains(r.Detail, "cannot listen") {
		t.Errorf("denied: %+v", r)
	}

	cfg.ListenAddr = "none"
	if r := checkPort(context.Background(), cfg); r.Status != Info {
		t.Errorf("none: %+v", r)
	}
}

func TestDialAddr(t *testing.T) {
	for in, want := range map[string]string{
		":8765":          "127.0.0.1:8765",
		"0.0.0.0:18765":  "127.0.0.1:18765",
		"[::]:8765":      "127.0.0.1:8765",
		"10.0.0.2:8765":  "10.0.0.2:8765",
		"localhost:9000": "localhost:9000",
	} {
		if got := dialAddr(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// TestPortRealListener: a port really taken is seen as taken, on every
// system: one this engine holds is fine (Windows says Winsock's address in
// use, which doctor took for any other failure).
func TestPortRealListener(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	cfg := healthy().config()
	cfg.ListenAddr = l.Addr().String()
	cfg.Listen = net.Listen
	cfg.ProbeEngine = func(context.Context, string) (string, error) { return "", errors.New("not tls") }
	if r := checkPort(context.Background(), cfg); r.Status != Fail || !strings.Contains(r.Detail, "taken by another process") {
		t.Errorf("taken port: %+v", r)
	}
	cfg.ProbeEngine = func(context.Context, string) (string, error) { return cfg.EngineID, nil }
	if r := checkPort(context.Background(), cfg); r.Status != OK || !strings.Contains(r.Detail, "this engine") {
		t.Errorf("port of this engine: %+v", r)
	}
}

// TestProbeEngine: the probe reads the engine id of an engine's
// certificate even when the server asks for a client certificate.
func TestProbeEngine(t *testing.T) {
	id, err := identity.New("probe")
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{id.TLSCertificate()},
		ClientAuth:   tls.RequireAnyClientCert,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _ = c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := ProbeEngine(ctx, l.Addr().String())
	if err != nil || got != id.EngineID() {
		t.Errorf("probe: %q, %v; want %q", got, err, id.EngineID())
	}

	plain, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	go func() {
		c, err := plain.Accept()
		if err == nil {
			_, _ = c.Write([]byte("SSH-2.0-OpenSSH\r\n"))
			c.Close()
		}
	}()
	if got, err := ProbeEngine(ctx, plain.Addr().String()); err == nil || got != "" {
		t.Errorf("not tls: %q, %v", got, err)
	}
}

func TestClock(t *testing.T) {
	cfg := healthy().config()
	if r := checkClock(context.Background(), cfg); r.Status != OK || !strings.Contains(r.Detail, "30s") {
		t.Errorf("30 s: %+v", r)
	}
	ref := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
	for _, off := range []time.Duration{6 * time.Minute, -6 * time.Minute} {
		cfg.Now = func() time.Time { return ref.Add(off) }
		if r := checkClock(context.Background(), cfg); r.Status != Fail || !strings.Contains(r.Detail, "6m0s") || r.Fix == "" {
			t.Errorf("%v: %+v", off, r)
		}
	}
	cfg.ReferenceTime = func(context.Context) (time.Time, error) {
		return time.Time{}, errors.New("dial tcp: lookup get.koecode.ai: no such host")
	}
	if r := checkClock(context.Background(), cfg); r.Status != Warn || !strings.Contains(r.Detail, "no such host") {
		t.Errorf("no network: %+v", r)
	}
	cfg.ReferenceTime = func(context.Context) (time.Time, error) {
		return time.Time{}, &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired}}
	}
	if r := checkClock(context.Background(), cfg); r.Status != Fail || !strings.Contains(r.Detail, "clock looks wrong") {
		t.Errorf("certificate not valid now: %+v", r)
	}
}

// TestClockBounded: a reference that never answers ends within the
// clock's bound as a warning.
func TestClockBounded(t *testing.T) {
	cfg := healthy().config()
	cfg.ReferenceTime = func(ctx context.Context) (time.Time, error) { <-ctx.Done(); return time.Time{}, ctx.Err() }
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if r := checkClock(ctx, cfg); r.Status != Warn {
		t.Errorf("hung reference: %+v", r)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestHTTPDate(t *testing.T) {
	when := time.Date(2026, 11, 13, 9, 30, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("method %s", r.Method)
		}
		w.Header().Set("Date", when.Format(http.TimeFormat))
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()
	got, err := HTTPDate(context.Background(), srv.URL)
	if err != nil || !got.Equal(when) {
		t.Errorf("date %v, %v", got, err)
	}
	srv.Close()
	if _, err := HTTPDate(context.Background(), srv.URL); err == nil {
		t.Error("no error with the server down")
	}
}

func TestDisk(t *testing.T) {
	cfg := healthy().config()
	for _, c := range []struct {
		free uint64
		want Status
		text string
	}{
		{5 << 30, OK, "5.0 GiB free"},
		{1 << 30, OK, "1.0 GiB free"},
		{(1 << 30) - 1, Warn, "only 1023 MiB"},
		{200 << 20, Warn, "only 200 MiB"},
		{(200 << 20) - 1, Fail, "only 199 MiB"},
	} {
		cfg.FreeSpace = func(string) (uint64, error) { return c.free, nil }
		if r := checkDisk(context.Background(), cfg); r.Status != c.want || !strings.Contains(r.Detail, c.text) {
			t.Errorf("%d: %+v", c.free, r)
		}
	}
	cfg.FreeSpace = func(string) (uint64, error) { return 0, errors.New("statfs: permission denied") }
	if r := checkDisk(context.Background(), cfg); r.Status != Warn {
		t.Errorf("unmeasurable: %+v", r)
	}
}

// TestDiskMeasuresExistingParent: before the first serve the data folder
// does not exist; its nearest parent is measured, for real.
func TestDiskMeasuresExistingParent(t *testing.T) {
	base := t.TempDir()
	cfg := healthy().config()
	cfg.DataDir = filepath.Join(base, "not", "yet")
	var measured string
	cfg.FreeSpace = func(p string) (uint64, error) { measured = p; return 10 << 30, nil }
	if r := checkDisk(context.Background(), cfg); r.Status != OK || measured != base {
		t.Errorf("measured %q, want %q: %+v", measured, base, r)
	}
	if got := WithSystem(Config{}).FreeSpace; got == nil {
		t.Fatal("no FreeSpace")
	} else if n, err := got(base); err != nil || n == 0 {
		t.Errorf("real free space: %d, %v", n, err)
	}
}

// TestRunBounded: checks that would hang end with the caller's context.
func TestRunBounded(t *testing.T) {
	cfg := healthy().config()
	cfg.LookPath = func(ctx context.Context, _ string, _ []string) string { <-ctx.Done(); return "" }
	cfg.ReferenceTime = func(ctx context.Context) (time.Time, error) { <-ctx.Done(); return time.Time{}, ctx.Err() }
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	results := Run(ctx, cfg)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	if !Failed(results) {
		t.Error("nothing found is not a failure")
	}
}

func TestRunCommand(t *testing.T) {
	dir := t.TempDir()
	exe := fakecli.Write(t, filepath.Join(dir, "cli"), fakecli.Spec{Stdout: "out\n", Stderr: "err\n", Exit: 3})
	out, code, err := RunCommand(context.Background(), nil, exe)
	if err != nil || code != 3 || !strings.Contains(out, "out") || !strings.Contains(out, "err") {
		t.Errorf("exit 3: %q %d %v", out, code, err)
	}
	envFile := filepath.Join(dir, "env")
	exe = fakecli.Write(t, filepath.Join(dir, "envcli"), fakecli.Spec{Env: envFile})
	if _, code, err := RunCommand(context.Background(), []string{"K=v"}, exe); err != nil || code != 0 {
		t.Errorf("env: %d %v", code, err)
	} else if env, _ := os.ReadFile(envFile); !slices.Contains(strings.Split(strings.TrimSpace(string(env)), "\n"), "K=v") {
		t.Errorf("env: %q", env)
	}
	exe = fakecli.Write(t, filepath.Join(dir, "slow"), fakecli.Spec{SleepMS: 10_000})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, _, err := RunCommand(ctx, nil, exe); err == nil {
		t.Error("no error for a command past its bound")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	if _, _, err := RunCommand(context.Background(), nil, "/nonexistent/cli"); err == nil {
		t.Error("no error for a missing command")
	}
}

// On Windows doctor tells whether paths past 260 characters work, after
// git, and how to turn them on: a warning, never a failure. Git's fix is
// Git for Windows there. Elsewhere there is no such line.
func TestLongPathsOnWindows(t *testing.T) {
	cfg := healthy().config()
	cfg.Windows = true
	cfg.LongPaths = func() (bool, error) { return true, nil }
	results := Run(context.Background(), cfg)
	var names []string
	for _, r := range results {
		names = append(names, r.Name)
	}
	if want := []string{"user", "git", "long paths", "claude", "opencode", "codex", "port", "clock", "disk"}; !slices.Equal(names, want) {
		t.Errorf("order %v, want %v", names, want)
	}
	if r := byName(t, results, "long paths"); r.Status != OK || !strings.Contains(r.Detail, "core.longpaths") {
		t.Errorf("on: %+v", r)
	}

	cfg.LongPaths = func() (bool, error) { return false, nil }
	results = Run(context.Background(), cfg)
	if r := byName(t, results, "long paths"); r.Status != Warn || !strings.Contains(r.Fix, "LongPathsEnabled") {
		t.Errorf("off: %+v", r)
	}
	if Failed(results) {
		t.Error("long paths off is a failure")
	}
	cfg.LongPaths = func() (bool, error) { return false, errors.New("access denied") }
	if r := byName(t, Run(context.Background(), cfg), "long paths"); r.Status != Warn || !strings.Contains(r.Detail, "access denied") {
		t.Errorf("unreadable: %+v", r)
	}

	m := healthy()
	m.found["git"] = false
	gitCfg := m.config()
	gitCfg.Windows = true
	if r := checkGit(context.Background(), gitCfg); r.Status != Fail || !strings.Contains(r.Fix, "Git for Windows") {
		t.Errorf("no git on Windows: %+v", r)
	}
}
