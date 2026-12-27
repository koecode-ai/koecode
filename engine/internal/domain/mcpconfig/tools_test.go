// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/folderkey"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/wire/koewire"
)

// envFakeServer makes the test binary a stdio MCP server (runFakeServer)
// of the mode it holds; envFakeRecord is where it writes what it got.
const (
	envFakeServer = "FAKE_MCP_SERVER"
	envFakeRecord = "FAKE_MCP_RECORD"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(envFakeServer); mode != "" {
		runFakeServer(mode)
		os.Exit(0)
	}
	testbin.Main(m)
}

// fakeRecord is what the fake stdio server writes when it starts.
type fakeRecord struct {
	Pid    int      `json:"pid"`
	Pgid   int      `json:"pgid"`
	Dir    string   `json:"dir"`
	Args   []string `json:"args"`
	Secret string   `json:"secret"`
}

// runFakeServer is a stdio MCP server, one JSON message per line:
//
//   - tools: greets first (a line that is not JSON), sends a notification
//     before answering initialize, and has three tools in two pages;
//   - error: answers tools/list with a JSON-RPC error;
//   - hang: never answers tools/list, ignores SIGTERM and stays after its
//     input closes (only SIGKILL stops it);
//   - exit: exits at once.
func runFakeServer(mode string) {
	if path := os.Getenv(envFakeRecord); path != "" {
		dir, _ := os.Getwd()
		self, _ := platform.ProcessInfo(os.Getpid())
		data, _ := json.Marshal(fakeRecord{Pid: os.Getpid(), Pgid: self.PGID, Dir: dir, Args: os.Args[1:], Secret: os.Getenv("FAKE_SECRET")})
		_ = os.WriteFile(path, data, 0o600)
	}
	if mode == "exit" {
		return
	}
	if mode == "hang" {
		signal.Ignore(syscall.SIGTERM)
	}
	out := bufio.NewWriter(os.Stdout)
	send := func(v any) {
		data, _ := json.Marshal(v)
		out.Write(append(data, '\n'))
		out.Flush()
	}
	if mode == "tools" {
		fmt.Fprintln(out, "Welcome to the login shell")
		out.Flush()
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req struct {
			ID     *int           `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || req.ID == nil {
			continue
		}
		switch req.Method {
		case "initialize":
			send(map[string]any{"jsonrpc": "2.0", "method": "notifications/message", "params": map[string]any{}})
			send(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": map[string]any{"protocolVersion": mcpProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}}})
		case "tools/list":
			switch mode {
			case "error":
				send(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "error": map[string]any{"code": -32603, "message": "boom"}})
			case "hang":
			default:
				if req.Params["cursor"] == "p2" {
					send(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": map[string]any{"tools": []any{map[string]any{"name": "c"}}}})
				} else {
					send(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": map[string]any{
						"tools":      []any{map[string]any{"name": "a", "description": " First tool.\n"}, map[string]any{"name": "b", "description": ""}},
						"nextCursor": "p2",
					}})
				}
			}
		}
	}
	if mode == "hang" {
		time.Sleep(time.Minute)
	}
}

// fakeStdio is a stdio definition that runs the fake server in mode.
func fakeStdio(t *testing.T, mode, record string, args ...string) koewire.McpServerDefinition {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return koewire.McpServerDefinition{
		Type:    koewire.McpTransportStdio,
		Command: ptr(exe),
		Args:    args,
		Env:     map[string]string{envFakeServer: mode, envFakeRecord: record, "FAKE_SECRET": "${MCP_TEST_SECRET}"},
	}
}

// testLister is a Lister with shell and a HOME of its own, so no profile
// of the user runs.
func testLister(t *testing.T, shell string) *Lister {
	t.Helper()
	home := t.TempDir()
	return &Lister{
		Shell: shell,
		Environ: func() []string {
			return withEnv(os.Environ(), map[string]string{"HOME": home})
		},
	}
}

func readRecord(t *testing.T, path string) fakeRecord {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the fake server did not start: %v", err)
	}
	var r fakeRecord
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func processGone(pid int) bool { return !platform.ProcessExists(pid) }

func toolNames(r koewire.McpConfigListToolsResult) []string {
	var names []string
	for _, tool := range r.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func messageOf(r koewire.McpConfigListToolsResult) string {
	if r.Message == nil {
		return ""
	}
	return *r.Message
}

// A stdio server's tools: through the login shell, in the folder, with
// the env and the variables expanded; the handshake over its stdin and
// stdout (greeting and notifications skipped, two pages); the server
// stopped.
func TestListStdio(t *testing.T) {
	shells := []string{"/bin/sh"}
	if _, err := os.Stat("/bin/zsh"); err == nil {
		shells = append(shells, "/bin/zsh")
	}
	if runtime.GOOS == "windows" {
		// A server starts there with no shell (term.UserCommand): the
		// user's, which the Lister does not use, names the one case.
		shells = []string{"user"}
	}
	for _, shell := range shells {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Setenv("MCP_TEST_SECRET", "s3cret")
			t.Setenv("MCP_TEST_ARG", "")
			folder := t.TempDir()
			record := filepath.Join(t.TempDir(), "record.json")
			def := fakeStdio(t, "tools", record, "${MCP_TEST_ARG:-fallback}", "${MCP_TEST_SECRET}", "it's ${MCP_TEST_UNSET}")
			l := testLister(t, shell)

			r := l.List(testutil.Context(t, 30*time.Second), def, folder, false)
			if r.Status != koewire.McpToolsStatusListed {
				t.Fatalf("status %s (%s), want listed", r.Status, messageOf(r))
			}
			want := []koewire.McpTool{{Name: "a", Description: ptr("First tool.")}, {Name: "b"}, {Name: "c"}}
			if !reflect.DeepEqual(r.Tools, want) {
				t.Errorf("tools %+v, want %+v", r.Tools, want)
			}
			rec := readRecord(t, record)
			if got, want := rec.Args, []string{"fallback", "s3cret", "it's "}; !reflect.DeepEqual(got, want) {
				t.Errorf("args %q, want %q", got, want)
			}
			if rec.Secret != "s3cret" {
				t.Errorf("env FAKE_SECRET %q, want the expanded value", rec.Secret)
			}
			if folderkey.Resolved(rec.Dir) != folderkey.Resolved(folder) {
				t.Errorf("started in %s, want %s", rec.Dir, folder)
			}
			// Windows has no process groups: the server's tree is its
			// job, which ends with it (processGone below).
			if runtime.GOOS != "windows" && rec.Pgid != rec.Pid {
				t.Errorf("pgid %d, want a group of its own (%d)", rec.Pgid, rec.Pid)
			}
			testutil.Eventually(t, "the server to stop", 5*time.Second, func() bool { return processGone(rec.Pid) })
		})
	}
}

// A server that answers nothing is cut at the time limit and stopped even
// when it ignores SIGTERM.
func TestListStdioTimeoutStopsServer(t *testing.T) {
	record := filepath.Join(t.TempDir(), "record.json")
	l := testLister(t, "/bin/sh")
	l.Timeout = 2 * time.Second
	start := time.Now()
	r := l.List(testutil.Context(t, 30*time.Second), fakeStdio(t, "hang", record), t.TempDir(), false)
	if r.Status != koewire.McpToolsStatusFailed || messageOf(r) != msgTimeout {
		t.Fatalf("got %s %q, want failed %q", r.Status, messageOf(r), msgTimeout)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("took %v", took)
	}
	rec := readRecord(t, record)
	if !processGone(rec.Pid) {
		t.Errorf("server %d still running", rec.Pid)
	}
}

func TestListStdioFailures(t *testing.T) {
	l := testLister(t, "/bin/sh")
	ctx := testutil.Context(t, 30*time.Second)
	dir := t.TempDir()

	r := l.List(ctx, fakeStdio(t, "error", ""), dir, false)
	if r.Status != koewire.McpToolsStatusFailed || messageOf(r) != "boom" {
		t.Errorf("error answer: %s %q, want failed boom", r.Status, messageOf(r))
	}
	r = l.List(ctx, fakeStdio(t, "exit", ""), dir, false)
	if r.Status != koewire.McpToolsStatusFailed || messageOf(r) != msgClosed {
		t.Errorf("exiting server: %s %q, want failed %q", r.Status, messageOf(r), msgClosed)
	}
	r = l.List(ctx, koewire.McpServerDefinition{Type: koewire.McpTransportStdio, Command: ptr(filepath.Join(dir, "missing"))}, dir, false)
	if r.Status != koewire.McpToolsStatusFailed {
		t.Errorf("missing command: %s, want failed", r.Status)
	}
	r = l.List(ctx, koewire.McpServerDefinition{Type: koewire.McpTransportStdio}, dir, false)
	if r.Status != koewire.McpToolsStatusFailed {
		t.Errorf("no command: %s, want failed", r.Status)
	}
}

// fakeHTTP is a streamable HTTP MCP server. status, when set, answers
// method (or every method when it is "") with that status.
type fakeHTTP struct {
	t      *testing.T
	sse    bool
	method string
	status int
	delay  time.Duration
	// hang never answers tools/list.
	hang bool

	mu       sync.Mutex
	requests []string
	headers  []http.Header
	inits    atomic.Int32
	deleted  atomic.Int32
}

func (f *fakeHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		f.deleted.Add(1)
		return
	}
	var req struct {
		ID     *int           `json:"id"`
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
	}
	body, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, req.Method)
	f.headers = append(f.headers, r.Header.Clone())
	f.mu.Unlock()
	if req.Method == "initialize" {
		f.inits.Add(1)
		time.Sleep(f.delay)
	}
	if f.status != 0 && (f.method == "" || f.method == req.Method) {
		w.WriteHeader(f.status)
		return
	}
	if req.Method != "initialize" && r.Header.Get("Mcp-Session-Id") != "sess-1" {
		http.Error(w, "no session", http.StatusBadRequest)
		return
	}
	var result any
	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "sess-1")
		result = map[string]any{"protocolVersion": mcpProtocolVersion, "capabilities": map[string]any{}}
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
		return
	case "tools/list":
		if f.hang {
			<-r.Context().Done()
			return
		}
		if req.Params["cursor"] == "next" {
			result = map[string]any{"tools": []any{map[string]any{"name": "search"}}}
		} else {
			result = map[string]any{"tools": []any{map[string]any{"name": "fetch", "description": "Fetches."}}, "nextCursor": "next"}
		}
	}
	resp, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	if !f.sse {
		w.Header().Set("Content-Type", "application/json")
		w.Write(resp)
		return
	}
	// An SSE stream: a notification, the answer split over two data lines,
	// and the stream left open.
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": comment\r\n\r\nevent: message\r\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\r\n\r\n")
	half := strings.Index(string(resp), `,"result"`)
	fmt.Fprintf(w, "id: 1\ndata: %s\ndata: %s\n\n", resp[:half], resp[half:])
	w.(http.Flusher).Flush()
	select {
	case <-r.Context().Done():
	case <-time.After(30 * time.Second):
	}
}

func (f *fakeHTTP) methods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func httpDef(url string, headers map[string]string) koewire.McpServerDefinition {
	return koewire.McpServerDefinition{Type: koewire.McpTransportHTTP, URL: &url, Headers: headers}
}

// An HTTP server's tools: the handshake over streamable HTTP, the answer
// as JSON or as an SSE stream, with the definition's headers (variables
// expanded) and the session id; the session closed at the end.
func TestListHTTP(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(map[bool]string{false: "json", true: "sse"}[sse], func(t *testing.T) {
			t.Setenv("MCP_TEST_TOKEN", "tok")
			fake := &fakeHTTP{t: t, sse: sse}
			srv := httptest.NewServer(fake)
			defer srv.Close()
			l := testLister(t, "")
			l.Timeout = 5 * time.Second

			r := l.List(testutil.Context(t, 30*time.Second), httpDef(srv.URL+"/mcp?x=${MCP_TEST_UNSET:-1}", map[string]string{"Authorization": "Bearer ${MCP_TEST_TOKEN}"}), "", false)
			if r.Status != koewire.McpToolsStatusListed {
				t.Fatalf("status %s (%s), want listed", r.Status, messageOf(r))
			}
			want := []koewire.McpTool{{Name: "fetch", Description: ptr("Fetches.")}, {Name: "search"}}
			if !reflect.DeepEqual(r.Tools, want) {
				t.Errorf("tools %+v, want %+v", r.Tools, want)
			}
			if got, want := fake.methods(), []string{"initialize", "notifications/initialized", "tools/list", "tools/list"}; !reflect.DeepEqual(got, want) {
				t.Errorf("requests %v, want %v", got, want)
			}
			h := fake.headers[0]
			if h.Get("Authorization") != "Bearer tok" || !strings.Contains(h.Get("Accept"), "text/event-stream") || !strings.Contains(h.Get("Accept"), "application/json") {
				t.Errorf("headers of initialize: %v", h)
			}
			if fake.deleted.Load() != 1 {
				t.Errorf("%d session deletes, want 1", fake.deleted.Load())
			}
		})
	}
}

// Listing tools: 401 or 403 is needs_auth; a legacy SSE server is
// not_listable without being called; other statuses are failed.
func TestNeedsAuthAndNotListable(t *testing.T) {
	ctx := testutil.Context(t, 30*time.Second)
	cases := []struct {
		name   string
		fake   *fakeHTTP
		status koewire.McpToolsStatus
		msg    string
	}{
		{"401 on initialize", &fakeHTTP{status: 401, method: "initialize"}, koewire.McpToolsStatusNeedsAuth, ""},
		{"403 on tools/list", &fakeHTTP{status: 403, method: "tools/list"}, koewire.McpToolsStatusNeedsAuth, ""},
		{"500", &fakeHTTP{status: 500}, koewire.McpToolsStatusFailed, "HTTP 500"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(c.fake)
			defer srv.Close()
			r := testLister(t, "").List(ctx, httpDef(srv.URL, nil), "", false)
			if r.Status != c.status || messageOf(r) != c.msg {
				t.Errorf("got %s %q, want %s %q", r.Status, messageOf(r), c.status, c.msg)
			}
			if r.Tools != nil {
				t.Errorf("tools %v, want none", r.Tools)
			}
		})
	}

	t.Run("legacy sse", func(t *testing.T) {
		fake := &fakeHTTP{}
		srv := httptest.NewServer(fake)
		defer srv.Close()
		url := srv.URL
		r := testLister(t, "").List(ctx, koewire.McpServerDefinition{Type: koewire.McpTransportSse, URL: &url}, "", false)
		if r.Status != koewire.McpToolsStatusNotListable {
			t.Errorf("status %s, want not_listable", r.Status)
		}
		if got := fake.methods(); len(got) != 0 {
			t.Errorf("the server was called: %v", got)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(&fakeHTTP{hang: true})
		defer srv.Close()
		l := testLister(t, "")
		l.Timeout = 500 * time.Millisecond
		r := l.List(ctx, httpDef(srv.URL, nil), "", false)
		if r.Status != koewire.McpToolsStatusFailed || messageOf(r) != msgTimeout {
			t.Errorf("got %s %q, want failed %q", r.Status, messageOf(r), msgTimeout)
		}
	})

	t.Run("bad url", func(t *testing.T) {
		r := testLister(t, "").List(ctx, httpDef("not a url", nil), "", false)
		if r.Status != koewire.McpToolsStatusFailed {
			t.Errorf("status %s, want failed", r.Status)
		}
	})
}

// The result is kept per definition: asked again it is not listed again,
// unless refresh; another definition is listed; callers of a listing under
// way share it.
func TestListToolsCache(t *testing.T) {
	ctx := testutil.Context(t, 30*time.Second)
	fake := &fakeHTTP{delay: 200 * time.Millisecond}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	l := testLister(t, "")
	def := httpDef(srv.URL, nil)

	var wg sync.WaitGroup
	results := make([]koewire.McpConfigListToolsResult, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = l.List(ctx, def, "", false)
		}()
	}
	wg.Wait()
	for i, r := range results {
		if r.Status != koewire.McpToolsStatusListed || len(r.Tools) != 2 {
			t.Fatalf("result %d: %s %v", i, r.Status, r.Tools)
		}
	}
	if n := fake.inits.Load(); n != 1 {
		t.Fatalf("%d listings for concurrent calls, want 1", n)
	}
	if r := l.List(ctx, def, "", false); r.Status != koewire.McpToolsStatusListed || fake.inits.Load() != 1 {
		t.Errorf("a kept result was listed again (%d listings)", fake.inits.Load())
	}
	if l.List(ctx, def, "", true); fake.inits.Load() != 2 {
		t.Errorf("refresh: %d listings, want 2", fake.inits.Load())
	}
	other := httpDef(srv.URL, map[string]string{"X-Other": "1"})
	if l.List(ctx, other, "", false); fake.inits.Load() != 3 {
		t.Errorf("another definition: %d listings, want 3", fake.inits.Load())
	}
	if l.List(ctx, def, "", false); fake.inits.Load() != 3 {
		t.Errorf("the refreshed result was not kept: %d listings", fake.inits.Load())
	}
}

func TestExpandVariables(t *testing.T) {
	env := map[string]string{"A": "1", "EMPTY": ""}
	for in, want := range map[string]string{
		"plain":            "plain",
		"${A}":             "1",
		"x${A}y${A}z":      "x1y1z",
		"${UNSET}":         "",
		"${UNSET:-d}":      "d",
		"${EMPTY:-d}":      "d",
		"${A:-d}":          "1",
		"${A:-}":           "1",
		"$A and ${A":       "$A and ${A",
		"${A}${UNSET:-/x}": "1/x",
	} {
		if got := expandVariables(in, env); got != want {
			t.Errorf("expand(%q) = %q, want %q", in, got, want)
		}
	}
	def := ExpandVariables(koewire.McpServerDefinition{
		Type: koewire.McpTransportStdio, Command: ptr("${A}/bin"), Args: []string{"${A}"},
		Env: map[string]string{"K": "${A}"}, URL: ptr("http://h/${A}"), Headers: map[string]string{"H": "${UNSET:-v}"},
		Extra: map[string]any{"k": "${A}"},
	}, env)
	if *def.Command != "1/bin" || def.Args[0] != "1" || def.Env["K"] != "1" || *def.URL != "http://h/1" || def.Headers["H"] != "v" || def.Extra["k"] != "${A}" {
		t.Errorf("expanded %+v", def)
	}
}

// ListTools of the service: a project's server is the one in effect at the
// root, its tools marked denied from the root's rules; without a project,
// the user server; an unknown name or project is not_found.
func TestServiceListTools(t *testing.T) {
	e := newWriteEnv(t)
	fake := &fakeHTTP{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	writeJSON(t, e.files.ClaudeConfig(), map[string]any{"mcpServers": map[string]any{
		"web":  map[string]any{"type": "http", "url": srv.URL},
		"only": map[string]any{"type": "sse", "url": srv.URL},
	}})
	writeJSON(t, LocalSettings(e.root), map[string]any{"permissions": map[string]any{"deny": []any{"mcp__web__search"}}})
	svc := &Service{
		Files:    e.files,
		Projects: &fakeProjects{projects: map[string]koewire.Project{projectID: {ID: projectID, RootDirectory: ptr(e.root)}}},
		Lister:   testLister(t, ""),
	}
	ctx := testutil.Context(t, 30*time.Second)

	r, err := svc.ListTools(ctx, koewire.McpConfigListToolsParams{ProjectID: ptr(projectID), Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	want := []koewire.McpTool{{Name: "fetch", Description: ptr("Fetches."), Denied: ptr(false)}, {Name: "search", Denied: ptr(true)}}
	if r.Status != koewire.McpToolsStatusListed || !reflect.DeepEqual(r.Tools, want) {
		t.Errorf("project listing: %s %+v, want %+v", r.Status, r.Tools, want)
	}

	r, err = svc.ListTools(ctx, koewire.McpConfigListToolsParams{Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(toolNames(r), []string{"fetch", "search"}) || r.Tools[1].Denied != nil {
		t.Errorf("user listing: %+v (kept result shared with the project's must not be marked)", r.Tools)
	}
	if n := fake.inits.Load(); n != 1 {
		t.Errorf("%d listings, want 1 (same definition)", n)
	}

	r, err = svc.ListTools(ctx, koewire.McpConfigListToolsParams{Name: "only"})
	if err != nil || r.Status != koewire.McpToolsStatusNotListable {
		t.Errorf("legacy sse: %v %v", r.Status, err)
	}

	_, err = svc.ListTools(ctx, koewire.McpConfigListToolsParams{ProjectID: ptr(projectID), Name: "nope"})
	wantCode(t, err, koewire.RPCErrorCodeNotFound)
	_, err = svc.ListTools(ctx, koewire.McpConfigListToolsParams{Name: "nope"})
	wantCode(t, err, koewire.RPCErrorCodeNotFound)
	_, err = svc.ListTools(ctx, koewire.McpConfigListToolsParams{ProjectID: ptr("22222222-2222-2222-2222-222222222222"), Name: "web"})
	wantCode(t, err, koewire.RPCErrorCodeNotFound)
}
