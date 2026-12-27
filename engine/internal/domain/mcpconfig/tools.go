// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// ListTimeout bounds one listing: the whole MCP handshake of a server.
const ListTimeout = 10 * time.Second

// mcpProtocolVersion is the MCP version the lister offers in initialize.
const mcpProtocolVersion = "2025-06-18"

// maxToolPages bounds tools/list pagination.
const maxToolPages = 18

// maxMessage bounds one message read from a server (a stdio line or an SSE
// event) and an HTTP JSON body.
const maxMessage = 16 << 20

// Lister lists the tools of MCP servers (mcp_config.list_tools): Claude Code
// has no command for it, so the engine runs the MCP handshake itself
// (initialize, notifications/initialized, tools/list) within Timeout.
//
//   - stdio: the command, with ${VAR} and ${VAR:-default} expanded from the
//     engine's environment, runs through the login shell as the sessions do
//     (term.LoginShell) in the folder, with the definition's env; it is
//     stopped afterwards (stdin closed, then SIGTERM and SIGKILL to its
//     process group).
//   - http: streamable HTTP, the answer as JSON or as an SSE stream; 401 or
//     403 is needs_auth.
//   - sse: the legacy transport is not listed (not_listable).
//
// Each result is kept per definition while the Lister lives (one per
// engine); refresh lists again. Nothing of a definition nor a server's
// output is ever logged.
type Lister struct {
	// Shell is the login shell; empty is the user's.
	Shell string
	// Environ is the environment the commands start with and variables
	// expand from; nil is os.Environ.
	Environ func() []string
	// Timeout of one listing; zero is ListTimeout.
	Timeout time.Duration
	// HTTPClient for http servers; nil is a client of its own.
	HTTPClient *http.Client
	// Log, when not nil, gets what stopping a stdio server reports (a
	// tree still there after SIGKILL): pids only, nothing of the
	// definition.
	Log *slog.Logger

	mu       sync.Mutex
	cache    map[[32]byte]koewire.McpConfigListToolsResult
	inFlight map[[32]byte]*listing
}

// listing is a listing under way, which callers of the same definition
// wait for.
type listing struct {
	done   chan struct{}
	result koewire.McpConfigListToolsResult
}

// List lists the tools of def, started in folder when it is stdio. The
// result is the kept one unless refresh. A listing of the same definition
// under way is joined, not repeated.
func (l *Lister) List(ctx context.Context, def koewire.McpServerDefinition, folder string, refresh bool) koewire.McpConfigListToolsResult {
	key := definitionKey(def)
	l.mu.Lock()
	if l.cache == nil {
		l.cache = map[[32]byte]koewire.McpConfigListToolsResult{}
		l.inFlight = map[[32]byte]*listing{}
	}
	if r, ok := l.cache[key]; ok && !refresh {
		l.mu.Unlock()
		return r
	}
	if cur, ok := l.inFlight[key]; ok {
		l.mu.Unlock()
		select {
		case <-cur.done:
			return cur.result
		case <-ctx.Done():
			return failed("the listing was cancelled")
		}
	}
	cur := &listing{done: make(chan struct{})}
	l.inFlight[key] = cur
	l.mu.Unlock()

	// The listing outlives a caller that goes away, so the others waiting
	// for it and the cache get its result.
	cur.result = l.list(context.WithoutCancel(ctx), def, folder)
	l.mu.Lock()
	delete(l.inFlight, key)
	l.cache[key] = cur.result
	l.mu.Unlock()
	close(cur.done)
	return cur.result
}

// definitionKey identifies a definition in the cache: a hash, so the cache
// holds no secret of it.
func definitionKey(def koewire.McpServerDefinition) [32]byte {
	data, err := DefinitionJSON(def)
	if err != nil {
		data = fmt.Appendf(nil, "%#v", def)
	}
	return sha256.Sum256(data)
}

func (l *Lister) environ() []string {
	if l.Environ != nil {
		return l.Environ()
	}
	return os.Environ()
}

func (l *Lister) timeout() time.Duration {
	if l.Timeout > 0 {
		return l.Timeout
	}
	return ListTimeout
}

// list runs one listing. Every outcome is kept, a failure too: refresh lists
// again.
func (l *Lister) list(ctx context.Context, def koewire.McpServerDefinition, folder string) koewire.McpConfigListToolsResult {
	env := l.environ()
	def = ExpandVariables(def, envMap(env))
	ctx, cancel := context.WithTimeout(ctx, l.timeout())
	defer cancel()
	switch def.Type {
	case koewire.McpTransportStdio:
		return l.listStdio(ctx, def, folder, env)
	case koewire.McpTransportHTTP:
		return l.listHTTP(ctx, def)
	case koewire.McpTransportSse:
		return koewire.McpConfigListToolsResult{Status: koewire.McpToolsStatusNotListable}
	}
	return failed(fmt.Sprintf("transport %q cannot be listed", def.Type))
}

func failed(message string) koewire.McpConfigListToolsResult {
	return koewire.McpConfigListToolsResult{Status: koewire.McpToolsStatusFailed, Message: &message}
}

func listed(tools []koewire.McpTool) koewire.McpConfigListToolsResult {
	if tools == nil {
		tools = []koewire.McpTool{}
	}
	return koewire.McpConfigListToolsResult{Status: koewire.McpToolsStatusListed, Tools: tools}
}

// ExpandVariables is def with ${VAR} and ${VAR:-default} expanded from env
// in its command, args, url and the values of env and headers, as Claude
// Code does.
func ExpandVariables(def koewire.McpServerDefinition, env map[string]string) koewire.McpServerDefinition {
	expand := func(s string) string { return expandVariables(s, env) }
	expandPtr := func(p *string) *string {
		if p == nil {
			return nil
		}
		s := expand(*p)
		return &s
	}
	expandMap := func(m map[string]string) map[string]string {
		if m == nil {
			return nil
		}
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[k] = expand(v)
		}
		return out
	}
	out := def
	out.Command = expandPtr(def.Command)
	out.URL = expandPtr(def.URL)
	if def.Args != nil {
		out.Args = make([]string, len(def.Args))
		for i, a := range def.Args {
			out.Args[i] = expand(a)
		}
	}
	out.Env = expandMap(def.Env)
	out.Headers = expandMap(def.Headers)
	return out
}

// expandVariables expands ${VAR} (empty when unset) and ${VAR:-default}
// (default when unset or empty) in text; an unclosed ${ is kept as is.
func expandVariables(text string, env map[string]string) string {
	if !strings.Contains(text, "${") {
		return text
	}
	var b strings.Builder
	rest := text
	for {
		start := strings.Index(rest, "${")
		if start < 0 {
			break
		}
		end := strings.IndexByte(rest[start+2:], '}')
		if end < 0 {
			break
		}
		b.WriteString(rest[:start])
		body := rest[start+2 : start+2+end]
		if name, fallback, ok := strings.Cut(body, ":-"); ok {
			if v := env[name]; v != "" {
				b.WriteString(v)
			} else {
				b.WriteString(fallback)
			}
		} else {
			b.WriteString(env[body])
		}
		rest = rest[start+2+end+1:]
	}
	b.WriteString(rest)
	return b.String()
}

func envMap(env []string) map[string]string {
	m := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

// withEnv is base with the non-empty keys of extra set in place of theirs,
// by the one rule (platform.ReplaceEnv: names compared as the system does,
// so on Windows a definition's PATH replaces Path), in the keys' order.
func withEnv(base []string, extra map[string]string) []string {
	set := make([]string, 0, len(extra))
	for _, k := range slices.Sorted(maps.Keys(extra)) {
		if k != "" {
			set = append(set, k+"="+extra[k])
		}
	}
	return platform.ReplaceEnv(slices.Clone(base), set...)
}

// Messages of a failed listing, in English.
const (
	msgTimeout = "the server did not answer within the time limit"
	msgClosed  = "the server closed before answering"
)

// rpcMessage is a JSON-RPC message from a server.
type rpcMessage struct {
	ID     any             `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// isResponse reports whether m answers request id: a server that echoes
// its input must not pass for one with no tools.
func (m *rpcMessage) isResponse(id int) bool {
	n, ok := m.ID.(float64)
	return ok && n == float64(id) && m.Method == "" && (m.Result != nil || m.Error != nil)
}

// outcome is the result of one response, or the failure it means.
func (m *rpcMessage) outcome() (json.RawMessage, *koewire.McpConfigListToolsResult) {
	if m.Error != nil {
		r := failed(m.Error.Message)
		return nil, &r
	}
	return m.Result, nil
}

func request(id int, method string, params map[string]any) []byte {
	if params == nil {
		params = map[string]any{}
	}
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return data
}

func initializeRequest() []byte {
	return request(1, "initialize", map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "koecode", "version": "1.0"},
	})
}

var initializedNotification = []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)

// toolsPage is a tools/list result.
type toolsPage struct {
	Tools []struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	} `json:"tools"`
	NextCursor string `json:"nextCursor"`
}

// tools are the tools of a tools/list result and the cursor of the next
// page ("" when it is the last).
func tools(result json.RawMessage) ([]koewire.McpTool, string) {
	var page toolsPage
	if err := json.Unmarshal(result, &page); err != nil {
		return nil, ""
	}
	var out []koewire.McpTool
	for _, t := range page.Tools {
		if t.Name == nil {
			continue
		}
		tool := koewire.McpTool{Name: *t.Name}
		if t.Description != nil {
			if d := strings.TrimSpace(*t.Description); d != "" {
				tool.Description = &d
			}
		}
		out = append(out, tool)
	}
	return out, page.NextCursor
}

// handshake runs initialize, notifications/initialized and the tools/list
// pages over call, which sends one message and returns the response to id
// (id 0: a notification, no response).
func handshake(call func(id int, message []byte) (*rpcMessage, *koewire.McpConfigListToolsResult)) koewire.McpConfigListToolsResult {
	resp, fail := call(1, initializeRequest())
	if fail != nil {
		return *fail
	}
	if _, fail := resp.outcome(); fail != nil {
		return *fail
	}
	if _, fail := call(0, initializedNotification); fail != nil {
		return *fail
	}
	var all []koewire.McpTool
	cursor := ""
	for page := 0; page < maxToolPages; page++ {
		var params map[string]any
		if cursor != "" {
			params = map[string]any{"cursor": cursor}
		}
		id := page + 2
		resp, fail := call(id, request(id, "tools/list", params))
		if fail != nil {
			return *fail
		}
		result, fail := resp.outcome()
		if fail != nil {
			return *fail
		}
		var got []koewire.McpTool
		got, cursor = tools(result)
		all = append(all, got...)
		if cursor == "" {
			break
		}
	}
	return listed(all)
}

// stdio

// listStdio starts def's command through the login shell in folder and
// runs the handshake over its standard input and output (one JSON message
// per line; other lines, such as a profile's greeting, are skipped). Its
// standard error is discarded and never logged: it may hold secrets.
func (l *Lister) listStdio(ctx context.Context, def koewire.McpServerDefinition, folder string, env []string) koewire.McpConfigListToolsResult {
	if def.Command == nil || strings.TrimSpace(*def.Command) == "" {
		return failed("the server has no command")
	}
	spec := term.UserCommand(l.Shell, append([]string{*def.Command}, def.Args...), term.AfterProfile{})
	spec.Dir, spec.Env = folder, withEnv(env, def.Env)
	cmd, err := spec.Cmd()
	if err != nil {
		return failed("could not start the server: " + err.Error())
	}

	inR, inW, err := os.Pipe()
	if err != nil {
		return failed("could not start the server: " + err.Error())
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return failed("could not start the server: " + err.Error())
	}
	defer outR.Close()
	defer inW.Close()

	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, nil
	// A tree of its own: the whole tree is stopped, and the interactive
	// shell has no terminal to take over.
	tree, err := platform.StartTree(cmd, platform.TreeSpec{}, nil)
	inR.Close()
	outW.Close()
	if err != nil {
		return failed("could not start the server: " + err.Error())
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	defer func() {
		if err := stopServer(tree, inW, exited); err != nil && l.Log != nil {
			l.Log.Warn("mcp_config: a stdio server outlived its stop", "err", err)
		}
	}()

	messages := make(chan *rpcMessage, 16)
	finished := make(chan struct{})
	defer close(finished)
	go readLines(outR, messages, finished)

	return handshake(func(id int, message []byte) (*rpcMessage, *koewire.McpConfigListToolsResult) {
		if _, err := inW.Write(append(message, '\n')); err != nil {
			r := failed(msgClosed)
			return nil, &r
		}
		if id == 0 {
			return nil, nil
		}
		for {
			select {
			case m, ok := <-messages:
				if !ok {
					r := failed(msgClosed)
					return nil, &r
				}
				if m.isResponse(id) {
					return m, nil
				}
			case <-ctx.Done():
				r := failed(msgTimeout)
				return nil, &r
			}
		}
	})
}

// readLines sends each JSON message of r, one per line, until r ends or
// finished closes.
func readLines(r io.Reader, messages chan<- *rpcMessage, finished <-chan struct{}) {
	defer close(messages)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxMessage)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var m rpcMessage
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		select {
		case messages <- &m:
		case <-finished:
			return
		}
	}
}

// stopServer stops a stdio server: most exit when their input closes
// (stdinGrace); the rest of the tree, or all of it, is then ended
// (platform.EndTrees, with stopGrace). It returns the ending's error.
func stopServer(tree *platform.ProcTree, input io.Closer, exited <-chan struct{}) error {
	_ = input.Close()
	t := time.NewTimer(stdinGrace)
	select {
	case <-exited:
	case <-t.C:
	}
	t.Stop()
	return platform.EndTrees([]*platform.ProcTree{tree}, time.Now().Add(stopGrace))
}

// stdinGrace is how long a stdio server gets to exit on its input's EOF,
// and stopGrace how long it then gets between SIGTERM and SIGKILL: limits
// on a clean exit.
const (
	stdinGrace = 500 * time.Millisecond
	stopGrace  = time.Second
)

// streamable HTTP

// listHTTP runs the handshake over streamable HTTP: each message a POST to
// the url, the answer a JSON body or an SSE stream; the session id the
// server gives goes with the next requests, and the session is closed at
// the end.
func (l *Lister) listHTTP(ctx context.Context, def koewire.McpServerDefinition) koewire.McpConfigListToolsResult {
	if def.URL == nil {
		return failed("the server has no URL")
	}
	u, err := url.Parse(*def.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return failed("the server's URL is not valid")
	}
	client := l.HTTPClient
	if client == nil {
		client = &http.Client{}
	}
	endpoint := u.String()
	sessionID := ""
	header := func(req *http.Request) {
		for k, v := range def.Headers {
			if k != "" {
				req.Header.Set(k, v)
			}
		}
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
	}
	defer func() {
		if sessionID == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil); err == nil {
			header(req)
			if resp, err := client.Do(req); err == nil {
				drainClose(resp.Body)
			}
		}
	}()

	return handshake(func(id int, message []byte) (*rpcMessage, *koewire.McpConfigListToolsResult) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(message))
		if err != nil {
			r := failed("the server's URL is not valid")
			return nil, &r
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		header(req)
		if id != 1 {
			req.Header.Set("Mcp-Protocol-Version", mcpProtocolVersion)
		}
		resp, err := client.Do(req)
		if err != nil {
			r := httpFailure(ctx, err)
			return nil, &r
		}
		if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
			sessionID = s
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			drainClose(resp.Body)
			return nil, &koewire.McpConfigListToolsResult{Status: koewire.McpToolsStatusNeedsAuth}
		}
		if id == 0 {
			// A notification: the server's answer (202) does not matter.
			drainClose(resp.Body)
			return nil, nil
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			drainClose(resp.Body)
			r := failed(fmt.Sprintf("HTTP %d", resp.StatusCode))
			return nil, &r
		}
		// An SSE answer may stay open after the response in it: closed,
		// not drained.
		defer resp.Body.Close()
		m, err := httpResponse(resp, id)
		if err != nil {
			r := httpFailure(ctx, err)
			return nil, &r
		}
		return m, nil
	})
}

// maxDrain bounds what is read of an unwanted answer before closing it: a
// longer one is not worth keeping the connection for.
const maxDrain = 64 << 10

// drainClose reads an unwanted answer to its end and closes it, so its
// connection is back in the client's pool for the next message of the
// handshake. One closed unread is drained by the client in the background,
// if at all, and the next message opens a new connection meanwhile.
func drainClose(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrain))
	body.Close()
}

// httpFailure is the failure of a request that got no answer.
func httpFailure(ctx context.Context, err error) koewire.McpConfigListToolsResult {
	switch {
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		return failed(msgTimeout)
	case errors.Is(err, errNoResponse):
		return failed(msgClosed)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return failed("the server could not be reached: " + err.Error())
}

var errNoResponse = errors.New("no answer to the request")

// httpResponse is the response to request id in resp: its JSON body, or
// the first SSE event that holds it (the stream is not read further).
func httpResponse(resp *http.Response, id int) (*rpcMessage, error) {
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxMessage))
		if err != nil {
			return nil, err
		}
		var m rpcMessage
		if json.Unmarshal(data, &m) == nil && m.isResponse(id) {
			return &m, nil
		}
		// A batch with the response in it.
		var batch []rpcMessage
		if json.Unmarshal(data, &batch) == nil {
			for i := range batch {
				if batch[i].isResponse(id) {
					return &batch[i], nil
				}
			}
		}
		return nil, errNoResponse
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), maxMessage)
	var data []string
	flush := func() *rpcMessage {
		payload := strings.Join(data, "\n")
		data = data[:0]
		var m rpcMessage
		if payload != "" && json.Unmarshal([]byte(payload), &m) == nil && m.isResponse(id) {
			return &m
		}
		return nil
	}
	for sc.Scan() {
		line := strings.TrimSuffix(sc.Text(), "\r")
		if line == "" {
			if m := flush(); m != nil {
				return m, nil
			}
			continue
		}
		if v, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(v, " "))
		}
	}
	if m := flush(); m != nil {
		return m, nil
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return nil, errNoResponse
}
