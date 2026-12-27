// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestKeepAlivePingsAndClosesSilentClients(t *testing.T) {
	ka := server.KeepAlive{
		CheckInterval:     20 * time.Millisecond,
		InactivityTimeout: 50 * time.Millisecond,
		PongTimeout:       200 * time.Millisecond,
	}
	f := newFixture(t, func(c *server.Config) { c.KeepAlive = ka })

	var pings atomic.Int64
	alive, err := testclient.Dial(ctxT(t), testclient.Options{Socket: f.socket, OnPing: func() { pings.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	defer alive.Close()
	authStatus(t, alive)

	silent, err := testclient.Dial(ctxT(t), testclient.Options{Socket: f.socket, NoPong: true})
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	authStatus(t, silent)
	if _, err := silent.WaitClosed(ctxT(t)); err != nil {
		t.Fatal("silent client not closed:", err)
	}
	if pings.Load() < 2 {
		t.Errorf("answering client got %d pings", pings.Load())
	}
	select {
	case <-alive.Done():
		t.Fatalf("answering client closed: %v (%v)", alive.Err(), websocket.CloseStatus(alive.Err()))
	default:
	}
}

func TestKeepAliveClosesSilentClientDuringEventStream(t *testing.T) {
	f := newFixture(t, func(c *server.Config) {
		c.KeepAlive = server.KeepAlive{
			CheckInterval:     20 * time.Millisecond,
			InactivityTimeout: 100 * time.Millisecond,
			PongTimeout:       200 * time.Millisecond,
		}
	})
	raw, err := testclient.Dial(ctxT(t), testclient.Options{Socket: f.socket, NoPong: true})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	testclient.ConnectKoeWire(t, raw, true)

	// A stale tunnel can still accept writes into its buffers after a handoff.
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(2 * time.Second)
	for i := 0; ; i++ {
		select {
		case <-raw.Done():
			return
		case <-deadline:
			t.Fatal("outgoing events kept a silent client alive")
		case <-tick.C:
			item := koewire.ChatItem{ID: fmt.Sprintf("item-%d", i), SessionID: sessionA, Rev: 1,
				Ts: time.Now().UnixMilli(), Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: "hello"}}
			if err := f.srv.Publish(session.Topic{Kind: session.TopicChat, SessionID: sessionA},
				&koewire.ChatUpsert{Item: item}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestSlowConsumerIsClosed(t *testing.T) {
	f := newFixture(t, nil)
	fast := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	raw, err := testclient.Dial(ctxT(t), testclient.Options{Socket: f.socket, Paused: true})
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	// The slow client says hello and reads nothing: the events pile up.
	slow := testclient.NewKoeWire(t, raw, true)
	slow.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client: koewire.ClientInfo{Kind: koewire.ClientKindAndroid, DeviceName: "lento", AppVersion: "1.0"},
		Watch:  &koewire.ChatWatch{All: new(true)}})
	testutil.Eventually(t, "two clients after their hello", 5*time.Second, func() bool {
		n := 0
		for _, c := range f.srv.Conns() {
			if c.Client().Hello {
				n++
			}
		}
		return n == 2
	})

	// Big events fill the socket buffers, then the queue of 1,000, in
	// batches the fast client reads before the next one.
	pad := strings.Repeat("x", 16<<10)
	for i := 0; i < (server.EventLimit+500)/100; i++ {
		for j := 0; j < 100; j++ {
			id := fmt.Sprintf("big-%d-%d", i, j)
			if err := f.srv.Publish(session.Topic{Kind: session.TopicChat, SessionID: sessionA}, &koewire.ChatUpsert{Item: koewire.ChatItem{ID: id,
				SessionID: sessionA, Rev: 1, Ts: time.Now().UnixMilli(), Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: pad}}}); err != nil {
				t.Fatal(err)
			}
		}
		for j := 0; j < 100; j++ {
			testclient.ExpectKoeWire[koewire.ChatUpsert](t, fast, nil)
		}
	}
	testutil.Eventually(t, "one connection left", 5*time.Second, func() bool { return len(f.srv.Conns()) == 1 })
	slow.Resume()
	sawClose := false
	for {
		r, err := slow.Next(ctxT(t))
		if err != nil {
			break
		}
		if fr, _ := koewire.Decode(r.Data); fr.Msg != nil {
			if cl, ok := fr.Msg.(*koewire.Close); ok && cl.Code == koewire.CloseCodeSlowConsumer {
				sawClose = true
			}
		}
	}
	// The engine gives the notice and the close frame a moment; when its
	// writer is stuck on the full socket (a loaded machine: GitHub's macOS
	// runner) it drops the connection instead, and the client reads up to a
	// frame cut short. Either way the engine let it go (one connection left).
	code := websocket.CloseStatus(slow.Err())
	switch {
	case code == websocket.StatusPolicyViolation || sawClose:
	case code == -1 && slow.Err() != nil:
		t.Logf("the slow client was dropped without the notice: %v", slow.Err())
	default:
		t.Errorf("slow client ended with %v and no close slow_consumer", slow.Err())
	}
	// The client that keeps up is untouched.
	select {
	case <-fast.Done():
		t.Fatal("fast client closed")
	default:
	}
}
