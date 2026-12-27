// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package devservertest runs the test development server
// (internal/testutil/devserver) as a process of its own, the way the user
// runs one: its sockets belong to another process than the test's, so the
// engine's rule sees a user's server and not its own.
//
// A package whose tests call Start has
//
//	func TestMain(m *testing.M) { testbin.Main(m) }
package devservertest

import (
	"bufio"
	"encoding/json"
	"io"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/testbin"
)

// Server is a running devserver.
type Server struct {
	// PagePort is the page's port (P), APIPort the API's (Q).
	PagePort int `json:"page_port"`
	APIPort  int `json:"api_port"`
}

// Page is "localhost:P", the page's target.
func (s Server) Page() string { return "localhost:" + strconv.Itoa(s.PagePort) }

// API is "localhost:Q", the API's target.
func (s Server) API() string { return "localhost:" + strconv.Itoa(s.APIPort) }

// Build compiles the devserver once per test binary and returns its path.
func Build(t testing.TB) string {
	t.Helper()
	return testbin.Build(t, "devserver", "devserver", "koecode.ai/engine/internal/testutil/devserver")
}

// Start runs the devserver with flags (-bind, -page-port, -api-port) and
// returns its ports once it listens; the test's end stops it.
func Start(t testing.TB, flags ...string) Server {
	t.Helper()
	cmd := exec.Command(Build(t), flags...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = &testWriter{t: t}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stdin.Close() // its end stops the server
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	line := make(chan string, 1)
	go func() {
		r := bufio.NewReader(stdout)
		l, _ := r.ReadString('\n')
		line <- l
		_, _ = io.Copy(io.Discard, r)
	}()
	var s Server
	select {
	case l := <-line:
		if err := json.Unmarshal([]byte(l), &s); err != nil || s.PagePort == 0 || s.APIPort == 0 {
			t.Fatalf("devserver's first line %q: %v", l, err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("devserver did not start")
	}
	return s
}

// testWriter logs the devserver's stderr in the test's log.
type testWriter struct{ t testing.TB }

func (w *testWriter) Write(p []byte) (int, error) {
	w.t.Logf("devserver: %s", p)
	return len(p), nil
}
