// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"tailscale.com/types/key"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/tailcatnet"
)

// The order of a connection to an engine with addresses and a Tailcat
// address: the addresses first, and
// Tailcat as well once they have not answered for TailcatDelay (at once
// when they all fail sooner). The first connection to reach welcome is
// kept; when Tailcat gets there first while an address is still trying,
// that one gets LANTie more and is kept if it makes it.
const (
	TailcatDelay = 400 * time.Millisecond
	LANTie       = 150 * time.Millisecond
)

// ViaTailcat is Conn.Addr for a connection through Tailcat.
const ViaTailcat = "tailcat"

// tailcatHost is the host:port of the URL dialled through the tunnel: it
// is never resolved, NetDial opens the stream to the engine's TLS port
// inside the tunnel.
var tailcatHost = net.JoinHostPort("tailcat.invalid", strconv.Itoa(pairlink.DefaultPort))

// NodeKey is this client's Tailcat node key, made on first use and kept in
// the configuration folder (tailcatnet.ClientKeyFile, mode 0600). It is
// stable: the engines this client paired with through Tailcat admit it by
// this key. A file that cannot be read is an error, never overwritten.
func (c *Config) NodeKey() (key.NodePrivate, error) {
	k, err := tailcatnet.ClientKey(c.Dir)
	if err != nil {
		return key.NodePrivate{}, fmt.Errorf("tailcat node key in %s: %w", c.Dir, err)
	}
	return k, nil
}

// dialTailcat opens a WebSocket connection to the engine at Tailcat
// address tc with node key k, under the TLS of base (its pin and
// certificate, as over TCP). The Tailcat client lives as long as the
// connection.
func dialTailcat(ctx context.Context, tc string, k key.NodePrivate, base DialOptions) (*WS, error) {
	if _, err := tailcatnet.ParseAddress(tc); err != nil {
		return nil, err
	}
	if k.IsZero() {
		return nil, errors.New("no Tailcat node key")
	}
	cl := tailcatnet.NewClient(tc, k, base.DERPMapURL, nil)
	o := base
	o.Addr = tailcatHost
	o.NetDial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return cl.DialTCPPort(ctx, pairlink.DefaultPort)
	}
	ws, err := DialWS(ctx, o)
	if err != nil {
		cl.Close()
		return nil, err
	}
	ws.onClose = func() { cl.Close() }
	return ws, nil
}

// attempt is the end of one way of connecting.
type attempt[T any] struct {
	v      T
	tunnel bool
	err    error
}

// race connects by lan and by tunnel (either may be nil) in the order of
// TailcatDelay and LANTie, here delay and tie: lan at once, tunnel after
// delay or as soon as lan fails. The first to succeed is returned, with
// tunnel true when it came through the tunnel; when the tunnel wins while
// lan is still trying, lan gets tie more and wins if it makes it. What
// the other way opens is closed with drop. When both fail, the errors are
// joined.
func race[T any](ctx context.Context, lan, tunnel func(context.Context) (T, error), drop func(T), delay, tie time.Duration) (T, bool, error) {
	var zero T
	ctx, cancel := context.WithCancel(ctx)
	results := make(chan attempt[T], 2)
	running := 0
	run := func(f func(context.Context) (T, error), viaTunnel bool) {
		running++
		go func() {
			v, err := f(ctx)
			results <- attempt[T]{v: v, tunnel: viaTunnel, err: err}
		}()
	}
	tunnelStarted := false
	startTunnel := func() {
		if tunnel != nil && !tunnelStarted {
			tunnelStarted = true
			run(tunnel, true)
		}
	}
	var wait <-chan time.Time
	lanRunning := false
	if lan == nil {
		startTunnel()
	} else {
		lanRunning = true
		run(lan, false)
		if tunnel != nil {
			t := time.NewTimer(delay)
			defer t.Stop()
			wait = t.C
		}
	}
	// finish keeps a: the other way is cancelled, and what it still opens
	// is closed.
	finish := func(a attempt[T]) (T, bool, error) {
		cancel()
		if left := running; left > 0 {
			go func() {
				for range left {
					if r := <-results; r.err == nil {
						drop(r.v)
					}
				}
			}()
		}
		return a.v, a.tunnel, nil
	}
	var (
		errs []error
		held *attempt[T]
		tieC <-chan time.Time
	)
	for {
		if running == 0 && held == nil && (tunnel == nil || tunnelStarted) {
			cancel()
			if len(errs) == 0 {
				errs = append(errs, errors.New("the engine has no address"))
			}
			return zero, false, errors.Join(errs...)
		}
		select {
		case <-wait:
			wait = nil
			startTunnel()
		case <-tieC:
			return finish(*held)
		case a := <-results:
			running--
			if !a.tunnel {
				lanRunning = false
			}
			if a.err != nil {
				errs = append(errs, a.err)
				if !a.tunnel {
					wait = nil
					startTunnel()
				}
				if held != nil && !lanRunning {
					return finish(*held)
				}
				continue
			}
			if !a.tunnel {
				if held != nil {
					drop(held.v)
				}
				return finish(a)
			}
			if lanRunning {
				held = &a
				tieC = time.After(tie)
				continue
			}
			return finish(a)
		}
	}
}

// connectEngine connects to a paired engine (or one being paired) with
// connect over a WebSocket of base, by its addresses and its Tailcat
// address in race's order; Conn.Addr is the address that answered, or
// ViaTailcat.
func connectEngine(ctx context.Context, addrs []string, tc string, k key.NodePrivate, base DialOptions, connect func(context.Context, *WS) (*Conn, error)) (*Conn, error) {
	var lan, tunnel func(context.Context) (*Conn, error)
	if len(addrs) > 0 {
		lan = func(ctx context.Context) (*Conn, error) {
			ws, addr, err := dialAny(ctx, addrs, base)
			if err != nil {
				return nil, err
			}
			c, err := connect(ctx, ws)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", addr, err)
			}
			c.Addr = addr
			return c, nil
		}
	}
	if tc != "" && !k.IsZero() {
		tunnel = func(ctx context.Context) (*Conn, error) {
			ws, err := dialTailcat(ctx, tc, k, base)
			if err != nil {
				return nil, fmt.Errorf("tailcat: %w", err)
			}
			c, err := connect(ctx, ws)
			if err != nil {
				return nil, fmt.Errorf("tailcat: %w", err)
			}
			c.Addr = ViaTailcat
			return c, nil
		}
	}
	if lan == nil && tunnel == nil {
		return nil, errors.New("the engine has no address")
	}
	c, _, err := race(ctx, lan, tunnel, func(c *Conn) { c.Close() }, TailcatDelay, LANTie)
	return c, err
}
