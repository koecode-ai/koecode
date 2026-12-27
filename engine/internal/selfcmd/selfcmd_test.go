// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/selfexe"
	"koecode.ai/engine/internal/term"
)

// TestMain serves the engine's commands, as testbin.Main does (which this
// package's own tests cannot import): a test may run this binary as
// `<test binary> attach-agent …`.
func TestMain(m *testing.M) {
	Serve(os.Args[1:])
	os.Exit(m.Run())
}

// unix skips a test of what runs through a POSIX shell, the agent's on
// Unix: on Windows it may be PowerShell (post_windows_test.go).
func unix(t *testing.T) {
	t.Helper()
	if !term.QuotesAnyWord {
		t.Skip("the agent's shell is not a POSIX one on " + runtime.GOOS)
	}
}

// sink is a hook server that records the bodies it gets.
func sink(t *testing.T) (url string, got chan string) {
	t.Helper()
	got = make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			b = []byte("bad request: " + r.Method)
		}
		got <- string(b)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/hook/x/status", got
}

func received(t *testing.T, got chan string) string {
	t.Helper()
	select {
	case b := <-got:
		return b
	case <-time.After(5 * time.Second):
		t.Fatal("nothing reached the hook server")
	}
	return ""
}

// deadURL is a loopback address where nothing listens.
func deadURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return "http://" + addr + "/hook/x"
}

func run(c func([]string, Stdio) int, args []string, in string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = c(args, Stdio{In: strings.NewReader(in), Out: &o, Err: &e})
	return code, o.String(), e.String()
}

const data = `{"session_id":"conv-1","rate_limits":{"five_hour":{"used_percentage":12}},"q":"it's \"$(x)\""}`

// The status line's data reaches the engine byte for byte, and the user's
// line runs with the same data through the agent's shell: what it prints
// and its exit code are the status line's.
func TestStatusLinePostsAndRunsTheUsers(t *testing.T) {
	unix(t)
	url, got := sink(t)
	user := `read -r line; printf 'user: %s\n' "$(printf '%s' "$line" | grep -c five_hour)"; exit 3`
	code, out, errOut := run(runStatusLine, []string{"--url", url, "--then", user}, data)
	if code != 3 || out != "user: 1\n" {
		t.Fatalf("code %d, output %q (stderr %q)", code, out, errOut)
	}
	if b := received(t, got); b != data {
		t.Fatalf("the engine got %q", b)
	}
	// Without the user's, nothing is printed.
	code, out, _ = run(runStatusLine, []string{"--url", url}, data)
	if code != 0 || out != "" {
		t.Fatalf("code %d, output %q", code, out)
	}
	received(t, got)
}

// An engine that is not there costs neither the status line nor the hook
// anything but its time limit: the user's line still prints, and the
// hook ends with 0.
func TestNoEngineFailsNothing(t *testing.T) {
	unix(t)
	dead := deadURL(t)
	start := time.Now()
	code, out, _ := run(runStatusLine, []string{"--url", dead, "--then", "echo mine"}, data)
	if code != 0 || out != "mine\n" {
		t.Fatalf("status line: code %d, output %q", code, out)
	}
	if code, out, _ := run(runHook, []string{"--url", dead}, data); code != 0 || out != "" {
		t.Fatalf("hook: code %d, output %q", code, out)
	}
	if d := time.Since(start); d > HookTimeout {
		t.Fatalf("took %v", d)
	}
}

// A command hook POSTs what it reads, prints nothing and ends with 0.
func TestHookPosts(t *testing.T) {
	url, got := sink(t)
	if code, out, _ := run(runHook, []string{"--url", url}, data); code != 0 || out != "" {
		t.Fatalf("code %d, output %q", code, out)
	}
	if b := received(t, got); b != data {
		t.Fatalf("the engine got %q", b)
	}
}

// Arguments that are not the command's are refused with 2.
func TestBadArguments(t *testing.T) {
	for name, c := range map[string]func([]string, Stdio) int{"statusline": runStatusLine, "hook": runHook, "attach": runAttach} {
		for _, args := range [][]string{nil, {"--url"}, {"--nope", "x"}, {"--url", "http://x", "extra"}} {
			if code, _, _ := run(c, args, ""); code != 2 {
				t.Errorf("%s %q: code %d", name, args, code)
			}
		}
	}
	if code, _, _ := run(runAttach, []string{"--agent", "X"}, ""); code != 2 {
		t.Errorf("attach without a TUI: code %d", code)
	}
}

// The commands' command lines run this binary with each word as given,
// through the agent's shell: a URL and a user's line with quotes, a
// dollar and spaces come back untouched.
func TestCommandLines(t *testing.T) {
	unix(t)
	url := "http://127.0.0.1:1/hook/it's $(x)"
	line, err := StatusLineCommand(url, `echo "a b" | tr a c`)
	if err != nil {
		t.Fatal(err)
	}
	self, _ := Path()
	want := []string{self, statusLineName, "--url", url, "--then", `echo "a b" | tr a c`}
	if got := shellWords(t, line); !equal(got, want) {
		t.Fatalf("statusLine %q, want %q", got, want)
	}
	// An empty or blank user's line is none.
	line, _ = StatusLineCommand(url, "  ")
	if got := shellWords(t, line); !equal(got, want[:4]) {
		t.Fatalf("statusLine %q", got)
	}
	line, _ = HookCommand(url)
	if got := shellWords(t, line); !equal(got, []string{self, hookName, "--url", url}) {
		t.Fatalf("hook %q", got)
	}
}

// shellWords is how the agent's shell splits line into words: they are
// the arguments of a function, so that the shell does not run the line.
func shellWords(t *testing.T, line string) []string {
	t.Helper()
	spec := term.CommandLine(`words() { for w in "$@"; do printf '%s\0' "$w"; done; }; words ` + line)
	out, err := exec.Command(spec.Path, spec.Args...).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

func equal(a, b []string) bool { return slices.Equal(a, b) }

// Path names a test binary only when it serves the engine's commands.
func TestPathOnlyWhenServed(t *testing.T) {
	was := selfexe.SetServed(false)
	t.Cleanup(func() { selfexe.SetServed(was) })
	if _, err := Path(); !errors.Is(err, ErrNotServed) {
		t.Fatalf("path of a test binary that serves nothing: %v", err)
	}
	if _, err := StatusLineCommand("http://x", ""); !errors.Is(err, ErrNotServed) {
		t.Fatalf("status line: %v", err)
	}
	if _, err := AttachSpec("X", []string{"x"}, "", nil); !errors.Is(err, ErrNotServed) {
		t.Fatalf("attach: %v", err)
	}
	selfexe.SetServed(true)
	p, err := Path()
	if err != nil || !filepath.IsAbs(p) {
		t.Fatalf("path %q: %v", p, err)
	}
}

// The agent terminal runs the TUI with its arguments as given, ends with
// it when it exits without error, and runs it once more when it falls:
// after a second fall it says so and swallows what is typed until its
// input ends.
func TestAttach(t *testing.T) {
	unix(t)
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	// The TUI double: it records its arguments, and falls the first
	// $FALLS times.
	tui := filepath.Join(dir, "tui")
	script := `#!/bin/sh
printf '%s|' "$@" >> "` + count + `"; echo >> "` + count + `"
n=$(wc -l < "` + count + `")
echo "tui run $n"
[ "$n" -le "${FALLS:-0}" ] && exit 4
exit 0
`
	if err := os.WriteFile(tui, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		falls int
		runs  int
		gave  bool
	}{{0, 1, false}, {1, 2, false}, {2, 2, true}} {
		_ = os.Remove(count)
		t.Setenv("FALLS", string(rune('0'+tc.falls)))
		code, out, errOut := run(runAttach, []string{"--agent", "Codex", "--", tui, "it's", "$(x)", "--", "a b"}, "typed\n")
		if code != 0 {
			t.Fatalf("falls %d: code %d (%s)", tc.falls, code, errOut)
		}
		raw, _ := os.ReadFile(count)
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) != tc.runs || lines[0] != "it's|$(x)|--|a b|" {
			t.Fatalf("falls %d: runs %q", tc.falls, lines)
		}
		if gave := strings.Contains(out, "\r\n"+AttachFailed("Codex")+"\r\n"); gave != tc.gave {
			t.Fatalf("falls %d: output %q", tc.falls, out)
		}
	}
}

// AttachSpec runs this binary's attach-agent, which runs the TUI.
func TestAttachSpec(t *testing.T) {
	self, _ := Path()
	spec, err := AttachSpec("OpenCode", []string{self, "attach", "http://127.0.0.1:1"}, "/p", []string{"A=1"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{attachName, "--agent", "OpenCode", "--", self, "attach", "http://127.0.0.1:1"}
	if spec.Path != self || !equal(spec.Args, want) || spec.Dir != "/p" || !equal(spec.Env, []string{"A=1"}) {
		t.Fatalf("spec %+v", spec)
	}
	for _, bad := range [][]string{nil, {""}} {
		if _, err := AttachSpec("OpenCode", bad, "", nil); err == nil {
			t.Errorf("TUI %q accepted", bad)
		}
	}
	if _, err := AttachSpec("", []string{"/bin/tui"}, "", nil); err == nil {
		t.Error("no agent accepted")
	}
}

func TestHookReply(t *testing.T) {
	for _, status := range []int{200, 400} {
		const reply = `{"decision":"deny"}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); io.WriteString(w, reply) }))
		defer srv.Close()
		for _, echo := range []bool{false, true} {
			args := []string{"--url", srv.URL}
			want := ""
			if echo {
				args = append(args, "--reply")
				if status == 200 {
					want = reply
				}
			}
			if code, out, _ := run(runHook, args, data); code != 0 || out != want {
				t.Fatalf("status %d reply %v: code %d, output %q", status, echo, code, out)
			}
		}
	}
}
