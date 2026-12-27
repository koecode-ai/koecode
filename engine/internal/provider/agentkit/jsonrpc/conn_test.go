// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package jsonrpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// peer is the other side of a connection under test: it reads what the
// connection writes and writes what the test gives it.
type peer struct {
	t   *testing.T
	in  *bufio.Reader  // what the connection wrote
	out *io.PipeWriter // what the connection reads
	got chan map[string]any
}

// newPeer is a connection to a peer.
func newPeer(t *testing.T, opts Options) (*Conn, *peer) {
	t.Helper()
	toConn, connIn := io.Pipe()
	connOut, fromConn := io.Pipe()
	c := New(toConn, fromConn, opts)
	p := &peer{t: t, in: bufio.NewReaderSize(connOut, 1<<16), out: connIn, got: make(chan map[string]any, 64)}
	go func() {
		for {
			line, err := p.in.ReadBytes('\n')
			if err != nil {
				close(p.got)
				return
			}
			var m map[string]any
			if err := json.Unmarshal(line, &m); err != nil {
				t.Errorf("the connection wrote %q", line)
			}
			p.got <- m
		}
	}()
	t.Cleanup(func() {
		connIn.Close()
		fromConn.Close()
	})
	return c, p
}

// send writes one line to the connection.
func (p *peer) send(line string) {
	p.t.Helper()
	if _, err := io.WriteString(p.out, line+"\n"); err != nil {
		p.t.Fatal(err)
	}
}

// next is the next message the connection wrote.
func (p *peer) next() map[string]any {
	p.t.Helper()
	select {
	case m, ok := <-p.got:
		if !ok {
			p.t.Fatal("the connection's output ended")
		}
		return m
	case <-time.After(5 * time.Second):
		p.t.Fatal("nothing written")
	}
	return nil
}

// recorder is a handler that records what it gets.
type recorder struct {
	mu     sync.Mutex
	notes  []string
	reqs   chan *Request
	onNote func(ctx context.Context, method string)
}

func newRecorder() *recorder { return &recorder{reqs: make(chan *Request, 16)} }

func (r *recorder) Notification(ctx context.Context, method string, params json.RawMessage) {
	r.mu.Lock()
	r.notes = append(r.notes, method+" "+string(params))
	f := r.onNote
	r.mu.Unlock()
	if f != nil {
		f(ctx, method)
	}
}

func (r *recorder) Request(_ context.Context, req *Request) { r.reqs <- req }

func (r *recorder) notesSoFar() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.notes...)
}

// logBuffer is a logger whose output the test reads.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func (l *logBuffer) logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(l, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A call goes out with an id and its method and params, and its result
// comes back decoded; an error response is an *Error; without the
// "jsonrpc" member, as Codex speaks.
func TestCallAndResult(t *testing.T) {
	c, p := newPeer(t, Options{})
	type result struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	done := make(chan error, 1)
	var res result
	go func() { done <- c.Call(context.Background(), "thread/start", map[string]any{"cwd": "/tmp"}, &res) }()
	m := p.next()
	if m["method"] != "thread/start" || m["params"].(map[string]any)["cwd"] != "/tmp" {
		t.Fatalf("%v", m)
	}
	if _, has := m["jsonrpc"]; has {
		t.Fatalf("jsonrpc member sent: %v", m)
	}
	id, _ := json.Marshal(m["id"])
	p.send(`{"id":` + string(id) + `,"result":{"thread":{"id":"th-1"}}}`)
	if err := <-done; err != nil || res.Thread.ID != "th-1" {
		t.Fatalf("%v %+v", err, res)
	}

	go func() { done <- c.Call(context.Background(), "turn/steer", nil, nil) }()
	m = p.next()
	if _, has := m["params"]; has {
		t.Fatalf("nil params sent: %v", m)
	}
	id, _ = json.Marshal(m["id"])
	p.send(`{"id":` + string(id) + `,"error":{"code":-32600,"message":"activeTurnNotSteerable"}}`)
	var rpcErr *Error
	if err := <-done; !errors.As(err, &rpcErr) || rpcErr.Code != CodeInvalidRequest || rpcErr.Message != "activeTurnNotSteerable" {
		t.Fatalf("%v", err)
	}
}

// With a Version every message written carries the "jsonrpc" member (as
// ACP requires): calls, notifications and answers; a null result is a
// result. The log lines carry the connection's name.
func TestVersionAndName(t *testing.T) {
	log := &logBuffer{}
	rec := newRecorder()
	c, p := newPeer(t, Options{Version: "2.0", Name: "acp", Logger: log.logger(), Handler: rec})
	done := make(chan error, 1)
	go func() { done <- c.Call(context.Background(), "session/new", map[string]any{"cwd": "/tmp"}, nil) }()
	m := p.next()
	if m["jsonrpc"] != "2.0" || m["method"] != "session/new" {
		t.Fatalf("%v", m)
	}
	id, _ := json.Marshal(m["id"])
	p.send(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":null}`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := c.Notify("session/cancel", map[string]any{"sessionId": "s1"}); err != nil {
		t.Fatal(err)
	}
	if m := p.next(); m["jsonrpc"] != "2.0" || m["method"] != "session/cancel" {
		t.Fatalf("%v", m)
	}
	p.send(`{"jsonrpc":"2.0","id":7,"method":"fs/read_text_file","params":{}}`)
	req := <-rec.reqs
	if err := req.Reply(map[string]any{"content": "x"}); err != nil {
		t.Fatal(err)
	}
	if m := p.next(); m["jsonrpc"] != "2.0" || m["id"] != float64(7) {
		t.Fatalf("%v", m)
	}
	p.send("not json")
	p.send(`{"jsonrpc":"2.0","id":99,"result":{}}`)
	waitFor(t, "the log", func() bool { return strings.Contains(log.String(), "acp: response to no waiting call ignored") })
	if !strings.Contains(log.String(), "acp: line that is not JSON-RPC ignored") || strings.Contains(log.String(), "codex") {
		t.Fatalf("log: %s", log.String())
	}
}

// Edge case: a call without a response fails after its time limit and the
// connection goes on; the late response is logged and dropped.
func TestCallTimeout(t *testing.T) {
	var log logBuffer
	c, p := newPeer(t, Options{Timeout: 50 * time.Millisecond, Logger: log.logger()})
	err := c.Call(context.Background(), "turn/interrupt", map[string]any{}, nil)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("%v", err)
	}
	m := p.next()
	id, _ := json.Marshal(m["id"])
	p.send(`{"id":` + string(id) + `,"result":{}}`)
	waitFor(t, "the late response's log line", func() bool { return strings.Contains(log.String(), "response to no waiting call") })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Call(ctx, "x", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	p.next()

	done := make(chan error, 1)
	go func() { done <- c.Call(context.Background(), "thread/read", nil, nil) }()
	m = p.next()
	id, _ = json.Marshal(m["id"])
	p.send(`{"id":` + string(id) + `,"result":{}}`)
	if err := <-done; err != nil {
		t.Fatalf("after a timeout: %v", err)
	}
}

// A call's limit is the other side's silence, not a total time: an answer
// that comes after a stream lasting five limits (session/load's replay),
// sent slowly, or read at once and handed slowly to the handler, resolves
// its call. The limit is short, so the test does not depend on how fast
// the machine is.
func TestCallTimeoutIsSilence(t *testing.T) {
	const limit = 200 * time.Millisecond
	const notes = 20 // limit/4 apart: five limits in all
	for _, slowHandler := range []bool{false, true} {
		t.Run(fmt.Sprintf("slowHandler=%v", slowHandler), func(t *testing.T) {
			rec := newRecorder()
			if slowHandler {
				rec.onNote = func(context.Context, string) { time.Sleep(limit / 4) }
			}
			c, p := newPeer(t, Options{Timeout: limit, Handler: rec})
			done := make(chan error, 1)
			start := time.Now()
			go func() { done <- c.Call(context.Background(), "session/load", nil, nil) }()
			m := p.next()
			id, _ := json.Marshal(m["id"])
			for i := range notes {
				if !slowHandler {
					time.Sleep(limit / 4)
				}
				p.send(fmt.Sprintf(`{"method":"session/update","params":{"n":%d}}`, i))
			}
			p.send(`{"id":` + string(id) + `,"result":{}}`)
			if err := <-done; err != nil {
				t.Fatalf("after %v: %v", time.Since(start), err)
			}
			if n := len(rec.notesSoFar()); n != notes || time.Since(start) < notes*limit/4 {
				t.Fatalf("%d notifications in %v", n, time.Since(start))
			}
		})
	}
}

// A call whose stream stops fails one limit after the last thing the
// other side sent, not later.
func TestCallTimeoutAfterSilence(t *testing.T) {
	const limit = 200 * time.Millisecond
	c, p := newPeer(t, Options{Timeout: limit})
	done := make(chan error, 1)
	go func() { done <- c.Call(context.Background(), "session/load", nil, nil) }()
	p.next()
	for range 8 {
		time.Sleep(limit / 4)
		p.send(`{"method":"session/update","params":{}}`)
	}
	stopped := time.Now()
	if err := <-done; !errors.Is(err, ErrTimeout) {
		t.Fatalf("%v", err)
	}
	if took := time.Since(stopped); took < limit/2 || took > 5*limit {
		t.Fatalf("failed %v after the stream stopped", took)
	}
}

// Notifications and requests reach the handler in the order they were
// sent; a call the handler makes with its context is answered meanwhile;
// requests are answered with Reply or Fail (once), and without a handler
// with "method not found".
func TestHandlerOrderAndRequests(t *testing.T) {
	rec := newRecorder()
	c, p := newPeer(t, Options{Handler: rec})
	called := make(chan error, 1)
	rec.onNote = func(ctx context.Context, method string) {
		if method == "turn/started" {
			called <- c.Call(ctx, "thread/read", nil, nil)
		}
	}
	p.send(`{"method":"turn/started","params":{"n":1}}`)
	m := p.next() // the handler's call, made before what follows is handed over
	id, _ := json.Marshal(m["id"])
	p.send(`{"method":"item/started","params":{"n":2}}`)
	p.send(`{"id":"srv-1","method":"item/commandExecution/requestApproval","params":{"n":3}}`)
	p.send(`{"id":` + string(id) + `,"result":{}}`)
	if err := <-called; err != nil {
		t.Fatal(err)
	}
	var req *Request
	select {
	case req = <-rec.reqs:
	case <-time.After(5 * time.Second):
		t.Fatal("no request")
	}
	if notes := rec.notesSoFar(); len(notes) != 2 || notes[0] != `turn/started {"n":1}` || notes[1] != `item/started {"n":2}` {
		t.Fatalf("%q", notes)
	}
	if req.Method != "item/commandExecution/requestApproval" || string(req.Params) != `{"n":3}` {
		t.Fatalf("%+v", req)
	}
	if err := req.Reply(map[string]string{"decision": "accept"}); err != nil {
		t.Fatal(err)
	}
	if err := req.Fail(CodeInternalError, "again"); err == nil {
		t.Fatal("answered twice")
	}
	m = p.next()
	if m["id"] != "srv-1" || m["result"].(map[string]any)["decision"] != "accept" {
		t.Fatalf("%v", m)
	}

	bare, p2 := newPeer(t, Options{})
	_ = bare
	p2.send(`{"id":7,"method":"attestation/generate","params":{}}`)
	m = p2.next()
	if m["id"] != float64(7) || m["error"].(map[string]any)["code"] != float64(CodeMethodNotFound) {
		t.Fatalf("%v", m)
	}
}

// A message of 1 MiB and more crosses whole both ways.
func TestLargeMessages(t *testing.T) {
	rec := newRecorder()
	c, p := newPeer(t, Options{Handler: rec})
	big := strings.Repeat("ñ\"\\\n", 1<<18) // 1.25 MiB of text, ~2 MiB escaped
	done := make(chan error, 1)
	var res struct {
		Text string `json:"text"`
	}
	go func() { done <- c.Call(context.Background(), "turn/start", map[string]string{"text": big}, &res) }()
	m := p.next()
	if m["params"].(map[string]any)["text"] != big {
		t.Fatal("the request's text changed")
	}
	id, _ := json.Marshal(m["id"])
	answer, _ := json.Marshal(map[string]any{"id": json.RawMessage(id), "result": map[string]string{"text": big}})
	p.send(string(answer))
	if err := <-done; err != nil || res.Text != big {
		t.Fatalf("%v, %d bytes back", err, len(res.Text))
	}
	note, _ := json.Marshal(map[string]any{"method": "item/completed", "params": map[string]string{"text": big}})
	p.send(string(note))
	waitFor(t, "the large notification", func() bool { return len(rec.notesSoFar()) == 1 })
}

// Edge cases: a line that is not JSON-RPC and a message over the limit are
// logged and ignored; what follows is read.
func TestBadLinesAreLoggedAndIgnored(t *testing.T) {
	var log logBuffer
	rec := newRecorder()
	_, p := newPeer(t, Options{Handler: rec, Logger: log.logger(), MaxMessage: 1024})
	p.send(`Welcome to zsh`)
	p.send(`{"jsonrpc":"2.0"}`)
	p.send(``)
	p.send(`{"method":"x","params":"` + strings.Repeat("a", 5000) + `"}`)
	p.send(`{"method":"turn/started","params":{}}`)
	waitFor(t, "the good notification", func() bool { return len(rec.notesSoFar()) == 1 })
	if notes := rec.notesSoFar(); notes[0] != "turn/started {}" {
		t.Fatalf("%q", notes)
	}
	out := log.String()
	for _, want := range []string{"line that is not JSON-RPC", "message that is not JSON-RPC", "over the size limit"} {
		if !strings.Contains(out, want) {
			t.Errorf("log without %q:\n%s", want, out)
		}
	}
}

// When the input ends (the process exited), Done closes, the calls
// waiting and every later call fail with ErrClosed, and what was read
// before still reaches the handler.
func TestInputEnd(t *testing.T) {
	rec := newRecorder()
	c, p := newPeer(t, Options{Handler: rec})
	done := make(chan error, 1)
	go func() { done <- c.Call(context.Background(), "turn/start", nil, nil) }()
	p.next()
	p.send(`{"method":"turn/started","params":{}}`)
	p.out.Close()
	if err := <-done; !errors.Is(err, ErrClosed) {
		t.Fatalf("%v", err)
	}
	<-c.Done()
	<-c.Served()
	if c.Err() != nil {
		t.Fatalf("EOF is no error: %v", c.Err())
	}
	if len(rec.notesSoFar()) != 1 {
		t.Fatal("a notification read before the end was lost")
	}
	if err := c.Call(context.Background(), "x", nil, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("%v", err)
	}
}

// LogLines logs a stream's lines, cutting a long one, until it ends.
func TestLogLines(t *testing.T) {
	var log logBuffer
	in := "first\n" + strings.Repeat("x", 3*maxLogLine) + "\nlast"
	LogLines(strings.NewReader(in), log.logger(), "agent stderr", nil)
	out := log.String()
	if !strings.Contains(out, "line=first") || !strings.Contains(out, "line=last") || !strings.Contains(out, "cut=true") {
		t.Fatalf("%s", out)
	}
	if strings.Count(out, "agent stderr") != 3 {
		t.Fatalf("%s", out)
	}
}

// With a mask, every line is logged with the secrets masked.
func TestLogLinesMasked(t *testing.T) {
	var log logBuffer
	mask := strings.NewReplacer("s3cr3t-value", "[secret]")
	LogLines(strings.NewReader(`DEBUG thread/start {"env":{"TOKEN":"s3cr3t-value"}}`+"\nplain\n"), log.logger(), "agent stderr", mask)
	out := log.String()
	if strings.Contains(out, "s3cr3t-value") || !strings.Contains(out, "[secret]") || !strings.Contains(out, "line=plain") {
		t.Fatalf("%s", out)
	}
}

// A message dropped for its size is answered from its start: a
// request of the server gets an invalid-request error, a response fails
// its call at once (not after its time limit).
func TestOversizeMessagesAnswered(t *testing.T) {
	var log logBuffer
	c, p := newPeer(t, Options{Logger: log.logger(), MaxMessage: 1024})
	big := `"` + strings.Repeat("a", 5000) + `"`
	p.send(`{"method":"item/tool/requestUserInput","id":7,"params":{"x":` + big + `}}`)
	m := p.next()
	errObj, _ := m["error"].(map[string]any)
	if m["id"] != float64(7) || errObj == nil || errObj["code"] != float64(CodeInvalidRequest) {
		t.Fatalf("answer %v", m)
	}

	done := make(chan error, 1)
	go func() { done <- c.Call(context.Background(), "thread/read", nil, nil) }()
	call := p.next()
	id, _ := json.Marshal(call["id"])
	p.send(`{"id":` + string(id) + `,"result":{"thread":` + big + `}}`)
	select {
	case err := <-done:
		var rpcErr *Error
		if !errors.As(err, &rpcErr) || rpcErr.Code != CodeInvalidRequest {
			t.Fatalf("call: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call waits for a response that was dropped")
	}

	// A notification too large is only logged; the connection goes on.
	p.send(`{"method":"item/agentMessage/delta","params":{"delta":` + big + `}}`)
	go func() { done <- c.Call(context.Background(), "x", nil, nil) }()
	if m := p.next(); m["method"] != "x" {
		t.Fatalf("next written %v", m)
	}
}

func TestHeadOf(t *testing.T) {
	for _, tc := range []struct {
		head, id, method string
	}{
		{`{"id":3,"method":"a/b","params":{"x":"trunc`, "3", "a/b"},
		{`{"method":"a/b","id":"s-1","params":`, `"s-1"`, "a/b"},
		{`{"jsonrpc":"2.0","id":4,"result":{"trunc`, "4", ""},
		{`{"method":"n","params":{"x`, "", "n"},
		{`{"params":{"id":5},"id":6`, "", ""},
		{`not json`, "", ""},
	} {
		id, method := headOf([]byte(tc.head))
		if string(id) != tc.id || method != tc.method {
			t.Errorf("headOf(%s) = %s %q, want %s %q", tc.head, id, method, tc.id, tc.method)
		}
	}
}

// gated is a handler whose every notification and request (but "pad")
// waits for release; handled counts those it finished.
type gated struct {
	release chan struct{}
	mu      sync.Mutex
	handled []string
}

func newGated() *gated { return &gated{release: make(chan struct{})} }

func (g *gated) Notification(_ context.Context, method string, _ json.RawMessage) {
	if method == "pad" {
		return
	}
	<-g.release
	g.mu.Lock()
	g.handled = append(g.handled, method)
	g.mu.Unlock()
}

func (g *gated) Request(_ context.Context, req *Request) {
	<-g.release
	g.mu.Lock()
	g.handled = append(g.handled, "request "+req.Method)
	g.mu.Unlock()
	_ = req.Reply(struct{}{})
}

func (g *gated) soFar() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.handled...)
}

// padding is a notification longer than the connection's read buffer:
// once the peer's write of it returns, the reader has taken every line
// before it, so whatever it does with an answer is done.
func padding() string {
	return `{"method":"pad","params":"` + strings.Repeat("p", 256<<10) + `"}`
}

// A call returns only once the handler got every notification and request
// the peer wrote before its answer, even when the handler is slow and all
// of it comes in one write: the answer waits for them in the queue.
func TestCallWaitsForWhatCameBefore(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before []string
		want   []string
	}{
		{"notifications", []string{
			`{"method":"n1","params":{}}`, `{"method":"n2","params":{}}`, `{"method":"n3","params":{}}`,
			`{"method":"n4","params":{}}`, `{"method":"n5","params":{}}`,
		}, []string{"n1", "n2", "n3", "n4", "n5"}},
		{"request", []string{`{"id":"srv-1","method":"session/request_permission","params":{}}`}, []string{"request session/request_permission"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGated()
			c, p := newPeer(t, Options{Handler: g})
			type outcome struct {
				err     error
				handled []string
			}
			done := make(chan outcome, 1)
			go func() {
				err := c.Call(context.Background(), "session/prompt", nil, nil)
				done <- outcome{err, g.soFar()}
			}()
			m := p.next()
			id, _ := json.Marshal(m["id"])
			batch := strings.Join(append(append([]string(nil), tc.before...), `{"id":`+string(id)+`,"result":{}}`, padding()), "\n")
			p.send(batch)
			// The reader took the answer; the handler waits on the first
			// message: the call must still be waiting for its answer.
			c.mu.Lock()
			_, waiting := c.pending[string(id)] // a number
			c.mu.Unlock()
			if !waiting {
				t.Fatalf("the answer resolved its call while the handler had handled %q of %q", g.soFar(), tc.want)
			}
			close(g.release)
			o := <-done
			if o.err != nil {
				t.Fatal(o.err)
			}
			if strings.Join(o.handled, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("the call returned with %q handled, want %q", o.handled, tc.want)
			}
		})
	}
}

// echo is a handler that calls the connection with its context from
// Notification ("call") and from Request, and records what it got.
type echo struct {
	c     *Conn
	mu    sync.Mutex
	got   []string
	calls chan error
}

func (e *echo) Notification(ctx context.Context, method string, _ json.RawMessage) {
	e.mu.Lock()
	e.got = append(e.got, method)
	e.mu.Unlock()
	if method == "call" {
		e.calls <- e.c.Call(ctx, "from/notification", nil, nil)
	}
}

func (e *echo) Request(ctx context.Context, req *Request) {
	e.mu.Lock()
	e.got = append(e.got, "request "+req.Method)
	e.mu.Unlock()
	err := e.c.Call(ctx, "from/request", nil, nil)
	e.calls <- err
	_ = req.Reply(struct{}{})
}

func (e *echo) soFar() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.got...)
}

// A call the handler makes with its context, from a notification and from
// a request, completes when the peer answers it, ahead of what the peer
// wrote before that answer (handed to the handler once it returns); the
// connection goes on serving; nothing deadlocks.
func TestHandlerSideCalls(t *testing.T) {
	e := &echo{calls: make(chan error, 2)}
	c, p := newPeer(t, Options{Handler: e})
	e.c = c

	p.send(`{"method":"call","params":{}}`)
	m := p.next()
	if m["method"] != "from/notification" {
		t.Fatalf("%v", m)
	}
	id, _ := json.Marshal(m["id"])
	p.send(`{"method":"after","params":{}}` + "\n" + `{"id":` + string(id) + `,"result":{}}`)
	if err := <-e.calls; err != nil {
		t.Fatalf("call from the notification: %v", err)
	}

	p.send(`{"id":"srv-1","method":"fs/read_text_file","params":{}}`)
	m = p.next()
	if m["method"] != "from/request" {
		t.Fatalf("%v", m)
	}
	id, _ = json.Marshal(m["id"])
	p.send(`{"id":` + string(id) + `,"result":{}}`)
	if err := <-e.calls; err != nil {
		t.Fatalf("call from the request: %v", err)
	}
	if m := p.next(); m["id"] != "srv-1" {
		t.Fatalf("the request's answer: %v", m)
	}

	// The connection goes on: an ordered call after them returns, with
	// everything before its answer handled.
	done := make(chan error, 1)
	go func() { done <- c.Call(context.Background(), "x", nil, nil) }()
	m = p.next()
	id, _ = json.Marshal(m["id"])
	p.send(`{"method":"last","params":{}}` + "\n" + `{"id":` + string(id) + `,"result":{}}`)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(e.soFar(), ","); got != "call,after,request fs/read_text_file,last" {
		t.Fatalf("handled %s", got)
	}
}

// A handler-side call fails with ErrClosed when the input ends, though the
// handler (the one waiting) has not returned, so Served has not come.
func TestHandlerSideCallAtTheEnd(t *testing.T) {
	e := &echo{calls: make(chan error, 1)}
	c, p := newPeer(t, Options{Handler: e})
	e.c = c
	p.send(`{"method":"call","params":{}}`)
	p.next()
	p.out.Close()
	if err := <-e.calls; !errors.Is(err, ErrClosed) {
		t.Fatalf("%v", err)
	}
	<-c.Served()
}

// Edge case: the input ends with messages still queued behind a slow
// handler; they are handed over, and a call whose answer was read before
// the end still gets it; a call with no answer fails with ErrClosed only
// after that.
func TestQueueHandedOverAtTheEnd(t *testing.T) {
	g := newGated()
	c, p := newPeer(t, Options{Handler: g})
	answered, unanswered := make(chan error, 1), make(chan error, 1)
	go func() { answered <- c.Call(context.Background(), "a", nil, nil) }()
	a := p.next()
	go func() { unanswered <- c.Call(context.Background(), "b", nil, nil) }()
	p.next()
	id, _ := json.Marshal(a["id"])
	p.send(`{"method":"n1","params":{}}` + "\n" + `{"id":` + string(id) + `,"result":{}}`)
	p.out.Close()
	<-c.Done()
	close(g.release)
	if err := <-answered; err != nil {
		t.Fatalf("a call answered before the end: %v", err)
	}
	if err := <-unanswered; !errors.Is(err, ErrClosed) {
		t.Fatalf("a call never answered: %v", err)
	}
	<-c.Served()
	if got := g.soFar(); len(got) != 1 || got[0] != "n1" {
		t.Fatalf("handled %q", got)
	}
}

// Edge case: an answer too large fails its call at its place, after what
// came before it, not after the call's time limit.
func TestOversizeAnswerInOrder(t *testing.T) {
	g := newGated()
	c, p := newPeer(t, Options{Handler: g, MaxMessage: 1024})
	type outcome struct {
		err     error
		handled []string
	}
	done := make(chan outcome, 1)
	go func() {
		err := c.Call(context.Background(), "thread/read", nil, nil)
		done <- outcome{err, g.soFar()}
	}()
	m := p.next()
	id, _ := json.Marshal(m["id"])
	p.send(`{"method":"n1","params":{}}` + "\n" + `{"id":` + string(id) + `,"result":"` + strings.Repeat("a", 5000) + `"}`)
	close(g.release)
	o := <-done
	var rpcErr *Error
	if !errors.As(o.err, &rpcErr) || rpcErr.Code != CodeInvalidRequest {
		t.Fatalf("%v", o.err)
	}
	if len(o.handled) != 1 {
		t.Fatalf("handled %q before the too-large answer", o.handled)
	}
}
