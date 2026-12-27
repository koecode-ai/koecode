// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func notice(t *testing.T, srv *server.Server, msgs ...string) {
	t.Helper()
	for _, s := range msgs {
		if err := srv.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed(s)}); err != nil {
			t.Fatal(err)
		}
	}
}

// collector keeps what a stream hands on.
type collector struct {
	mu      sync.Mutex
	notices []string
	resyncs []*koewire.ResyncComplete
}

func (c *collector) handle(f koewire.Frame) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch m := f.Msg.(type) {
	case *koewire.EngineNotice:
		s, _ := texttest.String(m.Message, "error")
		c.notices = append(c.notices, s)
	case *koewire.ResyncComplete:
		c.resyncs = append(c.resyncs, m)
		c.notices = append(c.notices, "resync")
	}
}

func (c *collector) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.notices)
}

// A dropped stream reconnects, gets what it missed by resync once each and
// in order, then the live events; when the engine is another boot, the
// resync_complete with gap comes first and the stream follows the new boot.
func TestStreamResyncsAndGaps(t *testing.T) {
	srv, sock := testclient.LocalServer(t)
	other, otherSock := testclient.LocalServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	notice(t, srv, "before")
	first, err := client.Dial(ctx, client.Options{Socket: sock})
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu     sync.Mutex
		target = sock
		// held, when not nil, keeps the reconnection waiting until it is
		// closed: what is sent meanwhile is missed, not live.
		held chan struct{}
	)
	st := client.NewStream(first, func(ctx context.Context) (*client.Conn, error) {
		mu.Lock()
		s, h := target, held
		mu.Unlock()
		if h != nil {
			select {
			case <-h:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return client.Dial(ctx, client.Options{Socket: s})
	})
	st.MinBackoff = 10 * time.Millisecond
	var connects int
	st.OnConnect = func(context.Context, *client.Conn) error { connects++; return nil }
	col := &collector{}
	done := make(chan error, 1)
	go func() { done <- st.Run(ctx, col.handle) }()

	notice(t, srv, "a")
	testutil.Eventually(t, "a", 10*time.Second, func() bool { return slices.Equal(col.seen(), []string{"a"}) })
	gate := make(chan struct{})
	mu.Lock()
	held = gate
	mu.Unlock()
	st.Drop()
	notice(t, srv, "b", "c")
	mu.Lock()
	held = nil
	mu.Unlock()
	close(gate)
	testutil.Eventually(t, "the resync", 10*time.Second, func() bool { return len(col.seen()) >= 4 })
	notice(t, srv, "d")
	testutil.Eventually(t, "d", 10*time.Second, func() bool { return len(col.seen()) >= 5 })
	if got := col.seen(); !slices.Equal(got, []string{"a", "b", "c", "resync", "d"}) {
		t.Fatalf("handed on %v", got)
	}
	if r := st.LastResync(); r == nil || r.Gap || st.Reconnects() != 1 || connects != 1 {
		t.Fatalf("resync %+v, %d reconnects, %d OnConnect", r, st.Reconnects(), connects)
	}

	// Another engine boot: a gap, then its live events.
	mu.Lock()
	target = otherSock
	mu.Unlock()
	st.Drop()
	testutil.Eventually(t, "the gap", 10*time.Second, func() bool { return len(col.seen()) >= 6 })
	notice(t, other, "e")
	testutil.Eventually(t, "e", 10*time.Second, func() bool { return len(col.seen()) >= 7 })
	if got := col.seen(); !slices.Equal(got[5:], []string{"resync", "e"}) || !col.resyncs[1].Gap {
		t.Fatalf("after the new boot %v (%+v)", got, col.resyncs)
	}
	if st.BootID() != other.BootID() {
		t.Fatalf("boot %q, want %q", st.BootID(), other.BootID())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
