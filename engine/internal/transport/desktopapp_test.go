// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/transport"
)

// grantDesktopApp makes this system give desktop_app, or not, for the test:
// Linux's admission is judged on any system.
func grantDesktopApp(t *testing.T, on bool) {
	t.Helper()
	old := platform.GrantsDesktopApp
	platform.GrantsDesktopApp = on
	t.Cleanup(func() { platform.GrantsDesktopApp = old })
}

// syncBuffer is a log the server writes from its goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// newServerWith is newServer with the admission's config edited, its log
// kept, and a TLS listener too.
func newServerWith(t *testing.T, edit func(*transport.Config)) (h *echo, sock, addr string, log *syncBuffer) {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h = &echo{peers: make(chan transport.Peer, 4)}
	log = &syncBuffer{}
	cfg := transport.Config{Identity: id, Devices: devices, Handler: h, Logger: slog.New(slog.NewTextHandler(log, nil))}
	if edit != nil {
		edit(&cfg)
	}
	srv, err := transport.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sock = filepath.Join(testutil.SocketDir(t), "run", "koecode.sock")
	l, err := srv.ListenUnix(sock)
	if err != nil {
		t.Fatal(err)
	}
	tl, err := srv.ListenTLS("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(l)
	go srv.Serve(tl)
	t.Cleanup(func() { srv.Close() })
	return h, sock, tl.Addr().String(), log
}

// desktopHeader is what the desktop app sends with its upgrade.
func desktopHeader() http.Header {
	return http.Header{transport.HeaderClient: {transport.ClientDesktopApp}}
}

// dialUnixWith dials the local socket with header sent with the upgrade.
func dialUnixWith(t *testing.T, sock string, header http.Header) *websocket.Conn {
	t.Helper()
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return platform.DialLocal(ctx, sock)
	}}
	ws, _, err := websocket.Dial(testutil.Context(t, 10*time.Second), "ws://koecode/",
		&websocket.DialOptions{HTTPClient: &http.Client{Transport: tr}, HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	return ws
}

// The Koe-Client header on the local socket: on a system that gives the
// role (Linux), a client the admission found to be a cli and that declared
// itself the desktop app is desktop_app; it speaks as the user only when
// the engine runs with delegated cgroups. Without the header, with another
// value, or on a system that does not give it (macOS), the client stays
// cli.
func TestDesktopAppAdmission(t *testing.T) {
	for _, tc := range []struct {
		name           string
		grants         bool
		header         http.Header
		delegated      bool
		wantRole       rpc.Role
		wantUserOrigin bool
	}{
		{"linux, delegated cgroups", true, desktopHeader(), true, rpc.RoleDesktopApp, true},
		{"linux, no delegated cgroups", true, desktopHeader(), false, rpc.RoleDesktopApp, false},
		{"linux, no header", true, nil, true, rpc.RoleCLI, false},
		{"linux, another value", true, http.Header{transport.HeaderClient: {"mac_app"}}, true, rpc.RoleCLI, false},
		{"linux, the ClientKind's case changed", true, http.Header{transport.HeaderClient: {"Desktop-App"}}, true, rpc.RoleCLI, false},
		{"macos", false, desktopHeader(), true, rpc.RoleCLI, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			grantDesktopApp(t, tc.grants)
			h, sock, _, log := newServerWith(t, func(c *transport.Config) { c.DelegatedCgroups = tc.delegated })
			dialUnixWith(t, sock, tc.header)
			p := nextPeer(t, h)
			if p.Principal.Role != tc.wantRole || p.Principal.UserOrigin != tc.wantUserOrigin || !p.Principal.Local {
				t.Errorf("principal %+v, want role %s, user origin %v", p.Principal, tc.wantRole, tc.wantUserOrigin)
			}
			if tc.wantRole != rpc.RoleDesktopApp {
				if strings.Contains(log.String(), "is the desktop app") {
					t.Errorf("the log names a desktop app:\n%s", log)
				}
				return
			}
			// engine.log says who got the role: its pid, executable and
			// cgroup, and whether its words are the user's.
			testutil.Eventually(t, "the admission's log line", 5*time.Second, func() bool {
				return strings.Contains(log.String(), "local client is the desktop app")
			})
			line := ""
			for l := range strings.SplitSeq(log.String(), "\n") {
				if strings.Contains(l, "local client is the desktop app") {
					line = l
				}
			}
			for _, want := range []string{"pid=" + strconv.Itoa(os.Getpid()), "exe=", "cgroup=",
				"delegated_cgroups=" + strconv.FormatBool(tc.delegated), "user_origin=" + strconv.FormatBool(tc.wantUserOrigin)} {
				if !strings.Contains(line, want) {
					t.Errorf("log line %q lacks %q", line, want)
				}
			}
		})
	}
}

// A process of a session, of a plan agent's job or of a project that
// declares itself the desktop app gets what it gets today: the session
// role, or refused as a project process; never desktop_app.
func TestDesktopAppHeaderGivesNothingToTheEnginesProcesses(t *testing.T) {
	grantDesktopApp(t, true)
	self := func(pid int) bool { return pid == os.Getpid() }
	t.Run("session", func(t *testing.T) {
		h, sock, _, _ := newServerWith(t, func(c *transport.Config) {
			c.DelegatedCgroups = true
			c.SessionOf = func(pid int) (string, bool) { return "s-1", self(pid) }
		})
		dialUnixWith(t, sock, desktopHeader())
		if p := nextPeer(t, h).Principal; p.Role != rpc.RoleSession || p.Session != "s-1" || p.UserOrigin {
			t.Errorf("principal %+v, want session s-1", p)
		}
	})
	t.Run("plan agent", func(t *testing.T) {
		h, sock, _, _ := newServerWith(t, func(c *transport.Config) {
			c.DelegatedCgroups = true
			c.JobOf = func(pid int) (string, bool) { return "j-1", self(pid) }
		})
		dialUnixWith(t, sock, desktopHeader())
		if p := nextPeer(t, h).Principal; p.Role != rpc.RoleSession || p.Job != "j-1" || p.UserOrigin {
			t.Errorf("principal %+v, want session with job j-1", p)
		}
	})
	t.Run("project process", func(t *testing.T) {
		h, sock, _, _ := newServerWith(t, func(c *transport.Config) {
			c.DelegatedCgroups = true
			c.ProcessOf = func(pid int) (string, bool) { return "process/p-1", self(pid) }
		})
		ws := dialUnixWith(t, sock, desktopHeader())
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

// On TCP the header is ignored: the role is the certificate's. A client
// without one stays unauthenticated whatever it declares.
func TestDesktopAppHeaderIsIgnoredOnTCP(t *testing.T) {
	grantDesktopApp(t, true)
	h, _, addr, _ := newServerWith(t, func(c *transport.Config) { c.DelegatedCgroups = true })
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} //nolint:gosec // a test of the header, not of the pin
	ws, _, err := websocket.Dial(testutil.Context(t, 10*time.Second), "wss://"+addr+"/",
		&websocket.DialOptions{HTTPClient: &http.Client{Transport: tr}, HTTPHeader: desktopHeader()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	p := nextPeer(t, h)
	if p.Kind == transport.KindLocal || p.Principal.Role == rpc.RoleDesktopApp || p.Principal.UserOrigin {
		t.Errorf("peer %+v, principal %+v: a TCP client got the desktop app's role", p, p.Principal)
	}
}

// The system's value: Linux and Windows give desktop_app, macOS never does,
// in any build.
func TestGrantsDesktopAppBySystem(t *testing.T) {
	if want := runtime.GOOS == "linux" || runtime.GOOS == "windows"; platform.GrantsDesktopApp != want {
		t.Errorf("platform.GrantsDesktopApp = %v on this system, want %v", platform.GrantsDesktopApp, want)
	}
}
