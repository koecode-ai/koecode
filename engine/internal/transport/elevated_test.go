// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/transport"
)

// unreadableProcs is the process table of an engine that may not open
// its client's process, as Windows refuses an engine without elevation
// the process of an elevated one.
type unreadableProcs struct{}

func (unreadableProcs) Info(int) (platform.ProcInfo, error) {
	return platform.ProcInfo{}, platform.ErrProcessDenied
}
func (unreadableProcs) Cgroup(int) string { return "" }

// goneProcs is the process table once the client's process exited.
type goneProcs struct{}

func (goneProcs) Info(int) (platform.ProcInfo, error) {
	return platform.ProcInfo{}, platform.ErrNoProcess
}
func (goneProcs) Cgroup(int) string { return "" }

// asElevated makes this process's local connections read as an elevated
// client's on Windows: Elevated, without its process.
func asElevated(t *testing.T) {
	transport.EditPeer(t, func(c platform.PeerCred) platform.PeerCred {
		c.Elevated, c.Proc = true, nil
		return c
	}, unreadableProcs{})
}

// dialRefused dials sock and checks that the engine admitted nothing and
// logged why.
func dialRefused(t *testing.T, h *echo, sock string, log *syncBuffer, why string) {
	t.Helper()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return platform.DialLocal(ctx, sock)
	}}
	ws, _, err := websocket.Dial(testutil.Context(t, 10*time.Second), "ws://koecode/",
		&websocket.DialOptions{HTTPClient: &http.Client{Transport: tr}})
	if err == nil {
		// The upgrade may be answered before the admission closes it.
		_, _, err = ws.Read(testutil.Context(t, 10*time.Second))
		ws.CloseNow()
		if err == nil {
			t.Fatal("the connection was served")
		}
	}
	select {
	case p := <-h.peers:
		t.Fatalf("admitted: %+v", p)
	case <-time.After(300 * time.Millisecond):
	}
	testutil.Eventually(t, "the refusal's log line", 5*time.Second, func() bool {
		return strings.Contains(log.String(), why)
	})
}

// An elevated client of another user is refused as any other user is.
func TestElevatedClientOfAnotherUserIsRefused(t *testing.T) {
	transport.EditPeer(t, func(c platform.PeerCred) platform.PeerCred {
		c.Elevated, c.Proc, c.SID, c.UID = true, nil, "S-1-5-18", c.UID+1
		return c
	}, unreadableProcs{})
	h, sock, _, log := newServerWith(t, nil)
	dialRefused(t, h, sock, log, "local client of another user, rejected")
}

// An elevated client whose pid the engine can read when it admits it
// (its process exited, or the pid is now another process's) is not the
// client accepted, and is refused.
func TestElevatedClientGoneBeforeAdmissionIsRefused(t *testing.T) {
	transport.EditPeer(t, func(c platform.PeerCred) platform.PeerCred {
		c.Elevated, c.Proc = true, nil
		return c
	}, goneProcs{})
	h, sock, _, log := newServerWith(t, nil)
	dialRefused(t, h, sock, log, "local client whose process is gone, rejected")
}

// An elevated client of the engine's user (platform.PeerCred.Elevated),
// whose process the engine may not open, is admitted by its user and its
// pid: cli, or the session role when its pid is in a session's or a plan
// agent's job, or refused when it is a project's process.
func TestElevatedClientIsAdmittedByItsPID(t *testing.T) {
	self := func(pid int) bool { return pid == os.Getpid() }
	t.Run("cli", func(t *testing.T) {
		asElevated(t)
		h, sock, _, log := newServerWith(t, nil)
		dialUnixWith(t, sock, nil)
		if p := nextPeer(t, h); p.Principal.Role != rpc.RoleCLI || !p.Cred.Elevated {
			t.Errorf("peer %+v, want an elevated cli", p)
		}
		testutil.Eventually(t, "the admission's log line", 5*time.Second, func() bool {
			return strings.Contains(log.String(), "local client is elevated")
		})
	})
	t.Run("session", func(t *testing.T) {
		asElevated(t)
		h, sock, _, _ := newServerWith(t, func(c *transport.Config) {
			c.SessionOf = func(pid int) (string, bool) { return "s-1", self(pid) }
		})
		dialUnixWith(t, sock, nil)
		if p := nextPeer(t, h).Principal; p.Role != rpc.RoleSession || p.Session != "s-1" {
			t.Errorf("principal %+v, want session s-1", p)
		}
	})
	t.Run("plan agent", func(t *testing.T) {
		asElevated(t)
		h, sock, _, _ := newServerWith(t, func(c *transport.Config) {
			c.JobOf = func(pid int) (string, bool) { return "j-1", self(pid) }
		})
		dialUnixWith(t, sock, nil)
		if p := nextPeer(t, h).Principal; p.Role != rpc.RoleSession || p.Job != "j-1" {
			t.Errorf("principal %+v, want session with job j-1", p)
		}
	})
	t.Run("project process", func(t *testing.T) {
		asElevated(t)
		h, sock, _, _ := newServerWith(t, func(c *transport.Config) {
			c.ProcessOf = func(pid int) (string, bool) { return "process/p-1", self(pid) }
		})
		ws := dialUnixWith(t, sock, nil)
		_, _, err := ws.Read(testutil.Context(t, 10*time.Second))
		if websocket.CloseStatus(err) != websocket.StatusPolicyViolation || !strings.Contains(err.Error(), transport.CloseProjectProcess) {
			t.Fatalf("read %v, want a close %s", err, transport.CloseProjectProcess)
		}
		select {
		case p := <-h.peers:
			t.Errorf("a project process was admitted: %+v", p.Principal)
		default:
		}
	})
}

// A client that is not elevated is still judged by its process: one the
// engine cannot read is refused, as one that is gone.
func TestClientWhoseProcessCannotBeReadIsRefused(t *testing.T) {
	transport.EditPeer(t, func(c platform.PeerCred) platform.PeerCred {
		c.Proc = nil
		return c
	}, unreadableProcs{})
	h, sock, _, log := newServerWith(t, nil)
	dialRefused(t, h, sock, log, "local client whose process is gone, rejected")
}
