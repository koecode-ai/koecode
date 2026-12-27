// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/testbin"
)

// testListening is a listening line on the loopback, as the providers'.
var testListening = regexp.MustCompile(`listening on (http://127\.0\.0\.1:[0-9]+)`)

// listenRig is a scripted stream read by the reader that logs it, feeding
// a listening wait, and a process whose exit the test decides.
type listenRig struct {
	t      *testing.T
	l      *listenLine
	w      *io.PipeWriter
	read   chan struct{} // closed once the reader returned
	exited chan struct{}
}

func newListenRig(t *testing.T) *listenRig {
	r, w := io.Pipe()
	rig := &listenRig{t: t, l: newListenLine(testListening), w: w, read: make(chan struct{}), exited: make(chan struct{})}
	go func() {
		defer close(rig.read)
		defer rig.l.end()
		jsonrpc.LogLinesTo(r, nil, "server stdout", nil, rig.l.line)
	}()
	t.Cleanup(func() { _ = w.Close() })
	return rig
}

// write writes s on the stream; it returns once the reader took it.
func (r *listenRig) write(s string) {
	r.t.Helper()
	if _, err := io.WriteString(r.w, s); err != nil {
		r.t.Fatal(err)
	}
}

// wait runs the wait in the background, its result on the channel.
type listenResult struct {
	addr string
	err  error
}

func (r *listenRig) wait(ctx context.Context) <-chan listenResult {
	ch := make(chan listenResult, 1)
	go func() {
		addr, err := r.l.wait(ctx, r.exited, func() int { return 7 })
		ch <- listenResult{addr, err}
	}()
	return ch
}

// result is the wait's result, within a test deadline.
func (r *listenRig) result(ch <-chan listenResult) listenResult {
	r.t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(5 * time.Second):
		r.t.Fatal("the listening wait did not return")
		return listenResult{}
	}
}

// pending checks the wait has not returned yet: the stream is synchronous
// (io.Pipe), so everything written so far was handed to the wait.
func (r *listenRig) pending(ch <-chan listenResult) {
	r.t.Helper()
	select {
	case res := <-ch:
		r.t.Fatalf("the wait returned %+v before the line was whole", res)
	default:
	}
}

// The line split over several writes is taken once it is whole, whatever
// was printed before it, also past any snapshot size; a line elsewhere
// than the loopback is not taken, nor a second one.
func TestListeningLineAsItIsRead(t *testing.T) {
	r := newListenRig(t)
	ch := r.wait(context.Background())
	r.write(strings.Repeat(strings.Repeat("x", 200)+"\n", 200))
	r.write("listening on http://10.0.0.1:80\n")
	r.write("opencode server listen")
	r.write("ing on http://127.0.0.1:")
	r.pending(ch)
	r.write("4096\n")
	r.write("listening on http://127.0.0.1:1\n")
	if res := r.result(ch); res.err != nil || res.addr != "http://127.0.0.1:4096" {
		t.Fatalf("wait: %+v, want the first loopback line's address", res)
	}
	if got := r.l.address(); got != "http://127.0.0.1:4096" {
		t.Fatalf("a second listening line changed the address to %q", got)
	}
}

// A line longer than the reader's limit is cut, never matched, even when
// its end looks like the listening line.
func TestListeningLineCutIsNotMatched(t *testing.T) {
	r := newListenRig(t)
	ch := r.wait(context.Background())
	r.write(strings.Repeat("x", 8<<10) + " listening on http://127.0.0.1:9\n")
	r.pending(ch)
	r.write("listening on http://127.0.0.1:10\n")
	if res := r.result(ch); res.addr != "http://127.0.0.1:10" {
		t.Fatalf("wait: %+v, want the whole line's address", res)
	}
}

// A stream that ends without the line fails the wait with
// ErrNotListening and the exit status, once the process exited; a line
// read just before the end still wins.
func TestListeningStreamEnds(t *testing.T) {
	t.Run("without the line", func(t *testing.T) {
		r := newListenRig(t)
		ch := r.wait(context.Background())
		r.write("error: cannot bind\n")
		_ = r.w.Close()
		<-r.read
		r.pending(ch)
		close(r.exited)
		res := r.result(ch)
		if !errors.Is(res.err, ErrNotListening) || !strings.Contains(res.err.Error(), "exit status 7") {
			t.Fatalf("wait: %+v, want ErrNotListening with the exit status", res)
		}
	})
	t.Run("line then end", func(t *testing.T) {
		r := newListenRig(t)
		r.write("listening on http://127.0.0.1:5\n")
		_ = r.w.Close()
		<-r.read
		close(r.exited)
		if res := r.result(r.wait(context.Background())); res.err != nil || res.addr != "http://127.0.0.1:5" {
			t.Fatalf("wait: %+v, want the address read before the end", res)
		}
	})
}

// The wait ends with its context: a start bound that ran out
// (StartTimeout, a deadline) or a cancelled open.
func TestListeningContextEnds(t *testing.T) {
	r := newListenRig(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now())
	defer cancel()
	res := r.result(r.wait(ctx))
	if !errors.Is(res.err, context.DeadlineExceeded) {
		t.Fatalf("wait: %+v, want the deadline", res)
	}
	ctx, cancel = context.WithCancel(context.Background())
	ch := r.wait(ctx)
	cancel()
	if res := r.result(ch); !errors.Is(res.err, context.Canceled) {
		t.Fatalf("wait: %+v, want the cancel", res)
	}
}

// envServer makes the test binary the server of
// TestStartServerListensOnItsStream, a program of every system: one that
// writes the address it listens on to stderr and another to stdout
// (serverListens), or the first to stderr, then that it cannot listen to
// stdout, and exits 3 (serverCannotListen).
const (
	envServer          = "KOECODE_AGENTKIT_TEST_SERVER"
	serverListens      = "listens"
	serverCannotListen = "cannot-listen"
)

func TestMain(m *testing.M) {
	switch os.Getenv(envServer) {
	case serverListens:
		fmt.Fprintln(os.Stderr, "listening on http://127.0.0.1:1")
		fmt.Println("listening on http://127.0.0.1:2")
		os.Exit(0)
	case serverCannotListen:
		fmt.Fprintln(os.Stderr, "listening on http://127.0.0.1:1")
		fmt.Println("cannot listen")
		os.Exit(3)
	}
	testbin.Main(m)
}

// pipedSpawner runs StartPiped for real; nothing else.
type pipedSpawner struct{ slotSpawner }

func (*pipedSpawner) StartPiped(_ string, spec term.Spec) (*term.Piped, error) {
	return term.StartPiped(spec, nil)
}

// A server started with a listening line on stdout is joined at the
// address of its stdout's line: a line on stderr, logged as the rest of
// it, is never matched; a server whose stream ends without the line fails
// with its exit status.
func TestStartServerListensOnItsStream(t *testing.T) {
	cfg := provider.SessionConfig{Cwd: t.TempDir(), Spawner: &pipedSpawner{}}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start := func(server string) *Server {
		t.Helper()
		opts := ServerOptions{Shell: "/bin/sh", OwnTransport: true, Listening: testListening, ListenOn: Stdout, SetEnv: []string{envServer + "=" + server}}
		s, err := StartServer(context.Background(), cfg, opts, term.Spec{Path: exe}, "Test", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Proc.Close() })
		return s
	}
	s := start(serverListens)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if addr, err := s.Listening(ctx); err != nil || addr != "http://127.0.0.1:2" {
		t.Fatalf("listening: %q %v, want stdout's address", addr, err)
	}
	s = start(serverCannotListen)
	if _, err := s.Listening(ctx); !errors.Is(err, ErrNotListening) || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("listening: %v, want ErrNotListening with exit status 3", err)
	}
	if !strings.Contains(s.StderrTail(), "127.0.0.1:1") {
		t.Fatalf("stderr %q, want its line logged and kept", s.StderrTail())
	}
}

// The port of a server's listening line is one of the engine's kept ports
// from the moment the line is read until the server exits, so no loopback
// tunnel reaches an agent's server (OpenCode's, Codex's, any other).
func TestListeningPortIsKeptWhileTheServerLives(t *testing.T) {
	keep := &loopback.Reserved{}
	r := newListenRig(t)
	r.l.heardAt = func(addr string) { keepPort(keep, addr, r.exited) }
	ch := r.wait(context.Background())
	r.write("listening on http://127.0.0.1:4096\n")
	if res := r.result(ch); res.err != nil {
		t.Fatal(res.err)
	}
	if !keep.Has(4096) {
		t.Fatal("the server's port is not kept once its listening line was read")
	}
	close(r.exited)
	deadline := time.Now().Add(5 * time.Second)
	for keep.Has(4096) {
		if time.Now().After(deadline) {
			t.Fatal("the server's port is still kept after it exited")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPortOf(t *testing.T) {
	for addr, want := range map[string]int{
		"http://127.0.0.1:4096": 4096,
		"ws://127.0.0.1:51234":  51234,
		"127.0.0.1:8080":        8080,
		"[::1]:5173":            5173,
		"http://127.0.0.1":      0,
		"ws://127.0.0.1:0":      0,
		"127.0.0.1:70000":       0,
		"nonsense":              0,
	} {
		if got := portOf(addr); got != want {
			t.Errorf("portOf(%q) = %d, want %d", addr, got, want)
		}
	}
}
