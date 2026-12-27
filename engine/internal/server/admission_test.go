// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/term"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

// envAdmissionClient, set to "<local address>|<file>", makes the test
// binary the admission client (admissionClient) instead of the tests.
const envAdmissionClient = "KOECODE_TEST_ADMISSION_CLIENT"

// admissionClient connects to the engine's local address, asks for the
// upgrade, and writes what the engine answered to the file (nothing when
// it dropped the connection) once it has the auth_status or a close for a
// project process, or after 5 s.
func admissionClient(arg string) error {
	addr, out, _ := strings.Cut(arg, "|")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := platform.DialLocal(ctx, addr)
	if err != nil {
		return err
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	_ = c.SetDeadline(deadline)
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	var data []byte
	_, err = fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		base64.StdEncoding.EncodeToString(key))
	buf := make([]byte, 64<<10)
	for err == nil && !bytes.Contains(data, []byte("authenticated")) && !bytes.Contains(data, []byte("project_process")) {
		var n int
		n, err = c.Read(buf)
		data = append(data, buf[:n]...)
	}
	if err := os.WriteFile(out+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(out+".tmp", out)
}

// connectFrom starts, under owner in h, a process whose grandchild is
// admissionClient for f's engine, and returns what it was answered. The
// leader and its child are fakecli; the grandchild is this test binary.
func connectFrom(t *testing.T, h *host.Host, owner host.Owner, f *fixture) string {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "answer")
	child := fakecli.Write(t, filepath.Join(dir, "child"), fakecli.Spec{Spawn: []string{os.Args[0]}, HoldMS: 8000})
	leader := fakecli.Write(t, filepath.Join(dir, "leader"), fakecli.Spec{Spawn: []string{child}, HoldMS: 8000})
	env := append(os.Environ(), envAdmissionClient+"="+f.socket+"|"+out)
	if _, err := h.Start(owner, "proc", term.Spec{Path: leader, Env: env}); err != nil {
		t.Fatal(err)
	}
	return answerIn(t, out)
}

// answerIn waits for the client's answer in out.
func answerIn(t *testing.T, out string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(out); err == nil {
			return string(b)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s: the client wrote nothing", out)
	return ""
}

// ownersOf is serve.go's admission over h: a session's process has the
// session role, a project's or a run's is refused.
func ownersOf(h *host.Host) func(*server.Config) {
	return func(c *server.Config) {
		c.SessionOf = func(pid int) (string, bool) {
			o, ok := h.OwnerOf(pid)
			if !ok || o.Kind != host.OwnerSession {
				return "", false
			}
			return o.ID, true
		}
		c.ProcessOf = func(pid int) (string, bool) {
			o, ok := h.OwnerOf(pid)
			if !ok || o.Kind == host.OwnerSession {
				return "", false
			}
			return string(o.Kind) + "/" + o.ID, true
		}
	}
}

// A session's process, and anything it starts, is admitted with the
// session role (auth_status says session_process).
func TestLocalAdmissionOfASessionsProcess(t *testing.T) {
	h := host.New(host.Config{})
	f := newFixture(t, ownersOf(h))
	owner := host.SessionOwner("sess-1")
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.CloseOwner(t.Context(), owner) })
	if got := connectFrom(t, h, owner, f); !strings.Contains(got, "session_process") {
		t.Errorf("%q, want auth_status with reason session_process", got)
	}
}

// A project process, and anything it starts, is refused on the local
// socket with the close reason project_process: an agent can define and
// start one, and must not reach the engine through it as cli. A process
// outside every owner is still cli.
func TestLocalAdmissionRefusesProjectProcesses(t *testing.T) {
	h := host.New(host.Config{})
	f := newFixture(t, ownersOf(h))
	for _, owner := range []host.Owner{host.ProjectOwner("proj-1"), {Kind: host.OwnerRun, ID: "run-1"}} {
		if err := h.Open(owner); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.CloseOwner(t.Context(), owner) })
		if got := connectFrom(t, h, owner, f); !strings.Contains(got, "project_process") || strings.Contains(got, "auth_status") {
			t.Errorf("%s: %q, want a close with reason project_process and no auth_status", owner.Kind, got)
		}
	}

	// The test itself belongs to no owner: cli, authenticated.
	out := filepath.Join(t.TempDir(), "cli")
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), envAdmissionClient+"="+f.socket+"|"+out)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if got := answerIn(t, out); !strings.Contains(got, "auth_status") || strings.Contains(got, "project_process") || strings.Contains(got, "session_process") {
		t.Errorf("cli: %q, want auth_status authenticated", got)
	}
}

// A process of a live plan agent's job (a run owner that
// JobOf knows), and anything it starts, is admitted with the session role
// (auth_status says session_process); a run whose job is not alive is
// still refused as a project process.
func TestLocalAdmissionAdmitsLivePlanAgents(t *testing.T) {
	h := host.New(host.Config{})
	live := map[string]bool{"job-1": true}
	f := newFixture(t, func(c *server.Config) {
		ownersOf(h)(c)
		c.JobOf = func(pid int) (string, bool) {
			o, ok := h.OwnerOf(pid)
			if !ok || o.Kind != host.OwnerRun || !live[o.ID] {
				return "", false
			}
			return o.ID, true
		}
	})
	for _, c := range []struct {
		job, want, not string
	}{
		{"job-1", "session_process", "project_process"},
		{"job-2", "project_process", "auth_status"},
	} {
		owner := host.Owner{Kind: host.OwnerRun, ID: c.job}
		if err := h.Open(owner); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.CloseOwner(t.Context(), owner) })
		if got := connectFrom(t, h, owner, f); !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("%s: %q, want %s", c.job, got, c.want)
		}
	}
}
