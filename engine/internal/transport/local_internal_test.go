// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// A local peer of the engine's user whose pid the engine cannot see (pid 0:
// SO_PEERCRED's answer on Linux for a peer in a pid namespace the engine's
// cannot see) is refused before any byte is read, not taken for cli: no
// session, job or project check can judge it. A peer with its pid is
// accepted.
func TestLocalPeerWithoutPIDIsRefused(t *testing.T) {
	var mu sync.Mutex
	hidePID := true
	old := peerCredentials
	peerCredentials = func(c net.Conn) (platform.PeerCred, error) {
		cred, err := old(c)
		mu.Lock()
		defer mu.Unlock()
		if hidePID {
			cred.PID, cred.AuditToken = 0, nil
		}
		return cred, err
	}
	t.Cleanup(func() { peerCredentials = old })

	// A short folder: a Unix socket path must fit in 104 bytes.
	dir, err := os.MkdirTemp("", "koe-pid0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var log bytes.Buffer
	var logMu sync.Mutex
	srv := &Server{log: slog.New(slog.NewTextHandler(lockedWriter{&logMu, &log}, nil))}
	l, err := srv.ListenUnix(filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Conn, 2)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()

	hidden, err := platform.DialLocal(context.Background(), filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer hidden.Close()
	_ = hidden.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := hidden.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("the peer without a pid was not closed: read %v", err)
	}
	select {
	case c := <-accepted:
		c.Close()
		t.Fatal("the peer without a pid was accepted")
	default:
	}
	logMu.Lock()
	got := log.String()
	logMu.Unlock()
	if !strings.Contains(got, "local client whose pid the engine cannot see, rejected") {
		t.Errorf("the log does not say why:\n%s", got)
	}

	mu.Lock()
	hidePID = false
	mu.Unlock()
	seen, err := platform.DialLocal(context.Background(), filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer seen.Close()
	select {
	case c := <-accepted:
		lc := c.(*localConn)
		if lc.cred.PID != os.Getpid() || lc.start == 0 {
			t.Errorf("accepted with pid %d, start %d; want this process's", lc.cred.PID, lc.start)
		}
		c.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("a peer with its pid was not accepted")
	}
}

// A local peer that hung up before the accept (platform.ErrPeerGone: a probe
// of whether an engine answers, which connects and closes) is closed like
// any refused peer, and the log does not take it for one whose pid is
// hidden: it says it hung up, at debug level.
func TestLocalPeerThatHungUpIsClosedQuietly(t *testing.T) {
	old := peerCredentials
	peerCredentials = func(c net.Conn) (platform.PeerCred, error) {
		return platform.PeerCred{UID: os.Getuid()}, platform.ErrPeerGone
	}
	t.Cleanup(func() { peerCredentials = old })

	// A short folder: a Unix socket path must fit in 104 bytes.
	dir, err := os.MkdirTemp("", "koe-gone")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	var log bytes.Buffer
	var logMu sync.Mutex
	handler := slog.NewTextHandler(lockedWriter{&logMu, &log}, &slog.HandlerOptions{Level: slog.LevelDebug})
	srv := &Server{log: slog.New(handler)}
	l, err := srv.ListenUnix(filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			accepted <- c
		}
	}()

	c, err := platform.DialLocal(context.Background(), filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("the peer that hung up was not closed: read %v", err)
	}
	select {
	case c := <-accepted:
		c.Close()
		t.Fatal("the peer that hung up was accepted")
	default:
	}
	logMu.Lock()
	got := log.String()
	logMu.Unlock()
	if !strings.Contains(got, "level=DEBUG") || !strings.Contains(got, "local client hung up before it was accepted") {
		t.Errorf("the log does not say the peer hung up, at debug level:\n%s", got)
	}
	if strings.Contains(got, "cannot see") || strings.Contains(got, "level=WARN") {
		t.Errorf("a peer that hung up is logged as a warning:\n%s", got)
	}
}

// lockedWriter serializes the log's writes from the accept loop.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}
