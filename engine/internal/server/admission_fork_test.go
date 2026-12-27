// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package server_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/term"
)

// These tests are of fork, which Windows lacks: a process there cannot
// hand on its connection by forking (admission_test.go has the rest).

// forkClient connects to the engine's socket and, in mode fork, forks and
// lets the process that connected exit before the child sends the upgrade.
// It writes what the engine answered (nothing when it dropped the
// connection) to argv[2], once it has the auth_status or a close for a
// project process. The engine may drop a forked child's connection before
// the upgrade (its accept already found the process that connected gone,
// on a loaded machine): the upgrade's send then fails, and that is an
// empty answer too.
const forkClient = `
import os, socket, sys, time, base64
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.connect(sys.argv[1])
if sys.argv[3] == "fork":
    if os.fork() != 0:
        os._exit(0)
    time.sleep(0.5)
key = base64.b64encode(os.urandom(16)).decode()
data = b""
deadline = time.time() + 5
s.settimeout(5)
try:
    s.sendall(("GET / HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n" % key).encode())
except OSError:
    deadline = 0
while time.time() < deadline and b"authenticated" not in data and b"project_process" not in data:
    try:
        chunk = s.recv(65536)
    except OSError:
        break
    if not chunk:
        break
    data += chunk
open(sys.argv[2] + ".tmp", "wb").write(data)
os.rename(sys.argv[2] + ".tmp", sys.argv[2])
`

// A process of a session that connects, forks and exits leaves its child
// a connection the engine accepted for a process now gone: it is dropped,
// not admitted as cli. Connecting directly still gets the session role.
func TestLocalAdmissionFailsClosedWhenThePeerIsGone(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not found")
	}
	h := host.New(host.Config{})
	f := newFixture(t, ownersOf(h))
	dir := t.TempDir()
	script := filepath.Join(dir, "c.py")
	if err := os.WriteFile(script, []byte(forkClient), 0o600); err != nil {
		t.Fatal(err)
	}
	owner := host.SessionOwner("sess-1")
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.CloseOwner(t.Context(), owner) })
	// sh stays as the terminal's leader: the forked child is not hung up
	// when the python that connected exits.
	answer := func(mode string) string {
		out := filepath.Join(dir, mode+".out")
		if _, err := h.Start(owner, "agent-"+mode, term.Spec{Path: "sh", Args: []string{"-c", `python3 "$0" "$1" "$2" "$3"; sleep 8`, script, f.socket, out, mode}}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if b, err := os.ReadFile(out); err == nil {
				return string(b)
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%s: the client wrote nothing", mode)
		return ""
	}
	if got := answer("direct"); !strings.Contains(got, "session_process") {
		t.Errorf("direct: %q, want auth_status with reason session_process", got)
	}
	if got := answer("fork"); strings.Contains(got, "auth_status") {
		t.Errorf("fork: the engine admitted the connection of a process now gone: %q", got)
	}
}
