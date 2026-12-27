// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"

	"koecode.ai/engine/internal/testutil/derptest"
)

// idleChildEnv marks the test binary built with a short idle time.
const idleChildEnv = "KOECODE_TAILCAT_IDLE_CHILD"

// TestIdleClientComesBack: a client the server set aside for having no
// connection opens another with the same tunnel, as a desktop app's forward
// does after a quiet while, and one whose key was revoked meanwhile does
// not. Tailcat's idle time is fixed, so it runs in a test binary built with
// a shorter one (internal/testutil/shortidle).
func TestIdleClientComesBack(t *testing.T) {
	if os.Getenv(idleChildEnv) != "" {
		t.Skip("the child runs TestIdleClientChild")
	}
	t.Parallel()
	out, err := exec.Command("go", "run", "../testutil/shortidle", t.TempDir()).Output()
	if err != nil {
		t.Fatalf("shortidle: %v", err)
	}
	cmd := exec.Command("go", "test", "-count=1", "-timeout=3m", "-modfile", strings.TrimSpace(string(out)),
		"-run", "^TestIdleClientChild$", "-v", ".")
	cmd.Env = append(os.Environ(), idleChildEnv+"=1")
	b, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(b), "--- PASS: TestIdleClientChild") {
		t.Fatalf("child: %v\n%s", err, b)
	}
}

// TestIdleClientChild is TestIdleClientComesBack's child.
func TestIdleClientChild(t *testing.T) {
	if os.Getenv(idleChildEnv) == "" {
		t.Skip("run by TestIdleClientComesBack with a short idle time")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	back, revoked := key.NewNode(), key.NewNode()
	var refuse, refused atomic.Bool
	aside := make(asideCounts, 16)
	n, err := Start(ctx, Config{
		Logger: slog.New(aside), StateDir: t.TempDir(), Port: 8765, Region: derptest.Start(t, nil),
		AllowClient: func(k key.NodePublic) bool {
			if k == back.Public() || !refuse.Load() {
				return true
			}
			refused.Store(true)
			return false
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	go func() {
		for {
			c, err := n.Listener().Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	dial := func(cl *tailcat.Client, timeout time.Duration) error {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		c, err := cl.DialTCPPort(ctx, 8765)
		if err == nil {
			c.Close()
		}
		return err
	}
	open := func(k key.NodePrivate) *tailcat.Client {
		cl := NewClient(n.Address(), k, "", logger.Discard)
		t.Cleanup(func() { cl.Close() })
		if err := dial(cl, 20*time.Second); err != nil {
			t.Fatal(err)
		}
		return cl
	}
	backClient, revokedClient := open(back), open(revoked)
	for left := 2; left > 0; {
		select {
		case set := <-aside:
			left -= set
		case <-ctx.Done():
			t.Fatal("the server never set the idle clients aside")
		}
	}
	refuse.Store(true)
	revokedDial := make(chan error, 1)
	go func() { revokedDial <- dial(revokedClient, 20*time.Second) }()
	// The tunnel's session is still fresh on the client's side, so WireGuard
	// waits 15 s without an answer before a new handshake, and TCP may only
	// try again at 31 s. After the real idle time the session has expired
	// and the handshake starts at once.
	if err := dial(backClient, 40*time.Second); err != nil {
		t.Errorf("a client set aside dials again: %v", err)
	}
	if err := <-revokedDial; err == nil {
		t.Error("a client revoked while set aside came back")
	}
	if !refused.Load() {
		t.Error("the server never asked about the revoked client's return")
	}
}

// asideCounts is a log handler that sends how many clients Tailcat says it
// set aside: the server tells it no other way.
type asideCounts chan int

func (asideCounts) Enabled(context.Context, slog.Level) bool { return true }
func (c asideCounts) Handle(_ context.Context, r slog.Record) error {
	var n int
	if _, err := fmt.Sscanf(r.Message, "tailcat: set aside %d idle clients", &n); err == nil {
		c <- n
	}
	return nil
}
func (c asideCounts) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c asideCounts) WithGroup(string) slog.Handler      { return c }
