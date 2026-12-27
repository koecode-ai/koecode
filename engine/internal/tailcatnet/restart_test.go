// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"context"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/derp"
	"tailscale.com/derp/derphttp"
	"tailscale.com/net/netmon"
	"tailscale.com/tailcfg"
	"tailscale.com/types/logger"

	"koecode.ai/engine/internal/testutil/derptest"
)

// Stop after the replacement's meow. If we let it advertise fresh endpoints
// immediately, local discovery can hide a reply sent to the retired socket.
func TestRestartAfterDirect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	region := derptest.Start(t, nil)
	n, err := Start(ctx, Config{StateDir: t.TempDir(), Port: 8765, Region: region})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	k := tailcat.NewPrivateKey()
	c := NewClient(n.Address(), k.Private, "", logger.Discard)
	defer c.Close()
	if _, err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	pub := k.Private.Public()
	for {
		if ctx.Err() != nil {
			t.Fatal("no direct route")
		}
		if _, err := c.DiscoPing(ctx); err != nil {
			t.Fatal(err)
		}
		if direct, _ := n.Direct(pub); direct {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	c.Close()
	if direct, _ := n.Direct(pub); !direct {
		t.Fatal("missing direct route before replacement")
	}
	next := derphttp.NewRegionClient(k.Private, logger.Discard, netmon.NewStatic(), func() *tailcfg.DERPRegion { return region })
	defer next.Close()
	if err := next.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	stop := context.AfterFunc(ctx, func() { next.Close() })
	defer stop()
	packet := tailcat.EncodeMeowPing(pub, k.Public.ServerDiscoPublic.DiscoPublic)
	packet = append(packet, 1, 2, 3, 4, 5, 6, 7, 8)
	meow(t, next, n, packet)
	if direct, known := n.Direct(pub); !known || direct {
		t.Fatalf("after replacement meow known=%v direct=%v, want known relay", known, direct)
	}
	// A downgrade to the old client must still get an acknowledgment.
	meow(t, next, n, packet[:69])
}

func meow(t *testing.T, next *derphttp.Client, n *Node, packet []byte) {
	t.Helper()
	if err := next.Send(n.PublicKey(), packet); err != nil {
		t.Fatal(err)
	}
	for {
		msg, err := next.Recv()
		if err != nil {
			t.Fatal(err)
		}
		if p, ok := msg.(derp.ReceivedPacket); ok && p.Source == n.PublicKey() && tailcat.IsMeowedPacket(p.Data) {
			break
		}
	}
}
