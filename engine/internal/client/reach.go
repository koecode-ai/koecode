// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"net"
	"time"
)

// probeTimeout bounds the parallel TCP probe of an engine's addresses.
const probeTimeout = 3 * time.Second

// byReach orders an engine's addresses (host:port) for dialing: the first
// one to accept a TCP connection goes first, the rest keep their order.
// The addresses are probed all at once, so one with no route or behind a
// firewall (the engine's LAN IP seen through a VPN, a container bridge)
// does not use up the whole deadline before the one that works is tried:
// the link lists every address of the machine, and a real network reaches
// only some of them. When none answers within probeTimeout the order is
// unchanged and the dial reports each address's error.
func byReach(ctx context.Context, addrs []string) []string {
	if len(addrs) < 2 {
		return addrs
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel() // ends the probes still waiting
	answered := make(chan int, len(addrs))
	for i, a := range addrs {
		go func() {
			var d net.Dialer
			c, err := d.DialContext(ctx, "tcp", a)
			if err != nil {
				answered <- -1
				return
			}
			c.Close()
			answered <- i
		}()
	}
	for range addrs {
		i := <-answered
		if i < 0 {
			continue
		}
		out := append(make([]string, 0, len(addrs)), addrs[i])
		out = append(out, addrs[:i]...)
		return append(out, addrs[i+1:]...)
	}
	return addrs
}
