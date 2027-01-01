// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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

	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/fakeqwen/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

func TestMain(m *testing.M) { testbin.Main(m) }

// replayWait bounds a whole replay.
const replayWait = 20 * time.Second

// run is fakeqwen started as the engine starts the CLI, for a test that
// plays the recorder's side: the hooks posted to a server of the test,
// the dual output read from the FIFO the engine makes, the input file
// written by the test, the terminal two pipes.
type run struct {
	t      *testing.T
	cmd    *exec.Cmd
	keys   io.WriteCloser
	input  *os.File
	log    string
	stderr bytes.Buffer
	exited chan struct{}
	// streamed is closed once the dual output was read to its end.
	streamed chan struct{}

	mu sync.Mutex
	// hooks are the events posted, stream the dual output's lines,
	// reports what the PTY got.
	hooks   []string
	stream  [][]byte
	ended   bool
	reports []string
	// out is all the fake wrote to its stdout.
	out []byte
	// requests are the control_requests' ids, in order.
	requests []string
}

// start runs fakeqwen replaying recording name with args, its
// placeholders filled in for this run; env is added.
func start(t *testing.T, name string, args []string, env ...string) *run {
	t.Helper()
	dir := t.TempDir()
	files, project := filepath.Join(dir, "files"), filepath.Join(dir, "project")
	for _, d := range []string{files, project} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r := &run{t: t, log: filepath.Join(dir, "fake.log"), exited: make(chan struct{}), streamed: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Event string `json:"hook_event_name"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		r.mu.Lock()
		r.hooks = append(r.hooks, body.Event)
		r.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	defaults := map[string]any{}
	for _, ev := range hookNames() {
		defaults[ev] = []any{map[string]any{"hooks": []any{map[string]any{"type": "http", "url": srv.URL, "timeout": 5}}}}
	}
	b, _ := json.Marshal(map[string]any{"hooks": defaults})
	defaultsPath := filepath.Join(files, "system-defaults.json")
	if err := os.WriteFile(defaultsPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	rep := strings.NewReplacer(recordings.Files, files, recordings.Session, "11111111-2222-4333-8444-555555555555", recordings.KoeCodeMCP, "/bin/koecode-mcp")
	var argv []string
	for _, a := range args {
		argv = append(argv, rep.Replace(a))
	}
	var stream *tuihooks.StreamPipe
	if i := slices.Index(argv, "--json-file"); i >= 0 {
		var err error
		if stream, err = tuihooks.OpenStreamPipe(argv[i+1]); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = stream.Close() })
		// The fake is told the stream as the engine tells it: the pipe's
		// name (on Windows not the path).
		argv[i+1] = stream.Path()
	}
	if i := slices.Index(argv, "--input-file"); i >= 0 {
		f, err := os.OpenFile(argv[i+1], os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		r.input = f
	}
	r.cmd = exec.Command(script.Build(t), argv...)
	r.cmd.Dir = project
	r.cmd.Env = append(os.Environ(), append([]string{
		script.EnvRecording + "=" + name,
		script.EnvInputPoll + "=10ms",
		script.EnvLog + "=" + r.log,
		"QWEN_CODE_SYSTEM_DEFAULTS_PATH=" + defaultsPath,
	}, env...)...)
	r.cmd.Stderr = &r.stderr
	r.keys, _ = r.cmd.StdinPipe()
	stdout, _ := r.cmd.StdoutPipe()
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = r.cmd.Process.Kill()
		<-r.exited
	})
	go r.readReports(stdout)
	if stream != nil {
		go r.readStream(stream)
	}
	return r
}

// hookNames are every event a recording holds.
func hookNames() []string {
	var out []string
	for _, n := range recordings.Names() {
		rec, _ := recordings.Load(n)
		for _, l := range rec.Hooks("") {
			if !slices.Contains(out, l.Hook) {
				out = append(out, l.Hook)
			}
		}
	}
	return out
}

func (r *run) readReports(out io.Reader) {
	defer close(r.exited)
	b, _ := io.ReadAll(out)
	_ = r.cmd.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out = b
	for _, s := range strings.Split(string(b), "\x1b]7501;")[1:] {
		r.reports = append(r.reports, strings.SplitN(s, "\x1b\\", 2)[0])
	}
}

func (r *run) readStream(p *tuihooks.StreamPipe) {
	defer close(r.streamed)
	sc := bufio.NewScanner(p)
	sc.Buffer(nil, 1<<24)
	for sc.Scan() {
		line := slices.Clone(sc.Bytes())
		var m struct {
			Type      string `json:"type"`
			Subtype   string `json:"subtype"`
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal(line, &m)
		r.mu.Lock()
		r.stream = append(r.stream, line)
		if m.Type == "control_request" {
			r.requests = append(r.requests, m.RequestID)
		}
		if m.Subtype == "session_end" {
			r.ended = true
		}
		r.mu.Unlock()
	}
}

// logged reports whether the fake's log holds s.
func (r *run) logged(s string) bool {
	b, _ := os.ReadFile(r.log)
	return bytes.Contains(b, []byte(s))
}

// wait is the fake's exit code once it ended.
func (r *run) wait() int {
	r.t.Helper()
	select {
	case <-r.exited:
	case <-time.After(replayWait):
		r.t.Fatalf("the fake did not end; log:\n%s", r.logText())
	}
	return r.cmd.ProcessState.ExitCode()
}

func (r *run) logText() string { b, _ := os.ReadFile(r.log); return string(b) }

// play does the recorder's part of seg: each input line appended to the
// input file (a request's id the one the fake gave), each key typed.
func (r *run) play(seg *segment) {
	r.t.Helper()
	var recorded []string
	for i, l := range seg.lines {
		switch l.Kind {
		case recordings.KindStream:
			var m struct {
				Type      string `json:"type"`
				RequestID string `json:"request_id"`
			}
			if json.Unmarshal(l.Data, &m) == nil && m.Type == "control_request" {
				recorded = append(recorded, m.RequestID)
			}
		case recordings.KindInput:
			data := string(l.Data)
			var in inputLine
			_ = json.Unmarshal(l.Data, &in)
			if in.RequestID != "" {
				// A late answer must follow the terminal's control_response,
				// even when the file reader runs before the key reader.
				r.waitStreamed(seg, i)
				k := slices.Index(recorded, in.RequestID)
				var id string
				testutil.Eventually(r.t, "the request of input line "+fmt.Sprint(i), replayWait, func() bool {
					r.mu.Lock()
					defer r.mu.Unlock()
					if k < len(r.requests) {
						id = r.requests[k]
						return true
					}
					return false
				})
				data = strings.ReplaceAll(data, in.RequestID, id)
			}
			if _, err := r.input.WriteString(data + "\n"); err != nil {
				r.t.Fatal(err)
			}
		case recordings.KindKeys:
			// A key comes once the CLI showed what it answers.
			r.waitStreamed(seg, i)
			if _, err := r.keys.Write([]byte(l.Keys)); err != nil {
				r.t.Fatal(err)
			}
		}
	}
}

// waitStreamed waits until the fake wrote every dual output line the
// segment holds before line i (a late answer's error too).
func (r *run) waitStreamed(seg *segment, i int) {
	n := 0
	for _, l := range seg.lines[:i] {
		if l.Kind == recordings.KindStream {
			n++
		}
	}
	testutil.Eventually(r.t, "the dual output before the next input", replayWait, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return len(r.stream) >= n
	})
}

// TestReplayTUI: every start in the terminal of every recording replays
// to its end, driven as the recorder drove the CLI: the fake posts each
// hook in its order, writes each dual output line (a late answer gets the
// CLI's error) and reports each state on its terminal, and exits as the
// CLI did once the recorder's /quit is typed.
func TestReplayTUI(t *testing.T) {
	for _, name := range recordings.Names() {
		rec, err := recordings.Load(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, seg := range segments(rec) {
			if seg.launch.Transport != recordings.TransportTUI {
				continue
			}
			resume := slices.Contains(seg.launch.Args, "--resume")
			t.Run(fmt.Sprintf("%s/resume=%v", name, resume), func(t *testing.T) {
				t.Parallel()
				r := start(t, name, seg.launch.Args)
				r.play(&seg)
				if code := r.wait(); code != 0 {
					t.Fatalf("exit %d: %s\nlog:\n%s", code, r.stderr.String(), r.logText())
				}
				// The fake wrote the dual output and exited: what it wrote
				// last may still be in the pipe.
				select {
				case <-r.streamed:
				case <-time.After(replayWait):
					t.Fatal("the dual output was not read to its end")
				}
				var hooks, reports []string
				streamed := 0
				for _, l := range seg.lines {
					switch l.Kind {
					case recordings.KindHook:
						hooks = append(hooks, l.Hook)
					case recordings.KindReport:
						reports = append(reports, l.Report)
					case recordings.KindStream:
						streamed++
					}
				}
				r.mu.Lock()
				defer r.mu.Unlock()
				if !slices.Equal(r.hooks, hooks) {
					t.Errorf("hooks %q, recorded %q", r.hooks, hooks)
				}
				if !slices.Equal(r.reports, reports) {
					t.Errorf("reports %q, recorded %q", r.reports, reports)
				}
				if len(r.stream) != streamed || !r.ended {
					t.Errorf("%d dual output lines (session_end %v), recorded %d", len(r.stream), r.ended, streamed)
				}
				if bytes.Contains(bytes.Join(r.stream, nil), []byte("{{")) {
					t.Errorf("a placeholder left in the dual output")
				}
			})
		}
	}
}

// TestReplayNoReports: with $FAKEQWEN_NO_REPORTS the fake writes no OSC
// report to its terminal, and its hooks and dual output are the
// recording's, as without it.
func TestReplayNoReports(t *testing.T) {
	rec := load(t, "permission")
	seg := pick(segments(rec), recordings.TransportTUI, false)
	r := start(t, "permission", seg.launch.Args, script.EnvNoReports+"=1")
	r.play(seg)
	if code := r.wait(); code != 0 {
		t.Fatalf("exit %d: %s\nlog:\n%s", code, r.stderr.String(), r.logText())
	}
	select {
	case <-r.streamed:
	case <-time.After(replayWait):
		t.Fatal("the dual output was not read to its end")
	}
	var hooks []string
	streamed, reports := 0, 0
	for _, l := range seg.lines {
		switch l.Kind {
		case recordings.KindHook:
			hooks = append(hooks, l.Hook)
		case recordings.KindStream:
			streamed++
		case recordings.KindReport:
			reports++
		}
	}
	if reports == 0 {
		t.Fatal("the recording has no report to leave out")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.reports) != 0 || bytes.Contains(r.out, []byte("\x1b]7501;")) {
		t.Errorf("reports %q written", r.reports)
	}
	if !slices.Equal(r.hooks, hooks) {
		t.Errorf("hooks %q, recorded %q", r.hooks, hooks)
	}
	if len(r.stream) != streamed || !r.ended {
		t.Errorf("%d dual output lines (session_end %v), recorded %d", len(r.stream), r.ended, streamed)
	}
}

// An input line the engine never writes fails the replay once the CLI is
// stopped, and says which.
func TestReplayInputNeverComes(t *testing.T) {
	seg := pick(segments(load(t, "text")), recordings.TransportTUI, false)
	r := start(t, "text", seg.launch.Args)
	testutil.Eventually(t, "SessionStart", replayWait, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return slices.Contains(r.hooks, "SessionStart")
	})
	stop(r)
	if code := r.wait(); code != errReplay {
		t.Fatalf("exit %d, want %d", code, errReplay)
	}
	if !strings.Contains(r.stderr.String(), "input line") || !strings.Contains(r.stderr.String(), "had not come") {
		t.Errorf("stderr %q", r.stderr.String())
	}
}

// An input line other than the recording's fails the replay.
func TestReplayInputDiffers(t *testing.T) {
	seg := pick(segments(load(t, "text")), recordings.TransportTUI, false)
	r := start(t, "text", seg.launch.Args)
	_, _ = r.input.WriteString(`{"type":"submit","text":"something else"}` + "\n")
	if code := r.wait(); code != errReplay {
		t.Fatalf("exit %d, want %d", code, errReplay)
	}
	if !strings.Contains(r.stderr.String(), "something else") {
		t.Errorf("stderr %q", r.stderr.String())
	}
}

// A launch whose arguments the recording could not have played is
// refused: an option the CLI does not know as the CLI refuses it, the
// others before anything is played.
func TestReplayRefusesLaunch(t *testing.T) {
	text := pick(segments(load(t, "text")), recordings.TransportTUI, false).launch.Args
	mcp := pick(segments(load(t, "mcp")), recordings.TransportTUI, false).launch.Args
	question := pick(segments(load(t, "question")), recordings.TransportTUI, false).launch.Args
	replace := func(args []string, from, to string) []string {
		out := slices.Clone(args)
		out[slices.Index(out, from)] = to
		return out
	}
	for _, c := range []struct {
		name, rec string
		args      []string
		code      int
		says      string
	}{
		{"unknown option", "text", append(slices.Clone(text), "--no-such-option"), errUsage, "unknown argument: --no-such-option"},
		{"a prompt in argv", "text", append(slices.Clone(text), "hello"), errUsage, "unknown argument: hello"},
		{"resumed, recorded new", "text", replace(text, "--session-id", "--resume"), errSetup, "has no start"},
		{"other approval mode", "text", replace(text, "default", "yolo"), errSetup, "--approval-mode"},
		{"no input file", "text", slices.Delete(slices.Clone(text), 2, 4), errSetup, "--input-file"},
		{"asked tool allowed", "mcp", append(slices.Clone(mcp), "--allowed-tools", "mcp__koecode__list_tasks"), errSetup, "allowed, which the recording asks for"},
		{"asked tool excluded", "question", append(slices.Clone(question), "--exclude-tools", "ask_user_question"), errSetup, "excluded, which the recording asks for"},
		{"no MCP server", "mcp", slices.Delete(slices.Clone(mcp), slices.Index(mcp, "--mcp-config"), slices.Index(mcp, "--mcp-config")+2), errSetup, "no koecode MCP server"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := start(t, c.rec, c.args)
			if code := r.wait(); code != c.code {
				t.Fatalf("exit %d, want %d: %s", code, c.code, r.stderr.String())
			}
			if !strings.Contains(r.stderr.String(), c.says) {
				t.Errorf("stderr %q, want %q", r.stderr.String(), c.says)
			}
			if len(r.hooks) > 0 {
				t.Errorf("hooks posted: %q", r.hooks)
			}
		})
	}
	// What the engine adds (the prompt, the model, its tools) is taken.
	r := start(t, "mcp_allowed", append(slices.Clone(pick(segments(load(t, "mcp_allowed")), recordings.TransportTUI, false).launch.Args),
		"mcp__koecode__list_processes", "--model", "m", "--append-system-prompt", "KoeCode"))
	testutil.Eventually(t, "SessionStart", replayWait, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return slices.Contains(r.hooks, "SessionStart")
	})
}

// With script.EnvDropStream, the dual output ends with no session_end at
// the recording's rest while the CLI goes on running.
func TestReplayDropStream(t *testing.T) {
	rec := load(t, "text")
	seg := pick(segments(rec), recordings.TransportTUI, false)
	r := start(t, "text", seg.launch.Args, script.EnvDropStream+"=1")
	var played []recordings.Line
	for _, l := range seg.lines {
		if l.Kind == recordings.KindKeys {
			break
		}
		played = append(played, l)
	}
	r.play(&segment{launch: seg.launch, lines: played})
	testutil.Eventually(t, "the dual output dropped", replayWait, func() bool { return r.logged("dual output dropped") })
	select {
	case <-r.exited:
		t.Fatal("the fake ended")
	case <-time.After(200 * time.Millisecond):
	}
	stop(r)
	if code := r.wait(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended {
		t.Error("session_end written")
	}
	if !slices.Contains(r.hooks, "SessionEnd") {
		t.Errorf("hooks %q: no SessionEnd once stopped", r.hooks)
	}
}

// `qwen --version` prints the recording's version.
func TestVersion(t *testing.T) {
	out, err := exec.Command(script.Build(t), "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != recordings.Version() {
		t.Fatalf("%q %v, want %s", out, err, recordings.Version())
	}
}

// TestReplayACP: `qwen --acp` replays the recording's ACP start: what a
// client sends gets what the CLI answered, the conversation the one
// session/load names, and the hooks it posted.
func TestReplayACP(t *testing.T) {
	for _, name := range []string{"acp_load", "acp_to_tui"} {
		t.Run(name, func(t *testing.T) {
			seg := pick(segments(load(t, name)), recordings.TransportACP, false)
			r := start(t, name, []string{"--acp"})
			session := "11111111-2222-4333-8444-555555555555"
			var hooks []string
			agent := 0
			for _, l := range seg.lines {
				switch {
				case l.Kind == recordings.KindHook:
					hooks = append(hooks, l.Hook)
				case l.Kind == recordings.KindACP && l.From == recordings.FromAgent:
					agent++
				case l.Kind == recordings.KindACP:
					dir, _ := json.Marshal(r.cmd.Dir) // a Windows path's backslashes escaped
					msg := strings.ReplaceAll(string(l.Data), recordings.Dir, string(dir[1:len(dir)-1]))
					msg = strings.ReplaceAll(msg, recordings.Session, session)
					if _, err := r.keys.Write([]byte(msg + "\n")); err != nil {
						t.Fatal(err)
					}
				}
			}
			// The client's last message is answered before it leaves.
			testutil.Eventually(t, "the last answer", replayWait, func() bool {
				r.mu.Lock()
				defer r.mu.Unlock()
				return len(r.hooks) >= len(hooks)-countTail(seg.lines)
			})
			time.Sleep(100 * time.Millisecond)
			_ = r.keys.Close()
			if code := r.wait(); code != 0 {
				t.Fatalf("exit %d: %s", code, r.stderr.String())
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			lines := strings.Split(strings.TrimSpace(string(r.out)), "\n")
			if len(lines) != agent {
				t.Errorf("%d messages, recorded %d:\n%s", len(lines), agent, r.out)
			}
			if bytes.Contains(r.out, []byte("{{")) || bytes.Contains(r.out, []byte("not in the recording")) {
				t.Errorf("a placeholder left or a message not played:\n%s", r.out)
			}
			if name == "acp_load" && !bytes.Contains(r.out, []byte(`"sessionId":"`+session+`"`)) {
				t.Errorf("the conversation is not the one loaded:\n%s", r.out)
			}
			if !slices.Equal(r.hooks, hooks) {
				t.Errorf("hooks %q, recorded %q", r.hooks, hooks)
			}
		})
	}
}

// countTail is how many hooks come after the last ACP message of lines.
func countTail(lines []recordings.Line) int {
	n := 0
	for _, l := range lines {
		switch l.Kind {
		case recordings.KindACP:
			n = 0
		case recordings.KindHook:
			n++
		}
	}
	return n
}

func load(t *testing.T, name string) *recordings.Recording {
	t.Helper()
	rec, err := recordings.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}
