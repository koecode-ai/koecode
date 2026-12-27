// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"sync"

	"koecode.ai/engine/internal/loopback"
)

// Stream names one of a server's output streams.
type Stream int

// A server's output streams.
const (
	Stderr Stream = iota
	Stdout
)

// String is the stream's name, as the log names it.
func (s Stream) String() string {
	if s == Stdout {
		return "stdout"
	}
	return "stderr"
}

// ErrNotListening is a server whose listening stream ended before it
// printed its listening line (ServerOptions.Listening): it ended, or
// closed that stream, before it listened.
var ErrNotListening = errors.New("the server ended before it said where it listens")

// listenLine is the wait for a server's listening line: fed with each
// complete line of its stream by the reader that logs it, and told when
// the stream ends. The first line that matches gives the address (the
// pattern's first submatch); later ones are ignored. Nothing of the
// output is kept.
type listenLine struct {
	re *regexp.Regexp
	// heardAt, when set, is told the address as soon as a line gives it,
	// on the stream's reader.
	heardAt func(addr string)

	mu    sync.Mutex
	addr  string
	heard chan struct{} // closed once a line matched
	ended chan struct{} // closed once the stream ended
}

func newListenLine(re *regexp.Regexp) *listenLine {
	return &listenLine{re: re, heard: make(chan struct{}), ended: make(chan struct{})}
}

// line is jsonrpc.LogLinesTo's hook: one complete line of the stream.
func (l *listenLine) line(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.addr != "" {
		return
	}
	if m := l.re.FindStringSubmatch(s); len(m) > 1 && m[1] != "" {
		l.addr = m[1]
		if l.heardAt != nil {
			l.heardAt(l.addr)
		}
		close(l.heard)
	}
}

// end tells that the stream ended: everything the server wrote on it was
// read.
func (l *listenLine) end() { close(l.ended) }

// wait returns the address once a line matched. When the stream ends
// first it waits for exited (the stream of a server that ends closes as
// it exits, and Piped ends what is left of its tree then) and returns
// ErrNotListening with the exit status code() gives; when ctx ends first
// it returns ctx's error.
func (l *listenLine) wait(ctx context.Context, exited <-chan struct{}, code func() int) (string, error) {
	// A line read just before the stream ended wins over its end: both
	// may be ready when the select below runs.
	select {
	case <-l.heard:
		return l.address(), nil
	default:
	}
	select {
	case <-l.heard:
		return l.address(), nil
	case <-l.ended:
		select {
		case <-l.heard:
			return l.address(), nil
		default:
		}
		select {
		case <-exited:
			return "", fmt.Errorf("%w (exit status %d)", ErrNotListening, code())
		case <-ctx.Done():
			return "", fmt.Errorf("%w: %w", ErrNotListening, ctx.Err())
		}
	case <-ctx.Done():
		return "", fmt.Errorf("no listening line: %w", ctx.Err())
	}
}

func (l *listenLine) address() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.addr
}

// Listening waits for the address of the server's listening line
// (ServerOptions.Listening on ServerOptions.ListenOn), read from its
// stream as the stream is read: however much it printed before, a line
// split over several writes is taken once it is whole. It fails with
// ErrNotListening, the exit status in its text, when the stream ends
// without the line, and with ctx's error when ctx ends first (the caller
// bounds it with its StartTimeout and stops the server, Abort). It never
// polls. A server started without a pattern has no listening line: it
// fails at once.
func (s *Server) Listening(ctx context.Context) (string, error) {
	if s.listen == nil {
		return "", errors.New("the server was started without a listening line")
	}
	return s.listen.wait(ctx, s.Proc.Exited(), s.Proc.ExitCode)
}

// keepPort reserves the port of a server's listening address among the
// engine's kept ports (loopback.EngineReserved) until exited closes: a
// server the engine starts is the engine's, so no loopback tunnel ever
// reaches it, whatever agent it is (OpenCode, Codex, any later one with a
// listening line). An address without a port keeps nothing.
func keepPort(keep *loopback.Reserved, addr string, exited <-chan struct{}) {
	port := portOf(addr)
	if port == 0 {
		return
	}
	release := keep.Keep(port)
	go func() {
		<-exited
		release()
	}()
}

// portOf is the port of a listening address, a URL (http://127.0.0.1:p,
// ws://127.0.0.1:p) or a host:port; 0 when it has none.
func portOf(addr string) int {
	hostport := addr
	if u, err := url.Parse(addr); err == nil && u.Host != "" {
		hostport = u.Host
	}
	_, p, err := net.SplitHostPort(hostport)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(p)
	if err != nil || n <= 0 || n > 65535 {
		return 0
	}
	return n
}
